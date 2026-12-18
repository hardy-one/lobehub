package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// ErrNotActiveMember is returned when an addCollaborators target is not an
// active workspace member (no workspace_members row, or deleted_at IS NOT NULL).
// The whole transaction is rolled back so no partial grants survive.
var ErrNotActiveMember = errors.New("identity/store: workspace member is not active")

// ActorAccess is the membership + effective workspace permission-code snapshot
// used to authorize permission management. It mirrors the baseline
// workspacePermissionCodes computed by resolveWorkspaceGrantedPermissions.
type ActorAccess struct {
	Membership      identity.WorkspaceMembership
	PermissionCodes []string
}

// UserProfile is the joined display profile of a collaborator (users row).
// Nullable baseline profile fields are pointers so JSON encodes SQL NULL.
type UserProfile struct {
	Avatar   *string
	Email    *string
	FullName *string
	ID       string
	Username *string
}

// CollaboratorRow is one member-level resource_permissions row joined with the
// member's profile (nil when the user row is missing).
type CollaboratorRow struct {
	UserID      string
	AccessLevel identity.AccessLevel
	CreatedAt   time.Time
	Profile     *UserProfile
}

// AddCollaboratorsParams describes the transactional batch grant write.
type AddCollaboratorsParams struct {
	WorkspaceID  string
	ResourceType identity.ResourceType
	ResourceID   string
	AccessLevel  identity.AccessLevel
	CreatedBy    string
	UserIDs      []string
}

// SetGeneralAccessParams describes the workspace-wide (user_id IS NULL) upsert.
// When CascadeAgentGroup is true and ResourceType is agentGroup, the same
// transaction cascades the level to the group's virtual (group-owned) agents.
type SetGeneralAccessParams struct {
	WorkspaceID       string
	ResourceType      identity.ResourceType
	ResourceID        string
	AccessLevel       identity.AccessLevel
	CreatedBy         string
	CascadeAgentGroup bool
}

// Writer is the write-side identity store over PostgreSQL. All writes are
// parameterized sqlc queries; operations that must be atomic run in one
// transaction.
type Writer struct {
	db *sql.DB
}

// NewWriter creates a Writer over db.
func NewWriter(db *sql.DB) *Writer {
	return &Writer{db: db}
}

