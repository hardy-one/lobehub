package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentBotProviderColumns = `id::text, agent_id, user_id, workspace_id,
	platform, application_id,
	(credentials IS NOT NULL AND credentials <> '') AS has_credentials,
	enabled, settings, last_active_at, accessed_at, created_at, updated_at`

const systemBotProviderColumns = `id::text, platform, enabled,
	(credentials IS NOT NULL AND credentials <> '') AS has_credentials,
	application_id, settings, connection_mode, accessed_at, created_at, updated_at`

// AgentBotProviderStore is the PostgreSQL store for
// public.agent_bot_providers. It is immutable after construction and safe for
// concurrent use; construct one per request so UserID and WorkspaceID never
// leak across requests. Reads further require the bound agent to be usable in
// the caller's scope.
type AgentBotProviderStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewAgentBotProviderStore creates a per-request bot provider store.
func NewAgentBotProviderStore(db *sql.DB, opts AgentBotProviderStoreOptions) *AgentBotProviderStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentBotProviderStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanAgentBotProvider(row rowScanner) (*AgentBotProviderRecord, error) {
	var (
		rec         AgentBotProviderRecord
		workspaceID sql.NullString
		settingsRaw []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.AgentID,
		&rec.UserID,
		&workspaceID,
		&rec.Platform,
		&rec.ApplicationID,
		&rec.HasCredentials,
		&rec.Enabled,
		&settingsRaw,
		&rec.LastActiveAt,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, err
	}
	rec.Settings = settings
	return &rec, nil
}

