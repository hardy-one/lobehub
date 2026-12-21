package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *MessageStore) resolveBackwardCursorWindow(
	ctx context.Context,
	topicID string,
	groupID *string,
	cursor *MessageCursor,
	roundLimit, countBudget int,
) (*MessageCursor, bool, string, []any, error) {
	b := &queryBuilder{}
	conditions := []string{
		s.messageCursorMainlineSQL(b, topicID, groupID),
		"messages.message_group_id IS NULL",
	}
	if cursor != nil {
		conditions = append(conditions, cursorStrictlyBeforeSQL(b, cursor))
	}
	limitExpr := b.add(countBudget + 1)
	query := fmt.Sprintf(`
		SELECT messages.id, messages.role, %s, messages.created_at
		FROM messages WHERE %s
		ORDER BY messages.created_at DESC, messages.id DESC
		LIMIT %s`,
		cursorSteerSQL(), strings.Join(conditions, " AND "), limitExpr,
	)
	rows, err := s.queryCursorRows(ctx, query, b.args...)
	if err != nil {
		return nil, false, "", nil, mapDBError("resolve backward cursor window", ctx, err)
	}
	if len(rows) == 0 {
		return nil, false, "false", nil, nil
	}
	rounds := 0
	boundaryIndex := -1
	for index, row := range rows {
		if row.role == "user" && !row.steer {
			rounds++
			boundaryIndex = index
			if rounds >= roundLimit {
				break
			}
		}
		if index+1 >= countBudget && rounds >= 1 {
			break
		}
	}

	// The newest round is larger than the budget: extend to its start so the
	// page never begins mid-round.
	if boundaryIndex == -1 && len(rows) > countBudget {
		roundBuilder := &queryBuilder{}
		roundConditions := []string{
			s.messageCursorMainlineSQL(roundBuilder, topicID, groupID),
			"messages.message_group_id IS NULL",
			"messages.role = 'user'",
			"NOT (" + cursorSteerSQL() + ")",
		}
		if cursor != nil {
			roundConditions = append(roundConditions, cursorStrictlyBeforeSQL(roundBuilder, cursor))
		}
		roundQuery := fmt.Sprintf(`
			SELECT messages.id, messages.role, %s, messages.created_at
			FROM messages WHERE %s
			ORDER BY messages.created_at DESC, messages.id DESC LIMIT 1`,
			cursorSteerSQL(), strings.Join(roundConditions, " AND "),
		)
		roundRows, roundErr := s.queryCursorRows(ctx, roundQuery, roundBuilder.args...)
		if roundErr != nil {
			return nil, false, "", nil, mapDBError("resolve backward round start", ctx, roundErr)
		}
		if len(roundRows) > 0 {
			lower := &MessageCursor{CreatedAt: roundRows[0].createdAt, ID: roundRows[0].id}
			olderBuilder := &queryBuilder{}
			olderConditions := []string{
				s.messageCursorMainlineSQL(olderBuilder, topicID, groupID),
				"messages.message_group_id IS NULL",
				cursorStrictlyBeforeSQL(olderBuilder, lower),
			}
			olderQuery := fmt.Sprintf(`SELECT 1 FROM messages WHERE %s LIMIT 1`,
				strings.Join(olderConditions, " AND "))
			var hit int
			olderErr := s.db.QueryRowContext(ctx, olderQuery, olderBuilder.args...).Scan(&hit)
			if olderErr != nil && olderErr != sql.ErrNoRows {
				return nil, false, "", nil, mapDBError("check older cursor rows", ctx, olderErr)
			}
			hasMore := olderErr == nil
			where, args := s.buildCursorPageWhere(topicID, groupID, cursor, lower, nil, false)
			var next *MessageCursor
			if hasMore {
				next = lower
			}
			return next, hasMore, where, args, nil
		}
	}
	if boundaryIndex == -1 {
		boundaryIndex = len(rows) - 1
	}
	boundary := rows[boundaryIndex]
	lower := &MessageCursor{CreatedAt: boundary.createdAt, ID: boundary.id}
	hasMore := boundaryIndex < len(rows)-1 || len(rows) > countBudget
	where, args := s.buildCursorPageWhere(topicID, groupID, cursor, lower, nil, false)
	var next *MessageCursor
	if hasMore {
		next = lower
	}
	return next, hasMore, where, args, nil
}
