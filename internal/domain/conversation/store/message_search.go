package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

const (
	defaultTopicMessageSearchLimit = 200
	defaultKeywordSearchLimit      = 20
	maxKeywordSearchLimit          = 100
	automatedPromptTriggerListSQL  = `('cron', 'eval', 'goal_supervision', 'task', 'task_manager')`
	channelTopicExclusionSQL       = `NOT EXISTS (SELECT 1 FROM topics channel_topic WHERE channel_topic.id = messages.topic_id AND channel_topic.trigger = 'channel')`
	searchableMessageContentSQL    = `messages.role <> 'tool' AND messages.content IS NOT NULL AND messages.content !~ '^[[:space:]]*$'`
	messageSearchOrderSQL          = `messages.created_at DESC, messages.id DESC`
)

func messageEscapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func ilikeContainsSQL(column, needle string, b *queryBuilder) string {
	return fmt.Sprintf(`%s ILIKE %s ESCAPE '\'`, column, b.add("%"+messageEscapeLikePattern(needle)+"%"))
}

// TopicMessageSearchMatch is one literal match over a topic's mainline
// (baseline MessageLookupQueries.searchInTopic).
type TopicMessageSearchMatch struct {
	ID         string
	Role       string
	Content    string
	Snippet    string
	MatchCount int
	CreatedAt  time.Time
}

