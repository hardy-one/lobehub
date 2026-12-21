package wiring

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// DocumentActionDecision is the outcome of evaluating one resource action
// (transfer / changeVisibility / delete / ...) on a document, mirroring
// canPerformResourceAction + getResourceMeta in the baseline
// resourcePermission service.
type DocumentActionDecision struct {
	// Exists is true when the document row is live and belongs to the actor's
	// workspace (missing/trashed/cross-workspace rows return NotFound in the
	// baseline assert helper).
	Exists  bool
	Allowed bool
}

type documentResourceMeta struct {
	UserID      string
	Visibility  string
	WorkspaceID string
}

const documentResourceMetaSQL = `
SELECT
    user_id,
    COALESCE(visibility, '')::text AS visibility,
    COALESCE(workspace_id, '')::text AS workspace_id
FROM documents
WHERE id = $1
  AND is_deleted IS NOT TRUE
LIMIT 1
`

// DocumentResourceAccess evaluates resource actions on documents using the
// identity PermissionEvaluator and the workspace's RBAC / general access /
// collaborator rows, matching getResourceMeta + canPerformResourceAction.
type DocumentResourceAccess struct {
	db        *sql.DB
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// DocumentResourceAccessOption customizes a DocumentResourceAccess.
type DocumentResourceAccessOption func(*DocumentResourceAccess)

// WithDocumentResourceAccessClock overrides the RBAC expiry clock.
func WithDocumentResourceAccessClock(now func() time.Time) DocumentResourceAccessOption {
	return func(r *DocumentResourceAccess) {
		if now != nil {
			r.now = now
		}
	}
}

// NewDocumentResourceAccess builds the evaluator over db.
func NewDocumentResourceAccess(
	db *sql.DB,
	opts ...DocumentResourceAccessOption,
) *DocumentResourceAccess {
	access := &DocumentResourceAccess{
		db:        db,
		evaluator: identity.NewPermissionEvaluator(),
		now:       time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(access)
		}
	}
	return access
}

// CheckDocumentAction resolves whether actor may perform action on documentID
// within its workspace scope. In personal scope it evaluates against the
// personal ownership rules (only the owner is allowed).
func (r *DocumentResourceAccess) CheckDocumentAction(
	ctx context.Context,
	actor app.Actor,
	documentID string,
	action identity.Action,
) (DocumentActionDecision, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return DocumentActionDecision{}, err
	}
	if r == nil || r.db == nil {
		return DocumentActionDecision{}, store.ErrNilDB
	}
	if strings.TrimSpace(documentID) == "" || strings.TrimSpace(actor.UserID) == "" {
		return DocumentActionDecision{}, nil
	}

	var meta documentResourceMeta
	err := r.db.QueryRowContext(ctx, documentResourceMetaSQL, documentID).Scan(
		&meta.UserID, &meta.Visibility, &meta.WorkspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DocumentActionDecision{}, nil
	}
	if err != nil {
		return DocumentActionDecision{}, err
	}

	actorWorkspace := strings.TrimSpace(actor.WorkspaceID)
	if meta.WorkspaceID == "" {
		if actorWorkspace != "" {
			return DocumentActionDecision{}, nil
		}
		decision := r.evaluator.Evaluate(identity.PermissionRequest{
			Actor: identity.Actor{UserID: actor.UserID},
			Resource: identity.ResourceMeta{
				Type:       identity.ResourceDocument,
				ID:         documentID,
				OwnerID:    meta.UserID,
				Visibility: identity.ResourceVisibility(meta.Visibility),
			},
			Action: action,
		})
		return DocumentActionDecision{Exists: true, Allowed: decision.Allowed}, nil
	}

	if actorWorkspace != meta.WorkspaceID {
		return DocumentActionDecision{}, nil
	}

	codes, active, err := loadActiveWorkspacePermissionCodes(
		ctx, r.db, meta.WorkspaceID, actor.UserID, r.now,
	)
	if err != nil {
		return DocumentActionDecision{}, err
	}
	general, err := loadGeneralAccessLevel(
		ctx, r.db, meta.WorkspaceID, app.ResourceTypeDocument, documentID,
	)
	if err != nil {
		return DocumentActionDecision{}, err
	}
	grant, err := loadCollaboratorGrant(
		ctx, r.db, meta.WorkspaceID, app.ResourceTypeDocument, documentID, actor.UserID,
	)
	if err != nil {
		return DocumentActionDecision{}, err
	}
	membership := identity.MembershipStateNonMember
	if active {
		membership = identity.MembershipStateActive
	}
	var primaryOwnerID string
	if ownerErr := r.db.QueryRowContext(
		ctx, `SELECT COALESCE(primary_owner_id, '') FROM workspaces WHERE id = $1`, meta.WorkspaceID,
	).Scan(&primaryOwnerID); ownerErr != nil && !errors.Is(ownerErr, sql.ErrNoRows) {
		return DocumentActionDecision{}, ownerErr
	}
	decision := r.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{
			UserID:          actor.UserID,
			PermissionCodes: codes,
		},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: meta.WorkspaceID,
			Membership: identity.WorkspaceMembership{
				State:          membership,
				IsPrimaryOwner: primaryOwnerID == actor.UserID,
			},
		},
		Resource: identity.ResourceMeta{
			Type:        identity.ResourceDocument,
			ID:          documentID,
			OwnerID:     meta.UserID,
			WorkspaceID: meta.WorkspaceID,
			Visibility:  identity.ResourceVisibility(meta.Visibility),
		},
		Action:            action,
		GeneralAccess:     general,
		CollaboratorGrant: grant,
	})
	return DocumentActionDecision{Exists: true, Allowed: decision.Allowed}, nil
}
