package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

func messageMatchSQL(column string, b *queryBuilder, value *string) string {
	if pointerNonEmpty(value) {
		return fmt.Sprintf("%s = %s", column, b.add(*value))
	}
	return column + " IS NULL"
}

// sessionMatchMessageSQL mirrors MessageScope.matchSession: 'inbox' and
// absent/empty session ids both match the NULL-session inbox rows.
func sessionMatchMessageSQL(column string, b *queryBuilder, sessionID *string) string {
	if sessionID != nil && *sessionID == "inbox" {
		return column + " IS NULL"
	}
	if pointerNonEmpty(sessionID) {
		return fmt.Sprintf("%s = %s", column, b.add(*sessionID))
	}
	return column + " IS NULL"
}

// buildAgentConditionSQL mirrors MessageLookupQueries.buildAgentCondition:
// direct agent_id match, optional legacy associated session id from
// agents_to_sessions, plus containerless inbox-agent root rows.
func (s *MessageStore) buildAgentConditionSQL(
	ctx context.Context,
	b *queryBuilder,
	agentID string,
) (string, error) {
	lookup := &queryBuilder{}
	agentLookupExpr := lookup.add(agentID)
	scope := lookup.agentsToSessionsScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(
		`SELECT session_id FROM agents_to_sessions WHERE agent_id = %s AND %s LIMIT 1`,
		agentLookupExpr, scope,
	)
	var sessionID sql.NullString
	err := s.db.QueryRowContext(ctx, query, lookup.args...).Scan(&sessionID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", mapDBError("query agent session association", ctx, err)
	}
	direct := "messages.agent_id = " + b.add(agentID)
	if sessionID.Valid && sessionID.String != "" {
		direct = fmt.Sprintf("(%s OR messages.session_id = %s)", direct, b.add(sessionID.String))
	}
	legacy := fmt.Sprintf(
		`(messages.agent_id IS NULL AND messages.session_id IS NULL AND messages.group_id IS NULL AND messages.topic_id IS NULL AND EXISTS (SELECT 1 FROM agents WHERE agents.id = %s AND agents.slug = 'inbox' AND %s))`,
		b.add(agentID), b.agentScopeSQL(s.userID, s.workspaceID),
	)
	return "(" + direct + " OR " + legacy + ")", nil
}

type threadLookupRecord struct {
	SourceMessageID *string
	TopicID         *string
	Type            string
}

func (s *MessageStore) lookupThreadForMessages(
	ctx context.Context,
	threadID string,
) (*threadLookupRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(threadID)
	scope := b.threadScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(
		`SELECT source_message_id, topic_id, type FROM threads WHERE threads.id = %s AND %s LIMIT 1`,
		idExpr, scope,
	)
	var (
		sourceID sql.NullString
		topicID  sql.NullString
		threadTy string
	)
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&sourceID, &topicID, &threadTy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lookup message thread", ctx, err)
	}
	return &threadLookupRecord{
		SourceMessageID: nullableString(sourceID),
		TopicID:         nullableString(topicID),
		Type:            threadTy,
	}, nil
}

func (s *MessageStore) sourceMessageExists(ctx context.Context, sourceID string) (bool, error) {
	b := &queryBuilder{}
	idExpr := b.add(sourceID)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(`SELECT 1 FROM messages WHERE messages.id = %s AND %s LIMIT 1`, idExpr, scope)
	var hit int
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("lookup thread source message", ctx, err)
	}
	return true, nil
}

func (s *MessageStore) sourceMessageCreatedAt(
	ctx context.Context,
	sourceID string,
) (*time.Time, error) {
	b := &queryBuilder{}
	idExpr := b.add(sourceID)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(
		`SELECT messages.created_at FROM messages WHERE messages.id = %s AND %s LIMIT 1`,
		idExpr, scope,
	)
	var createdAt time.Time
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lookup thread source message timestamp", ctx, err)
	}
	return &createdAt, nil
}

