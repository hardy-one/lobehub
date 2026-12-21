package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// TaskSubtreeVisibilityResult is the root row plus how many task rows changed.
type TaskSubtreeVisibilityResult struct {
	Root         *TaskRecord
	UpdatedCount int64
}

// TaskTreeMoveResult is the new root row plus how many task rows changed.
type TaskTreeMoveResult struct {
	Root       *TaskRecord
	MovedCount int32
}

// ValidateAssignee checks an assignee agent/user against the same scope and
// role rules CreateTask/UpdateTask enforce (without the per-task visibility
// compatibility check). It is exported so batch writes fail the whole request
// on a bad assignee before touching any task row.
func (s *TaskStore) ValidateAssignee(
	ctx context.Context,
	assigneeUser *string,
	assigneeAgent *string,
) error {
	if err := s.ready("validate task assignee"); err != nil {
		return err
	}
	if err := contextError("validate task assignee", ctx); err != nil {
		return err
	}
	if err := mapKnownError("authorize validate task assignee", ctx, s.authorize(ctx, s.db, true)); err != nil {
		return err
	}
	return mapKnownError("validate task assignee", ctx,
		s.validateAssigneeBase(ctx, s.db, assigneeUser, assigneeAgent))
}

func (s *TaskStore) validateAssigneeBase(
	ctx context.Context,
	q queryRower,
	assigneeUser *string,
	assigneeAgent *string,
) error {
	if assigneeAgent != nil {
		agentID := strings.TrimSpace(*assigneeAgent)
		if agentID == "" {
			return ErrTaskAgentNotFound
		}
		if err := s.requireAgentUsable(ctx, q, agentID); err != nil {
			return err
		}
		var agentVisibility sql.NullString
		if err := q.QueryRowContext(ctx,
			`SELECT visibility FROM agents WHERE id = $1 LIMIT 1`, agentID,
		).Scan(&agentVisibility); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrTaskAgentNotFound
			}
			return err
		}
		_ = agentVisibility
	}
	if assigneeUser != nil {
		userID := strings.TrimSpace(*assigneeUser)
		if userID == "" {
			return ErrTaskAssigneeNotFound
		}
		if s.workspaceID == "" {
			if userID != s.userID {
				return ErrTaskAssigneeNotFound
			}
		} else {
			membership, found, err := lookupActiveMembership(ctx, q, s.workspaceID, userID)
			if err != nil {
				return err
			}
			if !found || !core.IsEditorRole(membership.Role) {
				return ErrTaskAssigneeNotFound
			}
		}
	}
	return nil
}

func (s *TaskStore) validateAssigneePair(
	ctx context.Context,
	q queryRower,
	taskVisibility string,
	creatorUserID string,
	assigneeUser *string,
	assigneeAgent *string,
) error {
	if err := s.validateAssigneeBase(ctx, q, assigneeUser, assigneeAgent); err != nil {
		return err
	}
	if assigneeAgent != nil {
		agentID := strings.TrimSpace(*assigneeAgent)
		var agentVisibility sql.NullString
		if err := q.QueryRowContext(ctx,
			`SELECT visibility FROM agents WHERE id = $1 LIMIT 1`, agentID,
		).Scan(&agentVisibility); err != nil {
			return err
		}
		if taskVisibility == "public" && agentVisibility.Valid && agentVisibility.String == "private" {
			return fmt.Errorf("%w: a public task cannot be assigned to a private agent", ErrInvalidInput)
		}
	}
	if assigneeUser != nil && taskVisibility == "private" &&
		strings.TrimSpace(*assigneeUser) != creatorUserID {
		return fmt.Errorf("%w: a private task can only be assigned to its creator", ErrInvalidInput)
	}
	return nil
}

