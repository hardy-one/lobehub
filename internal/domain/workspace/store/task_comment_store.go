package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const taskCommentColumns = `id, task_id, user_id, author_user_id,
	author_agent_id, content, editor_data, brief_id, topic_id,
	accessed_at, created_at, updated_at, workspace_id, visibility`

// TaskCommentRecord mirrors one public.task_comments row. Nullable columns use
// pointers; editor_data decodes any JSON value.
type TaskCommentRecord struct {
	ID            string
	TaskID        string
	UserID        string
	AuthorUserID  *string
	AuthorAgentID *string
	Content       string
	EditorData    any
	BriefID       *string
	TopicID       *string
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WorkspaceID   *string
	Visibility    string
}

// CreateTaskCommentInput is the payload accepted by CreateComment. ID is
// server-generated when empty (explicit ids are supported for internal
// callers/tests). UserID/workspace/visibility/timestamps are bound by the
// store scope and locked parent task.
type CreateTaskCommentInput struct {
	ID            string
	TaskID        string
	Content       string
	EditorData    any
	AuthorAgentID *string
	BriefID       *string
	TopicID       *string
}

// UpdateTaskCommentInput replaces content and editor_data. A nil EditorData
// clears the stored JSON state, matching baseline TaskModel.updateComment.
type UpdateTaskCommentInput struct {
	TaskID     string
	CommentID  string
	Content    string
	EditorData any
}

// TaskCommentListResult is one oldest-first comment page plus the filtered
// total.
type TaskCommentListResult struct {
	Items []*TaskCommentRecord
	Total int64
}

// TaskCommentStore is the PostgreSQL store for public.task_comments. Construct
// one per request from the verified actor scope; it re-checks workspace
// membership, parent task visibility and the parent project guard on every
// operation.
type TaskCommentStore struct {
	db          *sql.DB
	tasks       *TaskStore
	userID      string
	workspaceID string
	now         func() time.Time
}

// NewTaskCommentStore creates a per-request comment store. A nil db is
// accepted; every operation then returns ErrNilDB.
func NewTaskCommentStore(db *sql.DB, opts TaskStoreOptions) *TaskCommentStore {
	tasks := NewTaskStore(db, opts)
	return &TaskCommentStore{
		db:          db,
		tasks:       tasks,
		userID:      tasks.userID,
		workspaceID: tasks.workspaceID,
		now:         tasks.now,
	}
}

func (s *TaskCommentStore) ready() error {
	if s == nil || s.db == nil || s.tasks == nil {
		return ErrNilDB
	}
	return nil
}

func scanTaskComment(row rowScanner) (*TaskCommentRecord, error) {
	var (
		rec           TaskCommentRecord
		authorUserID  sql.NullString
		authorAgentID sql.NullString
		editorDataRaw []byte
		briefID       sql.NullString
		topicID       sql.NullString
		workspaceID   sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&rec.UserID,
		&authorUserID,
		&authorAgentID,
		&rec.Content,
		&editorDataRaw,
		&briefID,
		&topicID,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&workspaceID,
		&rec.Visibility,
	); err != nil {
		return nil, err
	}
	editorData, err := decodeJSONValue(editorDataRaw)
	if err != nil {
		return nil, err
	}
	rec.AuthorUserID = nullableString(authorUserID)
	rec.AuthorAgentID = nullableString(authorAgentID)
	rec.EditorData = editorData
	rec.BriefID = nullableString(briefID)
	rec.TopicID = nullableString(topicID)
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func normalizeTaskCommentCreateInput(input *CreateTaskCommentInput) (any, error) {
	input.ID = strings.TrimSpace(input.ID)
	input.TaskID = strings.TrimSpace(input.TaskID)
	input.AuthorAgentID = normalizeTaskRef(input.AuthorAgentID)
	input.BriefID = normalizeTaskRef(input.BriefID)
	input.TopicID = normalizeTaskRef(input.TopicID)
	if input.TaskID == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, fmt.Errorf("%w: comment content is required", ErrInvalidInput)
	}
	editorData, err := encodeJSONValue(input.EditorData)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return editorData, nil
}

