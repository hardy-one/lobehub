package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

func (s *TrashStore) findRootByResourceTx(
	ctx context.Context,
	tx dbTX,
	op string,
	resourceType string,
	resourceID string,
) (*TrashItemRecord, error) {
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.resource_type = " + b.add(resourceType),
		"trash_items.resource_id = " + b.add(resourceID),
		"trash_items.root_id IS NULL",
		trashItemScopeSQL(b, s.userID, s.workspaceID),
	}
	rec, err := scanTrashItem(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items WHERE %s LIMIT 1`,
		trashItemColumns, strings.Join(conditions, " AND ")), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError(op+" find registry root", ctx, err)
	}
	return rec, nil
}

func (s *TrashStore) resourceIsTrashedTx(
	ctx context.Context,
	tx dbTX,
	op string,
	resourceType string,
	resourceID string,
) (bool, error) {
	var query string
	var args []any
	switch resourceType {
	case core.TrashResourceTypeTopic:
		b := &queryBuilder{}
		query = fmt.Sprintf(`SELECT EXISTS (
			SELECT 1 FROM topics WHERE id = %s AND %s AND is_deleted IS TRUE)`,
			b.add(resourceID), s.topicStore().trashScopeSQL(b))
		args = b.args
	case core.TrashResourceTypeMessage:
		b := &queryBuilder{}
		query = fmt.Sprintf(`SELECT EXISTS (
			SELECT 1 FROM messages WHERE id = %s AND %s AND messages.is_deleted IS TRUE)`,
			b.add(resourceID), s.messageStore().messageTrashScopeSQL(b))
		args = b.args
	case core.TrashResourceTypeThread:
		b := &queryBuilder{}
		query = fmt.Sprintf(`SELECT EXISTS (
			SELECT 1 FROM threads WHERE id = %s AND %s AND threads.is_deleted IS TRUE)`,
			b.add(resourceID), s.threadStore().threadTrashScopeSQL(b, false))
		args = b.args
	case core.TrashResourceTypeTopicComment:
		if s.workspaceID == "" {
			return false, nil
		}
		b := &queryBuilder{}
		query = fmt.Sprintf(`SELECT EXISTS (
			SELECT 1 FROM topic_comments
			WHERE id = %s AND workspace_id = %s
				AND (moderated_at IS NOT NULL OR deleted_at IS NOT NULL))`,
			b.add(resourceID), b.add(s.workspaceID))
		args = b.args
	case core.TrashResourceTypeTopicDocument:
		// topic_documents has no tombstone columns: the association row is
		// removed when stashed, so a manageable registry root is authoritative.
		return true, nil
	default:
		return false, invalidInputError(op, "resource type is not a known conversation trash type")
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&exists); err != nil {
		return false, mapDBError(op+" check trashed resource", ctx, err)
	}
	return exists, nil
}

func (s *TrashStore) existingTrashRootTx(
	ctx context.Context,
	tx dbTX,
	op string,
	resourceType string,
	resourceID string,
) (*TrashItemRecord, error) {
	root, err := s.findRootByResourceTx(ctx, tx, op, resourceType, resourceID)
	if err != nil || root == nil {
		return root, err
	}
	trashed, err := s.resourceIsTrashedTx(ctx, tx, op, resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	if !trashed {
		return nil, nil
	}
	return root, nil
}

func (s *TrashStore) trashOneResourceTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	resourceType string,
	resourceID string,
) (*TrashItemRecord, error) {
	switch resourceType {
	case core.TrashResourceTypeTopic:
		store := s.topicStore()
		stamp := store.now()
		b := &queryBuilder{}
		stampExpr := b.add(stamp)
		where := fmt.Sprintf(`id = %s AND %s`, b.add(resourceID), store.sweepScopeSQL(b, false))
		records, err := store.softDeleteWhereTx(ctx, tx, op, stamp, stampExpr, where, b.args)
		if err != nil {
			return nil, err
		}
		if len(records) > 0 {
			return s.findRootByResourceTx(ctx, tx, op, resourceType, resourceID)
		}
	case core.TrashResourceTypeMessage:
		store := s.messageStore()
		entries, err := store.softDeleteTx(ctx, tx, op, []string{resourceID}, MessageSoftDeleteOptions{})
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			return s.findRootByResourceTx(ctx, tx, op, resourceType, resourceID)
		}
	case core.TrashResourceTypeThread:
		store := s.threadStore()
		records, err := store.softDeleteTx(ctx, tx, op, []string{resourceID}, SoftDeleteOptions{})
		if err != nil {
			return nil, err
		}
		if len(records) > 0 {
			return s.findRootByResourceTx(ctx, tx, op, resourceType, resourceID)
		}
	case core.TrashResourceTypeTopicComment:
		if s.workspaceID == "" {
			return nil, invalidInputError(op, "topic comments are workspace-only")
		}
		store := s.topicCommentStore()
		rec, err := store.moderateRemoveTx(ctx, tx, op, resourceID)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			return s.findRootByResourceTx(ctx, tx, op, resourceType, resourceID)
		}
	case core.TrashResourceTypeTopicDocument:
		topicID, documentID, ok := core.ParseTopicDocumentResourceID(resourceID)
		if !ok {
			return nil, invalidInputError(op, "topicDocument resource id must be <topic_id>:<document_id>")
		}
		store := s.topicDocumentStore()
		item, err := store.trashAssociationTx(ctx, tx, op, topicID, documentID)
		if err != nil {
			return nil, err
		}
		if item != nil {
			return item, nil
		}
	default:
		return nil, invalidInputError(op, "resource type is not a known conversation trash type")
	}
	existing, err := s.existingTrashRootTx(ctx, tx, op, resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	return nil, referenceError(op, "resource is missing, already trashed by another actor, or outside scope")
}

// TrashResources atomically moves conversation resources into the recycle bin
// and registers their trash_items roots in request order. Already-trashed
// resources owned by the caller are returned idempotently. If any requested
// resource is missing or outside the caller's scope the whole batch rolls back.
func (s *TrashStore) TrashResources(
	ctx context.Context,
	resources []TrashResourceSpec,
) ([]*TrashItemRecord, error) {
	const op = "trash resources"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return []*TrashItemRecord{}, nil
	}
	seen := make(map[string]struct{}, len(resources))
	specs := make([]TrashResourceSpec, 0, len(resources))
	for _, raw := range resources {
		resourceType, ok := core.NormalizeTrashResourceType(raw.ResourceType)
		if !ok {
			return nil, invalidInputError(op, "resource type is not a known conversation trash type")
		}
		resourceID := strings.TrimSpace(raw.ResourceID)
		if resourceID == "" {
			return nil, invalidInputError(op, "resource id is required")
		}
		key := resourceType + "\x00" + resourceID
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		specs = append(specs, TrashResourceSpec{ResourceType: resourceType, ResourceID: resourceID})
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	items := make([]*TrashItemRecord, 0, len(specs))
	for _, spec := range specs {
		item, trashErr := s.trashOneResourceTx(ctx, tx, op, spec.ResourceType, spec.ResourceID)
		if trashErr != nil {
			return nil, trashErr
		}
		items = append(items, item)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return items, nil
}
