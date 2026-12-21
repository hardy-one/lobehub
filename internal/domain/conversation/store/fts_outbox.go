package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func snapshotFromMessageRecord(rec *MessageRecord) ftsoutbox.MessageSnapshot {
	if rec == nil {
		return ftsoutbox.MessageSnapshot{}
	}
	return ftsoutbox.MessageSnapshot{
		Role:        rec.Role,
		Content:     rec.Content,
		Summary:     rec.Summary,
		AgentID:     rec.AgentID,
		GroupID:     rec.GroupID,
		SessionID:   rec.SessionID,
		ThreadID:    rec.ThreadID,
		TopicID:     rec.TopicID,
		UserID:      rec.UserID,
		WorkspaceID: rec.WorkspaceID,
	}
}

func snapshotFromTopicRecord(rec *TopicRecord) ftsoutbox.TopicSnapshot {
	if rec == nil {
		return ftsoutbox.TopicSnapshot{}
	}
	return ftsoutbox.TopicSnapshot{
		AgentID:     rec.AgentID,
		Content:     rec.Content,
		Description: rec.Description,
		GroupID:     rec.GroupID,
		SessionID:   rec.SessionID,
		Status:      rec.Status,
		Title:       rec.Title,
		UserID:      rec.UserID,
		WorkspaceID: rec.WorkspaceID,
	}
}

func enqueueMessageInsertTx(ctx context.Context, tx *sql.Tx, rec *MessageRecord) error {
	if rec == nil {
		return nil
	}
	item, ok := ftsoutbox.MessageInsertItem(rec.ID, snapshotFromMessageRecord(rec))
	if !ok {
		return nil
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, []ftsoutbox.Item{item}); err != nil {
		return mapDBError("enqueue message fts outbox", ctx, err)
	}
	return nil
}

func enqueueTopicInsertTx(ctx context.Context, tx *sql.Tx, rec *TopicRecord) error {
	if rec == nil {
		return nil
	}
	if err := ftsoutbox.EnqueueIDsTx(
		ctx, tx, ftsoutbox.EntityTopics, []string{rec.ID}, queue.OutboxPriorityDefault,
	); err != nil {
		return mapDBError("enqueue topic fts outbox", ctx, err)
	}
	return nil
}

func enqueueMessageUpdateTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
	old ftsoutbox.MessageSnapshot,
	next ftsoutbox.MessageSnapshot,
) error {
	item, ok := ftsoutbox.MessageUpdateItem(id, old, next)
	if !ok {
		return nil
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, []ftsoutbox.Item{item}); err != nil {
		return mapDBError("enqueue message fts outbox", ctx, err)
	}
	return nil
}

func enqueueTopicUpdateTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
	old ftsoutbox.TopicSnapshot,
	next ftsoutbox.TopicSnapshot,
) error {
	item, ok := ftsoutbox.TopicUpdateItem(id, old, next)
	if !ok {
		return nil
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, []ftsoutbox.Item{item}); err != nil {
		return mapDBError("enqueue topic fts outbox", ctx, err)
	}
	return nil
}

func enqueueMessageIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	ids []string,
	priority int16,
) error {
	if err := ftsoutbox.EnqueueIDsTx(
		ctx, tx, ftsoutbox.EntityMessages, ids, priority,
	); err != nil {
		return mapDBError("enqueue message fts outbox", ctx, err)
	}
	return nil
}

func enqueueTopicIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	ids []string,
	priority int16,
) error {
	if err := ftsoutbox.EnqueueIDsTx(
		ctx, tx, ftsoutbox.EntityTopics, ids, priority,
	); err != nil {
		return mapDBError("enqueue topic fts outbox", ctx, err)
	}
	return nil
}

func (s *MessageStore) loadMessageFtsSnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
) (*ftsoutbox.MessageSnapshot, error) {
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.messageOwnershipSQL(b)
	var (
		role, content, summary, agentID, groupID, sessionID, threadID, topicID,
		userID, workspaceID sql.NullString
	)
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT role, content, summary, agent_id, group_id, session_id, thread_id,
		       topic_id, user_id, workspace_id
		FROM messages
		WHERE messages.id = %s AND %s
		FOR UPDATE`, idExpr, scope), b.args...).Scan(
		&role, &content, &summary, &agentID, &groupID, &sessionID, &threadID,
		&topicID, &userID, &workspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock message fts snapshot", ctx, err)
	}
	snapshot := ftsoutbox.MessageSnapshotFromNulls(
		role, content, summary, agentID, groupID, sessionID, threadID, topicID,
		userID, workspaceID,
	)
	return &snapshot, nil
}

func (s *TopicStore) loadTopicFtsSnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
) (*ftsoutbox.TopicSnapshot, error) {
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.ownershipSQL(b)
	var (
		agentID, content, description, groupID, sessionID, status, title,
		userID, workspaceID sql.NullString
	)
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT agent_id, content, description, group_id, session_id, status, title,
		       user_id, workspace_id
		FROM topics
		WHERE topics.id = %s AND %s
		FOR UPDATE`, idExpr, scope), b.args...).Scan(
		&agentID, &content, &description, &groupID, &sessionID, &status, &title,
		&userID, &workspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("lock topic fts snapshot", ctx, err)
	}
	snapshot := ftsoutbox.TopicSnapshotFromNulls(
		agentID, content, description, groupID, sessionID, status, title,
		userID, workspaceID,
	)
	return &snapshot, nil
}

func copyMessageSnapshot(value ftsoutbox.MessageSnapshot) ftsoutbox.MessageSnapshot {
	return value
}

func copyTopicSnapshot(value ftsoutbox.TopicSnapshot) ftsoutbox.TopicSnapshot {
	return value
}

func queryMessageFtsSnapshotsTx(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	args ...any,
) (map[string]ftsoutbox.MessageSnapshot, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("query message fts snapshots", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]ftsoutbox.MessageSnapshot)
	for rows.Next() {
		var (
			id                                                                                          string
			role, content, summary, agentID, groupID, sessionID, threadID, topicID, userID, workspaceID sql.NullString
		)
		if scanErr := rows.Scan(
			&id, &role, &content, &summary, &agentID, &groupID, &sessionID,
			&threadID, &topicID, &userID, &workspaceID,
		); scanErr != nil {
			return nil, mapDBError("scan message fts snapshot", ctx, scanErr)
		}
		result[id] = ftsoutbox.MessageSnapshotFromNulls(
			role, content, summary, agentID, groupID, sessionID, threadID, topicID,
			userID, workspaceID,
		)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate message fts snapshots", ctx, err)
	}
	return result, nil
}

func queryTopicFtsSnapshotsTx(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	args ...any,
) (map[string]ftsoutbox.TopicSnapshot, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("query topic fts snapshots", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]ftsoutbox.TopicSnapshot)
	for rows.Next() {
		var (
			id                                            string
			agentID, content, description, groupID        sql.NullString
			sessionID, status, title, userID, workspaceID sql.NullString
		)
		if scanErr := rows.Scan(
			&id, &agentID, &content, &description, &groupID, &sessionID, &status,
			&title, &userID, &workspaceID,
		); scanErr != nil {
			return nil, mapDBError("scan topic fts snapshot", ctx, scanErr)
		}
		result[id] = ftsoutbox.TopicSnapshotFromNulls(
			agentID, content, description, groupID, sessionID, status, title,
			userID, workspaceID,
		)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate topic fts snapshots", ctx, err)
	}
	return result, nil
}
