package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const messengerInstallationColumns = `id::text, platform, tenant_id,
	application_id, account_id,
	(credentials IS NOT NULL AND credentials <> '') AS has_credentials,
	metadata, token_expires_at, installed_by_user_id,
	installed_by_platform_user_id, revoked_at, accessed_at, created_at, updated_at`

// MessengerInstallationStore is the installer-scoped PostgreSQL store for
// public.messenger_installations. It is immutable after construction and safe
// for concurrent use; construct one per request.
type MessengerInstallationStore struct {
	db              *sql.DB
	installerUserID string
	now             func() time.Time
}

// NewMessengerInstallationStore creates a per-request installation store.
func NewMessengerInstallationStore(
	db *sql.DB,
	opts MessengerInstallationStoreOptions,
) *MessengerInstallationStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &MessengerInstallationStore{
		db:              db,
		installerUserID: strings.TrimSpace(opts.InstallerUserID),
		now:             now,
	}
}

func scanMessengerInstallation(row rowScanner) (*MessengerInstallationRecord, error) {
	var (
		rec                       MessengerInstallationRecord
		accountID                 sql.NullString
		metadataRaw               []byte
		tokenExpiresAt            sql.NullTime
		installedByUserID         sql.NullString
		installedByPlatformUserID sql.NullString
		revokedAt                 sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Platform,
		&rec.TenantID,
		&rec.ApplicationID,
		&accountID,
		&rec.HasCredentials,
		&metadataRaw,
		&tokenExpiresAt,
		&installedByUserID,
		&installedByPlatformUserID,
		&revokedAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.AccountID = nullableString(accountID)
	rec.TokenExpiresAt = nullableTime(tokenExpiresAt)
	rec.InstalledByUserID = nullableString(installedByUserID)
	rec.InstalledByPlatformUserID = nullableString(installedByPlatformUserID)
	rec.RevokedAt = nullableTime(revokedAt)
	metadata, err := decodeJSONObject(metadataRaw)
	if err != nil {
		return nil, err
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	rec.Metadata = metadata
	return &rec, nil
}

func (s *MessengerInstallationStore) scopeConditions(b *queryBuilder) []string {
	return []string{"installed_by_user_id = " + b.add(s.installerUserID)}
}

// Upsert inserts or updates one installation keyed by
// (platform, application_id, tenant_id). Re-installing updates credentials,
// metadata, provenance and expiry while preserving id/created_at and clearing
// revoked_at. An existing row installed by another LobeHub user is never
// overwritten.
func (s *MessengerInstallationStore) Upsert(
	ctx context.Context,
	input UpsertMessengerInstallationInput,
) (*MessengerInstallationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("upsert messenger installation", ctx); err != nil {
		return nil, err
	}
	if s.installerUserID == "" {
		return nil, invalidInputError("upsert messenger installation", "installer user id is required")
	}
	if strings.TrimSpace(input.Platform) == "" || strings.TrimSpace(input.TenantID) == "" ||
		strings.TrimSpace(input.ApplicationID) == "" ||
		strings.TrimSpace(input.CredentialsCiphertext) == "" {
		return nil, invalidInputError(
			"upsert messenger installation",
			"platform, tenant, application id and encrypted credentials are required",
		)
	}
	metadataArg, err := encodeJSONObjectArg(orEmptyObject(input.Metadata))
	if err != nil {
		return nil, invalidInputError("upsert messenger installation", err.Error())
	}
	now := s.now()
	rec, err := scanMessengerInstallation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO messenger_installations (
			platform, tenant_id, application_id, account_id, credentials,
			metadata, token_expires_at, installed_by_user_id,
			installed_by_platform_user_id, revoked_at, accessed_at, created_at,
			updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, NULL, $10, $10, $10)
		ON CONFLICT (platform, application_id, tenant_id) DO UPDATE SET
			account_id = EXCLUDED.account_id,
			credentials = EXCLUDED.credentials,
			metadata = EXCLUDED.metadata,
			token_expires_at = EXCLUDED.token_expires_at,
			installed_by_user_id = EXCLUDED.installed_by_user_id,
			installed_by_platform_user_id = EXCLUDED.installed_by_platform_user_id,
			revoked_at = NULL,
			updated_at = EXCLUDED.updated_at
		WHERE messenger_installations.installed_by_user_id IS NULL
			OR messenger_installations.installed_by_user_id = EXCLUDED.installed_by_user_id
		RETURNING %s`, messengerInstallationColumns),
		input.Platform,
		input.TenantID,
		input.ApplicationID,
		nullableStringArg(input.AccountID),
		input.CredentialsCiphertext,
		metadataArg,
		nullableTimeArg(input.TokenExpiresAt),
		s.installerUserID,
		nullableStringArg(input.InstalledByPlatformUserID),
		now,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInstallationOwnedByOther
	}
	if err != nil {
		return nil, mapDBError("upsert messenger installation", ctx, err)
	}
	return rec, nil
}

// GetByID returns one caller-owned installation by uuid or ErrNotFound.
func (s *MessengerInstallationStore) GetByID(
	ctx context.Context,
	id string,
) (*MessengerInstallationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get messenger installation", ctx); err != nil {
		return nil, err
	}
	if s.installerUserID == "" {
		return nil, ErrNotFound
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanMessengerInstallation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_installations WHERE %s LIMIT 1`,
		messengerInstallationColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get messenger installation", ctx, err)
	}
	return rec, nil
}

// ListActive returns active (non-revoked) caller-owned installations ordered
// by created_at DESC, id ASC, optionally filtered by platform.
func (s *MessengerInstallationStore) ListActive(
	ctx context.Context,
	platform *string,
) ([]*MessengerInstallationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list messenger installations", ctx); err != nil {
		return nil, err
	}
	if s.installerUserID == "" {
		return []*MessengerInstallationRecord{}, nil
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "revoked_at IS NULL")
	if platform != nil && strings.TrimSpace(*platform) != "" {
		conditions = append(conditions, "platform = "+b.add(*platform))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_installations
		WHERE %s
		ORDER BY created_at DESC, id ASC`,
		messengerInstallationColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list messenger installations", ctx, err)
	}
	defer rows.Close()
	items := make([]*MessengerInstallationRecord, 0)
	for rows.Next() {
		rec, err := scanMessengerInstallation(rows)
		if err != nil {
			return nil, mapDBError("list messenger installations", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list messenger installations", ctx, err)
	}
	return items, nil
}

// Revoke marks one caller-owned installation revoked. Revoking an already
// revoked row is idempotent and returns its unchanged state.
func (s *MessengerInstallationStore) Revoke(
	ctx context.Context,
	id string,
) (*MessengerInstallationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("revoke messenger installation", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	if s.installerUserID == "" {
		return nil, ErrNotFound
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"id = "+b.add(normalized)+"::uuid",
		"revoked_at IS NULL",
	)
	rec, err := scanMessengerInstallation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE messenger_installations
		SET revoked_at = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg, nowArg, strings.Join(conditions, " AND "), messengerInstallationColumns),
		b.args...,
	))
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("revoke messenger installation", ctx, err)
	}
	return s.GetByID(ctx, normalized)
}

// RotateCredentials atomically replaces the encrypted credentials and expiry of
// one active caller-owned installation. A revoked row returns
// ErrInstallationRevoked.
func (s *MessengerInstallationStore) RotateCredentials(
	ctx context.Context,
	id, credentialsCiphertext string,
	tokenExpiresAt *time.Time,
) (*MessengerInstallationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("rotate messenger installation credentials", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(credentialsCiphertext) == "" {
		return nil, invalidInputError(
			"rotate messenger installation credentials",
			"encrypted credentials are required",
		)
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	credentialsArg := b.add(credentialsCiphertext)
	expiresArg := b.add(nullableTimeArg(tokenExpiresAt))
	nowArg := b.add(s.now())
	conditions := s.scopeConditions(b)
	conditions = append(conditions,
		"id = "+b.add(normalized)+"::uuid",
		"revoked_at IS NULL",
	)
	rec, err := scanMessengerInstallation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE messenger_installations
		SET credentials = %s, token_expires_at = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		credentialsArg, expiresArg, nowArg, strings.Join(conditions, " AND "),
		messengerInstallationColumns),
		b.args...,
	))
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("rotate messenger installation credentials", ctx, err)
	}
	existing, lookupErr := s.GetByID(ctx, normalized)
	if lookupErr != nil {
		return nil, lookupErr
	}
	if existing.RevokedAt != nil {
		return nil, ErrInstallationRevoked
	}
	return nil, ErrConflict
}

// GetCredentialsCiphertext returns the encrypted credentials blob for one
// caller-owned installation. It is the only reader of the column and must
// never be called by API projections.
func (s *MessengerInstallationStore) GetCredentialsCiphertext(
	ctx context.Context,
	id string,
) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("get messenger installation credentials", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT credentials FROM messenger_installations WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, mapDBError("get messenger installation credentials", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}

// FindByTenant is the server-wide active installation lookup (revoked rows
// excluded). An empty applicationID matches any application for the tenant.
func (s *MessengerInstallationStore) FindByTenant(
	ctx context.Context,
	platform, tenantID, applicationID string,
) (*MessengerInstallationRecord, error) {
	const op = "find messenger installation by tenant"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	conditions := []string{"platform = $1", "tenant_id = $2", "revoked_at IS NULL"}
	args := []any{platform, tenantID}
	if strings.TrimSpace(applicationID) != "" {
		args = append(args, applicationID)
		conditions = append(conditions, fmt.Sprintf("application_id = $%d", len(args)))
	}
	rec, err := scanMessengerInstallation(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_installations
		WHERE %s
		ORDER BY created_at ASC, id ASC
		LIMIT 1`, messengerInstallationColumns, strings.Join(conditions, " AND ")),
		args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// FindRuntimeByTenant returns the active installation and its encrypted
// credentials for post-authorization gateway runtime use.
func (s *MessengerInstallationStore) FindRuntimeByTenant(
	ctx context.Context,
	platform, tenantID, applicationID string,
) (*MessengerInstallationRuntimeRecord, error) {
	const op = "find runtime messenger installation by tenant"
	rec, err := s.FindByTenant(ctx, platform, tenantID, applicationID)
	if err != nil {
		return nil, err
	}
	var ciphertext sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT credentials FROM messenger_installations WHERE id = $1::uuid`,
		rec.ID).Scan(&ciphertext); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &MessengerInstallationRuntimeRecord{
		MessengerInstallationRecord: *rec,
		CredentialsCiphertext:       ciphertext.String,
	}, nil
}

// ListExpiringSoon returns active installations whose token expires within
// within from s.now(), excluding rows that already expired more than 24h ago.
func (s *MessengerInstallationStore) ListExpiringSoon(
	ctx context.Context,
	within time.Duration,
) ([]*MessengerInstallationRecord, error) {
	const op = "list expiring messenger installations"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	now := s.now()
	cutoff := now.Add(within)
	floor := now.Add(-24 * time.Hour)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_installations
		WHERE token_expires_at IS NOT NULL
		  AND revoked_at IS NULL
		  AND token_expires_at <= $1
		  AND token_expires_at > $2
		ORDER BY token_expires_at ASC, id ASC`, messengerInstallationColumns), cutoff, floor)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*MessengerInstallationRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMessengerInstallation(rows)
		if scanErr != nil {
			return nil, mapDBError(op, ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}
