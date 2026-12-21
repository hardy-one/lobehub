package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/core"
)

const modelColumns = `id, provider_id, display_name, description, organization,
	enabled, type, sort, source, released_at, context_window_tokens, abilities,
	parameters, pricing, config, settings, user_id, workspace_id, accessed_at,
	created_at, updated_at`

// ModelRecord mirrors one public.ai_models row. SDKType is derived from
// config.sdkType, falling back to settings.sdkType.
type ModelRecord struct {
	ID                  string
	ProviderID          string
	DisplayName         *string
	Description         *string
	Organization        *string
	Enabled             *bool
	Type                string
	Sort                *int32
	Source              *string
	ReleasedAt          *string
	ContextWindowTokens *int32
	Abilities           map[string]any
	Parameters          map[string]any
	Pricing             map[string]any
	Config              map[string]any
	Settings            map[string]any
	SDKType             *string
	UserID              string
	WorkspaceID         *string
	AccessedAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ModelFilter narrows ListModels.
type ModelFilter struct {
	ProviderID string
	Enabled    *bool
	Type       string
	Limit      *int32
	Offset     *int32
}

// ModelCreateInput creates one custom model row.
type ModelCreateInput struct {
	ID                  string
	ProviderID          string
	DisplayName         *string
	Description         *string
	Organization        *string
	Enabled             *bool
	Type                *string
	Sort                *int32
	ReleasedAt          *string
	ContextWindowTokens *int32
	Abilities           map[string]any
	Parameters          map[string]any
	Pricing             map[string]any
	Config              map[string]any
	Settings            map[string]any
}

// ModelUpdateInput upserts one model row. Optional fields preserve presence:
// unset leaves the column untouched, set with nil clears it to SQL NULL.
type ModelUpdateInput struct {
	ID                  string
	ProviderID          string
	Source              Optional[*string]
	DisplayName         Optional[*string]
	Description         Optional[*string]
	Organization        Optional[*string]
	Enabled             Optional[bool]
	Type                Optional[*string]
	ReleasedAt          Optional[*string]
	ContextWindowTokens Optional[*int32]
	Abilities           Optional[map[string]any]
	Parameters          Optional[map[string]any]
	Pricing             Optional[map[string]any]
	Config              Optional[map[string]any]
	Settings            Optional[map[string]any]
}

// ModelToggleInput toggles one model row, upserting it when absent.
type ModelToggleInput struct {
	ID         string
	ProviderID string
	Enabled    bool
	Source     *string
	Type       *string
}

// ModelBatchInput is one item of BatchUpdateModels.
type ModelBatchInput struct {
	ID                  string
	DisplayName         *string
	Description         *string
	Organization        *string
	Enabled             *bool
	Type                *string
	Sort                *int32
	Source              *string
	ReleasedAt          *string
	ContextWindowTokens *int32
	Abilities           Optional[map[string]any]
	Parameters          Optional[map[string]any]
	Pricing             Optional[map[string]any]
	Config              Optional[map[string]any]
	Settings            Optional[map[string]any]
	SDKType             *string
}

// ModelSortInput is one item of UpdateModelOrder.
type ModelSortInput struct {
	ID   string
	Sort int32
	Type *string
}

// ModelStore persists public.ai_models in one caller scope.
type ModelStore struct {
	db    *sql.DB
	scope Scope
	now   func() time.Time
}

// NewModelStore builds a model store bound to scope.
func NewModelStore(db *sql.DB, scope Scope, opts ...Option) *ModelStore {
	cfg := newStoreConfig(opts)
	return &ModelStore{db: db, scope: scope.Normalize(), now: cfg.now}
}

// List returns caller-scoped model rows.
func (s *ModelStore) List(ctx context.Context, filter ModelFilter) ([]ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := make([]any, 0, 8)
	conditions := []string{}
	if providerID := strings.TrimSpace(filter.ProviderID); providerID != "" {
		args = append(args, providerID)
		conditions = append(conditions, fmt.Sprintf("provider_id = $%d", len(args)))
	}
	if filter.Enabled != nil {
		args = append(args, *filter.Enabled)
		conditions = append(conditions, fmt.Sprintf("enabled = $%d", len(args)))
	}
	if modelType := strings.TrimSpace(filter.Type); modelType != "" {
		args = append(args, core.NormalizeModelType(modelType))
		conditions = append(conditions, fmt.Sprintf("type = $%d", len(args)))
	}
	conditions = append(conditions, s.scope.condition("user_id", "workspace_id", &args))

	orderBy := "provider_id ASC, sort ASC, id ASC"
	if strings.TrimSpace(filter.ProviderID) != "" {
		orderBy = "sort ASC, enabled DESC, released_at DESC, updated_at DESC"
	}
	query := fmt.Sprintf(`
		SELECT %s FROM ai_models
		WHERE %s
		ORDER BY %s`, modelColumns, strings.Join(conditions, " AND "), orderBy)
	if filter.Limit != nil {
		args = append(args, *filter.Limit)
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if filter.Offset != nil {
		args = append(args, *filter.Offset)
		query += fmt.Sprintf(" OFFSET $%d", len(args))
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("list models", err)
	}
	defer rows.Close()

	records := make([]ModelRecord, 0)
	for rows.Next() {
		record, scanErr := scanModel(rows)
		if scanErr != nil {
			return nil, mapDBError("scan model", scanErr)
		}
		records = append(records, *record)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate models", err)
	}
	return records, nil
}

// Get returns one caller-scoped model by id.
func (s *ModelStore) Get(ctx context.Context, id string) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := []any{strings.TrimSpace(id)}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM ai_models
		WHERE id = $1 AND %s
		LIMIT 1`, modelColumns, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get model", err)
	}
	return record, nil
}

// FindByIDAndProvider returns one caller-scoped model matching id+provider.
func (s *ModelStore) FindByIDAndProvider(
	ctx context.Context,
	id, providerID string,
) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	args := []any{strings.TrimSpace(id), strings.TrimSpace(providerID)}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM ai_models
		WHERE id = $1 AND provider_id = $2 AND %s
		LIMIT 1`, modelColumns, condition), args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find model by provider", err)
	}
	return record, nil
}

