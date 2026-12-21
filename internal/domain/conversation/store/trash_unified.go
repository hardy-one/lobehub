package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

// FindRootsInScope loads root registry rows among ids that belong to the
// caller's personal or workspace scope, without restricting deleted_by. The
// unified service uses it to distinguish missing/out-of-scope ids from
// in-workspace roots the caller may not manage.
func (s *TrashStore) FindRootsInScope(
	ctx context.Context,
	ids []string,
) ([]*TrashItemRecord, error) {
	const op = "find trash roots in scope"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TrashItemRecord{}, nil
	}
	normalized, err := normalizeTrashItemIDs(ids, op)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		addUUIDInClause(b, "trash_items.id", normalized),
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(s.supportedTypes) + "::text[])",
	}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"trash_items.user_id = "+b.add(s.userID),
			"trash_items.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions, "trash_items.workspace_id = "+b.add(s.workspaceID))
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items WHERE %s`,
		trashItemColumns, strings.Join(conditions, " AND ")), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTrashItemRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	byID := make(map[string]*TrashItemRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	ordered := make([]*TrashItemRecord, 0, len(records))
	for _, id := range normalized {
		if rec, ok := byID[id]; ok {
			ordered = append(ordered, rec)
		}
	}
	return ordered, nil
}

// FindPrivateRootIDs reports which of ids sit on the private side of the
// caller's workspace bin.
func (s *TrashStore) FindPrivateRootIDs(
	ctx context.Context,
	ids []string,
) (map[string]bool, error) {
	const op = "find private trash roots"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 || s.workspaceID == "" {
		return map[string]bool{}, nil
	}
	normalized, err := normalizeTrashItemIDs(ids, op)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		addUUIDInClause(b, "trash_items.id", normalized),
		"trash_items.workspace_id = " + b.add(s.workspaceID),
		trashPrivateRootSQL(),
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT trash_items.id::text FROM trash_items
		WHERE `+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]bool)
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError(op+" scan", ctx, scanErr)
		}
		result[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate", ctx, err)
	}
	return result, nil
}

// FindManageableRootIDs reports which of ids the caller may restore or purge:
// their own deletions, plus public roots others deleted when the caller is a
// workspace owner/admin.
func (s *TrashStore) FindManageableRootIDs(
	ctx context.Context,
	ids []string,
) (map[string]bool, error) {
	const op = "find manageable trash roots"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return map[string]bool{}, nil
	}
	normalized, err := normalizeTrashItemIDs(ids, op)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		addUUIDInClause(b, "trash_items.id", normalized),
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(s.supportedTypes) + "::text[])",
		trashManageScopeSQL(b, s.userID, s.workspaceID, s.workspaceRole),
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT trash_items.id::text FROM trash_items
		WHERE `+strings.Join(conditions, " AND "), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]bool, len(normalized))
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, mapDBError(op+" scan", ctx, scanErr)
		}
		result[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate", ctx, err)
	}
	return result, nil
}

// CheckEmptyAccess enforces the baseline rule that only workspace owners or
// admins may empty the public side of a workspace bin. Other sides (and
// personal bins) are restricted to the caller's own deletions by scope.
func (s *TrashStore) CheckEmptyAccess(ctx context.Context, visibility string) error {
	const op = "authorize empty trash"
	if err := s.ready(op); err != nil {
		return err
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	normalized, err := normalizeTrashVisibility(visibility)
	if err != nil {
		return err
	}
	if s.workspaceID != "" && normalized == core.TrashVisibilityPublic && !s.isWorkspaceManager() {
		return permissionDeniedError(op, "only a workspace owner or admin can empty the public trash")
	}
	return nil
}

// FindChildrenByRootID returns every registry row cascaded under rootID.
func (s *TrashStore) FindChildrenByRootID(
	ctx context.Context,
	rootID string,
) ([]*TrashItemRecord, error) {
	const op = "find trash children"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return []*TrashItemRecord{}, nil
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE root_id = $1::uuid
		ORDER BY created_at ASC, id ASC`, trashItemColumns), rootID)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	children, err := scanTrashItemRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	return children, nil
}

// RemoveRootByID deletes one manageable registry root; children cascade.
// Already-removed rows are an idempotent no-op.
func (s *TrashStore) RemoveRootByID(ctx context.Context, itemID string) error {
	const op = "remove trash root"
	if err := s.ready(op); err != nil {
		return err
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return invalidInputError(op, "trash item id is required")
	}
	b := &queryBuilder{}
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM trash_items
		WHERE id = `+b.add(itemID)+`::uuid
			AND root_id IS NULL
			AND `+trashManageScopeSQL(b, s.userID, s.workspaceID, s.workspaceRole),
		b.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	return nil
}

// ListRootCandidates returns up to limit+1 matching roots oldest first for a
// bounded empty-trash batch. Callers detect hasMore from the extra row.
func (s *TrashStore) ListRootCandidates(
	ctx context.Context,
	resourceTypes []string,
	visibilityFilter string,
	expiredOnly bool,
	limit int,
) ([]*TrashItemRecord, error) {
	const op = "list trash root candidates"
	if err := s.ready(op); err != nil {
		return nil, err
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	types, err := s.supportedTrashTypes(resourceTypes)
	if err != nil {
		return nil, err
	}
	visibility, err := s.normalizeVisibility(visibilityFilter)
	if err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		trashVisibilityScopeSQL(b, s.userID, s.workspaceID, visibility),
	}
	if expiredOnly {
		conditions = append(conditions, "trash_items.expires_at <= "+b.add(s.now()))
	}
	limitExpr := b.add(limit + 1)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		ORDER BY trash_items.deleted_at ASC, trash_items.id ASC
		LIMIT %s`, trashItemColumns, strings.Join(conditions, " AND "), limitExpr), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items, err := scanTrashItemRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	return items, nil
}

