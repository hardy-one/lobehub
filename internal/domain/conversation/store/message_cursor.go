package store

import (
	"context"
	"fmt"
	"strings"
)

// GetMessagesByCursor mirrors MessageModel.queryTopicMessagesByCursor with
// round-boundary pagination over a topic's mainline.
func (s *MessageStore) GetMessagesByCursor(
	ctx context.Context,
	params MessageCursorPageParams,
) (MessageCursorPageResult, error) {
	if s == nil || s.db == nil {
		return MessageCursorPageResult{}, ErrNilDB
	}
	if err := contextError("get messages by cursor", ctx); err != nil {
		return MessageCursorPageResult{}, err
	}
	topicID := strings.TrimSpace(params.TopicID)
	if topicID == "" {
		return MessageCursorPageResult{}, invalidInputError("get messages by cursor", "topic id is required")
	}
	direction := params.Direction
	if direction == "" {
		direction = "backward"
	}
	if direction != "backward" && direction != "forward" {
		return MessageCursorPageResult{}, invalidInputError("get messages by cursor", "direction must be backward or forward")
	}
	roundLimit := params.RoundLimit
	if roundLimit == 0 {
		roundLimit = defaultCursorRoundLimit
	}
	if roundLimit < 0 {
		return MessageCursorPageResult{}, invalidInputError("get messages by cursor", "round_limit must be positive")
	}
	countBudget := params.CountBudget
	if countBudget == 0 {
		countBudget = defaultCursorBudget
	}
	if countBudget < 0 {
		return MessageCursorPageResult{}, invalidInputError("get messages by cursor", "count_budget must be positive")
	}

	var (
		nextCursor *MessageCursor
		where      string
		args       []any
		hasMore    bool
		err        error
	)
	if direction == "forward" {
		nextCursor, where, args, err = s.resolveForwardCursorWindow(
			ctx, topicID, params.GroupID, params.Cursor, roundLimit, countBudget,
		)
		if err != nil {
			return MessageCursorPageResult{}, err
		}
		hasMore = nextCursor != nil
	} else {
		nextCursor, hasMore, where, args, err = s.resolveBackwardCursorWindow(
			ctx, topicID, params.GroupID, params.Cursor, roundLimit, countBudget,
		)
		if err != nil {
			return MessageCursorPageResult{}, err
		}
	}
	if where == "false" {
		return MessageCursorPageResult{
			Messages:   []*MessageRecord{},
			HasMore:    hasMore,
			NextCursor: nextCursor,
			Direction:  direction,
		}, nil
	}
	query := fmt.Sprintf(
		`SELECT %s FROM messages WHERE %s ORDER BY messages.created_at ASC, messages.id ASC`,
		messageColumns, where,
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return MessageCursorPageResult{}, mapDBError("get messages by cursor", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return MessageCursorPageResult{}, mapDBError("scan cursor message", ctx, err)
	}
	return MessageCursorPageResult{
		Messages:   records,
		HasMore:    hasMore,
		NextCursor: nextCursor,
		Direction:  direction,
	}, nil
}