// Create inserts a custom model row.
func (s *ModelStore) Create(
	ctx context.Context,
	input ModelCreateInput,
) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	modelType := core.NormalizeModelType(stringValueOr(input.Type, "chat"))
	releasedAt := normalizeReleasedAtPtr(input.ReleasedAt)

	columns := []string{
		"id", "provider_id", "enabled", "type", "source", "user_id",
		"workspace_id", "accessed_at", "created_at", "updated_at",
	}
	args := []any{
		input.ID, input.ProviderID, enabled, modelType, core.ModelSourceCustom,
		s.scope.UserID, s.scope.workspaceValue(), now, now, now,
	}
	placeholders := []string{"$1", "$2", "$3", "$4", "$5", "$6", "$7", "$8", "$9", "$10"}
	addField := func(column string, value any, cast string) {
		args = append(args, value)
		columns = append(columns, column)
		placeholders = append(placeholders, fmt.Sprintf("$%d%s", len(args), cast))
	}
	if input.DisplayName != nil {
		addField("display_name", *input.DisplayName, "")
	}
	if input.Description != nil {
		addField("description", *input.Description, "")
	}
	if input.Organization != nil {
		addField("organization", *input.Organization, "")
	}
	if input.Sort != nil {
		addField("sort", *input.Sort, "")
	}
	if releasedAt != nil {
		addField("released_at", *releasedAt, "")
	}
	if input.ContextWindowTokens != nil {
		addField("context_window_tokens", *input.ContextWindowTokens, "")
	}
	for _, field := range []struct {
		column string
		value  map[string]any
	}{
		{"abilities", input.Abilities},
		{"parameters", input.Parameters},
		{"pricing", input.Pricing},
		{"config", input.Config},
		{"settings", input.Settings},
	} {
		if field.value == nil {
			continue
		}
		encoded, err := encodeJSONObject(field.value, false)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrInvalidInput, field.column, err)
		}
		addField(field.column, encoded, "::jsonb")
	}

	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_models (%s)
		VALUES (%s)
		RETURNING %s`,
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
		modelColumns,
	), args...))
	if err != nil {
		return nil, mapDBError("create model", err)
	}
	return record, nil
}

// Upsert updates (or inserts) one model row. Config is shallow-merged into the
// existing JSONB object, mirroring AiModelModel.update.
func (s *ModelStore) Upsert(
	ctx context.Context,
	input ModelUpdateInput,
) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	columns := []string{
		"id", "provider_id", "user_id", "workspace_id", "updated_at",
	}
	args := []any{
		input.ID, input.ProviderID, s.scope.UserID, s.scope.workspaceValue(), now,
	}
	placeholders := []string{"$1", "$2", "$3", "$4", "$5"}
	updates := []string{"updated_at = EXCLUDED.updated_at"}

	add := func(column string, value any, cast, updateExpr string) {
		args = append(args, value)
		columns = append(columns, column)
		placeholders = append(placeholders, fmt.Sprintf("$%d%s", len(args), cast))
		updates = append(updates, updateExpr)
	}
	if input.DisplayName.Set {
		add("display_name", stringArg(input.DisplayName.Value), "", "display_name = EXCLUDED.display_name")
	}
	if input.Source.Set {
		add("source", stringArg(input.Source.Value), "", "source = EXCLUDED.source")
	}
	if input.Description.Set {
		add("description", stringArg(input.Description.Value), "", "description = EXCLUDED.description")
	}
	if input.Organization.Set {
		add("organization", stringArg(input.Organization.Value), "", "organization = EXCLUDED.organization")
	}
	if input.Enabled.Set {
		add("enabled", input.Enabled.Value, "", "enabled = EXCLUDED.enabled")
	}
	if input.Type.Set {
		if input.Type.Value != nil {
			normalized := core.NormalizeModelType(*input.Type.Value)
			add("type", normalized, "", "type = EXCLUDED.type")
		}
	}
	if input.ReleasedAt.Set {
		add("released_at", stringArg(normalizeReleasedAtPtr(input.ReleasedAt.Value)), "", "released_at = EXCLUDED.released_at")
	}
	if input.ContextWindowTokens.Set {
		add("context_window_tokens", int32Arg(input.ContextWindowTokens.Value), "", "context_window_tokens = EXCLUDED.context_window_tokens")
	}
	for _, field := range []struct {
		column string
		value  Optional[map[string]any]
		merge  bool
	}{
		{"abilities", input.Abilities, false},
		{"parameters", input.Parameters, false},
		{"pricing", input.Pricing, false},
		{"config", input.Config, true},
		{"settings", input.Settings, false},
	} {
		if !field.value.Set {
			continue
		}
		encoded, err := encodeJSONObject(field.value.Value, false)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrInvalidInput, field.column, err)
		}
		updateExpr := fmt.Sprintf("%s = EXCLUDED.%s", field.column, field.column)
		if field.merge {
			updateExpr = fmt.Sprintf(
				"%[1]s = COALESCE(ai_models.%[1]s, '{}'::jsonb) || EXCLUDED.%[1]s",
				field.column,
			)
		}
		add(field.column, encoded, "::jsonb", updateExpr)
	}

	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_models (%s)
		VALUES (%s)
		%s
		RETURNING %s`,
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
		s.modelConflictClause(strings.Join(updates, ", ")),
		modelColumns,
	), args...))
	if err != nil {
		return nil, mapDBError("upsert model", err)
	}
	return record, nil
}

