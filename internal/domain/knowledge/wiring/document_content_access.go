package wiring

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

var _ app.DocumentContentAccessChecker = (*DocumentContentAccessChecker)(nil)

// DocumentContentAccessChecker adapts canViewDocumentContent in
// apps/server/src/services/documentAccess/index.ts:14-35. It re-checks whether
// one mention recipient can view a document and then applies the restricted
// knowledge-base content rule.
//
// The adapter is immutable after construction and safe for concurrent use.
type DocumentContentAccessChecker struct {
	db        *sql.DB
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// DocumentContentAccessOption customizes a DocumentContentAccessChecker.
type DocumentContentAccessOption func(*DocumentContentAccessChecker)

// WithDocumentContentAccessClock overrides the clock used to evaluate RBAC
// assignment expiry when GrantedPermissions is nil (default time.Now). A nil
// clock keeps the default.
func WithDocumentContentAccessClock(now func() time.Time) DocumentContentAccessOption {
	return func(c *DocumentContentAccessChecker) {
		if now != nil {
			c.now = now
		}
	}
}

// NewDocumentContentAccessChecker builds a document content access checker
// over db.
func NewDocumentContentAccessChecker(
	db *sql.DB,
	opts ...DocumentContentAccessOption,
) *DocumentContentAccessChecker {
	checker := &DocumentContentAccessChecker{
		db:        db,
		evaluator: identity.NewPermissionEvaluator(),
		now:       time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(checker)
		}
	}
	return checker
}

// CanViewDocumentContent mirrors canViewDocumentContent:
//   - evaluate `view` on the document with effectiveAccessLevel=view through
//     the identity PermissionEvaluator using the supplied granted permissions,
//     meta, user and workspace; a deny returns (false, nil);
//   - then run the restricted knowledge-base check for resourceID; a FORBIDDEN
//     refusal returns (false, nil) while any other error is propagated.
//
// Grant semantics follow the baseline nullish check: a non-nil (including empty)
// GrantedPermissions slice is trusted as the caller's resolved codes; a nil
// slice resolves active membership plus role/global codes from PostgreSQL.
func (c *DocumentContentAccessChecker) CanViewDocumentContent(
	ctx context.Context,
	params app.CanViewDocumentContentParams,
) (bool, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if c == nil || c.db == nil {
		return false, store.ErrNilDB
	}

	workspaceID := strings.TrimSpace(params.WorkspaceID)
	if workspaceID == "" {
		return false, nil
	}
	if strings.TrimSpace(params.Meta.WorkspaceID) != workspaceID {
		return false, nil
	}

	var (
		codes      []string
		membership = identity.MembershipStateActive
	)
	if params.GrantedPermissions == nil {
		loaded, active, err := loadActiveWorkspacePermissionCodes(
			ctx, c.db, workspaceID, params.UserID, c.now,
		)
		if err != nil {
			return false, err
		}
		codes = loaded
		if !active {
			membership = identity.MembershipStateNonMember
		}
	} else {
		codes = params.GrantedPermissions
	}

	decision := c.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{
			UserID:          params.UserID,
			PermissionCodes: codes,
		},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: workspaceID,
			Membership:  identity.WorkspaceMembership{State: membership},
		},
		Resource: identity.ResourceMeta{
			Type:        identity.ResourceDocument,
			ID:          params.ResourceID,
			OwnerID:     params.Meta.UserID,
			WorkspaceID: workspaceID,
			Visibility:  identity.ResourceVisibility(params.Meta.Visibility),
		},
		Action: identity.ActionView,
	})
	if !decision.Allowed {
		return false, nil
	}

	err := assertContentsNotInRestrictedKB(
		ctx,
		c.db,
		c.now,
		app.Actor{UserID: params.UserID, WorkspaceID: workspaceID},
		[]string{params.ResourceID},
	)
	if err != nil {
		if app.IsForbidden(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
