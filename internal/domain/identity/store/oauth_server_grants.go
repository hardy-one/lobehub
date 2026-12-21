package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

// OAuthGrantRecord mirrors one public.oidc_grants row.
type OAuthGrantRecord struct {
	ID         string
	UserID     string
	ClientID   string
	Data       map[string]any
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthGrantUpsertParams describes one grant create/update. An empty ID
// generates a new grant id.
type OAuthGrantUpsertParams struct {
	ID        string
	ClientID  string
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthConsentRecord mirrors one public.oidc_consents row.
type OAuthConsentRecord struct {
	UserID     string
	ClientID   string
	Scopes     []string
	ExpiresAt  *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthConsentGrantParams describes one consent upsert.
type OAuthConsentGrantParams struct {
	ClientID  string
	Scopes    []string
	ExpiresAt *time.Time
}

func scanOAuthGrant(scanner rowScanner) (*OAuthGrantRecord, error) {
	var (
		rec        OAuthGrantRecord
		dataRaw    []byte
		expiresAt  time.Time
		consumedAt sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.ClientID, &dataRaw, &expiresAt, &consumedAt,
		&accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.ConsumedAt = scanNullableTime(consumedAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func scanOAuthConsent(scanner rowScanner) (*OAuthConsentRecord, error) {
	var (
		rec        OAuthConsentRecord
		scopesRaw  sql.NullString
		expiresAt  sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.UserID, &rec.ClientID, &scopesRaw, &expiresAt,
		&accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	if scopesRaw.Valid {
		scopes, err := decodeJSONStringList([]byte(scopesRaw.String))
		if err != nil {
			return nil, fmt.Errorf("identity/store: decode oauth consent scopes: %w", err)
		}
		rec.Scopes = scopes
	} else {
		rec.Scopes = []string{}
	}
	rec.ExpiresAt = scanNullableTime(expiresAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

// UpsertGrant creates or updates one grant row in actor scope. A conflicting
// id owned by another user or client fails with ErrDataConflict instead of
// overwriting it.
func (s *OAuthServerStore) UpsertGrant(
	ctx context.Context,
	params OAuthGrantUpsertParams,
) (*OAuthGrantRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("upsert oauth grant", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	clientID, err := normalizeOAuthRequired(params.ClientID, "client_id")
	if err != nil {
		return nil, err
	}
	grantID := ""
	generated := false
	if trimmed := normalizeOptionalRawID(params.ID); trimmed != "" {
		id, idErr := normalizeOAuthTokenID(trimmed, "id")
		if idErr != nil {
			return nil, idErr
		}
		grantID = id
	} else {
		plaintext, _, genErr := s.newOpaqueToken(core.OAuthGrantPrefix)
		if genErr != nil {
			return nil, genErr
		}
		grantID = plaintext
		generated = true
	}
	expiresAt, err := futureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	dataArg, err := encodeOAuthData(params.Data)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOAuthClient(ctx, s.db, clientID, true); err != nil {
		return nil, err
	}
	rec, err := scanOAuthGrant(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_grants
		(id, data, expires_at, user_id, client_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, $4, $5, $6, $6, $6)
		ON CONFLICT (id) DO UPDATE SET
			data = EXCLUDED.data,
			expires_at = EXCLUDED.expires_at,
			updated_at = EXCLUDED.updated_at
		WHERE oidc_grants.user_id = $4 AND oidc_grants.client_id = $5
		RETURNING %s`, oauthGrantColumns),
		grantID, dataArg, expiresAt, s.userID, clientID, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) && !generated {
			return nil, fmt.Errorf("identity/store: upsert oauth grant: %w", ErrDataConflict)
		}
		return nil, mapStoreDataError("upsert oauth grant", ctx, err)
	}
	return rec, nil
}

func normalizeOptionalRawID(value string) string {
	return strings.TrimSpace(value)
}

// GetGrant returns one grant owned by the actor user in actor scope.
func (s *OAuthServerStore) GetGrant(ctx context.Context, id string) (*OAuthGrantRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get oauth grant", ctx); err != nil {
		return nil, err
	}
	id, err := normalizeOAuthTokenID(id, "id")
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{id, s.userID}, scopeArgs...)
	rec, err := scanOAuthGrant(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_grants WHERE id = $1 AND user_id = $2 AND %s`, oauthGrantColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: get oauth grant: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("get oauth grant", ctx, err)
	}
	return rec, nil
}

// ListGrants lists grants owned by the actor user in actor scope ordered by
// created_at DESC, id DESC, optionally filtered by client_id.
func (s *OAuthServerStore) ListGrants(ctx context.Context, clientID string) ([]OAuthGrantRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list oauth grants", ctx); err != nil {
		return nil, err
	}
	args := []any{s.userID}
	where := `user_id = $1`
	if normalizeOptionalRawID(clientID) != "" {
		trimmed, err := normalizeOAuthTokenID(clientID, "client_id")
		if err != nil {
			return nil, err
		}
		if err := s.ensureOAuthClient(ctx, s.db, trimmed, false); err != nil {
			return nil, err
		}
		args = append(args, trimmed)
		where += fmt.Sprintf(" AND client_id = $%d", len(args))
	}
	scopeSQL, extraArgs := s.artifactClientScope("client_id", 1, len(args)+1)
	args = append(args, extraArgs...)
	where += " AND " + scopeSQL
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_grants WHERE %s ORDER BY created_at DESC, id DESC`, oauthGrantColumns, where), args...)
	if err != nil {
		return nil, mapStoreDataError("list oauth grants", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]OAuthGrantRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOAuthGrant(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan oauth grant", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate oauth grants", ctx, err)
	}
	return records, nil
}

// RevokeGrant deletes one grant row and its dependent authorization codes,
// access tokens, refresh tokens and device codes owned by the actor.
func (s *OAuthServerStore) RevokeGrant(ctx context.Context, id string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("revoke oauth grant", ctx); err != nil {
		return false, err
	}
	id, err := normalizeOAuthTokenID(id, "id")
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapStoreDataError("begin revoke oauth grant", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{id, s.userID}, scopeArgs...)
	var (
		lockedID string
		clientID string
	)
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT id, client_id FROM oidc_grants
		WHERE id = $1 AND user_id = $2 AND %s FOR UPDATE`, scopeSQL), args...).Scan(&lockedID, &clientID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, mapStoreDataError("lock oauth grant", ctx, err)
	}
	if err := s.deleteOAuthArtifactsByGrantID(ctx, tx, lockedID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM oidc_grants WHERE id = $1 AND user_id = $2`, lockedID, s.userID); err != nil {
		return false, mapStoreDataError("delete oauth grant", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapStoreDataError("commit revoke oauth grant", ctx, err)
	}
	return true, nil
}

// GrantConsent creates or updates the actor user's consent for a client,
// preserving created_at/accessed_at and replacing scopes/expires_at.
func (s *OAuthServerStore) GrantConsent(
	ctx context.Context,
	params OAuthConsentGrantParams,
) (*OAuthConsentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("grant oauth consent", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	clientID, err := normalizeOAuthRequired(params.ClientID, "client_id")
	if err != nil {
		return nil, err
	}
	scopes, err := normalizeOAuthConsentScopes(params.Scopes)
	if err != nil {
		return nil, err
	}
	expiresAt, err := optionalFutureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOAuthClient(ctx, s.db, clientID, true); err != nil {
		return nil, err
	}
	rec, err := scanOAuthConsent(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_consents
		(user_id, client_id, scopes, expires_at, accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3::text[], $4, $5, $5, $5)
		ON CONFLICT (user_id, client_id) DO UPDATE SET
			scopes = EXCLUDED.scopes,
			expires_at = EXCLUDED.expires_at,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, oauthConsentColumns),
		s.userID, clientID, scopes, nullTimeValue(expiresAt), now))
	if err != nil {
		return nil, mapStoreDataError("grant oauth consent", ctx, err)
	}
	return rec, nil
}

// GetConsent returns the actor user's consent for clientID in actor scope.
func (s *OAuthServerStore) GetConsent(ctx context.Context, clientID string) (*OAuthConsentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get oauth consent", ctx); err != nil {
		return nil, err
	}
	clientID, err := normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 1, 3)
	args := append([]any{s.userID, clientID}, scopeArgs...)
	rec, err := scanOAuthConsent(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_consents WHERE user_id = $1 AND client_id = $2 AND %s`, oauthConsentColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: get oauth consent: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("get oauth consent", ctx, err)
	}
	return rec, nil
}

// ListConsents lists the actor user's consents in actor scope ordered by
// created_at DESC, client_id ASC.
func (s *OAuthServerStore) ListConsents(ctx context.Context) ([]OAuthConsentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list oauth consents", ctx); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 1, 2)
	args := append([]any{s.userID}, scopeArgs...)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_consents WHERE user_id = $1 AND %s
		ORDER BY created_at DESC, client_id ASC`, oauthConsentColumns, scopeSQL), args...)
	if err != nil {
		return nil, mapStoreDataError("list oauth consents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]OAuthConsentRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOAuthConsent(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan oauth consent", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate oauth consents", ctx, err)
	}
	return records, nil
}

// RevokeConsent deletes the actor user's consent for clientID in actor scope.
func (s *OAuthServerStore) RevokeConsent(ctx context.Context, clientID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("revoke oauth consent", ctx); err != nil {
		return false, err
	}
	clientID, err := normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 1, 3)
	args := append([]any{s.userID, clientID}, scopeArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM oidc_consents
		WHERE user_id = $1 AND client_id = $2 AND %s`, scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("revoke oauth consent", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("revoke oauth consent", ctx, err)
	}
	return affected > 0, nil
}
