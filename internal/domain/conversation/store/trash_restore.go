package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func loadTrashRootsForUpdateTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	userID string,
	workspaceID string,
	role string,
	ids []string,
) ([]*TrashItemRecord, error) {
	if len(ids) == 0 {
		return []*TrashItemRecord{}, nil
	}
	types := core.ConversationTrashResourceTypes()
	b := &queryBuilder{}
	conditions := []string{
		addUUIDInClause(b, "trash_items.id", ids),
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		trashManageScopeSQL(b, userID, workspaceID, role),
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		FOR UPDATE`, trashItemColumns, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapDBError(op+" load roots", ctx, err)
	}
	records, err := scanTrashItemRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError(op+" scan roots", ctx, err)
	}
	byID := make(map[string]*TrashItemRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	ordered := make([]*TrashItemRecord, 0, len(byID))
	for _, id := range ids {
		if rec, ok := byID[id]; ok {
			ordered = append(ordered, rec)
		}
	}
	if len(ordered) != len(ids) {
		return nil, trashItemNotFoundStoreError(op, "one or more trash items are missing or outside scope")
	}
	return ordered, nil
}

func removeTrashRootTx(ctx context.Context, tx dbTX, op, rootID string) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE trash_items SET root_id = NULL WHERE root_id = $1::uuid`, rootID,
	); err != nil {
		return mapDBError(op+" promote trash children", ctx, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM trash_items WHERE id = $1::uuid`, rootID,
	); err != nil {
		return mapDBError(op+" delete trash root", ctx, err)
	}
	return nil
}

func deleteTrashRegistryIDsTx(ctx context.Context, tx dbTX, op string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	b := &queryBuilder{}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM trash_items WHERE `+addUUIDInClause(b, "id", ids), b.args...,
	); err != nil {
		return mapDBError(op+" delete trash rows", ctx, err)
	}
	return nil
}

func messageTreeChildIDs(meta map[string]any) []string {
	if meta == nil {
		return nil
	}
	tree, ok := meta["messageTree"].(map[string]any)
	if !ok {
		return nil
	}
	switch values := tree["childIds"].(type) {
	case []string:
		out := make([]string, len(values))
		copy(out, values)
		return out
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func (s *TrashStore) existsTx(ctx context.Context, tx dbTX, op, query string, args ...any) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&exists); err != nil {
		return false, mapDBError(op, ctx, err)
	}
	return exists, nil
}

func (s *TrashStore) topicIsTrashedTx(
	ctx context.Context,
	tx dbTX,
	op string,
	topicID string,
) (bool, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		SELECT EXISTS (
			SELECT 1 FROM topics
			WHERE id = %s AND %s AND is_deleted IS TRUE
		)`, b.add(topicID), s.topicStore().trashScopeSQL(b))
	return s.existsTx(ctx, tx, op+" check trashed topic", query, b.args...)
}

func (s *TrashStore) topicIsLiveTx(
	ctx context.Context,
	tx dbTX,
	op string,
	topicID string,
) (bool, error) {
	b := &queryBuilder{}
	query := fmt.Sprintf(`
		SELECT EXISTS (
			SELECT 1 FROM topics
			WHERE id = %s AND %s
		)`, b.add(topicID), s.topicStore().ownershipSQL(b))
	return s.existsTx(ctx, tx, op+" check live topic", query, b.args...)
}

func (s *TrashStore) restoreTopicTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	b := &queryBuilder{}
	var agentID, groupID sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT agent_id, group_id FROM topics
		WHERE id = %s AND %s AND is_deleted IS TRUE`,
		b.add(item.ResourceID), s.topicStore().trashScopeSQL(b)), b.args...).
		Scan(&agentID, &groupID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, trashItemNotFoundStoreError(op, "topic is missing or no longer trashed")
	}
	if err != nil {
		return false, mapDBError(op+" load topic", ctx, err)
	}
	if agentID.Valid {
		ab := &queryBuilder{}
		agentScope := ab.workspaceScopeQualified("agents", s.userID, s.workspaceID, true, true, true)
		trashed, checkErr := s.existsTx(ctx, tx, op+" check trashed agent", fmt.Sprintf(`
			SELECT EXISTS (
				SELECT 1 FROM agents
				WHERE id = %s AND %s AND is_deleted IS TRUE
			)`, ab.add(agentID.String), agentScope), ab.args...)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
	}
	if groupID.Valid {
		gb := &queryBuilder{}
		groupScope := gb.workspaceScopeQualified("chat_groups", s.userID, s.workspaceID, true, true, true)
		trashed, checkErr := s.existsTx(ctx, tx, op+" check trashed group", fmt.Sprintf(`
			SELECT EXISTS (
				SELECT 1 FROM chat_groups
				WHERE id = %s AND %s AND is_deleted IS TRUE
			)`, gb.add(groupID.String), groupScope), gb.args...)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
	}
	restored, err := s.topicStore().restoreTx(ctx, tx, op, []string{item.ResourceID})
	if err != nil {
		return false, err
	}
	if len(restored) == 0 {
		return false, trashItemNotFoundStoreError(op, "topic could not be restored")
	}
	if err := removeTrashRootTx(ctx, tx, op, item.ID); err != nil {
		return false, err
	}
	return true, nil
}

