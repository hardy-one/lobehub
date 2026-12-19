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

var _ app.WorkspacePermissionsReader = (*WorkspacePermissionsReader)(nil)

// ErrInvalidWorkspacePermissionsParams is returned when
// GetWorkspaceUsersPermissions cannot resolve the requested workspace scope.
var ErrInvalidWorkspacePermissionsParams = errors.New("knowledge/wiring: invalid workspace permissions parameters")

// activeMembershipSQL mirrors db/queries/identity/membership.sql
// GetWorkspaceMembership and RbacModel.loadWorkspacePermissions: an active
// member is a workspace_members row joined with its workspace whose
// deleted_at is NULL.
const activeMembershipSQL = `
SELECT
    wm.role::text,
    w.primary_owner_id
FROM workspace_members AS wm
INNER JOIN workspaces AS w ON w.id = wm.workspace_id
WHERE wm.workspace_id = $1
  AND wm.user_id = $2
  AND wm.deleted_at IS NULL
LIMIT 1
`

// globalPermissionCodesSQL mirrors db/queries/identity/rbac.sql
// ListEffectivePermissionCodes with a non-empty workspace scope (only
// globally scoped assignments rbac_user_roles.workspace_id IS NULL) and the
// baseline RbacModel.loadWorkspacePermissions filters.
const globalPermissionCodesSQL = `
SELECT code
FROM (
    SELECT DISTINCT p.code::text AS code
    FROM rbac_user_roles AS ur
    INNER JOIN rbac_roles AS r ON r.id = ur.role_id
    INNER JOIN rbac_role_permissions AS rp ON rp.role_id = r.id
    INNER JOIN rbac_permissions AS p ON p.id = rp.permission_id
    WHERE ur.user_id = $1::text
      AND ur.workspace_id IS NULL
      AND r.is_active = true
      AND p.is_active = true
      AND (
          ur.expires_at IS NULL
          OR ur.expires_at > $2::timestamptz
      )
) AS effective_codes
ORDER BY code COLLATE "C"
`

// WorkspacePermissionsReaderOption customizes a WorkspacePermissionsReader.
type WorkspacePermissionsReaderOption func(*WorkspacePermissionsReader)

// WithWorkspacePermissionsClock overrides the clock used to evaluate RBAC
// assignment expiry (default time.Now). A nil clock keeps the default.
func WithWorkspacePermissionsClock(now func() time.Time) WorkspacePermissionsReaderOption {
	return func(r *WorkspacePermissionsReader) {
		if now != nil {
			r.now = now
		}
	}
}

// WorkspacePermissionsReader adapts RbacModel.getWorkspaceUsersPermissions to
// app.WorkspacePermissionsReader using the identity store membership/RBAC
// queries and the in-code workspace role matrix.
//
// The adapter is bound to one request actor scope; it refuses to read a
// workspace other than the actor's. It is immutable after construction and
// safe for concurrent use.
type WorkspacePermissionsReader struct {
	db    *sql.DB
	scope app.Actor
	now   func() time.Time
}

// NewWorkspacePermissionsReader builds a workspace permissions reader for
// actor's request scope. The actor's WorkspaceID is the required workspace
// scope.
func NewWorkspacePermissionsReader(
	db *sql.DB,
	actor app.Actor,
	opts ...WorkspacePermissionsReaderOption,
) *WorkspacePermissionsReader {
	reader := &WorkspacePermissionsReader{
		db:    db,
		scope: actor,
		now:   time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(reader)
		}
	}
	return reader
}

// GetWorkspaceUsersPermissions resolves the effective permission codes of each
// requested user in the workspace. Active members receive their built-in role
// matrix codes unioned with their active, unexpired globally-scoped RBAC
// grants; non-members only receive global RBAC grants and are omitted when
// RequireMembership is true. Duplicate user ids are collapsed and an empty
// UserIDs slice returns an empty map.
func (r *WorkspacePermissionsReader) GetWorkspaceUsersPermissions(
	ctx context.Context,
	params app.WorkspaceUsersPermissionsParams,
) (map[string][]string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || r.db == nil {
		return nil, store.ErrNilDB
	}

	userIDs := uniqueUserIDs(params.UserIDs)
	if len(userIDs) == 0 {
		return map[string][]string{}, nil
	}

	workspaceID := strings.TrimSpace(params.WorkspaceID)
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: workspace ID is required", ErrInvalidWorkspacePermissionsParams)
	}
	scopeWorkspaceID := strings.TrimSpace(r.scope.WorkspaceID)
	if scopeWorkspaceID == "" {
		return nil, fmt.Errorf(
			"%w: actor workspace scope is required", ErrInvalidWorkspacePermissionsParams,
		)
	}
	if scopeWorkspaceID != workspaceID {
		return nil, fmt.Errorf(
			"%w: workspace %q does not match actor scope %q",
			ErrInvalidWorkspacePermissionsParams,
			workspaceID,
			scopeWorkspaceID,
		)
	}

	now := time.Now()
	if r.now != nil {
		now = r.now()
	}

	out := make(map[string][]string, len(userIDs))
	for _, userID := range userIDs {
		isMember := false
		rawRole := ""
		isPrimaryOwner := false

		var role string
		var primaryOwnerID string
		err := r.db.QueryRowContext(
			ctx, activeMembershipSQL, workspaceID, userID,
		).Scan(&role, &primaryOwnerID)
		switch {
		case err == nil:
			isMember = true
			rawRole = role
			isPrimaryOwner = primaryOwnerID == userID
		case errors.Is(err, sql.ErrNoRows):
			// Non-member (or removed member): no role matrix codes, global DB
			// grants still apply.
		default:
			return nil, fmt.Errorf(
				"knowledge/wiring: load workspace membership for %q: %w", userID, err,
			)
		}
		if params.RequireMembership && !isMember {
			continue
		}

		dbCodes, err := r.effectivePermissionCodes(ctx, userID, now)
		if err != nil {
			return nil, fmt.Errorf(
				"knowledge/wiring: load effective permission codes for %q: %w", userID, err,
			)
		}
		grants := make([]identity.PermissionGrant, len(dbCodes))
		for i, code := range dbCodes {
			grants[i] = identity.PermissionGrant{
				Code:             code,
				RoleActive:       true,
				PermissionActive: true,
			}
		}
		out[userID] = identity.ResolveWorkspacePermissionCodes(
			rawRole, isPrimaryOwner, grants, now,
		)
	}
	return out, nil
}

func (r *WorkspacePermissionsReader) effectivePermissionCodes(
	ctx context.Context,
	userID string,
	at time.Time,
) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, globalPermissionCodesSQL, userID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return codes, nil
}

// uniqueUserIDs deduplicates requested user ids in request order. An explicit
// empty-string id is preserved because the baseline keeps it as a non-member
// map key when RequireMembership is false.
func uniqueUserIDs(userIDs []string) []string {
	if len(userIDs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(userIDs))
	out := make([]string, 0, len(userIDs))
	for _, userID := range userIDs {
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		out = append(out, userID)
	}
	return out
}
