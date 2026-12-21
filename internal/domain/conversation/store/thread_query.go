package store

import (
	"context"
	"fmt"
	"strings"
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
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete thread", ctx); err != nil {
		return 0, err
	}
	if id == "" {
		return 0, nil
	}
	b := &queryBuilder{}
	idExpr := b.add(id)
	scope := s.threadOwnershipSQL(b)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM threads WHERE threads.id = %s AND %s`, idExpr, scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete thread", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete thread rows affected", ctx, err)
	}
	return deleted, nil
}

// DeleteAll hard-deletes every visible live thread created by the caller in
// caller scope (ThreadModel.deleteAll / mine).
func (s *ThreadStore) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, ErrNilDB
	}
	if err := contextError("delete all threads", ctx); err != nil {
		return 0, err
	}
	b := &queryBuilder{}
	scope := s.threadMineSQL(b)
	result, err := s.db.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM threads WHERE %s`, scope,
	), b.args...)
	if err != nil {
		return 0, mapDBError("delete all threads", ctx, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, mapDBError("delete all threads rows affected", ctx, err)
	}
	return deleted, nil
}