// Delete removes one model row from the caller scope.
func (s *ModelStore) Delete(ctx context.Context, id, providerID string) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	args := []any{id, providerID}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM ai_models
		WHERE id = $1 AND provider_id = $2 AND %s`, condition), args...); err != nil {
		return mapDBError("delete model", err)
	}
	return nil
}

// ToggleEnabled upserts one model row and toggles enabled.
func (s *ModelStore) ToggleEnabled(
	ctx context.Context,
	input ModelToggleInput,
) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	columns := []string{
		"id", "provider_id", "enabled", "user_id", "workspace_id", "updated_at",
	}
	args := []any{
		input.ID, input.ProviderID, input.Enabled, s.scope.UserID,
		s.scope.workspaceValue(), now,
	}
	placeholders := []string{"$1", "$2", "$3", "$4", "$5", "$6"}
	updates := []string{"enabled = EXCLUDED.enabled", "updated_at = EXCLUDED.updated_at"}
	if input.Source != nil {
		args = append(args, *input.Source)
		columns = append(columns, "source")
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	if input.Type != nil {
		args = append(args, core.NormalizeModelType(*input.Type))
		columns = append(columns, "type")
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
		updates = append(updates, "type = EXCLUDED.type")
	}
	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_models (%s)
		VALUES (%s)
		%s
		RETURNING %s`,
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
		s.modelConflictClause(strings.Join(updates, ", ")),
		modelColumns,
	), args...))
	if err != nil {
		return nil, mapDBError("toggle model enabled", err)
	}
	return record, nil
}

