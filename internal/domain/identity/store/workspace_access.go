package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ActiveWorkspaceRole returns the caller's active membership role in the
// workspace. found is false when no non-deleted membership row exists.
func ActiveWorkspaceRole(ctx context.Context, db *sql.DB, userID, workspaceID string) (role string, found bool, err error) {
	if db == nil {
		return "", false, ErrNilDB
	}
	if err := dataContextError("read active workspace role", ctx); err != nil {
		return "", false, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	userID = strings.TrimSpace(userID)
	if workspaceID == "" || userID == "" {
		return "", false, fmt.Errorf("%w: workspace id and user id are required", ErrDataInvalidArgument)
	}

	var value sql.NullString
	err = db.QueryRowContext(ctx, `SELECT wm.role
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapStoreDataError("read active workspace role", ctx, err)
	}
	if !value.Valid {
		return "", true, nil
	}
	return value.String, true, nil
}
