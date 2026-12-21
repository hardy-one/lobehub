package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// MessagePluginUpdate is the tri-state patch accepted by UpdateMessagePlugin.
type MessagePluginUpdate struct {
	ToolCallID   Optional[*string]
	Type         Optional[*string]
	APIName      Optional[*string]
	Arguments    Optional[*string]
	Identifier   Optional[*string]
	State        Optional[any]
	Error        Optional[any]
	Intervention Optional[any]
}

// HeterogeneousToolStateSnapshot is the optimistic sequence for tool message
// snapshot writes.
type HeterogeneousToolStateSnapshot struct {
	OperationID string
	SnapshotSeq int32
}

// ToolMessageUpdate mirrors the baseline updateToolMessage payload.
type ToolMessageUpdate struct {
	Content                *string
	Metadata               map[string]any
	PluginError            Optional[any]
	PluginState            Optional[map[string]any]
	HeterogeneousToolState *HeterogeneousToolStateSnapshot
}

// ToolMessageUpdateResult carries the updated message/plugin plus snapshot
// sequencing outcome.
type ToolMessageUpdateResult struct {
	Message     *MessageRecord
	Plugin      *MessagePluginRecord
	Applied     bool
	SnapshotSeq int32
}

func messageStoreError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{sentinel},
		cause:     fmt.Errorf("%s", detail),
	}
}

func clampIdentifier(value *string) *string {
	if value == nil {
		return nil
	}
	if utf8.RuneCountInString(*value) <= maxToolIdentifierLength {
		return value
	}
	runes := []rune(*value)
	clamped := string(runes[:maxToolIdentifierLength])
	return &clamped
}

func (s *MessageStore) visibleMessageExists(ctx context.Context, q dbTX, op, id string) (bool, error) {
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.messageOwnershipSQL(b)
	query := fmt.Sprintf(`SELECT 1 FROM messages WHERE messages.id = %s AND %s LIMIT 1`, idExpr, scope)
	var hit int
	err := q.QueryRowContext(ctx, query, b.args...).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(op+" check message", ctx, err)
	}
	return true, nil
}

