package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// TwoFactorStore is the PostgreSQL store for public.two_factor and the
// accompanying public.users.two_factor_enabled flag. Secret and backup-code
// values are written to their baseline columns but never returned.
type TwoFactorStore struct {
	db     *sql.DB
	userID string
	authRuntime
}

// NewTwoFactorStore creates a per-request two-factor store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTwoFactorStore(db *sql.DB, opts AuthStoreOptions) *TwoFactorStore {
	return &TwoFactorStore{db: db, userID: opts.UserID, authRuntime: newAuthRuntime(opts)}
}

func (s *TwoFactorStore) scopedUserID() (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	return requireAuthUserID(s.userID)
}

// Get returns the caller's two-factor configuration state. A user row without
// a two_factor row yields Configured=false and the users flag. A missing user
// row returns (nil, nil).
func (s *TwoFactorStore) Get(ctx context.Context) (*TwoFactorRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("get two factor", ctx); err != nil {
		return nil, err
	}
	var (
		enabled        sql.NullBool
		twoFactorID    sql.NullString
		hasSecret      sql.NullBool
		hasBackupCodes sql.NullBool
	)
	err = s.db.QueryRowContext(ctx, `SELECT
		u.two_factor_enabled,
		tf.id,
		(tf.secret IS NOT NULL) AS has_secret,
		(tf.backup_codes IS NOT NULL) AS has_backup_codes
		FROM users u
		LEFT JOIN LATERAL (
			SELECT id, secret, backup_codes
			FROM two_factor
			WHERE user_id = u.id
			ORDER BY id DESC
			LIMIT 1
		) tf ON TRUE
		WHERE u.id = $1`, userID).Scan(&enabled, &twoFactorID, &hasSecret, &hasBackupCodes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get two factor", ctx, err)
	}
	return &TwoFactorRecord{
		Configured:     twoFactorID.Valid,
		Enabled:        enabled.Valid && enabled.Bool,
		ID:             twoFactorID.String,
		UserID:         userID,
		HasSecret:      hasSecret.Valid && hasSecret.Bool,
		HasBackupCodes: hasBackupCodes.Valid && hasBackupCodes.Bool,
	}, nil
}

// Set replaces the caller's two_factor rows with one new row and enables
// users.two_factor_enabled in the same transaction. The baseline enable flow
// deletes existing rows before inserting. A missing user returns (nil, nil).
func (s *TwoFactorStore) Set(ctx context.Context, params SetTwoFactorParams) (*TwoFactorRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("set two factor", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Secret) == "" {
		return nil, ErrAuthInvalidArgument
	}
	if strings.TrimSpace(params.BackupCodes) == "" {
		return nil, ErrAuthInvalidArgument
	}
	id, err := s.newID("two factor")
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapAuthDBError("begin set two factor transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("lock user for two factor", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM two_factor WHERE user_id = $1`, userID); err != nil {
		return nil, mapAuthDBError("delete existing two factor", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO two_factor
		(id, user_id, secret, backup_codes) VALUES ($1, $2, $3, $4)`,
		id, userID, params.Secret, params.BackupCodes); err != nil {
		return nil, mapAuthDBError("insert two factor", ctx, err)
	}
	now := s.utcNow()
	if _, err := tx.ExecContext(ctx, `UPDATE users
		SET two_factor_enabled = true, updated_at = $2 WHERE id = $1`, userID, now); err != nil {
		return nil, mapAuthDBError("enable two factor flag", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapAuthDBError("commit set two factor", ctx, err)
	}
	return &TwoFactorRecord{
		Configured:     true,
		Enabled:        true,
		ID:             id,
		UserID:         userID,
		HasSecret:      true,
		HasBackupCodes: true,
	}, nil
}

// Delete removes every two_factor row owned by the caller and clears
// users.two_factor_enabled in one transaction.
func (s *TwoFactorStore) Delete(ctx context.Context) (int64, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return 0, err
	}
	if err := authContextError("delete two factor", ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapAuthDBError("begin delete two factor transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `DELETE FROM two_factor WHERE user_id = $1`, userID)
	if err != nil {
		return 0, mapAuthDBError("delete two factor", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapAuthDBError("delete two factor", ctx, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users
		SET two_factor_enabled = false, updated_at = $2 WHERE id = $1`,
		userID, s.utcNow()); err != nil {
		return 0, mapAuthDBError("disable two factor flag", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, mapAuthDBError("commit delete two factor", ctx, err)
	}
	return deleted, nil
}
