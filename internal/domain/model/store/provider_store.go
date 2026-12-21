package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const providerColumns = `id, name, description, logo, enabled, sort, source,
	fetch_on_client, check_model, key_vaults, settings, config, user_id,
	workspace_id, accessed_at, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

// ProviderRecord mirrors one public.ai_providers row. KeyVaults stays the
// encrypted blob; the app layer owns encryption/decryption.
type ProviderRecord struct {
	ID            string
	Name          *string
	Description   *string
	Logo          *string
	Enabled       *bool
	Sort          *int32
	Source        *string
	FetchOnClient *bool
	CheckModel    *string
	KeyVaults     *string
	Settings      map[string]any
	Config        map[string]any
	UserID        string
	WorkspaceID   *string
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ProviderListItem mirrors the baseline AiProviderListItem projection.
type ProviderListItem struct {
	ID          string
	Name        *string
	Description *string
	Logo        *string
	Enabled     *bool
	Sort        *int32
	Source      *string
}

// ProviderCreateInput creates one provider row.
type ProviderCreateInput struct {
	ID          string
	Name        string
	Description *string
	Logo        *string
	Source      string
	KeyVaults   *string
	Settings    map[string]any
	Config      map[string]any
}

// ProviderUpdateInput patches the editable provider profile.
type ProviderUpdateInput struct {
	ID          string
	Name        string
	Description Optional[*string]
	Logo        Optional[*string]
	Settings    Optional[map[string]any]
	Config      Optional[map[string]any]
}

// ProviderConfigInput merges config/key vaults and upserts the row.
type ProviderConfigInput struct {
	ID            string
	Source        string
	CheckModel    Optional[*string]
	Config        Optional[map[string]any]
	FetchOnClient Optional[bool]
	KeyVaults     *string
}

// ProviderSortInput is one item of the provider ordering write.
type ProviderSortInput struct {
	ID     string
	Sort   int32
	Source string
}

// ProviderStore persists public.ai_providers in one caller scope.
type ProviderStore struct {
	db    *sql.DB
	scope Scope
	now   func() time.Time
}

// NewProviderStore builds a provider store bound to scope.
func NewProviderStore(db *sql.DB, scope Scope, opts ...Option) *ProviderStore {
	cfg := newStoreConfig(opts)
	return &ProviderStore{db: db, scope: scope.Normalize(), now: cfg.now}
}

// List returns the caller-scoped providers ordered by sort ASC, updated_at
// DESC (baseline getAiProviderList).
func (s *ProviderStore) List(ctx context.Context) ([]ProviderListItem, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := make([]any, 0, 1)
	condition := s.scope.condition("user_id", "workspace_id", &args)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, name, description, logo, enabled, sort, source
		FROM ai_providers
		WHERE %s
		ORDER BY sort ASC, updated_at DESC`, condition), args...)
	if err != nil {
		return nil, mapDBError("list providers", err)
	}
	defer rows.Close()

	items := make([]ProviderListItem, 0)
	for rows.Next() {
		var (
			item        ProviderListItem
			name        sql.NullString
			description sql.NullString
			logo        sql.NullString
			enabled     sql.NullBool
			sort        sql.NullInt32
			source      sql.NullString
		)
		if scanErr := rows.Scan(
			&item.ID, &name, &description, &logo, &enabled, &sort, &source,
		); scanErr != nil {
			return nil, mapDBError("scan provider list", scanErr)
		}
		item.Name = nullableString(name)
		item.Description = nullableString(description)
		item.Logo = nullableString(logo)
		item.Enabled = nullableBool(enabled)
		item.Sort = nullableInt32(sort)
		item.Source = nullableString(source)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate providers", err)
	}
	return items, nil
}

// Get returns one caller-scoped provider or nil when absent.
func (s *ProviderStore) Get(ctx context.Context, id string) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	args := []any{id}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	record, err := scanProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM ai_providers
		WHERE id = $1 AND %s
		LIMIT 1`, providerColumns, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get provider", err)
	}
	return record, nil
}

// Ensure inserts a minimal provider row when absent and returns the stored
// row. It mirrors the baseline builtin-provider auto-init path
// (`insert ... onConflictDoNothing`).
func (s *ProviderStore) Ensure(ctx context.Context, id, source string) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	conflictTarget := "ON CONFLICT (id, user_id) WHERE workspace_id IS NULL DO NOTHING"
	if s.scope.IsTeam() {
		conflictTarget = "ON CONFLICT (id, user_id, workspace_id) WHERE workspace_id IS NOT NULL DO NOTHING"
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_providers (id, source, user_id, workspace_id, accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5, $5)
		%s`, conflictTarget),
		id, source, s.scope.UserID, s.scope.workspaceValue(), now); err != nil {
		return nil, mapDBError("ensure provider", err)
	}
	return s.Get(ctx, id)
}

