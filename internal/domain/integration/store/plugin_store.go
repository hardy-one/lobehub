package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const pluginColumns = `user_id, identifier, type, manifest, settings, custom_params,
	source, workspace_id, accessed_at, created_at, updated_at`

// PluginStore is the per-request PostgreSQL store for the legacy
// public.user_installed_plugins table. Personal reads are scoped to
// (user_id, workspace_id IS NULL); workspace reads span every member's rows in
// the workspace. Rows with source = 'agent-eval' are quarantined and never
// visible through ordinary reads.
type PluginStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewPluginStore creates a per-request installed-plugin store.
func NewPluginStore(db *sql.DB, opts PluginStoreOptions) *PluginStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &PluginStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func scanPlugin(row rowScanner) (*PluginRecord, error) {
	var (
		rec         PluginRecord
		manifestRaw []byte
		settingsRaw []byte
		customRaw   []byte
		source      sql.NullString
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.UserID,
		&rec.Identifier,
		&rec.Type,
		&manifestRaw,
		&settingsRaw,
		&customRaw,
		&source,
		&workspaceID,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.Source = nullableString(source)
	rec.WorkspaceID = nullableString(workspaceID)
	var err error
	if rec.Manifest, err = decodeJSONObject(manifestRaw); err != nil {
		return nil, err
	}
	if rec.Settings, err = decodeJSONObject(settingsRaw); err != nil {
		return nil, err
	}
	if rec.CustomParams, err = decodeJSONObject(customRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *PluginStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

// scopeConditions returns the personal/workspace ownership predicates for
// user_installed_plugins (no visibility column: workspace reads span every
// member's rows).
func (s *PluginStore) scopeConditions(b *queryBuilder, alias string) []string {
	col := func(name string) string { return agentColumn(alias, name) }
	if s.workspaceID == "" {
		return []string{
			col("user_id") + " = " + b.add(s.userID),
			col("workspace_id") + " IS NULL",
		}
	}
	return []string{col("workspace_id") + " = " + b.add(s.workspaceID)}
}

func pluginVisibleCondition() string {
	return "COALESCE(source, '') <> 'agent-eval'"
}

// Get returns the visible installed plugin for identifier, preferring the
// caller's own row when workspace members installed the same identifier.
func (s *PluginStore) Get(ctx context.Context, identifier string) (*PluginRecord, error) {
	if err := s.requireReady("get installed plugin", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(identifier) == "" {
		return nil, invalidInputError("get installed plugin", "identifier is required")
	}
	b := &queryBuilder{}
	conditions := append(s.scopeConditions(b, ""), pluginVisibleCondition())
	conditions = append(conditions, "identifier = "+b.add(identifier))
	caller := b.add(s.userID)
	rec, err := scanPlugin(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_installed_plugins
		WHERE %s
		ORDER BY (user_id = %s) DESC, created_at ASC, user_id ASC
		LIMIT 1`, pluginColumns, strings.Join(conditions, " AND "), caller),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get installed plugin", ctx, err)
	}
	return rec, nil
}

// List returns visible installed plugins filtered by type, source and a
// case-insensitive identifier/manifest query, ordered created_at DESC,
// identifier ASC, user_id ASC, plus the unpaginated total count.
func (s *PluginStore) List(ctx context.Context, query PluginQuery) ([]*PluginRecord, int64, error) {
	if err := s.requireReady("list installed plugins", ctx); err != nil {
		return nil, 0, err
	}
	if query.Limit == 0 {
		query.Limit = 50
	}
	if query.Limit < 0 {
		return nil, 0, invalidInputError("list installed plugins", "limit must not be negative")
	}
	if query.Offset < 0 {
		return nil, 0, invalidInputError("list installed plugins", "offset must not be negative")
	}
	buildConditions := func(b *queryBuilder) []string {
		conditions := append(s.scopeConditions(b, ""), pluginVisibleCondition())
		if value := strings.TrimSpace(query.Type); value != "" {
			conditions = append(conditions, "type = "+b.add(value))
		}
		if value := strings.TrimSpace(query.Source); value != "" {
			conditions = append(conditions, "source = "+b.add(value))
		}
		if text := strings.TrimSpace(query.Query); text != "" {
			pattern := "%" + text + "%"
			placeholder := b.add(pattern)
			conditions = append(conditions,
				fmt.Sprintf("(identifier ILIKE %s OR COALESCE(manifest::text, '') ILIKE %s)",
					placeholder, placeholder))
		}
		return conditions
	}

	countBuilder := &queryBuilder{}
	countConditions := buildConditions(countBuilder)
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM user_installed_plugins WHERE %s`,
		strings.Join(countConditions, " AND ")),
		countBuilder.args...,
	).Scan(&total); err != nil {
		return nil, 0, mapDBError("count installed plugins", ctx, err)
	}

	b := &queryBuilder{}
	conditions := buildConditions(b)
	whereSQL := strings.Join(conditions, " AND ")
	limitSQL := b.add(query.Limit)
	offsetSQL := b.add(query.Offset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_installed_plugins
		WHERE %s
		ORDER BY created_at DESC, identifier ASC, user_id ASC
		LIMIT %s OFFSET %s`, pluginColumns, whereSQL, limitSQL, offsetSQL),
		b.args...,
	)
	if err != nil {
		return nil, 0, mapDBError("list installed plugins", ctx, err)
	}
	defer rows.Close()
	items := make([]*PluginRecord, 0)
	for rows.Next() {
		rec, err := scanPlugin(rows)
		if err != nil {
			return nil, 0, mapDBError("list installed plugins", ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapDBError("list installed plugins", ctx, err)
	}
	return items, total, nil
}

// Install upserts one installed plugin keyed by (user_id, identifier) and
// reports whether a new row was inserted. Quarantining an existing
// source = 'agent-eval' row mirrors PluginModel.create.
func (s *PluginStore) Install(
	ctx context.Context,
	input InstallPluginInput,
) (*PluginRecord, bool, error) {
	if err := s.requireReady("install plugin", ctx); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(input.Identifier) == "" {
		return nil, false, invalidInputError("install plugin", "identifier is required")
	}
	if strings.TrimSpace(input.Type) == "" {
		return nil, false, invalidInputError("install plugin", "type is required")
	}
	manifestArg, err := encodeJSONObjectArg(input.Manifest)
	if err != nil {
		return nil, false, invalidInputError("install plugin", err.Error())
	}
	settingsArg, err := encodeJSONObjectArg(input.Settings)
	if err != nil {
		return nil, false, invalidInputError("install plugin", err.Error())
	}
	customArg, err := encodeJSONObjectArg(input.CustomParams)
	if err != nil {
		return nil, false, invalidInputError("install plugin", err.Error())
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	sourceArg := any(nil)
	sourceValue := ""
	if input.Source != nil {
		sourceValue = *input.Source
		sourceArg = sourceValue
	}
	now := s.now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, mapDBError("install plugin", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if sourceValue != "agent-eval" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE user_installed_plugins
			SET identifier = 'agent-eval:' || gen_random_uuid()::text
			WHERE user_id = $1 AND identifier = $2 AND source = 'agent-eval'`,
			s.userID, input.Identifier,
		); err != nil {
			return nil, false, mapDBError("quarantine legacy eval plugin", ctx, err)
		}
	}
	var existing int
	scanErr := tx.QueryRowContext(ctx, `
		SELECT 1 FROM user_installed_plugins
		WHERE user_id = $1 AND identifier = $2 AND COALESCE(source, '') <> 'agent-eval'
		LIMIT 1`, s.userID, input.Identifier,
	).Scan(&existing)
	if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
		return nil, false, mapDBError("check existing installed plugin", ctx, scanErr)
	}
	created := errors.Is(scanErr, sql.ErrNoRows)

	rec, err := scanPlugin(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_installed_plugins (
			user_id, identifier, type, manifest, settings, custom_params,
			source, workspace_id, accessed_at, created_at, updated_at
		) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb, $7, $8, $9, $9, $9)
		ON CONFLICT (user_id, identifier) DO UPDATE SET
			type = EXCLUDED.type,
			manifest = EXCLUDED.manifest,
			settings = EXCLUDED.settings,
			custom_params = EXCLUDED.custom_params,
			source = EXCLUDED.source,
			workspace_id = EXCLUDED.workspace_id,
			updated_at = EXCLUDED.updated_at
		RETURNING %s`, pluginColumns),
		s.userID, input.Identifier, input.Type, manifestArg, settingsArg, customArg,
		sourceArg, workspaceArg, now,
	))
	if err != nil {
		return nil, false, mapDBError("install plugin", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, mapDBError("commit install plugin", ctx, err)
	}
	return rec, created, nil
}

// Update patches manifest, settings or custom_params of the row owned by
// ownerUserID and identifier within the caller's scope.
func (s *PluginStore) Update(
	ctx context.Context,
	ownerUserID, identifier string,
	update PluginUpdate,
) (*PluginRecord, error) {
	if err := s.requireReady("update installed plugin", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(identifier) == "" {
		return nil, invalidInputError("update installed plugin", "user id and identifier are required")
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 4)
	addJSONSet := func(column string, value Optional[map[string]any]) error {
		if !value.Set {
			return nil
		}
		arg, err := encodeJSONObjectArg(value.Value)
		if err != nil {
			return err
		}
		sets = append(sets, column+" = "+b.add(arg)+"::jsonb")
		return nil
	}
	if err := addJSONSet("manifest", update.Manifest); err != nil {
		return nil, invalidInputError("update installed plugin", err.Error())
	}
	if err := addJSONSet("settings", update.Settings); err != nil {
		return nil, invalidInputError("update installed plugin", err.Error())
	}
	if err := addJSONSet("custom_params", update.CustomParams); err != nil {
		return nil, invalidInputError("update installed plugin", err.Error())
	}
	if len(sets) == 0 {
		return nil, invalidInputError("update installed plugin", "no fields to update")
	}
	sets = append(sets, "updated_at = "+b.add(s.now()))

	conditions := []string{
		"user_id = " + b.add(ownerUserID),
		"identifier = " + b.add(identifier),
		pluginVisibleCondition(),
	}
	conditions = append(conditions, s.scopeConditions(b, "")...)

	rec, err := scanPlugin(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_installed_plugins SET %s
		WHERE %s
		RETURNING %s`,
		strings.Join(sets, ", "), strings.Join(conditions, " AND "), pluginColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update installed plugin", ctx, err)
	}
	return rec, nil
}

// Delete removes one visible installed plugin row (ownerUserID set) or every
// visible row for identifier in the caller's scope (ownerUserID nil). It
// returns the number of removed rows.
func (s *PluginStore) Delete(
	ctx context.Context,
	identifier string,
	ownerUserID *string,
) (int64, error) {
	if err := s.requireReady("delete installed plugin", ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(identifier) == "" {
		return 0, invalidInputError("delete installed plugin", "identifier is required")
	}
	b := &queryBuilder{}
	conditions := []string{"identifier = " + b.add(identifier), pluginVisibleCondition()}
	if ownerUserID != nil && strings.TrimSpace(*ownerUserID) != "" {
		conditions = append(conditions, "user_id = "+b.add(*ownerUserID))
	}
	conditions = append(conditions, s.scopeConditions(b, "")...)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM user_installed_plugins WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("delete installed plugin", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete installed plugin", ctx, err)
	}
	return affected, nil
}