func (s *MessageStore) continuationParentMessageIDs(
	ctx context.Context,
	topicID string,
	sourceID string,
	sourceCreatedAt time.Time,
) ([]string, error) {
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	topicExpr := b.add(topicID)
	createdExpr := b.add(sourceCreatedAt)
	sourceExpr := b.add(sourceID)
	query := fmt.Sprintf(`
		SELECT messages.id FROM messages
		WHERE %s AND messages.topic_id = %s AND messages.thread_id IS NULL
			AND (messages.created_at <= %s OR messages.id = %s)
		ORDER BY messages.created_at ASC, messages.id ASC`,
		scope, topicExpr, createdExpr, sourceExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query thread parent messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError("scan thread parent message", ctx, scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate thread parent messages", ctx, err)
	}
	return ids, nil
}

// buildThreadConditionSQL mirrors MessageLookupQueries.buildThreadQueryCondition
// and getThreadParentMessages: thread rows plus the parent rows implied by the
// thread type (continuation: mainline up to the source message; standalone:
// the source message; isolation: none).
func (s *MessageStore) buildThreadConditionSQL(
	ctx context.Context,
	b *queryBuilder,
	threadID string,
) (string, error) {
	threadRecord, err := s.lookupThreadForMessages(ctx, threadID)
	if err != nil {
		return "", err
	}
	parentIDs := make([]string, 0)
	if threadRecord != nil && threadRecord.SourceMessageID != nil && threadRecord.TopicID != nil {
		sourceID := *threadRecord.SourceMessageID
		switch threadRecord.Type {
		case "isolation":
			// No parent messages.
		case "standalone":
			exists, lookupErr := s.sourceMessageExists(ctx, sourceID)
			if lookupErr != nil {
				return "", lookupErr
			}
			if exists {
				parentIDs = append(parentIDs, sourceID)
			}
		default:
			createdAt, lookupErr := s.sourceMessageCreatedAt(ctx, sourceID)
			if lookupErr != nil {
				return "", lookupErr
			}
			if createdAt != nil {
				ids, idsErr := s.continuationParentMessageIDs(
					ctx, *threadRecord.TopicID, sourceID, *createdAt,
				)
				if idsErr != nil {
					return "", idsErr
				}
				parentIDs = ids
			}
		}
	}
	if len(parentIDs) == 0 {
		return "messages.thread_id = " + b.add(threadID), nil
	}
	placeholders := make([]string, len(parentIDs))
	for i, id := range parentIDs {
		placeholders[i] = b.add(id)
	}
	return fmt.Sprintf("(messages.thread_id = %s OR messages.id IN (%s))",
		b.add(threadID), strings.Join(placeholders, ", ")), nil
}

// Query mirrors the supported main paths of MessageModel.query /
// MessageModel.queryWithWhere:
//
//   - ownership (live messages in caller scope, visible live parent topic,
//     share visitor excluded by default);
//   - thread branch (thread + parent messages by thread type), group branch,
//     and the standard topic/session/agent branch;
//   - native ParentID / Role / MessageGroupID filters;
//   - newest-first page fetch reversed to ascending order inside the page,
//     with the baseline topic round-start alignment;
//   - total count before LIMIT/OFFSET (native extension).
//
// MessageGroup nodes (compressedGroup/compareGroup), relation joins (files,
// plugins, translations, TTS, works, thread task details) and the Work summary
// assembly are out of scope (see README).
func (s *MessageStore) Query(
	ctx context.Context,
	params QueryMessagesParams,
) (QueryMessagesResult, error) {
	if s == nil || s.db == nil {
		return QueryMessagesResult{}, ErrNilDB
	}
	if err := contextError("query messages", ctx); err != nil {
		return QueryMessagesResult{}, err
	}
	current := params.Current
	pageSize := params.PageSize
	if pageSize == 0 {
		pageSize = DefaultMessageQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryMessagesResult{}, invalidInputError("query messages", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryMessagesResult{}, invalidInputError("query messages", "pagination offset overflow")
	}

	threadID := normalizeMessageRef(params.ThreadID)
	groupID := normalizeMessageRef(params.GroupID)
	agentID := normalizeMessageRef(params.AgentID)
	topicID := normalizeMessageRef(params.TopicID)

	b := &queryBuilder{}
	conditions := make([]string, 0, 10)
	conditions = append(conditions, s.messageOwnershipSQL(b))

	switch {
	case threadID != nil:
		threadCondition, err := s.buildThreadConditionSQL(ctx, b, *threadID)
		if err != nil {
			return QueryMessagesResult{}, err
		}
		if topicID != nil {
			conditions = append(conditions, "messages.topic_id = "+b.add(*topicID))
		} else if agentID != nil {
			agentCondition, agentErr := s.buildAgentConditionSQL(ctx, b, *agentID)
			if agentErr != nil {
				return QueryMessagesResult{}, agentErr
			}
			conditions = append(conditions, agentCondition)
		} else if pointerNonEmpty(params.SessionID) {
			conditions = append(conditions, sessionMatchMessageSQL("messages.session_id", b, params.SessionID))
		}
		conditions = append(conditions, threadCondition)
	case groupID != nil:
		conditions = append(conditions, "messages.group_id = "+b.add(*groupID))
		conditions = append(conditions, messageMatchSQL("messages.topic_id", b, topicID))
		conditions = append(conditions, "messages.thread_id IS NULL")
	default:
		if topicID != nil {
			conditions = append(conditions, "messages.topic_id = "+b.add(*topicID))
		} else {
			if agentID != nil {
				agentCondition, err := s.buildAgentConditionSQL(ctx, b, *agentID)
				if err != nil {
					return QueryMessagesResult{}, err
				}
				conditions = append(conditions, agentCondition)
			} else {
				conditions = append(conditions, sessionMatchMessageSQL("messages.session_id", b, params.SessionID))
			}
			conditions = append(conditions, "messages.topic_id IS NULL")
		}
		conditions = append(conditions, "messages.group_id IS NULL")
		conditions = append(conditions, "messages.thread_id IS NULL")
	}

	if params.ParentID != nil {
		if pointerNonEmpty(params.ParentID) {
			conditions = append(conditions, "messages.parent_id = "+b.add(*params.ParentID))
		} else {
			conditions = append(conditions, "messages.parent_id IS NULL")
		}
	}
	if pointerNonEmpty(params.Role) {
		conditions = append(conditions, "messages.role = "+b.add(*params.Role))
	}
	if pointerNonEmpty(params.MessageGroupID) {
		conditions = append(conditions, "messages.message_group_id = "+b.add(*params.MessageGroupID))
	} else {
		// Baseline queryWithWhere excludes rows that belong to MessageGroups.
		conditions = append(conditions, "messages.message_group_id IS NULL")
	}
	if params.Before != nil {
		createdExpr := b.add(params.Before.CreatedAt)
		idExpr := b.add(params.Before.ID)
		conditions = append(conditions, fmt.Sprintf(
			"(messages.created_at < %s OR (messages.created_at = %s AND messages.id < %s))",
			createdExpr, createdExpr, idExpr,
		))
	}
	where := strings.Join(conditions, " AND ")

	var total int64
	countQuery := fmt.Sprintf(`SELECT count(*) FROM messages WHERE %s`, where)
	if err := s.db.QueryRowContext(ctx, countQuery, b.args...).Scan(&total); err != nil {
		return QueryMessagesResult{}, mapDBError("count messages", ctx, err)
	}

	itemArgs := append([]any(nil), b.args...)
	limitPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, pageSize)
	offsetPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, offset)
	itemsQuery := fmt.Sprintf(
		`SELECT %s FROM messages WHERE %s ORDER BY messages.created_at DESC, messages.id DESC LIMIT %s OFFSET %s`,
		messageColumns, where, limitPlaceholder, offsetPlaceholder,
	)
	rows, err := s.db.QueryContext(ctx, itemsQuery, itemArgs...)
	if err != nil {
		return QueryMessagesResult{}, mapDBError("query messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return QueryMessagesResult{}, mapDBError("scan message row", ctx, err)
	}
	// Restore ascending (created_at, id) order inside the page, matching
	// queryWithWhere's result.reverse().
	for left, right := 0, len(records)-1; left < right; left, right = left+1, right-1 {
		records[left], records[right] = records[right], records[left]
	}
	// Round-start alignment for topic pages: drop leading non-user rows of a
	// full page so the slice starts on a round start (baseline queryWithWhere).
	if topicID != nil && (current == 0 || params.Before != nil) && len(records) >= pageSize {
		for index, rec := range records {
			if rec.Role == "user" {
				if index > 0 {
					records = records[index:]
				}
				break
			}
		}
	}
	return QueryMessagesResult{Items: records, Total: total}, nil
}

// QueryBySessionID returns every visible live message matching the session
// filter, oldest first (baseline MessageModel.queryBySessionId). nil, an empty
// string or 'inbox' matches rows whose session_id IS NULL.
func (s *MessageStore) QueryBySessionID(
	ctx context.Context,
	sessionID *string,
) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query messages by session", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		s.messageOwnershipSQL(b),
		sessionMatchMessageSQL("messages.session_id", b, sessionID),
	}
	query := fmt.Sprintf(
		`SELECT %s FROM messages WHERE %s ORDER BY messages.created_at ASC, messages.id ASC`,
		messageColumns, strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query messages by session", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return nil, mapDBError("scan message row", ctx, err)
	}
	return records, nil
}