// Create inserts one provider row. Duplicate ids return ErrConflict.
func (s *ProviderStore) Create(
	ctx context.Context,
	input ProviderCreateInput,
) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	settings, err := encodeJSONObject(input.Settings, false)
	if err != nil {
		return nil, fmt.Errorf("%w: settings: %v", ErrInvalidInput, err)
	}
	config, err := encodeJSONObject(input.Config, false)
	if err != nil {
		return nil, fmt.Errorf("%w: config: %v", ErrInvalidInput, err)
	}
	args := []any{
		input.ID,
		input.Name,
		stringArg(input.Description),
		stringArg(input.Logo),
		input.Source,
		stringArg(input.KeyVaults),
		settings,
		config,
		s.scope.UserID,
		s.scope.workspaceValue(),
		now,
		now,
		now,
	}
	record, err := scanProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_providers (
			id, name, description, logo, enabled, source, key_vaults,
			settings, config, user_id, workspace_id, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4, TRUE, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11, $12, $13)
		RETURNING %s`, providerColumns), args...))
	if err != nil {
		return nil, mapDBError("create provider", err)
	}
	return record, nil
}

// Update patches the editable profile fields of one provider.
func (s *ProviderStore) Update(
	ctx context.Context,
	input ProviderUpdateInput,
) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	args := make([]any, 0, 8)
	sets := []string{"name = $1", "updated_at = $2"}
	args = append(args, input.Name, now)
	if input.Description.Set {
		args = append(args, stringArg(input.Description.Value))
		sets = append(sets, fmt.Sprintf("description = $%d", len(args)))
	}
	if input.Logo.Set {
		args = append(args, stringArg(input.Logo.Value))
		sets = append(sets, fmt.Sprintf("logo = $%d", len(args)))
	}
	if input.Settings.Set {
		encoded, err := encodeJSONObject(input.Settings.Value, false)
		if err != nil {
			return nil, fmt.Errorf("%w: settings: %v", ErrInvalidInput, err)
		}
		args = append(args, encoded)
		sets = append(sets, fmt.Sprintf("settings = $%d::jsonb", len(args)))
	}
	if input.Config.Set {
		encoded, err := encodeJSONObject(input.Config.Value, false)
		if err != nil {
			return nil, fmt.Errorf("%w: config: %v", ErrInvalidInput, err)
		}
		args = append(args, encoded)
		sets = append(sets, fmt.Sprintf("config = $%d::jsonb", len(args)))
	}
	args = append(args, input.ID)
	idPlaceholder := len(args)
	condition := s.scope.condition("user_id", "workspace_id", &args)
	record, err := scanProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE ai_providers
		SET %s
		WHERE id = $%d AND %s
		RETURNING %s`, strings.Join(sets, ", "), idPlaceholder, condition, providerColumns), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update provider", err)
	}
	return record, nil
}

// UpsertConfig mirrors AiProviderModel.updateConfig: it upserts the provider
// row and only overwrites optional fields that were provided.
func (s *ProviderStore) UpsertConfig(
	ctx context.Context,
	input ProviderConfigInput,
) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)

	columns := []string{
		"id", "source", "key_vaults", "user_id", "workspace_id", "updated_at",
	}
	args := []any{
		input.ID, input.Source, stringArg(input.KeyVaults),
		s.scope.UserID, s.scope.workspaceValue(), now,
	}
	placeholders := []string{"$1", "$2", "$3", "$4", "$5", "$6"}
	updates := []string{
		"key_vaults = EXCLUDED.key_vaults",
		"updated_at = EXCLUDED.updated_at",
	}
	if input.CheckModel.Set {
		args = append(args, stringArg(input.CheckModel.Value))
		columns = append(columns, "check_model")
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		updates = append(updates, "check_model = EXCLUDED.check_model")
	}
	if input.Config.Set {
		encoded, err := encodeJSONObject(input.Config.Value, false)
		if err != nil {
			return nil, fmt.Errorf("%w: config: %v", ErrInvalidInput, err)
		}
		args = append(args, encoded)
		columns = append(columns, "config")
		placeholders = append(placeholders, fmt.Sprintf("$%d::jsonb", len(args)))
		updates = append(updates, "config = EXCLUDED.config")
	}
	if input.FetchOnClient.Set {
		args = append(args, input.FetchOnClient.Value)
		columns = append(columns, "fetch_on_client")
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		updates = append(updates, "fetch_on_client = EXCLUDED.fetch_on_client")
	}

	record, err := scanProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_providers (%s)
		VALUES (%s)
		%s
		RETURNING %s`,
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
		s.providerConflictClause(strings.Join(updates, ", ")),
		providerColumns,
	), args...))
	if err != nil {
		return nil, mapDBError("upsert provider config", err)
	}
	return record, nil
}

// ToggleEnabled mirrors toggleProviderEnabled: upsert the row and only change
// enabled on conflict.
func (s *ProviderStore) ToggleEnabled(
	ctx context.Context,
	id string,
	enabled bool,
	source string,
) (*ProviderRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	record, err := scanProvider(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_providers (id, enabled, source, user_id, workspace_id, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		%s
		RETURNING %s`,
		s.providerConflictClause("enabled = EXCLUDED.enabled"),
		providerColumns,
	), id, enabled, source, s.scope.UserID, s.scope.workspaceValue(), now))
	if err != nil {
		return nil, mapDBError("toggle provider enabled", err)
	}
	return record, nil
}

