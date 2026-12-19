package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const verificationSelectColumns = `id, identifier, value, expires_at, created_at, updated_at`

// VerificationStore is the PostgreSQL store for public.verifications. The
// table has no user_id column; callers that expose it to a user must apply the
// ownership check (core.VerificationOwnedBy) to every row.
type VerificationStore struct {
	db *sql.DB
	authRuntime
}

// NewVerificationStore creates a verification store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewVerificationStore(db *sql.DB, opts AuthStoreOptions) *VerificationStore {
	return &VerificationStore{db: db, authRuntime: newAuthRuntime(opts)}
}

func (s *VerificationStore) requireDB() error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	return nil
}

func scanVerification(scanner rowScanner) (*VerificationRecord, error) {
	var rec VerificationRecord
	if err := scanner.Scan(
		&rec.ID, &rec.Identifier, &rec.Value, &rec.ExpiresAt,
		&rec.CreatedAt, &rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return &rec, nil
}

// List returns verification rows ordered by created_at DESC, id ASC.
func (s *VerificationStore) List(ctx context.Context, opts ListVerificationsOptions) ([]VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("list verifications", ctx); err != nil {
		return nil, err
	}
	offset, limit, err := normalizeAuthPage(opts.Page)
	if err != nil {
		return nil, err
	}
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 5)
	if identifier := strings.TrimSpace(opts.Identifier); identifier != "" {
		args = append(args, identifier)
		conditions = append(conditions, fmt.Sprintf("identifier = $%d", len(args)))
	}
	ownerUserID := strings.TrimSpace(opts.OwnerUserID)
	ownerEmail := strings.TrimSpace(opts.OwnerEmail)
	if ownerUserID != "" {
		args = append(args, ownerUserID)
		userPlaceholder := fmt.Sprintf("$%d", len(args))
		parts := []string{
			"value = " + userPlaceholder,
			"position(" + userPlaceholder + " in identifier) > 0",
		}
		if ownerEmail != "" {
			args = append(args, ownerEmail)
			emailPlaceholder := fmt.Sprintf("$%d", len(args))
			parts = append(parts,
				"position(lower("+emailPlaceholder+") in lower(identifier)) > 0",
				"position(lower("+emailPlaceholder+") in lower(value)) > 0",
			)
		}
		conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	args = append(args, limit)
	limitPlaceholder := fmt.Sprintf("$%d", len(args))
	args = append(args, offset)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args))

	query := `SELECT ` + verificationSelectColumns + ` FROM verifications` + where +
		` ORDER BY created_at DESC, id ASC LIMIT ` + limitPlaceholder +
		` OFFSET ` + offsetPlaceholder
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapAuthDBError("list verifications", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]VerificationRecord, 0)
	for rows.Next() {
		rec, scanErr := scanVerification(rows)
		if scanErr != nil {
			return nil, mapAuthDBError("scan verification", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapAuthDBError("iterate verifications", ctx, err)
	}
	return records, nil
}

// GetByID returns one verification row, or (nil, nil) when missing.
func (s *VerificationStore) GetByID(ctx context.Context, id string) (*VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("get verification", ctx); err != nil {
		return nil, err
	}
	id, err := requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := scanVerification(s.db.QueryRowContext(ctx,
		`SELECT `+verificationSelectColumns+` FROM verifications WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get verification", ctx, err)
	}
	return rec, nil
}

// FindByIdentifier returns the latest verification row for an identifier
// (baseline order: created_at DESC, id DESC), or (nil, nil) when absent.
// Unlike Better Auth's read path, expired rows are not deleted implicitly;
// callers check expires_at with core.IsVerificationExpired.
func (s *VerificationStore) FindByIdentifier(ctx context.Context, identifier string) (*VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("find verification by identifier", ctx); err != nil {
		return nil, err
	}
	identifier, err := requireAuthText(identifier, "identifier")
	if err != nil {
		return nil, err
	}
	rec, err := scanVerification(s.db.QueryRowContext(ctx,
		`SELECT `+verificationSelectColumns+` FROM verifications
		 WHERE identifier = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, identifier))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("find verification by identifier", ctx, err)
	}
	return rec, nil
}

