package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentViewAccess is the outcome of resolving a caller's read access to one
// document. None means the document is missing, trashed or outside the caller's
// workspace (invisible); Denied means the row exists in the caller's workspace
// but the caller may not view it; Allowed means the view permission check
// passed.
type DocumentViewAccess string

const (
	DocumentViewAccessNone    DocumentViewAccess = "none"
	DocumentViewAccessDenied  DocumentViewAccess = "denied"
	DocumentViewAccessAllowed DocumentViewAccess = "allowed"
)

// DocumentViewAccessResolverOption customizes a DocumentViewAccessResolver.
type DocumentViewAccessResolverOption func(*DocumentViewAccessResolver)

// WithDocumentViewAccessClock overrides the clock used to evaluate RBAC
// assignment expiry (default time.Now). A nil clock keeps the default.
func WithDocumentViewAccessClock(now func() time.Time) DocumentViewAccessResolverOption {
	return func(r *DocumentViewAccessResolver) {
		if now != nil {
			r.now = now
		}
	}
}

// DocumentViewAccessResolver mirrors getDocumentForViewer's workspace
// permission split (apps/server/src/services/documentAccess/index.ts:53-77)
// plus canViewDocumentContent's view decision (index.ts:14-35):
//   - the document metadata row is read without caller scoping (like
//     getResourceMeta);
//   - a missing/trashed document or a document in another workspace is None;
//   - inside the caller's workspace, the identity PermissionEvaluator checks
//     active membership, RBAC document:read capability, visibility and the
//     view-level General Access gate. A denied decision is Denied so the API
//     can return FORBIDDEN instead of disguising an existing private page as
//     not found.
//
// The resolver is immutable after construction and safe for concurrent use.
type DocumentViewAccessResolver struct {
	db        *sql.DB
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// NewDocumentViewAccessResolver builds a document view access resolver over db.
func NewDocumentViewAccessResolver(
	db *sql.DB,
	opts ...DocumentViewAccessResolverOption,
) *DocumentViewAccessResolver {
	resolver := &DocumentViewAccessResolver{
		db:        db,
		evaluator: identity.NewPermissionEvaluator(),
		now:       time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(resolver)
		}
	}
	return resolver
}

// ResolveDocumentViewAccess evaluates whether actor may view documentID.
func (r *DocumentViewAccessResolver) ResolveDocumentViewAccess(
	ctx context.Context,
	actor app.Actor,
	documentID string,
) (DocumentViewAccess, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return DocumentViewAccessNone, err
	}
	if r == nil || r.db == nil {
		return DocumentViewAccessNone, store.ErrNilDB
	}
	if strings.TrimSpace(documentID) == "" || strings.TrimSpace(actor.UserID) == "" {
		return DocumentViewAccessNone, nil
	}

	var meta struct {
		UserID      string
		Visibility  string
		WorkspaceID string
	}
	err := r.db.QueryRowContext(ctx, documentPageMetaSQL, documentID).Scan(
		&meta.UserID,
		&meta.Visibility,
		&meta.WorkspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DocumentViewAccessNone, nil
	}
	if err != nil {
		return DocumentViewAccessNone, fmt.Errorf(
			"knowledge/wiring: load document view meta: %w", err,
		)
	}

	actorWorkspace := strings.TrimSpace(actor.WorkspaceID)
	if meta.WorkspaceID == "" {
		if actorWorkspace != "" {
			return DocumentViewAccessNone, nil
		}
		if meta.UserID == actor.UserID {
			return DocumentViewAccessAllowed, nil
		}
		return DocumentViewAccessNone, nil
	}
	if actorWorkspace != meta.WorkspaceID {
		return DocumentViewAccessNone, nil
	}

	codes, active, err := loadActiveWorkspacePermissionCodes(
		ctx, r.db, meta.WorkspaceID, actor.UserID, r.now,
	)
	if err != nil {
		return DocumentViewAccessNone, err
	}
	membership := identity.MembershipStateNonMember
	if active {
		membership = identity.MembershipStateActive
	}

	// getDocumentForViewer calls canViewDocumentContent with
	// effectiveAccessLevel='view', so once visibility and RBAC capability pass,
	// view is always satisfied. Passing AccessView as the General Access level
	// mirrors that shortcut without reading resource_permissions; private
	// visibility is still enforced by the evaluator before this branch.
	general := identity.AccessView
	decision := r.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{
			UserID:          actor.UserID,
			PermissionCodes: codes,
		},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: meta.WorkspaceID,
			Membership:  identity.WorkspaceMembership{State: membership},
		},
		Resource: identity.ResourceMeta{
			Type:        identity.ResourceDocument,
			ID:          documentID,
			OwnerID:     meta.UserID,
			WorkspaceID: meta.WorkspaceID,
			Visibility:  identity.ResourceVisibility(meta.Visibility),
		},
		Action:        identity.ActionView,
		GeneralAccess: &general,
	})
	if !decision.Allowed {
		return DocumentViewAccessDenied, nil
	}
	return DocumentViewAccessAllowed, nil
}

// IsActiveWorkspaceMember reports whether actor is an active member of the
// actor's workspace scope. Personal scope (empty workspace) returns false: the
// helper is intended for workspace-scoped API paths.
func (r *DocumentViewAccessResolver) IsActiveWorkspaceMember(
	ctx context.Context,
	actor app.Actor,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if r == nil || r.db == nil {
		return false, store.ErrNilDB
	}
	workspaceID := strings.TrimSpace(actor.WorkspaceID)
	if workspaceID == "" || strings.TrimSpace(actor.UserID) == "" {
		return false, nil
	}
	_, active, err := loadActiveWorkspacePermissionCodes(
		ctx, r.db, workspaceID, actor.UserID, r.now,
	)
	if err != nil {
		return false, err
	}
	return active, nil
}
