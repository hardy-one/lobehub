package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *TopicStore) loadTopicMessagesTx(
	ctx context.Context,
	tx *sql.Tx,
	topicID string,
) ([]*MessageRecord, []*pluginCopyRow, error) {
	b := &queryBuilder{}
	topicPlaceholder := b.add(topicID)
	scope := (&MessageStore{
		db:                  s.db,
		userID:              s.userID,
		workspaceID:         s.workspaceID,
		includeShareVisitor: s.includeShareVisitor,
		now:                 s.now,
	}).messageOwnershipSQL(b)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM messages WHERE messages.topic_id = %s AND %s
		 ORDER BY messages.created_at ASC, messages.id ASC`,
		messageColumns, topicPlaceholder, scope,
	), b.args...)
	if err != nil {
		return nil, nil, mapDBError("load topic messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	messages := make([]*MessageRecord, 0)
	for rows.Next() {
		rec, scanErr := scanMessage(rows)
		if scanErr != nil {
			return nil, nil, mapDBError("scan topic message", ctx, scanErr)
		}
		messages = append(messages, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, mapDBError("iterate topic messages", ctx, err)
	}

	plugins := make([]*pluginCopyRow, 0)
	if len(messages) > 0 {
		pluginBuilder := &queryBuilder{}
		placeholders := make([]string, len(messages))
		for i, message := range messages {
			placeholders[i] = pluginBuilder.add(message.ID)
		}
		pluginScope := pluginBuilder.pluginScopeSQL(s.userID, s.workspaceID)
		pluginRows, pluginErr := tx.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, tool_call_id, type, api_name, arguments, identifier, state, error,
				user_id, intervention, workspace_id
			FROM message_plugins
			WHERE id IN (%s) AND %s`,
			strings.Join(placeholders, ", "), pluginScope,
		), pluginBuilder.args...)
		if pluginErr != nil {
			return nil, nil, mapDBError("load topic message plugins", ctx, pluginErr)
		}
		defer func() { _ = pluginRows.Close() }()
		for pluginRows.Next() {
			var (
				row          pluginCopyRow
				toolCallID   sql.NullString
				pluginType   sql.NullString
				apiName      sql.NullString
				arguments    sql.NullString
				identifier   sql.NullString
				stateRaw     []byte
				errorRaw     []byte
				intervention []byte
			)
			if scanErr := pluginRows.Scan(
				&row.messageID, &toolCallID, &pluginType, &apiName, &arguments, &identifier,
				&stateRaw, &errorRaw, &row.userID, &intervention, &row.workspaceID,
			); scanErr != nil {
				return nil, nil, mapDBError("scan topic message plugin", ctx, scanErr)
			}
			row.toolCallID = nullableString(toolCallID)
			row.pluginType = nullableString(pluginType)
			row.apiName = nullableString(apiName)
			row.arguments = nullableString(arguments)
			row.identifier = nullableString(identifier)
			if len(stateRaw) > 0 {
				if decoded, decodeErr := decodeJSONAny(stateRaw); decodeErr == nil {
					row.state = decoded
				}
			}
			if len(errorRaw) > 0 {
				if decoded, decodeErr := decodeJSONAny(errorRaw); decodeErr == nil {
					row.errorValue = decoded
				}
			}
			if len(intervention) > 0 {
				if decoded, decodeErr := decodeJSONAny(intervention); decodeErr == nil {
					row.intervention = decoded
				}
			}
			plugins = append(plugins, &row)
		}
		if err := pluginRows.Err(); err != nil {
			return nil, nil, mapDBError("iterate topic message plugins", ctx, err)
		}
	}
	return messages, plugins, nil
}

type pluginCopyRow struct {
	messageID    string
	toolCallID   *string
	pluginType   *string
	apiName      *string
	arguments    *string
	identifier   *string
	state        any
	errorValue   any
	userID       string
	intervention any
	workspaceID  sql.NullString
}

