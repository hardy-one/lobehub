package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *TrashStore) messageChildResourceIDsTx(
	ctx context.Context,
	tx dbTX,
	op string,
	rootID string,
) ([]string, error) {
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id = " + b.add(rootID) + "::uuid",
		"trash_items.resource_type = " + b.add(core.TrashResourceTypeMessage),
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	return queryStringIDsTx(ctx, tx, op, fmt.Sprintf(`
		SELECT resource_id FROM trash_items
		WHERE %s
		ORDER BY created_at ASC, id ASC`, strings.Join(conditions, " AND ")), b.args...)
}

func (s *TrashStore) messageChildTrashItemIDsTx(
	ctx context.Context,
	tx dbTX,
	op string,
	rootID string,
) ([]string, error) {
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id = " + b.add(rootID) + "::uuid",
		"trash_items.resource_type = " + b.add(core.TrashResourceTypeMessage),
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	return queryStringIDsTx(ctx, tx, op, fmt.Sprintf(`
		SELECT id::text FROM trash_items
		WHERE %s
		ORDER BY created_at ASC, id ASC`, strings.Join(conditions, " AND ")), b.args...)
}

func (s *TrashStore) purgeItemTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	item *TrashItemRecord,
) error {
	switch item.ResourceType {
	case core.TrashResourceTypeTopic:
		if _, err := s.topicStore().purgeTx(ctx, tx, op, []string{item.ResourceID}); err != nil {
			return err
		}
		return removeTrashRootTx(ctx, tx, op, item.ID)
	case core.TrashResourceTypeMessage:
		store := s.messageStore()
		childResources, err := s.messageChildResourceIDsTx(ctx, tx, op, item.ID)
		if err != nil {
			return err
		}
		childRegistryIDs, err := s.messageChildTrashItemIDsTx(ctx, tx, op, item.ID)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(childResources)+1)
		ids = append(ids, item.ResourceID)
		ids = append(ids, childResources...)
		if _, err := store.purgeTx(ctx, tx, op, ids); err != nil {
			return err
		}
		registryIDs := append([]string{item.ID}, childRegistryIDs...)
		if err := deleteTrashRegistryIDsTx(ctx, tx, op, registryIDs); err != nil {
			return err
		}
		return removeTrashRootTx(ctx, tx, op, item.ID)
	case core.TrashResourceTypeThread:
		if _, err := s.threadStore().purgeTx(ctx, tx, op, []string{item.ResourceID}); err != nil {
			return err
		}
		return removeTrashRootTx(ctx, tx, op, item.ID)
	case core.TrashResourceTypeTopicComment:
		if s.workspaceID != "" {
			if err := s.topicCommentStore().purgeModeratedTx(ctx, tx, op, item.ResourceID); err != nil {
				return err
			}
		}
		return removeTrashRootTx(ctx, tx, op, item.ID)
	case core.TrashResourceTypeTopicDocument:
		// The association was removed when stashed; there is no source row
		// left to delete. Only the registry root needs to go.
		return removeTrashRootTx(ctx, tx, op, item.ID)
	default:
		return trashItemNotFoundStoreError(op, "resource type is not supported by the conversation trash service")
	}
}

func (s *TrashStore) purgeItemsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	items []*TrashItemRecord,
) (TrashPurgeResult, error) {
	result := TrashPurgeResult{
		RemovedItemIDs:     make([]string, 0, len(items)),
		RemovedResourceIDs: make([]string, 0, len(items)),
	}
	for _, item := range items {
		if err := s.purgeItemTx(ctx, tx, op, item); err != nil {
			return TrashPurgeResult{}, err
		}
		result.RemovedItemIDs = append(result.RemovedItemIDs, item.ID)
		result.RemovedResourceIDs = append(result.RemovedResourceIDs, item.ResourceID)
	}
	return result, nil
}

// Purge atomically permanently deletes recycle-bin roots by trash item id,
// cascading their source resources and registry children. Missing or
// out-of-scope ids roll the whole batch back.
func (s *TrashStore) Purge(ctx context.Context, itemIDs []string) (TrashPurgeResult, error) {
	const op = "purge trash items"
	if err := s.ready(op); err != nil {
		return TrashPurgeResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return TrashPurgeResult{}, err
	}
	if len(itemIDs) == 0 {
		return TrashPurgeResult{}, nil
	}
	normalized, err := normalizeTrashItemIDs(itemIDs, op)
	if err != nil {
		return TrashPurgeResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TrashPurgeResult{}, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	roots, err := loadTrashRootsForUpdateTx(
		ctx, tx, op, s.userID, s.workspaceID, s.workspaceRole, normalized,
	)
	if err != nil {
		return TrashPurgeResult{}, err
	}
	result, err := s.purgeItemsTx(ctx, tx, op, roots)
	if err != nil {
		return TrashPurgeResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return TrashPurgeResult{}, mapDBError("commit "+op, ctx, err)
	}
	return result, nil
}

// Empty permanently deletes up to limit matching recycle-bin roots in one
// atomic batch, newest or oldest first. ExpiredOnly restricts the sweep to
// roots whose expires_at is at or before the store clock.
func (s *TrashStore) Empty(ctx context.Context, params EmptyTrashParams) (EmptyTrashResult, error) {
	const op = "empty trash"
	if err := s.ready(op); err != nil {
		return EmptyTrashResult{}, err
	}
	if err := contextError(op, ctx); err != nil {
		return EmptyTrashResult{}, err
	}
	types, err := conversationTrashResourceTypes(params.ResourceTypes)
	if err != nil {
		return EmptyTrashResult{}, err
	}
	visibility, err := normalizeTrashVisibility(params.Visibility)
	if err != nil {
		return EmptyTrashResult{}, err
	}
	if s.workspaceID != "" && visibility == core.TrashVisibilityPublic && !s.isWorkspaceManager() {
		return EmptyTrashResult{}, permissionDeniedError(
			op, "only a workspace owner or admin can empty the public trash",
		)
	}
	limit := params.Limit
	if limit == 0 {
		limit = DefaultEmptyTrashLimit
	}
	if limit < 0 || limit > MaxEmptyTrashLimit {
		return EmptyTrashResult{}, invalidInputError(op, "limit must be between 1 and 1000")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return EmptyTrashResult{}, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		trashVisibilityScopeSQL(b, s.userID, s.workspaceID, visibility),
	}
	if params.ExpiredOnly {
		conditions = append(conditions, "trash_items.expires_at <= "+b.add(s.now()))
	}
	limitExpr := b.add(limit + 1)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		ORDER BY trash_items.deleted_at ASC, trash_items.id ASC
		LIMIT %s
		FOR UPDATE`, trashItemColumns, strings.Join(conditions, " AND "), limitExpr), b.args...)
	if err != nil {
		return EmptyTrashResult{}, mapDBError(op+" load roots", ctx, err)
	}
	items, err := scanTrashItemRows(rows)
	_ = rows.Close()
	if err != nil {
		return EmptyTrashResult{}, mapDBError(op+" scan roots", ctx, err)
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	result := EmptyTrashResult{HasMore: hasMore}
	if len(items) > 0 {
		purged, purgeErr := s.purgeItemsTx(ctx, tx, op, items)
		if purgeErr != nil {
			return EmptyTrashResult{}, purgeErr
		}
		result.RemovedItemIDs = purged.RemovedItemIDs
		result.PurgedCount = int64(len(purged.RemovedItemIDs))
	}
	if err := tx.Commit(); err != nil {
		return EmptyTrashResult{}, mapDBError("commit "+op, ctx, err)
	}
	return result, nil
}
