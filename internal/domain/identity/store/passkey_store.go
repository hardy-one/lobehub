package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const passkeySelectColumns = `id, "userId", "credentialID", "publicKey", counter,
	"deviceType", "backedUp", transports, aaguid, name, "createdAt"`

// PasskeyStore is the PostgreSQL store for public.passkey. Its columns use
// quoted camelCase names from the baseline Better Auth Drizzle schema.
type PasskeyStore struct {
	db     *sql.DB
	userID string
	authRuntime
}

// NewPasskeyStore creates a per-request passkey store. A nil db is accepted;
// every operation then returns ErrNilDB.
func NewPasskeyStore(db *sql.DB, opts AuthStoreOptions) *PasskeyStore {
	return &PasskeyStore{db: db, userID: opts.UserID, authRuntime: newAuthRuntime(opts)}
}

func (s *PasskeyStore) scopedUserID() (string, error) {
	if s == nil || s.db == nil {
		return "", ErrNilDB
	}
	return requireAuthUserID(s.userID)
}

func scanPasskey(scanner rowScanner) (*PasskeyRecord, error) {
	var (
		rec        PasskeyRecord
		counter    sql.NullInt32
		deviceType sql.NullString
		backedUp   sql.NullBool
		transports sql.NullString
		aaguid     sql.NullString
		name       sql.NullString
		createdAt  sql.NullTime
	)
	if err := scanner.Scan(
		&rec.ID, &rec.UserID, &rec.CredentialID, &rec.PublicKey, &counter,
		&deviceType, &backedUp, &transports, &aaguid, &name, &createdAt,
	); err != nil {
		return nil, err
	}
	rec.Counter = nullableInt32Value(counter)
	rec.DeviceType = nullableStringValue(deviceType)
	rec.BackedUp = nullableBoolValue(backedUp)
	rec.Transports = nullableStringValue(transports)
	rec.AAGUID = nullableStringValue(aaguid)
	rec.Name = nullableStringValue(name)
	rec.CreatedAt = nullableTimeValue(createdAt)
	return &rec, nil
}

// List returns the caller's passkeys ordered by createdAt ASC NULLS LAST, id
// ASC.
func (s *PasskeyStore) List(ctx context.Context, page AuthPageOptions) ([]PasskeyRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("list passkeys", ctx); err != nil {
		return nil, err
	}
	offset, limit, err := normalizeAuthPage(page)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+passkeySelectColumns+`
		FROM passkey WHERE "userId" = $1
		ORDER BY "createdAt" ASC NULLS LAST, id ASC LIMIT $2 OFFSET $3`,
		userID, limit, offset)
	if err != nil {
		return nil, mapAuthDBError("list passkeys", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]PasskeyRecord, 0)
	for rows.Next() {
		rec, scanErr := scanPasskey(rows)
		if scanErr != nil {
			return nil, mapAuthDBError("scan passkey", ctx, scanErr)
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapAuthDBError("iterate passkeys", ctx, err)
	}
	return records, nil
}

// Get returns one owned passkey, or (nil, nil) when missing or out of scope.
func (s *PasskeyStore) Get(ctx context.Context, id string) (*PasskeyRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("get passkey", ctx); err != nil {
		return nil, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return nil, err
	}
	rec, err := scanPasskey(s.db.QueryRowContext(ctx,
		`SELECT `+passkeySelectColumns+` FROM passkey WHERE id = $1 AND "userId" = $2`,
		id, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("get passkey", ctx, err)
	}
	return rec, nil
}

// CredentialExists reports whether any passkey row uses credentialID. The
// baseline unique index is global across users, so this lookup is intentionally
// not user-scoped and reveals no owner.
func (s *PasskeyStore) CredentialExists(ctx context.Context, credentialID string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := authContextError("check passkey credential id", ctx); err != nil {
		return false, err
	}
	credentialID, err := requireAuthText(credentialID, "credential_id")
	if err != nil {
		return false, err
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM passkey WHERE "credentialID" = $1)`,
		credentialID).Scan(&exists); err != nil {
		return false, mapAuthDBError("check passkey credential id", ctx, err)
	}
	return exists, nil
}

// Create registers one passkey for the caller.
func (s *PasskeyStore) Create(ctx context.Context, params CreatePasskeyParams) (*PasskeyRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("create passkey", ctx); err != nil {
		return nil, err
	}
	credentialID, err := requireAuthText(params.CredentialID, "credential_id")
	if err != nil {
		return nil, err
	}
	publicKey, err := requireAuthText(params.PublicKey, "public_key")
	if err != nil {
		return nil, err
	}
	id := params.ID
	if strings.TrimSpace(id) == "" {
		id, err = s.newID("passkey")
		if err != nil {
			return nil, err
		}
	}
	var counter any
	if params.Counter != nil {
		counter = *params.Counter
	}
	rec, err := scanPasskey(s.db.QueryRowContext(ctx, `INSERT INTO passkey
		(id, "userId", "credentialID", "publicKey", counter, "deviceType",
		 "backedUp", transports, aaguid, name, "createdAt")
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING `+passkeySelectColumns,
		id, userID, credentialID, publicKey, counter, ptrValue(params.DeviceType),
		ptrValue(params.BackedUp), ptrValue(params.Transports), ptrValue(params.AAGUID),
		ptrValue(params.Name), s.utcNow()))
	if err != nil {
		return nil, mapAuthDBError("create passkey", ctx, err)
	}
	return rec, nil
}

// Update applies a partial update to one owned passkey.
func (s *PasskeyStore) Update(ctx context.Context, id string, params UpdatePasskeyParams) (*PasskeyRecord, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return nil, err
	}
	if err := authContextError("update passkey", ctx); err != nil {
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
	addStringPatch("name", params.Name)
	if params.Counter.Set {
		addValue("counter", ptrValue(params.Counter.Value))
	}
	addStringPatch(`"deviceType"`, params.DeviceType)
	if params.BackedUp.Set {
		addValue(`"backedUp"`, ptrValue(params.BackedUp.Value))
	}
	addStringPatch("transports", params.Transports)
	addStringPatch("aaguid", params.AAGUID)
	if len(sets) == 0 {
		return nil, ErrAuthEmptyUpdate
	}
	rec, err := scanPasskey(s.db.QueryRowContext(ctx, `UPDATE passkey SET `+
		strings.Join(sets, ", ")+` WHERE id = $1 AND "userId" = $2 RETURNING `+
		passkeySelectColumns, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, mapAuthDBError("update passkey", ctx, err)
	}
	return rec, nil
}

// Delete removes one owned passkey.
func (s *PasskeyStore) Delete(ctx context.Context, id string) (bool, error) {
	userID, err := s.scopedUserID()
	if err != nil {
		return false, err
	}
	if err := authContextError("delete passkey", ctx); err != nil {
		return false, err
	}
	id, err = requireAuthText(id, "id")
	if err != nil {
		return false, err
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM passkey WHERE id = $1 AND "userId" = $2`, id, userID)
	if err != nil {
		return false, mapAuthDBError("delete passkey", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapAuthDBError("delete passkey", ctx, err)
	}
	return affected > 0, nil
}
