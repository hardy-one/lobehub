package store

import (
	"context"
	"fmt"
)

// OAuthCleanupResult reports the expired rows deleted by
// OAuthServerStore.CleanupExpired, grouped by artifact table.
type OAuthCleanupResult struct {
	AuthorizationCodesDeleted int64
	AccessTokensDeleted       int64
	RefreshTokensDeleted      int64
	GrantsDeleted             int64
	ConsentsDeleted           int64
	InteractionsDeleted       int64
	SessionsDeleted           int64
	DeviceCodesDeleted        int64
	TotalDeleted              int64
}

// CleanupExpired hard-deletes expired authorization-server artifacts at the
// store clock in one transaction. User-owned rows are pinned to the actor user
// and the visible client workspace scope. oidc_interactions has no owner
// column, so only rows that are already expired (and therefore unusable by
// anyone) are removed.
func (s *OAuthServerStore) CleanupExpired(ctx context.Context) (*OAuthCleanupResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("cleanup expired oauth artifacts", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin cleanup expired oauth artifacts", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	result := &OAuthCleanupResult{}
	deleteCount := func(op, query string, args ...any) (int64, error) {
		res, execErr := tx.ExecContext(ctx, query, args...)
		if execErr != nil {
			return 0, mapStoreDataError(op, ctx, execErr)
		}
		affected, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return 0, mapStoreDataError(op, ctx, rowsErr)
		}
		return affected, nil
	}

	queries := []struct {
		op        string
		query     string
		dest      *int64
		usesActor bool
	}{
		{
			op:        "cleanup expired authorization codes",
			query:     `DELETE FROM oidc_authorization_codes WHERE user_id = $1 AND expires_at <= $2`,
			dest:      &result.AuthorizationCodesDeleted,
			usesActor: true,
		},
		{
			op:        "cleanup expired access tokens",
			query:     `DELETE FROM oidc_access_tokens WHERE user_id = $1 AND expires_at <= $2`,
			dest:      &result.AccessTokensDeleted,
			usesActor: true,
		},
		{
			op:        "cleanup expired refresh tokens",
			query:     `DELETE FROM oidc_refresh_tokens WHERE user_id = $1 AND expires_at <= $2`,
			dest:      &result.RefreshTokensDeleted,
			usesActor: true,
		},
		{
			op:        "cleanup expired grants",
			query:     `DELETE FROM oidc_grants WHERE user_id = $1 AND expires_at <= $2`,
			dest:      &result.GrantsDeleted,
			usesActor: true,
		},
		{
			op: "cleanup expired consents",
			query: `DELETE FROM oidc_consents
				WHERE user_id = $1 AND expires_at IS NOT NULL AND expires_at <= $2`,
			dest:      &result.ConsentsDeleted,
			usesActor: true,
		},
		{
			op:    "cleanup expired interactions",
			query: `DELETE FROM oidc_interactions WHERE expires_at <= $1`,
			dest:  &result.InteractionsDeleted,
		},
		{
			op:        "cleanup expired oauth sessions",
			query:     `DELETE FROM oidc_sessions WHERE user_id = $1 AND expires_at <= $2`,
			dest:      &result.SessionsDeleted,
			usesActor: true,
		},
	}
	for _, item := range queries {
		var (
			count int64
			err   error
		)
		if item.usesActor {
			count, err = deleteCount(item.op, item.query, s.userID, now)
		} else {
			count, err = deleteCount(item.op, item.query, now)
		}
		if err != nil {
			return nil, err
		}
		*item.dest = count
	}

	scopeSQL, scopeArgs := s.clientScopePredicate("c", 3)
	deviceArgs := append([]any{s.userID, now}, scopeArgs...)
	deviceQuery := fmt.Sprintf(`DELETE FROM oidc_device_codes
		WHERE expires_at <= $2 AND (
			user_id = $1 OR (user_id IS NULL AND EXISTS (
				SELECT 1 FROM oidc_clients c
				WHERE c.id = oidc_device_codes.client_id AND %s
			))
		)`, scopeSQL)
	deviceCount, err := deleteCount("cleanup expired device codes", deviceQuery, deviceArgs...)
	if err != nil {
		return nil, err
	}
	result.DeviceCodesDeleted = deviceCount

	result.TotalDeleted = result.AuthorizationCodesDeleted +
		result.AccessTokensDeleted +
		result.RefreshTokensDeleted +
		result.GrantsDeleted +
		result.ConsentsDeleted +
		result.InteractionsDeleted +
		result.SessionsDeleted +
		result.DeviceCodesDeleted

	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit cleanup expired oauth artifacts", ctx, err)
	}
	return result, nil
}