func (s *AgentBotProviderStore) scopeConditions(b *queryBuilder) []string {
	var conditions []string
	if s.workspaceID == "" {
		conditions = append(conditions,
			"agent_bot_providers.user_id = "+b.add(s.userID),
			"agent_bot_providers.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions,
			"agent_bot_providers.workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions,
		agentUsableExistsSQL(b, "agent_bot_providers.agent_id", s.userID, s.workspaceID))
	return conditions
}

// Create inserts one scoped provider binding after verifying the agent is
// usable by the caller. CredentialsCiphertext must already be encrypted.
func (s *AgentBotProviderStore) Create(
	ctx context.Context,
	input CreateAgentBotProviderInput,
) (*AgentBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("create agent bot provider", ctx); err != nil {
		return nil, err
	}
	if s.userID == "" {
		return nil, invalidInputError("create agent bot provider", "user id is required")
	}
	if strings.TrimSpace(input.AgentID) == "" || strings.TrimSpace(input.Platform) == "" ||
		strings.TrimSpace(input.ApplicationID) == "" {
		return nil, invalidInputError(
			"create agent bot provider",
			"agent, platform and application id are required",
		)
	}
	if err := validateAgentUsable(
		ctx, s.db, "create agent bot provider", s.userID, s.workspaceID, input.AgentID,
	); err != nil {
		return nil, err
	}
	settingsArg, err := encodeJSONObjectArg(orEmptyObject(input.Settings))
	if err != nil {
		return nil, invalidInputError("create agent bot provider", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	now := s.now()

	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO agent_bot_providers (
			agent_id, user_id, workspace_id, platform, application_id,
			credentials, enabled, settings, last_active_at, accessed_at,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $9, $9, $9)
		RETURNING %s`, agentBotProviderColumns),
		input.AgentID,
		s.userID,
		workspaceArg,
		input.Platform,
		input.ApplicationID,
		nullableStringArg(input.CredentialsCiphertext),
		input.Enabled,
		settingsArg,
		now,
	))
	if err != nil {
		return nil, mapDBError("create agent bot provider", ctx, err)
	}
	return rec, nil
}

// List returns visible provider bindings ordered by updated_at DESC, id ASC.
func (s *AgentBotProviderStore) List(
	ctx context.Context,
	query AgentBotProviderQuery,
) ([]*AgentBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list agent bot providers", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	if query.AgentID != nil && strings.TrimSpace(*query.AgentID) != "" {
		conditions = append(conditions, "agent_bot_providers.agent_id = "+b.add(*query.AgentID))
	}
	if query.Platform != nil && strings.TrimSpace(*query.Platform) != "" {
		conditions = append(conditions, "agent_bot_providers.platform = "+b.add(*query.Platform))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_bot_providers
		WHERE %s
		ORDER BY updated_at DESC, id ASC`,
		agentBotProviderColumns, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return nil, mapDBError("list agent bot providers", ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentBotProviderRecord, 0)
	for rows.Next() {
		rec, err := scanAgentBotProvider(rows)
		if err != nil {
			return nil, mapDBError("list agent bot providers", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list agent bot providers", ctx, err)
	}
	return items, nil
}

// GetByID returns one visible provider binding or ErrNotFound.
func (s *AgentBotProviderStore) GetByID(
	ctx context.Context,
	id string,
) (*AgentBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get agent bot provider", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_bot_providers.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_bot_providers WHERE %s LIMIT 1`,
		agentBotProviderColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get agent bot provider", ctx, err)
	}
	return rec, nil
}

// Update applies a partial patch to one visible provider binding.
func (s *AgentBotProviderStore) Update(
	ctx context.Context,
	id string,
	update AgentBotProviderUpdate,
) (*AgentBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update agent bot provider", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 7)
	if update.Platform.Set {
		sets = append(sets, "platform = "+b.add(update.Platform.Value))
	}
	if update.ApplicationID.Set {
		sets = append(sets, "application_id = "+b.add(update.ApplicationID.Value))
	}
	if update.CredentialsCiphertext.Set {
		sets = append(sets, "credentials = "+b.add(nullableStringArg(update.CredentialsCiphertext.Value)))
	}
	if update.Enabled.Set {
		sets = append(sets, "enabled = "+b.add(update.Enabled.Value))
	}
	if update.Settings.Set {
		raw, err := encodeJSONObjectArg(update.Settings.Value)
		if err != nil {
			return nil, invalidInputError("update agent bot provider", err.Error())
		}
		sets = append(sets, "settings = "+b.add(raw)+"::jsonb")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_bot_providers.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_bot_providers SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), agentBotProviderColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update agent bot provider", ctx, err)
	}
	return rec, nil
}

// MarkActive records activity without changing updated_at (fixed-clock tests
// assert that updated_at stays put; Activity is not a configuration edit).
func (s *AgentBotProviderStore) MarkActive(
	ctx context.Context,
	id string,
) (*AgentBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("mark agent bot provider active", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	nowArg := b.add(s.now())
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_bot_providers.id = "+b.add(normalized)+"::uuid")
	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE agent_bot_providers SET last_active_at = %s
		WHERE %s
		RETURNING %s`,
		nowArg, strings.Join(conditions, " AND "), agentBotProviderColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("mark agent bot provider active", ctx, err)
	}
	return rec, nil
}

// GetCredentialsCiphertext returns the encrypted credentials blob for one
// visible binding. It is the only reader of the column and must never be
// called by API projections.
func (s *AgentBotProviderStore) GetCredentialsCiphertext(
	ctx context.Context,
	id string,
) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("get agent bot provider credentials", ctx); err != nil {
		return "", false, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return "", false, err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_bot_providers.id = "+b.add(normalized)+"::uuid")
	var ciphertext sql.NullString
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT credentials FROM agent_bot_providers WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")),
		b.args...,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, mapDBError("get agent bot provider credentials", ctx, err)
	}
	if !ciphertext.Valid || ciphertext.String == "" {
		return "", false, nil
	}
	return ciphertext.String, true, nil
}

// Delete hard-deletes one visible provider binding.
func (s *AgentBotProviderStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete agent bot provider", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	b := &queryBuilder{}
	conditions := s.scopeConditions(b)
	conditions = append(conditions, "agent_bot_providers.id = "+b.add(normalized)+"::uuid")
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM agent_bot_providers WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return mapDBError("delete agent bot provider", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete agent bot provider", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// SystemBotProviderStore is the deployment-wide PostgreSQL store for
// public.system_bot_providers. The table has no user/workspace scope.
type SystemBotProviderStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewSystemBotProviderStore creates a system bot provider store.
func NewSystemBotProviderStore(db *sql.DB, clock func() time.Time) *SystemBotProviderStore {
	if clock == nil {
		clock = time.Now
	}
	return &SystemBotProviderStore{db: db, now: clock}
}

func scanSystemBotProvider(row rowScanner) (*SystemBotProviderRecord, error) {
	var (
		rec         SystemBotProviderRecord
		application sql.NullString
		settingsRaw []byte
		connection  sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Platform,
		&rec.Enabled,
		&rec.HasCredentials,
		&application,
		&settingsRaw,
		&connection,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.ApplicationID = nullableString(application)
	rec.ConnectionMode = nullableString(connection)
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		settings = map[string]any{}
	}
	rec.Settings = settings
	return &rec, nil
}

// Upsert inserts or replaces the singleton provider for Platform. The boolean
// result reports whether a new row was inserted.
func (s *SystemBotProviderStore) Upsert(
	ctx context.Context,
	input SystemBotProviderUpsertInput,
) (*SystemBotProviderRecord, bool, error) {
	if s == nil || s.db == nil {
		return nil, false, ErrNilDB
	}
	if err := contextError("upsert system bot provider", ctx); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(input.Platform) == "" || strings.TrimSpace(input.CredentialsCiphertext) == "" {
		return nil, false, invalidInputError(
			"upsert system bot provider",
			"platform and encrypted credentials are required",
		)
	}
	settingsArg, err := encodeJSONObjectArg(orEmptyObject(input.Settings))
	if err != nil {
		return nil, false, invalidInputError("upsert system bot provider", err.Error())
	}
	now := s.now()
	var rec SystemBotProviderRecord
	var created bool
	var (
		application sql.NullString
		settingsRaw []byte
		connection  sql.NullString
	)
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO system_bot_providers (
			platform, enabled, credentials, application_id, settings,
			connection_mode, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $7, $7)
		ON CONFLICT (platform) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			credentials = EXCLUDED.credentials,
			application_id = EXCLUDED.application_id,
			settings = EXCLUDED.settings,
			connection_mode = EXCLUDED.connection_mode,
			updated_at = EXCLUDED.updated_at
		RETURNING (xmax = 0), %s`, systemBotProviderColumns),
		input.Platform,
		input.Enabled,
		input.CredentialsCiphertext,
		nullableStringArg(input.ApplicationID),
		settingsArg,
		nullableStringArg(input.ConnectionMode),
		now,
	).Scan(
		&created,
		&rec.ID,
		&rec.Platform,
		&rec.Enabled,
		&rec.HasCredentials,
		&application,
		&settingsRaw,
		&connection,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if err != nil {
		return nil, false, mapDBError("upsert system bot provider", ctx, err)
	}
	rec.ApplicationID = nullableString(application)
	rec.ConnectionMode = nullableString(connection)
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, false, err
	}
	if settings == nil {
		settings = map[string]any{}
	}
	rec.Settings = settings
	return &rec, created, nil
}

// GetByID returns one system provider by uuid or ErrNotFound.
func (s *SystemBotProviderStore) GetByID(
	ctx context.Context,
	id string,
) (*SystemBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get system bot provider", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	rec, err := scanSystemBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM system_bot_providers WHERE id = $1::uuid LIMIT 1`,
		systemBotProviderColumns),
		normalized,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get system bot provider", ctx, err)
	}
	return rec, nil
}

