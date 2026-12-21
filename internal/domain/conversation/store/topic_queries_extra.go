package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

const bm25MaxQueryTerms = 48

func (s *TopicStore) messageScopeSQL(b *queryBuilder) string {
	return (&MessageStore{
		db:                  s.db,
		userID:              s.userID,
		workspaceID:         s.workspaceID,
		includeShareVisitor: s.includeShareVisitor,
		now:                 s.now,
	}).messageOwnershipSQL(b)
}

// Count mirrors TopicModel.count / topic.countTopics: visible live non-channel
// topics, optionally narrowed by agent, container (session/group id) and
// created_at date bounds. Invalid date strings are ignored like the baseline
// dayjs validity guards.
func (s *TopicStore) Count(ctx context.Context, params CountTopicsParams) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count topics", ctx); err != nil {
		return 0, err
	}

	b := &queryBuilder{}
	conditions := []string{
		s.ownershipSQL(b),
		"(trigger IS NULL OR trigger <> 'channel')",
	}
	if pointerNonEmpty(params.AgentID) {
		conditions = append(conditions, "agent_id = "+b.add(*params.AgentID))
	}
	if pointerNonEmpty(params.ContainerID) {
		containerExpr := b.add(*params.ContainerID)
		conditions = append(conditions, fmt.Sprintf(
			"(session_id = %s OR group_id = %s)", containerExpr, containerExpr,
		))
	}
	if params.StartDate != nil {
		if parsed, ok := parseTopicDateFilter(*params.StartDate); ok {
			conditions = append(conditions, "created_at >= "+b.add(parsed))
		}
	}
	if params.EndDate != nil {
		if parsed, ok := topicDateEndBound(*params.EndDate); ok {
			conditions = append(conditions, "created_at <= "+b.add(parsed))
		}
	}
	if len(params.Range) == 2 {
		if parsed, ok := parseTopicDateFilter(params.Range[0]); ok {
			conditions = append(conditions, "created_at >= "+b.add(parsed))
		}
		if parsed, ok := topicDateEndBound(params.Range[1]); ok {
			conditions = append(conditions, "created_at <= "+b.add(parsed))
		}
	}

	var total int64
	query := fmt.Sprintf(`SELECT count(*) FROM topics WHERE %s`, strings.Join(conditions, " AND "))
	if err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&total); err != nil {
		return 0, mapDBError("count topics", ctx, err)
	}
	return total, nil
}

// HasTopicFiles mirrors FileModel.hasFilesByTopicIds / topic.hasTopicFiles:
// true when any visible live file in caller scope is attached to a message of
// one of the given topics by the caller.
func (s *TopicStore) HasTopicFiles(ctx context.Context, topicIDs []string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("has topic files", ctx); err != nil {
		return false, err
	}
	if len(topicIDs) == 0 {
		return false, nil
	}

	b := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = b.add(id)
	}
	userID := b.add(s.userID)
	fileScope := b.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
	query := fmt.Sprintf(`
		SELECT 1
		FROM messages_files
		INNER JOIN messages ON messages.id = messages_files.message_id
		INNER JOIN files ON files.id = messages_files.file_id
		WHERE messages.topic_id IN (%s)
			AND messages_files.user_id = %s
			AND %s
		LIMIT 1`, strings.Join(placeholders, ", "), userID, fileScope)
	var found int
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("has topic files", ctx, err)
	}
	return true, nil
}

// MaxTaskDuration mirrors topic.getMaxTaskDuration /
// AgentOperationModel.getMaxDurationSeconds: the longest completed operation
// in caller scope created since one year ago (start of day), in seconds.
func (s *TopicStore) MaxTaskDuration(ctx context.Context) (float64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("get max task duration", ctx); err != nil {
		return 0, err
	}

	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	startDate := today.AddDate(-1, 0, 0)

	b := &queryBuilder{}
	scope := b.workspaceScopeQualified("agent_operations", s.userID, s.workspaceID, false, false, false)
	startPlaceholder := b.add(startDate)
	query := fmt.Sprintf(`
		SELECT COALESCE(MAX(EXTRACT(EPOCH FROM (completed_at - started_at))), 0)
		FROM agent_operations
		WHERE %s
			AND started_at IS NOT NULL
			AND completed_at IS NOT NULL
			AND created_at >= %s`, scope, startPlaceholder)
	var seconds float64
	if err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&seconds); err != nil {
		return 0, mapDBError("get max task duration", ctx, err)
	}
	return seconds, nil
}

// Rank mirrors topic.rankTopics / TopicModel.rank: visible non-channel topics
// ordered by message count (highest first), only topics with at least one
// message. The baseline left join has no message ownership filter; it is
// preserved, with topics.id appended as a deterministic tie-breaker.
func (s *TopicStore) Rank(ctx context.Context, limit int) ([]TopicRankItem, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("rank topics", ctx); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}

	b := &queryBuilder{}
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	limitPlaceholder := b.add(limit)
	query := fmt.Sprintf(`
		SELECT topics.id, topics.title, topics.agent_id, count(messages.id) AS message_count
		FROM topics
		LEFT JOIN messages ON messages.topic_id = topics.id
		WHERE %s AND (topics.trigger IS NULL OR topics.trigger <> 'channel')
		GROUP BY topics.id
		HAVING count(messages.id) > 0
		ORDER BY message_count DESC, topics.id ASC
		LIMIT %s`, scope, limitPlaceholder)

	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("rank topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]TopicRankItem, 0)
	for rows.Next() {
		var item TopicRankItem
		var title, agentID sql.NullString
		if err := rows.Scan(&item.ID, &title, &agentID, &item.Count); err != nil {
			return nil, mapDBError("scan topic rank row", ctx, err)
		}
		item.Title = nullableString(title)
		item.AgentID = nullableString(agentID)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic rank rows", ctx, err)
	}
	return items, nil
}

