package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const maxToolIdentifierLength = 255

// branchTopicMetadataKeys is the subset of topic metadata a branched topic
// keeps from its source (BRANCH_TOPIC_METADATA_KEYS in
// packages/database/src/repositories/topic/index.ts).
var branchTopicMetadataKeys = []string{
	"conversationMode",
	"boundDeviceId",
	"heteroEffort",
	"reasoningConfig",
	"repos",
	"workingDirectory",
	"workingDirectoryConfig",
}

// BranchTopicResult is the outcome of BranchAtMessage.
type BranchTopicResult struct {
	Topic     *TopicRecord
	MessageID string
}

func (s *TopicStore) BranchAtMessage(
	ctx context.Context,
	topicID string,
	messageID string,
	content string,
	editorData any,
	hasEditorData bool,
	title *string,
) (*BranchTopicResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("branch topic at message", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, topicNotFoundStoreError("branch topic at message")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin branch topic transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	sourceBuilder := &queryBuilder{}
	sourceID := sourceBuilder.add(topicID)
	sourceScope := s.ownershipSQL(sourceBuilder)
	source, err := scanTopic(tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT %s FROM topics WHERE id = %s AND %s LIMIT 1`,
		topicColumns, sourceID, sourceScope,
	), sourceBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, topicNotFoundStoreError("branch topic at message")
	}
	if err != nil {
		return nil, mapDBError("load branch source topic", ctx, err)
	}

	rowsBuilder := &queryBuilder{}
	rowsTopic := rowsBuilder.add(topicID)
	messageScope := (&MessageStore{
		db:                  s.db,
		userID:              s.userID,
		workspaceID:         s.workspaceID,
		includeShareVisitor: s.includeShareVisitor,
		now:                 s.now,
	}).messageOwnershipSQL(rowsBuilder)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT messages.id, messages.parent_id, messages.role
		 FROM messages WHERE messages.topic_id = %s AND %s`,
		rowsTopic, messageScope,
	), rowsBuilder.args...)
	if err != nil {
		return nil, mapDBError("load branch message tree", ctx, err)
	}
	type treeRow struct {
		id       string
		parentID *string
		role     string
	}
	tree := make([]treeRow, 0)
	byID := make(map[string]treeRow)
	for rows.Next() {
		var row treeRow
		var parentID sql.NullString
		if scanErr := rows.Scan(&row.id, &parentID, &row.role); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan branch message tree", ctx, scanErr)
		}
		row.parentID = nullableString(parentID)
		tree = append(tree, row)
		byID[row.id] = row
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate branch message tree", ctx, err)
	}
	_ = rows.Close()

	boundary, ok := byID[messageID]
	if !ok || boundary.role != "user" {
		return nil, topicMessageNotFoundError("branch topic at message")
	}
	keep := make(map[string]struct{})
	for cursor := messageID; cursor != ""; {
		if _, seen := keep[cursor]; seen {
			break
		}
		row, exists := byID[cursor]
		if !exists {
			break
		}
		keep[row.id] = struct{}{}
		if row.parentID == nil {
			break
		}
		cursor = *row.parentID
	}
	for _, row := range tree {
		if row.role == "tool" && row.parentID != nil {
			if _, parentKept := keep[*row.parentID]; parentKept {
				keep[row.id] = struct{}{}
			}
		}
	}

	metadata := make(map[string]any)
	for _, key := range branchTopicMetadataKeys {
		if source.Metadata != nil {
			if value, exists := source.Metadata[key]; exists {
				metadata[key] = value
			}
		}
	}
	metadata["editedFrom"] = map[string]any{"messageId": messageID, "topicId": topicID}

	now := s.now()
	newTopicID, err := newPrefixedID(kernel.NamespaceTopics)
	if err != nil {
		return nil, err
	}
	branchTitle := source.Title
	if title != nil && *title != "" {
		branchTitle = title
	}
	metadataArg, err := encodeJSONObjectArg(metadata)
	if err != nil {
		return nil, invalidInputError("branch topic at message", err.Error())
	}
	insertBuilder := &queryBuilder{}
	idPlaceholder := insertBuilder.add(newTopicID)
	userPlaceholder := insertBuilder.add(s.userID)
	titlePlaceholder := insertBuilder.add(nullableStringArg(branchTitle))
	metadataPlaceholder := insertBuilder.add(metadataArg)
	nowPlaceholder := insertBuilder.add(now)
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	workspacePlaceholder := insertBuilder.add(workspaceArg)
	// agent_id, group_id, model, provider, project_id,
	// project_working_directory_id, session_id are added conditionally in fixed
	// order so placeholders always match the arguments.
	agentPlaceholder := insertBuilder.add(nullableStringArg(source.AgentID))
	groupPlaceholder := insertBuilder.add(nullableStringArg(source.GroupID))
	modelPlaceholder := insertBuilder.add(nullableStringArg(source.Model))
	providerPlaceholder := insertBuilder.add(nullableStringArg(source.Provider))
	projectPlaceholder := insertBuilder.add(nullableStringArg(source.ProjectID))
	projectDirPlaceholder := insertBuilder.add(nullableStringArg(source.ProjectWorkingDirectoryID))
	sessionPlaceholder := insertBuilder.add(nullableStringArg(source.SessionID))
	branch, err := scanTopic(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO topics (
			id, user_id, title, created_at, updated_at, metadata, group_id, agent_id,
			model, provider, project_id, project_working_directory_id, session_id,
			workspace_id
		) VALUES (
			%s, %s, %s, %s, %s, %s::jsonb, %s, %s, %s, %s, %s, %s::text::uuid, %s, %s
		) RETURNING %s`,
		idPlaceholder, userPlaceholder, titlePlaceholder, nowPlaceholder, nowPlaceholder,
		metadataPlaceholder, groupPlaceholder, agentPlaceholder, modelPlaceholder,
		providerPlaceholder, projectPlaceholder, projectDirPlaceholder,
		sessionPlaceholder, workspacePlaceholder, topicColumns,
	), insertBuilder.args...))
	if err != nil {
		return nil, mapDBError("insert branch topic", ctx, err)
	}
	if err := enqueueTopicInsertTx(ctx, tx, branch); err != nil {
		return nil, err
	}

	messages, plugins, err := s.loadTopicMessagesTx(ctx, tx, topicID)
	if err != nil {
		return nil, err
	}
	keptMessages := make([]*MessageRecord, 0, len(keep))
	for _, message := range messages {
		if _, keepIt := keep[message.ID]; keepIt {
			keptMessages = append(keptMessages, message)
		}
	}
	messageIDMap := make(map[string]string, len(keptMessages))
	for _, message := range keptMessages {
		newMessageID, idErr := newPrefixedID(kernel.NamespaceMessages)
		if idErr != nil {
			return nil, idErr
		}
		messageIDMap[message.ID] = newMessageID
	}
	groupIDMap, err := copyMessageGroupsTx(ctx, tx, s, topicID, branch.ID, messageIDMap)
	if err != nil {
		return nil, err
	}
	toolIDMap := make(map[string]string)
	var boundaryOld *MessageRecord
	for _, message := range keptMessages {
		newMessageID := messageIDMap[message.ID]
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
			toolIDMap[toolID] = deterministicToolID(newMessageID, toolID)
		}
	}
	for _, message := range keptMessages {
		newMessageID := messageIDMap[message.ID]
		copied := *message
		copied.ID = newMessageID
		copied.TopicID = &branch.ID
		copied.ClientID = nil
		copied.SessionID = nil
		copied.GroupID = source.GroupID
		copied.ThreadID = nil
		copied.UserID = s.userID
		copied.WorkspaceID = workspaceArgValue(s.workspaceID)
		copied.CreatedAt = message.CreatedAt
		copied.UpdatedAt = message.UpdatedAt
		copied.Metadata = markCopiedMetadata(message.Metadata)
		if message.ParentID != nil {
			if mapped, ok := messageIDMap[*message.ParentID]; ok {
				copied.ParentID = &mapped
			} else {
				copied.ParentID = nil
			}
		}
		if message.QuotaID != nil {
			if mapped, ok := messageIDMap[*message.QuotaID]; ok {
				copied.QuotaID = &mapped
			} else {
				copied.QuotaID = nil
			}
		}
		if message.MessageGroupID != nil {
			if mapped, ok := groupIDMap[*message.MessageGroupID]; ok {
				copied.MessageGroupID = &mapped
			} else {
				copied.MessageGroupID = nil
			}
		}
		copied.Tools = remapToolsTools(message.Tools, toolIDMap, messageIDMap)
		if err := insertMessageRecord(ctx, tx, &copied); err != nil {
			return nil, mapDBError("insert branch message", ctx, err)
		}
		if message.ID == messageID {
			snapshot := copied
			boundaryOld = &snapshot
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
			} else {
				toolCallID = deterministicToolID(newMessageID, *plugin.toolCallID)
			}
		}
		if err := insertPluginCopyTx(ctx, tx, plugin, newMessageID, toolCallID); err != nil {
			return nil, err
		}
	}
	if err := copyMessageChildTablesTx(ctx, tx, s, messageIDMap); err != nil {
		return nil, err
	}
	if err := pruneUnreferencedMessageGroupsTx(ctx, tx, s, branch.ID); err != nil {
		return nil, err
	}

	branchMessageID := messageIDMap[messageID]
	if hasEditorData {
		editorArg, encodeErr := encodeJSONValueArg(editorData)
		if encodeErr != nil {
			return nil, invalidInputError("branch topic at message", encodeErr.Error())
		}
		updateBuilder := &queryBuilder{}
		contentPlaceholder := updateBuilder.add(content)
		editorPlaceholder := updateBuilder.add(editorArg)
		idPlaceholder := updateBuilder.add(branchMessageID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(
			`UPDATE messages SET content = %s, editor_data = %s::jsonb WHERE id = %s`,
			contentPlaceholder, editorPlaceholder, idPlaceholder,
		), updateBuilder.args...); err != nil {
			return nil, mapDBError("update branch boundary message", ctx, err)
		}
	} else {
		updateBuilder := &queryBuilder{}
		contentPlaceholder := updateBuilder.add(content)
		idPlaceholder := updateBuilder.add(branchMessageID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(
			`UPDATE messages SET content = %s WHERE id = %s`,
			contentPlaceholder, idPlaceholder,
		), updateBuilder.args...); err != nil {
			return nil, mapDBError("update branch boundary message", ctx, err)
		}
	}
	if boundaryOld != nil {
		next := *boundaryOld
		next.Content = &content
		if err := enqueueMessageUpdateTx(
			ctx, tx, branchMessageID,
			snapshotFromMessageRecord(boundaryOld),
			snapshotFromMessageRecord(&next),
		); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit branch topic", ctx, err)
	}
	return &BranchTopicResult{Topic: branch, MessageID: branchMessageID}, nil
}

// ImportTopic mirrors topic.importTopic / TopicImporterRepo.importTopic:
// parses a JSON payload (message array or ExportedTopic object), filters
// system messages, creates a new topic and inserts its messages and tool
// plugin rows in one transaction.

func copyMessageGroupsTx(
	ctx context.Context,
	tx *sql.Tx,
	s *TopicStore,
	sourceTopicID string,
	targetTopicID string,
	messageIDMap map[string]string,
) (map[string]string, error) {
	b := &queryBuilder{}
	topicPlaceholder := b.add(sourceTopicID)
	scope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, topic_id, user_id, parent_group_id, parent_message_id, title, description,
			client_id, accessed_at, created_at, updated_at, type, content, editor_data,
			metadata, workspace_id
		FROM message_groups
		WHERE topic_id = %s AND %s
		ORDER BY created_at ASC, id ASC`, topicPlaceholder, scope), b.args...)
	if err != nil {
		return nil, mapDBError("load message groups", ctx, err)
	}
	type groupRow struct {
		id              string
		parentGroupID   *string
		parentMessageID *string
		title           *string
		description     *string
		accessedAt      time.Time
		createdAt       time.Time
		updatedAt       time.Time
		groupType       *string
		content         *string
		editorData      any
		metadata        map[string]any
		userID          string
		workspaceID     *string
	}
	loaded := make([]groupRow, 0)
	for rows.Next() {
		var (
			row             groupRow
			parentGroupID   sql.NullString
			parentMessageID sql.NullString
			title           sql.NullString
			description     sql.NullString
			groupType       sql.NullString
			content         sql.NullString
			editorRaw       []byte
			metadataRaw     []byte
			workspaceID     sql.NullString
		)
		if scanErr := rows.Scan(
			&row.id, new(string), &row.userID, &parentGroupID, &parentMessageID, &title,
			&description, new(sql.NullString), &row.accessedAt, &row.createdAt, &row.updatedAt,
			&groupType, &content, &editorRaw, &metadataRaw, &workspaceID,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan message group", ctx, scanErr)
		}
		row.parentGroupID = nullableString(parentGroupID)
		row.parentMessageID = nullableString(parentMessageID)
		row.title = nullableString(title)
		row.description = nullableString(description)
		row.groupType = nullableString(groupType)
		row.content = nullableString(content)
		row.workspaceID = nullableString(workspaceID)
		if len(editorRaw) > 0 {
			if decoded, decodeErr := decodeJSONAny(editorRaw); decodeErr == nil {
				row.editorData = decoded
			}
		}
		if len(metadataRaw) > 0 {
			if decoded, decodeErr := decodeJSONObject(metadataRaw); decodeErr == nil {
				row.metadata = decoded
			}
		}
		loaded = append(loaded, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate message groups", ctx, err)
	}
	_ = rows.Close()

	idMap := make(map[string]string, len(loaded))
	for _, row := range loaded {
		idMap[row.id] = "mg_" + hashPrefix(targetTopicID+row.id, 20)
	}
	for _, row := range loaded {
		newID := idMap[row.id]
		var parentGroup any
		if row.parentGroupID != nil {
			if mapped, ok := idMap[*row.parentGroupID]; ok {
				parentGroup = mapped
			}
		}
		var parentMessage any
		if row.parentMessageID != nil {
			if mapped, ok := messageIDMap[*row.parentMessageID]; ok {
				parentMessage = mapped
			}
		}
		editorArg, err := encodeJSONValueArg(row.editorData)
		if err != nil {
			return nil, invalidInputError("copy message group", err.Error())
		}
		metadataArg, err := encodeJSONObjectArg(row.metadata)
		if err != nil {
			return nil, invalidInputError("copy message group", err.Error())
		}
		insert := &queryBuilder{}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO message_groups (
				id, topic_id, user_id, parent_group_id, parent_message_id, title, description,
				client_id, accessed_at, created_at, updated_at, type, content, editor_data,
				metadata, workspace_id
			) VALUES (
				%s, %s, %s, %s, %s, %s, %s, NULL, %s, %s, %s, %s, %s, %s::jsonb,
				%s::jsonb, %s
			)`,
			insert.add(newID), insert.add(targetTopicID), insert.add(s.userID),
			insert.add(parentGroup), insert.add(parentMessage), insert.add(nullableStringArg(row.title)),
			insert.add(nullableStringArg(row.description)), insert.add(row.accessedAt),
			insert.add(row.createdAt), insert.add(row.updatedAt),
			insert.add(nullableStringArg(row.groupType)), insert.add(nullableStringArg(row.content)),
			insert.add(editorArg), insert.add(metadataArg),
			insert.add(nullableStringArg(row.workspaceID)),
		), insert.args...); err != nil {
			return nil, mapDBError("insert copied message group", ctx, err)
		}
	}
	return idMap, nil
}

func pruneUnreferencedMessageGroupsTx(
	ctx context.Context,
	tx *sql.Tx,
	s *TopicStore,
	branchTopicID string,
) error {
	b := &queryBuilder{}
	topicPlaceholder := b.add(branchTopicID)
	scope := b.messageGroupScopeSQL(s.userID, s.workspaceID)
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`
		WITH RECURSIVE retained_groups(id, parent_group_id) AS (
			SELECT message_groups.id, message_groups.parent_group_id
			FROM message_groups
			WHERE message_groups.topic_id = %s AND (%s)
				AND EXISTS (
					SELECT 1 FROM messages
					WHERE messages.message_group_id = message_groups.id
				)
			UNION
			SELECT message_groups.id, message_groups.parent_group_id
			FROM message_groups
			JOIN retained_groups ON message_groups.id = retained_groups.parent_group_id
			WHERE message_groups.topic_id = %s AND (%s)
		)
		DELETE FROM message_groups
		WHERE message_groups.topic_id = %s AND (%s)
			AND message_groups.id NOT IN (SELECT id FROM retained_groups)`,
		topicPlaceholder, scope, topicPlaceholder, scope, topicPlaceholder, scope,
	), b.args...)
	if err != nil {
		return mapDBError("prune unreferenced message groups", ctx, err)
	}
	return nil
}

func copyMessageChildTablesTx(
	ctx context.Context,
	tx *sql.Tx,
	s *TopicStore,
	messageIDMap map[string]string,
) error {
	if len(messageIDMap) == 0 {
		return nil
	}
	sourceIDs := make([]string, 0, len(messageIDMap))
	targetIDs := make([]string, 0, len(messageIDMap))
	for sourceID, targetID := range messageIDMap {
		sourceIDs = append(sourceIDs, sourceID)
		targetIDs = append(targetIDs, targetID)
	}
	pairsJSON, err := json.Marshal(pairList(sourceIDs, targetIDs))
	if err != nil {
		return invalidInputError("copy message children", err.Error())
	}
	// messages_files keeps pointing at the existing files row, mirroring the
	// baseline transfer semantics.
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	b := &queryBuilder{}
	pairs := b.add(string(pairsJSON))
	user := b.add(s.userID)
	workspace := b.add(workspaceArg)
	query := fmt.Sprintf(`
		WITH map AS (
			SELECT value->>0 AS source_id, value->>1 AS new_id
			FROM jsonb_array_elements(%s::jsonb)
		)
		INSERT INTO messages_files (file_id, message_id, user_id, workspace_id)
		SELECT messages_files.file_id, map.new_id, %s, %s
		FROM messages_files
		JOIN map ON map.source_id = messages_files.message_id
		WHERE messages_files.user_id = %s`,
		pairs, user, workspace, user)
	if _, err := tx.ExecContext(ctx, query, b.args...); err != nil {
		return mapDBError("copy messages_files rows", ctx, err)
	}
	return nil
}

func pairList(sourceIDs, targetIDs []string) [][]string {
	pairs := make([][]string, len(sourceIDs))
	for i := range sourceIDs {
		pairs[i] = []string{sourceIDs[i], targetIDs[i]}
	}
	return pairs
}

func deterministicToolID(newMessageID, sourceToolID string) string {
	return "toolu_" + hashPrefix(newMessageID+sourceToolID, 24)
}

func hashPrefix(value string, length int) string {
	sum := sha256.Sum256([]byte(value))
	encoded := hex.EncodeToString(sum[:])
	if length >= len(encoded) {
		return encoded
	}
	return encoded[:length]
}

func clampToolIdentifier(value string) string {
	if len(value) > maxToolIdentifierLength {
		return value[:maxToolIdentifierLength]
	}
	return value
}

func clampToolIdentifierPtr(value *string) *string {
	if value == nil {
		return nil
	}
	clamped := clampToolIdentifier(*value)
	return &clamped
}
