package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const authSessionSelectColumns = `id, user_id, expires_at, created_at, updated_at,
	ip_address, user_agent, impersonated_by`

// AuthSessionStore is the PostgreSQL store for public.auth_sessions. The
// session token is written to its baseline column but never selected into
// management records; FindByToken performs the token-addressed verification
// lookup without echoing it.
type AuthSessionStore struct {
	db     *sql.DB
	userID string
	authRuntime
}

// NewAuthSessionStore creates a per-request auth session store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewAuthSessionStore(db *sql.DB, opts AuthStoreOptions) *AuthSessionStore {
	return &AuthSessionStore{db: db, userID: opts.UserID, authRuntime: newAuthRuntime(opts)}
}

func (s *AuthSessionStore) scopedUserID() (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	return requireAuthUserID(s.userID)
}

func scanAuthSession(scanner rowScanner) (*AuthSessionRecord, error) {
	var (
		rec            AuthSessionRecord
		ipAddress      sql.NullString
		userAgent      sql.NullString
		impersonatedBy sql.NullString
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.ExpiresAt, &rec.CreatedAt, &rec.UpdatedAt,
		&ipAddress, &userAgent, &impersonatedBy,
	); err != nil {
		return nil, err
	}
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	rec.IPAddress = nullableStringValue(ipAddress)
	rec.UserAgent = nullableStringValue(userAgent)
	rec.ImpersonatedBy = nullableStringValue(impersonatedBy)
	return &rec, nil
}

// List returns the caller's sessions ordered by created_at DESC, id ASC.
func (s *AuthSessionStore) List(ctx context.Context, page AuthPageOptions) ([]AuthSessionRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("list auth sessions", ctx); err != nil {
		return nil, err
	}
	offset, limit, err := normalizeAuthPage(page)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+authSessionSelectColumns+`
		FROM auth_sessions WHERE user_id = $1
		ORDER BY created_at DESC, id ASC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, mapAuthDBError("list auth sessions", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]AuthSessionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAuthSession(rows)
		if scanErr != nil {
			return nil, mapAuthDBError("scan auth session", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapAuthDBError("iterate auth sessions", ctx, err)
	}
	return records, nil
}

// Get returns one owned session, or (nil, nil) when missing or out of scope.
func (s *AuthSessionStore) Get(ctx context.Context, id string) (*AuthSessionRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("get auth session", ctx); err != nil {
		return nil, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := scanAuthSession(s.db.QueryRowContext(ctx,
		`SELECT `+authSessionSelectColumns+` FROM auth_sessions WHERE id = $1 AND user_id = $2`,
		id, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get auth session", ctx, err)
	}
	return rec, nil
}

// Create inserts one login session for the caller.
func (s *AuthSessionStore) Create(ctx context.Context, params CreateAuthSessionParams) (*AuthSessionRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("create auth session", ctx); err != nil {
		return nil, err
	}
	token, err := requireAuthText(params.Token, "token")
	if err != nil {
		return nil, err
	}
	expiresAt, err := requireAuthTime(params.ExpiresAt, "expires_at")
	if err != nil {
		return nil, err
	}
	id := params.ID
	if strings.TrimSpace(id) == "" {
		id, err = s.newID("auth session")
		if err != nil {
			return nil, err
		}
	}
	now := s.utcNow()
	rec, err := scanAuthSession(s.db.QueryRowContext(ctx, `INSERT INTO auth_sessions
		(id, user_id, token, expires_at, created_at, updated_at, ip_address,
		 user_agent, impersonated_by)
		VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)
		RETURNING `+authSessionSelectColumns,
		id, userID, token, expiresAt, now, ptrValue(params.IPAddress),
		ptrValue(params.UserAgent), ptrValue(params.ImpersonatedBy)))
	if err != nil {
		return nil, mapAuthDBError("create auth session", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to one owned session.
func (s *AuthSessionStore) Update(ctx context.Context, id string, params UpdateAuthSessionParams) (*AuthSessionRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("update auth session", ctx); err != nil {
		return nil, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	args := []any{id, userID}
	sets := make([]string, 0, 6)
	addValue := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	addStringPatch := func(column string, patch Optional[*string]) {
		if !patch.Set {
			return
		}
		addValue(column, ptrValue(patch.Value))
	}
	if params.Token != nil {
		token, tokenErr := requireAuthText(*params.Token, "token")
		if tokenErr != nil {
			return nil, tokenErr
		}
		addValue("token", token)
	}
	if params.ExpiresAt != nil {
		expiresAt, timeErr := requireAuthTime(*params.ExpiresAt, "expires_at")
		if timeErr != nil {
			return nil, timeErr
		}
		addValue("expires_at", expiresAt)
	}
	addStringPatch("ip_address", params.IPAddress)
	addStringPatch("user_agent", params.UserAgent)
	addStringPatch("impersonated_by", params.ImpersonatedBy)
	if len(sets) == 0 {
		return nil, ErrAuthEmptyUpdate
	}
	addValue("updated_at", s.utcNow())
	rec, err := scanAuthSession(s.db.QueryRowContext(ctx, `UPDATE auth_sessions SET `+
		strings.Join(sets, ", ")+` WHERE id = $1 AND user_id = $2 RETURNING `+
		authSessionSelectColumns, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("update auth session", ctx, err)
	}
	return rec, nil
}

// Delete removes one owned session.
func (s *AuthSessionStore) Delete(ctx context.Context, id string) (bool, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return false, err
	}
	if err := authContextError("revoke auth session", ctx); err != nil {
		return false, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return false, mapAuthDBError("revoke auth session", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("revoke auth session", ctx, err)
	}
	return affected > 0, nil
}

// DeleteAll removes every session owned by the caller.
func (s *AuthSessionStore) DeleteAll(ctx context.Context) (int64, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return 0, err
	}
	if err := authContextError("revoke all auth sessions", ctx); err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE user_id = $1`, userID)
	if err != nil {
		return 0, mapAuthDBError("revoke all auth sessions", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapAuthDBError("revoke all auth sessions", ctx, err)
	}
	return affected, nil
}