// SearchInTopic performs a literal, case-insensitive substring search over one
// visible topic's mainline, skipping tool rows, oldest first.
func (s *MessageStore) SearchInTopic(
	ctx context.Context,
	topicID, keyword string,
	limit int,
) ([]TopicMessageSearchMatch, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("search messages in topic", ctx); err != nil {
		return nil, err
	}
	needle := strings.TrimSpace(keyword)
	if needle == "" {
		return []TopicMessageSearchMatch{}, nil
	}
	if limit <= 0 {
		limit = defaultTopicMessageSearchLimit
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	topicExpr := b.add(topicID)
	contentMatch := ilikeContainsSQL("messages.content", needle, b)
	limitExpr := b.add(limit)
	query := fmt.Sprintf(`
		SELECT messages.id, messages.role, messages.content, messages.created_at
		FROM messages
		WHERE %s AND messages.topic_id = %s AND messages.thread_id IS NULL
			AND messages.role <> 'tool' AND %s
		ORDER BY messages.created_at ASC, messages.id ASC
		LIMIT %s`,
		scope, topicExpr, contentMatch, limitExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("search messages in topic", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	matches := make([]TopicMessageSearchMatch, 0)
	for rows.Next() {
		var (
			item    TopicMessageSearchMatch
			content string
		)
		if scanErr := rows.Scan(&item.ID, &item.Role, &content, &item.CreatedAt); scanErr != nil {
			return nil, mapDBError("scan topic search match", ctx, scanErr)
		}
		snippet := core.BuildTopicMessageSearchSnippet(content, needle, 60)
		item.Content = content
		item.Snippet = snippet.Snippet
		item.MatchCount = snippet.MatchCount
		matches = append(matches, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic search matches", ctx, err)
	}
	return matches, nil
}

// SearchMessages returns visible full message rows matching keywords
// (baseline MessageModel.queryByKeyword). The native backend uses a portable
// ILIKE substring predicate instead of pg_search BM25.
func (s *MessageStore) SearchMessages(ctx context.Context, keywords string) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("search messages", ctx); err != nil {
		return nil, err
	}
	needle := strings.TrimSpace(keywords)
	if needle == "" {
		return []*MessageRecord{}, nil
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	contentMatch := ilikeContainsSQL("messages.content", needle, b)
	query := fmt.Sprintf(`
		SELECT %s FROM messages
		WHERE %s AND %s AND %s
		ORDER BY %s`,
		messageColumns, scope, searchableMessageContentSQL, contentMatch, messageSearchOrderSQL,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("search messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return nil, mapDBError("scan search message", ctx, err)
	}
	return records, nil
}

// MessageKeywordSearchParams mirrors MessageKeywordSearchParams.
type MessageKeywordSearchParams struct {
	Keyword                string
	Exact                  bool
	IncludeAutomatedPrompt bool
	Roles                  []string
	AgentID                *string
	TopicID                *string
	StartDate              *time.Time
	EndDate                *time.Time
	Limit                  int
	Offset                 int
}

// MessageKeywordSearchItem mirrors MessageKeywordSearchItem.
type MessageKeywordSearchItem struct {
	ID            string
	Role          string
	Content       *string
	Snippet       string
	ContentLength int64
	TopicID       *string
	TopicTitle    *string
	AgentID       *string
	GroupID       *string
	ThreadID      *string
	CreatedAt     time.Time
}

// MessageKeywordSearchResult mirrors MessageKeywordSearchResult.
type MessageKeywordSearchResult struct {
	Items     []MessageKeywordSearchItem
	HasMore   bool
	Truncated bool
}

// SearchByKeyword returns a filtered, paginated keyword search projection with
// topic title and snippet (baseline MessageModel.searchByKeyword). The native
// backend uses a portable ILIKE substring predicate instead of pg_search.
func (s *MessageStore) SearchByKeyword(
	ctx context.Context,
	params MessageKeywordSearchParams,
) (MessageKeywordSearchResult, error) {
	if s == nil || s.db == nil {
		return MessageKeywordSearchResult{}, ErrNilDB
	}
	if err := contextError("search messages by keyword", ctx); err != nil {
		return MessageKeywordSearchResult{}, err
	}
	text := strings.TrimSpace(params.Keyword)
	if text == "" {
		return MessageKeywordSearchResult{Items: []MessageKeywordSearchItem{}}, nil
	}
	limit := params.Limit
	if limit <= 0 {
		limit = defaultKeywordSearchLimit
	}
	if limit > maxKeywordSearchLimit {
		limit = maxKeywordSearchLimit
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}

	b := &queryBuilder{}
	conditions := []string{
		s.messageOwnershipSQL(b),
		searchableMessageContentSQL,
		ilikeContainsSQL("messages.content", text, b),
		channelTopicExclusionSQL,
	}
	if params.Exact {
		conditions = append(conditions, "messages.content ~ "+b.add(core.ExactTermPattern(text)))
	}
	if params.StartDate != nil {
		conditions = append(conditions, "messages.created_at >= "+b.add(*params.StartDate))
	}
	if params.EndDate != nil {
		conditions = append(conditions, "messages.created_at <= "+b.add(*params.EndDate))
	}
	if len(params.Roles) > 0 {
		conditions = append(conditions, "messages.role IN ("+addStringPlaceholders(b, params.Roles)+")")
	}
	if params.TopicID != nil && strings.TrimSpace(*params.TopicID) != "" {
		conditions = append(conditions, "messages.topic_id = "+b.add(*params.TopicID))
	}
	if params.AgentID != nil && strings.TrimSpace(*params.AgentID) != "" {
		agentCondition, err := s.buildAgentConditionSQL(ctx, b, *params.AgentID)
		if err != nil {
			return MessageKeywordSearchResult{}, err
		}
		conditions = append(conditions, agentCondition)
	}
	if !params.IncludeAutomatedPrompt {
		conditions = append(conditions, fmt.Sprintf(`(
			messages.role <> 'user'
			OR (topics.trigger IS NULL AND coalesce(topics.metadata ->> 'taskId', '') = '')
			OR topics.trigger NOT IN %s
		)`, automatedPromptTriggerListSQL))
	}
	where := strings.Join(conditions, " AND ")
	args := append([]any(nil), b.args...)
	limitPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, limit+1)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, offset)
	query := fmt.Sprintf(`
		SELECT messages.id, messages.role, messages.content, messages.created_at,
			messages.topic_id, topics.title, messages.agent_id, messages.group_id,
			messages.thread_id
		FROM messages
		LEFT JOIN topics ON topics.id = messages.topic_id
		WHERE %s
		ORDER BY %s
		LIMIT %s OFFSET %s`,
		where, messageSearchOrderSQL, limitPlaceholder, offsetPlaceholder,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return MessageKeywordSearchResult{}, mapDBError("search messages by keyword", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]MessageKeywordSearchItem, 0, limit+1)
	for rows.Next() {
		var (
			item       MessageKeywordSearchItem
			content    sql.NullString
			createdAt  time.Time
			topicID    sql.NullString
			topicTitle sql.NullString
			agentID    sql.NullString
			groupID    sql.NullString
			threadID   sql.NullString
		)
		if scanErr := rows.Scan(
			&item.ID, &item.Role, &content, &createdAt,
			&topicID, &topicTitle, &agentID, &groupID, &threadID,
		); scanErr != nil {
			return MessageKeywordSearchResult{}, mapDBError("scan keyword search item", ctx, scanErr)
		}
		item.Content = nullableString(content)
		item.CreatedAt = createdAt
		item.TopicID = nullableString(topicID)
		item.TopicTitle = nullableString(topicTitle)
		item.AgentID = nullableString(agentID)
		item.GroupID = nullableString(groupID)
		item.ThreadID = nullableString(threadID)
		body := ""
		if content.Valid {
			body = content.String
		}
		item.ContentLength = int64(utf8.RuneCountInString(body))
		item.Snippet = core.BuildMessageKeywordSnippet(body, text, params.Exact)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return MessageKeywordSearchResult{}, mapDBError("iterate keyword search items", ctx, err)
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return MessageKeywordSearchResult{Items: items, HasMore: hasMore}, nil
}