// BatchToggle upserts enabled for many models of one provider.
func (s *ModelStore) BatchToggle(
	ctx context.Context,
	providerID string,
	modelIDs []string,
	enabled bool,
) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	if len(modelIDs) == 0 {
		return nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	args := make([]any, 0, len(modelIDs)*4)
	values := make([]string, 0, len(modelIDs))
	for _, modelID := range modelIDs {
		base := len(args)
		args = append(args,
			modelID, providerID, enabled, core.ModelSourceBuiltin,
			s.scope.UserID, s.scope.workspaceValue(), now,
		)
		values = append(values, fmt.Sprintf(
			"($%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			base+1, base+2, base+3, base+4, base+5, base+6, base+7,
		))
	}
	query := fmt.Sprintf(`
		INSERT INTO ai_models (id, provider_id, enabled, source, user_id, workspace_id, updated_at)
		VALUES %s
		%s`,
		strings.Join(values, ", "),
		s.modelConflictClause("enabled = EXCLUDED.enabled, updated_at = EXCLUDED.updated_at"),
	)
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return mapDBError("batch toggle models", err)
	}
	return nil
}

// BatchUpdate upserts many models of one provider with the baseline
// builtin-protection and user-edit preservation rules.
func (s *ModelStore) BatchUpdate(
	ctx context.Context,
	providerID string,
	inputs []ModelBatchInput,
) ([]ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []ModelRecord{}, nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	updates := []string{
		`display_name = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.display_name IS NOT NULL
				AND (ai_models.display_name IS NULL OR ai_models.display_name = '' OR ai_models.display_name = ai_models.id)
			THEN excluded.display_name
			ELSE ai_models.display_name END`,
		`abilities = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.abilities IS NOT NULL AND excluded.abilities != '{}'::jsonb
			THEN excluded.abilities
			ELSE ai_models.abilities END`,
		`context_window_tokens = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.context_window_tokens IS NOT NULL
			THEN excluded.context_window_tokens
			ELSE ai_models.context_window_tokens END`,
		`description = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.description IS NOT NULL
			THEN excluded.description
			ELSE ai_models.description END`,
		`parameters = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.parameters IS NOT NULL AND excluded.parameters != '{}'::jsonb
			THEN excluded.parameters
			ELSE ai_models.parameters END`,
		`pricing = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.pricing IS NOT NULL
			THEN excluded.pricing
			ELSE ai_models.pricing END`,
		`released_at = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.released_at IS NOT NULL
			THEN excluded.released_at
			ELSE ai_models.released_at END`,
		`type = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.type IS NOT NULL AND excluded.type != 'chat'
			THEN excluded.type
			WHEN ai_models.source = 'builtin' AND excluded.type IS NOT NULL
			THEN COALESCE(ai_models.type, excluded.type)
			ELSE ai_models.type END`,
		`settings = CASE
			WHEN (ai_models.source = 'remote' OR ai_models.source = 'custom' OR ai_models.source IS NULL)
				AND excluded.settings IS NOT NULL
			THEN excluded.settings || COALESCE(ai_models.settings, '{}'::jsonb)
				|| CASE WHEN excluded.settings ? 'sdkType'
					THEN jsonb_build_object('sdkType', excluded.settings->'sdkType') ELSE '{}'::jsonb END
			ELSE ai_models.settings END`,
		`source = COALESCE(ai_models.source, excluded.source)`,
		`updated_at = excluded.updated_at`,
	}
	conflictClause := s.modelConflictClause(strings.Join(updates, ", "))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin batch update transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	records := make([]ModelRecord, 0, len(inputs))
	for _, input := range inputs {
		columns := []string{"id", "provider_id", "user_id", "workspace_id", "updated_at"}
		args := []any{input.ID, providerID, s.scope.UserID, s.scope.workspaceValue(), now}
		placeholders := []string{"$1", "$2", "$3", "$4", "$5"}
		add := func(column string, value any, cast string) {
			args = append(args, value)
			columns = append(columns, column)
			placeholders = append(placeholders, fmt.Sprintf("$%d%s", len(args), cast))
		}
		if input.DisplayName != nil {
			add("display_name", *input.DisplayName, "")
		}
		if input.Description != nil {
			add("description", *input.Description, "")
		}
		if input.Organization != nil {
			add("organization", *input.Organization, "")
		}
		if input.Enabled != nil {
			add("enabled", *input.Enabled, "")
		}
		if input.Type != nil {
			add("type", core.NormalizeModelType(*input.Type), "")
		}
		if input.Sort != nil {
			add("sort", *input.Sort, "")
		}
		if input.Source != nil {
			add("source", *input.Source, "")
		}
		if releasedAt := normalizeReleasedAtPtr(input.ReleasedAt); releasedAt != nil {
			add("released_at", *releasedAt, "")
		}
		if input.ContextWindowTokens != nil {
			add("context_window_tokens", *input.ContextWindowTokens, "")
		}
		if input.Abilities.Set {
			if len(input.Abilities.Value) > 0 && hasAnyTruthy(input.Abilities.Value) {
				encoded, encodeErr := encodeJSONObject(input.Abilities.Value, false)
				if encodeErr != nil {
					return nil, fmt.Errorf("%w: abilities: %v", ErrInvalidInput, encodeErr)
				}
				add("abilities", encoded, "::jsonb")
			} else {
				add("abilities", nil, "::jsonb")
			}
		}
		if input.Parameters.Set {
			if len(input.Parameters.Value) > 0 && hasAnyNonNull(input.Parameters.Value) {
				encoded, encodeErr := encodeJSONObject(input.Parameters.Value, false)
				if encodeErr != nil {
					return nil, fmt.Errorf("%w: parameters: %v", ErrInvalidInput, encodeErr)
				}
				add("parameters", encoded, "::jsonb")
			} else {
				add("parameters", nil, "::jsonb")
			}
		}
		if input.Pricing.Set && input.Pricing.Value != nil {
			encoded, encodeErr := encodeJSONObject(input.Pricing.Value, false)
			if encodeErr != nil {
				return nil, fmt.Errorf("%w: pricing: %v", ErrInvalidInput, encodeErr)
			}
			add("pricing", encoded, "::jsonb")
		}
		if input.Config.Set {
			encoded, encodeErr := encodeJSONObject(input.Config.Value, false)
			if encodeErr != nil {
				return nil, fmt.Errorf("%w: config: %v", ErrInvalidInput, encodeErr)
			}
			add("config", encoded, "::jsonb")
		}
		if input.Settings.Set || input.SDKType != nil {
			merged := make(map[string]any, len(input.Settings.Value)+1)
			for key, value := range input.Settings.Value {
				merged[key] = value
			}
			if input.SDKType != nil {
				merged["sdkType"] = *input.SDKType
			}
			encoded, encodeErr := encodeJSONObject(merged, false)
			if encodeErr != nil {
				return nil, fmt.Errorf("%w: settings: %v", ErrInvalidInput, encodeErr)
			}
			add("settings", encoded, "::jsonb")
		}
		record, upsertErr := scanModel(tx.QueryRowContext(ctx, fmt.Sprintf(`
			INSERT INTO ai_models (%s)
			VALUES (%s)
			%s
			RETURNING %s`,
			strings.Join(columns, ", "),
			strings.Join(placeholders, ", "),
			conflictClause,
			modelColumns,
		), args...))
		if upsertErr != nil {
			return nil, mapDBError("batch update model", upsertErr)
		}
		records = append(records, *record)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit batch update", err)
	}
	return records, nil
}