// DeleteExpired removes the caller's sessions expired at or before the store
// clock. Kernel session expiry treats expires_at == now as expired.
func (s *AuthSessionStore) DeleteExpired(ctx context.Context) (int64, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return 0, err
	}
	if err := authContextError("purge expired auth sessions", ctx); err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM auth_sessions WHERE user_id = $1 AND expires_at <= $2`, userID, s.utcNow())
	if err != nil {
		return 0, mapAuthDBError("purge expired auth sessions", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapAuthDBError("purge expired auth sessions", ctx, err)
	}
	return affected, nil
}

// FindByToken resolves a Better Auth session token to its metadata and joined
// user ban state. It is intentionally not user-scoped: the token itself is the
// capability presented by the edge authn session verifier. Expiry is returned
// to the caller rather than filtered here. Missing tokens return (nil, nil).
func (s *AuthSessionStore) FindByToken(ctx context.Context, token string) (*AuthSessionLookup, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := authContextError("find auth session by token", ctx); err != nil {
		return nil, err
	}
	if token == "" {
		return nil, nil
	}
	var (
		lookup         AuthSessionLookup
		expiresAt      sql.NullTime
		createdAt      sql.NullTime
		updatedAt      sql.NullTime
		banExpires     sql.NullTime
		ipAddress      sql.NullString
		userAgent      sql.NullString
		impersonatedBy sql.NullString
		banned         sql.NullBool
	)
	err := s.db.QueryRowContext(ctx, `SELECT
		s.id, s.user_id, s.expires_at, s.created_at, s.updated_at,
		s.ip_address, s.user_agent, s.impersonated_by,
		u.id IS NOT NULL, u.banned, u.ban_expires
		FROM auth_sessions s
		LEFT JOIN users u ON u.id = s.user_id
		WHERE s.token = $1
		LIMIT 1`, token).Scan(
		&lookup.Session.ID, &lookup.Session.UserID, &expiresAt, &createdAt, &updatedAt,
		&ipAddress, &userAgent, &impersonatedBy,
		&lookup.UserExists, &banned, &banExpires,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("find auth session by token", ctx, err)
	}
	if expiresAt.Valid {
		lookup.Session.ExpiresAt = expiresAt.Time.UTC()
	}
	if createdAt.Valid {
		lookup.Session.CreatedAt = createdAt.Time.UTC()
	}
	if updatedAt.Valid {
		lookup.Session.UpdatedAt = updatedAt.Time.UTC()
	}
	lookup.Session.IPAddress = nullableStringValue(ipAddress)
	lookup.Session.UserAgent = nullableStringValue(userAgent)
	lookup.Session.ImpersonatedBy = nullableStringValue(impersonatedBy)
	lookup.UserBanned = nullableBoolValue(banned)
	lookup.UserBanExpiresAt = nullableTimeValue(banExpires)
	return &lookup, nil
}