// Create inserts one verification row.
func (s *VerificationStore) Create(ctx context.Context, params CreateVerificationParams) (*VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("create verification", ctx); err != nil {
		return nil, err
	}
	identifier, err := requireAuthText(params.Identifier, "identifier")
	if err != nil {
		return nil, err
	}
	value, err := requireAuthText(params.Value, "value")
	if err != nil {
		return nil, err
	}
	expiresAt, err := requireAuthTime(params.ExpiresAt, "expires_at")
	if err != nil {
		return nil, err
	}
	id := params.ID
	if strings.TrimSpace(id) == "" {
		id, err = s.newID("verification")
		if err != nil {
			return nil, err
		}
	}
	now := s.utcNow()
	rec, err := scanVerification(s.db.QueryRowContext(ctx, `INSERT INTO verifications
		(id, identifier, value, expires_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)
		RETURNING `+verificationSelectColumns,
		id, identifier, value, expiresAt, now))
	if err != nil {
		return nil, mapAuthDBError("create verification", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to one verification row.
func (s *VerificationStore) Update(ctx context.Context, id string, params UpdateVerificationParams) (*VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("update verification", ctx); err != nil {
		return nil, err
	}
	id, err := requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	args := []any{id}
	sets := make([]string, 0, 4)
	addValue := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if params.Identifier != nil {
		identifier, identifierErr := requireAuthText(*params.Identifier, "identifier")
		if identifierErr != nil {
			return nil, identifierErr
		}
		addValue("identifier", identifier)
	}
	if params.Value != nil {
		value, valueErr := requireAuthText(*params.Value, "value")
		if valueErr != nil {
			return nil, valueErr
		}
		addValue("value", value)
	}
	if params.ExpiresAt != nil {
		expiresAt, timeErr := requireAuthTime(*params.ExpiresAt, "expires_at")
		if timeErr != nil {
			return nil, timeErr
		}
		addValue("expires_at", expiresAt)
	}
	if len(sets) == 0 {
		return nil, ErrAuthEmptyUpdate
	}
	addValue("updated_at", s.utcNow())
	rec, err := scanVerification(s.db.QueryRowContext(ctx, `UPDATE verifications SET `+
		strings.Join(sets, ", ")+` WHERE id = $1 RETURNING `+verificationSelectColumns, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("update verification", ctx, err)
	}
	return rec, nil
}

// DeleteByID removes one verification row.
func (s *VerificationStore) DeleteByID(ctx context.Context, id string) (bool, error) {
	if err := s.requireDB(); err != nil {
		return false, err
	}
	if err := authContextError("delete verification", ctx); err != nil {
		return false, err
	}
	id, err := requireAuthText(id, "id")
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM verifications WHERE id = $1`, id)
	if err != nil {
		return false, mapAuthDBError("delete verification", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("delete verification", ctx, err)
	}
	return affected > 0, nil
}

// DeleteByIdentifier removes every verification row for an identifier and
// returns the affected count.
func (s *VerificationStore) DeleteByIdentifier(ctx context.Context, identifier string) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if err := authContextError("delete verification by identifier", ctx); err != nil {
		return 0, err
	}
	identifier, err := requireAuthText(identifier, "identifier")
	if err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM verifications WHERE identifier = $1`, identifier)
	if err != nil {
		return 0, mapAuthDBError("delete verification by identifier", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapAuthDBError("delete verification by identifier", ctx, err)
	}
	return affected, nil
}

// DeleteExpired removes every verification row expired at or before the store
// clock.
func (s *VerificationStore) DeleteExpired(ctx context.Context) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if err := authContextError("delete expired verifications", ctx); err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM verifications WHERE expires_at <= $1`, s.utcNow())
	if err != nil {
		return 0, mapAuthDBError("delete expired verifications", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapAuthDBError("delete expired verifications", ctx, err)
	}
	return affected, nil
}

// Consume atomically consumes the latest verification row for identifier and
// deletes every row sharing that identifier (baseline
// internalAdapter.consumeVerificationValue semantics).
//
// The optional guard receives the locked row's identifier and value; when it
// returns false the transaction rolls back and nothing is deleted, returning
// (nil, nil). Expired rows are still deleted, but return (nil, nil).
func (s *VerificationStore) Consume(ctx context.Context, identifier string, guard func(identifier, value string) bool) (*VerificationRecord, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if err := authContextError("consume verification", ctx); err != nil {
		return nil, err
	}
	identifier, err := requireAuthText(identifier, "identifier")
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapAuthDBError("begin consume verification transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := scanVerification(tx.QueryRowContext(ctx,
		`SELECT `+verificationSelectColumns+` FROM verifications
		 WHERE identifier = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT 1 FOR UPDATE`, identifier))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("lock verification", ctx, err)
	}
	if guard != nil && !guard(rec.Identifier, rec.Value) {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM verifications WHERE identifier = $1`, identifier); err != nil {
		return nil, mapAuthDBError("delete consumed verification", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapAuthDBError("commit consume verification", ctx, err)
	}
	if !rec.ExpiresAt.After(s.utcNow()) {
		return nil, nil
	}
	return rec, nil
}