// QueryTopicMessageTree returns lightweight id/parentId/messageGroupId links
// for a topic's message tree, including rows hidden inside MessageGroups
// (baseline MessageModel.queryTopicMessageTree). A nil or empty threadID
// matches mainline rows only.
func (s *MessageStore) QueryTopicMessageTree(
	ctx context.Context,
	topicID string,
	threadID *string,
) ([]MessageTreeNode, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query topic message tree", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return []MessageTreeNode{}, nil
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	topicExpr := b.add(topicID)
	threadExpr := messageMatchSQL("messages.thread_id", b, normalizeMessageRef(threadID))
	query := fmt.Sprintf(`
		SELECT messages.id, messages.parent_id, messages.message_group_id
		FROM messages WHERE %s AND messages.topic_id = %s AND %s
		ORDER BY messages.created_at ASC, messages.id ASC`,
		scope, topicExpr, threadExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query topic message tree", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	nodes := make([]MessageTreeNode, 0)
	for rows.Next() {
		var (
			node           MessageTreeNode
			parentID       sql.NullString
			messageGroupID sql.NullString
		)
		if scanErr := rows.Scan(&node.ID, &parentID, &messageGroupID); scanErr != nil {
			return nil, mapDBError("scan message tree node", ctx, scanErr)
		}
		node.ParentID = nullableString(parentID)
		node.MessageGroupID = nullableString(messageGroupID)
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate message tree nodes", ctx, err)
	}
	return nodes, nil
}

// Children returns the visible live direct children of parentID ordered oldest
// first.
func (s *MessageStore) Children(ctx context.Context, parentID string) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query message children", ctx); err != nil {
		return nil, err
	}
	if parentID == "" {
		return []*MessageRecord{}, nil
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	parentExpr := b.add(parentID)
	query := fmt.Sprintf(
		`SELECT %s FROM messages WHERE %s AND messages.parent_id = %s ORDER BY messages.created_at ASC, messages.id ASC`,
		messageColumns, scope, parentExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query message children", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return nil, mapDBError("scan message row", ctx, err)
	}
	return records, nil
}

