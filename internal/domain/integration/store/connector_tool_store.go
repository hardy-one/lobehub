package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

const connectorToolColumns = `t.id::text, t.user_connector_id::text, t.user_id,
	t.workspace_id, t.tool_name, t.display_name, t.description,
	t.input_schema, t.output_schema, t.crud_type, t.render_config,
	t.permission, t.is_work_artifact, t.work_artifact_config, t.limit_config,
	t.metadata, t.accessed_at, t.created_at, t.updated_at`

// ConnectorToolStoreOptions configures a per-request ConnectorToolStore.
type ConnectorToolStoreOptions struct {
	UserID      string
	WorkspaceID *string
	// AgentRun mirrors ConnectorToolModelOptions.agentRun: by-connector reads
	// also reach the caller's own personal connector tools.
	AgentRun bool
	Clock    func() time.Time
}

// ConnectorToolInput is one manifest-synced tool definition. Manifest-derived
// fields overwrite existing values on conflict; user-controlled permission,
// is_work_artifact, work_artifact_config and limit_config are preserved.
type ConnectorToolInput struct {
	ToolName          string
	DisplayName       *string
	Description       *string
	InputSchema       map[string]any
	OutputSchema      map[string]any
	CRUDType          string
	DefaultPermission *string
	RenderConfig      map[string]any
	Metadata          map[string]any
}

// ConnectorToolRecord is the safe projection of one public.user_connector_tools
// row. Manifest and user-owned JSON columns are returned as objects.
type ConnectorToolRecord struct {
	ID                 string
	UserConnectorID    string
	UserID             string
	WorkspaceID        *string
	ToolName           string
	DisplayName        *string
	Description        *string
	InputSchema        map[string]any
	OutputSchema       map[string]any
	CRUDType           string
	RenderConfig       map[string]any
	Permission         string
	IsWorkArtifact     bool
	WorkArtifactConfig map[string]any
	LimitConfig        map[string]any
	Metadata           map[string]any
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ConnectorToolStore is the per-request PostgreSQL store for
// public.user_connector_tools. Tool rows belong to their connector's access
// scope; writes always use the caller's strict scope.
type ConnectorToolStore struct {
	db          *sql.DB
	userID      string
	workspaceID string
	agentRun    bool
	now         func() time.Time
}

// NewConnectorToolStore creates a per-request connector tool store.
func NewConnectorToolStore(
	db *sql.DB,
	opts ConnectorToolStoreOptions,
) *ConnectorToolStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &ConnectorToolStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		agentRun:    opts.AgentRun,
		now:         now,
	}
}