// LoadActorAccess loads the membership state and effective permission codes of
// userID in workspaceID inside one read-only REPEATABLE READ transaction. A
// removed/non-member resolves to no permission codes, matching
// resolveWorkspaceGrantedPermissions in the baseline.
func (w *Writer) LoadActorAccess(ctx context.Context, userID, workspaceID string, at time.Time) (ActorAccess, error) {
	if w == nil || w.db == nil {
		return ActorAccess{}, ErrNilDB
	}
	if workspaceID == "" {
		return ActorAccess{
			Membership: identity.WorkspaceMembership{State: identity.MembershipStateNone},
		}, nil
	}

	tx, err := w.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return ActorAccess{}, fmt.Errorf("identity/store: begin actor access transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := New(tx)
	membership, err := loadMembership(ctx, q, workspaceID, userID)
	if err != nil {
		return ActorAccess{}, err
	}
	out := ActorAccess{Membership: membership}
	if membership.IsActive() {
		codes, err := resolveWorkspacePermissionCodes(ctx, q, userID, workspaceID, membership, at)
		if err != nil {
			return ActorAccess{}, err
		}
		out.PermissionCodes = codes
	}
	if err := tx.Commit(); err != nil {
		return ActorAccess{}, fmt.Errorf("identity/store: commit actor access transaction: %w", err)
	}
	return out, nil
}

// LoadResourceMeta reads one resource row regardless of recycle-bin state. A
// missing row returns *ResourceNotFoundError.
func (w *Writer) LoadResourceMeta(ctx context.Context, resourceType identity.ResourceType, resourceID string) (identity.ResourceMeta, error) {
	if w == nil || w.db == nil {
		return identity.ResourceMeta{}, ErrNilDB
	}
	return loadResourceMeta(ctx, New(w.db), resourceType, resourceID)
}

// GetGeneralAccessLevel returns the explicit workspace-wide access level
// (user_id IS NULL) for one resource, or nil when no row exists.
func (w *Writer) GetGeneralAccessLevel(ctx context.Context, workspaceID string, resourceType identity.ResourceType, resourceID string) (*identity.AccessLevel, error) {
	if w == nil || w.db == nil {
		return nil, ErrNilDB
	}
	return loadGeneralAccess(ctx, New(w.db), workspaceID, resourceType, resourceID)
}

// ListCollaborators returns the member-level grants of one resource joined
// with each member's display profile. Workspace-wide (user_id IS NULL) rows are
// excluded by SQL. Order is created_at ASC, user_id ASC, matching
// ResourcePermissionModel.listCollaborators.
func (w *Writer) ListCollaborators(ctx context.Context, workspaceID string, resourceType identity.ResourceType, resourceID string) ([]CollaboratorRow, error) {
	if w == nil || w.db == nil {
		return nil, ErrNilDB
	}
	rows, err := New(w.db).ListCollaboratorGrants(ctx, ListCollaboratorGrantsParams{
		WorkspaceID:  workspaceID,
		ResourceType: string(resourceType),
		ResourceID:   resourceID,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: list collaborator grants: %w", err)
	}
	out := make([]CollaboratorRow, 0, len(rows))
	for _, row := range rows {
		var profile *UserProfile
		if row.ProfileID.Valid {
			profile = &UserProfile{
				ID:       row.ProfileID.String,
				Avatar:   nullableStringPtr(row.ProfileAvatar),
				Email:    nullableStringPtr(row.ProfileEmail),
				FullName: nullableStringPtr(row.ProfileFullName),
				Username: nullableStringPtr(row.ProfileUsername),
			}
		}
		out = append(out, CollaboratorRow{
			UserID:      row.UserID,
			AccessLevel: identity.AccessLevel(row.AccessLevel),
			CreatedAt:   row.CreatedAt,
			Profile:     profile,
		})
	}
	return out, nil
}

// AddCollaborators locks every target's active workspace_members row FOR UPDATE
// and then upserts the member grants in the same transaction. Any inactive or
// missing target aborts before writes commit (ErrNotActiveMember), so a failure
// leaves no partial grants behind.
//
// Lock order is sorted by user id so concurrent batches over overlapping
// targets cannot deadlock. Holding the membership row lock serialises this
// write with member removal, which takes the same lock before revoking grants.
func (w *Writer) AddCollaborators(ctx context.Context, params AddCollaboratorsParams) error {
	if len(params.UserIDs) == 0 {
		return nil
	}
	if w == nil || w.db == nil {
		return ErrNilDB
	}

	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("identity/store: begin add collaborators transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := New(tx)
	lockIDs := append([]string(nil), params.UserIDs...)
	sort.Strings(lockIDs)
	for _, userID := range lockIDs {
		if _, err := q.LockActiveWorkspaceMember(ctx, LockActiveWorkspaceMemberParams{
			WorkspaceID: params.WorkspaceID,
			UserID:      userID,
		}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotActiveMember
			}
			return fmt.Errorf("identity/store: lock workspace member: %w", err)
		}
	}

	for _, userID := range params.UserIDs {
		if err := q.UpsertCollaboratorGrant(ctx, UpsertCollaboratorGrantParams{
			ResourceType: string(params.ResourceType),
			ResourceID:   params.ResourceID,
			WorkspaceID:  params.WorkspaceID,
			UserID:       userID,
			AccessLevel:  string(params.AccessLevel),
			CreatedBy:    params.CreatedBy,
		}); err != nil {
			return fmt.Errorf("identity/store: upsert collaborator grant: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("identity/store: commit add collaborators transaction: %w", err)
	}
	return nil
}

// RemoveCollaborator deletes one member-level grant of one resource. Deleting
// a grant that does not exist is a no-op (idempotent); the workspace-wide row
// and other members' grants are untouched.
func (w *Writer) RemoveCollaborator(ctx context.Context, workspaceID string, resourceType identity.ResourceType, resourceID, userID string) error {
	if w == nil || w.db == nil {
		return ErrNilDB
	}
	if err := New(w.db).DeleteCollaboratorGrant(ctx, DeleteCollaboratorGrantParams{
		WorkspaceID:  workspaceID,
		ResourceType: string(resourceType),
		ResourceID:   resourceID,
		UserID:       userID,
	}); err != nil {
		return fmt.Errorf("identity/store: delete collaborator grant: %w", err)
	}
	return nil
}

// SetGeneralAccess upserts the workspace-wide access level (user_id IS NULL)
// and, for an agentGroup with CascadeAgentGroup set, cascades the same level
// to the group's virtual (group-owned) agents inside the same transaction.
// Member-level grants are never touched.
func (w *Writer) SetGeneralAccess(ctx context.Context, params SetGeneralAccessParams) error {
	if w == nil || w.db == nil {
		return ErrNilDB
	}

	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("identity/store: begin set general access transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := New(tx)
	if err := q.UpsertGeneralAccessLevel(ctx, UpsertGeneralAccessLevelParams{
		ResourceType: string(params.ResourceType),
		ResourceID:   params.ResourceID,
		WorkspaceID:  params.WorkspaceID,
		AccessLevel:  string(params.AccessLevel),
		CreatedBy:    params.CreatedBy,
	}); err != nil {
		return fmt.Errorf("identity/store: upsert general access: %w", err)
	}

	if params.CascadeAgentGroup && params.ResourceType == identity.ResourceAgentGroup {
		agentIDs, err := q.ListWorkspaceGroupVirtualAgentIDs(ctx, ListWorkspaceGroupVirtualAgentIDsParams{
			GroupID:     params.ResourceID,
			WorkspaceID: params.WorkspaceID,
		})
		if err != nil {
			return fmt.Errorf("identity/store: list group virtual agents: %w", err)
		}
		for _, agentID := range agentIDs {
			if err := q.UpsertGeneralAccessLevel(ctx, UpsertGeneralAccessLevelParams{
				ResourceType: string(identity.ResourceAgent),
				ResourceID:   agentID,
				WorkspaceID:  params.WorkspaceID,
				AccessLevel:  string(params.AccessLevel),
				CreatedBy:    params.CreatedBy,
			}); err != nil {
				return fmt.Errorf("identity/store: upsert cascaded agent access: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("identity/store: commit set general access transaction: %w", err)
	}
	return nil
}

// ListWorkspaceGroupVirtualAgentIDs returns the virtual (group-owned) agent ids
// of one workspace agent group, excluding standalone linked agents and
// trashed agents. Deterministic (agent_id ASC).
func (w *Writer) ListWorkspaceGroupVirtualAgentIDs(ctx context.Context, workspaceID, groupID string) ([]string, error) {
	if w == nil || w.db == nil {
		return nil, ErrNilDB
	}
	ids, err := New(w.db).ListWorkspaceGroupVirtualAgentIDs(ctx, ListWorkspaceGroupVirtualAgentIDsParams{
		GroupID:     groupID,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return nil, fmt.Errorf("identity/store: list group virtual agents: %w", err)
	}
	return ids, nil
}

func nullableStringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}
