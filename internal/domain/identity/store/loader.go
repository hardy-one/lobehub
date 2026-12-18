package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

var (
	// ErrNilDB is returned when a Loader is built without a database handle.
	ErrNilDB = errors.New("identity/store: nil database")
	// ErrUnsupportedResourceType is returned for a resource type outside the
	// four permission-capable types.
	ErrUnsupportedResourceType = errors.New("identity/store: unsupported resource type")
	// ErrInvalidLoadRequest is returned when a load request lacks a resource ID.
	ErrInvalidLoadRequest = errors.New("identity/store: invalid load request")
	// ErrResourceNotFound is matched (via errors.Is) when the requested resource
	// row does not exist. Soft-deleted rows are returned with Resource.Deleted
	// set instead.
	ErrResourceNotFound = errors.New("identity/store: resource not found")
)

// ResourceNotFoundError identifies the missing resource and unwraps to
// ErrResourceNotFound.
type ResourceNotFoundError struct {
	ResourceType identity.ResourceType
	ResourceID   string
}

func (e *ResourceNotFoundError) Error() string {
	return fmt.Sprintf("identity/store: %s resource %q not found", e.ResourceType, e.ResourceID)
}

// Unwrap returns ErrResourceNotFound.
func (e *ResourceNotFoundError) Unwrap() error { return ErrResourceNotFound }

// LoadRequest describes one permission-context read. ActorUserID may be empty
// for an anonymous caller (share links). WorkspaceID is empty for a personal or
// non-workspace context. ShareReference, when non-empty, presents a public
// share token/reference (agent share id or slug; document share id or document
// id).
type LoadRequest struct {
	ActorUserID           string
	WorkspaceID           string
	CallerAgentVisibility identity.CallerAgentVisibility

	ResourceType identity.ResourceType
	ResourceID   string

	Action               identity.Action
	RequestedAccessLevel identity.AccessLevel

	ShareReference string
}

// Loader reads identity permission facts from PostgreSQL. Every
// LoadPermissionContext call runs inside one read-only REPEATABLE READ
// transaction so the individual reads see one consistent snapshot.
type Loader struct {
	db  *sql.DB
	now func() time.Time
}

// LoaderOption customizes a Loader.
type LoaderOption func(*Loader)

// WithClock overrides the clock used for assignment expiry resolution. It is
// primarily useful for deterministic tests.
func WithClock(now func() time.Time) LoaderOption {
	return func(l *Loader) {
		if now != nil {
			l.now = now
		}
	}
}

