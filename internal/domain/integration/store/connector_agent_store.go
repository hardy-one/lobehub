package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetVisibleAny returns one connector row visible in the caller's scope
// including agent-owned rows. Missing or out-of-scope rows return ErrNotFound.
func (s *ConnectorStore) GetVisibleAny(ctx context.Context, id string) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get visible connector", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s LIMIT 1`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("get visible connector", ctx, err)
	}
	return rec, nil
}

// FindScopedByIdentifier finds one connector by exact scope: the given agent
// row when agentID is non-nil, otherwise a base row in the requested
// visibility (default public in workspace scope).
func (s *ConnectorStore) FindScopedByIdentifier(
	ctx context.Context,
	identifier string,
	agentID *string,
	visibility *string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find connector scoped by identifier", ctx); err != nil {
		return nil, err
	}
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, invalidInputError("find connector scoped by identifier", "identifier is required")
	}
	b := &queryBuilder{}
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "identifier = "+b.add(identifier))
	if agentID != nil && strings.TrimSpace(*agentID) != "" {
		conditions = append(conditions, "agent_id = "+b.add(strings.TrimSpace(*agentID)))
	} else {
		conditions = append(conditions, "agent_id IS NULL")
		conditions = append(conditions,
			sameBaseVisibilityConditions(b, "", s.userID, s.workspaceID, visibility)...)
	}
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM user_connectors WHERE %s
		ORDER BY created_at ASC, id ASC LIMIT 1`,
		connectorColumns, strings.Join(conditions, " AND ")),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("find connector scoped by identifier", ctx, err)
	}
	return rec, nil
}

// UpdateAgentBinding sets or clears one visible connector row's agent_id and
// returns the updated projection.
func (s *ConnectorStore) UpdateAgentBinding(
	ctx context.Context,
	id string,
	agentID *string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update connector agent binding", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	agentArg := b.add(nullableStringArg(agentID))
	updatedArg := b.add(s.now())
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors SET agent_id = %s, updated_at = %s
		WHERE %s
		RETURNING %s`,
		agentArg, updatedArg, strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("update connector agent binding", ctx, err)
	}
	return rec, nil
}

// UpdateMountedByAgent sets metadata.mountedByAgentId on one visible connector.
func (s *ConnectorStore) UpdateMountedByAgent(
	ctx context.Context,
	id, agentID string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("mount connector to agent", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	agentArg := b.add(strings.TrimSpace(agentID))
	updatedArg := b.add(s.now())
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors
		SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('mountedByAgentId', %s::text),
			updated_at = %s
		WHERE %s
		RETURNING %s`,
		agentArg, updatedArg, strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("mount connector to agent", ctx, err)
	}
	return rec, nil
}

// ClearMountedByAgent removes metadata.mountedByAgentId from one visible connector.
func (s *ConnectorStore) ClearMountedByAgent(
	ctx context.Context,
	id string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("unmount connector from agent", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(id)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	updatedArg := b.add(s.now())
	conditions := connectorAccessScopeConditions(b, "", s.userID, s.workspaceID)
	conditions = append(conditions, "id = "+b.add(normalized)+"::uuid")
	rec, err := scanConnector(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_connectors
		SET metadata = CASE WHEN metadata IS NULL THEN NULL ELSE metadata - 'mountedByAgentId' END,
			updated_at = %s
		WHERE %s
		RETURNING %s`,
		updatedArg, strings.Join(conditions, " AND "), connectorColumns),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("unmount connector from agent", ctx, err)
	}
	return rec, nil
}

