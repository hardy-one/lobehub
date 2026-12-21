package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

// taskSQLBuilder accumulates positional PostgreSQL arguments.
type taskSQLBuilder struct {
	args []any
}

func (b *taskSQLBuilder) bind(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("$%d", len(b.args))
}

func normalizeTaskWorkspaceID(workspaceID *string) string {
	if workspaceID == nil {
		return ""
	}
	return strings.TrimSpace(*workspaceID)
}

func isKnownStoreError(err error) bool {
	return errors.Is(err, ErrInvalidInput) ||
		errors.Is(err, ErrPermissionDenied) ||
		errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrScopeMismatch) ||
		errors.Is(err, ErrTaskNotFound) ||
		errors.Is(err, ErrTaskConflict) ||
		errors.Is(err, ErrTaskProjectNotFound) ||
		errors.Is(err, ErrTaskArchiveBlocked) ||
		errors.Is(err, ErrTaskLabelNotFound) ||
		errors.Is(err, ErrTaskLabelConflict) ||
		errors.Is(err, ErrTaskLabelInvalid) ||
		errors.Is(err, ErrTaskLabelGroupConflict) ||
		errors.Is(err, ErrTaskDependencyInvalid) ||
		errors.Is(err, ErrTaskDependencyConflict) ||
		errors.Is(err, ErrTaskDependencyCycle) ||
		errors.Is(err, ErrTaskDependencyCrossProject) ||
		errors.Is(err, ErrTaskExternalLinkConflict) ||
		errors.Is(err, ErrTaskExternalLinkNotFound) ||
		errors.Is(err, ErrTaskDocumentNotFound) ||
		errors.Is(err, ErrTaskTopicNotFound) ||
		errors.Is(err, ErrTaskAgentNotFound) ||
		errors.Is(err, ErrTaskBriefNotFound) ||
		errors.Is(err, ErrTaskCommentNotFound) ||
		errors.Is(err, ErrTaskCommentConflict) ||
		errors.Is(err, ErrTaskActivityNotFound) ||
		errors.Is(err, ErrTaskActivityConflict) ||
		errors.Is(err, ErrTaskAssigneeNotFound) ||
		errors.Is(err, ErrTaskTreeMoveInvalid) ||
		errors.Is(err, ErrTaskTakeoverHiddenSubtasks) ||
		errors.Is(err, ErrTaskTakeoverRunning)
}

// mapKnownError preserves typed domain errors and context cancellation while
// classifying raw driver errors through mapDBError.
func mapKnownError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if isKnownStoreError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return mapDBError(op, ctx, err)
}

// authorize enforces the bounded context's member/editor boundary. Personal
// scopes have no workspace membership table and only require a caller user id
// (all rows are filtered by user_id in the generated predicates).
func (s *TaskStore) authorize(ctx context.Context, q queryRower, write bool) error {
	if strings.TrimSpace(s.userID) == "" {
		return fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	if s.workspaceID == "" {
		return nil
	}
	if write {
		return requireActiveEditor(ctx, q, s.workspaceID, s.userID)
	}
	return requireActiveMember(ctx, q, s.workspaceID, s.userID)
}

// AuthorizeScope verifies the actor's active member (read) or non-viewer
// editor (write) membership for the store's workspace, or merely requires a
// user id in personal scope.
func (s *TaskStore) AuthorizeScope(ctx context.Context, write bool) error {
	if err := s.ready("authorize scope"); err != nil {
		return err
	}
	if err := contextError("authorize scope", ctx); err != nil {
		return err
	}
	return mapKnownError("authorize scope", ctx, s.authorize(ctx, s.db, write))
}

// AuthorizeProject verifies that projectID is visible in caller scope and, for
// writes, that the actor may edit it (including rejecting project viewers).
func (s *TaskStore) AuthorizeProject(ctx context.Context, projectID string, write bool) error {
	if err := s.ready("authorize project"); err != nil {
		return err
	}
	if err := contextError("authorize project", ctx); err != nil {
		return err
	}
	if err := mapKnownError("authorize project scope", ctx, s.authorize(ctx, s.db, write)); err != nil {
		return err
	}
	_, err := s.projectAccess(ctx, s.db, projectID, write)
	return mapKnownError("authorize project", ctx, err)
}

func (s *TaskStore) taskOwnershipSQL(b *taskSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	userExpr := b.bind(s.userID)
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		return fmt.Sprintf(
			"(%sworkspace_id = %s AND (%svisibility = 'public' OR %screated_by_user_id = %s) AND %sis_deleted IS NOT TRUE)",
			prefix, wsExpr, prefix, prefix, userExpr, prefix,
		)
	}
	return fmt.Sprintf(
		"(%screated_by_user_id = %s AND %sworkspace_id IS NULL AND %sis_deleted IS NOT TRUE)",
		prefix, userExpr, prefix, prefix,
	)
}

// taskScopeSQL is visibility-blind and includes trashed rows: identifier/seq
// allocation must observe every row in the scope because the unique indexes
// span the whole workspace or personal user.
func (s *TaskStore) taskScopeSQL(b *taskSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		return fmt.Sprintf("%sworkspace_id = %s", prefix, wsExpr)
	}
	userExpr := b.bind(s.userID)
	return fmt.Sprintf("%sworkspace_id IS NULL AND %screated_by_user_id = %s", prefix, prefix, userExpr)
}

