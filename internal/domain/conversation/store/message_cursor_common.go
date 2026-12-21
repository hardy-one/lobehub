package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	defaultCursorRoundLimit = 10
	defaultCursorBudget     = 2000
)

// MessageCursorPageParams configures GetMessagesByCursor.
type MessageCursorPageParams struct {
	TopicID     string
	GroupID     *string
	Direction   string
	Cursor      *MessageCursor
	RoundLimit  int
	CountBudget int
}

// MessageCursorPageResult is one round-aligned mainline page.
type MessageCursorPageResult struct {
	Messages   []*MessageRecord
	HasMore    bool
	NextCursor *MessageCursor
	Direction  string
}

type cursorWindowRow struct {
	id        string
	role      string
	steer     bool
	createdAt time.Time
}

func (s *MessageStore) messageCursorMainlineSQL(b *queryBuilder, topicID string, groupID *string) string {
	conditions := []string{
		s.messageOwnershipSQL(b),
		"messages.topic_id = " + b.add(topicID),
		"messages.thread_id IS NULL",
		messageMatchSQL("messages.group_id", b, normalizeMessageRef(groupID)),
	}
	return strings.Join(conditions, " AND ")
}

func cursorStrictlyBeforeSQL(b *queryBuilder, cursor *MessageCursor) string {
	createdExpr := b.add(cursor.CreatedAt)
	idExpr := b.add(cursor.ID)
	return fmt.Sprintf(
		"(messages.created_at < %s OR (messages.created_at = %s AND messages.id < %s))",
		createdExpr, createdExpr, idExpr,
	)
}

func cursorStrictlyAfterSQL(b *queryBuilder, cursor *MessageCursor) string {
	createdExpr := b.add(cursor.CreatedAt)
	idExpr := b.add(cursor.ID)
	return fmt.Sprintf(
		"(messages.created_at > %s OR (messages.created_at = %s AND messages.id > %s))",
		createdExpr, createdExpr, idExpr,
	)
}

func cursorAtOrAfterSQL(b *queryBuilder, bound *MessageCursor) string {
	createdExpr := b.add(bound.CreatedAt)
	idExpr := b.add(bound.ID)
	return fmt.Sprintf(
		"(messages.created_at > %s OR (messages.created_at = %s AND messages.id >= %s))",
		createdExpr, createdExpr, idExpr,
	)
}

func cursorSteerSQL() string {
	return `CASE WHEN jsonb_typeof(messages.metadata -> 'steer') = 'boolean'
		THEN (messages.metadata ->> 'steer')::boolean ELSE false END`
}

func (s *MessageStore) queryCursorRows(ctx context.Context, query string, args ...any) ([]cursorWindowRow, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]cursorWindowRow, 0)
	for rows.Next() {
		var row cursorWindowRow
		if scanErr := rows.Scan(&row.id, &row.role, &row.steer, &row.createdAt); scanErr != nil {
			return nil, scanErr
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *MessageStore) buildCursorPageWhere(
	topicID string,
	groupID *string,
	cursor *MessageCursor,
	lowerBound *MessageCursor,
	upperBound *MessageCursor,
	forward bool,
) (string, []any) {
	b := &queryBuilder{}
	conditions := []string{
		s.messageCursorMainlineSQL(b, topicID, groupID),
		"messages.message_group_id IS NULL",
	}
	if lowerBound != nil {
		conditions = append(conditions, cursorAtOrAfterSQL(b, lowerBound))
	}
	if forward {
		if cursor != nil {
			conditions = append(conditions, cursorStrictlyAfterSQL(b, cursor))
		}
		if upperBound != nil {
			conditions = append(conditions, cursorStrictlyBeforeSQL(b, upperBound))
		}
	} else if cursor != nil {
		conditions = append(conditions, cursorStrictlyBeforeSQL(b, cursor))
	}
	return strings.Join(conditions, " AND "), b.args
}
