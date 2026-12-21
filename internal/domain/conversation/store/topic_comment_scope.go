package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// topicFenceSQL is the live, visible parent-topic fence applied to every
// topic_comments query. Comments are workspace-only; the parent topic must
// still be live, workspace-visible and non-visitor in caller scope.
func (s *TopicCommentStore) topicFenceSQL(b *queryBuilder) string {
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, false)
	return fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = topic_comments.topic_id AND %s)",
		scope,
	)
}

// moderatedReadConditionSQL mirrors TopicCommentModel.moderatedReadCondition:
// an unmoderated row is visible; a moderated row is visible to its author or,
// when it is a live-reply root tombstone, to everyone opening the thread.
func (s *TopicCommentStore) moderatedReadConditionSQL(b *queryBuilder, includeAll bool) string {
	if includeAll {
		return ""
	}
	authorExpr := b.add(s.userID)
	return fmt.Sprintf(`(topic_comments.moderated_at IS NULL
		OR topic_comments.author_user_id = %s
		OR (topic_comments.parent_comment_id IS NULL AND EXISTS (
			SELECT 1 FROM topic_comments AS moderated_children
			WHERE moderated_children.parent_comment_id = topic_comments.id
				AND moderated_children.deleted_at IS NULL
				AND moderated_children.moderated_at IS NULL
		)))`, authorExpr)
}

func (s *TopicCommentStore) visibleTopic(ctx context.Context, q dbTX, op, topicID string) (bool, error) {
	b := &queryBuilder{}
	topicExpr := b.add(topicID)
	scope := b.topicOwnershipSQL(s.userID, s.workspaceID, false)
	query := fmt.Sprintf(`SELECT 1 FROM topics WHERE topics.id = %s AND %s LIMIT 1`, topicExpr, scope)
	var found int
	err := q.QueryRowContext(ctx, query, b.args...).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check topic visibility", ctx, err)
	}
	return true, nil
}

// filterMentionedUserIDs keeps distinct, non-self active workspace members in
// input order, mirroring validateMentionedUserIds in the baseline router.
func (s *TopicCommentStore) filterMentionedUserIDs(
	ctx context.Context,
	q dbTX,
	op string,
	candidates []string,
) ([]string, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(candidates))
	trimmed := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		id := strings.TrimSpace(candidate)
		if id == "" || id == s.userID {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		trimmed = append(trimmed, id)
	}
	if len(trimmed) == 0 {
		return nil, nil
	}
	b := &queryBuilder{}
	wsExpr := b.add(s.workspaceID)
	idsExpr := b.add(trimmed)
	query := fmt.Sprintf(`
		SELECT user_id FROM workspace_members
		WHERE workspace_id = %s AND deleted_at IS NULL AND user_id = ANY(%s::text[])`,
		wsExpr, idsExpr,
	)
	rows, err := q.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op+" validate mention targets", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	active := make(map[string]struct{}, len(trimmed))
	for rows.Next() {
		var userID string
		if scanErr := rows.Scan(&userID); scanErr != nil {
			return nil, mapDBError(op+" scan mention targets", ctx, scanErr)
		}
		active[userID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate mention targets", ctx, err)
	}
	validated := make([]string, 0, len(trimmed))
	for _, id := range trimmed {
		if _, ok := active[id]; ok {
			validated = append(validated, id)
		}
	}
	return validated, nil
}