func (s *TaskStore) validateParentChange(
	ctx context.Context,
	tx *sql.Tx,
	current *TaskRecord,
	parentID string,
	visibility string,
) error {
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return nil
	}
	if parentID == current.ID {
		return fmt.Errorf("%w: task cannot be its own parent", ErrInvalidInput)
	}
	parent, err := s.requireTaskReadable(ctx, tx, parentID)
	if err != nil {
		return err
	}
	if parent.Visibility == "private" && visibility == "public" {
		return fmt.Errorf("%w: a subtask cannot be more public than its parent", ErrInvalidInput)
	}
	var descendant int
	err = tx.QueryRowContext(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id FROM tasks WHERE id = $1
			UNION ALL
			SELECT t.id FROM tasks t JOIN tree tt ON t.parent_task_id = tt.id
		)
		SELECT 1 FROM tree WHERE id = $2 LIMIT 1`, current.ID, parentID).Scan(&descendant)
	if err == nil {
		return fmt.Errorf("%w: task cannot be parented to its own descendant", ErrInvalidInput)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// MoveTreeToProject files a root task with no project and its full subtree
// under projectID (baseline TaskModel.moveUnfiledTreeToProject).
func (s *TaskStore) MoveTreeToProject(
	ctx context.Context,
	id string,
	projectID string,
) (*TaskTreeMoveResult, error) {
	if err := s.ready("move task tree"); err != nil {
		return nil, err
	}
	if err := contextError("move task tree", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	projectID = strings.TrimSpace(projectID)
	if id == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin move task tree transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize move task tree", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	if _, err := s.projectAccess(ctx, tx, projectID, true); err != nil {
		return nil, mapKnownError("authorize move task tree project", ctx, err)
	}

	root, err := s.lockTaskInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownError("lock task tree root", ctx, err)
	}
	if root.ParentTaskID != nil {
		return nil, fmt.Errorf("%w: has_parent", ErrTaskTreeMoveInvalid)
	}
	if root.ProjectID != nil {
		return nil, fmt.Errorf("%w: filed_task", ErrTaskTreeMoveInvalid)
	}

	b := &taskSQLBuilder{}
	rootScope := s.taskScopeSQL(b, "")
	childScope := s.taskScopeSQL(b, "t")
	rootArg := b.bind(id)
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		WITH RECURSIVE tree AS (
			SELECT id, project_id FROM tasks
			WHERE id = %s AND %s AND is_deleted IS NOT TRUE
			UNION ALL
			SELECT t.id, t.project_id FROM tasks t
			JOIN tree tt ON t.parent_task_id = tt.id
			WHERE %s AND t.is_deleted IS NOT TRUE
		)
		SELECT id, project_id FROM tree`, rootArg, rootScope, childScope), b.args...)
	if err != nil {
		return nil, mapKnownError("load task tree", ctx, err)
	}
	seen := map[string]bool{root.ID: true}
	treeIDs := []string{root.ID}
	for rows.Next() {
		var (
			taskID   string
			taskProj sql.NullString
		)
		if scanErr := rows.Scan(&taskID, &taskProj); scanErr != nil {
			_ = rows.Close()
			return nil, mapKnownError("scan task tree", ctx, scanErr)
		}
		if seen[taskID] {
			continue
		}
		seen[taskID] = true
		if taskProj.Valid && taskProj.String != "" {
			_ = rows.Close()
			return nil, fmt.Errorf("%w: filed_subtask", ErrTaskTreeMoveInvalid)
		}
		treeIDs = append(treeIDs, taskID)
	}
	if err := rows.Close(); err != nil {
		return nil, mapKnownError("close task tree rows", ctx, err)
	}
	if err := rows.Err(); err != nil {
		return nil, mapKnownError("iterate task tree", ctx, err)
	}

	var externalLink int
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT 1
		FROM task_dependencies d
		INNER JOIN tasks outside_task
			ON (outside_task.id = d.depends_on_id AND d.task_id = ANY($1))
			OR (outside_task.id = d.task_id AND d.depends_on_id = ANY($1))
		WHERE NOT (outside_task.id = ANY($1))
			AND outside_task.is_deleted IS NOT TRUE
			AND outside_task.project_id IS DISTINCT FROM $2
		LIMIT 1`), treeIDs, projectID).Scan(&externalLink)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, mapKnownError("check external task dependencies", ctx, err)
	}
	if err == nil {
		return nil, fmt.Errorf("%w: external_dependency", ErrTaskTreeMoveInvalid)
	}

	now := s.now()
	updateBuilder := &taskSQLBuilder{}
	projectArg := updateBuilder.bind(projectID)
	nowArg := updateBuilder.bind(now)
	where := s.taskScopeSQL(updateBuilder, "")
	rootIDArg := updateBuilder.bind(root.ID)
	updated, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE tasks SET project_id = %s, updated_at = %s
		WHERE id = %s AND %s
		RETURNING %s`, projectArg, nowArg, rootIDArg, where, taskColumns),
		updateBuilder.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTaskNotFound
		}
		return nil, mapKnownError("update task tree root", ctx, err)
	}
	if len(treeIDs) > 1 {
		childBuilder := &taskSQLBuilder{}
		childProject := childBuilder.bind(projectID)
		childNow := childBuilder.bind(now)
		childIDs := childBuilder.bind(treeIDs)
		childWhere := s.taskScopeSQL(childBuilder, "")
		rootExclude := childBuilder.bind(root.ID)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE tasks SET project_id = %s, updated_at = %s
			WHERE id = ANY(%s) AND id <> %s AND %s`,
			childProject, childNow, childIDs, rootExclude, childWhere),
			childBuilder.args...,
		); err != nil {
			return nil, mapKnownError("update task tree descendants", ctx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit move task tree", ctx, err)
	}
	return &TaskTreeMoveResult{Root: updated, MovedCount: int32(len(treeIDs))}, nil
}

// UpdateSubtreeVisibility moves a task and its subtree to visibility,
// optionally taking ownership of another member's public subtree when
// demoting it to private (baseline TaskSubtreeRepository.updateVisibility).
func (s *TaskStore) UpdateSubtreeVisibility(
	ctx context.Context,
	id string,
	visibility string,
	takeOwnership bool,
) (*TaskSubtreeVisibilityResult, error) {
	if err := s.ready("update task subtree visibility"); err != nil {
		return nil, err
	}
	if err := contextError("update task subtree visibility", ctx); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if !core.IsTaskVisibility(visibility) {
		return nil, fmt.Errorf("%w: task visibility must be private or public", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update task visibility transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize update task visibility", ctx, s.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	root, err := s.lockTaskInScope(ctx, tx, id)
	if err != nil {
		return nil, mapKnownError("lock task visibility root", ctx, err)
	}
	if root.ProjectID != nil {
		if _, err := s.projectAccess(ctx, tx, *root.ProjectID, true); err != nil {
			return nil, mapKnownError("authorize task visibility project", ctx, err)
		}
	}
	if root.Visibility == visibility {
		if err := tx.Commit(); err != nil {
			return nil, mapDBError("commit unchanged task visibility", ctx, err)
		}
		return &TaskSubtreeVisibilityResult{Root: root, UpdatedCount: 0}, nil
	}

	descendants, err := s.visibleDescendantIDs(ctx, tx, root.ID)
	if err != nil {
		return nil, mapKnownError("load task subtree", ctx, err)
	}
	taskIDs := append([]string{root.ID}, descendants...)
	now := s.now()

	if takeOwnership && visibility == "private" && root.CreatedByUserID != s.userID && s.workspaceID != "" {
		lockedIDs, lockedStatuses, lockErr := s.lockWholeSubtree(ctx, tx, root.ID)
		if lockErr != nil {
			return nil, mapKnownError("lock whole task subtree", ctx, lockErr)
		}
		visibleSet := make(map[string]bool, len(taskIDs))
		for _, taskID := range taskIDs {
			visibleSet[taskID] = true
		}
		for _, taskID := range lockedIDs {
			if !visibleSet[taskID] {
				return nil, ErrTaskTakeoverHiddenSubtasks
			}
		}
		for _, status := range lockedStatuses {
			if status == "running" {
				return nil, ErrTaskTakeoverRunning
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET automation_mode = NULL,
				created_by_user_id = $1,
				status = CASE WHEN status = 'scheduled' THEN 'backlog' ELSE status END,
				updated_at = $2
			WHERE id = ANY($3)`,
			s.userID, now, taskIDs,
		); err != nil {
			return nil, mapKnownError("take over task subtree", ctx, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE works SET user_id = $1, updated_at = $2
			WHERE resource_type = 'task' AND resource_id = ANY($3)
				AND user_id = $4
				AND workspace_id IS NOT DISTINCT FROM $5`,
			s.userID, now, taskIDs, root.CreatedByUserID, nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		); err != nil {
			return nil, mapKnownError("reassign task works owner", ctx, err)
		}
	}

	if visibility == "private" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET assignee_user_id = NULL
			WHERE id = ANY($1)
				AND assignee_user_id IS NOT NULL
				AND assignee_user_id <> created_by_user_id`,
			taskIDs,
		); err != nil {
			return nil, mapKnownError("clear task subtree assignees", ctx, err)
		}
	}

	rootBuilder := &taskSQLBuilder{}
	visArg := rootBuilder.bind(visibility)
	nowArg := rootBuilder.bind(now)
	rootIDArg := rootBuilder.bind(root.ID)
	rootWhere := s.taskOwnershipSQL(rootBuilder, "")
	updated, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE tasks SET visibility = %s, updated_at = %s
		WHERE id = %s AND %s
		RETURNING %s`, visArg, nowArg, rootIDArg, rootWhere, taskColumns),
		rootBuilder.args...,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTaskNotFound
		}
		return nil, mapKnownError("update task visibility root", ctx, err)
	}
	if len(taskIDs) > 1 {
		childBuilder := &taskSQLBuilder{}
		childVis := childBuilder.bind(visibility)
		childNow := childBuilder.bind(now)
		childIDs := childBuilder.bind(taskIDs)
		childWhere := s.taskOwnershipSQL(childBuilder, "")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE tasks SET visibility = %s, updated_at = %s
			WHERE id = ANY(%s) AND %s`, childVis, childNow, childIDs, childWhere),
			childBuilder.args...,
		); err != nil {
			return nil, mapKnownError("update task visibility descendants", ctx, err)
		}
	}
	for _, table := range []string{"task_dependencies", "task_documents"} {
		cb := &taskSQLBuilder{}
		v := cb.bind(visibility)
		ids := cb.bind(taskIDs)
		scope := s.childScopeSQL(cb, "")
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			UPDATE %s SET visibility = %s WHERE task_id = ANY(%s) AND %s`,
			table, v, ids, scope), cb.args...,
		); err != nil {
			return nil, mapKnownError("mirror task child visibility", ctx, err)
		}
	}
	if visibility == "private" {
		for _, table := range []string{"task_topics", "task_comments", "task_activities"} {
			cb := &taskSQLBuilder{}
			v := cb.bind(visibility)
			ids := cb.bind(taskIDs)
			scope := s.childScopeSQL(cb, "")
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
				UPDATE %s SET visibility = %s WHERE task_id = ANY(%s) AND %s`,
				table, v, ids, scope), cb.args...,
			); err != nil {
				return nil, mapKnownError("demote task child visibility", ctx, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE works SET visibility = $1, updated_at = $2
		WHERE resource_type = 'task' AND resource_id = ANY($3)
			AND workspace_id IS NOT DISTINCT FROM $4`,
		visibility, now, taskIDs, nullableStringArg(taskWorkspaceArg(s.workspaceID)),
	); err != nil {
		return nil, mapKnownError("mirror task works visibility", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update task visibility", ctx, err)
	}
	return &TaskSubtreeVisibilityResult{
		Root:         updated,
		UpdatedCount: int64(len(taskIDs)),
	}, nil
}

func (s *TaskStore) visibleDescendantIDs(
	ctx context.Context,
	q queryer,
	rootID string,
) ([]string, error) {
	b := &taskSQLBuilder{}
	rootWhere := s.taskOwnershipSQL(b, "")
	childWhere := s.taskOwnershipSQL(b, "t")
	rootArg := b.bind(rootID)
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		WITH RECURSIVE tree AS (
			SELECT id FROM tasks WHERE id = %s AND %s
			UNION ALL
			SELECT t.id FROM tasks t
			JOIN tree tt ON t.parent_task_id = tt.id
			WHERE %s
		)
		SELECT id FROM tree WHERE id <> %s ORDER BY id`, rootArg, rootWhere, childWhere, rootArg),
		b.args...,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	seen := map[string]bool{rootID: true}
	ids := make([]string, 0)
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			return nil, err
		}
		if seen[taskID] {
			continue
		}
		seen[taskID] = true
		ids = append(ids, taskID)
	}
	return ids, rows.Err()
}

