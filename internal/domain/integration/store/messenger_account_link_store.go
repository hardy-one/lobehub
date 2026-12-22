package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const messengerAccountLinkColumns = `id::text, user_id, workspace_id,
	platform, tenant_id, platform_user_id, platform_username, application_id,
	(credentials IS NOT NULL AND credentials <> '') AS has_credentials,
	active_agent_id, accessed_at, created_at, updated_at`

// MessengerAccountLinkStore is the per-user PostgreSQL store for
// public.messenger_account_links. Every operation is scoped by user_id; the
// row's workspace_id is the active routing scope derived from active_agent_id,
// not an ownership boundary.
type MessengerAccountLinkStore struct {
	db     *sql.DB
	userID string
	now    func() time.Time
}

// NewMessengerAccountLinkStore creates a per-user messenger link store.
func NewMessengerAccountLinkStore(
	db *sql.DB,
	opts MessengerAccountLinkStoreOptions,
) *MessengerAccountLinkStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &MessengerAccountLinkStore{
		db:     db,
		userID: strings.TrimSpace(opts.UserID),
		now:    now,
	}
}

func scanMessengerAccountLink(row rowScanner) (*MessengerAccountLinkRecord, error) {
	var (
		rec           MessengerAccountLinkRecord
		workspaceID   sql.NullString
		platformUser  sql.NullString
		applicationID sql.NullString
		activeAgentID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserID,
		&workspaceID,
		&rec.Platform,
		&rec.TenantID,
		&rec.PlatformUserID,
		&platformUser,
		&applicationID,
		&rec.HasCredentials,
		&activeAgentID,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.PlatformUsername = nullableString(platformUser)
	rec.ApplicationID = nullableString(applicationID)
	rec.ActiveAgentID = nullableString(activeAgentID)
	return &rec, nil
}

func findMessengerLinkByPlatformUser(
	ctx context.Context,
	q dbTX,
	platform, tenantID, platformUserID string,
) (*MessengerAccountLinkRecord, error) {
	rec, err := scanMessengerAccountLink(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE platform = $1 AND tenant_id = $2 AND platform_user_id = $3
		LIMIT 1`, messengerAccountLinkColumns),
		platform, tenantID, platformUserID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find messenger account link by identity", ctx, err)
	}
	return rec, nil
}

func findMessengerLinkByUserPlatformTenant(
	ctx context.Context,
	q dbTX,
	userID, platform, tenantID string,
) (*MessengerAccountLinkRecord, error) {
	rec, err := scanMessengerAccountLink(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE user_id = $1 AND platform = $2 AND tenant_id = $3
		LIMIT 1`, messengerAccountLinkColumns),
		userID, platform, tenantID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find messenger account link by user scope", ctx, err)
	}
	return rec, nil
}

func findMessengerLinkByApplication(
	ctx context.Context,
	q dbTX,
	platform, tenantID, applicationID string,
) (*MessengerAccountLinkRecord, error) {
	rec, err := scanMessengerAccountLink(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE platform = $1 AND tenant_id = $2 AND application_id = $3
		LIMIT 1`, messengerAccountLinkColumns),
		platform, tenantID, applicationID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find messenger account link by application", ctx, err)
	}
	return rec, nil
}

func (s *MessengerAccountLinkStore) classifyUpsertError(
	ctx context.Context,
	err error,
	platform, tenantID string,
	applicationID *string,
) error {
	mapped := mapDBError("upsert messenger account link", ctx, err)
	if errors.Is(mapped, ErrLinkApplicationConflict) && applicationID != nil {
		claimed, findErr := findMessengerLinkByApplication(
			ctx, s.db, platform, tenantID, *applicationID,
		)
		if findErr == nil {
			if claimed.UserID != s.userID {
				return ErrLinkIdentityConflict
			}
			return ErrLinkRelinkRequired
		}
	}
	return mapped
}

func (s *MessengerAccountLinkStore) scopeConditions(b *queryBuilder) []string {
	return []string{"user_id = " + b.add(s.userID)}
}

func (s *MessengerAccountLinkStore) updateExisting(
	ctx context.Context,
	id string,
	input UpsertMessengerAccountLinkInput,
	now time.Time,
) (*MessengerAccountLinkRecord, error) {
	b := &queryBuilder{}
	sets := []string{"platform_username = " + b.add(nullableStringArg(input.PlatformUsername))}
	if input.ActiveAgentID.Set {
		sets = append(sets,
			"active_agent_id = "+b.add(nullableStringArg(input.ActiveAgentID.Value)),
			"workspace_id = "+b.add(nullableStringArg(input.WorkspaceID)),
		)
	}
	if input.ApplicationID.Set {
		sets = append(sets, "application_id = "+b.add(nullableStringArg(input.ApplicationID.Value)))
	}
	if input.CredentialsCiphertext != nil {
		sets = append(sets, "credentials = "+b.add(*input.CredentialsCiphertext))
	}
	sets = append(sets, "updated_at = "+b.add(now))
	idArg := b.add(id)
	userArg := b.add(s.userID)

	rec, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE messenger_account_links SET %s
		WHERE id = %s::uuid AND user_id = %s
		RETURNING %s`,
		strings.Join(sets, ", "), idArg, userArg, messengerAccountLinkColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		var applicationID *string
		if input.ApplicationID.Set {
			applicationID = input.ApplicationID.Value
		}
		return nil, s.classifyUpsertError(
			ctx, err, input.Platform, input.TenantID, applicationID,
		)
	}
	return rec, nil
}