// ClearByProvider deletes every model row of one provider in the caller scope.
func (s *ModelStore) ClearByProvider(ctx context.Context, providerID string) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	args := []any{providerID}
	condition := s.scope.condition("user_id", "workspace_id", &args)
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM ai_models
		WHERE provider_id = $1 AND %s`, condition), args...); err != nil {
		return mapDBError("clear models by provider", err)
	}
	return nil
}

// ClearRemote mirrors clearRemoteModels: demote remote rows that carry a saved
// personal reasoning preference into preference-only shells, then delete the
// remaining remote rows.
func (s *ModelStore) ClearRemote(ctx context.Context, providerID string) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin clear remote transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	updateArgs := []any{now, providerID}
	updateCondition := s.scope.condition("user_id", "workspace_id", &updateArgs)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		UPDATE ai_models
		SET abilities = NULL,
			config = jsonb_build_object('chatConfig', config -> 'chatConfig'),
			context_window_tokens = NULL,
			description = NULL,
			display_name = NULL,
			enabled = NULL,
			organization = NULL,
			parameters = NULL,
			pricing = NULL,
			released_at = NULL,
			settings = NULL,
			sort = NULL,
			source = NULL,
			updated_at = $1
		WHERE provider_id = $2
			AND source = 'remote'
			AND COALESCE(config ->> 'chatConfig', '') <> ''
			AND %s`, updateCondition), updateArgs...); err != nil {
		return mapDBError("demote remote models", err)
	}

	deleteArgs := []any{providerID}
	deleteCondition := s.scope.condition("user_id", "workspace_id", &deleteArgs)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM ai_models
		WHERE provider_id = $1 AND source = 'remote' AND %s`, deleteCondition),
		deleteArgs...); err != nil {
		return mapDBError("delete remote models", err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit clear remote", err)
	}
	return nil
}

// UpdateOrder persists model sort positions within one provider.
func (s *ModelStore) UpdateOrder(
	ctx context.Context,
	providerID string,
	items []ModelSortInput,
) error {
	if err := s.prepare(ctx); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin model order transaction", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			return fmt.Errorf("%w: model id is required", ErrInvalidInput)
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		columns := []string{
			"id", "provider_id", "enabled", "sort", "user_id", "workspace_id", "updated_at",
		}
		args := []any{
			item.ID, providerID, true, item.Sort, s.scope.UserID, s.scope.workspaceValue(), now,
		}
		placeholders := []string{"$1", "$2", "$3", "$4", "$5", "$6", "$7"}
		updates := []string{"sort = EXCLUDED.sort", "updated_at = EXCLUDED.updated_at"}
		if item.Type != nil {
			args = append(args, core.NormalizeModelType(*item.Type))
			columns = append(columns, "type")
			placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
			updates = append(updates, "type = EXCLUDED.type")
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO ai_models (%s)
			VALUES (%s)
			%s`,
			strings.Join(columns, ", "),
			strings.Join(placeholders, ", "),
			s.modelConflictClause(strings.Join(updates, ", ")),
		), args...); err != nil {
			return mapDBError("update model order", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit model order", err)
	}
	return nil
}

