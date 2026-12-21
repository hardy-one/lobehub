package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// UpsertGeneralAccess writes the workspace-wide (user_id IS NULL) access level
// row for one resource, mirroring ResourcePermissionModel.setAccessLevel.
func (s *AgentStore) UpsertGeneralAccess(
	ctx context.Context,
	resourceType, resourceID, accessLevel, createdBy string,
) error {
	const op = "upsert resource permission"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	if s.workspaceID == "" {
		return ErrScopeMismatch
	}
	resourceType = strings.TrimSpace(resourceType)
	resourceID = strings.TrimSpace(resourceID)
	accessLevel = strings.TrimSpace(accessLevel)
	if resourceType == "" || resourceID == "" || accessLevel == "" {
		return invalidInputError(op, "resource type, resource id and access level are required")
	}
	b := &queryBuilder{}
	return execMapped(ctx, s.db, op, `
		INSERT INTO resource_permissions
			(workspace_id, resource_type, resource_id, access_level, created_by)
		VALUES (`+b.add(s.workspaceID)+`, `+b.add(resourceType)+`, `+b.add(resourceID)+`,
			`+b.add(accessLevel)+`, `+b.add(createdBy)+`)
		ON CONFLICT (workspace_id, resource_type, resource_id) WHERE user_id IS NULL
		DO UPDATE SET
			access_level = EXCLUDED.access_level,
			created_by = EXCLUDED.created_by,
			updated_at = now()`, b.args...)
}

// RemoveResourcePermissions deletes every workspace-wide and collaborator
// resource_permissions row for one resource in the store's workspace.
func (s *AgentStore) RemoveResourcePermissions(
	ctx context.Context,
	resourceType, resourceID string,
) error {
	const op = "remove resource permissions"
	if err := s.requireReady(op, ctx); err != nil {
		return err
	}
	if s.workspaceID == "" {
		return ErrScopeMismatch
	}
	b := &queryBuilder{}
	return execMapped(ctx, s.db, op, `
		DELETE FROM resource_permissions
		WHERE workspace_id = `+b.add(s.workspaceID)+`
			AND resource_type = `+b.add(resourceType)+`
			AND resource_id = `+b.add(resourceID), b.args...)
}

