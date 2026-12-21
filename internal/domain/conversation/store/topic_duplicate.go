package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// DuplicateTopicResult is the outcome of Clone/Fork.
type DuplicateTopicResult struct {
	Topic    *TopicRecord
	Messages []*MessageRecord
}

func (s *TopicStore) DuplicateTopic(
	ctx context.Context,
	topicID string,
	newTitle *string,
	upToMessageID *string,
) (*DuplicateTopicResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("duplicate topic", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, topicNotFoundStoreError("duplicate topic")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin duplicate topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	now := s.now()
	newID, err := newPrefixedID(kernel.NamespaceTopics)
	if err != nil {
		return nil, err
	}

	insertBuilder := &queryBuilder{}
	newIDPlaceholder := insertBuilder.add(newID)
	userPlaceholder := insertBuilder.add(s.userID)
	titlePlaceholder := insertBuilder.add(nullableStringArg(newTitle))
	copiedAtPlaceholder := insertBuilder.add(now)
	sourcePlaceholder := insertBuilder.add(topicID)
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	workspacePlaceholder := insertBuilder.add(workspaceArg)
	scope := s.ownershipSQL(insertBuilder)
	query := fmt.Sprintf(`
		INSERT INTO topics (
			id, session_id, user_id, favorite, title, created_at, updated_at,
			client_id, accessed_at, history_summary, metadata, group_id,
			content, editor_data, agent_id, trigger, mode, description, status,
			completed_at, total_cost, total_input_tokens, total_output_tokens,
			total_tokens, cost, usage, model, provider, sender_id, workspace_id,
			deleted_at, is_deleted, project_id, project_working_directory_id, visibility
		)
		SELECT
			%s, session_id, %s, favorite,
			COALESCE(NULLIF(%s, ''), title),
			%s, %s, NULL, accessed_at, history_summary,
			CASE WHEN metadata IS NULL THEN NULL
				ELSE metadata - 'credentialAllowances' - 'credentialRequests' END,
			group_id, content, editor_data, agent_id, trigger, mode, description, status,
			completed_at, NULL, NULL, NULL, NULL, NULL, NULL,
			model, provider, sender_id, %s,
			deleted_at, is_deleted, project_id, project_working_directory_id, visibility
		FROM topics
		WHERE id = %s AND %s
		RETURNING %s`,
		newIDPlaceholder, userPlaceholder, titlePlaceholder, copiedAtPlaceholder,
		copiedAtPlaceholder, workspacePlaceholder, sourcePlaceholder, scope, topicColumns)
	duplicated, err := scanTopic(tx.QueryRowContext(ctx, query, insertBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, topicNotFoundStoreError("duplicate topic")
	}
	if err != nil {
		return nil, mapDBError("insert duplicated topic", ctx, err)
	}
	if err := enqueueTopicInsertTx(ctx, tx, duplicated); err != nil {
		return nil, err
	}

	messages, plugins, err := s.loadTopicMessagesTx(ctx, tx, topicID)
	if err != nil {
		return nil, err
	}
	originalMessages := orderMessagesParentsFirst(messages)
	if pointerNonEmpty(upToMessageID) {
		originalMessages, err = selectMessagePrefix(messages, *upToMessageID)
		if err != nil {
			return nil, err
		}
	}

	messageIDMap := make(map[string]string, len(originalMessages))
	for _, message := range originalMessages {
		newMessageID, idErr := newPrefixedID(kernel.NamespaceMessages)
		if idErr != nil {
			return nil, idErr
		}
		messageIDMap[message.ID] = newMessageID
	}
	toolIDMap := make(map[string]string)
	for _, message := range originalMessages {
		tools, listOK := message.Tools.([]any)
		if !listOK {
			continue
		}
		for _, rawTool := range tools {
			tool, ok := rawTool.(map[string]any)
			if !ok {
				continue
			}
			toolID, ok := tool["id"].(string)
			if !ok || toolID == "" {
				continue
			}
			generated, genErr := newPrefixedID(kernel.NamespaceMessages)
			if genErr != nil {
				return nil, genErr
			}
			toolIDMap[toolID] = "toolu_" + string(generated)
		}
	}

	for index, message := range originalMessages {
		newMessageID := messageIDMap[message.ID]
		messageAt := now.Add(-time.Duration(len(originalMessages)-1-index) * time.Millisecond)
		parentID := ""
		if message.ParentID != nil {
			parentID = messageIDMap[*message.ParentID]
		}
		copied := *message
		copied.ID = newMessageID
		copied.TopicID = &duplicated.ID
		copied.ClientID = nil
		copied.UserID = s.userID
		copied.WorkspaceID = workspaceArgValue(s.workspaceID)
		copied.CreatedAt = messageAt
		copied.UpdatedAt = messageAt
		if parentID == "" {
			copied.ParentID = nil
		} else {
			copied.ParentID = &parentID
		}
		copied.Metadata = markCopiedMetadata(message.Metadata)
		copied.Tools = remapToolsTools(message.Tools, toolIDMap, nil)
		if err := insertMessageRecord(ctx, tx, &copied); err != nil {
			return nil, mapDBError("insert duplicated message", ctx, err)
		}
	}

	for _, plugin := range plugins {
		newMessageID, ok := messageIDMap[plugin.messageID]
		if !ok {
			continue
		}
		toolCallID := any(nil)
		if plugin.toolCallID != nil && *plugin.toolCallID != "" {
			if mapped, exists := toolIDMap[*plugin.toolCallID]; exists {
				toolCallID = mapped
			}
		}
		if err := insertPluginCopyTx(ctx, tx, plugin, newMessageID, toolCallID); err != nil {
			return nil, err
		}
	}
	if err := copyMessageChildTablesV2Tx(ctx, tx, s, messageIDMap); err != nil {
		return nil, err
	}

	loadedMessages, err := loadMessagesByIDsTx(ctx, tx, orderedMessageIDs(originalMessages, messageIDMap))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*MessageRecord, len(loadedMessages))
	for _, message := range loadedMessages {
		byID[message.ID] = message
	}
	duplicatedMessages := make([]*MessageRecord, 0, len(loadedMessages))
	for _, message := range originalMessages {
		if rec, ok := byID[messageIDMap[message.ID]]; ok {
			duplicatedMessages = append(duplicatedMessages, rec)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit duplicate topic", ctx, err)
	}
	return &DuplicateTopicResult{Topic: duplicated, Messages: duplicatedMessages}, nil
}

// BranchAtMessage mirrors TopicRepository.branchAtMessage /
// topic.branchTopicAtMessage: creates a new topic from the ancestor chain of a
// user message, copies the chain with replacement content and keeps only
// referenced message groups.

func loadMessagesByIDsTx(ctx context.Context, tx *sql.Tx, ids []string) ([]*MessageRecord, error) {
	if len(ids) == 0 {
		return []*MessageRecord{}, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT %s FROM messages WHERE id IN (%s)`,
		messageColumns, strings.Join(placeholders, ", "),
	), b.args...)
	if err != nil {
		return nil, mapDBError("load copied messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*MessageRecord, 0, len(ids))
	for rows.Next() {
		rec, scanErr := scanMessage(rows)
		if scanErr != nil {
			return nil, mapDBError("scan copied message", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate copied messages", ctx, err)
	}
	return items, nil
}

func orderedMessageIDs(messages []*MessageRecord, idMap map[string]string) []string {
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		out = append(out, idMap[message.ID])
	}
	return out
}

// orderMessagesParentsFirst mirrors parentsFirst in
// packages/database/src/repositories/topic/duplicate.ts: place every parent
// before its replies while preserving created_at order otherwise.
func orderMessagesParentsFirst(messages []*MessageRecord) []*MessageRecord {
	byID := make(map[string]*MessageRecord, len(messages))
	for _, message := range messages {
		byID[message.ID] = message
	}
	placed := make(map[string]struct{}, len(messages))
	ordered := make([]*MessageRecord, 0, len(messages))
	for _, message := range messages {
		chain := make([]*MessageRecord, 0)
		seen := make(map[string]struct{})
		cursor := message
		for cursor != nil {
			if _, done := placed[cursor.ID]; done {
				break
			}
			if _, repeat := seen[cursor.ID]; repeat {
				break
			}
			seen[cursor.ID] = struct{}{}
			chain = append(chain, cursor)
			if cursor.ParentID == nil {
				break
			}
			cursor = byID[*cursor.ParentID]
		}
		for i := len(chain) - 1; i >= 0; i-- {
			placed[chain[i].ID] = struct{}{}
			ordered = append(ordered, chain[i])
		}
	}
	return ordered
}

func selectMessagePrefix(messages []*MessageRecord, upToMessageID string) ([]*MessageRecord, error) {
	byID := make(map[string]*MessageRecord, len(messages))
	for _, message := range messages {
		byID[message.ID] = message
	}
	selected, ok := byID[upToMessageID]
	if !ok {
		return nil, topicMessageNotFoundError("fork topic")
	}
	chain := make([]*MessageRecord, 0)
	visited := make(map[string]struct{})
	for cursor := selected; cursor != nil; {
		if _, seen := visited[cursor.ID]; seen {
			break
		}
		visited[cursor.ID] = struct{}{}
		chain = append(chain, cursor)
		if cursor.ParentID == nil {
			break
		}
		cursor = byID[*cursor.ParentID]
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain, nil
}

func markCopiedMetadata(metadata map[string]any) map[string]any {
	out := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		out[key] = value
	}
	out["copied"] = true
	return out
}

func remapToolsTools(tools any, toolIDMap map[string]string, messageIDMap map[string]string) any {
	items, ok := tools.([]any)
	if !ok {
		return tools
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		tool, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		copied := make(map[string]any, len(tool))
		for key, value := range tool {
			copied[key] = value
		}
		if toolID, ok := copied["id"].(string); ok && toolID != "" {
			if mapped, exists := toolIDMap[toolID]; exists {
				copied["id"] = mapped
			}
		}
		if messageIDMap != nil {
			if resultID, ok := copied["result_msg_id"].(string); ok && resultID != "" {
				if mapped, exists := messageIDMap[resultID]; exists {
					copied["result_msg_id"] = mapped
				} else {
					copied["result_msg_id"] = nil
				}
			}
		}
		out = append(out, copied)
	}
	return out
}

func newPrefixedID(namespace kernel.Namespace) (string, error) {
	generated, err := kernel.NewPrefixedID(namespace)
	if err != nil {
		return "", fmt.Errorf("conversation/store: generate %s id: %w", namespace, err)
	}
	return string(generated), nil
}
