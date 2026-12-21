package store

import (
	"context"
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func enqueueAgentFtsItemsTx(ctx context.Context, tx *sql.Tx, items []ftsoutbox.Item) error {
	if len(items) == 0 {
		return nil
	}
	if err := ftsoutbox.EnqueueItemsTx(ctx, tx, items); err != nil {
		return mapDBError("enqueue fts sync outbox", ctx, err)
	}
	return nil
}

func queryAgentMessageFtsSnapshotsTx(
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
			id string
			role, content, summary, agentID, groupID, sessionID, threadID, topicID,
			userID, workspaceID sql.NullString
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

func queryAgentTopicFtsSnapshotsTx(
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
			id string
			agentID, content, description, groupID, sessionID, status, title,
			userID, workspaceID sql.NullString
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

func agentMessageFtsRowsByIDTx(
	ctx context.Context,
	tx dbTX,
	query string,
	args ...any,
) (map[string]ftsoutbox.MessageSnapshot, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError("query message fts rows", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]ftsoutbox.MessageSnapshot)
	for rows.Next() {
		var (
			id                     string
			role, content, summary sql.NullString
		)
		if scanErr := rows.Scan(&id, &role, &content, &summary); scanErr != nil {
			return nil, mapDBError("scan message fts row", ctx, scanErr)
		}
		result[id] = ftsoutbox.MessageSnapshot{
			Role:    role.String,
			Content: nullableString(content),
			Summary: nullableString(summary),
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate message fts rows", ctx, err)
	}
	return result, nil
}

func workspacePtr(workspace string) *string {
	if workspace == "" {
		return nil
	}
	copied := workspace
	return &copied
}

func anyWorkspacePtr(workspace any) *string {
	if workspace == nil {
		return nil
	}
	value, ok := workspace.(string)
	if !ok || value == "" {
		return nil
	}
	copied := value
	return &copied
}

func cascadeFtsItems(result ftsoutbox.CascadeResult) []ftsoutbox.Item {
	items := make([]ftsoutbox.Item, 0, len(result.TopicIDs)+len(result.MessageIDs))
	for _, id := range result.TopicIDs {
		items = append(items, ftsoutbox.Item{
			Entity:   ftsoutbox.EntityTopics,
			ID:       id,
			Priority: queue.OutboxPriorityDestructive,
		})
	}
	for _, id := range result.MessageIDs {
		items = append(items, ftsoutbox.Item{
			Entity:   ftsoutbox.EntityMessages,
			ID:       id,
			Priority: queue.OutboxPriorityDestructive,
		})
	}
	return items
}