// List returns every system provider ordered by platform ASC.
func (s *SystemBotProviderStore) List(ctx context.Context) ([]*SystemBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("list system bot providers", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM system_bot_providers ORDER BY platform ASC`,
		systemBotProviderColumns))
	if err != nil {
		return nil, mapDBError("list system bot providers", ctx, err)
	}
	defer rows.Close()
	items := make([]*SystemBotProviderRecord, 0)
	for rows.Next() {
		rec, err := scanSystemBotProvider(rows)
		if err != nil {
			return nil, mapDBError("list system bot providers", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("list system bot providers", ctx, err)
	}
	return items, nil
}

// Update applies a partial patch to one system provider.
func (s *SystemBotProviderStore) Update(
	ctx context.Context,
	id string,
	update SystemBotProviderUpdate,
) (*SystemBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update system bot provider", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 6)
	if update.ApplicationID.Set {
		sets = append(sets, "application_id = "+b.add(nullableStringArg(update.ApplicationID.Value)))
	}
	if update.ConnectionMode.Set {
		sets = append(sets, "connection_mode = "+b.add(nullableStringArg(update.ConnectionMode.Value)))
	}
	if update.Settings.Set {
		if update.Settings.Value == nil {
			return nil, invalidInputError("update system bot provider", "settings must be an object")
		}
		raw, err := encodeJSONObjectArg(update.Settings.Value)
		if err != nil {
			return nil, invalidInputError("update system bot provider", err.Error())
		}
		sets = append(sets, "settings = "+b.add(raw)+"::jsonb")
	}
	if update.CredentialsCiphertext.Set {
		if strings.TrimSpace(update.CredentialsCiphertext.Value) == "" {
			return nil, invalidInputError("update system bot provider", "credentials cannot be empty")
		}
		sets = append(sets, "credentials = "+b.add(update.CredentialsCiphertext.Value))
	}
	if update.Enabled.Set {
		sets = append(sets, "enabled = "+b.add(update.Enabled.Value))
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))
	rec, err := scanSystemBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE system_bot_providers SET %s
		WHERE id = %s::uuid
		RETURNING %s`,
		strings.Join(sets, ", "), b.add(normalized), systemBotProviderColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update system bot provider", ctx, err)
	}
	return rec, nil
}

