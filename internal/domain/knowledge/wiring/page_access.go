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

// PageAccess mirrors resolvePageAccess in
// apps/server/src/services/pageCollab/index.ts.
type PageAccess string

const (
	PageAccessNone PageAccess = "none"
	PageAccessView PageAccess = "view"
	PageAccessEdit PageAccess = "edit"
)

const documentPageMetaSQL = `
SELECT
    user_id,
    COALESCE(visibility, '')::text AS visibility,
    COALESCE(workspace_id, '')::text AS workspace_id
FROM documents
WHERE id = $1
  AND is_deleted IS NOT TRUE
LIMIT 1
`

// PageAccessResolverOption customizes a PageAccessResolver.
type PageAccessResolverOption func(*PageAccessResolver)

// WithPageAccessClock overrides the clock used to evaluate RBAC assignment
// expiry (default time.Now). A nil clock keeps the default.
func WithPageAccessClock(now func() time.Time) PageAccessResolverOption {
	return func(r *PageAccessResolver) {
		if now != nil {
			r.now = now
		}
	}
}

// PageAccessResolver adapts resolvePageAccess (pageCollab/index.ts:51-75) to
// PostgreSQL + the identity PermissionEvaluator. The resource row is read
// without caller scoping (authorization is applied by the evaluator), matching
// getResourceMeta(db, 'document', documentId).
type PageAccessResolver struct {
	db        *sql.DB
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// NewPageAccessResolver builds a page access resolver over db.
func NewPageAccessResolver(
	db *sql.DB,
	opts ...PageAccessResolverOption,
) *PageAccessResolver {
	resolver := &PageAccessResolver{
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

// CanEditPage reports whether actor may edit the page at documentID. It is
// true only when ResolvePageAccess returns PageAccessEdit.
func (r *PageAccessResolver) CanEditPage(
	ctx context.Context,
	actor app.Actor,
	documentID string,
) (bool, error) {
	access, err := r.ResolvePageAccess(ctx, actor, documentID)
	if err != nil {
		return false, err
	}
	return access == PageAccessEdit, nil
}

// ResolvePageAccess mirrors resolvePageAccess:
//   - missing/trashed document -> none;
//   - personal document (documents.workspace_id IS NULL) -> edit for its
//     creator, none for anyone else;
//   - workspace document -> evaluate `edit` then `view` through the identity
//     PermissionEvaluator using the caller's active workspace permission codes,
//     the workspace-wide general access level and the collaborator grant.
//
// A caller carrying a workspace scope only resolves documents in that
// workspace; a caller in personal scope only resolves personal documents.
func (r *PageAccessResolver) ResolvePageAccess(
	ctx context.Context,
	actor app.Actor,
	documentID string,
) (PageAccess, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return PageAccessNone, err
	}
	if r == nil || r.db == nil {
		return PageAccessNone, store.ErrNilDB
	}
	if strings.TrimSpace(documentID) == "" || strings.TrimSpace(actor.UserID) == "" {
		return PageAccessNone, nil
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
		return PageAccessNone, nil
	}
	if err != nil {
		return PageAccessNone, fmt.Errorf("knowledge/wiring: load document page meta: %w", err)
	}

	actorWorkspace := strings.TrimSpace(actor.WorkspaceID)
	if meta.WorkspaceID == "" {
		if actorWorkspace != "" {
			return PageAccessNone, nil
		}
		if meta.UserID == actor.UserID {
			return PageAccessEdit, nil
		}
		return PageAccessNone, nil
	}
	if actorWorkspace != meta.WorkspaceID {
		return PageAccessNone, nil
	}

	codes, active, err := loadActiveWorkspacePermissionCodes(
		ctx, r.db, meta.WorkspaceID, actor.UserID, r.now,
	)
	if err != nil {
		return PageAccessNone, err
	}
	general, err := loadGeneralAccessLevel(
		ctx, r.db, meta.WorkspaceID, app.ResourceTypeDocument, documentID,
	)
	if err != nil {
		return PageAccessNone, err
	}
	grant, err := loadCollaboratorGrant(
		ctx, r.db, meta.WorkspaceID, app.ResourceTypeDocument, documentID, actor.UserID,
	)
	if err != nil {
		return PageAccessNone, err
	}

	membership := identity.MembershipStateNonMember
	if active {
		membership = identity.MembershipStateActive
	}
	request := identity.PermissionRequest{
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
		GeneralAccess:     general,
		CollaboratorGrant: grant,
	}

	request.Action = identity.ActionEdit
	if r.evaluator.Evaluate(request).Allowed {
		return PageAccessEdit, nil
	}
	request.Action = identity.ActionView
	if r.evaluator.Evaluate(request).Allowed {
		return PageAccessView, nil
	}
	return PageAccessNone, nil
}
