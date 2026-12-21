package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func scanTopicRows(rows *sql.Rows) ([]*TopicRecord, error) {
	records := make([]*TopicRecord, 0)
	for rows.Next() {
		rec, err := scanTopic(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func affectedRows(result sql.Result) (int64, error) {
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read affected rows: %w", err)
	}
	return affected, nil
}

// deleteTopicsWhere hard-deletes the topics matched by where in one
// transaction, first cleaning the trash_items rows of the topics themselves
// and of every resource their FK cascade removes. It returns the affected row
// count.
func (s *TopicStore) deleteTopicsWhere(
	ctx context.Context,
	op string,
	where string,
	args ...any,
) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	ids, err := queryStringIDsTx(ctx, tx, op,
		`SELECT id FROM topics WHERE `+where+` FOR UPDATE`, args...)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if err := cleanupTrashUnderTopicsTx(ctx, tx, op, s.userID, s.workspaceID, ids); err != nil {
		return 0, err
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{TopicIDs: ids},
	)
	if err != nil {
		return 0, mapDBError("collect topic delete cascade", ctx, err)
	}
	delBuilder := &queryBuilder{}
	result, err := tx.ExecContext(ctx, `DELETE FROM topics WHERE `+addTextInClause(delBuilder, "id", ids), delBuilder.args...)
	if err != nil {
		return 0, mapDBError(op, ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError(op, ctx, err)
	}
	if err := enqueueTopicIDsTx(
		ctx, tx, cascade.TopicIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit "+op, ctx, err)
	}
	return affected, nil
}

// Delete hard-deletes the visible live topic and returns the number of rows
// removed. Agent-share visitor topics are excluded by ownership unless the
// store opted in. Rows outside scope and already-trashed rows are untouched.
// Foreign-key ON DELETE CASCADE / SET NULL actions (messages, threads, topic
// shares, etc.) are left to PostgreSQL, matching TopicModel.delete.
func (s *TopicStore) Delete(ctx context.Context, id string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete topic", ctx); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.ownershipSQL(b)
	return s.deleteTopicsWhere(ctx, "delete topic",
		fmt.Sprintf("id = %s AND %s", idExpr, scope), b.args...)
}

// BatchDelete hard-deletes the visible live topics among ids and returns the
// number of rows removed. Empty input returns 0 without touching the database.
// Like TopicModel.batchDelete, workspace members may remove a teammate's
// public topic at this model layer; the server router's role check belongs to
// the API layer.
func (s *TopicStore) BatchDelete(ctx context.Context, ids []string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("batch delete topics", ctx); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.ownershipSQL(b)
	return s.deleteTopicsWhere(ctx, "batch delete topics", fmt.Sprintf(
		`id IN (%s) AND %s`,
		strings.Join(placeholders, ", "), scope,
	), b.args...)
}

// DeleteAll hard-deletes every live topic created by the caller in scope
// (workspace "clear my topics" excludes teammates' rows and visitor topics),
// matching TopicModel.deleteAll.
func (s *TopicStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete all topics", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	scope := s.mineSQL(b)
	return s.deleteTopicsWhere(ctx, "delete all topics", scope, b.args...)
}

func sessionMatch(column string, b *queryBuilder, sessionID *string) string {
	if pointerNonEmpty(sessionID) {
		return fmt.Sprintf("%s = %s", column, b.add(*sessionID))
	}
	return column + " IS NULL"
}

func groupMatch(column string, b *queryBuilder, groupID *string) string {
	if pointerNonEmpty(groupID) {
		return fmt.Sprintf("%s = %s", column, b.add(*groupID))
	}
	return column + " IS NULL"
}

// BatchDeleteBySessionID hard-deletes live topics in the caller's scope whose
// session_id matches (nil or empty means the NULL-session inbox rows),
// mirroring TopicModel.batchDeleteBySessionId. restrictToCreator narrows a
// workspace sweep to the caller's own rows.
func (s *TopicStore) BatchDeleteBySessionID(
	ctx context.Context,
	sessionID *string,
	restrictToCreator bool,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("batch delete topics by session", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	match := sessionMatch("session_id", b, sessionID)
	scope := s.sweepScopeSQL(b, restrictToCreator)
	return s.deleteTopicsWhere(ctx, "batch delete topics by session",
		fmt.Sprintf(`%s AND %s`, match, scope), b.args...)
}

// BatchDeleteByGroupID mirrors TopicModel.batchDeleteByGroupId.
func (s *TopicStore) BatchDeleteByGroupID(
	ctx context.Context,
	groupID *string,
	restrictToCreator bool,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("batch delete topics by group", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	match := groupMatch("group_id", b, groupID)
	scope := s.sweepScopeSQL(b, restrictToCreator)
	return s.deleteTopicsWhere(ctx, "batch delete topics by group",
		fmt.Sprintf(`%s AND %s`, match, scope), b.args...)
}

// BatchDeleteByAgentID mirrors TopicModel.batchDeleteByAgentId (agent_id =
// agentId, no inbox/legacy fallback on this hard-delete path).
func (s *TopicStore) BatchDeleteByAgentID(
	ctx context.Context,
	agentID string,
	restrictToCreator bool,
) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("batch delete topics by agent", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	agentExpr := b.add(agentID)
	scope := s.sweepScopeSQL(b, restrictToCreator)
	return s.deleteTopicsWhere(ctx, "batch delete topics by agent",
		fmt.Sprintf(`agent_id = %s AND %s`, agentExpr, scope), b.args...)
}

func (s *TopicStore) softDeleteTimestamp(opts SoftDeleteOptions) time.Time {
	if opts.DeletedAt.IsZero() {
		return s.now()
	}
	return opts.DeletedAt
}

func (s *TopicStore) softDeleteWhereTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	stamp time.Time,
	stampExpr string,
	where string,
	args []any,
) ([]*TopicRecord, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE topics SET deleted_at = %s, is_deleted = true
		WHERE %s
		RETURNING %s`, stampExpr, where, topicColumns), args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanTopicRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	for _, rec := range records {
		entry := trashEntry{
			ResourceType: core.TrashResourceTypeTopic,
			ResourceID:   rec.ID,
			Title:        core.TrashTitle(rec.Title, 0),
			ProjectID:    rec.ProjectID,
		}
		if _, err := registerTrashRootTx(
			ctx, tx, op, s.userID, s.workspaceID, entry, stamp,
		); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// SoftDelete stamps deleted_at and is_deleted = true on live topics in scope
// and registers each stamped row as a trash_items root in the same
// transaction, returning the updated rows. Rows already trashed are left
// untouched (the ownership predicate excludes them), matching
// TopicModel.softDelete.
func (s *TopicStore) SoftDelete(
	ctx context.Context,
	ids []string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	const op = "soft delete topics"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
	}
	stamp := s.softDeleteTimestamp(opts)
	b := &queryBuilder{}
	deletedAtExpr := b.add(stamp)
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	where := fmt.Sprintf(`id IN (%s) AND %s`, strings.Join(placeholders, ", "), scope)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.softDeleteWhereTx(ctx, tx, op, stamp, deletedAtExpr, where, b.args)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

// SoftDeleteBySessionID mirrors TopicModel.softDeleteBySessionId.
func (s *TopicStore) SoftDeleteBySessionID(
	ctx context.Context,
	sessionID *string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	const op = "soft delete topics by session"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	stamp := s.softDeleteTimestamp(opts)
	b := &queryBuilder{}
	deletedAtExpr := b.add(stamp)
	match := sessionMatch("session_id", b, sessionID)
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.softDeleteWhereTx(
		ctx, tx, op, stamp, deletedAtExpr, fmt.Sprintf("%s AND %s", match, scope), b.args,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

// SoftDeleteByGroupID mirrors TopicModel.softDeleteByGroupId.
func (s *TopicStore) SoftDeleteByGroupID(
	ctx context.Context,
	groupID *string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	const op = "soft delete topics by group"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	stamp := s.softDeleteTimestamp(opts)
	b := &queryBuilder{}
	deletedAtExpr := b.add(stamp)
	match := groupMatch("group_id", b, groupID)
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.softDeleteWhereTx(
		ctx, tx, op, stamp, deletedAtExpr, fmt.Sprintf("%s AND %s", match, scope), b.args,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

// SoftDeleteAll trashes every live topic created by the caller in scope,
// mirroring TopicModel.softDeleteAll.
func (s *TopicStore) SoftDeleteAll(
	ctx context.Context,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	const op = "soft delete all topics"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	stamp := s.softDeleteTimestamp(opts)
	b := &queryBuilder{}
	deletedAtExpr := b.add(stamp)
	scope := s.mineSQL(b)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.softDeleteWhereTx(ctx, tx, op, stamp, deletedAtExpr, scope, b.args)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

func (s *TopicStore) restoreTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
) ([]*TopicRecord, error) {
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.trashScopeSQL(b)
	query := fmt.Sprintf(`
		UPDATE topics SET deleted_at = NULL, is_deleted = NULL
		WHERE id IN (%s) AND %s AND is_deleted IS TRUE
		RETURNING %s`, strings.Join(placeholders, ", "), scope, topicColumns)
	rows, err := tx.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanTopicRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	if len(records) > 0 {
		restoredIDs := make([]string, len(records))
		for i, rec := range records {
			restoredIDs[i] = rec.ID
		}
		if err := removeTrashRowsForResourcesTx(
			ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeTopic, restoredIDs,
		); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// Restore clears deleted_at/is_deleted on trashed topics in the caller's
// trash scope (ownership ignoring the recycle-bin predicate, still honoring
// workspace/visibility and visitor exclusion), mirroring TopicModel.restore.
// Only rows with is_deleted IS TRUE are touched; live rows are left alone.
// Matching recycle-bin registry rows are removed in the same transaction.
func (s *TopicStore) Restore(ctx context.Context, ids []string) ([]*TopicRecord, error) {
	const op = "restore topics"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.restoreTx(ctx, tx, op, ids)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

// FindTrashedByIDs returns trashed topics in the caller's trash scope,
// preserving input order and de-duplicating ids. Empty input returns an empty
// slice without touching the database.
func (s *TopicStore) FindTrashedByIDs(
	ctx context.Context,
	ids []string,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("find trashed topics by ids", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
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
	placeholders := make([]string, len(unique))
	for i, id := range unique {
		placeholders[i] = b.add(id)
	}
	scope := s.trashScopeSQL(b)
	query := fmt.Sprintf(`
		SELECT %s FROM topics
		WHERE id IN (%s) AND %s AND is_deleted IS TRUE`,
		topicColumns, strings.Join(placeholders, ", "), scope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("find trashed topics by ids", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("find trashed topics by ids", ctx, err)
	}
	// Trash rows cannot be returned in a deterministic DB order across bulk
	// scans, so map back to the caller's input order like FindByIDs.
	byID := make(map[string]*TopicRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	result := make([]*TopicRecord, 0, len(byID))
	for _, id := range unique {
		if rec, ok := byID[id]; ok {
			result = append(result, rec)
		}
	}
	return result, nil
}

func (s *TopicStore) purgeTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.trashScopeSQL(b)
	removed, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(`
		SELECT id FROM topics
		WHERE id IN (%s) AND %s AND is_deleted IS TRUE
		FOR UPDATE`, strings.Join(placeholders, ", "), scope), b.args...)
	if err != nil {
		return nil, err
	}
	if len(removed) == 0 {
		return []string{}, nil
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{TopicIDs: removed},
	)
	if err != nil {
		return nil, mapDBError("collect purge topic cascade", ctx, err)
	}
	if err := cleanupTrashUnderTopicsTx(
		ctx, tx, op, s.userID, s.workspaceID, removed,
	); err != nil {
		return nil, err
	}
	deleteBuilder := &queryBuilder{}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM topics WHERE `+addTextInClause(deleteBuilder, "id", removed),
		deleteBuilder.args...); err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	if err := enqueueTopicIDsTx(
		ctx, tx, cascade.TopicIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	return removed, nil
}

// Purge hard-deletes trashed topics in the caller's trash scope and returns
// the removed ids. Live rows are untouched (a restore wins over a stale purge
// read), matching TopicModel.purge. FK cascades are left to PostgreSQL; the
// recycle-bin registry rows of the topics and their cascaded children are
// removed in the same transaction.
func (s *TopicStore) Purge(ctx context.Context, ids []string) ([]string, error) {
	const op = "purge topics"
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