type recentTopicRow struct {
	id          string
	title       sql.NullString
	agentID     sql.NullString
	groupID     sql.NullString
	sessionID   sql.NullString
	updatedAt   time.Time
	groupTitle  sql.NullString
	groupExists bool
}

// Recent mirrors topic.recentTopics / TopicModel.queryRecent plus the router's
// agent/group summary assembly. Runtime agentId backfill and the after-response
// migration hook are not performed (see README gaps).
func (s *TopicStore) Recent(ctx context.Context, limit int) ([]RecentTopic, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("recent topics", ctx); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 12
	}

	b := &queryBuilder{}
	topicScope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	messageScope := b.workspaceScopeQualified("messages", s.userID, s.workspaceID, false, true, false)
	agentScope := b.agentScopeSQL(s.userID, s.workspaceID)
	limitPlaceholder := b.add(limit)
	query := fmt.Sprintf(`
		SELECT topics.id, topics.title, topics.agent_id, topics.group_id, topics.session_id,
			COALESCE((
				SELECT messages.updated_at FROM messages
				WHERE messages.topic_id = topics.id AND %s
				ORDER BY messages.updated_at DESC LIMIT 1
			), topics.updated_at) AS activity_at,
			chat_groups.title,
			(chat_groups.id IS NOT NULL) AS group_exists
		FROM topics
		LEFT JOIN agents ON agents.id = topics.agent_id AND %s
		LEFT JOIN chat_groups ON chat_groups.id = topics.group_id
			AND chat_groups.is_deleted IS NOT TRUE
		WHERE %s
			AND (topics.trigger IS NULL OR topics.trigger <> 'channel')
			AND (
				topics.group_id IS NOT NULL
				OR agents.slug = 'inbox'
				OR (topics.group_id IS NULL AND agents.virtual <> true)
			)
		ORDER BY activity_at DESC, topics.id ASC
		LIMIT %s`, messageScope, agentScope, topicScope, limitPlaceholder)

	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("recent topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	recent := make([]recentTopicRow, 0, limit)
	legacySessionIDs := make([]string, 0)
	for rows.Next() {
		var row recentTopicRow
		if err := rows.Scan(
			&row.id, &row.title, &row.agentID, &row.groupID, &row.sessionID, &row.updatedAt,
			&row.groupTitle, &row.groupExists,
		); err != nil {
			return nil, mapDBError("scan recent topic row", ctx, err)
		}
		recent = append(recent, row)
		if !row.agentID.Valid && !row.groupID.Valid && row.sessionID.Valid {
			legacySessionIDs = append(legacySessionIDs, row.sessionID.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate recent topic rows", ctx, err)
	}

	legacyAgents, err := s.batchResolveSessionAgentIDs(ctx, legacySessionIDs)
	if err != nil {
		return nil, err
	}

	agentIDs := make([]string, 0, len(recent))
	seenAgent := make(map[string]struct{}, len(recent))
	addAgent := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seenAgent[id]; ok {
			return
		}
		seenAgent[id] = struct{}{}
		agentIDs = append(agentIDs, id)
	}
	for _, row := range recent {
		if row.agentID.Valid {
			addAgent(row.agentID.String)
		} else if !row.groupID.Valid && row.sessionID.Valid {
			addAgent(legacyAgents[row.sessionID.String])
		}
	}
	agents, err := s.recentAgentsByIDs(ctx, agentIDs)
	if err != nil {
		return nil, err
	}

	groupIDs := make([]string, 0, len(recent))
	seenGroup := make(map[string]struct{}, len(recent))
	for _, row := range recent {
		if row.groupID.Valid {
			if _, ok := seenGroup[row.groupID.String]; ok {
				continue
			}
			seenGroup[row.groupID.String] = struct{}{}
			groupIDs = append(groupIDs, row.groupID.String)
		}
	}
	groupMembers, err := s.recentGroupMembers(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	items := make([]RecentTopic, 0, len(recent))
	for _, row := range recent {
		item := RecentTopic{
			ID:        row.id,
			Title:     nullableString(row.title),
			UpdatedAt: row.updatedAt,
		}
		if row.groupID.Valid {
			item.Type = "group"
			var group *RecentTopicGroup
			if row.groupExists {
				group = &RecentTopicGroup{
					ID:      row.groupID.String,
					Title:   nullableString(row.groupTitle),
					Members: groupMembers[row.groupID.String],
				}
				if group.Members == nil {
					group.Members = []RecentTopicGroupMember{}
				}
			}
			item.Group = group
		} else {
			item.Type = "agent"
			agentID := ""
			if row.agentID.Valid {
				agentID = row.agentID.String
			} else if row.sessionID.Valid {
				agentID = legacyAgents[row.sessionID.String]
			}
			item.Agent = agents[agentID]
		}
		items = append(items, item)
	}
	return items, nil
}

type recentAgentRow struct {
	id              string
	slug            sql.NullString
	title           sql.NullString
	avatar          sql.NullString
	backgroundColor sql.NullString
}

func (s *TopicStore) recentAgentsByIDs(
	ctx context.Context,
	ids []string,
) (map[string]*RecentTopicAgent, error) {
	out := make(map[string]*RecentTopicAgent, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := b.agentScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT agents.id, agents.slug, agents.title, agents.avatar, agents.background_color
		FROM agents WHERE agents.id IN (%s) AND %s`,
		strings.Join(placeholders, ", "), scope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("recent topic agents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row recentAgentRow
		if err := rows.Scan(&row.id, &row.slug, &row.title, &row.avatar, &row.backgroundColor); err != nil {
			return nil, mapDBError("scan recent topic agent", ctx, err)
		}
		slug := ""
		if row.slug.Valid {
			slug = row.slug.String
		}
		title := core.NormalizeInboxAgentTitle(nullableString(row.title), slug)
		avatar := core.NormalizeInboxAgentAvatar(nullableString(row.avatar), slug)
		out[row.id] = &RecentTopicAgent{
			ID:              row.id,
			Title:           title,
			Avatar:          avatar,
			BackgroundColor: nullableString(row.backgroundColor),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate recent topic agents", ctx, err)
	}
	return out, nil
}

func (s *TopicStore) recentGroupMembers(
	ctx context.Context,
	groupIDs []string,
) (map[string][]RecentTopicGroupMember, error) {
	out := make(map[string][]RecentTopicGroupMember, len(groupIDs))
	if len(groupIDs) == 0 {
		return out, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(groupIDs))
	for i, id := range groupIDs {
		placeholders[i] = b.add(id)
	}
	agentScope := b.agentScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT chat_groups_agents.chat_group_id, agents.avatar, agents.background_color, agents.slug
		FROM chat_groups_agents
		INNER JOIN agents ON agents.id = chat_groups_agents.agent_id
		WHERE chat_groups_agents.chat_group_id IN (%s) AND %s
		ORDER BY chat_groups_agents."order" ASC, chat_groups_agents.created_at ASC,
			chat_groups_agents.agent_id ASC`,
		strings.Join(placeholders, ", "), agentScope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("recent group members", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var groupID string
		var avatar, backgroundColor, slug sql.NullString
		if err := rows.Scan(&groupID, &avatar, &backgroundColor, &slug); err != nil {
			return nil, mapDBError("scan recent group member", ctx, err)
		}
		out[groupID] = append(out[groupID], RecentTopicGroupMember{
			Avatar:          core.NormalizeInboxAgentAvatar(nullableString(avatar), slug.String),
			BackgroundColor: nullableString(backgroundColor),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate recent group members", ctx, err)
	}
	return out, nil
}

// QueryByKeyword mirrors TopicModel.queryByKeyword / topic.searchTopics using
// ParadeDB pg_search BM25 over topics.title and searchable message content.
// Candidate-source prefiltering from the baseline's optional
// FtsSearchCandidateSource is not part of the native TopicStore contract.
func (s *TopicStore) QueryByKeyword(
	ctx context.Context,
	keyword string,
	scope TopicKeywordScope,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("search topics", ctx); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(keyword)
	if trimmed == "" {
		return []*TopicRecord{}, nil
	}
	bm25, err := sanitizeBm25Query(trimmed)
	if err != nil {
		return nil, invalidInputError("search topics", err.Error())
	}

	scopeSQL := func(b *queryBuilder) string {
		switch {
		case pointerNonEmpty(scope.GroupID):
			return "topics.group_id = " + b.add(*scope.GroupID)
		case pointerNonEmpty(scope.AgentID):
			return "topics.agent_id = " + b.add(*scope.AgentID)
		case scope.ContainerSet:
			if pointerNonEmpty(scope.ContainerID) {
				container := b.add(*scope.ContainerID)
				return fmt.Sprintf(
					"(topics.session_id = %s OR topics.group_id = %s)", container, container,
				)
			}
			return "(topics.session_id IS NULL AND topics.group_id IS NULL)"
		default:
			return ""
		}
	}
	onlyMine := func(b *queryBuilder) string {
		if !scope.OnlyMine {
			return ""
		}
		return "topics.user_id = " + b.add(s.userID)
	}

	titleBuilder := &queryBuilder{}
	titleConditions := []string{
		s.ownershipSQL(titleBuilder),
		"(topics.trigger IS NULL OR topics.trigger <> 'channel')",
	}
	if condition := scopeSQL(titleBuilder); condition != "" {
		titleConditions = append(titleConditions, condition)
	}
	if condition := onlyMine(titleBuilder); condition != "" {
		titleConditions = append(titleConditions, condition)
	}
	titleMatch := titleBuilder.add(bm25)
	titleQuery := fmt.Sprintf(
		`SELECT %s FROM topics WHERE %s AND topics.title @@@ %s ORDER BY topics.updated_at DESC, topics.id ASC`,
		topicColumns, strings.Join(titleConditions, " AND "), titleMatch,
	)
	topicsByTitle, err := s.queryTopicRecords(ctx, "search topics by title", titleQuery, titleBuilder.args...)
	if err != nil {
		return nil, err
	}

	messageBuilder := &queryBuilder{}
	messageConditions := []string{
		s.messageScopeSQL(messageBuilder),
		"messages.role <> 'tool'",
		`(COALESCE(messages.content ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false)
			OR COALESCE(messages.summary ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false))`,
		messageBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor),
		"(topics.trigger IS NULL OR topics.trigger <> 'channel')",
	}
	if condition := scopeSQL(messageBuilder); condition != "" {
		messageConditions = append(messageConditions, condition)
	}
	if condition := onlyMine(messageBuilder); condition != "" {
		messageConditions = append(messageConditions, condition)
	}
	messageMatch := messageBuilder.add(bm25)
	messageQuery := fmt.Sprintf(`
		SELECT messages.topic_id
		FROM messages
		INNER JOIN topics ON messages.topic_id = topics.id
		WHERE %s AND messages.content @@@ %s
		GROUP BY messages.topic_id`,
		strings.Join(messageConditions, " AND "), messageMatch)
	rows, err := s.db.QueryContext(ctx, messageQuery, messageBuilder.args...)
	if err != nil {
		return nil, mapDBError("search topics by message content", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	topicIDs := make([]string, 0)
	for rows.Next() {
		var topicID sql.NullString
		if err := rows.Scan(&topicID); err != nil {
			return nil, mapDBError("scan topic search candidate", ctx, err)
		}
		if topicID.Valid {
			topicIDs = append(topicIDs, topicID.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic search candidates", ctx, err)
	}
	if len(topicIDs) == 0 {
		return topicsByTitle, nil
	}

	byIDBuilder := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = byIDBuilder.add(id)
	}
	byIDScope := s.ownershipSQL(byIDBuilder)
	byIDQuery := fmt.Sprintf(
		`SELECT %s FROM topics WHERE topics.id IN (%s) AND %s ORDER BY topics.updated_at DESC, topics.id ASC`,
		topicColumns, strings.Join(placeholders, ", "), byIDScope,
	)
	topicsByMessages, err := s.queryTopicRecords(ctx, "search topics by message hits", byIDQuery, byIDBuilder.args...)
	if err != nil {
		return nil, err
	}

	merged := make([]*TopicRecord, 0, len(topicsByTitle)+len(topicsByMessages))
	seen := make(map[string]struct{}, len(topicsByTitle)+len(topicsByMessages))
	for _, topic := range topicsByTitle {
		seen[topic.ID] = struct{}{}
		merged = append(merged, topic)
	}
	for _, topic := range topicsByMessages {
		if _, ok := seen[topic.ID]; ok {
			continue
		}
		seen[topic.ID] = struct{}{}
		merged = append(merged, topic)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].UpdatedAt.Equal(merged[j].UpdatedAt) {
			return merged[i].ID < merged[j].ID
		}
		return merged[i].UpdatedAt.After(merged[j].UpdatedAt)
	})
	return merged, nil
}

func (s *TopicStore) queryTopicRecords(
	ctx context.Context,
	op string,
	query string,
	args ...any,
) ([]*TopicRecord, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*TopicRecord, 0)
	for rows.Next() {
		rec, scanErr := scanTopic(rows)
		if scanErr != nil {
			return nil, mapDBError(op+" scan", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate", ctx, err)
	}
	return items, nil
}

// FindViewableTopic mirrors TopicReferenceService.findTopic: try the current
// scope first, then fall back to the caller's personal scope when in workspace
// mode. The baseline canViewTopic resource-permission check is not repeated
// here (the workspace SQL already excludes private/owner rows of other
// members); see README gaps.
func (s *TopicStore) FindViewableTopic(ctx context.Context, id string) (*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find viewable topic", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	rec, err := s.FindByID(ctx, id)
	if err != nil || rec != nil || s.workspaceID == "" {
		return rec, err
	}
	personal := NewTopicStore(s.db, TopicStoreOptions{UserID: s.userID, Clock: s.now})
	return personal.FindByID(ctx, id)
}

// QueryTopicMessagesForContext mirrors the MessageModel.query({topicId}) read
// TopicReferenceService.getTopicContext uses: mainline visible live messages
// of the topic ordered oldest-first (default page size 1000).
func (s *TopicStore) QueryTopicMessagesForContext(
	ctx context.Context,
	topicID string,
) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	ms := &MessageStore{
		db:                  s.db,
		userID:              s.userID,
		workspaceID:         s.workspaceID,
		includeShareVisitor: s.includeShareVisitor,
		now:                 s.now,
	}
	result, err := ms.Query(ctx, QueryMessagesParams{TopicID: &topicID})
	if err != nil {
		return nil, err
	}
	return result.Items, nil
}

// QueryTopicContentIDs returns the document ids associated with a topic and
// the file ids attached to its messages, for the restricted knowledge base
// content guard. The result is deduplicated and deterministic.
func (s *TopicStore) QueryTopicContentIDs(ctx context.Context, topicID string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("query topic content ids", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return []string{}, nil
	}
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	query := fmt.Sprintf(`
		SELECT document_id AS content_id FROM topic_documents WHERE topic_id = %s
		UNION
		SELECT messages_files.file_id AS content_id
		FROM messages_files
		INNER JOIN messages ON messages.id = messages_files.message_id
		WHERE messages.topic_id = %s
		ORDER BY content_id`, topicExpr, topicExpr)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("query topic content ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	for rows.Next() {
		var id sql.NullString
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError("scan topic content id", ctx, scanErr)
		}
		if id.Valid && id.String != "" {
			ids = append(ids, id.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic content ids", ctx, err)
	}
	return ids, nil
}

// QueryTopicTranscript mirrors MessageModel.queryTopicTranscript: visible live
// messages of a topic ordered oldest-first with their message_plugins
// tool_call_id and plugin error. Returns the total count before pagination.
func (s *TopicStore) QueryTopicTranscript(
	ctx context.Context,
	topicID string,
	limit int,
	offset int,
) (TranscriptResult, error) {
	if s == nil || s.db == nil {
		return TranscriptResult{}, ErrNilDB
	}
	if err := contextError("query topic transcript", ctx); err != nil {
		return TranscriptResult{}, err
	}
	if limit <= 0 || offset < 0 {
		return TranscriptResult{}, invalidInputError("query topic transcript", "invalid pagination values")
	}

	countBuilder := &queryBuilder{}
	countTopic := countBuilder.add(topicID)
	messageScope := s.messageScopeSQL(countBuilder)
	visitorCondition := countBuilder.notShareVisitorMessageSQL()
	countQuery := fmt.Sprintf(
		`SELECT count(*) FROM messages
		 WHERE %s AND messages.topic_id = %s AND %s`,
		messageScope, countTopic, visitorCondition,
	)
	var total int64
	if err := s.db.QueryRowContext(ctx, countQuery, countBuilder.args...).Scan(&total); err != nil {
		return TranscriptResult{}, mapDBError("count topic transcript", ctx, err)
	}

	b := &queryBuilder{}
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	scope := s.messageScopeSQL(b)
	visitor := b.notShareVisitorMessageSQL()
	topicPlaceholder := b.add(topicID)
	limitPlaceholder := b.add(limit)
	offsetPlaceholder := b.add(offset)
	query := fmt.Sprintf(`
		SELECT messages.id, messages.role, messages.content, messages.agent_id,
			messages.error, messages.metadata, messages.model, messages.provider,
			messages.reasoning, messages.tools, messages.usage, messages.message_group_id,
			messages.parent_id, messages.thread_id, messages.created_at,
			message_plugins.tool_call_id, message_plugins.error
		FROM messages
		LEFT JOIN message_plugins
			ON message_plugins.id = messages.id AND %s
		WHERE %s AND messages.topic_id = %s AND %s
		ORDER BY messages.created_at ASC, messages.id ASC
		LIMIT %s OFFSET %s`,
		pluginScope, scope, topicPlaceholder, visitor, limitPlaceholder, offsetPlaceholder)

	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return TranscriptResult{}, mapDBError("query topic transcript", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]TranscriptMessage, 0)
	for rows.Next() {
		var (
			item           TranscriptMessage
			content        sql.NullString
			agentID        sql.NullString
			errorRaw       []byte
			metadataRaw    []byte
			model          sql.NullString
			provider       sql.NullString
			reasoningRaw   []byte
			toolsRaw       []byte
			usageRaw       []byte
			messageGroup   sql.NullString
			parentID       sql.NullString
			threadID       sql.NullString
			toolCallID     sql.NullString
			pluginErrorRaw []byte
		)
		if err := rows.Scan(
			&item.ID, &item.Role, &content, &agentID, &errorRaw, &metadataRaw,
			&model, &provider, &reasoningRaw, &toolsRaw, &usageRaw, &messageGroup,
			&parentID, &threadID, &item.CreatedAt, &toolCallID, &pluginErrorRaw,
		); err != nil {
			return TranscriptResult{}, mapDBError("scan topic transcript row", ctx, err)
		}
		item.Content = nullableString(content)
		item.AgentID = nullableString(agentID)
		item.Model = nullableString(model)
		item.Provider = nullableString(provider)
		item.MessageGroupID = nullableString(messageGroup)
		item.ParentID = nullableString(parentID)
		item.ThreadID = nullableString(threadID)
		item.ToolCallID = nullableString(toolCallID)
		if len(errorRaw) > 0 {
			if decoded, decodeErr := decodeJSONAny(errorRaw); decodeErr == nil {
				item.Error = decoded
			}
		}
		if len(reasoningRaw) > 0 {
			if decoded, decodeErr := decodeJSONAny(reasoningRaw); decodeErr == nil {
				item.Reasoning = decoded
			}
		}
		if len(toolsRaw) > 0 {
			if decoded, decodeErr := decodeJSONAny(toolsRaw); decodeErr == nil {
				if list, ok := decoded.([]any); ok {
					item.Tools = list
				}
			}
		}
		if len(pluginErrorRaw) > 0 {
			if decoded, decodeErr := decodeJSONAny(pluginErrorRaw); decodeErr == nil {
				item.PluginError = decoded
			}
		}
		metadata, decodeErr := decodeJSONObject(metadataRaw)
		if decodeErr != nil {
			return TranscriptResult{}, mapDBError("decode topic transcript metadata", ctx, decodeErr)
		}
		item.Metadata = metadata
		usage, decodeErr := decodeJSONObject(usageRaw)
		if decodeErr != nil {
			return TranscriptResult{}, mapDBError("decode topic transcript usage", ctx, decodeErr)
		}
		if usage == nil && metadata != nil {
			if fallback, ok := metadata["usage"].(map[string]any); ok {
				usage = fallback
			}
		}
		item.Usage = usage
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return TranscriptResult{}, mapDBError("iterate topic transcript rows", ctx, err)
	}
	return TranscriptResult{Items: items, Total: total}, nil
}

// ResolveConversationContext mirrors resolveContext / resolveAgentReference:
// resolves a caller-supplied agent or session id inside the store's scope to
// an agent and optional session. Group and multi-agent sessions are rejected
// as invalid context.
func (s *TopicStore) ResolveConversationContext(
	ctx context.Context,
	agentID *string,
	sessionID *string,
) (ResolvedConversationContext, error) {
	if s == nil || s.db == nil {
		return ResolvedConversationContext{}, ErrNilDB
	}
	if err := contextError("resolve conversation context", ctx); err != nil {
		return ResolvedConversationContext{}, err
	}
	id := ""
	if pointerNonEmpty(agentID) {
		id = strings.TrimSpace(*agentID)
	} else if pointerNonEmpty(sessionID) {
		id = strings.TrimSpace(*sessionID)
	}
	if id == "" {
		return ResolvedConversationContext{}, nil
	}

	inbox := id == core.InboxSessionID || id == "ssn_inbox"
	if strings.HasPrefix(id, "agt_") || (!strings.HasPrefix(id, "ssn_") && !inbox) {
		b := &queryBuilder{}
		idExpr := b.add(id)
		scope := b.agentScopeSQL(s.userID, s.workspaceID)
		var found string
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT agents.id FROM agents WHERE agents.id = %s AND %s`, idExpr, scope,
		), b.args...).Scan(&found)
		if err == nil {
			return ResolvedConversationContext{AgentID: &found}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ResolvedConversationContext{}, mapDBError("resolve agent context", ctx, err)
		}
		if strings.HasPrefix(id, "agt_") {
			return ResolvedConversationContext{}, conversationContextNotFoundError("resolve conversation context")
		}
	}

	session, err := s.resolveSessionContext(ctx, id, inbox)
	if err != nil {
		return ResolvedConversationContext{}, err
	}
	if session != nil {
		b := &queryBuilder{}
		sessionPlaceholder := b.add(session.id)
		linkScope := b.agentsToSessionsScopeSQL(s.userID, s.workspaceID)
		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(
			`SELECT agents_to_sessions.agent_id FROM agents_to_sessions
			 WHERE agents_to_sessions.session_id = %s AND %s`, sessionPlaceholder, linkScope,
		), b.args...)
		if err != nil {
			return ResolvedConversationContext{}, mapDBError("resolve session agent links", ctx, err)
		}
		var links []string
		for rows.Next() {
			var linkedAgent string
			if scanErr := rows.Scan(&linkedAgent); scanErr != nil {
				_ = rows.Close()
				return ResolvedConversationContext{}, mapDBError("scan session agent link", ctx, scanErr)
			}
			links = append(links, linkedAgent)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ResolvedConversationContext{}, mapDBError("iterate session agent links", ctx, err)
		}
		_ = rows.Close()
		if session.kind == "group" || len(links) > 1 {
			return ResolvedConversationContext{}, conversationContextInvalidError(
				"resolve conversation context",
				"a group or multi-agent session is not an agent context",
			)
		}
		if len(links) == 1 {
			agentBuilder := &queryBuilder{}
			agentPlaceholder := agentBuilder.add(links[0])
			agentScope := agentBuilder.agentScopeSQL(s.userID, s.workspaceID)
			var found string
			agentErr := s.db.QueryRowContext(ctx, fmt.Sprintf(
				`SELECT agents.id FROM agents WHERE agents.id = %s AND %s`,
				agentPlaceholder, agentScope,
			), agentBuilder.args...).Scan(&found)
			if agentErr == nil {
				sessionID := session.id
				return ResolvedConversationContext{AgentID: &found, SessionID: &sessionID}, nil
			}
			if !errors.Is(agentErr, sql.ErrNoRows) {
				return ResolvedConversationContext{}, mapDBError("resolve linked agent", ctx, agentErr)
			}
		}
	} else if inbox {
		agentBuilder := &queryBuilder{}
		slug := agentBuilder.add(core.InboxSessionID)
		agentScope := agentBuilder.agentScopeSQL(s.userID, s.workspaceID)
		var found string
		agentErr := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT agents.id FROM agents WHERE agents.slug = %s AND %s LIMIT 1`,
			slug, agentScope,
		), agentBuilder.args...).Scan(&found)
		if agentErr == nil {
			return ResolvedConversationContext{AgentID: &found}, nil
		}
		if !errors.Is(agentErr, sql.ErrNoRows) {
			return ResolvedConversationContext{}, mapDBError("resolve inbox agent", ctx, agentErr)
		}
	}
	return ResolvedConversationContext{}, conversationContextNotFoundError("resolve conversation context")
}

type resolvedSessionContext struct {
	id   string
	kind string
}

func (s *TopicStore) resolveSessionContext(
	ctx context.Context,
	id string,
	inbox bool,
) (*resolvedSessionContext, error) {
	b := &queryBuilder{}
	idPlaceholder := b.add(id)
	scope := b.sessionScopeSQL(s.userID, s.workspaceID)
	var found resolvedSessionContext
	var kind sql.NullString
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT sessions.id, sessions.type FROM sessions WHERE sessions.id = %s AND %s`,
		idPlaceholder, scope,
	), b.args...).Scan(&found.id, &kind)
	if err == nil {
		found.kind = kind.String
		return &found, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("resolve session context", ctx, err)
	}
	if !inbox {
		return nil, nil
	}
	inboxBuilder := &queryBuilder{}
	slug := inboxBuilder.add(core.InboxSessionID)
	inboxScope := inboxBuilder.sessionScopeSQL(s.userID, s.workspaceID)
	err = s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT sessions.id, sessions.type FROM sessions
		 WHERE sessions.slug = %s AND %s LIMIT 1`, slug, inboxScope,
	), inboxBuilder.args...).Scan(&found.id, &kind)
	if err == nil {
		found.kind = kind.String
		return &found, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("resolve inbox session", ctx, err)
	}
	return nil, nil
}

// batchResolveSessionAgentIDs mirrors batchResolveSessionAgentIds: each
// session resolves to its single visible agent unless the session is a group
// or has multiple links.
func (s *TopicStore) batchResolveSessionAgentIDs(
	ctx context.Context,
	sessionIDs []string,
) (map[string]string, error) {
	out := make(map[string]string)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(sessionIDs))
	for i, id := range sessionIDs {
		placeholders[i] = b.add(id)
	}
	sessionScope := b.sessionScopeSQL(s.userID, s.workspaceID)
	linkScope := b.agentsToSessionsScopeSQL(s.userID, s.workspaceID)
	agentScope := b.agentScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT sessions.id, sessions.type, agents_to_sessions.agent_id, agents.id
		FROM sessions
		INNER JOIN agents_to_sessions ON agents_to_sessions.session_id = sessions.id AND %s
		LEFT JOIN agents ON agents.id = agents_to_sessions.agent_id AND %s
		WHERE sessions.id IN (%s) AND %s`,
		linkScope, agentScope, strings.Join(placeholders, ", "), sessionScope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("resolve session agent ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	type linkRow struct {
		agentID        sql.NullString
		visibleAgentID sql.NullString
	}
	grouped := make(map[string][]linkRow)
	types := make(map[string]string)
	for rows.Next() {
		var sessionID string
		var sessionType, agentID, visibleAgentID sql.NullString
		if err := rows.Scan(&sessionID, &sessionType, &agentID, &visibleAgentID); err != nil {
			return nil, mapDBError("scan session agent link", ctx, err)
		}
		types[sessionID] = sessionType.String
		grouped[sessionID] = append(grouped[sessionID], linkRow{agentID: agentID, visibleAgentID: visibleAgentID})
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate session agent links", ctx, err)
	}
	for sessionID, links := range grouped {
		if len(links) == 1 && types[sessionID] != "group" && links[0].visibleAgentID.Valid {
			out[sessionID] = links[0].visibleAgentID.String
		}
	}
	return out, nil
}

// FindAgentOperation returns the operation row by id regardless of caller
// scope; callers verify ownership/status/workspace themselves.
func (s *TopicStore) FindAgentOperation(
	ctx context.Context,
	operationID string,
) (*AgentOperationRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find agent operation", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(operationID) == "" {
		return nil, nil
	}
	var (
		rec         AgentOperationRecord
		workspaceID sql.NullString
		topicID     sql.NullString
		model       sql.NullString
		provider    sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, workspace_id, topic_id, status, model, provider
		FROM agent_operations WHERE id = $1 LIMIT 1`, operationID,
	).Scan(&rec.ID, &rec.UserID, &workspaceID, &topicID, &rec.Status, &model, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find agent operation", ctx, err)
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.TopicID = nullableString(topicID)
	rec.Model = nullableString(model)
	rec.Provider = nullableString(provider)
	return &rec, nil
}

