package store

import (
	"context"
	"fmt"
	"strings"
)

func (s *MessageStore) resolveForwardCursorWindow(
	ctx context.Context,
	topicID string,
	groupID *string,
	cursor *MessageCursor,
	roundLimit, countBudget int,
) (*MessageCursor, string, []any, error) {
	b := &queryBuilder{}
	conditions := []string{
		s.messageCursorMainlineSQL(b, topicID, groupID),
		"messages.message_group_id IS NULL",
	}
	if cursor != nil {
		conditions = append(conditions, cursorStrictlyAfterSQL(b, cursor))
	}
	limitExpr := b.add(countBudget + 1)
	query := fmt.Sprintf(`
		SELECT messages.id, messages.role, %s, messages.created_at
		FROM messages WHERE %s
		ORDER BY messages.created_at ASC, messages.id ASC
		LIMIT %s`,
		cursorSteerSQL(), strings.Join(conditions, " AND "), limitExpr,
	)
	rows, err := s.queryCursorRows(ctx, query, b.args...)
	if err != nil {
		return nil, "", nil, mapDBError("resolve forward cursor window", ctx, err)
	}
	if len(rows) == 0 {
		return nil, "false", nil, nil
	}
	rounds := 0
	lastBoundary := -1
	end := len(rows)
	for index, row := range rows {
		if index == 0 || row.role == "user" {
			rounds++
			if rounds > roundLimit {
				end = index
				break
			}
			if index > 0 {
				lastBoundary = index
			}
		}
		if index+1 >= countBudget {
			if lastBoundary > 0 {
				end = lastBoundary
			} else {
				end = index + 1
			}
			break
		}
	}
	if end <= 0 {
		end = 1
	}
	last := &MessageCursor{CreatedAt: rows[end-1].createdAt, ID: rows[end-1].id}
	var upperBound *MessageCursor
	if end < len(rows) {
		upperBound = &MessageCursor{CreatedAt: rows[end].createdAt, ID: rows[end].id}
	}
	hasMore := upperBound != nil
	where, args := s.buildCursorPageWhere(topicID, groupID, cursor, nil, upperBound, true)
	var next *MessageCursor
	if hasMore {
		next = last
	}
	return next, where, args, nil
}