// childScopeSQL scopes a task-owned child table (task_dependencies,
// task_documents, task_topics, task_external_links) to the same workspace or
// personal user. The parent task access check is performed by each method
// before this predicate is applied; child visibility is therefore inherited
// from the task's visibility.
func (s *TaskStore) childScopeSQL(b *taskSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		return fmt.Sprintf("%sworkspace_id = %s", prefix, wsExpr)
	}
	userExpr := b.bind(s.userID)
	return fmt.Sprintf("%sworkspace_id IS NULL AND %suser_id = %s", prefix, prefix, userExpr)
}

// labelScopeSQL scopes the shared label registry: workspace labels are shared
// by all active members, personal labels live under user_id with no workspace.
func (s *TaskStore) labelScopeSQL(b *taskSQLBuilder, alias string) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	if s.workspaceID != "" {
		wsExpr := b.bind(s.workspaceID)
		return fmt.Sprintf("%sworkspace_id = %s", prefix, wsExpr)
	}
	userExpr := b.bind(s.userID)
	return fmt.Sprintf("%sworkspace_id IS NULL AND %suser_id = %s", prefix, prefix, userExpr)
}

// taskProject is the minimal project projection needed for task guards.
type taskProject struct {
	UserID     string
	Visibility string
	Identifier string
}

// projectAccess verifies that projectID is visible in caller scope and, for
// writes, that the actor may edit it. A project member with the viewer role is
// read-only; a private project is only visible to its creator or a member.
func (s *TaskStore) projectAccess(
	ctx context.Context,
	q queryRower,
	projectID string,
	write bool,
) (*taskProject, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrTaskProjectNotFound
	}

	var (
		project taskProject
		err     error
	)
	if s.workspaceID == "" {
		err = q.QueryRowContext(ctx, `
			SELECT user_id, visibility, COALESCE(identifier, '')
			FROM projects
			WHERE id = $1 AND workspace_id IS NULL AND is_deleted IS NOT TRUE
			LIMIT 1`,
			projectID,
		).Scan(&project.UserID, &project.Visibility, &project.Identifier)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTaskProjectNotFound
		}
		if err != nil {
			return nil, err
		}
		if project.UserID != s.userID {
			return nil, ErrTaskProjectNotFound
		}
		return &project, nil
	}

	membership, found, err := lookupActiveMembership(ctx, q, s.workspaceID, s.userID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%w: actor is not an active workspace member", ErrPermissionDenied)
	}
	if write && !core.IsEditorRole(membership.Role) {
		return nil, fmt.Errorf("%w: actor is not an active workspace editor", ErrPermissionDenied)
	}

	err = q.QueryRowContext(ctx, `
		SELECT user_id, visibility, COALESCE(identifier, '')
		FROM projects
		WHERE id = $1 AND workspace_id = $2 AND is_deleted IS NOT TRUE
		LIMIT 1`,
		projectID,
		s.workspaceID,
	).Scan(&project.UserID, &project.Visibility, &project.Identifier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskProjectNotFound
	}
	if err != nil {
		return nil, err
	}

	var projectRole sql.NullString
	err = q.QueryRowContext(ctx, `
		SELECT role
		FROM project_members
		WHERE project_id = $1 AND workspace_id = $2 AND user_id = $3
		LIMIT 1`,
		projectID,
		s.workspaceID,
		s.userID,
	).Scan(&projectRole)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	isMember := projectRole.Valid

	canRead := project.Visibility == "public" || project.UserID == s.userID || isMember
	if !canRead {
		return nil, ErrTaskProjectNotFound
	}
	if write && isMember && projectRole.String == "viewer" {
		return nil, fmt.Errorf("%w: project viewer cannot modify tasks", ErrPermissionDenied)
	}
	return &project, nil
}

func (s *TaskStore) findTaskInScope(
	ctx context.Context,
	q queryRower,
	id string,
) (*TaskRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	b := &taskSQLBuilder{}
	where := s.taskOwnershipSQL(b, "")
	b.bind(id)
	rec, err := scanTask(q.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM tasks
		WHERE id = $%d AND %s
		LIMIT 1`, taskColumns, len(b.args), where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// lockTaskInScope locks a visible live task FOR UPDATE and returns it, or
// ErrTaskNotFound when the id is absent, trashed or outside caller scope.
func (s *TaskStore) lockTaskInScope(
	ctx context.Context,
	tx *sql.Tx,
	id string,
) (*TaskRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrTaskNotFound
	}
	b := &taskSQLBuilder{}
	where := s.taskOwnershipSQL(b, "")
	b.bind(id)
	rec, err := scanTask(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM tasks
		WHERE id = $%d AND %s
		LIMIT 1
		FOR UPDATE`, taskColumns, len(b.args), where),
		b.args...,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *TaskStore) requireTaskReadable(
	ctx context.Context,
	q queryRower,
	id string,
) (*TaskRecord, error) {
	rec, err := s.findTaskInScope(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, ErrTaskNotFound
	}
	return rec, nil
}
