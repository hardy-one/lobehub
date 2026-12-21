package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

// OAuthAuthorizationCodeRecord mirrors one public.oidc_authorization_codes row.
// ID is the stored HMAC hash, never the plaintext code.
type OAuthAuthorizationCodeRecord struct {
	ID         string
	UserID     string
	ClientID   string
	GrantID    *string
	Data       map[string]any
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthAuthorizationCodeCreateParams describes one hashed code creation.
type OAuthAuthorizationCodeCreateParams struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthAuthorizationCodeIssue carries the one-time plaintext code and record.
type OAuthAuthorizationCodeIssue struct {
	Code   string
	Record *OAuthAuthorizationCodeRecord
}

// OAuthAccessTokenRecord mirrors one public.oidc_access_tokens row. ID is the
// stored HMAC hash, never the plaintext token.
type OAuthAccessTokenRecord struct {
	ID         string
	UserID     string
	ClientID   string
	GrantID    *string
	Data       map[string]any
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthAccessTokenCreateParams describes one hashed access token issuance.
type OAuthAccessTokenCreateParams struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthAccessTokenIssue carries the one-time plaintext token and record.
type OAuthAccessTokenIssue struct {
	Token  string
	Record *OAuthAccessTokenRecord
}

// OAuthRefreshTokenRecord mirrors one public.oidc_refresh_tokens row. ID is
// the stored HMAC hash, never the plaintext token.
type OAuthRefreshTokenRecord struct {
	ID         string
	UserID     string
	ClientID   string
	GrantID    *string
	Data       map[string]any
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthRefreshTokenCreateParams describes one hashed refresh token issuance.
type OAuthRefreshTokenCreateParams struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthRefreshTokenIssue carries the one-time plaintext token and record.
type OAuthRefreshTokenIssue struct {
	Token  string
	Record *OAuthRefreshTokenRecord
}

// OAuthRefreshTokenRotation carries the successor plaintext token, its record
// and the consumed (or already consumed) predecessor record.
type OAuthRefreshTokenRotation struct {
	Token    string
	Record   *OAuthRefreshTokenRecord
	Previous *OAuthRefreshTokenRecord
}

func scanOAuthAuthorizationCode(scanner rowScanner) (*OAuthAuthorizationCodeRecord, error) {
	var (
		rec        OAuthAuthorizationCodeRecord
		grantID    sql.NullString
		dataRaw    []byte
		expiresAt  time.Time
		consumedAt sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.ClientID, &grantID, &dataRaw, &expiresAt,
		&consumedAt, &accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	rec.GrantID = scanNullableString(grantID)
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.ConsumedAt = scanNullableTime(consumedAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func scanOAuthAccessToken(scanner rowScanner) (*OAuthAccessTokenRecord, error) {
	var (
		rec        OAuthAccessTokenRecord
		grantID    sql.NullString
		dataRaw    []byte
		expiresAt  time.Time
		consumedAt sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.ClientID, &grantID, &dataRaw, &expiresAt,
		&consumedAt, &accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	rec.GrantID = scanNullableString(grantID)
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.ConsumedAt = scanNullableTime(consumedAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func scanOAuthRefreshToken(scanner rowScanner) (*OAuthRefreshTokenRecord, error) {
	var (
		rec        OAuthRefreshTokenRecord
		grantID    sql.NullString
		dataRaw    []byte
		expiresAt  time.Time
		consumedAt sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.ClientID, &grantID, &dataRaw, &expiresAt,
		&consumedAt, &accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	rec.GrantID = scanNullableString(grantID)
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.ConsumedAt = scanNullableTime(consumedAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

// CreateAuthorizationCode stores a hashed one-time authorization code and
// returns the plaintext code exactly once.
func (s *OAuthServerStore) CreateAuthorizationCode(
	ctx context.Context,
	params OAuthAuthorizationCodeCreateParams,
) (*OAuthAuthorizationCodeIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oauth authorization code", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	clientID, err := normalizeOAuthRequired(params.ClientID, "client_id")
	if err != nil {
		return nil, err
	}
	grantID, err := normalizeOAuthOptionalID(params.GrantID)
	if err != nil {
		return nil, err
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
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthAuthorizationCodePrefix)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthAuthorizationCode(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_authorization_codes
		(id, data, expires_at, consumed_at, user_id, client_id, grant_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, NULL, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, oauthUserArtifactColumns),
		hashed, dataArg, expiresAt, s.userID, clientID, ptrValue(grantID), now))
	if err != nil {
		return nil, mapStoreDataError("create oauth authorization code", ctx, err)
	}
	return &OAuthAuthorizationCodeIssue{Code: plaintext, Record: rec}, nil
}

// ConsumeAuthorizationCode atomically consumes one authorization code. Missing,
// wrong-user and wrong-client codes fail with ErrOAuthArtifactNotFound without
// mutating the row; expired codes fail with ErrOAuthArtifactExpired; replaying
// a consumed code revokes the grant artifacts and fails with ErrOAuthCodeReused.
func (s *OAuthServerStore) ConsumeAuthorizationCode(
	ctx context.Context,
	code, clientID string,
) (*OAuthAuthorizationCodeRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("consume oauth authorization code", ctx); err != nil {
		return nil, err
	}
	code, err := normalizeOAuthRequired(code, "code")
	if err != nil {
		return nil, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(code)
	if err != nil {
		return nil, err
	}
	now := s.utcNow()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin consume oauth authorization code", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.ensureOAuthClient(ctx, tx, clientID, true); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{candidates, s.userID}, scopeArgs...)
	rec, err := scanOAuthAuthorizationCode(tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_authorization_codes
		WHERE id = ANY($1::text[]) AND user_id = $2 AND %s
		FOR UPDATE`, oauthUserArtifactColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: consume oauth authorization code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("consume oauth authorization code", ctx, err)
	}
	if rec.ClientID != clientID {
		return nil, fmt.Errorf("identity/store: consume oauth authorization code: %w", ErrOAuthArtifactNotFound)
	}
	if oauthExpired(rec.ExpiresAt, now) {
		return nil, fmt.Errorf("identity/store: consume oauth authorization code: %w", ErrOAuthArtifactExpired)
	}
	if rec.ConsumedAt != nil {
		if rec.GrantID != nil && *rec.GrantID != "" {
			if err := s.deleteOAuthArtifactsByGrantID(ctx, tx, *rec.GrantID); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit oauth authorization code reuse", ctx, err)
		}
		return nil, fmt.Errorf("identity/store: consume oauth authorization code: %w", ErrOAuthCodeReused)
	}
	updated, err := scanOAuthAuthorizationCode(tx.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_authorization_codes
		SET consumed_at = $3, updated_at = $3
		WHERE id = $1 AND user_id = $2 AND consumed_at IS NULL
		RETURNING %s`, oauthUserArtifactColumns), rec.ID, s.userID, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: consume oauth authorization code: %w", ErrOAuthCodeReused)
		}
		return nil, mapStoreDataError("consume oauth authorization code", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit consume oauth authorization code", ctx, err)
	}
	return updated, nil
}

// IssueAccessToken stores a hashed opaque access token and returns the
// plaintext token exactly once.
func (s *OAuthServerStore) IssueAccessToken(
	ctx context.Context,
	params OAuthAccessTokenCreateParams,
) (*OAuthAccessTokenIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("issue oauth access token", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	clientID, err := normalizeOAuthRequired(params.ClientID, "client_id")
	if err != nil {
		return nil, err
	}
	grantID, err := normalizeOAuthOptionalID(params.GrantID)
	if err != nil {
		return nil, err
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
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthAccessTokenPrefix)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthAccessToken(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_access_tokens
		(id, data, expires_at, consumed_at, user_id, client_id, grant_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, NULL, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, oauthUserArtifactColumns),
		hashed, dataArg, expiresAt, s.userID, clientID, ptrValue(grantID), now))
	if err != nil {
		return nil, mapStoreDataError("issue oauth access token", ctx, err)
	}
	return &OAuthAccessTokenIssue{Token: plaintext, Record: rec}, nil
}

// ValidateAccessToken resolves a presented access token in actor and client
// scope. Missing or out-of-scope tokens return ErrOAuthArtifactNotFound; found
// tokens return their record and whether they are active (unexpired and
// unconsumed).
func (s *OAuthServerStore) ValidateAccessToken(
	ctx context.Context,
	token, clientID string,
) (*OAuthAccessTokenRecord, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if err := dataContextError("validate oauth access token", ctx); err != nil {
		return nil, false, err
	}
	token, err := normalizeOAuthRequired(token, "token")
	if err != nil {
		return nil, false, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, false, err
	}
	candidates, err := s.hashCandidates(token)
	if err != nil {
		return nil, false, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{candidates, s.userID}, scopeArgs...)
	rec, err := scanOAuthAccessToken(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_access_tokens
		WHERE id = ANY($1::text[]) AND user_id = $2 AND %s`, oauthUserArtifactColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("identity/store: validate oauth access token: %w", ErrOAuthArtifactNotFound)
		}
		return nil, false, mapStoreDataError("validate oauth access token", ctx, err)
	}
	if rec.ClientID != clientID {
		return nil, false, fmt.Errorf("identity/store: validate oauth access token: %w", ErrOAuthArtifactNotFound)
	}
	active := !oauthExpired(rec.ExpiresAt, s.utcNow()) && rec.ConsumedAt == nil
	return rec, active, nil
}

// RevokeAccessToken hard-deletes one access token in actor and client scope.
func (s *OAuthServerStore) RevokeAccessToken(
	ctx context.Context,
	token, clientID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("revoke oauth access token", ctx); err != nil {
		return false, err
	}
	token, err := normalizeOAuthRequired(token, "token")
	if err != nil {
		return false, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return false, err
	}
	candidates, err := s.hashCandidates(token)
	if err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 4)
	args := append([]any{candidates, s.userID, clientID}, scopeArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM oidc_access_tokens
		WHERE id = ANY($1::text[]) AND user_id = $2 AND client_id = $3 AND %s`, scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("revoke oauth access token", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("revoke oauth access token", ctx, err)
	}
	return affected > 0, nil
}

// IssueRefreshToken stores a hashed opaque refresh token and returns the
// plaintext token exactly once.
func (s *OAuthServerStore) IssueRefreshToken(
	ctx context.Context,
	params OAuthRefreshTokenCreateParams,
) (*OAuthRefreshTokenIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("issue oauth refresh token", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	clientID, err := normalizeOAuthRequired(params.ClientID, "client_id")
	if err != nil {
		return nil, err
	}
	grantID, err := normalizeOAuthOptionalID(params.GrantID)
	if err != nil {
		return nil, err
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
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthRefreshTokenPrefix)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthRefreshToken(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_refresh_tokens
		(id, data, expires_at, consumed_at, user_id, client_id, grant_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, NULL, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, oauthUserArtifactColumns),
		hashed, dataArg, expiresAt, s.userID, clientID, ptrValue(grantID), now))
	if err != nil {
		return nil, mapStoreDataError("issue oauth refresh token", ctx, err)
	}
	return &OAuthRefreshTokenIssue{Token: plaintext, Record: rec}, nil
}

// ValidateRefreshToken resolves a presented refresh token in actor and client
// scope. Inside the baseline 180-second retry window a consumed token remains
// active; after it (or when expired) active is false.
func (s *OAuthServerStore) ValidateRefreshToken(
	ctx context.Context,
	token, clientID string,
) (*OAuthRefreshTokenRecord, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if err := dataContextError("validate oauth refresh token", ctx); err != nil {
		return nil, false, err
	}
	token, err := normalizeOAuthRequired(token, "token")
	if err != nil {
		return nil, false, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, false, err
	}
	candidates, err := s.hashCandidates(token)
	if err != nil {
		return nil, false, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{candidates, s.userID}, scopeArgs...)
	rec, err := scanOAuthRefreshToken(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_refresh_tokens
		WHERE id = ANY($1::text[]) AND user_id = $2 AND %s`, oauthUserArtifactColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("identity/store: validate oauth refresh token: %w", ErrOAuthArtifactNotFound)
		}
		return nil, false, mapStoreDataError("validate oauth refresh token", ctx, err)
	}
	if rec.ClientID != clientID {
		return nil, false, fmt.Errorf("identity/store: validate oauth refresh token: %w", ErrOAuthArtifactNotFound)
	}
	active := core.IsOAuthRefreshTokenActive(rec.ExpiresAt, rec.ConsumedAt, s.utcNow())
	return rec, active, nil
}

// RotateRefreshToken consumes a refresh token and issues a successor in the
// same user/client/grant. Consumption inside the 180-second grace window is
// allowed as a retry without moving consumed_at; reuse after the grace window
// revokes the grant artifacts and fails with ErrOAuthRefreshTokenReused.
func (s *OAuthServerStore) RotateRefreshToken(
	ctx context.Context,
	token, clientID string,
	requestedExpiresAt *time.Time,
) (*OAuthRefreshTokenRotation, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("rotate oauth refresh token", ctx); err != nil {
		return nil, err
	}
	token, err := normalizeOAuthRequired(token, "token")
	if err != nil {
		return nil, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(token)
	if err != nil {
		return nil, err
	}
	now := s.utcNow()
	var expiresOverride *time.Time
	if requestedExpiresAt != nil {
		normalized, expiryErr := futureOAuthExpiry(*requestedExpiresAt, now)
		if expiryErr != nil {
			return nil, expiryErr
		}
		expiresOverride = &normalized
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin rotate oauth refresh token", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.ensureOAuthClient(ctx, tx, clientID, true); err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{candidates, s.userID}, scopeArgs...)
	rec, err := scanOAuthRefreshToken(tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_refresh_tokens
		WHERE id = ANY($1::text[]) AND user_id = $2 AND %s
		FOR UPDATE`, oauthUserArtifactColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: rotate oauth refresh token: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("rotate oauth refresh token", ctx, err)
	}
	if rec.ClientID != clientID {
		return nil, fmt.Errorf("identity/store: rotate oauth refresh token: %w", ErrOAuthArtifactNotFound)
	}
	if oauthExpired(rec.ExpiresAt, now) {
		return nil, fmt.Errorf("identity/store: rotate oauth refresh token: %w", ErrOAuthArtifactExpired)
	}
	if rec.ConsumedAt != nil && !core.IsOAuthRefreshTokenWithinGrace(rec.ConsumedAt, now) {
		if rec.GrantID != nil && *rec.GrantID != "" {
			if err := s.deleteOAuthArtifactsByGrantID(ctx, tx, *rec.GrantID); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit oauth refresh token reuse", ctx, err)
		}
		return nil, fmt.Errorf("identity/store: rotate oauth refresh token: %w", ErrOAuthRefreshTokenReused)
	}
	if rec.ConsumedAt == nil {
		updated, updateErr := scanOAuthRefreshToken(tx.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_refresh_tokens
			SET consumed_at = $3, updated_at = $3
			WHERE id = $1 AND user_id = $2 AND consumed_at IS NULL
			RETURNING %s`, oauthUserArtifactColumns), rec.ID, s.userID, now))
		if updateErr != nil {
			if errors.Is(updateErr, sql.ErrNoRows) {
				return nil, fmt.Errorf("identity/store: rotate oauth refresh token: %w", ErrOAuthRefreshTokenReused)
			}
			return nil, mapStoreDataError("consume oauth refresh token", ctx, updateErr)
		}
		rec = updated
	}
	previous := *rec
	successorExpiry := rec.ExpiresAt
	if expiresOverride != nil {
		successorExpiry = *expiresOverride
	}
	dataArg, err := encodeOAuthData(rec.Data)
	if err != nil {
		return nil, err
	}
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthRefreshTokenPrefix)
	if err != nil {
		return nil, err
	}
	successor, err := scanOAuthRefreshToken(tx.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_refresh_tokens
		(id, data, expires_at, consumed_at, user_id, client_id, grant_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, NULL, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, oauthUserArtifactColumns),
		hashed, dataArg, successorExpiry, rec.UserID, rec.ClientID, ptrValue(rec.GrantID), now))
	if err != nil {
		return nil, mapStoreDataError("issue rotated oauth refresh token", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit rotate oauth refresh token", ctx, err)
	}
	return &OAuthRefreshTokenRotation{Token: plaintext, Record: successor, Previous: &previous}, nil
}

// RevokeRefreshToken hard-deletes one refresh token in actor and client scope.
func (s *OAuthServerStore) RevokeRefreshToken(
	ctx context.Context,
	token, clientID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("revoke oauth refresh token", ctx); err != nil {
		return false, err
	}
	token, err := normalizeOAuthRequired(token, "token")
	if err != nil {
		return false, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return false, err
	}
	candidates, err := s.hashCandidates(token)
	if err != nil {
		return false, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 4)
	args := append([]any{candidates, s.userID, clientID}, scopeArgs...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`DELETE FROM oidc_refresh_tokens
		WHERE id = ANY($1::text[]) AND user_id = $2 AND client_id = $3 AND %s`, scopeSQL), args...)
	if err != nil {
		return false, mapStoreDataError("revoke oauth refresh token", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("revoke oauth refresh token", ctx, err)
	}
	return affected > 0, nil
}
