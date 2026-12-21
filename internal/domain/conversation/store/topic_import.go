package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

const importedTopicTitle = "Imported Topic"

// ImportTopicResult is the outcome of ImportTopic.
type ImportTopicResult struct {
	TopicID      string
	MessageCount int
}

func (s *TopicStore) ImportTopic(
	ctx context.Context,
	agentID string,
	groupID *string,
	data string,
) (*ImportTopicResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("import topic", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, invalidInputError("import topic", "agent id is required")
	}
	rawMessages, title, parseErr := parseImportedTopicData(data)
	if parseErr != nil {
		return nil, importNoValidMessagesError("import topic", parseErr.Error())
	}
	filtered := make([]map[string]any, 0, len(rawMessages))
	for _, item := range rawMessages {
		role, _ := item["role"].(string)
		if role == "system" {
			continue
		}
		filtered = append(filtered, item)
	}
	if len(filtered) == 0 {
		return nil, importNoValidMessagesError("import topic", "no valid messages to import")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin import topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.validateReferences(ctx, tx, "import topic", topicReferences{
		AgentID: &agentID,
		GroupID: normalizeCreateReference(groupID),
	}); err != nil {
		return nil, err
	}

	now := s.now()
	topicID, err := newPrefixedID(kernel.NamespaceTopics)
	if err != nil {
		return nil, err
	}
	importTitle := importedTopicTitle
	if title != nil && *title != "" {
		importTitle = *title
	}
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	topicBuilder := &queryBuilder{}
	topicIDPlaceholder := topicBuilder.add(topicID)
	agentPlaceholder := topicBuilder.add(agentID)
	groupPlaceholder := topicBuilder.add(nullableStringArg(normalizeCreateReference(groupID)))
	titlePlaceholder := topicBuilder.add(importTitle)
	userPlaceholder := topicBuilder.add(s.userID)
	workspacePlaceholder := topicBuilder.add(workspaceArg)
	nowPlaceholder := topicBuilder.add(now)
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO topics (
			id, agent_id, group_id, title, user_id, workspace_id, created_at, updated_at
		) VALUES (%s, %s, %s, %s, %s, %s, %s, %s)`,
		topicIDPlaceholder, agentPlaceholder, groupPlaceholder, titlePlaceholder,
		userPlaceholder, workspacePlaceholder, nowPlaceholder, nowPlaceholder,
	), topicBuilder.args...); err != nil {
		return nil, mapDBError("insert imported topic", ctx, err)
	}
	if err := enqueueTopicIDsTx(
		ctx, tx, []string{topicID}, queue.OutboxPriorityDefault,
	); err != nil {
		return nil, err
	}

	hasOriginalParent := false
	for _, item := range filtered {
		if _, ok := item["parentId"]; ok && item["parentId"] != nil {
			hasOriginalParent = true
		}
	}

	baseMillis := now.UnixMilli()
	prepared := make([]preparedImportMessage, 0, len(filtered))
	idMap := make(map[string]string)
	createdIDs := make([]string, 0, len(filtered))
	for index, item := range filtered {
		newID, idErr := newPrefixedID(kernel.NamespaceMessages)
		if idErr != nil {
			return nil, idErr
		}
		if originalID, ok := item["id"].(string); ok && originalID != "" {
			idMap[originalID] = newID
		}
		createdAt := parseImportTimestamp(item["createdAt"], baseMillis+int64(index))
		updatedAt := parseImportTimestamp(item["updatedAt"], baseMillis+int64(index))
		prepared = append(prepared, preparedImportMessage{
			id:        newID,
			raw:       item,
			createdAt: time.UnixMilli(createdAt),
			updatedAt: time.UnixMilli(updatedAt),
		})
		createdIDs = append(createdIDs, newID)
	}

	for index := range prepared {
		message := &prepared[index]
		var parentID *string
		if rawParent, ok := message.raw["parentId"].(string); ok && rawParent != "" {
			if mapped, exists := idMap[rawParent]; exists {
				parentID = &mapped
			}
		}
		if !hasOriginalParent && index > 0 {
			previous := prepared[index-1].id
			parentID = &previous
		}
		record, buildErr := buildImportedMessageRecord(message, s, topicID, agentID, parentID)
		if buildErr != nil {
			return nil, buildErr
		}
		if err := insertMessageRecord(ctx, tx, record); err != nil {
			return nil, mapDBError("insert imported message", ctx, err)
		}
		if plugin, hasPlugin := importedMessagePlugin(message, s); hasPlugin {
			if err := s.insertImportedPluginTx(ctx, tx, plugin); err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit import topic", ctx, err)
	}
	return &ImportTopicResult{TopicID: topicID, MessageCount: len(prepared)}, nil
}

type preparedImportMessage struct {
	id        string
	raw       map[string]any
	createdAt time.Time
	updatedAt time.Time
}

type preparedImportPlugin struct {
	messageID  string
	apiName    *string
	arguments  *string
	errorValue any
	identifier *string
	state      any
	toolCallID *string
	pluginType *string
}

func parseImportedTopicData(data string) ([]map[string]any, *string, error) {
	var decoded any
	if err := json.Unmarshal([]byte(data), &decoded); err != nil {
		return nil, nil, fmt.Errorf("invalid import json: %w", err)
	}
	var rawMessages []any
	var title *string
	switch value := decoded.(type) {
	case []any:
		rawMessages = value
	case map[string]any:
		if _, hasVersion := value["version"]; !hasVersion {
			return nil, nil, errors.New("invalid import format: expected array or ExportedTopic object")
		}
		list, ok := value["messages"].([]any)
		if !ok {
			return nil, nil, errors.New("invalid import format: messages must be an array")
		}
		rawMessages = list
		if rawTitle, ok := value["title"].(string); ok {
			title = &rawTitle
		}
	default:
		return nil, nil, errors.New("invalid import format: expected array or ExportedTopic object")
	}
	messages := make([]map[string]any, 0, len(rawMessages))
	for _, raw := range rawMessages {
		item, ok := raw.(map[string]any)
		if !ok {
			return nil, nil, errors.New("invalid import format: message must be an object")
		}
		messages = append(messages, item)
	}
	return messages, title, nil
}

func parseImportTimestamp(value any, fallbackMillis int64) int64 {
	switch typed := value.(type) {
	case nil:
		return fallbackMillis
	case float64:
		return int64(typed)
	case int64:
		return typed
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed
		}
	case string:
		if parsed, err := time.Parse(time.RFC3339Nano, typed); err == nil {
			return parsed.UnixMilli()
		}
		if parsed, err := time.Parse("2006-01-02 15:04:05", typed); err == nil {
			return parsed.UnixMilli()
		}
	}
	return fallbackMillis
}

func buildImportedMessageRecord(
	message *preparedImportMessage,
	s *TopicStore,
	topicID string,
	agentID string,
	parentID *string,
) (*MessageRecord, error) {
	role, _ := message.raw["role"].(string)
	content, _ := message.raw["content"].(string)
	record := &MessageRecord{
		ID:         message.id,
		Role:       role,
		TopicID:    &topicID,
		ParentID:   parentID,
		AgentID:    &agentID,
		UserID:     s.userID,
		CreatedAt:  message.createdAt,
		UpdatedAt:  message.updatedAt,
		AccessedAt: message.createdAt,
	}
	if workspace := workspaceArgValue(s.workspaceID); workspace != nil {
		record.WorkspaceID = workspace
	}
	if content != "" || message.raw["content"] != nil {
		record.Content = &content
	}
	if value, ok := message.raw["model"].(string); ok {
		record.Model = &value
	}
	if value, ok := message.raw["provider"].(string); ok {
		record.Provider = &value
	}
	if value, ok := message.raw["traceId"].(string); ok {
		record.TraceID = &value
	}
	if metadata, ok := message.raw["metadata"].(map[string]any); ok {
		record.Metadata = metadata
	}
	record.Error = cloneJSONValue(message.raw["error"])
	record.Reasoning = cloneJSONValue(message.raw["reasoning"])
	record.Search = cloneJSONValue(message.raw["search"])
	if tools, ok := message.raw["tools"].([]any); ok {
		record.Tools = tools
	}
	return record, nil
}

func importedMessagePlugin(message *preparedImportMessage, s *TopicStore) (*preparedImportPlugin, bool) {
	plugin, hasPlugin := message.raw["plugin"].(map[string]any)
	pluginState, hasState := message.raw["pluginState"]
	pluginError, hasError := message.raw["pluginError"]
	toolCallID, hasToolCallID := message.raw["tool_call_id"].(string)
	if !hasPlugin && !hasState && !hasError && !hasToolCallID {
		return nil, false
	}
	prepared := &preparedImportPlugin{
		messageID:  message.id,
		errorValue: cloneJSONValue(pluginError),
		state:      cloneJSONValue(pluginState),
	}
	if plugin != nil {
		if value, ok := plugin["apiName"].(string); ok && value != "" {
			clamped := clampToolIdentifier(value)
			prepared.apiName = &clamped
		}
		if value, ok := plugin["arguments"].(string); ok && value != "" {
			prepared.arguments = &value
		}
		if value, ok := plugin["identifier"].(string); ok && value != "" {
			clamped := clampToolIdentifier(value)
			prepared.identifier = &clamped
		}
		if value, ok := plugin["type"].(string); ok && value != "" {
			prepared.pluginType = &value
		}
	}
	if toolCallID != "" {
		prepared.toolCallID = &toolCallID
	}
	return prepared, true
}

func (s *TopicStore) insertImportedPluginTx(
	ctx context.Context,
	tx *sql.Tx,
	plugin *preparedImportPlugin,
) error {
	b := &queryBuilder{}
	id := b.add(plugin.messageID)
	toolCallID := b.add(nullableStringArg(plugin.toolCallID))
	pluginType := b.add(nullableStringArg(plugin.pluginType))
	apiName := b.add(nullableStringArg(plugin.apiName))
	arguments := b.add(nullableStringArg(plugin.arguments))
	identifier := b.add(nullableStringArg(plugin.identifier))
	stateArg, err := encodeJSONValueArg(plugin.state)
	if err != nil {
		return invalidInputError("import topic plugin", err.Error())
	}
	state := b.add(stateArg)
	errorArg, err := encodeJSONValueArg(plugin.errorValue)
	if err != nil {
		return invalidInputError("import topic plugin", err.Error())
	}
	errorPlaceholder := b.add(errorArg)
	user := b.add(s.userID)
	workspace := b.add(workspaceArgValue(s.workspaceID))
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO message_plugins (
			id, tool_call_id, type, api_name, arguments, identifier, state, error,
			user_id, workspace_id
		) VALUES (%s, %s, %s, %s, %s, %s, %s::jsonb, %s::jsonb, %s, %s)`,
		id, toolCallID, pluginType, apiName, arguments, identifier, state, errorPlaceholder,
		user, workspace,
	), b.args...); err != nil {
		return mapDBError("insert imported message plugin", ctx, err)
	}
	return nil
}