// GetReasoningConfig returns config.chatConfig for the caller's personal
// model-instance row (workspace_id IS NULL), or nil when absent.
func (s *ModelStore) GetReasoningConfig(
	ctx context.Context,
	id, providerID string,
) (map[string]any, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT config FROM ai_models
		WHERE id = $1 AND provider_id = $2 AND user_id = $3 AND workspace_id IS NULL
		LIMIT 1`, strings.TrimSpace(id), strings.TrimSpace(providerID), s.scope.UserID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("get model reasoning config", err)
	}
	config, err := decodeJSONObject(raw)
	if err != nil {
		return nil, fmt.Errorf("decode model config: %w", err)
	}
	if config == nil {
		return nil, nil
	}
	chatConfig, _ := config["chatConfig"].(map[string]any)
	return chatConfig, nil
}

// GetAllReasoningConfigs returns every saved personal reasoning default keyed
// by "<provider_id>/<model_id>".
func (s *ModelStore) GetAllReasoningConfigs(
	ctx context.Context,
) (map[string]map[string]any, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, provider_id, config FROM ai_models
		WHERE user_id = $1 AND workspace_id IS NULL
			AND COALESCE(jsonb_exists(config, 'chatConfig'), false)`,
		s.scope.UserID)
	if err != nil {
		return nil, mapDBError("get all model reasoning configs", err)
	}
	defer rows.Close()

	configs := make(map[string]map[string]any)
	for rows.Next() {
		var (
			id, providerID string
			raw            []byte
		)
		if scanErr := rows.Scan(&id, &providerID, &raw); scanErr != nil {
			return nil, mapDBError("scan model reasoning config", scanErr)
		}
		config, decodeErr := decodeJSONObject(raw)
		if decodeErr != nil {
			return nil, fmt.Errorf("decode model config: %w", decodeErr)
		}
		if config == nil {
			continue
		}
		chatConfig, ok := config["chatConfig"].(map[string]any)
		if !ok || chatConfig == nil {
			continue
		}
		configs[providerID+"/"+id] = chatConfig
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate model reasoning configs", err)
	}
	return configs, nil
}