func (s *TrashStore) restoreMessageTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	store := s.messageStore()
	b := &queryBuilder{}
	var topicID, parentID sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_id, parent_id FROM messages
		WHERE id = %s AND %s AND messages.is_deleted IS TRUE`,
		b.add(item.ResourceID), store.messageTrashScopeSQL(b)), b.args...).
		Scan(&topicID, &parentID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, trashItemNotFoundStoreError(op, "message is missing or no longer trashed")
	}
	if err != nil {
		return false, mapDBError(op+" load message", ctx, err)
	}
	if topicID.Valid {
		trashed, checkErr := s.topicIsTrashedTx(ctx, tx, op, topicID.String)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
	}
	if parentID.Valid {
		pb := &queryBuilder{}
		trashed, checkErr := s.existsTx(ctx, tx, op+" check trashed parent message", fmt.Sprintf(`
			SELECT EXISTS (
				SELECT 1 FROM messages
				WHERE id = %s AND %s AND messages.is_deleted IS TRUE
			)`, pb.add(parentID.String), store.messageTrashScopeSQL(pb)), pb.args...)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
	}

	cb := &queryBuilder{}
	childConditions := []string{
		"trash_items.root_id = " + cb.add(item.ID) + "::uuid",
		"trash_items.resource_type = " + cb.add(core.TrashResourceTypeMessage),
		trashItemScopeSQL(cb, s.userID, s.workspaceID),
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		ORDER BY trash_items.created_at ASC, trash_items.id ASC`,
		trashItemColumns, strings.Join(childConditions, " AND ")), cb.args...)
	if err != nil {
		return false, mapDBError(op+" load message children", ctx, err)
	}
	children, err := scanTrashItemRows(rows)
	_ = rows.Close()
	if err != nil {
		return false, mapDBError(op+" scan message children", ctx, err)
	}

	entries := make([]RestoreMessageEntry, 0, len(children)+1)
	entries = append(entries, RestoreMessageEntry{
		ID:       item.ResourceID,
		ChildIDs: messageTreeChildIDs(item.Meta),
	})
	uniqueIDs := make([]string, 0, len(children)+1)
	uniqueIDs = append(uniqueIDs, item.ResourceID)
	registryIDs := make([]string, 0, len(children)+1)
	registryIDs = append(registryIDs, item.ID)
	for _, child := range children {
		entries = append(entries, RestoreMessageEntry{
			ID:       child.ResourceID,
			ChildIDs: messageTreeChildIDs(child.Meta),
		})
		uniqueIDs = append(uniqueIDs, child.ResourceID)
		registryIDs = append(registryIDs, child.ID)
	}
	restored, err := store.restoreTx(ctx, tx, op, entries, uniqueIDs)
	if err != nil {
		return false, err
	}
	foundRoot := false
	for _, rec := range restored {
		if rec.ID == item.ResourceID {
			foundRoot = true
			break
		}
	}
	if !foundRoot {
		return false, trashItemNotFoundStoreError(op, "message could not be restored")
	}
	if err := deleteTrashRegistryIDsTx(ctx, tx, op, registryIDs); err != nil {
		return false, err
	}
	return true, nil
}

