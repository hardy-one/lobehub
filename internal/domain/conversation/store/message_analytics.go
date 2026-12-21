package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// MessageAnalyticsFilters mirrors the baseline messageAnalyticsSchema.
type MessageAnalyticsFilters struct {
	AgentID    *string
	TopicID    *string
	Role       *string
	StartDate  *string
	EndDate    *string
	RangeStart *string
	RangeEnd   *string
}

// MessageAnalyticsListParams configures ListAll pagination and filters.
type MessageAnalyticsListParams struct {
	Filters  MessageAnalyticsFilters
	Current  int
	PageSize int
}

// MessageAnalyticsListResult is the paged ListAll result.
type MessageAnalyticsListResult struct {
	Items []*MessageRecord
	Total int64
}

// TopicMessageCount is one CountByTopic row.
type TopicMessageCount struct {
	TopicID string
	Count   int64
}

// ModelRankItem is one RankModels row.
type ModelRankItem struct {
	ID    string
	Count int64
}

// HeatmapPoint is one day's heatmap bucket.
type HeatmapPoint struct {
	Date  string
	Count int64
	Level int32
}

func parseAnalyticsDate(value string) (time.Time, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed.UTC(), true
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		return parsed.UTC(), true
	}
	if parsed, err := time.Parse("2006-01-02 15:04:05", trimmed); err == nil {
		return parsed.UTC(), true
	}
	return time.Time{}, false
}

func isDateOnly(value string) bool {
	if len(value) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func applyAnalyticsDateBounds(
	conditions *[]string,
	b *queryBuilder,
	startDate, endDate *string,
) {
	applyStart := func(value string) {
		parsed, ok := parseAnalyticsDate(value)
		if !ok {
			return
		}
		*conditions = append(*conditions, "messages.created_at >= "+b.add(parsed))
	}
	applyEnd := func(value string) {
		parsed, ok := parseAnalyticsDate(value)
		if !ok {
			return
		}
		if isDateOnly(strings.TrimSpace(value)) {
			parsed = parsed.AddDate(0, 0, 1)
		}
		*conditions = append(*conditions, "messages.created_at <= "+b.add(parsed))
	}
	if startDate != nil && strings.TrimSpace(*startDate) != "" {
		applyStart(*startDate)
	}
	if endDate != nil && strings.TrimSpace(*endDate) != "" {
		applyEnd(*endDate)
	}
}

func applyAnalyticsRangeBounds(
	conditions *[]string,
	b *queryBuilder,
	rangeStart, rangeEnd *string,
) {
	start, end := "", ""
	if rangeStart != nil {
		start = strings.TrimSpace(*rangeStart)
	}
	if rangeEnd != nil {
		end = strings.TrimSpace(*rangeEnd)
	}
	if start == "" && end == "" {
		return
	}
	_, startOK := parseAnalyticsDate(start)
	_, endOK := parseAnalyticsDate(end)
	if !startOK && !endOK {
		return
	}
	if !startOK {
		applyAnalyticsDateBounds(conditions, b, nil, &end)
		return
	}
	if !endOK {
		applyAnalyticsDateBounds(conditions, b, &start, nil)
		return
	}
	applyAnalyticsDateBounds(conditions, b, &start, &end)
}

func (s *MessageStore) analyticsConditions(b *queryBuilder, filters MessageAnalyticsFilters) []string {
	conditions := []string{
		s.messageOwnershipSQL(b),
		b.notShareVisitorMessageSQL(),
	}
	if filters.AgentID != nil && strings.TrimSpace(*filters.AgentID) != "" {
		conditions = append(conditions, "messages.agent_id = "+b.add(*filters.AgentID))
	}
	if filters.TopicID != nil && strings.TrimSpace(*filters.TopicID) != "" {
		conditions = append(conditions, "messages.topic_id = "+b.add(*filters.TopicID))
	}
	if filters.Role != nil && strings.TrimSpace(*filters.Role) != "" {
		conditions = append(conditions, "messages.role = "+b.add(*filters.Role))
	}
	if filters.RangeStart != nil || filters.RangeEnd != nil {
		applyAnalyticsRangeBounds(&conditions, b, filters.RangeStart, filters.RangeEnd)
	}
	if filters.StartDate != nil || filters.EndDate != nil {
		applyAnalyticsDateBounds(&conditions, b, filters.StartDate, filters.EndDate)
	}
	return conditions
}

// ListAll returns a page of visible messages under analytics filters, newest
// first (baseline MessageModel.queryAll).
func (s *MessageStore) ListAll(
	ctx context.Context,
	params MessageAnalyticsListParams,
) (MessageAnalyticsListResult, error) {
	if s == nil || s.db == nil {
		return MessageAnalyticsListResult{}, ErrNilDB
	}
	if err := contextError("list all messages", ctx); err != nil {
		return MessageAnalyticsListResult{}, err
	}
	current := params.Current
	pageSize := params.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	if current < 0 {
		return MessageAnalyticsListResult{}, invalidInputError("list all messages", "current must be non-negative")
	}
	if pageSize > 1000 {
		pageSize = 1000
	}
	b := &queryBuilder{}
	where := strings.Join(s.analyticsConditions(b, params.Filters), " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM messages WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return MessageAnalyticsListResult{}, mapDBError("count all messages", ctx, err)
	}
	args := append([]any(nil), b.args...)
	limitExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, pageSize)
	offsetExpr := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, current*pageSize)
	query := fmt.Sprintf(`
		SELECT %s FROM messages WHERE %s
		ORDER BY messages.created_at DESC, messages.id DESC
		LIMIT %s OFFSET %s`,
		messageColumns, where, limitExpr, offsetExpr,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return MessageAnalyticsListResult{}, mapDBError("list all messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return MessageAnalyticsListResult{}, mapDBError("scan listed message", ctx, err)
	}
	return MessageAnalyticsListResult{Items: records, Total: total}, nil
}

