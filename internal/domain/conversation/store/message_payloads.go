package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// FindReasonings returns stored reasoning objects for visible messages among
// ids (baseline MessageModel.findReasoningByIds).
func (s *MessageStore) FindReasonings(ctx context.Context, ids []string) (map[string]any, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find message reasonings", ctx); err != nil {
		return nil, err
	}
	result := make(map[string]any)
	unique := dedupeNonEmptyStrings(ids)
	if len(unique) == 0 {
		return result, nil
	}
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, unique)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(
		`SELECT messages.id, messages.reasoning FROM messages
		WHERE messages.id IN (%s) AND %s AND messages.reasoning IS NOT NULL`,
		placeholders, scope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find message reasonings", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id        string
			reasoning []byte
		)
		if scanErr := rows.Scan(&id, &reasoning); scanErr != nil {
			return nil, mapDBError("scan message reasoning", ctx, scanErr)
		}
		decoded, decodeErr := decodeJSONValue(reasoning)
		if decodeErr != nil {
			return nil, mapDBError("decode message reasoning", ctx, decodeErr)
		}
		if decoded != nil {
			result[id] = decoded
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate message reasonings", ctx, err)
	}
	return result, nil
}

// ToolResultPayload mirrors the raw tool payload returned by
// message.getToolResultPayload / getToolResultPayloads.
type ToolResultPayload struct {
	ID          string
	Content     string
	PluginState any
}

// GetToolResultPayloads returns content + plugin state for visible messages
// among messageIDs (baseline MessageService.getToolResultPayloads).
func (s *MessageStore) GetToolResultPayloads(
	ctx context.Context,
	messageIDs []string,
) ([]ToolResultPayload, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get tool result payloads", ctx); err != nil {
		return nil, err
	}
	unique := dedupeNonEmptyStrings(messageIDs)
	if len(unique) == 0 {
		return []ToolResultPayload{}, nil
	}
	b := &queryBuilder{}
	placeholders := addStringPlaceholders(b, unique)
	scope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT messages.id, coalesce(messages.content, ''), message_plugins.state
		FROM messages
		LEFT JOIN message_plugins ON message_plugins.id = messages.id AND %s
		WHERE messages.id IN (%s) AND %s`,
		pluginScope, placeholders, scope,
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("get tool result payloads", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	found := make(map[string]ToolResultPayload, len(unique))
	for rows.Next() {
		var (
			item     ToolResultPayload
			stateRaw []byte
		)
		if scanErr := rows.Scan(&item.ID, &item.Content, &stateRaw); scanErr != nil {
			return nil, mapDBError("scan tool result payload", ctx, scanErr)
		}
		state, decodeErr := decodeJSONValue(stateRaw)
		if decodeErr != nil {
			return nil, mapDBError("decode tool result plugin state", ctx, decodeErr)
		}
		item.PluginState = state
		found[item.ID] = item
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate tool result payloads", ctx, err)
	}
	items := make([]ToolResultPayload, 0, len(found))
	for _, id := range unique {
		if item, ok := found[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// InterventionStatusEntry is one message's intervention status in the snapshot.
type InterventionStatusEntry struct {
	ID     string
	Status *string
}

// GetInterventionSnapshot computes the topic revision and per-card status
// (baseline MessageModel.getInterventionSnapshot).
func (s *MessageStore) GetInterventionSnapshot(
	ctx context.Context,
	topicID string,
	messageIDs []string,
) (string, []InterventionStatusEntry, error) {
	if s == nil || s.db == nil {
		return "", nil, ErrNilDB
	}
	if err := contextError("get intervention snapshot", ctx); err != nil {
		return "", nil, err
	}
	ids := dedupeNonEmptyStrings(messageIDs)
	statuses := make(map[string]*string, len(ids))
	hashes := make(map[string]string, len(ids))
	if len(ids) > 0 {
		b := &queryBuilder{}
		placeholders := addStringPlaceholders(b, ids)
		topicExpr := b.add(topicID)
		scope := s.messageOwnershipSQL(b)
		pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
		notVisitor := b.notShareVisitorMessageSQL()
		query := fmt.Sprintf(`
			SELECT message_plugins.id, md5(coalesce(message_plugins.arguments, '')),
				message_plugins.intervention ->> 'status'
			FROM message_plugins
			JOIN messages ON messages.id = message_plugins.id
			WHERE message_plugins.id IN (%s) AND messages.topic_id = %s
				AND %s AND %s AND %s`,
			placeholders, topicExpr, scope, pluginScope, notVisitor,
		)
		rows, err := s.db.QueryContext(ctx, query, b.args...)
		if err != nil {
			return "", nil, mapDBError("get intervention snapshot cards", ctx, err)
		}
		for rows.Next() {
			var (
				id      string
				argsMD5 string
				status  sql.NullString
			)
			if scanErr := rows.Scan(&id, &argsMD5, &status); scanErr != nil {
				_ = rows.Close()
				return "", nil, mapDBError("scan intervention card", ctx, scanErr)
			}
			hashes[id] = argsMD5
			statuses[id] = nullableString(status)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return "", nil, mapDBError("iterate intervention cards", ctx, err)
		}
		_ = rows.Close()
	}
	topicBuilder := &queryBuilder{}
	topicExpr := topicBuilder.add(topicID)
	scope := s.messageOwnershipSQL(topicBuilder)
	topicQuery := fmt.Sprintf(`
		SELECT count(*)::int, max(messages.updated_at)::text
		FROM messages WHERE messages.topic_id = %s AND %s`,
		topicExpr, scope,
	)
	var (
		count     int64
		updatedAt sql.NullString
	)
	if err := s.db.QueryRowContext(ctx, topicQuery, topicBuilder.args...).Scan(&count, &updatedAt); err != nil {
		return "", nil, mapDBError("get intervention topic revision", ctx, err)
	}
	hashParts := make([]string, len(ids))
	entries := make([]InterventionStatusEntry, len(ids))
	for index, id := range ids {
		hash, ok := hashes[id]
		if !ok {
			hash = "-"
		}
		hashParts[index] = hash
		entries[index] = InterventionStatusEntry{ID: id, Status: statuses[id]}
	}
	revision := fmt.Sprintf("%d|%s|%s", count, updatedAt.String, strings.Join(hashParts, ","))
	return revision, entries, nil
}

// GetMessageOrigin returns the visible live message row for origin resolution.
func (s *MessageStore) GetMessageOrigin(ctx context.Context, id string) (*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("get message origin", ctx); err != nil {
		return nil, err
	}
	return s.FindByID(ctx, id)
}