// NewLoader creates a Loader over db.
func NewLoader(db *sql.DB, opts ...LoaderOption) *Loader {
	l := &Loader{db: db, now: time.Now}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// LoadPermissionContext is a convenience wrapper around NewLoader(db).
func LoadPermissionContext(ctx context.Context, db *sql.DB, req LoadRequest) (identity.PermissionRequest, error) {
	return NewLoader(db).LoadPermissionContext(ctx, req)
}

// LoadPermissionContext loads one complete identity.PermissionRequest in a
// single read-only REPEATABLE READ transaction: resource metadata, workspace
// membership and effective permission codes, workspace-wide general access,
// the actor's collaborator grant, and any presented share state.
//
// A missing resource returns *ResourceNotFoundError (errors.Is
// ErrResourceNotFound); database failures are returned wrapped as ordinary
// errors, never as a not-found sentinel.
func (l *Loader) LoadPermissionContext(ctx context.Context, req LoadRequest) (identity.PermissionRequest, error) {
	var out identity.PermissionRequest
	if l == nil || l.db == nil {
		return out, ErrNilDB
	}
	if !req.ResourceType.IsValid() {
		return out, fmt.Errorf("%w: %q", ErrUnsupportedResourceType, req.ResourceType)
	}
	if strings.TrimSpace(req.ResourceID) == "" {
		return out, fmt.Errorf("%w: resource ID is empty", ErrInvalidLoadRequest)
	}

	workspaceID := strings.TrimSpace(req.WorkspaceID)

	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return out, fmt.Errorf("identity/store: begin read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := New(tx)

	meta, err := loadResourceMeta(ctx, q, req.ResourceType, req.ResourceID)
	if err != nil {
		return out, err
	}

	out = identity.PermissionRequest{
		Actor: identity.Actor{UserID: req.ActorUserID},
		Workspace: identity.WorkspaceContext{
			WorkspaceID:           workspaceID,
			CallerAgentVisibility: req.CallerAgentVisibility,
			Membership:            identity.WorkspaceMembership{State: identity.MembershipStateNone},
		},
		Resource:             meta,
		Action:               req.Action,
		RequestedAccessLevel: req.RequestedAccessLevel,
	}

	if workspaceID != "" {
		membership, err := loadMembership(ctx, q, workspaceID, req.ActorUserID)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.Workspace.Membership = membership

		// Baseline resolveWorkspaceGrantedPermissions returns no codes for a
		// non-member (removed or absent), even if stale RBAC rows exist.
		if membership.IsActive() {
			codes, err := resolveWorkspacePermissionCodes(
				ctx, q, req.ActorUserID, workspaceID, membership, l.now(),
			)
			if err != nil {
				return identity.PermissionRequest{}, err
			}
			out.Actor.PermissionCodes = codes
		}
	}

	if meta.WorkspaceID != "" {
		general, err := loadGeneralAccess(ctx, q, meta.WorkspaceID, req.ResourceType, req.ResourceID)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.GeneralAccess = general

		if req.ActorUserID != "" {
			grant, err := loadCollaboratorGrant(
				ctx, q, meta.WorkspaceID, req.ResourceType, req.ResourceID, req.ActorUserID,
			)
			if err != nil {
				return identity.PermissionRequest{}, err
			}
			out.CollaboratorGrant = grant
		}
	}

	if req.ShareReference != "" {
		share, err := loadShareState(
			ctx, q, req.ResourceType, req.ResourceID, req.ActorUserID, req.ShareReference,
		)
		if err != nil {
			return identity.PermissionRequest{}, err
		}
		out.Share = share
	}

	if err := tx.Commit(); err != nil {
		return identity.PermissionRequest{}, fmt.Errorf("identity/store: commit read-only transaction: %w", err)
	}
	return out, nil
}

// EffectivePermissionCodes returns the deterministic, deduplicated active and
// unexpired DB permission codes for userID at at.
//
// When workspaceID is non-empty it matches baseline workspace resolution and
// reads only globally scoped assignments (rbac_user_roles.workspace_id IS
// NULL). When workspaceID is empty it reads assignments regardless of
// workspace scope (baseline personal/non-workspace mode).
func (l *Loader) EffectivePermissionCodes(
	ctx context.Context,
	userID string,
	workspaceID string,
	at time.Time,
) ([]string, error) {
	if l == nil || l.db == nil {
		return nil, ErrNilDB
	}
	codes, err := New(l.db).ListEffectivePermissionCodes(ctx, ListEffectivePermissionCodesParams{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AtTime:      at,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: list effective permission codes: %w", err)
	}
	return codes, nil
}

func loadResourceMeta(
	ctx context.Context,
	q *Queries,
	resourceType identity.ResourceType,
	resourceID string,
) (identity.ResourceMeta, error) {
	meta := identity.ResourceMeta{Type: resourceType, ID: resourceID}

	switch resourceType {
	case identity.ResourceAgent:
		row, err := q.GetAgentResourceMeta(ctx, resourceID)
		if err != nil {
			return meta, resourceMetaError(err, resourceType, resourceID)
		}
		meta.OwnerID = row.UserID
		meta.WorkspaceID = row.WorkspaceID.String
		meta.Visibility = identity.ResourceVisibility(row.Visibility)
		meta.Deleted = isTrashed(row.IsDeleted, row.DeletedAt)
		meta.Slug = row.Slug.String
		meta.Virtual = row.Virtual.Valid && row.Virtual.Bool
	case identity.ResourceAgentGroup:
		row, err := q.GetAgentGroupResourceMeta(ctx, resourceID)
		if err != nil {
			return meta, resourceMetaError(err, resourceType, resourceID)
		}
		meta.OwnerID = row.UserID
		meta.WorkspaceID = row.WorkspaceID.String
		meta.Visibility = identity.ResourceVisibility(row.Visibility)
		meta.Deleted = isTrashed(row.IsDeleted, row.DeletedAt)
	case identity.ResourceDocument:
		row, err := q.GetDocumentResourceMeta(ctx, resourceID)
		if err != nil {
			return meta, resourceMetaError(err, resourceType, resourceID)
		}
		meta.OwnerID = row.UserID
		meta.WorkspaceID = row.WorkspaceID.String
		meta.Visibility = identity.ResourceVisibility(row.Visibility)
		meta.Deleted = isTrashed(row.IsDeleted, row.DeletedAt)
	case identity.ResourceKnowledgeBase:
		row, err := q.GetKnowledgeBaseResourceMeta(ctx, resourceID)
		if err != nil {
			return meta, resourceMetaError(err, resourceType, resourceID)
		}
		meta.OwnerID = row.UserID
		meta.WorkspaceID = row.WorkspaceID.String
		meta.Visibility = identity.ResourceVisibility(row.Visibility)
		meta.Deleted = isTrashed(row.IsDeleted, row.DeletedAt)
	default:
		return meta, fmt.Errorf("%w: %q", ErrUnsupportedResourceType, resourceType)
	}
	return meta, nil
}

func resourceMetaError(err error, resourceType identity.ResourceType, resourceID string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &ResourceNotFoundError{ResourceType: resourceType, ResourceID: resourceID}
	}
	return fmt.Errorf("identity/store: load %s resource metadata: %w", resourceType, err)
}

// isTrashed mirrors the recycle-bin invariant: a live row has is_deleted NULL
// or false and deleted_at NULL; a trashed row carries is_deleted TRUE and a
// deleted_at stamp. Either deleted marker treats the row as deleted.
func isTrashed(isDeleted sql.NullBool, deletedAt sql.NullTime) bool {
	return (isDeleted.Valid && isDeleted.Bool) || deletedAt.Valid
}

func loadMembership(
	ctx context.Context,
	q *Queries,
	workspaceID string,
	userID string,
) (identity.WorkspaceMembership, error) {
	if userID == "" {
		return identity.WorkspaceMembership{State: identity.MembershipStateNonMember}, nil
	}

	row, err := q.GetWorkspaceMembership(ctx, GetWorkspaceMembershipParams{
		WorkspaceID: workspaceID,
		UserID:      userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return identity.WorkspaceMembership{State: identity.MembershipStateNonMember}, nil
	}
	if err != nil {
		return identity.WorkspaceMembership{}, fmt.Errorf("identity/store: load workspace membership: %w", err)
	}

	state := identity.MembershipStateActive
	if row.DeletedAt.Valid {
		state = identity.MembershipStateRemoved
	}
	return identity.WorkspaceMembership{
		State:          state,
		RawRole:        row.Role,
		IsPrimaryOwner: row.PrimaryOwnerID == userID,
	}, nil
}

func resolveWorkspacePermissionCodes(
	ctx context.Context,
	q *Queries,
	userID string,
	workspaceID string,
	membership identity.WorkspaceMembership,
	now time.Time,
) ([]string, error) {
	dbCodes, err := q.ListEffectivePermissionCodes(ctx, ListEffectivePermissionCodesParams{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AtTime:      now,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: list effective permission codes: %w", err)
	}

	// The SQL query already filters inactive roles/permissions and expired
	// assignments; stamping the grants active lets ResolveWorkspacePermissionCodes
	// union them with the in-code workspace role matrix and deduplicate.
	grants := make([]identity.PermissionGrant, len(dbCodes))
	for i, code := range dbCodes {
		grants[i] = identity.PermissionGrant{
			Code:             code,
			RoleActive:       true,
			PermissionActive: true,
		}
	}
	return identity.ResolveWorkspacePermissionCodes(
		membership.RawRole, membership.IsPrimaryOwner, grants, now,
	), nil
}

func loadGeneralAccess(
	ctx context.Context,
	q *Queries,
	workspaceID string,
	resourceType identity.ResourceType,
	resourceID string,
) (*identity.AccessLevel, error) {
	level, err := q.GetWorkspaceResourcePermissionLevel(ctx, GetWorkspaceResourcePermissionLevelParams{
		WorkspaceID:  workspaceID,
		ResourceType: string(resourceType),
		ResourceID:   resourceID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("identity/store: load workspace resource permission: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

func loadCollaboratorGrant(
	ctx context.Context,
	q *Queries,
	workspaceID string,
	resourceType identity.ResourceType,
	resourceID string,
	userID string,
) (*identity.AccessLevel, error) {
	level, err := q.GetCollaboratorResourcePermissionLevel(ctx, GetCollaboratorResourcePermissionLevelParams{
		WorkspaceID:  workspaceID,
		ResourceType: string(resourceType),
		ResourceID:   resourceID,
		UserID:       sql.NullString{String: userID, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("identity/store: load collaborator resource permission: %w", err)
	}
	access := identity.AccessLevel(level)
	return &access, nil
}

func loadShareState(
	ctx context.Context,
	q *Queries,
	resourceType identity.ResourceType,
	resourceID string,
	actorUserID string,
	shareReference string,
) (*identity.PublicShareState, error) {
	share := &identity.PublicShareState{Presented: true}

	switch resourceType {
	case identity.ResourceAgent:
		row, err := q.GetAgentShareByReference(ctx, GetAgentShareByReferenceParams{
			ActorUserID:    actorUserID,
			ShareReference: shareReference,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return share, nil
		}
		if err != nil {
			return nil, fmt.Errorf("identity/store: load agent share: %w", err)
		}
		share.Found = true
		share.TokenMatches = row.AgentID == resourceID
		share.Visibility = identity.ShareVisibility(row.Visibility)
		share.CardGrantActive = row.CardGrantActive
		return share, nil
	case identity.ResourceDocument:
		row, err := q.GetDocumentShareByReference(ctx, shareReference)
		if errors.Is(err, sql.ErrNoRows) {
			return share, nil
		}
		if err != nil {
			return nil, fmt.Errorf("identity/store: load document share: %w", err)
		}
		share.Found = true
		share.TokenMatches = row.DocumentID == resourceID
		share.Visibility = identity.ShareVisibility(row.Visibility)
		share.Permission = identity.SharePermission(row.Permission)
		return share, nil
	default:
		// agentGroup and knowledgeBase have no share table. Keep Presented true
		// with zero state so the pure evaluator answers deny_share_not_supported.
		return share, nil
	}
}
