package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/platform/ftsoutbox"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// Query lists visible live threads with optional filters, updated_at DESC
// ordering, pagination and total count. Type/status filter values are validated
// against the baseline enums.
func (s *ThreadStore) Query(
	ctx context.Context,
	params QueryThreadsParams,
) (QueryThreadsResult, error) {
	if s == nil || s.db == nil {
		return QueryThreadsResult{}, ErrNilDB
	}
	if err := contextError("query threads", ctx); err != nil {
		return QueryThreadsResult{}, err
	}
	for _, value := range params.Types {
		if err := validateThreadType("query threads", value); err != nil {
			return QueryThreadsResult{}, err
		}
	}
	for _, value := range params.Statuses {
		if err := validateThreadStatus("query threads", &value); err != nil {
			return QueryThreadsResult{}, err
		}
	}
	current := params.Current
	pageSize := params.PageSize
	if pageSize == 0 {
		pageSize = DefaultThreadQueryPageSize
	}
	if current < 0 || pageSize < 0 {
		return QueryThreadsResult{}, invalidInputError("query threads", "negative pagination values")
	}
	offset := current * pageSize
	if offset < 0 {
		return QueryThreadsResult{}, invalidInputError("query threads", "pagination offset overflow")
	}

	b := &queryBuilder{}
	conditions := make([]string, 0, 12)
	conditions = append(conditions, s.threadOwnershipSQL(b))

	if params.TopicID != nil {
		conditions = append(conditions, "threads.topic_id = "+b.add(*params.TopicID))
	}
	if params.ParentThreadID != nil {
		if *params.ParentThreadID == "" {
			conditions = append(conditions, "threads.parent_thread_id IS NULL")
		} else {
			conditions = append(conditions, "threads.parent_thread_id = "+b.add(*params.ParentThreadID))
		}
	}
	if params.AgentID != nil {
		if *params.AgentID == "" {
			conditions = append(conditions, "threads.agent_id IS NULL")
		} else {
			conditions = append(conditions, "threads.agent_id = "+b.add(*params.AgentID))
		}
	}
	if params.GroupID != nil {
		if *params.GroupID == "" {
			conditions = append(conditions, "threads.group_id IS NULL")
		} else {
			conditions = append(conditions, "threads.group_id = "+b.add(*params.GroupID))
		}
	}
	if len(params.Types) > 0 {
		conditions = append(conditions, addInCondition(b, "threads.type", params.Types))
	}
	if len(params.Statuses) > 0 {
		conditions = append(conditions, addInCondition(b, "threads.status", params.Statuses))
	}

	where := strings.Join(conditions, " AND ")
	var total int64
	if err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT count(*) FROM threads WHERE %s`, where), b.args...,
	).Scan(&total); err != nil {
		return QueryThreadsResult{}, mapDBError("count threads", ctx, err)
	}

	itemArgs := append([]any(nil), b.args...)
	limitPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, pageSize)
	offsetPlaceholder := fmt.Sprintf("$%d", len(itemArgs)+1)
	itemArgs = append(itemArgs, offset)
	itemsQuery := fmt.Sprintf(
		`SELECT %s FROM threads WHERE %s ORDER BY threads.updated_at DESC, threads.id ASC LIMIT %s OFFSET %s`,
		threadColumns, where, limitPlaceholder, offsetPlaceholder,
	)

	rows, err := s.db.QueryContext(ctx, itemsQuery, itemArgs...)
	if err != nil {
		return QueryThreadsResult{}, mapDBError("query threads", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*ThreadRecord, 0)
	for rows.Next() {
		rec, scanErr := scanThread(rows)
		if scanErr != nil {
			return QueryThreadsResult{}, mapDBError("scan thread row", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return QueryThreadsResult{}, mapDBError("iterate thread rows", ctx, err)
	}
	return QueryThreadsResult{Items: items, Total: total}, nil
}

// Delete hard-deletes one visible live thread and returns the affected row
// count. Foreign keys cascade/SET NULL (messages.thread_id ON DELETE CASCADE;
// child parent_thread_id ON DELETE SET NULL).
func (s *ThreadStore) Delete(ctx context.Context, id string) (int64, error) {
	const op = "delete thread"
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.threadOwnershipSQL(b)
	matched, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(
		`SELECT threads.id FROM threads WHERE threads.id = %s AND %s FOR UPDATE`,
		idExpr, scope,
	), b.args...)
	if err != nil {
		return 0, err
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{ThreadIDs: matched},
	)
	if err != nil {
		return 0, mapDBError("collect thread delete cascade", ctx, err)
	}
	deleted, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(
		`DELETE FROM threads WHERE threads.id = %s AND %s RETURNING threads.id`, idExpr, scope,
	), b.args...)
	if err != nil {
		return 0, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, "thread", deleted,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit "+op, ctx, err)
	}
	return int64(len(deleted)), nil
}

// DeleteAll hard-deletes every visible live thread created by the caller in
// caller scope (ThreadModel.deleteAll / mine).
func (s *ThreadStore) DeleteAll(ctx context.Context) (int64, error) {
	const op = "delete all threads"
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, mapDBError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	b := &queryBuilder{}
	scope := s.threadMineSQL(b)
	matched, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(
		`SELECT threads.id FROM threads WHERE %s FOR UPDATE`, scope,
	), b.args...)
	if err != nil {
		return 0, err
	}
	cascade, err := ftsoutbox.CollectCascadeTx(
		ctx, tx, ftsoutbox.CascadeSeed{ThreadIDs: matched},
	)
	if err != nil {
		return 0, mapDBError("collect delete all thread cascade", ctx, err)
	}
	deleted, err := queryStringIDsTx(ctx, tx, op, fmt.Sprintf(
		`DELETE FROM threads WHERE %s RETURNING threads.id`, scope,
	), b.args...)
	if err != nil {
		return 0, err
	}
	if err := enqueueMessageIDsTx(
		ctx, tx, cascade.MessageIDs, queue.OutboxPriorityDestructive,
	); err != nil {
		return 0, err
	}
	if err := removeTrashRowsForResourcesTx(
		ctx, tx, op, s.userID, s.workspaceID, "thread", deleted,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, mapDBError("commit "+op, ctx, err)
	}
	return int64(len(deleted)), nil
}