func insertPluginCopyTx(
	ctx context.Context,
	tx *sql.Tx,
	plugin *pluginCopyRow,
	newMessageID string,
	toolCallID any,
) error {
	b := &queryBuilder{}
	id := b.add(newMessageID)
	toolCall := b.add(toolCallID)
	pluginType := b.add(nullableStringArg(plugin.pluginType))
	apiName := b.add(nullableStringArg(clampToolIdentifierPtr(plugin.apiName)))
	arguments := b.add(nullableStringArg(plugin.arguments))
	identifier := b.add(nullableStringArg(clampToolIdentifierPtr(plugin.identifier)))
	stateArg, err := encodeJSONValueArg(plugin.state)
	if err != nil {
		return invalidInputError("copy message plugin", err.Error())
	}
	state := b.add(stateArg)
	errorArg, err := encodeJSONValueArg(plugin.errorValue)
	if err != nil {
		return invalidInputError("copy message plugin", err.Error())
	}
	errorPlaceholder := b.add(errorArg)
	userID := b.add(plugin.userID)
	workspace := b.add(nullStringArg(plugin.workspaceID))
	interventionArg, err := encodeJSONValueArg(plugin.intervention)
	if err != nil {
		return invalidInputError("copy message plugin", err.Error())
	}
	intervention := b.add(interventionArg)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO message_plugins (
			id, tool_call_id, type, api_name, arguments, identifier, state, error,
			user_id, client_id, intervention, workspace_id
		) VALUES (%s, %s, %s, %s, %s, %s, %s::jsonb, %s::jsonb, %s, NULL, %s::jsonb, %s)`,
		id, toolCall, pluginType, apiName, arguments, identifier, state, errorPlaceholder,
		userID, intervention, workspace,
	), b.args...); err != nil {
		return mapDBError("insert copied message plugin", ctx, err)
	}
	return nil
}

func insertMessageRecord(ctx context.Context, tx *sql.Tx, rec *MessageRecord) error {
	b := &queryBuilder{}
	jsonValue := func(value any, op string) (any, error) {
		encoded, err := encodeJSONValueArg(value)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		return encoded, nil
	}
	jsonObject := func(value map[string]any, op string) (any, error) {
		encoded, err := encodeJSONObjectArg(value)
		if err != nil {
			return nil, invalidInputError(op, err.Error())
		}
		return encoded, nil
	}
	editorData, err := jsonValue(rec.EditorData, "insert message")
	if err != nil {
		return err
	}
	reasoning, err := jsonValue(rec.Reasoning, "insert message")
	if err != nil {
		return err
	}
	search, err := jsonValue(rec.Search, "insert message")
	if err != nil {
		return err
	}
	metadata, err := jsonObject(rec.Metadata, "insert message")
	if err != nil {
		return err
	}
	errorValue, err := jsonValue(rec.Error, "insert message")
	if err != nil {
		return err
	}
	tools, err := jsonValue(rec.Tools, "insert message")
	if err != nil {
		return err
	}
	usage, err := jsonObject(rec.Usage, "insert message")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO messages (
			id, role, content, editor_data, summary, reasoning, search, metadata, usage,
			model, provider, favorite, error, tools, trace_id, observation_id, client_id,
			user_id, session_id, topic_id, thread_id, parent_id, quota_id, agent_id,
			group_id, target_id, message_group_id, workspace_id, deleted_at, is_deleted,
			created_at, updated_at, accessed_at
		) VALUES (
			%s, %s, %s, %s::jsonb, %s, %s::jsonb, %s::jsonb, %s::jsonb, %s::jsonb,
			%s, %s, %s, %s::jsonb, %s::jsonb, %s, %s, %s,
			%s, %s, %s, %s, %s, %s, %s,
			%s, %s, %s, %s, %s, %s,
			%s, %s, %s
		)`,
		b.add(rec.ID), b.add(rec.Role), b.add(nullableStringArg(rec.Content)),
		b.add(editorData), b.add(nullableStringArg(rec.Summary)), b.add(reasoning),
		b.add(search), b.add(metadata), b.add(usage),
		b.add(nullableStringArg(rec.Model)), b.add(nullableStringArg(rec.Provider)),
		b.add(nullableBoolArg(rec.Favorite)), b.add(errorValue), b.add(tools),
		b.add(nullableStringArg(rec.TraceID)), b.add(nullableStringArg(rec.ObservationID)),
		b.add(nullableStringArg(rec.ClientID)),
		b.add(rec.UserID), b.add(nullableStringArg(rec.SessionID)),
		b.add(nullableStringArg(rec.TopicID)), b.add(nullableStringArg(rec.ThreadID)),
		b.add(nullableStringArg(rec.ParentID)), b.add(nullableStringArg(rec.QuotaID)),
		b.add(nullableStringArg(rec.AgentID)),
		b.add(nullableStringArg(rec.GroupID)), b.add(nullableStringArg(rec.TargetID)),
		b.add(nullableStringArg(rec.MessageGroupID)), b.add(nullableStringArg(rec.WorkspaceID)),
		b.add(nullableTimeArg(rec.DeletedAt)), b.add(nullableBoolArg(rec.IsDeleted)),
		b.add(rec.CreatedAt), b.add(rec.UpdatedAt), b.add(rec.AccessedAt),
	), b.args...); err != nil {
		return mapDBError("insert message", ctx, err)
	}
	if err := enqueueMessageInsertTx(ctx, tx, rec); err != nil {
		return err
	}
	return nil
}

func cloneJSONValue(value any) any {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var out any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}
	return out
}

func workspaceArgValue(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	copied := workspaceID
	return &copied
}
