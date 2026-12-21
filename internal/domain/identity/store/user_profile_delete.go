package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

// ErrAuthPendingTransfer is returned when account deletion is blocked because
// a pending agent transfer backfill still references the user (baseline
// AGENT_TRANSFER_PENDING_OWNER_DELETE).
var ErrAuthPendingTransfer = errors.New("identity/store: account deletion blocked by a pending transfer")

// Delete deletes the caller's public.users row and applies the baseline
// account-deletion cleanups in one transaction: share-visitor topics authored
// by the user (topics.sender_id), personal/agent channels and digest channel
// messages, personal account pools and task labels, project environments,
// OIDC client artifacts, caller-owned verifications (heuristic ownership) and
// the users cascade (accounts, auth_sessions, passkey, two_factor, favorites,
// notifications, resource permissions, OIDC user rows).
func (s *UserProfileStore) Delete(ctx context.Context) (bool, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return false, err
	}
	if err := authContextError("delete user profile", ctx); err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapAuthDBError("begin delete user profile", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var email sql.NullString
	err = tx.QueryRowContext(ctx,
		`SELECT email FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapAuthDBError("lock user profile for delete", ctx, err)
	}

	var pendingTransfer bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM agent_history_jobs
		WHERE status = 'pending' AND type = 'transfer'
		  AND (source_user_id = $1 OR target_user_id = $1)
	)`, userID).Scan(&pendingTransfer); err != nil {
		return false, mapAuthDBError("check pending user transfers", ctx, err)
	}
	if pendingTransfer {
		return false, ErrAuthPendingTransfer
	}

	statements := []struct {
		op    string
		query string
	}{
		{"delete user goals", `DELETE FROM goals WHERE user_id = $1`},
		{"delete share-visitor topics", `DELETE FROM topics WHERE sender_id = $1`},
		{"delete personal channels", `DELETE FROM channels
			WHERE user_id = $1 AND (workspace_id IS NULL OR agent_id IS NOT NULL)`},
		{"delete channel digests", `DELETE FROM channel_messages
			WHERE user_id = $1 AND kind = 'digest'`},
		{"delete personal account pools", `DELETE FROM agent_account_pools
			WHERE user_id = $1 AND workspace_id IS NULL`},
		{"delete personal task labels", `DELETE FROM task_labels
			WHERE user_id = $1 AND workspace_id IS NULL`},
		{"release shared project environments", `UPDATE environments e
			SET user_id = p.user_id, updated_at = now()
			FROM projects p
			WHERE e.project_id = p.id AND e.user_id = $1 AND p.user_id <> $1`},
		{"delete project environment links", `DELETE FROM project_environments
			WHERE environment_id IN (
				SELECT e.id FROM environments e
				WHERE e.project_id IS NOT NULL AND e.user_id = $1
				  AND NOT EXISTS (
					SELECT 1 FROM environment_instances i WHERE i.environment_id = e.id
				  )
			)`},
		{"delete unbuilt personal environments", `DELETE FROM environments
			WHERE id IN (
				SELECT e.id FROM environments e
				WHERE e.project_id IS NOT NULL AND e.user_id = $1
				  AND NOT EXISTS (
					SELECT 1 FROM environment_instances i WHERE i.environment_id = e.id
				  )
			)`},
		{"delete owned oidc device codes", `DELETE FROM oidc_device_codes
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc authorization codes", `DELETE FROM oidc_authorization_codes
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc access tokens", `DELETE FROM oidc_access_tokens
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc refresh tokens", `DELETE FROM oidc_refresh_tokens
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc grants", `DELETE FROM oidc_grants
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc consents", `DELETE FROM oidc_consents
			WHERE client_id IN (SELECT id FROM oidc_clients WHERE user_id = $1)`},
		{"delete owned oidc sessions", `DELETE FROM oidc_sessions WHERE user_id = $1`},
	}
	// Release reassigned environments first, then remove unbuilt environment
	// links and rows before the users cascade takes the projects.
	for _, item := range statements {
		if _, err := tx.ExecContext(ctx, item.query, userID); err != nil {
			return false, mapAuthDBError(item.op, ctx, err)
		}
	}

	// public.verifications has no user_id column; mirror the documented
	// ownership heuristic and delete matching rows explicitly.
	ownerEmail := email.String
	rows, err := tx.QueryContext(ctx, `SELECT id, identifier, value FROM verifications
		WHERE value = $1
		   OR position($1 in identifier) > 0
		   OR ($2 <> '' AND (
			position(lower($2) in lower(identifier)) > 0 OR
			position(lower($2) in lower(value)) > 0
		   ))`, userID, ownerEmail)
	if err != nil {
		return false, mapAuthDBError("load user verifications", ctx, err)
	}
	verificationIDs := make([]string, 0)
	for rows.Next() {
		var id, identifier, value string
		if scanErr := rows.Scan(&id, &identifier, &value); scanErr != nil {
			rows.Close()
			return false, mapAuthDBError("scan user verification", ctx, scanErr)
		}
		if core.VerificationOwnedBy(identifier, value, userID, ownerEmail) {
			verificationIDs = append(verificationIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, mapAuthDBError("iterate user verifications", ctx, err)
	}
	rows.Close()
	if len(verificationIDs) > 0 {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM verifications WHERE id = ANY($1::text[])`, verificationIDs); err != nil {
			return false, mapAuthDBError("delete user verifications", ctx, err)
		}
	}

	result, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, userID)
	if err != nil {
		return false, mapAuthDBError("delete user profile", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("delete user profile", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapAuthDBError("commit delete user profile", ctx, err)
	}
	return affected > 0, nil
}