// Count returns the exact visible message count under analytics filters.
func (s *MessageStore) Count(ctx context.Context, filters MessageAnalyticsFilters) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count messages", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	where := strings.Join(s.analyticsConditions(b, filters), " AND ")
	var count int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM messages WHERE %s`, where), b.args...,
	).Scan(&count); err != nil {
		return 0, mapDBError("count messages", ctx, err)
	}
	return count, nil
}

// CountByTopic counts visible messages grouped by topic, count DESC then
// topic id ASC (baseline MessageModel.countGroupByTopic).
func (s *MessageStore) CountByTopic(
	ctx context.Context,
	filters MessageAnalyticsFilters,
) ([]TopicMessageCount, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("count messages by topic", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := append(s.analyticsConditions(b, filters), "messages.topic_id IS NOT NULL")
	query := fmt.Sprintf(`
		SELECT messages.topic_id, count(*) FROM messages
		WHERE %s GROUP BY messages.topic_id
		ORDER BY count(*) DESC, messages.topic_id ASC`,
		strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("count messages by topic", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]TopicMessageCount, 0)
	for rows.Next() {
		var item TopicMessageCount
		if scanErr := rows.Scan(&item.TopicID, &item.Count); scanErr != nil {
			return nil, mapDBError("scan topic message count", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic message counts", ctx, err)
	}
	return items, nil
}

// CountWords sums message content length under date filters.
func (s *MessageStore) CountWords(
	ctx context.Context,
	startDate, endDate, rangeStart, rangeEnd *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("count message words", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	conditions := []string{s.messageOwnershipSQL(b), b.notShareVisitorMessageSQL()}
	if rangeStart != nil || rangeEnd != nil {
		applyAnalyticsRangeBounds(&conditions, b, rangeStart, rangeEnd)
	}
	if startDate != nil || endDate != nil {
		applyAnalyticsDateBounds(&conditions, b, startDate, endDate)
	}
	query := fmt.Sprintf(
		`SELECT coalesce(sum(length(messages.content)), 0) FROM messages WHERE %s`,
		strings.Join(conditions, " AND "),
	)
	var total float64
	if err := s.db.QueryRowContext(ctx, query, b.args...).Scan(&total); err != nil {
		return 0, mapDBError("count message words", ctx, err)
	}
	return int64(total), nil
}

// TopicStats computes the per-topic message count distribution.
func (s *MessageStore) TopicStats(
	ctx context.Context,
	filters MessageAnalyticsFilters,
) (core.TopicMessageStats, error) {
	if s == nil || s.db == nil {
		return core.TopicMessageStats{}, ErrNilDB
	}
	if err := contextError("topic message stats", ctx); err != nil {
		return core.TopicMessageStats{}, err
	}
	b := &queryBuilder{}
	conditions := append(s.analyticsConditions(b, filters), "messages.topic_id IS NOT NULL")
	query := fmt.Sprintf(`
		SELECT count(*) FROM messages WHERE %s GROUP BY messages.topic_id`,
		strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return core.TopicMessageStats{}, mapDBError("topic message stats", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	counts := make([]int64, 0)
	for rows.Next() {
		var count int64
		if scanErr := rows.Scan(&count); scanErr != nil {
			return core.TopicMessageStats{}, mapDBError("scan topic message count", ctx, scanErr)
		}
		counts = append(counts, count)
	}
	if err := rows.Err(); err != nil {
		return core.TopicMessageStats{}, mapDBError("iterate topic message counts", ctx, err)
	}
	return core.ComputeTopicMessageStats(counts), nil
}

// RankModels ranks models by visible message count, excluding copied
// transcripts (baseline MessageModel.rankModels).
func (s *MessageStore) RankModels(ctx context.Context, limit int) ([]ModelRankItem, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("rank message models", ctx); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	b := &queryBuilder{}
	conditions := []string{
		s.messageOwnershipSQL(b),
		b.notShareVisitorMessageSQL(),
		"messages.model IS NOT NULL",
		"coalesce(messages.metadata ->> 'copied', '') <> 'true'",
	}
	query := fmt.Sprintf(`
		SELECT messages.model, count(*) FROM messages
		WHERE %s GROUP BY messages.model HAVING count(*) > 0
		ORDER BY count(*) DESC, messages.model ASC
		LIMIT %s`,
		strings.Join(conditions, " AND "), b.add(limit),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("rank message models", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]ModelRankItem, 0)
	for rows.Next() {
		var item ModelRankItem
		if scanErr := rows.Scan(&item.ID, &item.Count); scanErr != nil {
			return nil, mapDBError("scan model rank item", ctx, scanErr)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate model rank items", ctx, err)
	}
	return items, nil
}

func (s *MessageStore) heatmapRange() (time.Time, time.Time) {
	now := s.now().UTC()
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := end.AddDate(-1, 0, 0)
	return start, end
}

func heatmapDates(start, end time.Time) []string {
	dates := make([]string, 0, 367)
	for current := start; !current.After(end); current = current.AddDate(0, 0, 1) {
		dates = append(dates, current.Format("2006-01-02"))
	}
	return dates
}

// GetHeatmaps returns the last year's daily message counts with levels.
func (s *MessageStore) GetHeatmaps(ctx context.Context) ([]HeatmapPoint, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get message heatmaps", ctx); err != nil {
		return nil, err
	}
	start, end := s.heatmapRange()
	b := &queryBuilder{}
	conditions := []string{
		s.messageOwnershipSQL(b),
		b.notShareVisitorMessageSQL(),
		"messages.created_at >= " + b.add(start),
		"messages.created_at < " + b.add(end.AddDate(0, 0, 1)),
	}
	query := fmt.Sprintf(`
		SELECT to_char(DATE(messages.created_at), 'YYYY-MM-DD'), count(*)
		FROM messages WHERE %s
		GROUP BY DATE(messages.created_at)`,
		strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("get message heatmaps", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	counts := make(map[string]int64)
	for rows.Next() {
		var date string
		var count int64
		if scanErr := rows.Scan(&date, &count); scanErr != nil {
			return nil, mapDBError("scan message heatmap point", ctx, scanErr)
		}
		counts[date] = count
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate message heatmap points", ctx, err)
	}
	dates := heatmapDates(start, end)
	points := make([]HeatmapPoint, 0, len(dates))
	for _, date := range dates {
		count := counts[date]
		points = append(points, HeatmapPoint{Date: date, Count: count, Level: core.HeatmapLevel(count)})
	}
	return points, nil
}

// GetTokenHeatmaps returns the last year's daily assistant token sums scaled
// relative to the busiest day (baseline MessageModel.getTokenHeatmaps).
func (s *MessageStore) GetTokenHeatmaps(ctx context.Context) ([]HeatmapPoint, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get token heatmaps", ctx); err != nil {
		return nil, err
	}
	start, end := s.heatmapRange()
	b := &queryBuilder{}
	conditions := []string{
		s.messageOwnershipSQL(b),
		b.notShareVisitorMessageSQL(),
		"messages.role = 'assistant'",
		"coalesce(messages.metadata ->> 'copied', '') <> 'true'",
		"messages.created_at >= " + b.add(start),
		"messages.created_at < " + b.add(end.AddDate(0, 0, 1)),
	}
	query := fmt.Sprintf(`
		SELECT to_char(DATE(messages.created_at), 'YYYY-MM-DD'),
			coalesce(sum((coalesce(messages.usage, messages.metadata -> 'usage') ->> 'totalTokens')::numeric), 0)::float8
		FROM messages WHERE %s
		GROUP BY DATE(messages.created_at)`,
		strings.Join(conditions, " AND "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("get token heatmaps", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	tokensByDate := make(map[string]int64)
	var maxTokens int64
	for rows.Next() {
		var date string
		var tokens float64
		if scanErr := rows.Scan(&date, &tokens); scanErr != nil {
			return nil, mapDBError("scan token heatmap point", ctx, scanErr)
		}
		value := int64(tokens)
		tokensByDate[date] = value
		if value > maxTokens {
			maxTokens = value
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate token heatmap points", ctx, err)
	}
	dates := heatmapDates(start, end)
	points := make([]HeatmapPoint, 0, len(dates))
	for _, date := range dates {
		tokens := tokensByDate[date]
		points = append(points, HeatmapPoint{
			Date:  date,
			Count: tokens,
			Level: core.TokenHeatmapLevel(tokens, maxTokens),
		})
	}
	return points, nil
}