// UpsertForPlatform mirrors MessengerAccountLinkModel.upsertForPlatform:
//  1. claim (user_id, platform, tenant_id) with ON CONFLICT DO NOTHING;
//  2. resolve an existing link by (platform, tenant, platform_user_id) and
//     reject if it belongs to another user;
//  3. resolve the caller's link for (platform, tenant) and require an explicit
//     unlink before switching IM identities;
//  4. surface unique conflicts for the optional application_id claim.
func (s *MessengerAccountLinkStore) UpsertForPlatform(
	ctx context.Context,
	input UpsertMessengerAccountLinkInput,
) (*MessengerAccountLinkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("upsert messenger account link", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, invalidInputError("upsert messenger account link", "user id is required")
	}
	if strings.TrimSpace(input.Platform) == "" || strings.TrimSpace(input.PlatformUserID) == "" {
		return nil, invalidInputError(
			"upsert messenger account link",
			"platform and platform user id are required",
		)
	}
	now := s.now()
	workspaceArg := any(nil)
	activeAgentArg := any(nil)
	if input.ActiveAgentID.Set {
		activeAgentArg = nullableStringArg(input.ActiveAgentID.Value)
		workspaceArg = nullableStringArg(input.WorkspaceID)
	}
	applicationArg := any(nil)
	if input.ApplicationID.Set && input.ApplicationID.Value != nil {
		applicationArg = *input.ApplicationID.Value
	}

	inserted, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO messenger_account_links (
			user_id, workspace_id, platform, tenant_id, platform_user_id,
			platform_username, application_id, credentials, active_agent_id,
			accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10, $10)
		ON CONFLICT (user_id, platform, tenant_id) DO NOTHING
		RETURNING %s`, messengerAccountLinkColumns),
		s.userID,
		workspaceArg,
		input.Platform,
		input.TenantID,
		input.PlatformUserID,
		nullableStringArg(input.PlatformUsername),
		applicationArg,
		nullableStringArg(input.CredentialsCiphertext),
		activeAgentArg,
		now,
	))
	if err == nil {
		return inserted, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		var applicationID *string
		if input.ApplicationID.Set && input.ApplicationID.Value != nil {
			applicationID = input.ApplicationID.Value
		}
		return nil, s.classifyUpsertError(
			ctx, err, input.Platform, input.TenantID, applicationID,
		)
	}

	byIdentity, findErr := findMessengerLinkByPlatformUser(
		ctx, s.db, input.Platform, input.TenantID, input.PlatformUserID,
	)
	if findErr == nil {
		if byIdentity.UserID != s.userID {
			return nil, ErrLinkIdentityConflict
		}
		return s.updateExisting(ctx, byIdentity.ID, input, now)
	}
	if !errors.Is(findErr, ErrNotFound) {
		return nil, findErr
	}

	existing, findErr := findMessengerLinkByUserPlatformTenant(
		ctx, s.db, s.userID, input.Platform, input.TenantID,
	)
	if findErr == nil {
		if existing.PlatformUserID != input.PlatformUserID {
			return nil, ErrLinkRelinkRequired
		}
		return s.updateExisting(ctx, existing.ID, input, now)
	}
	if !errors.Is(findErr, ErrNotFound) {
		return nil, findErr
	}
	return nil, ErrConflict
}

// GetByPlatform returns the caller's link for one platform (and optional
// tenant), or ErrNotFound.
func (s *MessengerAccountLinkStore) GetByPlatform(
	ctx context.Context,
	platform string,
	tenantID *string,
) (*MessengerAccountLinkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get messenger account link", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, ErrNotFound
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "platform = "+b.add(platform))
	if tenantID != nil {
		conditions = append(conditions, "tenant_id = "+b.add(*tenantID))
	}
	rec, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE %s
		ORDER BY created_at ASC, id ASC
		LIMIT 1`,
		messengerAccountLinkColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get messenger account link", ctx, err)
	}
	return rec, nil
}

