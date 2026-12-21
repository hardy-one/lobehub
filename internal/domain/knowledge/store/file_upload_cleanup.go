package store

import (
	"context"
	"database/sql"
	"time"
)

// FileUploadCleanupScope identifies one user/workspace scope that has an
// expired upload reservation, a stale cleaning lease or terminal rows past
// retention and therefore needs a cleanup tick.
type FileUploadCleanupScope struct {
	UserID      string
	WorkspaceID string
}

// FileUploadCleanupScopeQuery configures ListFileUploadCleanupScopes. Zero
// durations use DefaultFileUploadCleanupLease / DefaultFileUploadTerminalRetention;
// zero or negative Limit defaults to 1000.
type FileUploadCleanupScopeQuery struct {
	Now               time.Time
	CleanupLease      time.Duration
	TerminalRetention time.Duration
	Limit             int
}

// ListFileUploadCleanupScopes returns distinct caller scopes with rows
// eligible for one cleanup tick, mirroring the baseline global
// sweepFileUploads scope. It is read-only and idempotent; each returned scope
// is swept with FileUploadStore.ClaimExpired and DeleteTerminal.
func ListFileUploadCleanupScopes(
	ctx context.Context,
	db *sql.DB,
	query FileUploadCleanupScopeQuery,
) ([]FileUploadCleanupScope, error) {
	if db == nil {
		return nil, ErrNilDB
	}
	lease := query.CleanupLease
	if lease <= 0 {
		lease = DefaultFileUploadCleanupLease
	}
	retention := query.TerminalRetention
	if retention <= 0 {
		retention = DefaultFileUploadTerminalRetention
	}
	now := query.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 1000
	}
	if limit > 1000 {
		limit = 1000
	}

	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT user_id, workspace_id
		FROM file_uploads
		WHERE (status = 'active' AND expires_at <= $1)
		   OR (status = 'cleaning' AND updated_at <= $2)
		   OR (status IN ('settled', 'released', 'expired') AND updated_at <= $3)
		ORDER BY user_id ASC, workspace_id ASC NULLS FIRST
		LIMIT $4`,
		now, now.Add(-lease), now.Add(-retention), limit,
	)
	if err != nil {
		return nil, mapWriteError("list upload cleanup scopes", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	scopes := make([]FileUploadCleanupScope, 0)
	for rows.Next() {
		var (
			userID      string
			workspaceID sql.NullString
		)
		if scanErr := rows.Scan(&userID, &workspaceID); scanErr != nil {
			return nil, mapWriteError("scan upload cleanup scope", ctx, scanErr)
		}
		scopes = append(scopes, FileUploadCleanupScope{
			UserID:      userID,
			WorkspaceID: workspaceID.String,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, mapWriteError("iterate upload cleanup scopes", ctx, err)
	}
	return scopes, nil
}