// ListExpiredTrashRoots returns expired roots across every user/workspace for
// the background sweep worker, oldest expiry first.
func ListExpiredTrashRoots(
	ctx context.Context,
	db *sql.DB,
	now time.Time,
	limit int,
	resourceTypes []string,
) ([]*TrashItemRecord, error) {
	const op = "list expired trash roots"
	if db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	types, err := validateGlobalTrashTypes(resourceTypes)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultEmptyTrashLimit
	}
	b := &queryBuilder{}
	conditions := []string{
		"trash_items.root_id IS NULL",
		"trash_items.resource_type = ANY(" + b.add(types) + "::text[])",
		"trash_items.expires_at <= " + b.add(now),
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM trash_items
		WHERE %s
		ORDER BY trash_items.expires_at ASC, trash_items.id ASC
		LIMIT %s`, trashItemColumns, strings.Join(conditions, " AND "), b.add(limit)), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items, err := scanTrashItemRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	return items, nil
}

// PruneOrphanTrashRoots drops root registry rows whose source resource no
// longer exists or is no longer stamped as trashed. It is safe to call from
// the sweep worker after purges and hard deletes from other paths.
func PruneOrphanTrashRoots(
	ctx context.Context,
	db *sql.DB,
	resourceTypes []string,
) (int64, error) {
	const op = "prune orphan trash roots"
	if db == nil {
		return 0, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return 0, err
	}
	types, err := validateGlobalTrashTypes(resourceTypes)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, resourceType := range types {
		predicate, ok := orphanRootPredicate(resourceType)
		if !ok {
			continue
		}
		result, execErr := db.ExecContext(ctx, `
			DELETE FROM trash_items
			WHERE resource_type = $1
				AND root_id IS NULL
				AND `+predicate, resourceType)
		if execErr != nil {
			return total, mapDBError(op+" "+resourceType, ctx, execErr)
		}
		affected, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return total, mapDBError(op+" rows affected", ctx, rowsErr)
		}
		total += affected
	}
	return total, nil
}

func validateGlobalTrashTypes(types []string) ([]string, error) {
	if len(types) == 0 {
		return core.UnifiedTrashResourceTypes(), nil
	}
	seen := make(map[string]struct{}, len(types))
	result := make([]string, 0, len(types))
	for _, raw := range types {
		normalized, ok := core.NormalizeUnifiedTrashResourceType(raw)
		if !ok {
			return nil, invalidInputError("validate global trash types", "resource type is not a known trash type")
		}
		if _, duplicate := seen[normalized]; duplicate {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

func orphanRootPredicate(resourceType string) (string, bool) {
	switch resourceType {
	case core.TrashResourceTypeTopic:
		return `NOT EXISTS (SELECT 1 FROM topics src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeMessage:
		return `NOT EXISTS (SELECT 1 FROM messages src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeThread:
		return `NOT EXISTS (SELECT 1 FROM threads src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeTopicComment:
		return `NOT EXISTS (
			SELECT 1 FROM topic_comments src
			WHERE src.id = trash_items.resource_id
				AND (src.moderated_at IS NOT NULL OR src.deleted_at IS NOT NULL)
		)`, true
	case core.TrashResourceTypeTopicDocument:
		return `(
			NOT EXISTS (SELECT 1 FROM topics src WHERE src.id = split_part(trash_items.resource_id, ':', 1))
			OR NOT EXISTS (SELECT 1 FROM documents src WHERE src.id = split_part(trash_items.resource_id, ':', 2))
		)`, true
	case core.TrashResourceTypeAgent:
		return `NOT EXISTS (SELECT 1 FROM agents src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeDocument:
		return `NOT EXISTS (SELECT 1 FROM documents src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeFile:
		return `NOT EXISTS (SELECT 1 FROM files src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeKnowledgeBase:
		return `NOT EXISTS (SELECT 1 FROM knowledge_bases src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeChannel:
		return `NOT EXISTS (SELECT 1 FROM channels src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	case core.TrashResourceTypeChannelThread:
		return `NOT EXISTS (SELECT 1 FROM channel_threads src WHERE src.id = trash_items.resource_id AND src.is_deleted IS TRUE)`, true
	default:
		return "", false
	}
}