var topicIDPattern = regexp.MustCompile(`^\w+$`)

// IsNamedInConversation mirrors TopicReferenceService.isNamedInConversation:
// true when topicID is conversationTopicID itself or appears in a user
// message of the conversation's mainline, as a bare id or markdown-escaped
// (`tpc\_…`), bounded so a longer id does not count.
func (s *TopicStore) IsNamedInConversation(
	ctx context.Context,
	conversationTopicID string,
	topicID string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	if err := contextError("check topic named in conversation", ctx); err != nil {
		return false, err
	}
	if conversationTopicID == "" || topicID == "" {
		return false, nil
	}
	if topicID == conversationTopicID {
		return true, nil
	}
	if !topicIDPattern.MatchString(topicID) {
		return false, nil
	}
	quoted := regexp.QuoteMeta(topicID)
	escaped := strings.ReplaceAll(quoted, "_", `\\_`)
	pattern := fmt.Sprintf(`(^|[^A-Za-z0-9_])(%s|%s)([^A-Za-z0-9_]|$)`, quoted, escaped)

	b := &queryBuilder{}
	conversation := b.add(conversationTopicID)
	scope := s.messageScopeSQL(b)
	patternPlaceholder := b.add(pattern)
	query := fmt.Sprintf(`
		SELECT 1 FROM messages
		WHERE messages.topic_id = %s
			AND messages.role = 'user'
			AND messages.thread_id IS NULL
			AND %s
			AND messages.content ~ %s
		LIMIT 1`, conversation, scope, patternPlaceholder)
	var found int
	err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check topic named in conversation", ctx, err)
	}
	return true, nil
}

