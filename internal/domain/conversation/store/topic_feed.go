package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultTopicFeedPageSize mirrors TopicModel.queryTopics's pageSize default.
	DefaultTopicFeedPageSize = 200
	// MaxTopicFeedPageSize mirrors the baseline topic.queryTopics zod maximum.
	MaxTopicFeedPageSize = 500
	// LastMessagePreviewLength mirrors LAST_MESSAGE_PREVIEW_LENGTH in
	// packages/database/src/models/topic/list.ts.
	LastMessagePreviewLength = 2000
)

const topicFeedColumns = `topics.id, topics.session_id, topics.user_id, topics.favorite,
	topics.title, topics.created_at, topics.updated_at, topics.client_id,
	topics.accessed_at, topics.history_summary, topics.metadata, topics.group_id,
	topics.content, topics.editor_data, topics.agent_id, topics.trigger, topics.mode,
	topics.description, topics.status, topics.completed_at,
	topics.total_cost::double precision AS total_cost, topics.total_input_tokens,
	topics.total_output_tokens, topics.total_tokens, topics.cost, topics.usage,
	topics.model, topics.provider, topics.sender_id, topics.workspace_id,
	topics.deleted_at, topics.is_deleted, topics.project_id,
	topics.project_working_directory_id::text AS project_working_directory_id,
	topics.visibility`

// QueryTopicFeedParams mirrors the baseline topic.queryTopics input
// (TopicModel.queryTopics): page size, status filter and the optional
// last-assistant-message subquery. PageSizeSet distinguishes an omitted page
// size (default 200) from an explicit 0 (baseline limit(0)).
type QueryTopicFeedParams struct {
	PageSize        int
	PageSizeSet     bool
	Statuses        []string
	WithLastMessage bool
}

// QueryTopicFeedItem is one row of the baseline TopicModel.queryTopics feed.
type QueryTopicFeedItem struct {
	Topic                *TopicRecord
	LastAssistantMessage *string
	ParentVisibility     *string
	RunStartedAt         *time.Time
}

// feedRowScanner appends the feed-only projection columns to scanTopic's
// destination list so the shared topic scanner stays untouched.
type feedRowScanner struct {
	rows  *sql.Rows
	extra []any
}

func (s feedRowScanner) Scan(dest ...any) error {
	return s.rows.Scan(append(dest, s.extra...)...)
}

func topicFeedRunStartedAtSQL() string {
	const liveStatuses = `('idle','running','waiting_for_human','waiting_for_async_tool','waiting_for_client')`
	const unboundedStatuses = `('waiting_for_human','waiting_for_async_tool')`
	const stampRegex = `'^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]+)?(Z|[+-][0-9]{2}:?[0-9]{2})$'`
	return fmt.Sprintf(`CASE
		WHEN topics.status = 'running' THEN COALESCE(
			(SELECT ao.started_at FROM agent_operations ao
			 WHERE ao.topic_id = topics.id AND ao.status = 'running'
			   AND ao.parent_operation_id IS NULL AND ao.started_at IS NOT NULL
			 ORDER BY ao.started_at DESC LIMIT 1),
			CASE WHEN (topics.metadata ->> 'runStartedAt') ~ %s
			     THEN (topics.metadata ->> 'runStartedAt')::timestamptz END)
		ELSE CASE
			WHEN COALESCE(topics.status, 'active') = 'active'
			 AND COALESCE(topics.metadata -> 'runningOperation' ->> 'operationId', '') <> ''
			THEN COALESCE(
				(SELECT ao.started_at FROM agent_operations ao
				 WHERE ao.id = (topics.metadata -> 'runningOperation' ->> 'operationId')
				   AND ao.topic_id = topics.id AND ao.parent_operation_id IS NULL
				   AND ao.started_at IS NOT NULL
				   AND (ao.status IN %s
				        OR (ao.status IN %s
				            AND ao.created_at > now() - interval '21600 seconds'))
				 LIMIT 1),
				CASE WHEN NOT EXISTS (
					SELECT 1 FROM agent_operations ao
					WHERE ao.id = (topics.metadata -> 'runningOperation' ->> 'operationId'))
				 AND (topics.metadata -> 'runningOperation' ->> 'startedAt') ~ %s
				 AND (topics.metadata -> 'runningOperation' ->> 'startedAt')::timestamptz
				     > now() - interval '21600 seconds'
				THEN (topics.metadata -> 'runningOperation' ->> 'startedAt')::timestamptz END)
			END
		END`, stampRegex, unboundedStatuses, liveStatuses, stampRegex)
}