// GetByID returns one caller-owned link by uuid, optionally filtered by
// platform.
func (s *MessengerAccountLinkStore) GetByID(
	ctx context.Context,
	id string,
	platform *string,
) (*MessengerAccountLinkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get messenger account link by id", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, ErrNotFound
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	if platform != nil && strings.TrimSpace(*platform) != "" {
		conditions = append(conditions, "platform = "+b.add(*platform))
	}
	rec, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links WHERE %s LIMIT 1`,
		messengerAccountLinkColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get messenger account link by id", ctx, err)
	}
	return rec, nil
}

// List returns all caller-owned links ordered by created_at ASC, id ASC.
func (s *MessengerAccountLinkStore) List(ctx context.Context) ([]*MessengerAccountLinkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list messenger account links", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return []*MessengerAccountLinkRecord{}, nil
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC`, messengerAccountLinkColumns),
		s.userID,
	)
	if err != nil {
		return nil, mapDBError("list messenger account links", ctx, err)
	}
	defer rows.Close()
	items := make([]*MessengerAccountLinkRecord, 0)
	for rows.Next() {
		rec, err := scanMessengerAccountLink(rows)
		if err != nil {
			return nil, mapDBError("list messenger account links", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list messenger account links", ctx, err)
	}
	return items, nil
}

// SetActiveAgent switches or clears the agent routed by the caller's link,
// updating the derived workspace scope at the same time.
func (s *MessengerAccountLinkStore) SetActiveAgent(
	ctx context.Context,
	platform string,
	tenantID *string,
	agentID *string,
	workspaceID *string,
) (*MessengerAccountLinkRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("set messenger account link active agent", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, ErrNotFound
	}
	b := &queryBuilder{}
	sets := []string{
		"active_agent_id = " + b.add(nullableStringArg(agentID)),
		"workspace_id = " + b.add(nullableStringArg(workspaceID)),
		"updated_at = " + b.add(s.now()),
	}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "platform = "+b.add(platform))
	if tenantID != nil {
		conditions = append(conditions, "tenant_id = "+b.add(*tenantID))
	}
	rec, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE messenger_account_links SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "),
		messengerAccountLinkColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("set messenger account link active agent", ctx, err)
	}
	return rec, nil
}

// DeleteByPlatform deletes the caller's links for a platform (and optional
// tenant) and returns the number of deleted rows.
func (s *MessengerAccountLinkStore) DeleteByPlatform(
	ctx context.Context,
	platform string,
	tenantID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete messenger account links", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "platform = "+b.add(platform))
	if tenantID != nil {
		conditions = append(conditions, "tenant_id = "+b.add(*tenantID))
	}
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM messenger_account_links WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("delete messenger account links", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete messenger account links", ctx, err)
	}
	return affected, nil
}