// SetEnabled flips one system provider's enabled flag.
func (s *SystemBotProviderStore) SetEnabled(
	ctx context.Context,
	id string,
	enabled bool,
) (*SystemBotProviderRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("set system bot provider enabled", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	rec, err := scanSystemBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE system_bot_providers SET enabled = $2, updated_at = $3
		WHERE id = $1::uuid
		RETURNING %s`, systemBotProviderColumns),
		normalized, enabled, s.now(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("set system bot provider enabled", ctx, err)
	}
	return rec, nil
}

// Delete hard-deletes one system provider.
func (s *SystemBotProviderStore) Delete(ctx context.Context, id string) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError("delete system bot provider", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx,
		"DELETE FROM system_bot_providers WHERE id = $1::uuid", normalized)
	if err != nil {
		return mapDBError("delete system bot provider", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return mapDBError("delete system bot provider", ctx, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// FindEnabledByPlatformAndApplication is the server-wide runtime lookup for an
// enabled agent bot provider. (platform, application_id) is globally unique.
func (s *AgentBotProviderStore) FindEnabledByPlatformAndApplication(
	ctx context.Context,
	platform, applicationID string,
) (*AgentBotProviderRecord, error) {
	const op = "find enabled agent bot provider by platform application"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(applicationID) == "" {
		return nil, invalidInputError(op, "platform and application id are required")
	}
	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_bot_providers
		WHERE platform = $1 AND application_id = $2 AND enabled = TRUE
		LIMIT 1`, agentBotProviderColumns), platform, applicationID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// ListEnabledByPlatform lists every enabled provider for platform.
func (s *AgentBotProviderStore) ListEnabledByPlatform(
	ctx context.Context,
	platform string,
) ([]*AgentBotProviderRecord, error) {
	const op = "list enabled agent bot providers by platform"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_bot_providers
		WHERE platform = $1 AND enabled = TRUE
		ORDER BY created_at ASC, id ASC`, agentBotProviderColumns), platform)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*AgentBotProviderRecord, 0)
	for rows.Next() {
		rec, scanErr := scanAgentBotProvider(rows)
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

// FindEnabledRuntimeByPlatformAndApplication returns the enabled provider with
// its encrypted credentials for post-authorization runtime callers.
func (s *AgentBotProviderStore) FindEnabledRuntimeByPlatformAndApplication(
	ctx context.Context,
	platform, applicationID string,
) (*AgentBotProviderRuntimeRecord, error) {
	const op = "find enabled runtime agent bot provider"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(applicationID) == "" {
		return nil, invalidInputError(op, "platform and application id are required")
	}
	rec, err := scanAgentBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM agent_bot_providers
		WHERE platform = $1 AND application_id = $2 AND enabled = TRUE
		LIMIT 1`, agentBotProviderColumns), platform, applicationID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	var ciphertext sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT credentials FROM agent_bot_providers WHERE id = $1::uuid`,
		rec.ID).Scan(&ciphertext); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &AgentBotProviderRuntimeRecord{
		AgentBotProviderRecord: *rec,
		CredentialsCiphertext:  ciphertext.String,
	}, nil
}

// FindEnabledByPlatform is the legacy per-platform system provider lookup.
func (s *SystemBotProviderStore) FindEnabledByPlatform(
	ctx context.Context,
	platform string,
) (*SystemBotProviderRecord, error) {
	const op = "find enabled system bot provider by platform"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	rec, err := scanSystemBotProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM system_bot_providers
		WHERE platform = $1 AND enabled = TRUE LIMIT 1`,
		systemBotProviderColumns), platform))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// FindEnabledRuntimeByPlatform returns the enabled system provider with its
// encrypted credentials for post-authorization runtime callers.
func (s *SystemBotProviderStore) FindEnabledRuntimeByPlatform(
	ctx context.Context,
	platform string,
) (*SystemBotProviderRuntimeRecord, error) {
	const op = "find enabled runtime system bot provider"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	rec, err := s.FindEnabledByPlatform(ctx, platform)
	if err != nil {
		return nil, err
	}
	var ciphertext sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT credentials FROM system_bot_providers WHERE id = $1::uuid`,
		rec.ID).Scan(&ciphertext); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return &SystemBotProviderRuntimeRecord{
		SystemBotProviderRecord: *rec,
		CredentialsCiphertext:   ciphertext.String,
	}, nil
}
