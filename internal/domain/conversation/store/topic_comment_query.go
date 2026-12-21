package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ListThreads returns root comment threads for a visible live topic in caller
// workspace scope, newest-first by (created_at DESC, id DESC), with an opaque
// deletion-stable keyset cursor and live reply counts per root. Tombstoned
// roots remain listed while their structural replies still exist.
func (s *TopicCommentStore) ListThreads(
	ctx context.Context,
	params ListTopicCommentThreadsParams,
	opts TopicCommentReadOptions,
) (TopicCommentThreadPage, error) {
	if err := s.ready("list topic comment threads"); err != nil {
		return TopicCommentThreadPage{}, err
	}
	if err := contextError("list topic comment threads", ctx); err != nil {
		return TopicCommentThreadPage{}, err
	}
	topicID := strings.TrimSpace(params.TopicID)
	if topicID == "" {
		return TopicCommentThreadPage{}, topicNotFoundStoreError("list topic comment threads")
	}
	limit := params.Limit
	if limit < 0 {
		return TopicCommentThreadPage{}, invalidInputError("list topic comment threads", "limit must be non-negative")
	}
	if limit == 0 {
		limit = DefaultTopicCommentThreadLimit
	}
	visible, err := s.visibleTopic(ctx, s.db, "list topic comment threads", topicID)
	if err != nil {
		return TopicCommentThreadPage{}, err
	}
	if !visible {
		return TopicCommentThreadPage{}, topicNotFoundStoreError("list topic comment threads")
	}

	b := &queryBuilder{}
	conditions := []string{
		fmt.Sprintf("topic_comments.topic_id = %s", b.add(topicID)),
		fmt.Sprintf("topic_comments.workspace_id = %s", b.add(s.workspaceID)),
		"topic_comments.parent_comment_id IS NULL",
		s.topicFenceSQL(b),
	}
	if params.MessageID != nil {
		conditions = append(conditions,
			fmt.Sprintf("topic_comments.message_id = %s", b.add(*params.MessageID)))
	}
	if condition := s.moderatedReadConditionSQL(b, opts.IncludeAllModerated); condition != "" {
		conditions = append(conditions, condition)
	}
	if cursor, ok := decodeTopicCommentCursor(params.Cursor); ok {
		cursorTimeExpr := b.add(cursor.CreatedAt)
		cursorIDExpr := b.add(cursor.ID)
		conditions = append(conditions, fmt.Sprintf(
			`(topic_comments.created_at < %s OR (topic_comments.created_at = %s AND topic_comments.id < %s))`,
			cursorTimeExpr, cursorTimeExpr, cursorIDExpr,
		))
	}
	limitExpr := b.add(limit + 1)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM topic_comments
		WHERE %s
		ORDER BY topic_comments.created_at DESC, topic_comments.id DESC
		LIMIT %s`,
		topicCommentColumns, strings.Join(conditions, " AND "), limitExpr,
	), b.args...)
	if err != nil {
		return TopicCommentThreadPage{}, mapDBError("list topic comment threads", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	var records []*TopicCommentRecord
	for rows.Next() {
		rec, scanErr := scanTopicComment(rows)
		if scanErr != nil {
			return TopicCommentThreadPage{}, mapDBError("scan topic comment threads", ctx, scanErr)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return TopicCommentThreadPage{}, mapDBError("iterate topic comment threads", ctx, err)
	}

	hasMore := len(records) > limit
	if hasMore {
		records = records[:limit]
	}
	nextCursor := ""
	if hasMore && len(records) > 0 {
		last := records[len(records)-1]
		nextCursor = encodeTopicCommentCursor(last.CreatedAt, last.ID)
	}

	replyCounts := make(map[string]int64)
	if len(records) > 0 {
		rootIDs := make([]string, len(records))
		for i, rec := range records {
			rootIDs[i] = rec.ID
		}
		countBuilder := &queryBuilder{}
		wsExpr := countBuilder.add(s.workspaceID)
		idsExpr := countBuilder.add(rootIDs)
		countRows, countErr := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT parent_comment_id, count(*) FROM topic_comments
			WHERE workspace_id = %s
				AND parent_comment_id = ANY(%s::text[])
				AND deleted_at IS NULL
				AND moderated_at IS NULL
			GROUP BY parent_comment_id`, wsExpr, idsExpr), countBuilder.args...)
		if countErr != nil {
			return TopicCommentThreadPage{}, mapDBError("count topic comment replies", ctx, countErr)
		}
		for countRows.Next() {
			var (
				parentID sql.NullString
				total    int64
			)
			if scanErr := countRows.Scan(&parentID, &total); scanErr != nil {
				_ = countRows.Close()
				return TopicCommentThreadPage{}, mapDBError("scan topic comment reply counts", ctx, scanErr)
			}
			if parentID.Valid {
				replyCounts[parentID.String] = total
			}
		}
		if err := countRows.Err(); err != nil {
			_ = countRows.Close()
			return TopicCommentThreadPage{}, mapDBError("iterate topic comment reply counts", ctx, err)
		}
		_ = countRows.Close()
	}

	items := make([]TopicCommentThread, len(records))
	for i, rec := range records {
		items[i] = TopicCommentThread{Root: rec, ReplyCount: replyCounts[rec.ID]}
	}
	return TopicCommentThreadPage{Items: items, NextCursor: nextCursor}, nil
}

