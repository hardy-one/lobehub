package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// requireTaskForCollab enforces the parent task visibility and project guard
// shared by task comments and activities. When tx is set the visible task row
// is locked FOR UPDATE so callers serialize against concurrent visibility or
// deletion changes; otherwise the read uses q.
func requireTaskForCollab(
	ctx context.Context,
	tasks *TaskStore,
	q queryRower,
	tx *sql.Tx,
	taskID string,
	write bool,
) (*TaskRecord, error) {
	if tasks == nil || tasks.db == nil {
		return nil, ErrNilDB
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	var (
		task *TaskRecord
		err  error
	)
	if tx != nil {
		task, err = tasks.lockTaskInScope(ctx, tx, taskID)
	} else {
		task, err = tasks.findTaskInScope(ctx, q, taskID)
		if err == nil && task == nil {
			err = ErrTaskNotFound
		}
	}
	if err != nil {
		return nil, err
	}
	if task.ProjectID != nil {
		if _, err := tasks.projectAccess(ctx, q, *task.ProjectID, write); err != nil {
			return nil, err
		}
	}
	return task, nil
}

// taskChildReadScopeSQL mirrors baseline commentsOwnership / activitiesOwnership
// for a child row table. Child rows mirror the parent task's visibility and
// workspace, while the task creator keeps seeing every row of their task
// (including rows other members wrote while it was public). Personal scope is
// always confined to the bound user and workspace_id IS NULL.
func (s *TaskStore) taskChildReadScopeSQL(
	b *taskSQLBuilder,
	alias string,
	task *TaskRecord,
) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		if task != nil && task.CreatedByUserID == s.userID {
			return fmt.Sprintf("%sworkspace_id = %s", prefix, wsExpr)
		}
		userExpr := b.bind(s.userID)
		return fmt.Sprintf(
			"%sworkspace_id = %s AND (%svisibility = 'public' OR %suser_id = %s)",
			prefix, wsExpr, prefix, prefix, userExpr,
		)
	}
	userExpr := b.bind(s.userID)
	return fmt.Sprintf("%sworkspace_id IS NULL AND %suser_id = %s", prefix, prefix, userExpr)
}

// requireAgentUsable asserts that agentID names an agent the bound caller may
// use in this scope: a live public agent of the same workspace or one the
// caller owns (personal mode: only the caller's own agent with no workspace).
// Cross-scope and private-foreign agents fold into ErrTaskAgentNotFound.
func (s *TaskStore) requireAgentUsable(
	ctx context.Context,
	q queryRower,
	agentID string,
) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return ErrTaskAgentNotFound
	}
	var (
		one int
		err error
	)
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1
				AND workspace_id = $2
				AND is_deleted IS NOT TRUE
				AND (visibility = 'public' OR user_id = $3)
			LIMIT 1`,
			agentID, s.workspaceID, s.userID,
		).Scan(&one)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM agents
			WHERE id = $1
				AND workspace_id IS NULL
				AND user_id = $2
				AND is_deleted IS NOT TRUE
			LIMIT 1`,
			agentID, s.userID,
		).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskAgentNotFound
	}
	return err
}

// requireBriefAccessible asserts that briefID belongs to the bound caller in
// the same workspace (or personal scope). Briefs are per-user notifications,
// not workspace-shared content (baseline BriefModel.ownership).
func (s *TaskCommentStore) requireBriefAccessible(
	ctx context.Context,
	q queryRower,
	briefID string,
) error {
	briefID = strings.TrimSpace(briefID)
	if briefID == "" {
		return ErrTaskBriefNotFound
	}
	var (
		one int
		err error
	)
	if s.workspaceID != "" {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM briefs
			WHERE id = $1 AND user_id = $2 AND workspace_id = $3
			LIMIT 1`,
			briefID, s.userID, s.workspaceID,
		).Scan(&one)
	} else {
		err = q.QueryRowContext(ctx, `
			SELECT 1 FROM briefs
			WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL
			LIMIT 1`,
			briefID, s.userID,
		).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskBriefNotFound
	}
	return err
}