// upsertGeneralAccessTx is the transaction-scoped counterpart of
// UpsertGeneralAccess.
func (s *AgentStore) upsertGeneralAccessTx(
	ctx context.Context,
	tx dbTX,
	op, resourceType, resourceID, accessLevel, createdBy string,
) error {
	if s.workspaceID == "" {
		return nil
	}
	b := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		INSERT INTO resource_permissions
			(workspace_id, resource_type, resource_id, access_level, created_by)
		VALUES (`+b.add(s.workspaceID)+`, `+b.add(resourceType)+`, `+b.add(resourceID)+`,
			`+b.add(accessLevel)+`, `+b.add(createdBy)+`)
		ON CONFLICT (workspace_id, resource_type, resource_id) WHERE user_id IS NULL
		DO UPDATE SET
			access_level = EXCLUDED.access_level,
			created_by = EXCLUDED.created_by,
			updated_at = now()`, b.args...)
}

// CreateIfAbsent inserts input, treating an existing visible row with the same
// slug as an idempotent hit. It is used by builtin and platform provisioning.
func (s *AgentStore) CreateIfAbsent(
	ctx context.Context,
	input CreateAgentInput,
) (*AgentRecord, bool, error) {
	op := "create agent if absent"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, false, err
	}
	rec, err := s.createOn(ctx, s.db, input)
	if err == nil {
		return rec, true, nil
	}
	if !errors.Is(err, ErrAgentSlugConflict) {
		return nil, false, err
	}
	if input.Slug == nil {
		return nil, false, err
	}
	existing, getErr := s.GetBySlug(ctx, *input.Slug)
	if getErr == nil {
		return existing, false, nil
	}
	if errors.Is(getErr, ErrNotFound) {
		return nil, false, err
	}
	return nil, false, getErr
}

// MigrateLegacyInboxAgent converts a legacy session-backed inbox agent into
// the direct slug='inbox' row (baseline getBuiltinAgent compatibility path).
func (s *AgentStore) MigrateLegacyInboxAgent(ctx context.Context) (*AgentRecord, error) {
	const op = "migrate legacy inbox agent"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"s.slug = 'inbox'",
	}
	conditions = append(conditions, s.scopeConditionsOn(b, "s.", true, false)...)
	conditions = append(conditions, s.scopeConditionsOn(b, "a.", false, true)...)
	var agentID string
	err := s.db.QueryRowContext(ctx, `
		SELECT a.id
		FROM sessions s
		INNER JOIN agents_to_sessions ats ON ats.session_id = s.id
		INNER JOIN agents a ON a.id = ats.agent_id
		WHERE `+joinAnd(conditions)+`
		LIMIT 1`, b.args...).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}

	ub := &queryBuilder{}
	rec, err := scanAgent(s.db.QueryRowContext(ctx, `
		UPDATE agents SET slug = 'inbox', virtual = true
		WHERE id = `+ub.add(agentID)+`
		RETURNING `+agentColumns, ub.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// RankAgents returns visible agents ordered by their live creator topic count.
// Share-visitor topics (sender_id IS NOT NULL), trashed topics, other virtual
// agents and agents without topics are excluded (baseline AgentModel.rank).
func (s *AgentStore) RankAgents(ctx context.Context, limit int) ([]AgentRankRecord, error) {
	const op = "rank agents"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	if limit < 0 {
		return nil, invalidInputError(op, "limit must not be negative")
	}
	if limit == 0 {
		return []AgentRankRecord{}, nil
	}
	b := &queryBuilder{}
	conditions := s.scopeConditionsOn(b, "a.", false, true)
	conditions = append(conditions, "(a.slug = 'inbox' OR a.virtual IS NOT TRUE)")
	query := `
		SELECT a.id, a.slug, a.title, a.name, a.avatar, a.background_color,
			count(t.id)::int AS topic_count
		FROM agents a
		LEFT JOIN topics t ON t.agent_id = a.id
			AND t.sender_id IS NULL
			AND t.is_deleted IS NOT TRUE
		WHERE ` + joinAnd(conditions) + `
		GROUP BY a.id, a.slug, a.title, a.name, a.avatar, a.background_color
		HAVING count(t.id) > 0
		ORDER BY topic_count DESC, a.id ASC
		LIMIT ` + b.add(limit)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	items := make([]AgentRankRecord, 0)
	for rows.Next() {
		var (
			rec             AgentRankRecord
			slug            sql.NullString
			title           sql.NullString
			name            sql.NullString
			avatar          sql.NullString
			backgroundColor sql.NullString
		)
		if err := rows.Scan(
			&rec.ID, &slug, &title, &name, &avatar, &backgroundColor, &rec.Count,
		); err != nil {
			return nil, mapDBError(op, ctx, err)
		}
		rec.Slug = nullableString(slug)
		rec.Title = nullableString(title)
		rec.Name = nullableString(name)
		rec.Avatar = nullableString(avatar)
		rec.BackgroundColor = nullableString(backgroundColor)
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return items, nil
}

// GetDeleteImpact mirrors AgentModel.getDeleteImpact for one agent. The app
// layer resolves delete authority before calling it.
func (s *AgentStore) GetDeleteImpact(
	ctx context.Context,
	agentID, callerUserID string,
) (AgentDeleteImpactRecord, error) {
	const op = "get agent delete impact"
	if err := s.requireReady(op, ctx); err != nil {
		return AgentDeleteImpactRecord{}, err
	}
	agentID = strings.TrimSpace(agentID)
	callerUserID = strings.TrimSpace(callerUserID)
	if agentID == "" || callerUserID == "" {
		return AgentDeleteImpactRecord{}, invalidInputError(op, "agent id and caller id are required")
	}

	var foreignTopics int
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM topics
		WHERE agent_id = $1 AND is_deleted IS NOT TRUE AND user_id <> $2`,
		agentID, callerUserID).Scan(&foreignTopics); err != nil {
		return AgentDeleteImpactRecord{}, mapDBError(op, ctx, err)
	}

	var hasForeignComment, hasForeignTopicMessage, hasForeignTopiclessMessage bool
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM topic_comments tc
			INNER JOIN topics t ON t.id = tc.topic_id
			WHERE t.agent_id = $1
				AND t.is_deleted IS NOT TRUE
				AND (tc.author_user_id IS NULL OR tc.author_user_id <> $2)
		)`, agentID, callerUserID).Scan(&hasForeignComment); err != nil {
		return AgentDeleteImpactRecord{}, mapDBError(op, ctx, err)
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM messages m
			INNER JOIN topics t ON t.id = m.topic_id
			WHERE t.agent_id = $1
				AND t.is_deleted IS NOT TRUE
				AND m.is_deleted IS NOT TRUE
				AND m.user_id <> $2
		)`, agentID, callerUserID).Scan(&hasForeignTopicMessage); err != nil {
		return AgentDeleteImpactRecord{}, mapDBError(op, ctx, err)
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM messages
			WHERE agent_id = $1
				AND topic_id IS NULL
				AND is_deleted IS NOT TRUE
				AND user_id <> $2
		)`, agentID, callerUserID).Scan(&hasForeignTopiclessMessage); err != nil {
		return AgentDeleteImpactRecord{}, mapDBError(op, ctx, err)
	}

	return AgentDeleteImpactRecord{
		ForeignTopicCount: foreignTopics,
		HasForeignContent: foreignTopics > 0 || hasForeignComment ||
			hasForeignTopicMessage || hasForeignTopiclessMessage,
	}, nil
}

func (s *AgentStore) chatGroupVisibleCondition(b *queryBuilder, alias string) string {
	col := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	if s.workspaceID == "" {
		return fmt.Sprintf(
			"(%s = %s AND %s IS NULL AND %s IS NOT TRUE)",
			col("user_id"), b.add(s.userID), col("workspace_id"), col("is_deleted"),
		)
	}
	return fmt.Sprintf(
		`(%s = %s AND (%s IS NULL OR %s = 'public'
			OR (%s IN ('private', 'owner') AND %s = %s))
			AND %s IS NOT TRUE)`,
		col("workspace_id"), b.add(s.workspaceID),
		col("visibility"), col("visibility"),
		col("visibility"), col("user_id"), b.add(s.userID),
		col("is_deleted"),
	)
}

// GetGroupMembershipImpact mirrors AgentModel.getGroupMembershipImpact: only
// visible live agents are inspected, hidden groups still count toward the
// guard but withhold their identity fields.
func (s *AgentStore) GetGroupMembershipImpact(
	ctx context.Context,
	agentIDs []string,
) (AgentGroupMembershipImpact, error) {
	impact := AgentGroupMembershipImpact{
		Blocked: make([]AgentGroupMembershipRef, 0),
		Leaving: make([]AgentGroupMembershipRef, 0),
	}
	const op = "get group membership impact"
	if err := s.requireReady(op, ctx); err != nil {
		return impact, err
	}
	ids, err := normalizeIDList(op, agentIDs)
	if err != nil {
		if len(agentIDs) == 0 {
			return impact, nil
		}
		return impact, err
	}

	vb := &queryBuilder{}
	visibleConditions := []string{addInClause(vb, "a.id", ids)}
	visibleConditions = append(visibleConditions, s.scopeConditionsOn(vb, "a.", false, true)...)
	visibleIDs, err := queryStringColumn(ctx, s.db, op, `
		SELECT a.id FROM agents a
		WHERE `+joinAnd(visibleConditions), vb.args...)
	if err != nil {
		return impact, err
	}
	if len(visibleIDs) == 0 {
		return impact, nil
	}

	b := &queryBuilder{}
	visibleExpr := s.chatGroupVisibleCondition(b, "cg")
	conditions := []string{
		addInClause(b, "cga.agent_id", visibleIDs),
	}
	query := fmt.Sprintf(`
		SELECT cga.agent_id, cg.id, cg.title, cg.avatar, cg.background_color,
			cga.role, a.slug, a.virtual, (%s) AS group_visible
		FROM chat_groups_agents cga
		INNER JOIN chat_groups cg ON cg.id = cga.chat_group_id
		INNER JOIN agents a ON a.id = cga.agent_id
		WHERE %s
		ORDER BY cga.agent_id ASC, cg.id ASC`,
		visibleExpr, joinAnd(conditions))
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return impact, mapDBError(op, ctx, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			agentID      string
			groupID      string
			groupTitle   sql.NullString
			groupAvatar  sql.NullString
			groupBg      sql.NullString
			role         sql.NullString
			slug         sql.NullString
			virtual      sql.NullBool
			groupVisible bool
		)
		if err := rows.Scan(
			&agentID, &groupID, &groupTitle, &groupAvatar, &groupBg,
			&role, &slug, &virtual, &groupVisible,
		); err != nil {
			return impact, mapDBError(op, ctx, err)
		}
		ref := AgentGroupMembershipRef{AgentID: agentID}
		if groupVisible {
			ref.GroupVisible = true
			ref.GroupID = stringPointerValue(groupID)
			ref.GroupTitle = nullableString(groupTitle)
			ref.GroupAvatar = nullableString(groupAvatar)
			ref.GroupBackgroundColor = nullableString(groupBg)
		}
		if core.IsOwnedGroupMembership(role.String, virtual.Valid && virtual.Bool, slug.String) {
			impact.Blocked = append(impact.Blocked, ref)
		} else {
			impact.Leaving = append(impact.Leaving, ref)
		}
	}
	if err := rows.Err(); err != nil {
		return impact, mapDBError(op, ctx, err)
	}
	return impact, nil
}

// QueryAgentsBoundToDevice returns visible agents whose stored agency config
// routes to deviceID (executionTarget device/local) plus extraAgentIDs.
func (s *AgentStore) QueryAgentsBoundToDevice(
	ctx context.Context,
	deviceID string,
	extraAgentIDs []string,
) ([]*AgentRecord, error) {
	const op = "query agents bound to device"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, invalidInputError(op, "device id is required")
	}
	b := &queryBuilder{}
	conditions := s.scopeConditionsOn(b, "a.", false, true)
	conditions = append(conditions, "(a.slug = 'inbox' OR a.virtual IS NOT TRUE)")
	bound := fmt.Sprintf(
		`(a.agency_config ->> 'boundDeviceId' = %s AND a.agency_config ->> 'executionTarget' IN ('device', 'local'))`,
		b.add(deviceID),
	)
	extras := make([]string, 0, len(extraAgentIDs))
	seen := make(map[string]struct{}, len(extraAgentIDs))
	for _, raw := range extraAgentIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		extras = append(extras, id)
	}
	if len(extras) > 0 {
		conditions = append(conditions, "("+bound+" OR "+addInClause(b, "a.id", extras)+")")
	} else {
		conditions = append(conditions, bound)
	}
	query := fmt.Sprintf(`
		SELECT %s FROM agents a
		WHERE %s
		ORDER BY a.updated_at DESC, a.id ASC`,
		aliasAgentColumns("a"), joinAnd(conditions))
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return scanAgentRows(rows, op, ctx)
}

func aliasAgentColumns(alias string) string {
	columns := strings.Split(agentColumns, ",")
	for index, column := range columns {
		column = strings.TrimSpace(column)
		if strings.HasPrefix(column, "array_to_json(") {
			columns[index] = strings.Replace(column, "opening_questions", alias+".opening_questions", 1)
			continue
		}
		columns[index] = alias + "." + column
	}
	return strings.Join(columns, ", ")
}

func stringPointerValue(value string) *string {
	copied := value
	return &copied
}

// CreateAgentOnly inserts the agent, registers it in the chat group and writes
// the default workspace permission in one transaction.
func (s *AgentStore) CreateAgentOnly(
	ctx context.Context,
	input CreateAgentInput,
	groupID string,
) (*AgentRecord, error) {
	const op = "create agent only"
	if err := s.requireReady(op, ctx); err != nil {
		return nil, err
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return nil, invalidInputError(op, "group id is required")
	}
	tx, err := s.beginTx(ctx, op)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	gb := &queryBuilder{}
	groupConditions := []string{
		"id = " + gb.add(groupID),
		"deleted_at IS NULL",
		s.chatGroupVisibleCondition(gb, ""),
	}
	exists, err := rowExists(ctx, tx, op,
		"SELECT 1 FROM chat_groups WHERE "+joinAnd(groupConditions)+" LIMIT 1", gb.args...)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}

	rec, err := s.createOn(ctx, tx, input)
	if err != nil {
		return nil, err
	}

	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	mb := &queryBuilder{}
	now := s.now()
	if err := execMapped(ctx, tx, op, `
		INSERT INTO chat_groups_agents (
			chat_group_id, agent_id, user_id, enabled, "order", role,
			accessed_at, created_at, updated_at, workspace_id
		) VALUES (`+mb.add(groupID)+`, `+mb.add(rec.ID)+`, `+mb.add(s.userID)+`,
			true, 0, 'assistant', `+mb.add(now)+`, `+mb.add(now)+`, `+mb.add(now)+`,
			`+mb.add(workspaceArg)+`)`, mb.args...); err != nil {
		return nil, err
	}

	if s.workspaceID != "" && rec.Visibility != "private" {
		if err := s.upsertGeneralAccessTx(
			ctx, tx, op, "agent", rec.ID, "edit", s.userID,
		); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}