// DeleteByID deletes one caller-owned link.
func (s *MessengerAccountLinkStore) DeleteByID(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete messenger account link", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM messenger_account_links WHERE id = $1::uuid AND user_id = $2`,
		normalized, s.userID,
	)
	if err != nil {
		return mapDBError("delete messenger account link", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete messenger account link", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// GetCredentialsCiphertext returns the encrypted credentials blob for one
// caller-owned link. It is the only reader of the column and must never be
// called by API projections.
func (s *MessengerAccountLinkStore) GetCredentialsCiphertext(
	ctx context.Context,
	id, platform string,
) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("get messenger account link credentials", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, `
		SELECT credentials FROM messenger_account_links
		WHERE id = $1::uuid AND user_id = $2 AND platform = $3 LIMIT 1`,
		normalized, s.userID, platform,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, mapDBError("get messenger account link credentials", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}

// FindByPlatformUser is the server-wide safe lookup by platform identity.
func (s *MessengerAccountLinkStore) FindByPlatformUser(
	ctx context.Context,
	platform, platformUserID, tenantID string,
) (*MessengerAccountLinkRecord, error) {
	const op = "find messenger account link by platform user"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(platformUserID) == "" {
		return nil, invalidInputError(op, "platform and platform user id are required")
	}
	rec, err := findMessengerLinkByPlatformUser(ctx, s.db, platform, tenantID, platformUserID)
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// FindByPlatformUserWithCredentials returns the server-only link record with
// its encrypted credentials blob; applicationID optionally narrows the match.
func (s *MessengerAccountLinkStore) FindByPlatformUserWithCredentials(
	ctx context.Context,
	platform, platformUserID, tenantID, applicationID string,
) (*MessengerAccountLinkRuntimeRecord, error) {
	const op = "find messenger account link with credentials"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"platform = " + b.add(platform),
		"tenant_id = " + b.add(tenantID),
		"platform_user_id = " + b.add(platformUserID),
	}
	if strings.TrimSpace(applicationID) != "" {
		conditions = append(conditions, "application_id = "+b.add(applicationID))
	}
	rec, err := scanMessengerAccountLink(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE %s LIMIT 1`, messengerAccountLinkColumns, strings.Join(conditions, " AND ")),
		b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	ciphertext, err := s.credentialsByID(ctx, rec.ID)
	if err != nil {
		return nil, err
	}
	return &MessengerAccountLinkRuntimeRecord{
		MessengerAccountLinkRecord: *rec,
		CredentialsCiphertext:      ciphertext,
	}, nil
}

// FindAllByPlatformWithCredentials returns every link for platform plus its
// encrypted credentials. It is server-only (polling reconcile / migrations).
func (s *MessengerAccountLinkStore) FindAllByPlatformWithCredentials(
	ctx context.Context,
	platform string,
) ([]*MessengerAccountLinkRuntimeRecord, error) {
	const op = "find all platform account links with credentials"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE platform = $1
		ORDER BY created_at ASC, id ASC`, messengerAccountLinkColumns), platform)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	var records []*MessengerAccountLinkRecord
	for rows.Next() {
		rec, scanErr := scanMessengerAccountLink(rows)
		if scanErr != nil {
			rows.Close()
			return nil, mapDBError(op, ctx, scanErr)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapDBError(op, ctx, err)
	}
	rows.Close()
	items := make([]*MessengerAccountLinkRuntimeRecord, 0, len(records))
	for _, rec := range records {
		ciphertext, cipherErr := s.credentialsByID(ctx, rec.ID)
		if cipherErr != nil {
			return nil, cipherErr
		}
		items = append(items, &MessengerAccountLinkRuntimeRecord{
			MessengerAccountLinkRecord: *rec,
			CredentialsCiphertext:      ciphertext,
		})
	}
	return items, nil
}

// FindByUserIDs resolves the safe links of userIDs inside the given scope
// (workspaceID nil means personal scope).
func (s *MessengerAccountLinkStore) FindByUserIDs(
	ctx context.Context,
	userIDs []string,
	workspaceID *string,
) ([]*MessengerAccountLinkRecord, error) {
	const op = "find messenger account links by user ids"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(userIDs) == 0 {
		return []*MessengerAccountLinkRecord{}, nil
	}
	encoded, err := json.Marshal(userIDs)
	if err != nil {
		return nil, invalidInputError(op, "invalid user ids")
	}
	conditions := []string{"user_id = ANY(ARRAY(SELECT jsonb_array_elements_text($1::jsonb)))"}
	args := []any{string(encoded)}
	if workspaceID != nil && strings.TrimSpace(*workspaceID) != "" {
		conditions = append(conditions, "workspace_id = $2")
		args = append(args, strings.TrimSpace(*workspaceID))
	} else {
		conditions = append(conditions, "workspace_id IS NULL")
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM messenger_account_links
		WHERE %s
		ORDER BY created_at ASC, id ASC`,
		messengerAccountLinkColumns, strings.Join(conditions, " AND ")), args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*MessengerAccountLinkRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMessengerAccountLink(rows)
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

func (s *MessengerAccountLinkStore) credentialsByID(ctx context.Context, id string) (string, error) {
	var ciphertext sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT credentials FROM messenger_account_links WHERE id = $1::uuid`, id).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", mapDBError("read messenger account link credentials", ctx, err)
	}
	return ciphertext.String, nil
}