// AddFilesToMessage inserts messages_files links for visible messageID and
// caller-visible fileIDs, idempotently (ON CONFLICT DO NOTHING). It returns the
// message's current file relations.
func (s *MessageStore) AddFilesToMessage(
	ctx context.Context,
	messageID string,
	fileIDs []string,
) ([]MessageFileRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("add files to message", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(messageID) == "" {
		return nil, invalidInputError("add files to message", "message id is required")
	}
	ids := dedupeNonEmptyStrings(fileIDs)
	if len(ids) == 0 {
		return []MessageFileRecord{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin add files to message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	exists, err := s.visibleMessageExists(ctx, tx, "add files to message", messageID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, messageStoreError("add files to message", ErrMessageNotFound, "message is missing or outside scope")
	}

	checkBuilder := &queryBuilder{}
	filePlaceholders := addStringPlaceholders(checkBuilder, ids)
	fileScope := checkBuilder.workspaceScopeQualified("files", s.userID, s.workspaceID, true, true, false)
	checkQuery := fmt.Sprintf(
		`SELECT count(*) FROM files WHERE files.id IN (%s) AND %s`,
		filePlaceholders, fileScope,
	)
	var found int
	if err := tx.QueryRowContext(ctx, checkQuery, checkBuilder.args...).Scan(&found); err != nil {
		return nil, mapDBError("validate files for message", ctx, err)
	}
	if found != len(ids) {
		return nil, referenceError("add files to message", "file reference is missing or outside scope")
	}

	insertBuilder := &queryBuilder{}
	values := make([]string, 0, len(ids))
	workspaceArg := any(nil)
	if s.workspaceID != "" {
		workspaceArg = s.workspaceID
	}
	for _, fileID := range ids {
		values = append(values, fmt.Sprintf(
			"(%s, %s, %s, %s)",
			insertBuilder.add(fileID), insertBuilder.add(messageID),
			insertBuilder.add(s.userID), insertBuilder.add(workspaceArg),
		))
	}
	insertQuery := fmt.Sprintf(`
		INSERT INTO messages_files (file_id, message_id, user_id, workspace_id)
		VALUES %s
		ON CONFLICT (file_id, message_id) DO NOTHING`,
		strings.Join(values, ", "),
	)
	if _, err := tx.ExecContext(ctx, insertQuery, insertBuilder.args...); err != nil {
		return nil, mapDBError("add files to message", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit add files to message", ctx, err)
	}

	relations, err := s.Relations(ctx, []string{messageID})
	if err != nil {
		return nil, err
	}
	if rel := relations[messageID]; rel != nil {
		return rel.Files, nil
	}
	return []MessageFileRecord{}, nil
}

func (s *MessageStore) loadPluginByIDTx(
	ctx context.Context,
	q dbTX,
	op, id string,
) (*MessagePluginRecord, error) {
	b := &queryBuilder{}
	idExpr := b.add(id)
	msgScope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		SELECT %s FROM message_plugins
		JOIN messages ON messages.id = message_plugins.id
		WHERE message_plugins.id = %s AND %s AND %s LIMIT 1`,
		messagePluginColumns, idExpr, msgScope, pluginScope,
	)
	rec, err := scanPluginRow(q.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	return rec, nil
}

// UpdateMessagePlugin applies a tri-state patch to one visible live
// message_plugins row.
func (s *MessageStore) UpdateMessagePlugin(
	ctx context.Context,
	id string,
	patch MessagePluginUpdate,
) (*MessagePluginRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update message plugin", ctx); err != nil {
		return nil, err
	}
	if id == "" {
		return nil, nil
	}
	b := &queryBuilder{}
	sets := make([]string, 0, 8)
	addText := func(column string, value Optional[*string]) {
		if !value.Set {
			return
		}
		sets = append(sets, column+" = "+b.add(nullableStringArg(value.Value)))
	}
	addJSON := func(column string, value Optional[any]) error {
		if !value.Set {
			return nil
		}
		encoded, err := encodeJSONValueArg(value.Value)
		if err != nil {
			return invalidInputError("update message plugin", err.Error())
		}
		sets = append(sets, column+" = "+b.add(encoded)+"::jsonb")
		return nil
	}
	addText("tool_call_id", patch.ToolCallID)
	addText("type", patch.Type)
	addText("api_name", Optional[*string]{Set: patch.APIName.Set, Value: clampIdentifier(patch.APIName.Value)})
	addText("arguments", patch.Arguments)
	addText("identifier", Optional[*string]{Set: patch.Identifier.Set, Value: clampIdentifier(patch.Identifier.Value)})
	if err := addJSON("state", patch.State); err != nil {
		return nil, err
	}
	if err := addJSON("error", patch.Error); err != nil {
		return nil, err
	}
	if err := addJSON("intervention", patch.Intervention); err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		rec, err := s.loadPluginByIDTx(ctx, s.db, "update message plugin", id)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			return nil, messageStoreError("update message plugin", ErrMessagePluginNotFound, "plugin is missing or outside scope")
		}
		return rec, nil
	}
	idExpr := b.add(id)
	msgScope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		UPDATE message_plugins SET %s
		WHERE message_plugins.id = %s
			AND %s
			AND EXISTS (SELECT 1 FROM messages WHERE messages.id = message_plugins.id AND %s)
		RETURNING %s`,
		strings.Join(sets, ", "), idExpr, pluginScope, msgScope, messagePluginReturningColumns,
	)
	rec, err := scanPluginRow(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update message plugin", ErrMessagePluginNotFound, "plugin is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("update message plugin", ctx, err)
	}
	return rec, nil
}

// UpdatePluginState merges top-level keys into one visible live plugin state
// using SQL `coalesce(state,'{}'::jsonb) || patch`.
func (s *MessageStore) UpdatePluginState(
	ctx context.Context,
	id string,
	patch map[string]any,
) (*MessagePluginRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update plugin state", ctx); err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, invalidInputError("update plugin state", "state is required")
	}
	encoded, err := encodeJSONObjectArg(core.SanitizeJSONNullBytes(patch).(map[string]any))
	if err != nil {
		return nil, invalidInputError("update plugin state", err.Error())
	}
	b := &queryBuilder{}
	patchExpr := b.add(encoded)
	idExpr := b.add(id)
	msgScope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		UPDATE message_plugins
		SET state = coalesce(message_plugins.state, '{}'::jsonb) || %s::jsonb
		WHERE message_plugins.id = %s
			AND %s
			AND EXISTS (SELECT 1 FROM messages WHERE messages.id = message_plugins.id AND %s)
		RETURNING %s`,
		patchExpr, idExpr, pluginScope, msgScope, messagePluginReturningColumns,
	)
	rec, err := scanPluginRow(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update plugin state", ErrMessagePluginNotFound, "plugin is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("update plugin state", ctx, err)
	}
	return rec, nil
}

// UpdatePluginError writes or clears the plugin error column.
func (s *MessageStore) UpdatePluginError(
	ctx context.Context,
	id string,
	value any,
) (*MessagePluginRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update plugin error", ctx); err != nil {
		return nil, err
	}
	encoded, err := encodeJSONValueArg(core.SanitizeJSONNullBytes(value))
	if err != nil {
		return nil, invalidInputError("update plugin error", err.Error())
	}
	b := &queryBuilder{}
	errorExpr := b.add(encoded)
	idExpr := b.add(id)
	msgScope := s.messageOwnershipSQL(b)
	pluginScope := b.pluginScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(`
		UPDATE message_plugins SET error = %s::jsonb
		WHERE message_plugins.id = %s
			AND %s
			AND EXISTS (SELECT 1 FROM messages WHERE messages.id = message_plugins.id AND %s)
		RETURNING %s`,
		errorExpr, idExpr, pluginScope, msgScope, messagePluginReturningColumns,
	)
	rec, err := scanPluginRow(s.db.QueryRowContext(ctx, query, b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update plugin error", ErrMessagePluginNotFound, "plugin is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("update plugin error", ctx, err)
	}
	return rec, nil
}

// SanitizeJSONNullBytes recursively removes NUL bytes from strings carried by
// a decoded JSON value so PostgreSQL jsonb accepts the payload.
func coreSanitizeJSONValue(value any) any {
	return core.SanitizeJSONNullBytes(value)
}

// UpdateToolMessage applies content/metadata/pluginState/pluginError in one
// transaction with optimistic snapshot sequencing.
func (s *MessageStore) UpdateToolMessage(
	ctx context.Context,
	id string,
	patch ToolMessageUpdate,
) (*ToolMessageUpdateResult, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update tool message", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, invalidInputError("update tool message", "message id is required")
	}
	needsPlugin := patch.PluginState.Set || patch.PluginError.Set || patch.HeterogeneousToolState != nil
	needsMessage := patch.Content != nil || patch.Metadata != nil || patch.HeterogeneousToolState != nil
	if !needsMessage && !needsPlugin {
		rec, err := s.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			return nil, messageStoreError("update tool message", ErrMessageNotFound, "message is missing or outside scope")
		}
		plugin, err := s.loadPluginByIDTx(ctx, s.db, "update tool message", id)
		if err != nil {
			return nil, err
		}
		return &ToolMessageUpdateResult{Message: rec, Plugin: plugin, Applied: true}, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update tool message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	lockID := lockBuilder.add(id)
	lockScope := s.messageOwnershipSQL(lockBuilder)
	var rawMetadata []byte
	var oldSnapshot *ftsoutbox.MessageSnapshot
	if patch.Content != nil || patch.Metadata != nil {
		oldSnapshot, err = s.loadMessageFtsSnapshotTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
	}
	lockQuery := fmt.Sprintf(
		`SELECT metadata FROM messages WHERE messages.id = %s AND %s FOR UPDATE`,
		lockID, lockScope,
	)
	err = tx.QueryRowContext(ctx, lockQuery, lockBuilder.args...).Scan(&rawMetadata)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update tool message", ErrMessageNotFound, "message is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("lock tool message", ctx, err)
	}
	existingMetadata, err := decodeJSONObject(rawMetadata)
	if err != nil {
		return nil, mapDBError("decode tool message metadata", ctx, err)
	}

	var snapshotSeq int32
	if patch.HeterogeneousToolState != nil {
		if strings.TrimSpace(patch.HeterogeneousToolState.OperationID) == "" ||
			patch.HeterogeneousToolState.SnapshotSeq <= 0 {
			return nil, invalidInputError("update tool message", "invalid heterogeneous tool state snapshot")
		}
		currentOperation, _ := existingMetadata["heterogeneousToolStateOperationId"].(string)
		currentSeq := int32(0)
		if value, ok := existingMetadata["heterogeneousToolStateSeq"].(float64); ok {
			currentSeq = int32(value)
		}
		if currentOperation == patch.HeterogeneousToolState.OperationID && patch.HeterogeneousToolState.SnapshotSeq <= currentSeq {
			rec, findErr := s.FindByID(ctx, id)
			if findErr != nil {
				return nil, findErr
			}
			plugin, pluginErr := s.loadPluginByIDTx(ctx, tx, "update tool message", id)
			if pluginErr != nil {
				return nil, pluginErr
			}
			return &ToolMessageUpdateResult{
				Message:     rec,
				Plugin:      plugin,
				Applied:     false,
				SnapshotSeq: currentSeq,
			}, nil
		}
		snapshotSeq = patch.HeterogeneousToolState.SnapshotSeq
	}

	messageSets := make([]string, 0, 2)
	updateBuilder := &queryBuilder{}
	if patch.Content != nil {
		sanitized := core.SanitizeNullBytes(*patch.Content)
		messageSets = append(messageSets, "content = "+updateBuilder.add(sanitized))
	}
	if patch.Metadata != nil || patch.HeterogeneousToolState != nil {
		merged := core.MergeMessageMetadata(existingMetadata, patch.Metadata)
		if patch.HeterogeneousToolState != nil {
			merged["heterogeneousToolStateOperationId"] = patch.HeterogeneousToolState.OperationID
			merged["heterogeneousToolStateSeq"] = patch.HeterogeneousToolState.SnapshotSeq
		}
		merged = coreSanitizeJSONValue(merged).(map[string]any)
		encoded, encodeErr := encodeJSONObjectArg(merged)
		if encodeErr != nil {
			return nil, invalidInputError("update tool message", encodeErr.Error())
		}
		messageSets = append(messageSets, "metadata = "+updateBuilder.add(encoded)+"::jsonb")
	}
	if len(messageSets) > 0 {
		msgID := updateBuilder.add(id)
		msgScope := s.messageOwnershipSQL(updateBuilder)
		msgQuery := fmt.Sprintf(
			`UPDATE messages SET %s WHERE messages.id = %s AND %s RETURNING %s`,
			strings.Join(messageSets, ", "), msgID, msgScope, messageColumns,
		)
		updatedMessage, scanErr := scanMessage(tx.QueryRowContext(ctx, msgQuery, updateBuilder.args...))
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil, messageStoreError("update tool message", ErrMessageNotFound, "message is missing or outside scope")
		}
		if scanErr != nil {
			return nil, mapDBError("update tool message", ctx, scanErr)
		}
		if oldSnapshot != nil {
			if err := enqueueMessageUpdateTx(
				ctx, tx, id, *oldSnapshot, snapshotFromMessageRecord(updatedMessage),
			); err != nil {
				return nil, err
			}
		}
	}

	pluginSets := make([]string, 0, 2)
	pluginBuilder := &queryBuilder{}
	if patch.PluginState.Set {
		state := patch.PluginState.Value
		if state == nil {
			state = map[string]any{}
		}
		sanitizedState := coreSanitizeJSONValue(state).(map[string]any)
		encoded, encodeErr := encodeJSONObjectArg(sanitizedState)
		if encodeErr != nil {
			return nil, invalidInputError("update tool message", encodeErr.Error())
		}
		if patch.HeterogeneousToolState != nil {
			pluginSets = append(pluginSets, "state = "+pluginBuilder.add(encoded)+"::jsonb")
		} else {
			pluginSets = append(pluginSets, "state = coalesce(message_plugins.state, '{}'::jsonb) || "+pluginBuilder.add(encoded)+"::jsonb")
		}
	}
	if patch.PluginError.Set {
		encoded, encodeErr := encodeJSONValueArg(coreSanitizeJSONValue(patch.PluginError.Value))
		if encodeErr != nil {
			return nil, invalidInputError("update tool message", encodeErr.Error())
		}
		pluginSets = append(pluginSets, "error = "+pluginBuilder.add(encoded)+"::jsonb")
	}
	var plugin *MessagePluginRecord
	if len(pluginSets) > 0 {
		pluginID := pluginBuilder.add(id)
		msgScope := s.messageOwnershipSQL(pluginBuilder)
		pluginScope := bPluginScope(pluginBuilder, s.userID, s.workspaceID)
		pluginQuery := fmt.Sprintf(`
			UPDATE message_plugins SET %s
			WHERE message_plugins.id = %s
				AND %s
				AND EXISTS (SELECT 1 FROM messages WHERE messages.id = message_plugins.id AND %s)
			RETURNING %s`,
			strings.Join(pluginSets, ", "), pluginID, pluginScope, msgScope, messagePluginReturningColumns,
		)
		updatedPlugin, scanErr := scanPluginRow(tx.QueryRowContext(ctx, pluginQuery, pluginBuilder.args...))
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil, messageStoreError("update tool message", ErrMessagePluginNotFound, "plugin is missing or outside scope")
		}
		if scanErr != nil {
			return nil, mapDBError("update tool message plugin", ctx, scanErr)
		}
		plugin = updatedPlugin
	} else {
		plugin, err = s.loadPluginByIDTx(ctx, tx, "update tool message", id)
		if err != nil {
			return nil, err
		}
	}
	reloadBuilder := &queryBuilder{}
	reloadID := reloadBuilder.add(id)
	reloadScope := s.messageOwnershipSQL(reloadBuilder)
	updatedMessage, err := scanMessage(tx.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM messages WHERE messages.id = %s AND %s LIMIT 1`,
			messageColumns, reloadID, reloadScope),
		reloadBuilder.args...,
	))
	if err != nil {
		return nil, mapDBError("reload updated tool message", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update tool message", ctx, err)
	}
	return &ToolMessageUpdateResult{
		Message:     updatedMessage,
		Plugin:      plugin,
		Applied:     true,
		SnapshotSeq: snapshotSeq,
	}, nil
}