func scanConnectorTool(row rowScanner) (*ConnectorToolRecord, error) {
	var (
		rec             ConnectorToolRecord
		workspaceID     sql.NullString
		displayName     sql.NullString
		description     sql.NullString
		inputSchemaRaw  []byte
		outputSchemaRaw []byte
		renderConfigRaw []byte
		workArtifactRaw []byte
		limitConfigRaw  []byte
		metadataRaw     []byte
	)
	if err := row.Scan(
		&rec.ID,
		&rec.UserConnectorID,
		&rec.UserID,
		&workspaceID,
		&rec.ToolName,
		&displayName,
		&description,
		&inputSchemaRaw,
		&outputSchemaRaw,
		&rec.CRUDType,
		&renderConfigRaw,
		&rec.Permission,
		&rec.IsWorkArtifact,
		&workArtifactRaw,
		&limitConfigRaw,
		&metadataRaw,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DisplayName = nullableString(displayName)
	rec.Description = nullableString(description)
	var err error
	if rec.InputSchema, err = decodeJSONObject(inputSchemaRaw); err != nil {
		return nil, err
	}
	if rec.OutputSchema, err = decodeJSONObject(outputSchemaRaw); err != nil {
		return nil, err
	}
	if rec.RenderConfig, err = decodeJSONObject(renderConfigRaw); err != nil {
		return nil, err
	}
	if rec.WorkArtifactConfig, err = decodeJSONObject(workArtifactRaw); err != nil {
		return nil, err
	}
	if rec.LimitConfig, err = decodeJSONObject(limitConfigRaw); err != nil {
		return nil, err
	}
	if rec.Metadata, err = decodeJSONObject(metadataRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *ConnectorToolStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	return nil
}

func (s *ConnectorToolStore) ownershipConditions(
	b *queryBuilder,
	alias string,
) []string {
	var conditions []string
	if s.workspaceID == "" {
		conditions = append(conditions,
			prefixed(alias, "user_id")+" = "+b.add(s.userID),
			prefixed(alias, "workspace_id")+" IS NULL",
		)
	} else {
		conditions = append(conditions,
			prefixed(alias, "workspace_id")+" = "+b.add(s.workspaceID),
		)
	}
	connectorConditions := connectorAccessScopeConditions(b, "c", s.userID, s.workspaceID)
	conditions = append(conditions,
		"EXISTS (SELECT 1 FROM user_connectors c WHERE c.id = "+
			prefixed(alias, "user_connector_id")+" AND "+
			strings.Join(connectorConditions, " AND ")+")",
	)
	return conditions
}

func (s *ConnectorToolStore) resolvedReadConditions(
	b *queryBuilder,
	alias string,
) []string {
	ownership := s.ownershipConditions(b, alias)
	if !s.agentRun || s.workspaceID == "" {
		return ownership
	}
	personal := []string{
		prefixed(alias, "user_id") + " = " + b.add(s.userID),
		prefixed(alias, "workspace_id") + " IS NULL",
	}
	connectorConditions := connectorAccessScopeConditions(b, "c", s.userID, "")
	personal = append(personal,
		"EXISTS (SELECT 1 FROM user_connectors c WHERE c.id = "+
			prefixed(alias, "user_connector_id")+" AND "+
			strings.Join(connectorConditions, " AND ")+")",
	)
	return []string{
		"(" + strings.Join(ownership, " AND ") + " OR (" +
			strings.Join(personal, " AND ") + "))",
	}
}

func availableToolCondition(alias string) string {
	return fmt.Sprintf(
		"COALESCE(%s ->> 'unavailable', '') <> 'true'",
		prefixed(alias, "metadata"),
	)
}

func (s *ConnectorToolStore) queryTools(
	ctx context.Context,
	op string,
	conditions []string,
	orderBy string,
	limit int,
	b *queryBuilder,
) ([]*ConnectorToolRecord, error) {
	query := fmt.Sprintf(`
		SELECT %s FROM user_connector_tools t
		WHERE %s
		ORDER BY %s`,
		connectorToolColumns, strings.Join(conditions, " AND "), orderBy)
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]*ConnectorToolRecord, 0)
	for rows.Next() {
		rec, err := scanConnectorTool(rows)
		if err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// ListByConnector mirrors queryByConnector: every tool of one visible
// connector, ordered by connector then tool name. Unavailable tombstones are
// excluded unless includeUnavailable is set.
func (s *ConnectorToolStore) ListByConnector(
	ctx context.Context,
	connectorID string,
	includeUnavailable bool,
) ([]*ConnectorToolRecord, error) {
	if err := s.requireReady("list connector tools", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.resolvedReadConditions(b, "t")
	conditions = append(conditions,
		"t.user_connector_id = "+b.add(normalized)+"::uuid",
	)
	if !includeUnavailable {
		conditions = append(conditions, availableToolCondition("t"))
	}
	return s.queryTools(ctx, "list connector tools", conditions,
		"t.user_connector_id ASC, t.tool_name ASC", 0, b)
}

// QueryByConnectorIDs mirrors queryByConnectorIds (disabled excluded) and
// queryAllByConnectorIds (disabled included).
func (s *ConnectorToolStore) QueryByConnectorIDs(
	ctx context.Context,
	connectorIDs []string,
	includeDisabled, includeUnavailable bool,
) ([]*ConnectorToolRecord, error) {
	if err := s.requireReady("query connector tools", ctx); err != nil {
		return nil, err
	}
	if len(connectorIDs) == 0 {
		return []*ConnectorToolRecord{}, nil
	}
	normalized := make([]string, 0, len(connectorIDs))
	for _, id := range connectorIDs {
		value, err := normalizeID(id)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, value)
	}
	b := &queryBuilder{}
	conditions := s.resolvedReadConditions(b, "t")
	conditions = append(conditions,
		inCondition(b, "t.user_connector_id::text", normalized))
	if !includeUnavailable {
		conditions = append(conditions, availableToolCondition("t"))
	}
	if !includeDisabled {
		conditions = append(conditions, "t.permission <> 'disabled'")
	}
	return s.queryTools(ctx, "query connector tools", conditions,
		"t.user_connector_id ASC, t.tool_name ASC", 0, b)
}

// FindByID returns one tool inside the caller's strict scope.
func (s *ConnectorToolStore) FindByID(
	ctx context.Context,
	toolID string,
) (*ConnectorToolRecord, error) {
	if err := s.requireReady("find connector tool", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(toolID)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.ownershipConditions(b, "t")
	conditions = append(conditions, "t.id = "+b.add(normalized)+"::uuid")
	items, err := s.queryTools(ctx, "find connector tool", conditions,
		"t.id ASC", 1, b)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items[0], nil
}

// FindByToolName mirrors findByToolName: one available tool of the scoped
// connectors; connectorID narrows the lookup to one connector when provided.
func (s *ConnectorToolStore) FindByToolName(
	ctx context.Context,
	toolName string,
	connectorID *string,
) (*ConnectorToolRecord, error) {
	if err := s.requireReady("find connector tool by name", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := s.ownershipConditions(b, "t")
	conditions = append(conditions,
		availableToolCondition("t"),
		"t.tool_name = "+b.add(toolName),
	)
	if connectorID != nil {
		normalized, err := normalizeID(*connectorID)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions,
			"t.user_connector_id = "+b.add(normalized)+"::uuid")
	}
	items, err := s.queryTools(ctx, "find connector tool by name", conditions,
		"t.user_connector_id ASC, t.tool_name ASC", 1, b)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items[0], nil
}

// UpsertMany mirrors upsertMany.
func (s *ConnectorToolStore) UpsertMany(
	ctx context.Context,
	connectorID string,
	tools []ConnectorToolInput,
) error {
	if len(tools) == 0 {
		return nil
	}
	return s.syncTools(ctx, connectorID, tools, false)
}

// ReplaceCatalog mirrors replaceCatalog.
func (s *ConnectorToolStore) ReplaceCatalog(
	ctx context.Context,
	connectorID string,
	tools []ConnectorToolInput,
) error {
	return s.syncTools(ctx, connectorID, tools, true)
}

func validateSyncTool(input ConnectorToolInput) (string, error) {
	if err := core.ValidateConnectorToolName(input.ToolName); err != nil {
		return "", err
	}
	if err := core.ValidateConnectorToolDisplayName(input.DisplayName); err != nil {
		return "", err
	}
	if err := core.ValidateConnectorToolCRUDType(input.CRUDType); err != nil {
		return "", err
	}
	permission := core.ConnectorToolPermissionAuto
	if input.DefaultPermission != nil {
		permission = *input.DefaultPermission
		if err := core.ValidateConnectorToolPermission(permission); err != nil {
			return "", err
		}
	}
	return permission, nil
}

func (s *ConnectorToolStore) syncTools(
	ctx context.Context,
	connectorID string,
	tools []ConnectorToolInput,
	replace bool,
) error {
	if err := s.requireReady("sync connector tools", ctx); err != nil {
		return err
	}
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("sync connector tools", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	parentBuilder := &queryBuilder{}
	parentConditions := connectorAccessScopeConditions(
		parentBuilder, "c", s.userID, s.workspaceID,
	)
	parentConditions = append(parentConditions,
		"c.id = "+parentBuilder.add(normalized)+"::uuid",
	)
	var exists int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT 1 FROM user_connectors c WHERE %s LIMIT 1 FOR UPDATE`,
		strings.Join(parentConditions, " AND ")),
		parentBuilder.args...,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return mapDBError("sync connector tools", ctx, err)
	}

	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	for _, tool := range tools {
		permission, err := validateSyncTool(tool)
		if err != nil {
			var validationErr *core.ValidationError
			if errors.As(err, &validationErr) {
				return invalidInputError("sync connector tools", validationErr.Error())
			}
			return invalidInputError("sync connector tools", err.Error())
		}
		inputSchema, err := encodeJSONObjectArg(tool.InputSchema)
		if err != nil {
			return invalidInputError("sync connector tools", err.Error())
		}
		outputSchema, err := encodeJSONObjectArg(tool.OutputSchema)
		if err != nil {
			return invalidInputError("sync connector tools", err.Error())
		}
		renderConfig, err := encodeJSONObjectArg(tool.RenderConfig)
		if err != nil {
			return invalidInputError("sync connector tools", err.Error())
		}
		metadata, err := encodeJSONObjectArg(tool.Metadata)
		if err != nil {
			return invalidInputError("sync connector tools", err.Error())
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO user_connector_tools (
				user_connector_id, user_id, workspace_id, tool_name, display_name,
				description, input_schema, output_schema, crud_type, render_config,
				permission, is_work_artifact, metadata
			) VALUES (
				$1::uuid, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10::jsonb,
				$11, false, $12::jsonb
			)
			ON CONFLICT (user_connector_id, tool_name) DO UPDATE SET
				crud_type = EXCLUDED.crud_type,
				description = EXCLUDED.description,
				display_name = EXCLUDED.display_name,
				input_schema = EXCLUDED.input_schema,
				metadata = EXCLUDED.metadata,
				output_schema = EXCLUDED.output_schema,
				render_config = EXCLUDED.render_config,
				updated_at = $13`,
			normalized, s.userID, workspaceArg, tool.ToolName,
			nullableStringArg(tool.DisplayName), nullableStringArg(tool.Description),
			inputSchema, outputSchema, tool.CRUDType, renderConfig,
			permission, metadata, s.now(),
		); err != nil {
			return mapDBError("sync connector tools", ctx, err)
		}
	}

	if replace {
		missingDeleteBuilder := &queryBuilder{}
		missingDelete := s.ownershipConditions(missingDeleteBuilder, "t")
		missingDelete = append(missingDelete,
			"t.user_connector_id = "+missingDeleteBuilder.add(normalized)+"::uuid",
		)
		if len(tools) > 0 {
			names := make([]string, 0, len(tools))
			for _, tool := range tools {
				names = append(names, tool.ToolName)
			}
			missingDelete = append(missingDelete,
				notInCondition(missingDeleteBuilder, "t.tool_name", names))
		}
		missingDelete = append(missingDelete,
			"t.permission = 'auto'",
			"t.is_work_artifact = false",
			"t.work_artifact_config IS NULL",
			"t.limit_config IS NULL",
			"COALESCE(t.metadata ->> 'mandatoryApproval', '') <> 'true'",
		)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			DELETE FROM user_connector_tools t WHERE %s`,
			strings.Join(missingDelete, " AND ")),
			missingDeleteBuilder.args...,
		); err != nil {
			return mapDBError("sync connector tools", ctx, err)
		}

		missingUpdateBuilder := &queryBuilder{}
		missingUpdate := s.ownershipConditions(missingUpdateBuilder, "t")
		missingUpdate = append(missingUpdate,
			"t.user_connector_id = "+missingUpdateBuilder.add(normalized)+"::uuid",
		)
		if len(tools) > 0 {
			names := make([]string, 0, len(tools))
			for _, tool := range tools {
				names = append(names, tool.ToolName)
			}
			missingUpdate = append(missingUpdate,
				notInCondition(missingUpdateBuilder, "t.tool_name", names))
		}
		missingUpdate = append(missingUpdate,
			"COALESCE(t.metadata ->> 'unavailable', '') <> 'true'",
		)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE user_connector_tools t
			SET metadata = COALESCE(t.metadata, '{}'::jsonb) || '{"unavailable":true}'::jsonb
			WHERE %s`,
			strings.Join(missingUpdate, " AND ")),
			missingUpdateBuilder.args...,
		); err != nil {
			return mapDBError("sync connector tools", ctx, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return mapDBError("sync connector tools", ctx, err)
	}
	return nil
}

// DeleteToolsNotIn mirrors deleteToolsNotIn.
func (s *ConnectorToolStore) DeleteToolsNotIn(
	ctx context.Context,
	connectorID string,
	keepToolNames []string,
) (int64, error) {
	if err := s.requireReady("delete connector tools", ctx); err != nil {
		return 0, err
	}
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions := s.ownershipConditions(b, "t")
	conditions = append(conditions,
		"t.user_connector_id = "+b.add(normalized)+"::uuid",
	)
	if len(keepToolNames) > 0 {
		conditions = append(conditions,
			notInCondition(b, "t.tool_name", keepToolNames))
	}
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		DELETE FROM user_connector_tools t WHERE %s`,
		strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("delete connector tools", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete connector tools", ctx, err)
	}
	return affected, nil
}

// UpdatePermission mirrors updatePermission.
func (s *ConnectorToolStore) UpdatePermission(
	ctx context.Context,
	toolID, permission string,
) (int64, error) {
	if err := s.requireReady("update connector tool permission", ctx); err != nil {
		return 0, err
	}
	if err := core.ValidateConnectorToolPermission(permission); err != nil {
		return 0, invalidInputError("update connector tool permission", err.Error())
	}
	normalized, err := normalizeID(toolID)
	if err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions := s.ownershipConditions(b, "t")
	conditions = append(conditions,
		"t.id = "+b.add(normalized)+"::uuid",
	)
	permissionArg := b.add(permission)
	updatedArg := b.add(s.now())
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE user_connector_tools t
		SET permission = %s, updated_at = %s
		WHERE %s`,
		permissionArg, updatedArg, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("update connector tool permission", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("update connector tool permission", ctx, err)
	}
	return affected, nil
}

// ResetPermissions resets every available tool of one visible connector back
// to auto.
func (s *ConnectorToolStore) ResetPermissions(
	ctx context.Context,
	connectorID string,
) (int64, error) {
	if err := s.requireReady("reset connector tool permissions", ctx); err != nil {
		return 0, err
	}
	normalized, err := normalizeID(connectorID)
	if err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions := s.ownershipConditions(b, "t")
	conditions = append(conditions,
		"t.user_connector_id = "+b.add(normalized)+"::uuid",
		availableToolCondition("t"),
	)
	updatedArg := b.add(s.now())
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(`
		UPDATE user_connector_tools t
		SET permission = 'auto', updated_at = %s
		WHERE %s`,
		updatedArg, strings.Join(conditions, " AND ")),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("reset connector tool permissions", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("reset connector tool permissions", ctx, err)
	}
	return affected, nil
}