// UpdateReasoningConfig merges chatConfig into config.chatConfig on the
// caller's personal model-instance row (workspace_id IS NULL). When
// stripLegacy is true, legacyKeys are removed from the existing chatConfig
// before the merge.
func (s *ModelStore) UpdateReasoningConfig(
	ctx context.Context,
	id, providerID string,
	chatConfig map[string]any,
	legacyKeys []string,
	stripLegacy bool,
) (*ModelRecord, error) {
	if err := s.prepare(ctx); err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	encodedChat, err := encodeJSONObject(chatConfig, false)
	if err != nil {
		return nil, fmt.Errorf("%w: chatConfig: %v", ErrInvalidInput, err)
	}
	encodedWrapped, err := encodeJSONObject(map[string]any{"chatConfig": chatConfig}, false)
	if err != nil {
		return nil, fmt.Errorf("%w: chatConfig: %v", ErrInvalidInput, err)
	}

	base := "COALESCE(ai_models.config -> 'chatConfig', '{}'::jsonb)"
	args := []any{
		encodedWrapped, strings.TrimSpace(id), strings.TrimSpace(providerID),
		now, s.scope.UserID, encodedChat,
	}
	if stripLegacy {
		args = append(args, legacyKeys)
		base = fmt.Sprintf("(%s - $%d::text[])", base, len(args))
	}
	record, err := scanModel(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO ai_models (config, id, provider_id, updated_at, user_id, workspace_id)
		VALUES ($1::jsonb, $2, $3, $4, $5, NULL)
		ON CONFLICT (id, provider_id, user_id) WHERE workspace_id IS NULL DO UPDATE SET
			config = jsonb_set(
				COALESCE(ai_models.config, '{}'::jsonb),
				'{chatConfig}',
				%s || $6::jsonb
			),
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, base, modelColumns), args...))
	if err != nil {
		return nil, mapDBError("update model reasoning config", err)
	}
	return record, nil
}

