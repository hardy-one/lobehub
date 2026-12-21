package store

import (
	"context"
	"database/sql"

	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

type messageTreeRow struct {
	ID        string
	ParentID  *string
	Role      string
	Content   *string
	Tools     any
	TopicID   *string
	ProjectID *string
}

func scanMessageTreeRows(rows *sql.Rows) ([]messageTreeRow, error) {
	result := make([]messageTreeRow, 0)
	for rows.Next() {
		var (
			row       messageTreeRow
			parentID  sql.NullString
			content   sql.NullString
			toolsRaw  []byte
			topicID   sql.NullString
			projectID sql.NullString
		)
		if err := rows.Scan(
			&row.ID, &parentID, &row.Role, &content, &toolsRaw, &topicID, &projectID,
		); err != nil {
			return nil, err
		}
		tools, err := decodeJSONValue(toolsRaw)
		if err != nil {
			return nil, err
		}
		row.ParentID = nullableString(parentID)
		row.Content = nullableString(content)
		row.Tools = tools
		row.TopicID = nullableString(topicID)
		row.ProjectID = nullableString(projectID)
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *MessageStore) loadMessageTreeRows(
	ctx context.Context,
	q dbTX,
	op string,
	ids []string,
	withProject bool,
) ([]messageTreeRow, error) {
	if len(ids) == 0 {
		return []messageTreeRow{}, nil
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	projectColumn := "NULL::text AS project_id"
	join := ""
	if withProject {
		topicScope := b.topicFenceSQL(s.userID, s.workspaceID)
		projectColumn = "topics.project_id"
		join = fmt.Sprintf(" LEFT JOIN topics ON topics.id = messages.topic_id AND %s", topicScope)
	}
	query := fmt.Sprintf(`
		SELECT messages.id, messages.parent_id, messages.role, messages.content,
			messages.tools, messages.topic_id, %s
		FROM messages%s
		WHERE messages.id IN (%s) AND %s
		ORDER BY messages.created_at ASC, messages.id ASC`,
		projectColumn, join, strings.Join(placeholders, ", "), scope,
	)
	rows, err := q.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result, err := scanMessageTreeRows(rows)
	if err != nil {
		return nil, mapDBError("scan message row", ctx, err)
	}
	return result, nil
}

func (s *MessageStore) companionMessageIDs(
	ctx context.Context,
	q dbTX,
	op string,
	requested []messageTreeRow,
) (map[string]string, []string, error) {
	toolOwners := make(map[string]string)
	for _, row := range requested {
		for _, toolID := range core.ExtractMessageToolCallIDs(row.Tools) {
			toolOwners[toolID] = row.ID
		}
	}
	if len(toolOwners) == 0 {
		return map[string]string{}, nil, nil
	}
	toolIDs := make([]string, 0, len(toolOwners))
	for toolID := range toolOwners {
		toolIDs = append(toolIDs, toolID)
	}
	requestedIDs := make(map[string]struct{}, len(requested))
	for _, row := range requested {
		requestedIDs[row.ID] = struct{}{}
	}
	b := &queryBuilder{}
	scope := b.pluginScopeSQL(s.userID, s.workspaceID)
	placeholders := make([]string, len(toolIDs))
	for i, toolID := range toolIDs {
		placeholders[i] = b.add(toolID)
	}
	query := fmt.Sprintf(
		`SELECT id, tool_call_id FROM message_plugins WHERE message_plugins.tool_call_id IN (%s) AND %s`,
		strings.Join(placeholders, ", "), scope,
	)
	rows, err := q.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, nil, mapDBError(op+" tool companions", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	companionOwner := make(map[string]string)
	companionIDs := make([]string, 0)
	seen := make(map[string]struct{})
	for rows.Next() {
		var (
			messageID  string
			toolCallID sql.NullString
		)
		if scanErr := rows.Scan(&messageID, &toolCallID); scanErr != nil {
			return nil, nil, mapDBError("scan message plugin companion", ctx, scanErr)
		}
		if !toolCallID.Valid {
			continue
		}
		owner, ok := toolOwners[toolCallID.String]
		if !ok {
			continue
		}
		if _, isRequested := requestedIDs[messageID]; isRequested {
			continue
		}
		if _, duplicate := seen[messageID]; duplicate {
			continue
		}
		seen[messageID] = struct{}{}
		companionOwner[messageID] = owner
		companionIDs = append(companionIDs, messageID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, mapDBError("iterate message plugin companions", ctx, err)
	}
	return companionOwner, companionIDs, nil
}

func computeFinalAncestors(
	parentMap map[string]*string,
	deleteSet map[string]struct{},
) map[string]*string {
	result := make(map[string]*string, len(deleteSet))
	visiting := make(map[string]struct{})
	var findFinalAncestor func(id string) *string
	findFinalAncestor = func(id string) *string {
		if ancestor, ok := result[id]; ok {
			return ancestor
		}
		if _, cycle := visiting[id]; cycle {
			result[id] = nil
			return nil
		}
		visiting[id] = struct{}{}
		defer delete(visiting, id)
		parentID, ok := parentMap[id]
		if !ok || parentID == nil {
			result[id] = nil
			return nil
		}
		if _, alsoDeleted := deleteSet[*parentID]; !alsoDeleted {
			ancestor := *parentID
			result[id] = &ancestor
			return &ancestor
		}
		ancestor := findFinalAncestor(*parentID)
		result[id] = ancestor
		return ancestor
	}
	for id := range deleteSet {
		findFinalAncestor(id)
	}
	return result
}

func (s *MessageStore) reparentChildrenToAncestor(
	ctx context.Context,
	tx *sql.Tx,
	scopeOp string,
	parentID string,
	newParentID *string,
	childFilter func(b *queryBuilder, scope string) string,
) error {
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	setParentExpr := b.add(nullableStringArg(newParentID))
	filter := childFilter(b, scope)
	query := fmt.Sprintf(
		`UPDATE messages SET parent_id = %s WHERE %s AND messages.parent_id = %s`,
		setParentExpr, filter, b.add(parentID),
	)
	if _, err := tx.ExecContext(ctx, query, b.args...); err != nil {
		return mapDBError(scopeOp, ctx, err)
	}
	return nil
}

// Delete hard-deletes one visible live message following MessageModel.deleteMessage:
// its live children are re-parented onto its parent, and tool-result
// companion rows referenced by messages.tools are deleted with it. The deleted
// message's parent_id FK ON DELETE SET NULL is harmless because children were
// re-parented first. Branch snapshots and topic usage recompute are out of
// scope (see README).
func (s *MessageStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete message", ctx); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete message transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	requested, err := s.loadMessageTreeRows(ctx, tx, "delete message", []string{id}, false)
	if err != nil {
		return 0, err
	}
	if len(requested) == 0 {
		return 0, nil
	}
	target := requested[0]

	reparentBuilder := &queryBuilder{}
	reparentScope := s.messageOwnershipSQL(reparentBuilder)
	parentExpr := reparentBuilder.add(nullableStringArg(target.ParentID))
	targetExpr := reparentBuilder.add(id)
	reparentQuery := fmt.Sprintf(
		`UPDATE messages SET parent_id = %s WHERE %s AND messages.parent_id = %s`,
		parentExpr, reparentScope, targetExpr,
	)
	if _, err := tx.ExecContext(ctx, reparentQuery, reparentBuilder.args...); err != nil {
		return 0, mapDBError("reparent message children", ctx, err)
	}

	_, companionIDs, err := s.companionMessageIDs(ctx, tx, "delete message", requested)
	if err != nil {
		return 0, err
	}
	deleteIDs := make([]string, 0, len(companionIDs)+1)
	deleteIDs = append(deleteIDs, id)
	deleteIDs = append(deleteIDs, companionIDs...)

	deleteBuilder := &queryBuilder{}
	deleteScope := s.messageOwnershipSQL(deleteBuilder)
	placeholders := make([]string, len(deleteIDs))
	for i, messageID := range deleteIDs {
		placeholders[i] = deleteBuilder.add(messageID)
	}
	deleteQuery := fmt.Sprintf(
		`DELETE FROM messages WHERE %s AND messages.id IN (%s)`,
		deleteScope, strings.Join(placeholders, ", "),
	)
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{MessageIDs: deleteIDs},
	)
	if err != nil {
		return 0, mapDBError("collect message delete cascade", ctx, err)
	}
	deletedIDs, err := queryStringIDsTx(
		ctx, tx, "delete message", deleteQuery+" RETURNING id", deleteBuilder.args...,
	)
	if err != nil {
		return 0, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, "delete message", s.userID, s.workspaceID,
		core.TrashResourceTypeMessage, deletedIDs,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete message", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// DeleteMany hard-deletes the visible live messages among ids following
// MessageModel.deleteMessages: children of deleted nodes are re-parented to the
// nearest surviving ancestor (nodes also being deleted collapse to their final
// ancestor), and only visible rows are removed. Tool companions are not pulled
// in, matching the baseline batch path.
func (s *MessageStore) DeleteMany(ctx context.Context, ids []string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete messages", ctx); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	uniqueIDs := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete messages transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	toDelete, err := s.loadMessageTreeRows(ctx, tx, "delete messages", uniqueIDs, false)
	if err != nil {
		return 0, err
	}
	if len(toDelete) == 0 {
		return 0, nil
	}
	parentMap := make(map[string]*string, len(toDelete))
	deleteSet := make(map[string]struct{}, len(toDelete))
	deleteIDs := make([]string, 0, len(toDelete))
	for _, row := range toDelete {
		parentMap[row.ID] = row.ParentID
		deleteSet[row.ID] = struct{}{}
		deleteIDs = append(deleteIDs, row.ID)
	}
	finalAncestors := computeFinalAncestors(parentMap, deleteSet)

	childBuilder := &queryBuilder{}
	childScope := s.messageOwnershipSQL(childBuilder)
	rawIDs := make([]string, len(uniqueIDs))
	for i, messageID := range uniqueIDs {
		rawIDs[i] = childBuilder.add(messageID)
	}
	childQuery := fmt.Sprintf(`
		SELECT messages.id, messages.parent_id FROM messages
		WHERE %s AND messages.parent_id IN (%s) AND messages.id NOT IN (%s)
		ORDER BY messages.created_at ASC, messages.id ASC`,
		childScope, strings.Join(rawIDs, ", "), strings.Join(rawIDs, ", "),
	)
	rows, err := tx.QueryContext(ctx, childQuery, childBuilder.args...)
	if err != nil {
		return 0, mapDBError("query message children", ctx, err)
	}
	type childLink struct {
		id       string
		parentID *string
	}
	children := make([]childLink, 0)
	for rows.Next() {
		var (
			childID  string
			parentID sql.NullString
		)
		if scanErr := rows.Scan(&childID, &parentID); scanErr != nil {
			_ = rows.Close()
			return 0, mapDBError("scan message child", ctx, scanErr)
		}
		children = append(children, childLink{id: childID, parentID: nullableString(parentID)})
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		_ = rows.Close()
		return 0, mapDBError("iterate message children", ctx, rowsErr)
	}
	_ = rows.Close()

	for _, child := range children {
		var newParent *string
		if child.parentID != nil {
			newParent = finalAncestors[*child.parentID]
		}
		updateBuilder := &queryBuilder{}
		updateScope := s.messageOwnershipSQL(updateBuilder)
		parentExpr := updateBuilder.add(nullableStringArg(newParent))
		childExpr := updateBuilder.add(child.id)
		updateQuery := fmt.Sprintf(
			`UPDATE messages SET parent_id = %s WHERE %s AND messages.id = %s`,
			parentExpr, updateScope, childExpr,
		)
		if _, updateErr := tx.ExecContext(ctx, updateQuery, updateBuilder.args...); updateErr != nil {
			return 0, mapDBError("reparent message child", ctx, updateErr)
		}
	}

	deleteBuilder := &queryBuilder{}
	deleteScope := s.messageOwnershipSQL(deleteBuilder)
	placeholders := make([]string, len(deleteIDs))
	for i, messageID := range deleteIDs {
		placeholders[i] = deleteBuilder.add(messageID)
	}
	deleteQuery := fmt.Sprintf(
		`DELETE FROM messages WHERE %s AND messages.id IN (%s)`,
		deleteScope, strings.Join(placeholders, ", "),
	)
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{MessageIDs: deleteIDs},
	)
	if err != nil {
		return 0, mapDBError("collect messages delete cascade", ctx, err)
	}
	deletedIDs, err := queryStringIDsTx(
		ctx, tx, "delete messages", deleteQuery+" RETURNING id", deleteBuilder.args...,
	)
	if err != nil {
		return 0, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, "delete messages", s.userID, s.workspaceID,
		core.TrashResourceTypeMessage, deletedIDs,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete messages", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// DeleteAll hard-deletes every live message visible in caller scope, matching
// MessageModel.deleteAllMessages (ownership scope; workspace mode therefore
// spans visible workspace messages, with the upper-layer role guard left out).
func (s *MessageStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete all messages", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	scope := s.messageOwnershipSQL(b)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin delete all messages transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	deletedIDs, err := queryStringIDsTx(
		ctx, tx, "delete all messages",
		fmt.Sprintf(`SELECT id FROM messages WHERE %s FOR UPDATE`, scope), b.args...,
	)
	if err != nil {
		return 0, err
	}
	if len(deletedIDs) > 0 {
		cascade, cascadeErr := ftsoutbox.CollectCascadeTx(
			ctx, tx, ftsoutbox.CascadeSeed{MessageIDs: deletedIDs},
		)
		if cascadeErr != nil {
			return 0, mapDBError("collect delete all message cascade", ctx, cascadeErr)
		}
		if _, deleteErr := tx.ExecContext(
			ctx,
			fmt.Sprintf(`DELETE FROM messages WHERE %s`, scope),
			b.args...,
		); deleteErr != nil {
			return 0, mapDBError("delete all messages", ctx, deleteErr)
		}
		if err := enqueueMessageIDsTx(
			ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
		); err != nil {
			return 0, err
		}
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, "delete all messages", s.userID, s.workspaceID,
		core.TrashResourceTypeMessage, deletedIDs,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit delete all messages", ctx, err)
	}
	return int64(len(deletedIDs)), nil
}

// SoftDelete moves the visible live messages among ids to the recycle bin
// following MessageModel.softDeleteMessages: tool-result companions are pulled
// in, live children are re-parented onto the nearest surviving ancestor, and
// the stamped rows carry deleted_at plus is_deleted = true. The returned entries
// record the child ids re-parented away from each row so Restore can splice
// them back.
func (s *MessageStore) SoftDelete(
	ctx context.Context,
	ids []string,
	opts MessageSoftDeleteOptions,
) ([]*SoftDeletedMessage, error) {
	const op = "soft delete messages"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*SoftDeletedMessage{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	entries, err := s.softDeleteTx(ctx, tx, op, ids, opts)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return entries, nil
}

func (s *MessageStore) softDeleteTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
	opts MessageSoftDeleteOptions,
) ([]*SoftDeletedMessage, error) {
	requested, err := s.loadMessageTreeRows(ctx, tx, "soft delete messages", ids, true)
	if err != nil {
		return nil, err
	}
	if len(requested) == 0 {
		return []*SoftDeletedMessage{}, nil
	}
	companionOwner, companionIDs, err := s.companionMessageIDs(
		ctx, tx, "soft delete messages", requested,
	)
	if err != nil {
		return nil, err
	}
	var companions []messageTreeRow
	if len(companionIDs) > 0 {
		companions, err = s.loadMessageTreeRows(
			ctx, tx, "soft delete messages", companionIDs, true,
		)
		if err != nil {
			return nil, err
		}
	}
	toDelete := make([]messageTreeRow, 0, len(requested)+len(companions))
	toDelete = append(toDelete, requested...)
	seenCompanion := make(map[string]struct{}, len(companions))
	for _, companion := range companions {
		if _, ok := companionOwner[companion.ID]; !ok {
			continue
		}
		if _, duplicate := seenCompanion[companion.ID]; duplicate {
			continue
		}
		seenCompanion[companion.ID] = struct{}{}
		toDelete = append(toDelete, companion)
	}

	parentMap := make(map[string]*string, len(toDelete))
	deleteSet := make(map[string]struct{}, len(toDelete))
	deleteIDs := make([]string, 0, len(toDelete))
	for _, row := range toDelete {
		parentMap[row.ID] = row.ParentID
		deleteSet[row.ID] = struct{}{}
		deleteIDs = append(deleteIDs, row.ID)
	}
	finalAncestors := computeFinalAncestors(parentMap, deleteSet)

	childBuilder := &queryBuilder{}
	childScope := s.messageOwnershipSQL(childBuilder)
	childPlaceholders := make([]string, len(deleteIDs))
	for i, messageID := range deleteIDs {
		childPlaceholders[i] = childBuilder.add(messageID)
	}
	childQuery := fmt.Sprintf(`
		SELECT messages.id, messages.parent_id FROM messages
		WHERE %s AND messages.parent_id IN (%s) AND messages.id NOT IN (%s)
		ORDER BY messages.created_at ASC, messages.id ASC`,
		childScope, strings.Join(childPlaceholders, ", "), strings.Join(childPlaceholders, ", "),
	)
	rows, err := tx.QueryContext(ctx, childQuery, childBuilder.args...)
	if err != nil {
		return nil, mapDBError("query soft delete children", ctx, err)
	}
	type childLink struct {
		id       string
		parentID string
	}
	children := make([]childLink, 0)
	for rows.Next() {
		var (
			childID  string
			parentID sql.NullString
		)
		if scanErr := rows.Scan(&childID, &parentID); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError("scan soft delete child", ctx, scanErr)
		}
		if parentID.Valid {
			children = append(children, childLink{id: childID, parentID: parentID.String})
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		_ = rows.Close()
		return nil, mapDBError("iterate soft delete children", ctx, rowsErr)
	}
	_ = rows.Close()
	childIDsByParent := make(map[string][]string)
	for _, child := range children {
		childIDsByParent[child.parentID] = append(childIDsByParent[child.parentID], child.id)
		updateBuilder := &queryBuilder{}
		updateScope := s.messageOwnershipSQL(updateBuilder)
		parentExpr := updateBuilder.add(nullableStringArg(finalAncestors[child.parentID]))
		childExpr := updateBuilder.add(child.id)
		updateQuery := fmt.Sprintf(
			`UPDATE messages SET parent_id = %s WHERE %s AND messages.id = %s`,
			parentExpr, updateScope, childExpr,
		)
		if _, updateErr := tx.ExecContext(ctx, updateQuery, updateBuilder.args...); updateErr != nil {
			return nil, mapDBError("reparent soft delete child", ctx, updateErr)
		}
	}

	stamp := opts.DeletedAt
	if stamp.IsZero() {
		stamp = s.now()
	}
	stampBuilder := &queryBuilder{}
	stampScope := s.messageOwnershipSQL(stampBuilder)
	deletedAtExpr := stampBuilder.add(stamp)
	stampPlaceholders := make([]string, len(deleteIDs))
	for i, messageID := range deleteIDs {
		stampPlaceholders[i] = stampBuilder.add(messageID)
	}
	stampQuery := fmt.Sprintf(
		`UPDATE messages SET deleted_at = %s, is_deleted = true WHERE %s AND messages.id IN (%s)`,
		deletedAtExpr, stampScope, strings.Join(stampPlaceholders, ", "),
	)
	if _, err := tx.ExecContext(ctx, stampQuery, stampBuilder.args...); err != nil {
		return nil, mapDBError("soft delete messages", ctx, err)
	}

	entries := make([]*SoftDeletedMessage, 0, len(toDelete))
	for _, row := range toDelete {
		var ownerID *string
		isCompanion := false
		if owner, ok := companionOwner[row.ID]; ok {
			ownerCopy := owner
			ownerID = &ownerCopy
			isCompanion = true
		}
		entries = append(entries, &SoftDeletedMessage{
			ID:          row.ID,
			ParentID:    row.ParentID,
			TopicID:     row.TopicID,
			ProjectID:   row.ProjectID,
			Role:        row.Role,
			Content:     row.Content,
			OwnerID:     ownerID,
			IsCompanion: isCompanion,
			ChildIDs:    childIDsByParent[row.ID],
		})
	}
	rootTrashIDs := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsCompanion {
			continue
		}
		trashEntry := trashEntry{
			ResourceType: core.TrashResourceTypeMessage,
			ResourceID:   entry.ID,
			Title:        core.TrashMessageTitle(entry.Content),
			Meta:         messageTrashMeta(entry),
			ProjectID:    entry.ProjectID,
		}
		root, registerErr := registerTrashRootTx(
			ctx, tx, op, s.userID, s.workspaceID, trashEntry, stamp,
		)
		if registerErr != nil {
			return nil, registerErr
		}
		rootTrashIDs[entry.ID] = root.ID
	}
	for _, entry := range entries {
		if !entry.IsCompanion || entry.OwnerID == nil {
			continue
		}
		rootID, ok := rootTrashIDs[*entry.OwnerID]
		if !ok {
			continue
		}
		childEntry := trashEntry{
			ResourceType: core.TrashResourceTypeMessage,
			ResourceID:   entry.ID,
			Title:        core.TrashMessageTitle(entry.Content),
			Meta:         messageTrashMeta(entry),
			ProjectID:    entry.ProjectID,
		}
		if childErr := registerTrashChildTx(
			ctx, tx, op, s.userID, s.workspaceID, rootID, childEntry, stamp,
		); childErr != nil {
			return nil, childErr
		}
	}
	return entries, nil
}

func messageTrashMeta(entry *SoftDeletedMessage) map[string]any {
	childIDs := make([]string, len(entry.ChildIDs))
	copy(childIDs, entry.ChildIDs)
	messageTree := map[string]any{"childIds": childIDs}
	if entry.ParentID != nil {
		messageTree["parentId"] = *entry.ParentID
	} else {
		messageTree["parentId"] = nil
	}
	meta := map[string]any{
		"role":        entry.Role,
		"messageTree": messageTree,
	}
	if entry.TopicID != nil {
		meta["parentTitle"] = *entry.TopicID
	}
	if entry.OwnerID != nil {
		meta["ownerId"] = *entry.OwnerID
	}
	return meta
}

// Restore brings trashed messages back by clearing deleted_at and is_deleted
// to NULL (baseline restoreStamp) and re-parents each entry's recorded child
// ids back onto it. Rows outside the caller's trash scope (workspace/user
// match, visitor exclusion) or not stamped are untouched.
func (s *MessageStore) Restore(
	ctx context.Context,
	entries []RestoreMessageEntry,
) ([]*MessageRecord, error) {
	const op = "restore messages"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return []*MessageRecord{}, nil
	}
	uniqueIDs := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if entry.ID == "" {
			continue
		}
		if _, ok := seen[entry.ID]; ok {
			continue
		}
		seen[entry.ID] = struct{}{}
		uniqueIDs = append(uniqueIDs, entry.ID)
	}
	if len(uniqueIDs) == 0 {
		return []*MessageRecord{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.restoreTx(ctx, tx, op, entries, uniqueIDs)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

func (s *MessageStore) restoreTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	entries []RestoreMessageEntry,
	uniqueIDs []string,
) ([]*MessageRecord, error) {
	b := &queryBuilder{}
	scope := s.messageTrashScopeSQL(b)
	placeholders := make([]string, len(uniqueIDs))
	for i, id := range uniqueIDs {
		placeholders[i] = b.add(id)
	}
	query := fmt.Sprintf(
		`UPDATE messages SET deleted_at = NULL, is_deleted = NULL WHERE %s AND messages.id IN (%s) AND messages.is_deleted IS TRUE RETURNING %s`,
		scope, strings.Join(placeholders, ", "), messageColumns,
	)
	rows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("restore messages", ctx, err)
	}
	restored, err := scanMessageRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError("scan restored message", ctx, err)
	}
	if len(restored) == 0 {
		return []*MessageRecord{}, nil
	}
	byID := make(map[string]*MessageRecord, len(restored))
	for _, rec := range restored {
		byID[rec.ID] = rec
	}

	for _, entry := range entries {
		if _, ok := byID[entry.ID]; !ok || len(entry.ChildIDs) == 0 {
			continue
		}
		childBuilder := &queryBuilder{}
		childScope := s.messageTrashScopeSQL(childBuilder)
		parentExpr := childBuilder.add(entry.ID)
		childPlaceholders := make([]string, len(entry.ChildIDs))
		for i, childID := range entry.ChildIDs {
			childPlaceholders[i] = childBuilder.add(childID)
		}
		childQuery := fmt.Sprintf(
			`UPDATE messages SET parent_id = %s WHERE %s AND messages.id IN (%s)`,
			parentExpr, childScope, strings.Join(childPlaceholders, ", "),
		)
		if _, err := tx.ExecContext(ctx, childQuery, childBuilder.args...); err != nil {
			return nil, mapDBError("reparent restored message children", ctx, err)
		}
	}
	restoredIDs := make([]string, len(restored))
	for i, rec := range restored {
		restoredIDs[i] = rec.ID
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeMessage, restoredIDs,
	); err != nil {
		return nil, err
	}
	result := make([]*MessageRecord, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		if rec, ok := byID[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

// FindTrashedByIDs returns the trashed messages among ids in caller trash
// scope, preserving input order and deduplicating ids.
func (s *MessageStore) FindTrashedByIDs(
	ctx context.Context,
	ids []string,
) ([]*MessageRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find trashed messages", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*MessageRecord{}, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	b := &queryBuilder{}
	scope := s.messageTrashScopeSQL(b)
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = b.add(id)
	}
	query := fmt.Sprintf(
		`SELECT %s FROM messages WHERE %s AND messages.id IN (%s) AND messages.is_deleted IS TRUE`,
		messageColumns, scope, strings.Join(placeholders, ", "),
	)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find trashed messages", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanMessageRows(rows)
	if err != nil {
		return nil, mapDBError("scan message row", ctx, err)
	}
	found := make(map[string]*MessageRecord, len(records))
	for _, rec := range records {
		found[rec.ID] = rec
	}
	result := make([]*MessageRecord, 0, len(found))
	for _, id := range unique {
		if rec, ok := found[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

// Purge permanently deletes trashed messages in caller trash scope and returns
// the removed ids. Live rows are never touched (is_deleted IS TRUE guard);
// foreign keys cascade.
func (s *MessageStore) Purge(ctx context.Context, ids []string) ([]string, error) {
	const op = "purge messages"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []string{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	removed, err := s.purgeTx(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return removed, nil
}

func (s *MessageStore) purgeTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
) ([]string, error) {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	b := &queryBuilder{}
	scope := s.messageTrashScopeSQL(b)
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = b.add(id)
	}
	query := fmt.Sprintf(
		`SELECT messages.id FROM messages WHERE %s AND messages.id IN (%s) AND messages.is_deleted IS TRUE FOR UPDATE`,
		scope, strings.Join(placeholders, ", "),
	)
	removed, err := queryStringIDsTx(ctx, tx, op, query, b.args...)
	if err != nil {
		return nil, err
	}
	if len(removed) == 0 {
		return []string{}, nil
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{MessageIDs: removed},
	)
	if err != nil {
		return nil, mapDBError("collect purge message cascade", ctx, err)
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeMessage, removed,
	); err != nil {
		return nil, err
	}
	deleteBuilder := &queryBuilder{}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM messages WHERE `+addTextInClause(deleteBuilder, "id", removed),
		deleteBuilder.args...); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	return removed, nil
}