// sanitizeBm25Query mirrors packages/database/src/utils/bm25.ts with
// SAFE_BM25_QUERY_OPTIONS (drop boolean operators, cap at 48 terms, escape
// Tantivy syntax and join with AND).
func sanitizeBm25Query(query string) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(query), "-", " ")
	fields := strings.Fields(normalized)
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		switch strings.ToUpper(field) {
		case "AND", "OR", "NOT":
			continue
		}
		if len(terms) >= bm25MaxQueryTerms {
			break
		}
		terms = append(terms, escapeBm25Term(field))
	}
	if len(terms) == 0 {
		return "", errors.New("query is empty after sanitization")
	}
	return strings.Join(terms, " AND "), nil
}

func escapeBm25Term(term string) string {
	var builder strings.Builder
	builder.Grow(len(term))
	for _, char := range term {
		switch char {
		case '+', '&', '|', '!', '(', ')', '{', '}', '[', ']', '^', '"', '\'', '`',
			'~', '*', '?', ':', '\\', '/', '<', '>':
			builder.WriteByte('\\')
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

// IsPgSearchUnavailable reports whether err is the missing pg_search
// extension/operator failure (the baseline topic search directly requires
// ParadeDB's @@@ operator). Handlers use it to fall back to
// QueryByKeywordLike on deployments without pg_search.
func IsPgSearchUnavailable(err error) bool {
	if err == nil {
		return false
	}
	var storeErr *Error
	if errors.As(err, &storeErr) {
		switch storeErr.SQLState {
		case "42883", "42704", "58P01":
			return true
		}
		if storeErr.Cause() != nil {
			msg := strings.ToLower(storeErr.Cause().Error())
			if strings.Contains(msg, "pg_search") || strings.Contains(msg, "@@@") ||
				strings.Contains(msg, "operator does not exist") {
				return true
			}
		}
	}
	return false
}

// sanitizeKeywordTerms mirrors sanitizeBm25Query's term normalization without
// Tantivy escaping, for the pg_like fallback.
func sanitizeKeywordTerms(query string) []string {
	normalized := strings.ReplaceAll(strings.TrimSpace(query), "-", " ")
	fields := strings.Fields(normalized)
	terms := make([]string, 0, len(fields))
	for _, field := range fields {
		switch strings.ToUpper(field) {
		case "AND", "OR", "NOT":
			continue
		}
		if len(terms) >= bm25MaxQueryTerms {
			break
		}
		terms = append(terms, field)
	}
	return terms
}

func likeContainsPattern(term string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
	return "%" + escaped + "%"
}

// QueryByKeywordLike is the extension-free pg_like fallback for
// QueryByKeyword: every sanitized term must appear (case-insensitively) in the
// topic title or in one searchable message's content. Scope, onlyMine,
// channel/visitor exclusions, ordering and merge semantics match
// QueryByKeyword.
func (s *TopicStore) QueryByKeywordLike(
	ctx context.Context,
	keyword string,
	scope TopicKeywordScope,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("search topics (pg_like)", ctx); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(keyword)
	if trimmed == "" {
		return []*TopicRecord{}, nil
	}
	terms := sanitizeKeywordTerms(trimmed)
	if len(terms) == 0 {
		return nil, invalidInputError("search topics (pg_like)", "query is empty after sanitization")
	}

	scopeSQL := func(b *queryBuilder) string {
		switch {
		case pointerNonEmpty(scope.GroupID):
			return "topics.group_id = " + b.add(*scope.GroupID)
		case pointerNonEmpty(scope.AgentID):
			return "topics.agent_id = " + b.add(*scope.AgentID)
		case scope.ContainerSet:
			if pointerNonEmpty(scope.ContainerID) {
				container := b.add(*scope.ContainerID)
				return fmt.Sprintf(
					"(topics.session_id = %s OR topics.group_id = %s)", container, container,
				)
			}
			return "(topics.session_id IS NULL AND topics.group_id IS NULL)"
		default:
			return ""
		}
	}
	onlyMine := func(b *queryBuilder) string {
		if !scope.OnlyMine {
			return ""
		}
		return "topics.user_id = " + b.add(s.userID)
	}

	titleBuilder := &queryBuilder{}
	titleConditions := []string{
		s.ownershipSQL(titleBuilder),
		"(topics.trigger IS NULL OR topics.trigger <> 'channel')",
	}
	if condition := scopeSQL(titleBuilder); condition != "" {
		titleConditions = append(titleConditions, condition)
	}
	if condition := onlyMine(titleBuilder); condition != "" {
		titleConditions = append(titleConditions, condition)
	}
	for _, term := range terms {
		titleConditions = append(titleConditions,
			"topics.title ILIKE "+titleBuilder.add(likeContainsPattern(term))+" ESCAPE '\\'")
	}
	titleQuery := fmt.Sprintf(
		`SELECT %s FROM topics WHERE %s ORDER BY topics.updated_at DESC, topics.id ASC`,
		topicColumns, strings.Join(titleConditions, " AND "),
	)
	topicsByTitle, err := s.queryTopicRecords(ctx, "search topics by title (pg_like)", titleQuery, titleBuilder.args...)
	if err != nil {
		return nil, err
	}

	messageBuilder := &queryBuilder{}
	messageConditions := []string{
		s.messageScopeSQL(messageBuilder),
		"messages.role <> 'tool'",
		`(COALESCE(messages.content ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false)
			OR COALESCE(messages.summary ~ U&'[^[:space:]\00A0\1680\2000-\200A\2028\2029\202F\205F\FEFF]', false))`,
		messageBuilder.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor),
		"(topics.trigger IS NULL OR topics.trigger <> 'channel')",
	}
	if condition := scopeSQL(messageBuilder); condition != "" {
		messageConditions = append(messageConditions, condition)
	}
	if condition := onlyMine(messageBuilder); condition != "" {
		messageConditions = append(messageConditions, condition)
	}
	for _, term := range terms {
		messageConditions = append(messageConditions,
			"messages.content ILIKE "+messageBuilder.add(likeContainsPattern(term))+" ESCAPE '\\'")
	}
	messageQuery := fmt.Sprintf(`
		SELECT messages.topic_id
		FROM messages
		INNER JOIN topics ON messages.topic_id = topics.id
		WHERE %s
		GROUP BY messages.topic_id`,
		strings.Join(messageConditions, " AND "))
	rows, err := s.db.QueryContext(ctx, messageQuery, messageBuilder.args...)
	if err != nil {
		return nil, mapDBError("search topics by message content (pg_like)", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	topicIDs := make([]string, 0)
	for rows.Next() {
		var topicID sql.NullString
		if err := rows.Scan(&topicID); err != nil {
			return nil, mapDBError("scan topic search candidate (pg_like)", ctx, err)
		}
		if topicID.Valid {
			topicIDs = append(topicIDs, topicID.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic search candidates (pg_like)", ctx, err)
	}
	if len(topicIDs) == 0 {
		return topicsByTitle, nil
	}

	byIDBuilder := &queryBuilder{}
	placeholders := make([]string, len(topicIDs))
	for i, id := range topicIDs {
		placeholders[i] = byIDBuilder.add(id)
	}
	byIDScope := s.ownershipSQL(byIDBuilder)
	byIDQuery := fmt.Sprintf(
		`SELECT %s FROM topics WHERE topics.id IN (%s) AND %s ORDER BY topics.updated_at DESC, topics.id ASC`,
		topicColumns, strings.Join(placeholders, ", "), byIDScope,
	)
	topicsByMessages, err := s.queryTopicRecords(ctx, "search topics by message hits (pg_like)", byIDQuery, byIDBuilder.args...)
	if err != nil {
		return nil, err
	}

	merged := make([]*TopicRecord, 0, len(topicsByTitle)+len(topicsByMessages))
	seen := make(map[string]struct{}, len(topicsByTitle)+len(topicsByMessages))
	for _, topic := range topicsByTitle {
		seen[topic.ID] = struct{}{}
		merged = append(merged, topic)
	}
	for _, topic := range topicsByMessages {
		if _, ok := seen[topic.ID]; ok {
			continue
		}
		seen[topic.ID] = struct{}{}
		merged = append(merged, topic)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].UpdatedAt.Equal(merged[j].UpdatedAt) {
			return merged[i].ID < merged[j].ID
		}
		return merged[i].UpdatedAt.After(merged[j].UpdatedAt)
	})
	return merged, nil
}