func (s *TrashStore) restoreThreadTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	store := s.threadStore()
	b := &queryBuilder{}
	var topicID string
	var parentThreadID sql.NullString
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_id, parent_thread_id FROM threads
		WHERE id = %s AND %s AND threads.is_deleted IS TRUE`,
		b.add(item.ResourceID), store.threadTrashScopeSQL(b, false)), b.args...).
		Scan(&topicID, &parentThreadID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, trashItemNotFoundStoreError(op, "thread is missing or no longer trashed")
	}
	if err != nil {
		return false, mapDBError(op+" load thread", ctx, err)
	}
	live, err := s.topicIsLiveTx(ctx, tx, op, topicID)
	if err != nil {
		return false, err
	}
	if !live {
		trashed, checkErr := s.topicIsTrashedTx(ctx, tx, op, topicID)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
		return false, trashItemNotFoundStoreError(op, "thread parent topic is missing")
	}
	if parentThreadID.Valid {
		pb := &queryBuilder{}
		trashed, checkErr := s.existsTx(ctx, tx, op+" check trashed parent thread", fmt.Sprintf(`
			SELECT EXISTS (
				SELECT 1 FROM threads
				WHERE id = %s AND %s AND threads.is_deleted IS TRUE
			)`, pb.add(parentThreadID.String), store.threadTrashScopeSQL(pb, false)), pb.args...)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
	}
	restored, err := store.restoreTx(ctx, tx, op, []string{item.ResourceID})
	if err != nil {
		return false, err
	}
	if len(restored) == 0 {
		return false, trashItemNotFoundStoreError(op, "thread could not be restored")
	}
	if err := removeTrashRootTx(ctx, tx, op, item.ID); err != nil {
		return false, err
	}
	return true, nil
}

func (s *TrashStore) restoreTopicCommentTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	if s.workspaceID == "" {
		return false, trashItemNotFoundStoreError(op, "topic comment trash is workspace-only")
	}
	store := s.topicCommentStore()
	b := &queryBuilder{}
	var topicID string
	var moderatedAt sql.NullTime
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT topic_id, moderated_at FROM topic_comments
		WHERE id = %s AND workspace_id = %s`,
		b.add(item.ResourceID), b.add(s.workspaceID)), b.args...).Scan(&topicID, &moderatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, trashItemNotFoundStoreError(op, "topic comment is missing")
	}
	if err != nil {
		return false, mapDBError(op+" load topic comment", ctx, err)
	}
	if !moderatedAt.Valid {
		return false, trashItemNotFoundStoreError(op, "topic comment is not moderated")
	}
	live, err := s.topicIsLiveTx(ctx, tx, op, topicID)
	if err != nil {
		return false, err
	}
	if !live {
		trashed, checkErr := s.topicIsTrashedTx(ctx, tx, op, topicID)
		if checkErr != nil {
			return false, checkErr
		}
		if trashed {
			return false, nil
		}
		return false, trashItemNotFoundStoreError(op, "topic comment parent topic is missing")
	}
	restored, err := store.restoreModeratedTx(ctx, tx, op, item.ResourceID, false)
	if err != nil {
		return false, err
	}
	if restored == nil {
		return false, trashItemNotFoundStoreError(op, "topic comment could not be restored")
	}
	if err := removeTrashRootTx(ctx, tx, op, item.ID); err != nil {
		return false, err
	}
	return true, nil
}

func (s *TrashStore) restoreTopicDocumentTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	err := s.topicDocumentStore().restoreAssociationTx(ctx, tx, op, item)
	if err != nil {
		if errors.Is(err, ErrTrashParentTrashed) {
			return false, nil
		}
		return false, err
	}
	if err := removeTrashRootTx(ctx, tx, op, item.ID); err != nil {
		return false, err
	}
	return true, nil
}

func (s *TrashStore) restoreItemTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) (bool, error) {
	switch item.ResourceType {
	case core.TrashResourceTypeTopic:
		return s.restoreTopicTx(ctx, tx, op, item)
	case core.TrashResourceTypeMessage:
		return s.restoreMessageTx(ctx, tx, op, item)
	case core.TrashResourceTypeThread:
		return s.restoreThreadTx(ctx, tx, op, item)
	case core.TrashResourceTypeTopicComment:
		return s.restoreTopicCommentTx(ctx, tx, op, item)
	case core.TrashResourceTypeTopicDocument:
		return s.restoreTopicDocumentTx(ctx, tx, op, item)
	default:
		return false, trashItemNotFoundStoreError(op, "resource type is not supported by the conversation trash service")
	}
}

// Restore atomically restores recycle-bin roots by trash item id. Roots in the
// same batch may depend on each other; dependency order is resolved by
// retrying blocked roots while progress is made. Any final failure rolls the
// whole batch back.
func (s *TrashStore) Restore(ctx context.Context, itemIDs []string) ([]*TrashItemRecord, error) {
	const op = "restore trash items"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(itemIDs) == 0 {
		return []*TrashItemRecord{}, nil
	}
	normalized, err := normalizeTrashItemIDs(itemIDs, op)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	roots, err := loadTrashRootsForUpdateTx(
		ctx, tx, op, s.userID, s.workspaceID, s.workspaceRole, normalized,
	)
	if err != nil {
		return nil, err
	}
	pending := roots
	restored := make([]*TrashItemRecord, 0, len(roots))
	for len(pending) > 0 {
		next := make([]*TrashItemRecord, 0)
		progressed := false
		for _, item := range pending {
			done, restoreErr := s.restoreItemTx(ctx, tx, op, item)
			if restoreErr != nil {
				return nil, restoreErr
			}
			if done {
				restored = append(restored, item)
				progressed = true
			} else {
				next = append(next, item)
			}
		}
		if !progressed {
			return nil, trashParentTrashedStoreError(op, "one or more parent resources are still in the recycle bin")
		}
		pending = next
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	restoredSet := make(map[string]struct{}, len(restored))
	for _, item := range restored {
		restoredSet[item.ID] = struct{}{}
	}
	ordered := make([]*TrashItemRecord, 0, len(restored))
	for _, item := range roots {
		if _, ok := restoredSet[item.ID]; ok {
			ordered = append(ordered, item)
		}
	}
	return ordered, nil
}