func bPluginScope(b *queryBuilder, userID, workspaceID string) string {
	return b.workspaceScopeQualified("message_plugins", userID, workspaceID, false, false, false)
}

// UpdateToolArguments updates message_plugins.arguments and the parent
// assistant message's tools[].arguments atomically.
func (s *MessageStore) UpdateToolArguments(
	ctx context.Context,
	toolCallID string,
	args string,
) (*MessageRecord, *MessagePluginRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	if err := contextError("update tool arguments", ctx); err != nil {
		return nil, nil, err
	}
	toolCallID = strings.TrimSpace(toolCallID)
	if toolCallID == "" {
		return nil, nil, invalidInputError("update tool arguments", "tool_call_id is required")
	}
	args = core.SanitizeNullBytes(args)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, mapDBError("begin update tool arguments transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lookupBuilder := &queryBuilder{}
	toolExpr := lookupBuilder.add(toolCallID)
	msgScope := s.messageOwnershipSQL(lookupBuilder)
	pluginScope := bPluginScope(lookupBuilder, s.userID, s.workspaceID)
	lookupQuery := fmt.Sprintf(`
		SELECT message_plugins.id, messages.parent_id
		FROM message_plugins
		JOIN messages ON messages.id = message_plugins.id
		WHERE message_plugins.tool_call_id = %s AND %s AND %s
		LIMIT 1`,
		toolExpr, msgScope, pluginScope,
	)
	var (
		pluginID string
		parentID sql.NullString
	)
	err = tx.QueryRowContext(ctx, lookupQuery, lookupBuilder.args...).Scan(&pluginID, &parentID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!parentID.Valid || parentID.String == "")) {
		return nil, nil, messageStoreError("update tool arguments", ErrToolCallNotFound, "tool call is missing or outside scope")
	}
	if err != nil {
		return nil, nil, mapDBError("lookup tool call", ctx, err)
	}

	parentBuilder := &queryBuilder{}
	parentIDExpr := parentBuilder.add(parentID.String)
	parentScope := s.messageOwnershipSQL(parentBuilder)
	parentQuery := fmt.Sprintf(
		`SELECT %s FROM messages WHERE messages.id = %s AND %s FOR UPDATE`,
		messageColumns, parentIDExpr, parentScope,
	)
	parent, err := scanMessage(tx.QueryRowContext(ctx, parentQuery, parentBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, messageStoreError("update tool arguments", ErrMessageNotFound, "parent message is missing or outside scope")
	}
	if err != nil {
		return nil, nil, mapDBError("lock parent message for tool arguments", ctx, err)
	}
	tools, ok := parent.Tools.([]any)
	if !ok {
		return nil, nil, referenceError("update tool arguments", "parent message has no tools array")
	}
	updatedTools := make([]any, len(tools))
	for index, item := range tools {
		object, isObject := item.(map[string]any)
		if !isObject {
			updatedTools[index] = item
			continue
		}
		copied := make(map[string]any, len(object)+1)
		for key, value := range object {
			copied[key] = value
		}
		if id, _ := copied["id"].(string); id == toolCallID {
			copied["arguments"] = args
		}
		updatedTools[index] = copied
	}
	encodedTools, err := encodeJSONValueArg(updatedTools)
	if err != nil {
		return nil, nil, invalidInputError("update tool arguments", err.Error())
	}
	updateParentBuilder := &queryBuilder{}
	toolsExpr := updateParentBuilder.add(encodedTools)
	updateParentID := updateParentBuilder.add(parent.ID)
	updateParentScope := s.messageOwnershipSQL(updateParentBuilder)
	updatedParent, err := scanMessage(tx.QueryRowContext(ctx,
		fmt.Sprintf(`UPDATE messages SET tools = %s::jsonb WHERE messages.id = %s AND %s RETURNING %s`,
			toolsExpr, updateParentID, updateParentScope, messageColumns),
		updateParentBuilder.args...,
	))
	if err != nil {
		return nil, nil, mapDBError("update parent tools", ctx, err)
	}
	updatePluginBuilder := &queryBuilder{}
	argsExpr := updatePluginBuilder.add(args)
	pluginIDExpr := updatePluginBuilder.add(pluginID)
	updatePluginScope := bPluginScope(updatePluginBuilder, s.userID, s.workspaceID)
	updatedPlugin, err := scanPluginRow(tx.QueryRowContext(ctx,
		fmt.Sprintf(`UPDATE message_plugins SET arguments = %s WHERE message_plugins.id = %s AND %s RETURNING %s`,
			argsExpr, pluginIDExpr, updatePluginScope, messagePluginReturningColumns),
		updatePluginBuilder.args...,
	))
	if err != nil {
		return nil, nil, mapDBError("update tool plugin arguments", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, mapDBError("commit update tool arguments", ctx, err)
	}
	return updatedParent, updatedPlugin, nil
}

// UpdateMessageGroupMetadata merges top-level metadata keys into one visible
// message_groups row and advances updated_at.
func (s *MessageStore) UpdateMessageGroupMetadata(
	ctx context.Context,
	groupID string,
	patch map[string]any,
) (*MessageGroupRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("update message group metadata", ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(groupID) == "" {
		return nil, invalidInputError("update message group metadata", "message_group_id is required")
	}
	if patch == nil {
		return nil, invalidInputError("update message group metadata", "metadata is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update message group metadata transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	lockBuilder := &queryBuilder{}
	groupExpr := lockBuilder.add(groupID)
	groupScope := lockBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
	var rawMetadata []byte
	lockQuery := fmt.Sprintf(
		`SELECT metadata FROM message_groups WHERE message_groups.id = %s AND %s FOR UPDATE`,
		groupExpr, groupScope,
	)
	err = tx.QueryRowContext(ctx, lockQuery, lockBuilder.args...).Scan(&rawMetadata)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update message group metadata", ErrMessageGroupNotFound, "message group is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("lock message group metadata", ctx, err)
	}
	existing, err := decodeJSONObject(rawMetadata)
	if err != nil {
		return nil, mapDBError("decode message group metadata", ctx, err)
	}
	merged := make(map[string]any, len(existing)+len(patch))
	for key, value := range existing {
		merged[key] = value
	}
	for key, value := range coreSanitizeJSONValue(patch).(map[string]any) {
		merged[key] = value
	}
	encoded, err := encodeJSONObjectArg(merged)
	if err != nil {
		return nil, invalidInputError("update message group metadata", err.Error())
	}
	updateBuilder := &queryBuilder{}
	metadataExpr := updateBuilder.add(encoded)
	nowExpr := updateBuilder.add(s.now())
	updateID := updateBuilder.add(groupID)
	updateScope := updateBuilder.messageGroupScopeSQL(s.userID, s.workspaceID)
	query := fmt.Sprintf(
		`UPDATE message_groups SET metadata = %s::jsonb, updated_at = %s
		WHERE message_groups.id = %s AND %s RETURNING %s`,
		metadataExpr, nowExpr, updateID, updateScope, messageGroupReturningColumns,
	)
	rec, err := scanMessageGroup(tx.QueryRowContext(ctx, query, updateBuilder.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, messageStoreError("update message group metadata", ErrMessageGroupNotFound, "message group is missing or outside scope")
	}
	if err != nil {
		return nil, mapDBError("update message group metadata", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update message group metadata", ctx, err)
	}
	return rec, nil
}

// DeleteMessageQuery removes one message_queries row in caller scope.
func (s *MessageStore) DeleteMessageQuery(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete message query", ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(id) == "" {
		return 0, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := b.workspaceScopeQualified("message_queries", s.userID, s.workspaceID, false, false, false)
	query := fmt.Sprintf(
		`DELETE FROM message_queries WHERE message_queries.id = %s::uuid AND %s`,
		idExpr, scope,
	)
	result, err := s.db.ExecContext(ctx, query, b.args...)
	if err != nil {
		return 0, mapDBError("delete message query", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete message query", ctx, err)
	}
	return affected, nil
}

func (s *MessageStore) hardDeleteMessagesWhere(
	ctx context.Context,
	op string,
	buildWhere func(b *queryBuilder) string,
) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	where := buildWhere(b)
	query := fmt.Sprintf(`SELECT messages.id FROM messages WHERE %s FOR UPDATE`, where)
	deletedIDs, err := queryStringIDsTx(ctx, tx, op, query, b.args...)
	if err != nil {
		return 0, err
	}
	if len(deletedIDs) == 0 {
		return 0, nil
	}
	cascade, err := ftsoutbox.CollectCascadeTx(ctx, tx, ftsoutbox.CascadeSeed{MessageIDs: deletedIDs})
	if err != nil {
		return 0, mapDBError("collect "+op+" cascade", ctx, err)
	}
	deleteBuilder := &queryBuilder{}
	idPlaceholders := addStringPlaceholders(deleteBuilder, deletedIDs)
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM messages WHERE messages.id IN (%s)`, idPlaceholders),
		deleteBuilder.args...,
	); err != nil {
		return 0, mapDBError(op, ctx, err)
	}
	if err := enqueueMessageIDsTx(ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive); err != nil {
		return 0, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID,
		core.TrashResourceTypeMessage, deletedIDs,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit "+op, ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// RemoveMessagesByAssistant hard-deletes visible messages for a resolved
// assistant context (baseline MessageModel.deleteMessagesBySession with agent).
func (s *MessageStore) RemoveMessagesByAssistant(
	ctx context.Context,
	agentID, sessionID, topicID, groupID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("remove messages by assistant", ctx); err != nil {
		return 0, err
	}
	agentID = normalizeMessageRef(agentID)
	sessionID = normalizeMessageRef(sessionID)
	topicID = normalizeMessageRef(topicID)
	groupID = normalizeMessageRef(groupID)
	return s.hardDeleteMessagesWhere(ctx, "remove messages by assistant", func(b *queryBuilder) string {
		conditions := []string{s.messageOwnershipSQL(b)}
		if topicID != nil {
			conditions = append(conditions, "messages.topic_id = "+b.add(*topicID))
		} else {
			conditions = append(conditions, "messages.topic_id IS NULL")
			if agentID != nil {
				parts := []string{"messages.agent_id = " + b.add(*agentID)}
				if sessionID != nil {
					parts = append(parts, fmt.Sprintf(
						"(messages.agent_id IS NULL AND messages.session_id = %s)", b.add(*sessionID),
					))
				}
				parts = append(parts, fmt.Sprintf(
					`(messages.agent_id IS NULL AND messages.session_id IS NULL AND messages.group_id IS NULL AND messages.topic_id IS NULL AND EXISTS (SELECT 1 FROM agents WHERE agents.id = %s AND agents.slug = 'inbox' AND %s))`,
					b.add(*agentID), b.agentScopeSQL(s.userID, s.workspaceID),
				))
				conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
			} else {
				conditions = append(conditions, sessionMatchMessageSQL("messages.session_id", b, sessionID))
			}
		}
		conditions = append(conditions, messageMatchSQL("messages.group_id", b, groupID))
		return strings.Join(conditions, " AND ")
	})
}

// RemoveMessagesByGroup hard-deletes visible messages of a group/topic.
func (s *MessageStore) RemoveMessagesByGroup(
	ctx context.Context,
	groupID string,
	topicID *string,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("remove messages by group", ctx); err != nil {
		return 0, err
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return 0, invalidInputError("remove messages by group", "group id is required")
	}
	topicID = normalizeMessageRef(topicID)
	return s.hardDeleteMessagesWhere(ctx, "remove messages by group", func(b *queryBuilder) string {
		conditions := []string{
			s.messageOwnershipSQL(b),
			"messages.group_id = " + b.add(groupID),
			messageMatchSQL("messages.topic_id", b, topicID),
		}
		return strings.Join(conditions, " AND ")
	})
}
