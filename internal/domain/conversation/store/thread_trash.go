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

func (s *ThreadStore) threadTrashScopeSQL(b *queryBuilder, requireLiveTopic bool) string {
	base := b.workspaceScopeQualified("threads", s.userID, s.workspaceID, false, true, true)
	if !requireLiveTopic {
		return "(" + base + ")"
	}
	topicScope := b.topicOwnershipSQL(s.userID, s.workspaceID, s.includeShareVisitor)
	fence := fmt.Sprintf(
		"EXISTS (SELECT 1 FROM topics WHERE topics.id = threads.topic_id AND %s)",
		topicScope,
	)
	return "(" + base + " AND " + fence + ")"
}

func scanThreadRows(rows *sql.Rows) ([]*ThreadRecord, error) {
	records := make([]*ThreadRecord, 0)
	for rows.Next() {
		rec, err := scanThread(rows)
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

func (s *ThreadStore) threadProjectIDsTx(
	ctx context.Context,
	tx dbTX,
	op string,
	threads []*ThreadRecord,
) (map[string]*string, error) {
	topicIDs := make([]string, 0, len(threads))
	seen := make(map[string]struct{}, len(threads))
	for _, rec := range threads {
		if _, ok := seen[rec.TopicID]; ok {
			continue
		}
		seen[rec.TopicID] = struct{}{}
		topicIDs = append(topicIDs, rec.TopicID)
	}
	if len(topicIDs) == 0 {
		return map[string]*string{}, nil
	}
	b := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, project_id FROM topics WHERE id = ANY(%s::text[])`,
		b.add(topicIDs)), b.args...)
	if err != nil {
		return nil, mapDBError(op+" lookup topic projects", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	projects := make(map[string]*string, len(topicIDs))
	for rows.Next() {
		var (
			id        string
			projectID sql.NullString
		)
		if scanErr := rows.Scan(&id, &projectID); scanErr != nil {
			return nil, mapDBError(op+" scan topic project", ctx, scanErr)
		}
		projects[id] = nullableString(projectID)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(op+" iterate topic projects", ctx, err)
	}
	return projects, nil
}

func (s *ThreadStore) softDeleteTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
	opts SoftDeleteOptions,
) ([]*ThreadRecord, error) {
	if len(ids) == 0 {
		return []*ThreadRecord{}, nil
	}
	stamp := opts.DeletedAt
	if stamp.IsZero() {
		stamp = s.now()
	}
	b := &queryBuilder{}
	stampExpr := b.add(stamp)
	idCond := addTextInClause(b, "threads.id", ids)
	scope := s.threadOwnershipSQL(b)
	if opts.RestrictToCreator {
		scope = fmt.Sprintf("(%s AND threads.user_id = %s)", scope, b.add(s.userID))
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE threads
		SET deleted_at = %s, is_deleted = true
		WHERE %s AND %s
		RETURNING %s`, stampExpr, idCond, scope, threadColumns), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanThreadRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	if len(records) == 0 {
		return records, nil
	}
	projectIDs, err := s.threadProjectIDsTx(ctx, tx, op, records)
	if err != nil {
		return nil, err
	}
	for _, rec := range records {
		meta := map[string]any{"topicId": rec.TopicID, "type": rec.Type}
		if rec.ParentThreadID != nil {
			meta["parentThreadId"] = *rec.ParentThreadID
		}
		title := core.TrashTitle(rec.Title, 0)
		if title == nil {
			title = core.TrashTitle(rec.Content, core.TrashMessageTitleLength)
		}
		entry := trashEntry{
			ResourceType: core.TrashResourceTypeThread,
			ResourceID:   rec.ID,
			Title:        title,
			Meta:         meta,
			ProjectID:    projectIDs[rec.TopicID],
		}
		if _, err := registerTrashRootTx(
			ctx, tx, op, s.userID, s.workspaceID, entry, stamp,
		); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// SoftDelete stamps deleted_at and is_deleted = true on live threads in caller
// scope and registers each stamped thread as a recycle-bin root in the same
// transaction.
func (s *ThreadStore) SoftDelete(
	ctx context.Context,
	ids []string,
	opts SoftDeleteOptions,
) ([]*ThreadRecord, error) {
	const op = "soft delete threads"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*ThreadRecord{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	records, err := s.softDeleteTx(ctx, tx, op, ids, opts)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit "+op, ctx, err)
	}
	return records, nil
}

func (s *ThreadStore) restoreTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
) ([]*ThreadRecord, error) {
	if len(ids) == 0 {
		return []*ThreadRecord{}, nil
	}
	b := &queryBuilder{}
	idCond := addTextInClause(b, "threads.id", ids)
	scope := s.threadTrashScopeSQL(b, true)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE threads
		SET deleted_at = NULL, is_deleted = NULL
		WHERE %s AND %s AND threads.is_deleted IS TRUE
		RETURNING %s`, idCond, scope, threadColumns), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	records, err := scanThreadRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	if len(records) == 0 {
		return records, nil
	}
	restoredIDs := make([]string, len(records))
	for i, rec := range records {
		restoredIDs[i] = rec.ID
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeThread, restoredIDs,
	); err != nil {
		return nil, err
	}
	return records, nil
}

// Restore clears the recycle-bin stamps on trashed threads in caller scope and
// removes their registry rows in the same transaction.
func (s *ThreadStore) Restore(ctx context.Context, ids []string) ([]*ThreadRecord, error) {
	const op = "restore threads"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*ThreadRecord{}, nil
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

func (s *ThreadStore) purgeTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	ids []string,
) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	b := &queryBuilder{}
	idCond := addTextInClause(b, "threads.id", ids)
	scope := s.threadTrashScopeSQL(b, false)
	matched, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(`
		SELECT id FROM threads
		WHERE %s AND %s AND threads.is_deleted IS TRUE
		FOR UPDATE`, idCond, scope), b.args...)
	if err != nil {
		return nil, err
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{ThreadIDs: matched},
	)
	if err != nil {
		return nil, mapDBError("collect purge thread cascade", ctx, err)
	}
	removed, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(`
		DELETE FROM threads
		WHERE %s AND %s AND threads.is_deleted IS TRUE
		RETURNING id`, idCond, scope), b.args...)
	if err != nil {
		return nil, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return nil, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, core.TrashResourceTypeThread, removed,
	); err != nil {
		return nil, err
	}
	return orderStrings(ids, removed), nil
}

// Purge permanently deletes trashed threads in caller scope and removes their
// registry rows in the same transaction.
func (s *ThreadStore) Purge(ctx context.Context, ids []string) ([]string, error) {
	const op = "purge threads"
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

// FindTrashedByIDs returns trashed threads in caller trash scope by id,
// preserving input order and de-duplicating ids.
func (s *ThreadStore) FindTrashedByIDs(ctx context.Context, ids []string) ([]*ThreadRecord, error) {
	const op = "find trashed threads"
	if s == nil || s.db == nil {
		return nil, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []*ThreadRecord{}, nil
	}
	unique := uniqueStrings(ids)
	b := &queryBuilder{}
	idCond := addTextInClause(b, "threads.id", unique)
	scope := s.threadTrashScopeSQL(b, false)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM threads
		WHERE %s AND %s AND threads.is_deleted IS TRUE`,
		threadColumns, idCond, scope), b.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	defer func() { _ = rows.Close() }()
	records, err := scanThreadRows(rows)
	if err != nil {
		return nil, mapDBError(op+" scan", ctx, err)
	}
	byID := make(map[string]*ThreadRecord, len(records))
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	ordered := make([]*ThreadRecord, 0, len(byID))
	for _, id := range unique {
		if rec, ok := byID[id]; ok {
			ordered = append(ordered, rec)
		}
	}
	return ordered, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func orderStrings(preferred, values []string) []string {
	found := make(map[string]struct{}, len(values))
	for _, value := range values {
		found[value] = struct{}{}
	}
	ordered := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range uniqueStrings(preferred) {
		if _, ok := found[value]; !ok {
			continue
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		ordered = append(ordered, value)
	}
	for _, value := range values {
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		ordered = append(ordered, value)
	}
	return ordered
}