// ListReplies returns replies for one root comment ordered oldest-first by
// (created_at ASC, id ASC) with keyset pagination. Total is the canonical
// live-reply count and is returned only on the first cursor page.
func (s *TopicCommentStore) ListReplies(
	ctx context.Context,
	params ListTopicCommentRepliesParams,
	opts TopicCommentReadOptions,
) (TopicCommentReplyPage, error) {
	if err := s.ready("list topic comment replies"); err != nil {
		return TopicCommentReplyPage{}, err
	}
	if err := contextError("list topic comment replies", ctx); err != nil {
		return TopicCommentReplyPage{}, err
	}
	rootID := strings.TrimSpace(params.RootCommentID)
	if rootID == "" {
		return TopicCommentReplyPage{}, invalidInputError("list topic comment replies", "root comment id is required")
	}
	limit := params.Limit
	if limit < 0 {
		return TopicCommentReplyPage{}, invalidInputError("list topic comment replies", "limit must be non-negative")
	}
	if limit == 0 {
		limit = DefaultTopicCommentReplyLimit
	}

	rootBuilder := &queryBuilder{}
	rootConditions := []string{
		fmt.Sprintf("topic_comments.id = %s", rootBuilder.add(rootID)),
		fmt.Sprintf("topic_comments.workspace_id = %s", rootBuilder.add(s.workspaceID)),
		s.topicFenceSQL(rootBuilder),
	}
	if condition := s.moderatedReadConditionSQL(rootBuilder, opts.IncludeAllModerated); condition != "" {
		rootConditions = append(rootConditions, condition)
	}
	var rootFound int
	err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT 1 FROM topic_comments WHERE %s LIMIT 1`,
		strings.Join(rootConditions, " AND "),
	), rootBuilder.args...).Scan(&rootFound)
	if errors.Is(err, sql.ErrNoRows) {
		return TopicCommentReplyPage{}, referenceError("list topic comment replies", "root comment not found")
	}
	if err != nil {
		return TopicCommentReplyPage{}, mapDBError("list topic comment replies check root", ctx, err)
	}

	cursor, hasCursor := decodeTopicCommentCursor(params.Cursor)
	b := &queryBuilder{}
	conditions := []string{
		fmt.Sprintf("topic_comments.parent_comment_id = %s", b.add(rootID)),
		fmt.Sprintf("topic_comments.workspace_id = %s", b.add(s.workspaceID)),
		s.topicFenceSQL(b),
	}
	if condition := s.moderatedReadConditionSQL(b, opts.IncludeAllModerated); condition != "" {
		conditions = append(conditions, condition)
	}
	if hasCursor {
		cursorTimeExpr := b.add(cursor.CreatedAt)
		cursorIDExpr := b.add(cursor.ID)
		conditions = append(conditions, fmt.Sprintf(
			`(topic_comments.created_at > %s OR (topic_comments.created_at = %s AND topic_comments.id > %s))`,
			cursorTimeExpr, cursorTimeExpr, cursorIDExpr,
		))
	}
	limitExpr := b.add(limit + 1)

	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM topic_comments
		WHERE %s
		ORDER BY topic_comments.created_at ASC, topic_comments.id ASC
		LIMIT %s`,
		topicCommentColumns, strings.Join(conditions, " AND "), limitExpr,
	), b.args...)
	if err != nil {
		return TopicCommentReplyPage{}, mapDBError("list topic comment replies", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	var records []*TopicCommentRecord
	for rows.Next() {
		rec, scanErr := scanTopicComment(rows)
		if scanErr != nil {
			return TopicCommentReplyPage{}, mapDBError("scan topic comment replies", ctx, scanErr)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return TopicCommentReplyPage{}, mapDBError("iterate topic comment replies", ctx, err)
	}

	hasMore := len(records) > limit
	if hasMore {
		records = records[:limit]
	}
	nextCursor := ""
	if hasMore && len(records) > 0 {
		last := records[len(records)-1]
		nextCursor = encodeTopicCommentCursor(last.CreatedAt, last.ID)
	}

	var total *int64
	if !hasCursor {
		totalBuilder := &queryBuilder{}
		totalConditions := []string{
			fmt.Sprintf("topic_comments.parent_comment_id = %s", totalBuilder.add(rootID)),
			fmt.Sprintf("topic_comments.workspace_id = %s", totalBuilder.add(s.workspaceID)),
			"topic_comments.deleted_at IS NULL",
			"topic_comments.moderated_at IS NULL",
			s.topicFenceSQL(totalBuilder),
		}
		var count int64
		if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT count(*) FROM topic_comments WHERE %s`,
			strings.Join(totalConditions, " AND "),
		), totalBuilder.args...).Scan(&count); err != nil {
			return TopicCommentReplyPage{}, mapDBError("count topic comment replies", ctx, err)
		}
		total = &count
	}

	return TopicCommentReplyPage{Items: records, NextCursor: nextCursor, Total: total}, nil
}

// Summary returns live comment totals and per-message live thread counts for a
// visible live topic in caller workspace scope, mirroring
// TopicCommentModel.summary: tombstones are excluded except anchored root
// tombstones kept alive by live replies, so each message count is a thread
// count.
func (s *TopicCommentStore) Summary(ctx context.Context, topicID string) (TopicCommentSummary, error) {
	if err := s.ready("topic comment summary"); err != nil {
		return TopicCommentSummary{}, err
	}
	if err := contextError("topic comment summary", ctx); err != nil {
		return TopicCommentSummary{}, err
	}
	topicID = strings.TrimSpace(topicID)
	if topicID == "" {
		return TopicCommentSummary{}, topicNotFoundStoreError("topic comment summary")
	}
	visible, err := s.visibleTopic(ctx, s.db, "topic comment summary", topicID)
	if err != nil {
		return TopicCommentSummary{}, err
	}
	if !visible {
		return TopicCommentSummary{}, topicNotFoundStoreError("topic comment summary")
	}

	totalBuilder := &queryBuilder{}
	totalConditions := []string{
		fmt.Sprintf("topic_comments.topic_id = %s", totalBuilder.add(topicID)),
		fmt.Sprintf("topic_comments.workspace_id = %s", totalBuilder.add(s.workspaceID)),
		"topic_comments.deleted_at IS NULL",
		"topic_comments.moderated_at IS NULL",
		s.topicFenceSQL(totalBuilder),
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT count(*) FROM topic_comments WHERE %s`,
		strings.Join(totalConditions, " AND "),
	), totalBuilder.args...).Scan(&total); err != nil {
		return TopicCommentSummary{}, mapDBError("count topic comments", ctx, err)
	}

	byMessageBuilder := &queryBuilder{}
	byMessageConditions := []string{
		fmt.Sprintf("topic_comments.topic_id = %s", byMessageBuilder.add(topicID)),
		fmt.Sprintf("topic_comments.workspace_id = %s", byMessageBuilder.add(s.workspaceID)),
		"topic_comments.message_id IS NOT NULL",
		s.topicFenceSQL(byMessageBuilder),
		`((topic_comments.deleted_at IS NULL AND topic_comments.moderated_at IS NULL) OR EXISTS (
			SELECT 1 FROM topic_comments AS live_reply
			WHERE live_reply.parent_comment_id = topic_comments.id
				AND live_reply.deleted_at IS NULL
				AND live_reply.moderated_at IS NULL
		))`,
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT topic_comments.message_id, count(*) FROM topic_comments
		WHERE %s
		GROUP BY topic_comments.message_id`,
		strings.Join(byMessageConditions, " AND "),
	), byMessageBuilder.args...)
	if err != nil {
		return TopicCommentSummary{}, mapDBError("summarize topic comments by message", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	countByMessage := make(map[string]int64)
	for rows.Next() {
		var (
			messageID sql.NullString
			count     int64
		)
		if scanErr := rows.Scan(&messageID, &count); scanErr != nil {
			return TopicCommentSummary{}, mapDBError("scan topic comment summary", ctx, scanErr)
		}
		if messageID.Valid {
			countByMessage[messageID.String] = count
		}
	}
	if err := rows.Err(); err != nil {
		return TopicCommentSummary{}, mapDBError("iterate topic comment summary", ctx, err)
	}
	return TopicCommentSummary{Total: total, CountByMessage: countByMessage}, nil
}