func (s *TaskStore) lockWholeSubtree(
	ctx context.Context,
	tx *sql.Tx,
	rootID string,
) ([]string, []string, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id FROM tasks
			WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
			UNION ALL
			SELECT t.id FROM tasks t
			JOIN tree tt ON t.parent_task_id = tt.id
			WHERE t.workspace_id = $2 AND t.is_deleted IS NOT TRUE
		)
		SELECT id, status FROM tasks
		WHERE id IN (SELECT id FROM tree) AND is_deleted IS NOT TRUE
		FOR UPDATE`, rootID, s.workspaceID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := make([]string, 0)
	statuses := make([]string, 0)
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		statuses = append(statuses, status)
	}
	return ids, statuses, rows.Err()
}

// TaskBatchOutcome is one per-task result of a batch mutation.
type TaskBatchOutcome struct {
	ID      string
	Outcome string
	Reason  string
	Task    *TaskRecord
}

// TaskBatchPatch carries the optional fields of BatchUpdateTasks.
type TaskBatchPatch struct {
	Status          Optional[string]
	Priority        Optional[*int32]
	AssigneeUserID  Optional[*string]
	AssigneeAgentID Optional[*string]
}

func (p TaskBatchPatch) isEmpty() bool {
	return !p.Status.Set && !p.Priority.Set && !p.AssigneeUserID.Set && !p.AssigneeAgentID.Set
}

// BatchUpdateTasks applies one patch to many visible tasks and reports a
// per-task updated/skipped outcome. Validation of a supplied assignee happens
// once up front, matching the baseline request-level rejection.
func (s *TaskStore) BatchUpdateTasks(
	ctx context.Context,
	ids []string,
	patch TaskBatchPatch,
) ([]TaskBatchOutcome, error) {
	if err := s.ready("batch update tasks"); err != nil {
		return nil, err
	}
	if err := contextError("batch update tasks", ctx); err != nil {
		return nil, err
	}
	if patch.isEmpty() {
		return nil, fmt.Errorf("%w: nothing to update", ErrInvalidInput)
	}
	if patch.Status.Set && !core.IsTaskStatus(patch.Status.Value) {
		return nil, fmt.Errorf("%w: unsupported task status %q", ErrInvalidInput, patch.Status.Value)
	}
	if patch.Priority.Set && patch.Priority.Value != nil && !core.IsTaskPriority(*patch.Priority.Value) {
		return nil, fmt.Errorf("%w: task priority must be between 0 and 4", ErrInvalidInput)
	}
	unique, err := s.authorizeBatchIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := s.ValidateAssignee(ctx, patch.AssigneeUserID.Value, patch.AssigneeAgentID.Value); err != nil {
		return nil, err
	}
	return s.runTaskBatch(ctx, unique, func(taskID string, current *TaskRecord) (*TaskRecord, string, error) {
		update := TaskUpdate{
			Status:   patch.Status,
			Priority: patch.Priority,
		}
		if patch.AssigneeUserID.Set {
			update.AssigneeUserID = patch.AssigneeUserID
		}
		if patch.AssigneeAgentID.Set {
			update.AssigneeAgentID = patch.AssigneeAgentID
		}
		changesAssignee := patch.AssigneeUserID.Set || patch.AssigneeAgentID.Set
		if changesAssignee && current.Status == "running" {
			return nil, "running", nil
		}
		changed := false
		if patch.Status.Set && current.Status != patch.Status.Value {
			changed = true
		}
		if patch.Priority.Set && !sameOptionalInt32(current.Priority, patch.Priority.Value) {
			changed = true
		}
		if patch.AssigneeUserID.Set && !sameOptionalString(current.AssigneeUserID, patch.AssigneeUserID.Value) {
			changed = true
		}
		if patch.AssigneeAgentID.Set && !sameOptionalString(current.AssigneeAgentID, patch.AssigneeAgentID.Value) {
			changed = true
		}
		if !changed {
			return nil, "unchanged", nil
		}
		updated, err := s.Update(ctx, taskID, update)
		if err != nil {
			return nil, "", err
		}
		return updated, "", nil
	}), nil
}

// BatchArchiveTasks archives or restores many visible tasks with per-task
// outcomes.
func (s *TaskStore) BatchArchiveTasks(
	ctx context.Context,
	ids []string,
	archived bool,
) ([]TaskBatchOutcome, error) {
	if err := s.ready("batch archive tasks"); err != nil {
		return nil, err
	}
	if err := contextError("batch archive tasks", ctx); err != nil {
		return nil, err
	}
	unique, err := s.authorizeBatchIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return s.runTaskBatch(ctx, unique, func(taskID string, current *TaskRecord) (*TaskRecord, string, error) {
		if archived && current.ArchivedAt != nil {
			return nil, "unchanged", nil
		}
		if !archived && current.ArchivedAt == nil {
			return nil, "unchanged", nil
		}
		var (
			rec *TaskRecord
			err error
		)
		if archived {
			rec, err = s.Archive(ctx, taskID)
		} else {
			rec, err = s.Restore(ctx, taskID)
		}
		if err != nil {
			return nil, "", err
		}
		return rec, "", nil
	}), nil
}

// BatchDeleteTasks hard-deletes many visible tasks with per-task outcomes.
func (s *TaskStore) BatchDeleteTasks(ctx context.Context, ids []string) ([]TaskBatchOutcome, error) {
	if err := s.ready("batch delete tasks"); err != nil {
		return nil, err
	}
	if err := contextError("batch delete tasks", ctx); err != nil {
		return nil, err
	}
	unique, err := s.authorizeBatchIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return s.runTaskBatch(ctx, unique, func(taskID string, current *TaskRecord) (*TaskRecord, string, error) {
		deleted, err := s.Delete(ctx, taskID)
		if err != nil {
			return nil, "", err
		}
		if !deleted {
			return nil, "notFound", nil
		}
		return current, "", nil
	}), nil
}

func (s *TaskStore) authorizeBatchIDs(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: at least one task id is required", ErrInvalidInput)
	}
	if len(ids) > core.TaskBatchMaxIDs {
		return nil, fmt.Errorf("%w: at most %d task ids are allowed", ErrInvalidInput, core.TaskBatchMaxIDs)
	}
	seen := make(map[string]bool, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: task id must not be blank", ErrInvalidInput)
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		unique = append(unique, trimmed)
	}
	if err := s.AuthorizeScope(ctx, true); err != nil {
		return nil, err
	}
	return unique, nil
}

func (s *TaskStore) runTaskBatch(
	ctx context.Context,
	ids []string,
	apply func(id string, current *TaskRecord) (*TaskRecord, string, error),
) []TaskBatchOutcome {
	outcomes := make([]TaskBatchOutcome, 0, len(ids))
	for _, taskID := range ids {
		current, err := s.FindByID(ctx, taskID)
		if err != nil || current == nil {
			outcomes = append(outcomes, TaskBatchOutcome{
				ID: taskID, Outcome: "skipped", Reason: "notFound",
			})
			continue
		}
		updated, skipReason, err := apply(taskID, current)
		if skipReason != "" {
			outcomes = append(outcomes, TaskBatchOutcome{
				ID: taskID, Outcome: "skipped", Reason: skipReason,
			})
			continue
		}
		if err != nil {
			reason := classifyBatchSkipReason(err)
			outcomes = append(outcomes, TaskBatchOutcome{
				ID: taskID, Outcome: "skipped", Reason: reason,
			})
			continue
		}
		outcomes = append(outcomes, TaskBatchOutcome{
			ID: taskID, Outcome: "updated", Task: updated,
		})
	}
	return outcomes
}

func classifyBatchSkipReason(err error) string {
	switch {
	case errors.Is(err, ErrTaskNotFound), errors.Is(err, ErrNotFound):
		return "notFound"
	case errors.Is(err, ErrTaskArchiveBlocked):
		return "running"
	case errors.Is(err, ErrPermissionDenied):
		return "permissionDenied"
	case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrTaskConflict):
		return "invalid"
	default:
		return "failed"
	}
}