// QueryTopicFeed mirrors TopicModel.queryTopics: the caller's visible live
// non-channel topics with a resolvable visible parent, newest updated_at first,
// optional status filter and the last non-empty assistant message subquery
// (left(content, 2001), truncated to 2000 characters plus a trailing ellipsis).
func (s *TopicStore) QueryTopicFeed(
	ctx context.Context,
	params QueryTopicFeedParams,
) ([]QueryTopicFeedItem, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query topic feed", ctx); err != nil {
		return nil, err
	}
	pageSize := DefaultTopicFeedPageSize
	if params.PageSizeSet {
		if params.PageSize < 0 {
			return nil, invalidInputError("query topic feed", "negative page size")
		}
		pageSize = params.PageSize
	}
	if pageSize == 0 {
		return []QueryTopicFeedItem{}, nil
	}

	b := &queryBuilder{}
	parentVisibilityExpr := "COALESCE(chat_groups.visibility, agents.visibility)"
	lastMessageExpr := "NULL::text"
	if params.WithLastMessage {
		messageScope := b.workspaceScopeQualified("messages", s.userID, s.workspaceID, false, true, false)
		lastMessageExpr = fmt.Sprintf(
			`(SELECT left(messages.content, %d) FROM messages
			  WHERE messages.topic_id = topics.id AND messages.role = 'assistant'
			    AND %s AND messages.content <> ''
			  ORDER BY messages.created_at DESC LIMIT 1)`,
			LastMessagePreviewLength+1, messageScope,
		)
	}
	runStartedExpr := topicFeedRunStartedAtSQL()

	conditions := []string{
		s.topicFeedOwnershipSQL(b),
		"(topics.trigger IS NULL OR topics.trigger <> 'channel')",
	}
	parentWhere := s.topicFeedParentWhereSQL(b)
	conditions = append(conditions, parentWhere)
	if len(params.Statuses) > 0 {
		conditions = append(conditions, addInCondition(b, "topics.status", params.Statuses))
	}
	limitPlaceholder := b.add(pageSize)

	query := fmt.Sprintf(`
		SELECT %s, %s AS parent_visibility, %s AS last_assistant_message,
		       %s AS run_started_at
		FROM topics
		LEFT JOIN agents ON topics.agent_id = agents.id
		LEFT JOIN chat_groups ON topics.group_id = chat_groups.id
		WHERE %s
		ORDER BY topics.updated_at DESC, topics.id ASC
		LIMIT %s`,
		topicFeedColumns, parentVisibilityExpr, lastMessageExpr, runStartedExpr,
		strings.Join(conditions, " AND "), limitPlaceholder,
	)

	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query topic feed", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]QueryTopicFeedItem, 0)
	for rows.Next() {
		var (
			parentVisibility sql.NullString
			lastMessage      sql.NullString
			runStartedAt     sql.NullTime
		)
		rec, scanErr := scanTopic(feedRowScanner{
			rows:  rows,
			extra: []any{&parentVisibility, &lastMessage, &runStartedAt},
		})
		if scanErr != nil {
			return nil, mapDBError("scan topic feed row", ctx, scanErr)
		}
		item := QueryTopicFeedItem{
			Topic:            rec,
			ParentVisibility: nullableString(parentVisibility),
			RunStartedAt:     nullableTime(runStartedAt),
		}
		if lastMessage.Valid {
			item.LastAssistantMessage = truncateTopicLastMessage(lastMessage.String)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic feed rows", ctx, err)
	}
	if err := s.attachTopicFeedBotCreator(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

// topicFeedOwnershipSQL is ownershipSQL with table-qualified columns so the
// parent joins in the feed query stay unambiguous.
func (s *TopicStore) topicFeedOwnershipSQL(b *queryBuilder) string {
	scope := b.workspaceScopeQualified("topics", s.userID, s.workspaceID, true, true, false)
	if s.includeShareVisitor {
		return scope
	}
	return "(" + scope + " AND topics.sender_id IS NULL)"
}

// topicFeedParentWhereSQL mirrors visibleParentWhere in
// packages/database/src/models/topic/list.ts: topics without a parent pass;
// group/agent topics must resolve to a visible live parent in caller scope.
func (s *TopicStore) topicFeedParentWhereSQL(b *queryBuilder) string {
	groupScope := b.workspaceScopeQualified("chat_groups", s.userID, s.workspaceID, true, true, false)
	agentScope := b.workspaceScopeQualified("agents", s.userID, s.workspaceID, true, true, false)
	return fmt.Sprintf(`(
		(topics.agent_id IS NULL AND topics.group_id IS NULL)
		OR (topics.group_id IS NOT NULL AND EXISTS (
			SELECT 1 FROM chat_groups WHERE chat_groups.id = topics.group_id AND %s))
		OR (topics.group_id IS NULL AND topics.agent_id IS NOT NULL AND EXISTS (
			SELECT 1 FROM agents WHERE agents.id = topics.agent_id AND %s))
	)`, groupScope, agentScope)
}

// truncateTopicLastMessage applies the baseline preview rule: the subquery
// fetches one character past the limit so an exact-length message stays
// unmarked while a cut one ends with an ellipsis.
func truncateTopicLastMessage(value string) *string {
	runes := []rune(value)
	if len(runes) > LastMessagePreviewLength {
		value = string(runes[:LastMessagePreviewLength]) + "…"
	}
	return &value
}

// attachTopicFeedBotCreator mirrors topicMetadataWithCreator: only topics
// whose metadata carries the `bot` key receive a `botCreator` projection from
// the first user message's metadata->'botSender' (JSON null when absent).
func (s *TopicStore) attachTopicFeedBotCreator(
	ctx context.Context,
	items []QueryTopicFeedItem,
) error {
	botTopicIDs := make([]string, 0)
	for _, item := range items {
		if item.Topic == nil || item.Topic.Metadata == nil {
			continue
		}
		if _, ok := item.Topic.Metadata["bot"]; ok {
			botTopicIDs = append(botTopicIDs, item.Topic.ID)
		}
	}
	if len(botTopicIDs) == 0 {
		return nil
	}

	b := &queryBuilder{}
	placeholders := make([]string, len(botTopicIDs))
	for i, id := range botTopicIDs {
		placeholders[i] = b.add(id)
	}
	messageScope := b.workspaceScopeQualified("messages", s.userID, s.workspaceID, false, true, false)
	query := fmt.Sprintf(`
		SELECT DISTINCT ON (messages.topic_id) messages.topic_id, messages.metadata -> 'botSender'
		FROM messages
		WHERE messages.topic_id IN (%s) AND messages.role = 'user' AND %s
		ORDER BY messages.topic_id, messages.created_at ASC, messages.id ASC`,
		strings.Join(placeholders, ", "), messageScope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return mapDBError("query topic feed bot creator", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	creators := make(map[string]any, len(botTopicIDs))
	for rows.Next() {
		var topicID string
		var raw []byte
		if scanErr := rows.Scan(&topicID, &raw); scanErr != nil {
			return mapDBError("scan topic feed bot creator", ctx, scanErr)
		}
		if len(raw) == 0 {
			creators[topicID] = nil
			continue
		}
		value, decodeErr := decodeJSONValue(raw)
		if decodeErr != nil {
			return mapDBError("decode topic feed bot creator", ctx, decodeErr)
		}
		creators[topicID] = value
	}
	if err := rows.Err(); err != nil {
		return mapDBError("iterate topic feed bot creators", ctx, err)
	}

	for _, item := range items {
		if item.Topic == nil || item.Topic.Metadata == nil {
			continue
		}
		if _, ok := item.Topic.Metadata["bot"]; !ok {
			continue
		}
		if creator, exists := creators[item.Topic.ID]; exists {
			item.Topic.Metadata["botCreator"] = creator
		} else {
			item.Topic.Metadata["botCreator"] = nil
		}
	}
	return nil
}