// CreateComment inserts one comment mirroring the locked parent task's
// visibility. The bound caller becomes user_id; author_user_id is set unless
// author_agent_id names an agent usable by the caller.
func (s *TaskCommentStore) CreateComment(
	ctx context.Context,
	input CreateTaskCommentInput,
) (*TaskCommentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("create task comment", ctx); err != nil {
		return nil, err
	}
	editorData, err := normalizeTaskCommentCreateInput(&input)
	if err != nil {
		return nil, err
	}
	id := input.ID
	if id == "" {
		generated, genErr := kernel.NewPrefixedID(kernel.NamespaceTaskComments)
		if genErr != nil {
			return nil, fmt.Errorf("workspace/store: generate task comment id: %w", genErr)
		}
		id = generated.String()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin create task comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize create task comment", ctx, s.tasks.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, tx, tx, input.TaskID, true)
	if err != nil {
		return nil, mapKnownError("load task for comment", ctx, err)
	}
	if input.AuthorAgentID != nil {
		if err := s.tasks.requireAgentUsable(ctx, tx, *input.AuthorAgentID); err != nil {
			return nil, mapKnownError("validate task comment author agent", ctx, err)
		}
	}
	if input.TopicID != nil {
		if err := s.tasks.requireTopicAccessible(ctx, tx, *input.TopicID); err != nil {
			return nil, mapKnownError("validate task comment topic", ctx, err)
		}
	}
	if input.BriefID != nil {
		if err := s.requireBriefAccessible(ctx, tx, *input.BriefID); err != nil {
			return nil, mapKnownError("validate task comment brief", ctx, err)
		}
	}

	var authorUserID *string
	if input.AuthorAgentID == nil {
		userID := s.userID
		authorUserID = &userID
	}
	now := s.now()
	rec, err := scanTaskComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO task_comments (
			id, task_id, user_id, author_user_id, author_agent_id, content,
			editor_data, brief_id, topic_id, accessed_at, created_at,
			updated_at, workspace_id, visibility
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11, $12, $13, $14
		)
		RETURNING %s`, taskCommentColumns),
		id,
		task.ID,
		s.userID,
		nullableStringArg(authorUserID),
		nullableStringArg(input.AuthorAgentID),
		input.Content,
		editorData,
		nullableStringArg(input.BriefID),
		nullableStringArg(input.TopicID),
		now,
		now,
		now,
		nullableStringArg(taskWorkspaceArg(s.workspaceID)),
		task.Visibility,
	))
	if err != nil {
		return nil, mapKnownError("create task comment", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit create task comment", ctx, err)
	}
	return rec, nil
}

// FindComment returns one comment belonging to one visible task, or (nil, nil)
// when the comment is absent, belongs to another task or is hidden by child
// visibility. A missing or hidden task returns ErrTaskNotFound.
func (s *TaskCommentStore) FindComment(
	ctx context.Context,
	taskID string,
	commentID string,
) (*TaskCommentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find task comment", ctx); err != nil {
		return nil, err
	}
	taskID = strings.TrimSpace(taskID)
	commentID = strings.TrimSpace(commentID)
	if taskID == "" || commentID == "" {
		return nil, fmt.Errorf("%w: task id and comment id are required", ErrInvalidInput)
	}
	if err := mapKnownError("authorize find task comment", ctx, s.tasks.authorize(ctx, s.db, false)); err != nil {
		return nil, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, s.db, nil, taskID, false)
	if err != nil {
		return nil, mapKnownError("load task for comment", ctx, err)
	}

	b := &taskSQLBuilder{}
	scope := s.tasks.taskChildReadScopeSQL(b, "c", task)
	commentExpr := b.bind(commentID)
	taskExpr := b.bind(task.ID)
	rec, err := scanTaskComment(s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_comments c
		WHERE c.id = %s AND c.task_id = %s AND %s
		LIMIT 1`, taskCommentColumns, commentExpr, taskExpr, scope), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapKnownError("find task comment", ctx, err)
	}
	return rec, nil
}

