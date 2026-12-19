// Workspace access store: PostgreSQL-backed implementation of
// authn.WorkspaceAccessPort.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
)

// ErrNilWorkspaceAccess is returned by methods called on a nil *WorkspaceAccess.
var ErrNilWorkspaceAccess = errors.New("authn/store: nil workspace access store")

// activeWorkspaceMembershipQuery matches the baseline membership check
// (packages/database/src/models/workspace.ts:68-73 and
// packages/openapi/src/middleware/workspace.ts:110-118): an active
// (deleted_at IS NULL) workspace_members row whose workspace exists.
//
// Parameters: $1 = user_id, $2 = workspace_id, matching the
// authn.WorkspaceAccessPort parameter order (userID, workspaceID).
const activeWorkspaceMembershipQuery = `
SELECT EXISTS (
	SELECT 1
	FROM workspace_members AS wm
	INNER JOIN workspaces AS w ON w.id = wm.workspace_id
	WHERE wm.user_id = $1
		AND wm.workspace_id = $2
		AND wm.deleted_at IS NULL
)`

// WorkspaceAccess implements authn.WorkspaceAccessPort against PostgreSQL.
//
// It is immutable after construction and safe for concurrent use; all state is
// the caller-provided *sql.DB pool. Queries are parameterized and errors never
// include the DSN, bind parameters or other sensitive values.
type WorkspaceAccess struct {
	db *sql.DB
}

var _ authn.WorkspaceAccessPort = (*WorkspaceAccess)(nil)

// NewWorkspaceAccess builds the SQL-backed workspace access port.
// A nil db is rejected with ErrNilDB.
func NewWorkspaceAccess(db *sql.DB) (*WorkspaceAccess, error) {
	if db == nil {
		return nil, ErrNilDB
	}
	return &WorkspaceAccess{db: db}, nil
}

// HasActiveWorkspaceMembership reports whether userID holds an active
// (deleted_at IS NULL) workspace_members row for workspaceID, joined to an
// existing workspaces row. The baseline getActiveWorkspaceMembershipRole
// inner-joins workspaces, so a membership without a workspace (defensive
// against orphan rows) is not active here either.
//
// Blank/whitespace userID or workspaceID returns (false, nil) without
// querying, matching the verifier's fail-closed boolean semantics. IDs are
// never trimmed or interpolated; non-blank values are passed as bind
// parameters verbatim.
//
// Context cancellation and deadlines propagate through QueryRowContext; DB and
// scan errors are wrapped with %w and sanitized (no DSN or ID values).
func (w *WorkspaceAccess) HasActiveWorkspaceMembership(
	ctx context.Context,
	userID, workspaceID string,
) (bool, error) {
	if w == nil {
		return false, ErrNilWorkspaceAccess
	}
	if w.db == nil {
		return false, ErrNilDB
	}
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" {
		return false, nil
	}

	var active bool
	if err := w.db.QueryRowContext(
		ctx,
		activeWorkspaceMembershipQuery,
		userID,
		workspaceID,
	).Scan(&active); err != nil {
		return false, fmt.Errorf("authn/store: query active workspace membership: %w", err)
	}
	return active, nil
}

// CanUseWorkspaceAPIKeys mirrors the baseline constant entitlement
// `canUseWorkspaceApiKeys = async (_workspaceId) => true`
// (packages/business-server/src/workspaceApiKey.ts:1). It never touches the
// database and always returns (true, nil), including for empty/nonexistent
// workspace IDs and canceled contexts. The method stays on the port so a
// future per-workspace entitlement (plan/feature flag) can replace the
// constant without changing the verifier.
func (w *WorkspaceAccess) CanUseWorkspaceAPIKeys(
	_ context.Context,
	_ string,
) (bool, error) {
	return true, nil
}