// CopyConnectorToAgent clones one visible connector into a new agent-owned row
// (copying ciphertext verbatim and stripping mountedByAgentId) and copies its
// user_connector_tools rows.
func (s *ConnectorStore) CopyConnectorToAgent(
	ctx context.Context,
	sourceID, agentID string,
) (*ConnectorRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("copy connector to agent", ctx); err != nil {
		return nil, err
	}
	normalized, err := normalizeID(sourceID)
	if err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, invalidInputError("copy connector to agent", "agent id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin copy connector to agent", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockConditions := connectorAccessScopeConditions(lockBuilder, "", s.userID, s.workspaceID)
	lockConditions = append(lockConditions, "id = "+lockBuilder.add(normalized)+"::uuid")
	var lockedID string
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id::text FROM user_connectors WHERE %s FOR UPDATE`,
		strings.Join(lockConditions, " AND ")),
		lockBuilder.args...,
	).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError("lock connector source", ctx, err)
	}
	now := s.now()
	b := &queryBuilder{}
	agentArg := b.add(agentID)
	nowArg := b.add(now)
	rec, err := scanConnector(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO user_connectors (
			user_id, workspace_id, agent_id, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, mcp_stdio_config, status,
			is_enabled, oidc_config, credentials, token_expires_at, metadata,
			visibility, accessed_at, created_at, updated_at
		)
		SELECT user_id, workspace_id, %s, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, mcp_stdio_config, status,
			is_enabled, oidc_config, credentials, token_expires_at,
			CASE WHEN metadata IS NULL THEN NULL ELSE metadata - 'mountedByAgentId' END,
			visibility, %s, %s, %s
		FROM user_connectors WHERE id = %s::uuid
		RETURNING %s`,
		agentArg, nowArg, nowArg, nowArg, b.add(lockedID), connectorColumns),
		b.args...,
	))
	if err != nil {
		return nil, mapDBError("create copied connector", ctx, err)
	}
	toolBuilder := &queryBuilder{}
	toolNewID := toolBuilder.add(rec.ID)
	toolNow := toolBuilder.add(now)
	toolSource := toolBuilder.add(lockedID)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO user_connector_tools (
			user_connector_id, user_id, tool_name, display_name, description,
			input_schema, output_schema, crud_type, render_config, permission,
			is_work_artifact, work_artifact_config, limit_config, metadata,
			accessed_at, created_at, updated_at, workspace_id
		)
		SELECT %s::uuid, user_id, tool_name, display_name, description,
			input_schema, output_schema, crud_type, render_config, permission,
			is_work_artifact, work_artifact_config, limit_config, metadata,
			%s, %s, %s, workspace_id
		FROM user_connector_tools
		WHERE user_connector_id = %s::uuid
		ORDER BY tool_name ASC, id ASC`,
		toolNewID, toolNow, toolNow, toolNow, toolSource),
		toolBuilder.args...,
	); err != nil {
		return nil, mapDBError("copy connector tools", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit copy connector to agent", ctx, err)
	}
	return rec, nil
}

// AgentOwned checks that one agent exists in the caller's scope, is owned by
// the caller (creator/editor guard) and is not deleted, returning its
// visibility.
func (s *ConnectorStore) AgentOwned(ctx context.Context, agentID string) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, ErrNilDB
	}
	if err := contextError("validate editable agent", ctx); err != nil {
		return "", false, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return "", false, invalidInputError("validate editable agent", "agent id is required")
	}
	b := &queryBuilder{}
	conditions := []string{
		"id = " + b.add(agentID),
		"user_id = " + b.add(s.userID),
		"is_deleted IS NOT TRUE",
	}
	if s.workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	}
	var visibility string
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT visibility FROM agents WHERE %s LIMIT 1`,
		strings.Join(conditions, " AND ")), b.args...).Scan(&visibility)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapDBError("validate editable agent", ctx, err)
	}
	if visibility == "" {
		visibility = "public"
	}
	return visibility, true, nil
}

// GetConnectorMemberManage reads the workspace's connector member-manage
// policy from workspaces.settings.connector.memberManage (default all_members).
func GetConnectorMemberManage(ctx context.Context, db *sql.DB, workspaceID string) (string, error) {
	if db == nil {
		return "", ErrNilDB
	}
	if err := contextError("get connector member manage policy", ctx); err != nil {
		return "", err
	}
	var value sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT settings -> 'connector' ->> 'memberManage'
		FROM workspaces WHERE id = $1 LIMIT 1`, workspaceID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", mapDBError("get connector member manage policy", ctx, err)
	}
	if value.Valid && strings.TrimSpace(value.String) == "admins_only" {
		return "admins_only", nil
	}
	return "all_members", nil
}

// UpdateConnectorMemberManage updates the workspace connector policy under
// settings.connector.memberManage and returns the previous value.
func UpdateConnectorMemberManage(
	ctx context.Context,
	db *sql.DB,
	workspaceID, value string,
	now time.Time,
) (string, error) {
	if db == nil {
		return "", ErrNilDB
	}
	if err := contextError("update connector member manage policy", ctx); err != nil {
		return "", err
	}
	normalized := strings.TrimSpace(value)
	if normalized != "admins_only" && normalized != "all_members" {
		return "", invalidInputError("update connector member manage policy", "memberManage must be all_members or admins_only")
	}
	previous, err := GetConnectorMemberManage(ctx, db, workspaceID)
	if err != nil {
		return "", err
	}
	result, err := db.ExecContext(ctx, `
		UPDATE workspaces
		SET settings = COALESCE(settings, '{}'::jsonb) || jsonb_build_object(
			'connector',
			COALESCE(settings -> 'connector', '{}'::jsonb) || jsonb_build_object('memberManage', $2::text)
		), updated_at = $3
		WHERE id = $1`, workspaceID, normalized, now)
	if err != nil {
		return "", mapDBError("update connector member manage policy", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return "", mapDBError("update connector member manage policy", ctx, err)
	}
	if affected == 0 {
		return "", ErrNotFound
	}
	return previous, nil
}
