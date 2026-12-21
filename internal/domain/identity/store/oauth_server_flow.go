package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
)

// OAuthInteractionRecord mirrors one public.oidc_interactions row. ID is the
// stored HMAC hash, never the plaintext interaction capability.
type OAuthInteractionRecord struct {
	ID         string
	Data       map[string]any
	ExpiresAt  time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthInteractionCreateParams describes one interaction creation.
type OAuthInteractionCreateParams struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthInteractionUpdateParams replaces one interaction's data and expiry.
type OAuthInteractionUpdateParams struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthInteractionIssue carries the one-time plaintext interaction id and row.
type OAuthInteractionIssue struct {
	InteractionID string
	Record        *OAuthInteractionRecord
}

// OAuthSessionRecord mirrors one public.oidc_sessions row. ID is the stored
// HMAC hash, never the plaintext session capability.
type OAuthSessionRecord struct {
	ID         string
	UserID     string
	Data       map[string]any
	ExpiresAt  time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthSessionCreateParams describes one session creation.
type OAuthSessionCreateParams struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthSessionUpdateParams replaces one session's data and expiry.
type OAuthSessionUpdateParams struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthSessionIssue carries the one-time plaintext session id and row.
type OAuthSessionIssue struct {
	SessionID string
	Record    *OAuthSessionRecord
}

// OAuthDeviceCodeRecord mirrors one public.oidc_device_codes row. Neither the
// plaintext device code nor the user_code hash column is exposed.
type OAuthDeviceCodeRecord struct {
	ID         string
	UserID     *string
	ClientID   string
	GrantID    *string
	Data       map[string]any
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	AccessedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// OAuthDeviceCodeCreateParams describes one device code creation.
type OAuthDeviceCodeCreateParams struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// OAuthDeviceCodeIssue carries the one-time plaintext device_code/user_code
// pair and the persisted row.
type OAuthDeviceCodeIssue struct {
	DeviceCode string
	UserCode   string
	Record     *OAuthDeviceCodeRecord
}

func scanOAuthInteraction(scanner rowScanner) (*OAuthInteractionRecord, error) {
	var (
		rec        OAuthInteractionRecord
		dataRaw    []byte
		expiresAt  time.Time
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(&rec.ID, &dataRaw, &expiresAt, &accessedAt, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func scanOAuthSession(scanner rowScanner) (*OAuthSessionRecord, error) {
	var (
		rec        OAuthSessionRecord
		dataRaw    []byte
		expiresAt  time.Time
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(&rec.ID, &rec.UserID, &dataRaw, &expiresAt, &accessedAt, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func scanOAuthDeviceCode(scanner rowScanner) (*OAuthDeviceCodeRecord, error) {
	var (
		rec        OAuthDeviceCodeRecord
		userID     sql.NullString
		grantID    sql.NullString
		dataRaw    []byte
		expiresAt  time.Time
		consumedAt sql.NullTime
		accessedAt time.Time
		createdAt  time.Time
		updatedAt  time.Time
	)
	if err := scanner.Scan(
		&rec.ID, &userID, &rec.ClientID, &grantID, &dataRaw, &expiresAt,
		&consumedAt, &accessedAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	rec.UserID = scanNullableString(userID)
	rec.GrantID = scanNullableString(grantID)
	rec.Data = decodeOAuthData(dataRaw)
	rec.ExpiresAt = expiresAt.UTC()
	rec.ConsumedAt = scanNullableTime(consumedAt)
	rec.AccessedAt = accessedAt.UTC()
	rec.CreatedAt = createdAt.UTC()
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

// CreateInteraction stores one hashed interaction capability and returns the
// plaintext interaction_id exactly once.
func (s *OAuthServerStore) CreateInteraction(
	ctx context.Context,
	params OAuthInteractionCreateParams,
) (*OAuthInteractionIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oauth interaction", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	expiresAt, err := futureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	dataArg, err := encodeOAuthData(params.Data)
	if err != nil {
		return nil, err
	}
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthInteractionPrefix)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthInteraction(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_interactions
		(id, data, expires_at, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, $4, $4, $4)
		RETURNING %s`, oauthInteractionColumns),
		hashed, dataArg, expiresAt, now))
	if err != nil {
		return nil, mapStoreDataError("create oauth interaction", ctx, err)
	}
	return &OAuthInteractionIssue{InteractionID: plaintext, Record: rec}, nil
}

// GetInteraction returns one unexpired interaction by plaintext capability.
// Missing, expired and unknown capabilities all return ErrOAuthArtifactNotFound.
func (s *OAuthServerStore) GetInteraction(
	ctx context.Context,
	interactionID string,
) (*OAuthInteractionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get oauth interaction", ctx); err != nil {
		return nil, err
	}
	interactionID, err := normalizeOAuthRequired(interactionID, "interaction_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(interactionID)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthInteraction(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_interactions WHERE id = ANY($1::text[])`, oauthInteractionColumns), candidates))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: get oauth interaction: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("get oauth interaction", ctx, err)
	}
	if oauthExpired(rec.ExpiresAt, s.utcNow()) {
		return nil, fmt.Errorf("identity/store: get oauth interaction: %w", ErrOAuthArtifactNotFound)
	}
	return rec, nil
}

// UpdateInteraction replaces one interaction's data and expiry by plaintext
// capability.
func (s *OAuthServerStore) UpdateInteraction(
	ctx context.Context,
	interactionID string,
	params OAuthInteractionUpdateParams,
) (*OAuthInteractionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("update oauth interaction", ctx); err != nil {
		return nil, err
	}
	interactionID, err := normalizeOAuthRequired(interactionID, "interaction_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(interactionID)
	if err != nil {
		return nil, err
	}
	now := s.utcNow()
	expiresAt, err := futureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	dataArg, err := encodeOAuthData(params.Data)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthInteraction(s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_interactions
		SET data = $2::jsonb, expires_at = $3, updated_at = $4
		WHERE id = ANY($1::text[])
		RETURNING %s`, oauthInteractionColumns), candidates, dataArg, expiresAt, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: update oauth interaction: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("update oauth interaction", ctx, err)
	}
	return rec, nil
}

// DeleteInteraction deletes one interaction by plaintext capability.
func (s *OAuthServerStore) DeleteInteraction(ctx context.Context, interactionID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("delete oauth interaction", ctx); err != nil {
		return false, err
	}
	interactionID, err := normalizeOAuthRequired(interactionID, "interaction_id")
	if err != nil {
		return false, err
	}
	candidates, err := s.hashCandidates(interactionID)
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM oidc_interactions WHERE id = ANY($1::text[])`, candidates)
	if err != nil {
		return false, mapStoreDataError("delete oauth interaction", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("delete oauth interaction", ctx, err)
	}
	return affected > 0, nil
}

// CreateOAuthSession stores one hashed provider session capability and returns
// the plaintext session_id exactly once.
func (s *OAuthServerStore) CreateOAuthSession(
	ctx context.Context,
	params OAuthSessionCreateParams,
) (*OAuthSessionIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oauth session", ctx); err != nil {
		return nil, err
	}
	now := s.utcNow()
	expiresAt, err := futureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	dataArg, err := encodeOAuthData(params.Data)
	if err != nil {
		return nil, err
	}
	plaintext, hashed, err := s.newOpaqueToken(core.OAuthSessionPrefix)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthSession(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_sessions
		(id, user_id, data, expires_at, accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3::jsonb, $4, $5, $5, $5)
		RETURNING %s`, oauthSessionColumns),
		hashed, s.userID, dataArg, expiresAt, now))
	if err != nil {
		return nil, mapStoreDataError("create oauth session", ctx, err)
	}
	return &OAuthSessionIssue{SessionID: plaintext, Record: rec}, nil
}

// GetOAuthSession returns one unexpired session owned by the actor user by
// plaintext session_id capability. Missing, expired and foreign sessions all
// return ErrOAuthArtifactNotFound.
func (s *OAuthServerStore) GetOAuthSession(
	ctx context.Context,
	sessionID string,
) (*OAuthSessionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("get oauth session", ctx); err != nil {
		return nil, err
	}
	sessionID, err := normalizeOAuthRequired(sessionID, "session_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(sessionID)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthSession(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_sessions WHERE id = ANY($1::text[]) AND user_id = $2`, oauthSessionColumns),
		candidates, s.userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: get oauth session: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("get oauth session", ctx, err)
	}
	if oauthExpired(rec.ExpiresAt, s.utcNow()) {
		return nil, fmt.Errorf("identity/store: get oauth session: %w", ErrOAuthArtifactNotFound)
	}
	return rec, nil
}

// UpdateOAuthSession replaces the data and expiry of one session owned by the
// actor user.
func (s *OAuthServerStore) UpdateOAuthSession(
	ctx context.Context,
	sessionID string,
	params OAuthSessionUpdateParams,
) (*OAuthSessionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("update oauth session", ctx); err != nil {
		return nil, err
	}
	sessionID, err := normalizeOAuthRequired(sessionID, "session_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(sessionID)
	if err != nil {
		return nil, err
	}
	now := s.utcNow()
	expiresAt, err := futureOAuthExpiry(params.ExpiresAt, now)
	if err != nil {
		return nil, err
	}
	dataArg, err := encodeOAuthData(params.Data)
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthSession(s.db.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_sessions
		SET data = $3::jsonb, expires_at = $4, updated_at = $5
		WHERE id = ANY($1::text[]) AND user_id = $2
		RETURNING %s`, oauthSessionColumns), candidates, s.userID, dataArg, expiresAt, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: update oauth session: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("update oauth session", ctx, err)
	}
	return rec, nil
}

// ListOAuthSessions lists every session owned by the actor user ordered by
// created_at DESC, id DESC (expired rows are included for lifecycle
// management; expires_at is returned).
func (s *OAuthServerStore) ListOAuthSessions(ctx context.Context) ([]OAuthSessionRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("list oauth sessions", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_sessions WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, oauthSessionColumns), s.userID)
	if err != nil {
		return nil, mapStoreDataError("list oauth sessions", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records := make([]OAuthSessionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOAuthSession(rows)
		if scanErr != nil {
			return nil, mapStoreDataError("scan oauth session", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapStoreDataError("iterate oauth sessions", ctx, err)
	}
	return records, nil
}

// DeleteOAuthSession deletes one session owned by the actor user by plaintext
// session_id capability.
func (s *OAuthServerStore) DeleteOAuthSession(ctx context.Context, sessionID string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := dataContextError("delete oauth session", ctx); err != nil {
		return false, err
	}
	sessionID, err := normalizeOAuthRequired(sessionID, "session_id")
	if err != nil {
		return false, err
	}
	candidates, err := s.hashCandidates(sessionID)
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM oidc_sessions WHERE id = ANY($1::text[]) AND user_id = $2`, candidates, s.userID)
	if err != nil {
		return false, mapStoreDataError("delete oauth session", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapStoreDataError("delete oauth session", ctx, err)
	}
	return affected > 0, nil
}

// CreateDeviceCode stores one hashed device_code/user_code pair in actor
// scope. The row starts unbound (user_id NULL, consumed_at NULL) and returns
// both plaintext capabilities exactly once.
func (s *OAuthServerStore) CreateDeviceCode(
	ctx context.Context,
	params OAuthDeviceCodeCreateParams,
) (*OAuthDeviceCodeIssue, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("create oauth device code", ctx); err != nil {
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
	deviceCode, deviceHash, err := s.newOpaqueToken(core.OAuthDeviceCodePrefix)
	if err != nil {
		return nil, err
	}
	userCode, userCodeHash, err := s.newUserCode()
	if err != nil {
		return nil, err
	}
	rec, err := scanOAuthDeviceCode(s.db.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO oidc_device_codes
		(id, data, expires_at, consumed_at, user_id, client_id, grant_id, user_code, accessed_at, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, NULL, NULL, $4, $5, $6, $7, $7, $7)
		RETURNING %s`, oauthDeviceCodeColumns),
		deviceHash, dataArg, expiresAt, clientID, ptrValue(grantID), userCodeHash, now))
	if err != nil {
		return nil, mapStoreDataError("create oauth device code", ctx, err)
	}
	return &OAuthDeviceCodeIssue{DeviceCode: deviceCode, UserCode: userCode, Record: rec}, nil
}

// PollDeviceCode reports the derived lifecycle state of one device code for
// the client and actor scope without mutating it. Rows bound to another user
// are hidden.
func (s *OAuthServerStore) PollDeviceCode(
	ctx context.Context,
	deviceCode, clientID string,
) (*OAuthDeviceCodeRecord, core.OAuthDeviceCodeStatus, error) {
	if err := s.ready(); err != nil {
		return nil, "", err
	}
	if err := dataContextError("poll oauth device code", ctx); err != nil {
		return nil, "", err
	}
	deviceCode, err := normalizeOAuthRequired(deviceCode, "device_code")
	if err != nil {
		return nil, "", err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, "", err
	}
	candidates, err := s.hashCandidates(deviceCode)
	if err != nil {
		return nil, "", err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 4)
	args := append([]any{candidates, s.userID, clientID}, scopeArgs...)
	rec, err := scanOAuthDeviceCode(s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_device_codes
		WHERE id = ANY($1::text[]) AND client_id = $3
			AND (user_id IS NULL OR user_id = $2) AND %s`, oauthDeviceCodeColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", fmt.Errorf("identity/store: poll oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, "", mapStoreDataError("poll oauth device code", ctx, err)
	}
	status := core.DeriveOAuthDeviceCodeStatus(rec.ExpiresAt, rec.UserID, rec.ConsumedAt, s.utcNow())
	return rec, status, nil
}

// selectOAuthDeviceCodeByUserCode locks one device code addressed by its
// hashed user_code inside the client scope.
func (s *OAuthServerStore) selectOAuthDeviceCodeByUserCode(
	ctx context.Context,
	tx *sql.Tx,
	userCode string,
) (*OAuthDeviceCodeRecord, error) {
	candidates, err := s.hashCandidates(userCode)
	if err != nil {
		return nil, err
	}
	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 3)
	args := append([]any{candidates, s.userID}, scopeArgs...)
	rec, err := scanOAuthDeviceCode(tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_device_codes
		WHERE user_code = ANY($1::text[]) AND %s
		FOR UPDATE`, oauthDeviceCodeColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: select oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("select oauth device code", ctx, err)
	}
	return rec, nil
}

// ApproveDeviceCode binds one pending device code to the actor user by
// plaintext user_code. The user_code is single-use: re-approval or approval of
// a denied/consumed/expired code fails.
func (s *OAuthServerStore) ApproveDeviceCode(
	ctx context.Context,
	userCode string,
) (*OAuthDeviceCodeRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("approve oauth device code", ctx); err != nil {
		return nil, err
	}
	userCode, err := normalizeOAuthRequired(userCode, "user_code")
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin approve oauth device code", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.selectOAuthDeviceCodeByUserCode(ctx, tx, userCode)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOAuthClient(ctx, tx, rec.ClientID, true); err != nil {
		return nil, err
	}
	now := s.utcNow()
	if oauthExpired(rec.ExpiresAt, now) {
		return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthArtifactExpired)
	}
	if rec.ConsumedAt != nil {
		if rec.UserID == nil {
			return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthDeviceCodeDenied)
		}
		if *rec.UserID != s.userID {
			return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthDeviceCodeReused)
	}
	if rec.UserID != nil {
		if *rec.UserID != s.userID {
			return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthDeviceCodeAlreadyApproved)
	}
	approved, err := scanOAuthDeviceCode(tx.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_device_codes
		SET user_id = $2, updated_at = $3
		WHERE id = $1 AND user_id IS NULL AND consumed_at IS NULL
		RETURNING %s`, oauthDeviceCodeColumns), rec.ID, s.userID, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: approve oauth device code: %w", ErrOAuthDeviceCodeAlreadyApproved)
		}
		return nil, mapStoreDataError("approve oauth device code", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit approve oauth device code", ctx, err)
	}
	return approved, nil
}

// DenyDeviceCode consumes one pending device code without binding a user by
// plaintext user_code.
func (s *OAuthServerStore) DenyDeviceCode(ctx context.Context, userCode string) (*OAuthDeviceCodeRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("deny oauth device code", ctx); err != nil {
		return nil, err
	}
	userCode, err := normalizeOAuthRequired(userCode, "user_code")
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin deny oauth device code", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := s.selectOAuthDeviceCodeByUserCode(ctx, tx, userCode)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOAuthClient(ctx, tx, rec.ClientID, true); err != nil {
		return nil, err
	}
	now := s.utcNow()
	if oauthExpired(rec.ExpiresAt, now) {
		return nil, fmt.Errorf("identity/store: deny oauth device code: %w", ErrOAuthArtifactExpired)
	}
	if rec.UserID != nil {
		if *rec.UserID != s.userID {
			return nil, fmt.Errorf("identity/store: deny oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, fmt.Errorf("identity/store: deny oauth device code: %w", ErrOAuthDeviceCodeAlreadyApproved)
	}
	if rec.ConsumedAt != nil {
		return nil, fmt.Errorf("identity/store: deny oauth device code: %w", ErrOAuthDeviceCodeDenied)
	}
	denied, err := scanOAuthDeviceCode(tx.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_device_codes
		SET consumed_at = $2, updated_at = $2
		WHERE id = $1 AND user_id IS NULL AND consumed_at IS NULL
		RETURNING %s`, oauthDeviceCodeColumns), rec.ID, now))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: deny oauth device code: %w", ErrOAuthDeviceCodeDenied)
		}
		return nil, mapStoreDataError("deny oauth device code", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit deny oauth device code", ctx, err)
	}
	return denied, nil
}

// ConsumeDeviceCode consumes one approved, unexpired device code for its
// approving user and client. Pending, denied, expired and foreign-user codes
// fail without consuming; replaying a consumed code revokes the grant
// artifacts and fails with ErrOAuthDeviceCodeReused.
func (s *OAuthServerStore) ConsumeDeviceCode(
	ctx context.Context,
	deviceCode, clientID string,
) (*OAuthDeviceCodeRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := dataContextError("consume oauth device code", ctx); err != nil {
		return nil, err
	}
	deviceCode, err := normalizeOAuthRequired(deviceCode, "device_code")
	if err != nil {
		return nil, err
	}
	clientID, err = normalizeOAuthRequired(clientID, "client_id")
	if err != nil {
		return nil, err
	}
	candidates, err := s.hashCandidates(deviceCode)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapStoreDataError("begin consume oauth device code", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	scopeSQL, scopeArgs := s.artifactClientScope("client_id", 2, 4)
	args := append([]any{candidates, s.userID, clientID}, scopeArgs...)
	rec, err := scanOAuthDeviceCode(tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s
		FROM oidc_device_codes
		WHERE id = ANY($1::text[]) AND client_id = $3 AND %s
		FOR UPDATE`, oauthDeviceCodeColumns, scopeSQL), args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthArtifactNotFound)
		}
		return nil, mapStoreDataError("consume oauth device code", ctx, err)
	}
	if err := s.ensureOAuthClient(ctx, tx, clientID, true); err != nil {
		return nil, err
	}
	now := s.utcNow()
	if oauthExpired(rec.ExpiresAt, now) {
		return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthArtifactExpired)
	}
	if rec.UserID == nil {
		if rec.ConsumedAt != nil {
			return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthDeviceCodeDenied)
		}
		return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthDeviceCodeNotApproved)
	}
	if *rec.UserID != s.userID {
		return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthArtifactNotFound)
	}
	if rec.ConsumedAt != nil {
		if rec.GrantID != nil && *rec.GrantID != "" {
			if err := s.deleteOAuthArtifactsByGrantID(ctx, tx, *rec.GrantID); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, mapStoreDataError("commit oauth device code reuse", ctx, err)
		}
		return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthDeviceCodeReused)
	}
	consumed, err := scanOAuthDeviceCode(tx.QueryRowContext(ctx, fmt.Sprintf(`UPDATE oidc_device_codes
		SET consumed_at = $2, updated_at = $2
		WHERE id = $1 AND user_id = $3 AND consumed_at IS NULL
		RETURNING %s`, oauthDeviceCodeColumns), rec.ID, now, s.userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("identity/store: consume oauth device code: %w", ErrOAuthDeviceCodeReused)
		}
		return nil, mapStoreDataError("consume oauth device code", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapStoreDataError("commit consume oauth device code", ctx, err)
	}
	return consumed, nil
}
