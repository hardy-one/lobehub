package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const userAccountSelectColumns = `id, user_id, account_id, provider_id, scope,
	access_token IS NOT NULL, refresh_token IS NOT NULL, id_token IS NOT NULL,
	password IS NOT NULL,
	access_token_expires_at, refresh_token_expires_at, created_at, updated_at`

// AccountStore is the PostgreSQL store for public.accounts. Sensitive token and
// Better Auth password hash columns are written but never selected into
// records or errors.
type AccountStore struct {
	db     *sql.DB
	userID string
	authRuntime
}

// NewAccountStore creates a per-request account store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewAccountStore(db *sql.DB, opts AuthStoreOptions) *AccountStore {
	return &AccountStore{db: db, userID: opts.UserID, authRuntime: newAuthRuntime(opts)}
}

func (s *AccountStore) scopedUserID() (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	return requireAuthUserID(s.userID)
}

func scanUserAccount(scanner rowScanner) (*UserAccountRecord, error) {
	var (
		rec                   UserAccountRecord
		scope                 sql.NullString
		accessTokenExpiresAt  sql.NullTime
		refreshTokenExpiresAt sql.NullTime
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.AccountID, &rec.ProviderID, &scope,
		&rec.HasAccessToken, &rec.HasRefreshToken, &rec.HasIDToken,
		&rec.HasPasswordHash, &accessTokenExpiresAt, &refreshTokenExpiresAt,
		&rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Scope = nullableStringValue(scope)
	rec.AccessTokenExpiresAt = nullableTimeValue(accessTokenExpiresAt)
	rec.RefreshTokenExpiresAt = nullableTimeValue(refreshTokenExpiresAt)
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

// List returns the caller's accounts ordered by created_at ASC, id ASC.
func (s *AccountStore) List(ctx context.Context, page AuthPageOptions) ([]UserAccountRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("list user accounts", ctx); err != nil {
		return nil, err
	}
	offset, limit, err := normalizeAuthPage(page)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+userAccountSelectColumns+`
		FROM accounts WHERE user_id = $1
		ORDER BY created_at ASC, id ASC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, mapAuthDBError("list user accounts", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]UserAccountRecord, 0)
	for rows.Next() {
		rec, scanErr := scanUserAccount(rows)
		if scanErr != nil {
			return nil, mapAuthDBError("scan user account", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapAuthDBError("iterate user accounts", ctx, err)
	}
	return records, nil
}

// Get returns one owned account, or (nil, nil) when missing or out of scope.
func (s *AccountStore) Get(ctx context.Context, id string) (*UserAccountRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("get user account", ctx); err != nil {
		return nil, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := scanUserAccount(s.db.QueryRowContext(ctx,
		`SELECT `+userAccountSelectColumns+` FROM accounts WHERE id = $1 AND user_id = $2`,
		id, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get user account", ctx, err)
	}
	return rec, nil
}

// Create inserts one provider account owned by the caller.
func (s *AccountStore) Create(ctx context.Context, params CreateUserAccountParams) (*UserAccountRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("create user account", ctx); err != nil {
		return nil, err
	}
	accountID, err := requireAuthText(params.AccountID, "account_id")
	if err != nil {
		return nil, err
	}
	providerID, err := requireAuthText(params.ProviderID, "provider_id")
	if err != nil {
		return nil, err
	}
	id := params.ID
	if strings.TrimSpace(id) == "" {
		id, err = s.newID("account")
		if err != nil {
			return nil, err
		}
	}
	now := s.utcNow()
	var accessExpires, refreshExpires any
	if params.AccessTokenExpiresAt != nil {
		accessExpires = params.AccessTokenExpiresAt.UTC()
	}
	if params.RefreshTokenExpiresAt != nil {
		refreshExpires = params.RefreshTokenExpiresAt.UTC()
	}
	rec, err := scanUserAccount(s.db.QueryRowContext(ctx, `INSERT INTO accounts
		(id, user_id, account_id, provider_id, scope, access_token, refresh_token,
		 id_token, password, access_token_expires_at, refresh_token_expires_at,
		 created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
		RETURNING `+userAccountSelectColumns,
		id, userID, accountID, providerID, ptrValue(params.Scope),
		ptrValue(params.AccessToken), ptrValue(params.RefreshToken),
		ptrValue(params.IDToken), ptrValue(params.PasswordHash),
		accessExpires, refreshExpires, now))
	if err != nil {
		return nil, mapAuthDBError("create user account", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to one owned account and returns the updated
// metadata, or (nil, nil) when missing or out of scope.
func (s *AccountStore) Update(ctx context.Context, id string, params UpdateUserAccountParams) (*UserAccountRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("update user account", ctx); err != nil {
		return nil, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	args := []any{id, userID}
	sets := make([]string, 0, 8)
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
	addTimePatch := func(column string, patch Optional[*time.Time]) {
		if !patch.Set {
			return
		}
		if patch.Value == nil {
			addValue(column, nil)
			return
		}
		addValue(column, patch.Value.UTC())
	}
	addStringPatch("scope", params.Scope)
	addStringPatch("access_token", params.AccessToken)
	addStringPatch("refresh_token", params.RefreshToken)
	addStringPatch("id_token", params.IDToken)
	addStringPatch("password", params.PasswordHash)
	addTimePatch("access_token_expires_at", params.AccessTokenExpiresAt)
	addTimePatch("refresh_token_expires_at", params.RefreshTokenExpiresAt)
	if len(sets) == 0 {
		return nil, ErrAuthEmptyUpdate
	}
	addValue("updated_at", s.utcNow())
	rec, err := scanUserAccount(s.db.QueryRowContext(ctx, `UPDATE accounts SET `+
		strings.Join(sets, ", ")+` WHERE id = $1 AND user_id = $2 RETURNING `+
		userAccountSelectColumns, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("update user account", ctx, err)
	}
	return rec, nil
}

// Delete removes one owned account.
func (s *AccountStore) Delete(ctx context.Context, id string) (bool, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return false, err
	}
	if err := authContextError("delete user account", ctx); err != nil {
		return false, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return false, mapAuthDBError("delete user account", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("delete user account", ctx, err)
	}
	return affected > 0, nil
}