// IsDescendantOf reports whether descendantID belongs to the branch rooted at
// ancestorID inside topicID, using the same recursive ancestor CTE as
// MessageSpineQueries.isMessageDescendantOf.
func (s *MessageStore) IsDescendantOf(
	ctx context.Context,
	topicID, ancestorID, descendantID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("check message descendant", ctx); err != nil {
		return false, err
	}
	if topicID == "" || ancestorID == "" || descendantID == "" {
		return false, nil
	}
	b := &queryBuilder{}
	descendantExpr := b.add(descendantID)
	seedTopicExpr := b.add(topicID)
	scope := s.messageOwnershipSQL(b)
	recursiveTopicExpr := b.add(topicID)
	ancestorExpr := b.add(ancestorID)
	query := fmt.Sprintf(`
		WITH RECURSIVE ancestors(id, parent_id) AS (
			SELECT messages.id, messages.parent_id FROM messages
			WHERE messages.id = %s AND messages.topic_id = %s AND %s
			UNION
			SELECT parent.id, parent.parent_id FROM messages parent
			JOIN ancestors child ON parent.id = child.parent_id
			WHERE parent.topic_id = %s
		)
		SELECT 1 FROM ancestors WHERE ancestors.id = %s LIMIT 1`,
		descendantExpr, seedTopicExpr, scope, recursiveTopicExpr, ancestorExpr,
	)
	var hit int
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check message descendant", ctx, err)
	}
	return true, nil
}