// UpdateOrder persists provider sort positions in one transaction.
func (s *ProviderStore) UpdateOrder(ctx context.Context, items []ProviderSortInput) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin provider order transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			return fmt.Errorf("%w: provider id is required", ErrInvalidInput)
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO ai_providers (id, enabled, sort, source, user_id, workspace_id, updated_at)
			VALUES ($1, TRUE, $2, $3, $4, $5, $6)
			%s`,
			s.providerConflictClause("sort = EXCLUDED.sort, updated_at = EXCLUDED.updated_at"),
		), item.ID, item.Sort, item.Source, s.scope.UserID, s.scope.workspaceValue(), now); err != nil {
			return mapDBError("update provider order", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit provider order", err)
	}
	return nil
}

// Delete removes the provider and all of its models in the caller scope.
func (s *ProviderStore) Delete(ctx context.Context, id string) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin provider delete transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	modelArgs := []any{id}
	modelCondition := s.scope.condition("user_id", "workspace_id", &modelArgs)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM ai_models WHERE provider_id = $1 AND %s`, modelCondition),
		modelArgs...); err != nil {
		return mapDBError("delete provider models", err)
	}

	providerArgs := []any{id}
	providerCondition := s.scope.condition("user_id", "workspace_id", &providerArgs)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM ai_providers WHERE id = $1 AND %s`, providerCondition),
		providerArgs...); err != nil {
		return mapDBError("delete provider", err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit provider delete", err)
	}
	return nil
}

func (s *ProviderStore) providerConflictClause(update string) string {
	if s.scope.IsTeam() {
		return fmt.Sprintf(
			"ON CONFLICT (id, user_id, workspace_id) WHERE workspace_id IS NOT NULL DO UPDATE SET %s",
			update,
		)
	}
	return fmt.Sprintf(
		"ON CONFLICT (id, user_id) WHERE workspace_id IS NULL DO UPDATE SET %s",
		update,
	)
}

func (s *ProviderStore) prepare(ctx context.Context) error {
	if err := requireDB(s.db); err != nil {
		return err
	}
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.scope.Validate()
}

func scanProvider(row rowScanner) (*ProviderRecord, error) {
	var (
		record        ProviderRecord
		name          sql.NullString
		description   sql.NullString
		logo          sql.NullString
		enabled       sql.NullBool
		sort          sql.NullInt32
		source        sql.NullString
		fetchOnClient sql.NullBool
		checkModel    sql.NullString
		keyVaults     sql.NullString
		settingsRaw   []byte
		configRaw     []byte
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&name,
		&description,
		&logo,
		&enabled,
		&sort,
		&source,
		&fetchOnClient,
		&checkModel,
		&keyVaults,
		&settingsRaw,
		&configRaw,
		&record.UserID,
		&workspaceID,
		&record.AccessedAt,
		&record.CreatedAt,
		&record.UpdatedAt,
	); err != nil {
		return nil, err
	}
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, fmt.Errorf("decode provider settings: %w", err)
	}
	config, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, fmt.Errorf("decode provider config: %w", err)
	}
	record.Name = nullableString(name)
	record.Description = nullableString(description)
	record.Logo = nullableString(logo)
	record.Enabled = nullableBool(enabled)
	record.Sort = nullableInt32(sort)
	record.Source = nullableString(source)
	record.FetchOnClient = nullableBool(fetchOnClient)
	record.CheckModel = nullableString(checkModel)
	record.KeyVaults = nullableString(keyVaults)
	record.Settings = settings
	record.Config = config
	record.WorkspaceID = nullableString(workspaceID)
	record.AccessedAt = record.AccessedAt.UTC()
	record.CreatedAt = record.CreatedAt.UTC()
	record.UpdatedAt = record.UpdatedAt.UTC()
	return &record, nil
}
