package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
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
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM topics WHERE id = %s AND %s`, idExpr, scope),
		b.args...,
	)
	if err != nil {
		return 0, mapDBError("delete topic", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("delete topic", ctx, err)
	}
	return affected, nil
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
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM topics WHERE id IN (%s) AND %s`,
		strings.Join(placeholders, ", "), scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("batch delete topics", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("batch delete topics", ctx, err)
	}
	return affected, nil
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
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM topics WHERE %s`, scope), b.args...)
	if err != nil {
		return 0, mapDBError("delete all topics", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("delete all topics", ctx, err)
	}
	return affected, nil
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
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM topics WHERE %s AND %s`, match, scope), b.args...)
	if err != nil {
		return 0, mapDBError("batch delete topics by session", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("batch delete topics by session", ctx, err)
	}
	return affected, nil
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
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM topics WHERE %s AND %s`, match, scope), b.args...)
	if err != nil {
		return 0, mapDBError("batch delete topics by group", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("batch delete topics by group", ctx, err)
	}
	return affected, nil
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
	result, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM topics WHERE agent_id = %s AND %s`, agentExpr, scope),
		b.args...)
	if err != nil {
		return 0, mapDBError("batch delete topics by agent", ctx, err)
	}
	affected, err := affectedRows(result)
	if err != nil {
		return 0, mapDBError("batch delete topics by agent", ctx, err)
	}
	return affected, nil
}

func (s *TopicStore) softDeleteTimestamp(opts SoftDeleteOptions) time.Time {
	if opts.DeletedAt.IsZero() {
		return s.now()
	}
	return opts.DeletedAt
}

func (s *TopicStore) softDeleteByIDs(
	ctx context.Context,
	ids []string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	if len(ids) == 0 {
		return []*TopicRecord{}, nil
	}
	b := &queryBuilder{}
	deletedAtExpr := b.add(s.softDeleteTimestamp(opts))
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	query := fmt.Sprintf(`
		UPDATE topics SET deleted_at = %s, is_deleted = true
		WHERE id IN (%s) AND %s
		RETURNING %s`,
		deletedAtExpr, strings.Join(placeholders, ", "), scope, topicColumns)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("soft delete topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("soft delete topics", ctx, err)
	}
	return records, nil
}

// SoftDelete stamps deleted_at and is_deleted = true on live topics in scope
// and returns the updated rows. Rows already trashed are left untouched (the
// ownership predicate excludes them), matching TopicModel.softDelete. It does
// not write the trash_items registry; see README gaps.
func (s *TopicStore) SoftDelete(
	ctx context.Context,
	ids []string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("soft delete topics", ctx); err != nil {
		return nil, err
	}
	return s.softDeleteByIDs(ctx, ids, opts)
}

// SoftDeleteBySessionID mirrors TopicModel.softDeleteBySessionId.
func (s *TopicStore) SoftDeleteBySessionID(
	ctx context.Context,
	sessionID *string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("soft delete topics by session", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	deletedAtExpr := b.add(s.softDeleteTimestamp(opts))
	match := sessionMatch("session_id", b, sessionID)
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		UPDATE topics SET deleted_at = %s, is_deleted = true
		WHERE %s AND %s
		RETURNING %s`, deletedAtExpr, match, scope, topicColumns), b.args...)
	if err != nil {
		return nil, mapDBError("soft delete topics by session", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("soft delete topics by session", ctx, err)
	}
	return records, nil
}

// SoftDeleteByGroupID mirrors TopicModel.softDeleteByGroupId.
func (s *TopicStore) SoftDeleteByGroupID(
	ctx context.Context,
	groupID *string,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("soft delete topics by group", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	deletedAtExpr := b.add(s.softDeleteTimestamp(opts))
	match := groupMatch("group_id", b, groupID)
	scope := s.sweepScopeSQL(b, opts.RestrictToCreator)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		UPDATE topics SET deleted_at = %s, is_deleted = true
		WHERE %s AND %s
		RETURNING %s`, deletedAtExpr, match, scope, topicColumns), b.args...)
	if err != nil {
		return nil, mapDBError("soft delete topics by group", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("soft delete topics by group", ctx, err)
	}
	return records, nil
}

// SoftDeleteAll trashes every live topic created by the caller in scope,
// mirroring TopicModel.softDeleteAll.
func (s *TopicStore) SoftDeleteAll(
	ctx context.Context,
	opts SoftDeleteOptions,
) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("soft delete all topics", ctx); err != nil {
		return nil, err
	}
	b := &queryBuilder{}
	deletedAtExpr := b.add(s.softDeleteTimestamp(opts))
	scope := s.mineSQL(b)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		UPDATE topics SET deleted_at = %s, is_deleted = true
		WHERE %s
		RETURNING %s`, deletedAtExpr, scope, topicColumns), b.args...)
	if err != nil {
		return nil, mapDBError("soft delete all topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("soft delete all topics", ctx, err)
	}
	return records, nil
}

// Restore clears deleted_at/is_deleted on trashed topics in the caller's
// trash scope (ownership ignoring the recycle-bin predicate, still honoring
// workspace/visibility and visitor exclusion), mirroring TopicModel.restore.
// Only rows with is_deleted IS TRUE are touched; live rows are left alone.
func (s *TopicStore) Restore(ctx context.Context, ids []string) ([]*TopicRecord, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("restore topics", ctx); err != nil {
		return nil, err
	}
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
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("restore topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanTopicRows(rows)
	if err != nil {
		return nil, mapDBError("restore topics", ctx, err)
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

// Purge hard-deletes trashed topics in the caller's trash scope and returns
// the removed ids. Live rows are untouched (a restore wins over a stale purge
// read), matching TopicModel.purge. FK cascades are left to PostgreSQL.
func (s *TopicStore) Purge(ctx context.Context, ids []string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError("purge topics", ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []string{}, nil
	}
	b := &queryBuilder{}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = b.add(id)
	}
	scope := s.trashScopeSQL(b)
	query := fmt.Sprintf(`
		DELETE FROM topics
		WHERE id IN (%s) AND %s AND is_deleted IS TRUE
		RETURNING id`, strings.Join(placeholders, ", "), scope)
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("purge topics", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	removed := make([]string, 0, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, mapDBError("scan purged topic id", ctx, err)
		}
		removed = append(removed, id)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate purged topic ids", ctx, err)
	}
	return removed, nil
}