// FindCommentByID resolves one visible comment without requiring the caller to
// know its task id. The task-scoped FindComment call performs the visibility
// and membership checks; an unknown comment id returns (nil, nil).
func (s *TaskCommentStore) FindCommentByID(
	ctx context.Context,
	commentID string,
) (*TaskCommentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("find task comment by id", ctx); err != nil {
		return nil, err
	}
	commentID = strings.TrimSpace(commentID)
	if commentID == "" {
		return nil, fmt.Errorf("%w: comment id is required", ErrInvalidInput)
	}
	if err := mapKnownError(
		"authorize find task comment by id",
		ctx,
		s.tasks.authorize(ctx, s.db, false),
	); err != nil {
		return nil, err
	}
	var taskID string
	err := s.db.QueryRowContext(ctx,
		`SELECT task_id FROM task_comments WHERE id = $1 LIMIT 1`, commentID,
	).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find task comment by id", ctx, err)
	}
	return s.FindComment(ctx, taskID, commentID)
}

// ListComments returns one visible task's comments oldest first with offset
// pagination and the filtered total.
func (s *TaskCommentStore) ListComments(
	ctx context.Context,
	taskID string,
	limit int32,
	offset int32,
) (TaskCommentListResult, error) {
	if err := s.ready(); err != nil {
		return TaskCommentListResult{}, err
	}
	if err := contextError("list task comments", ctx); err != nil {
		return TaskCommentListResult{}, err
	}
	if err := mapKnownError("authorize list task comments", ctx, s.tasks.authorize(ctx, s.db, false)); err != nil {
		return TaskCommentListResult{}, err
	}
	pageLimit, pageOffset, err := core.NormalizeTaskCollabPage(limit, offset)
	if err != nil {
		return TaskCommentListResult{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	task, err := requireTaskForCollab(ctx, s.tasks, s.db, nil, taskID, false)
	if err != nil {
		return TaskCommentListResult{}, mapKnownError("load task for comments", ctx, err)
	}

	countBuilder := &taskSQLBuilder{}
	countScope := s.tasks.taskChildReadScopeSQL(countBuilder, "c", task)
	countTaskExpr := countBuilder.bind(task.ID)
	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT count(*) FROM task_comments c
		WHERE c.task_id = %s AND %s`, countTaskExpr, countScope),
		countBuilder.args...,
	).Scan(&total); err != nil {
		return TaskCommentListResult{}, mapKnownError("count task comments", ctx, err)
	}

	listBuilder := &taskSQLBuilder{}
	listScope := s.tasks.taskChildReadScopeSQL(listBuilder, "c", task)
	listTaskExpr := listBuilder.bind(task.ID)
	limitExpr := listBuilder.bind(pageLimit)
	offsetExpr := listBuilder.bind(pageOffset)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_comments c
		WHERE c.task_id = %s AND %s
		ORDER BY c.created_at ASC, c.id ASC
		LIMIT %s OFFSET %s`, taskCommentColumns, listTaskExpr, listScope, limitExpr, offsetExpr),
		listBuilder.args...,
	)
	if err != nil {
		return TaskCommentListResult{}, mapKnownError("list task comments", ctx, err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]*TaskCommentRecord, 0, pageLimit)
	for rows.Next() {
		rec, scanErr := scanTaskComment(rows)
		if scanErr != nil {
			return TaskCommentListResult{}, mapKnownError("scan task comment", ctx, scanErr)
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return TaskCommentListResult{}, mapKnownError("iterate task comments", ctx, err)
	}
	return TaskCommentListResult{Items: items, Total: total}, nil
}

func (s *TaskCommentStore) lockCommentInTask(
	ctx context.Context,
	tx *sql.Tx,
	task *TaskRecord,
	commentID string,
) (*TaskCommentRecord, error) {
	b := &taskSQLBuilder{}
	scope := s.tasks.taskChildReadScopeSQL(b, "c", task)
	commentExpr := b.bind(commentID)
	taskExpr := b.bind(task.ID)
	rec, err := scanTaskComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT %s FROM task_comments c
		WHERE c.id = %s AND c.task_id = %s AND %s
		LIMIT 1 FOR UPDATE`, taskCommentColumns, commentExpr, taskExpr, scope), b.args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskCommentNotFound
	}
	return rec, err
}

// requireCommentManageable mirrors baseline assertRowManageable(commentId):
// the comment owner (user_id) or a workspace owner/admin may modify it.
// Personal scope rows are already restricted to the bound user.
func (s *TaskCommentStore) requireCommentManageable(
	ctx context.Context,
	tx *sql.Tx,
	comment *TaskCommentRecord,
) error {
	if s.workspaceID == "" || comment.UserID == s.userID {
		return nil
	}
	membership, found, err := lookupActiveMembership(ctx, tx, s.workspaceID, s.userID)
	if err != nil {
		return err
	}
	if !found || !core.IsManagerRole(membership.Role) {
		return fmt.Errorf("%w: only the comment author or a workspace owner/admin may modify this comment", ErrPermissionDenied)
	}
	return nil
}

// UpdateComment replaces a comment's content and editor_data. Missing or
// hidden comments return ErrTaskCommentNotFound; a visible comment that the
// caller does not own (and cannot manage as a workspace owner/admin) returns
// ErrPermissionDenied.
func (s *TaskCommentStore) UpdateComment(
	ctx context.Context,
	input UpdateTaskCommentInput,
) (*TaskCommentRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := contextError("update task comment", ctx); err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(input.TaskID)
	commentID := strings.TrimSpace(input.CommentID)
	if taskID == "" || commentID == "" {
		return nil, fmt.Errorf("%w: task id and comment id are required", ErrInvalidInput)
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, fmt.Errorf("%w: comment content is required", ErrInvalidInput)
	}
	editorData, err := encodeJSONValue(input.EditorData)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, mapDBError("begin update task comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize update task comment", ctx, s.tasks.authorize(ctx, tx, true)); err != nil {
		return nil, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, tx, tx, taskID, true)
	if err != nil {
		return nil, mapKnownError("load task for comment update", ctx, err)
	}
	current, err := s.lockCommentInTask(ctx, tx, task, commentID)
	if err != nil {
		return nil, mapKnownError("lock task comment for update", ctx, err)
	}
	if err := s.requireCommentManageable(ctx, tx, current); err != nil {
		return nil, mapKnownError("authorize task comment update", ctx, err)
	}

	now := s.now()
	rec, err := scanTaskComment(tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE task_comments
		SET content = $1, editor_data = $2::jsonb, updated_at = $3
		WHERE id = $4 AND task_id = $5
		RETURNING %s`, taskCommentColumns),
		input.Content,
		editorData,
		now,
		commentID,
		task.ID,
	))
	if err != nil {
		return nil, mapKnownError("update task comment", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, mapDBError("commit update task comment", ctx, err)
	}
	return rec, nil
}