func (s *ModelStore) modelConflictClause(update string) string {
	if s.scope.IsTeam() {
		return fmt.Sprintf(
			"ON CONFLICT (id, provider_id, user_id, workspace_id) WHERE workspace_id IS NOT NULL DO UPDATE SET %s",
			update,
		)
	}
	return fmt.Sprintf(
		"ON CONFLICT (id, provider_id, user_id) WHERE workspace_id IS NULL DO UPDATE SET %s",
		update,
	)
}

func (s *ModelStore) prepare(ctx context.Context) error {
	if err := requireDB(s.db); err != nil {
		return err
	}
	if err := checkContext(ctx); err != nil {
		return err
	}
	return s.scope.Validate()
}

func scanModel(row rowScanner) (*ModelRecord, error) {
	var (
		record        ModelRecord
		displayName   sql.NullString
		description   sql.NullString
		organization  sql.NullString
		enabled       sql.NullBool
		sort          sql.NullInt32
		source        sql.NullString
		releasedAt    sql.NullString
		contextWindow sql.NullInt32
		abilitiesRaw  []byte
		parametersRaw []byte
		pricingRaw    []byte
		configRaw     []byte
		settingsRaw   []byte
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&record.ID,
		&record.ProviderID,
		&displayName,
		&description,
		&organization,
		&enabled,
		&record.Type,
		&sort,
		&source,
		&releasedAt,
		&contextWindow,
		&abilitiesRaw,
		&parametersRaw,
		&pricingRaw,
		&configRaw,
		&settingsRaw,
		&record.UserID,
		&workspaceID,
		&record.AccessedAt,
		&record.CreatedAt,
		&record.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if record.Abilities, err = decodeJSONObject(abilitiesRaw); err != nil {
		return nil, fmt.Errorf("decode model abilities: %w", err)
	}
	if record.Parameters, err = decodeJSONObject(parametersRaw); err != nil {
		return nil, fmt.Errorf("decode model parameters: %w", err)
	}
	if record.Pricing, err = decodeJSONObject(pricingRaw); err != nil {
		return nil, fmt.Errorf("decode model pricing: %w", err)
	}
	if record.Config, err = decodeJSONObject(configRaw); err != nil {
		return nil, fmt.Errorf("decode model config: %w", err)
	}
	if record.Settings, err = decodeJSONObject(settingsRaw); err != nil {
		return nil, fmt.Errorf("decode model settings: %w", err)
	}
	record.DisplayName = nullableString(displayName)
	record.Description = nullableString(description)
	record.Organization = nullableString(organization)
	record.Enabled = nullableBool(enabled)
	record.Sort = nullableInt32(sort)
	record.Source = nullableString(source)
	record.ReleasedAt = nullableString(releasedAt)
	record.ContextWindowTokens = nullableInt32(contextWindow)
	record.WorkspaceID = nullableString(workspaceID)
	record.AccessedAt = record.AccessedAt.UTC()
	record.CreatedAt = record.CreatedAt.UTC()
	record.UpdatedAt = record.UpdatedAt.UTC()
	record.SDKType = deriveSDKType(record.Config, record.Settings)
	return &record, nil
}

func deriveSDKType(config, settings map[string]any) *string {
	for _, source := range []map[string]any{config, settings} {
		if source == nil {
			continue
		}
		if raw, ok := source["sdkType"]; ok {
			if text, isString := raw.(string); isString && text != "" {
				value := text
				return &value
			}
		}
	}
	return nil
}

func normalizeReleasedAtPtr(value *string) *string {
	if value == nil {
		return nil
	}
	normalized := core.NormalizeReleasedAt(*value)
	return &normalized
}

func stringValueOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}

func hasAnyTruthy(values map[string]any) bool {
	for _, value := range values {
		if flag, ok := value.(bool); ok && flag {
			return true
		}
	}
	return false
}

func hasAnyNonNull(values map[string]any) bool {
	for _, value := range values {
		if value != nil {
			return true
		}
	}
	return false
}