// DeleteComment hard-deletes one comment, mirroring baseline
// TaskModel.deleteComment and the frozen task_comments schema (no soft-delete
// columns). Missing or hidden comments return (false, nil); a visible comment
// the caller may not manage returns ErrPermissionDenied.
func (s *TaskCommentStore) DeleteComment(
	ctx context.Context,
	taskID string,
	commentID string,
) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	if err := contextError("delete task comment", ctx); err != nil {
		return false, err
	}
	taskID = strings.TrimSpace(taskID)
	commentID = strings.TrimSpace(commentID)
	if taskID == "" || commentID == "" {
		return false, fmt.Errorf("%w: task id and comment id are required", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapDBError("begin delete task comment transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := mapKnownError("authorize delete task comment", ctx, s.tasks.authorize(ctx, tx, true)); err != nil {
		return false, err
	}
	task, err := requireTaskForCollab(ctx, s.tasks, tx, tx, taskID, true)
	if err != nil {
		return false, mapKnownError("load task for comment delete", ctx, err)
	}
	current, err := s.lockCommentInTask(ctx, tx, task, commentID)
	if err != nil {
		if errors.Is(err, ErrTaskCommentNotFound) {
			return false, nil
		}
		return false, mapKnownError("lock task comment for delete", ctx, err)
	}
	if err := s.requireCommentManageable(ctx, tx, current); err != nil {
		return false, mapKnownError("authorize task comment delete", ctx, err)
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM task_comments
		WHERE id = $1 AND task_id = $2`,
		commentID, task.ID,
	)
	if err != nil {
		return false, mapKnownError("delete task comment", ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, mapDBError("read deleted task comment count", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return false, mapDBError("commit delete task comment", ctx, err)
	}
	return affected > 0, nil
}
