package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// TaskCollabService orchestrates the task comment and activity aggregates over
// the PostgreSQL comment/activity stores. Actor and workspace scope come from
// the verified kernel.ActorContext through the API adapter; request payloads
// never carry a caller identity. Every entry point repeats the scope and
// parent-task/project guard before delegating to the store, which enforces the
// same boundaries atomically for direct callers.
type TaskCollabService struct {
	db  *sql.DB
	now func() time.Time
}

// NewTaskCollabService builds the task collaboration service over db.
func NewTaskCollabService(db *sql.DB, opts ...TaskServiceOption) *TaskCollabService {
	probe := &TaskService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(probe)
		}
	}
	return &TaskCollabService{db: db, now: probe.now}
}

func (s *TaskCollabService) taskService() *TaskService {
	return &TaskService{db: s.db, now: s.now}
}

func (s *TaskCollabService) commentStore(actor Actor) *store.TaskCommentStore {
	return store.NewTaskCommentStore(s.db, store.TaskStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: taskWorkspaceOption(actor),
		Clock:       s.now,
	})
}

func (s *TaskCollabService) activityStore(actor Actor) *store.TaskActivityStore {
	return store.NewTaskActivityStore(s.db, store.TaskStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: taskWorkspaceOption(actor),
		Clock:       s.now,
	})
}

func validateTaskCollabTaskID(taskID string) error {
	if strings.TrimSpace(taskID) == "" {
		return fmt.Errorf("%w: task id is required", store.ErrInvalidInput)
	}
	return nil
}

func validateTaskCollabIDPair(taskID string, resourceID string, resourceName string) error {
	if err := validateTaskCollabTaskID(taskID); err != nil {
		return err
	}
	if strings.TrimSpace(resourceID) == "" {
		return fmt.Errorf("%w: %s is required", store.ErrInvalidInput, resourceName)
	}
	return nil
}

// CreateTaskComment validates the payload and task write access before
// inserting one comment.
func (s *TaskCollabService) CreateTaskComment(
	ctx context.Context,
	actor Actor,
	input store.CreateTaskCommentInput,
) (*store.TaskCommentRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateTaskCollabTaskID(input.TaskID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, fmt.Errorf("%w: comment content is required", store.ErrInvalidInput)
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, input.TaskID, true); err != nil {
		return nil, err
	}
	rec, err := s.commentStore(actor).CreateComment(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.comment_created", "task_comment", rec.ID, map[string]any{
		"taskId": rec.TaskID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetTaskComment returns one comment belonging to one visible task.
func (s *TaskCollabService) GetTaskComment(
	ctx context.Context,
	actor Actor,
	taskID string,
	commentID string,
) (*store.TaskCommentRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateTaskCollabIDPair(taskID, commentID, "comment id"); err != nil {
		return nil, err
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, taskID, false); err != nil {
		return nil, err
	}
	rec, err := s.commentStore(actor).FindComment(ctx, taskID, commentID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("%w: comment not found", store.ErrTaskCommentNotFound)
	}
	return rec, nil
}

// ListTaskComments lists one visible task's comments with normalized page
// bounds.
func (s *TaskCollabService) ListTaskComments(
	ctx context.Context,
	actor Actor,
	taskID string,
	limit int32,
	offset int32,
) (store.TaskCommentListResult, error) {
	if err := validateTaskActor(actor); err != nil {
		return store.TaskCommentListResult{}, err
	}
	if err := validateTaskCollabTaskID(taskID); err != nil {
		return store.TaskCommentListResult{}, err
	}
	pageLimit, pageOffset, err := core.NormalizeTaskCollabPage(limit, offset)
	if err != nil {
		return store.TaskCommentListResult{}, fmt.Errorf("%w: %v", store.ErrInvalidInput, err)
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, taskID, false); err != nil {
		return store.TaskCommentListResult{}, err
	}
	return s.commentStore(actor).ListComments(ctx, taskID, int32(pageLimit), int32(pageOffset))
}

// UpdateTaskComment validates the patch and task write access before updating
// one comment the caller may manage.
func (s *TaskCollabService) UpdateTaskComment(
	ctx context.Context,
	actor Actor,
	input store.UpdateTaskCommentInput,
) (*store.TaskCommentRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateTaskCollabIDPair(input.TaskID, input.CommentID, "comment id"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, fmt.Errorf("%w: comment content is required", store.ErrInvalidInput)
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, input.TaskID, true); err != nil {
		return nil, err
	}
	rec, err := s.commentStore(actor).UpdateComment(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.comment_updated", "task_comment", rec.ID, map[string]any{
		"taskId": rec.TaskID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteTaskComment validates task write access before deleting one manageable
// comment; a missing comment returns ErrTaskCommentNotFound.
func (s *TaskCollabService) DeleteTaskComment(
	ctx context.Context,
	actor Actor,
	taskID string,
	commentID string,
) (bool, error) {
	if err := validateTaskActor(actor); err != nil {
		return false, err
	}
	if err := validateTaskCollabIDPair(taskID, commentID, "comment id"); err != nil {
		return false, err
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, taskID, true); err != nil {
		return false, err
	}
	deleted, err := s.commentStore(actor).DeleteComment(ctx, taskID, commentID)
	if err != nil {
		return false, err
	}
	if !deleted {
		return false, fmt.Errorf("%w: comment not found", store.ErrTaskCommentNotFound)
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.comment_deleted", "task_comment", commentID, map[string]any{
		"taskId": taskID,
	}); err != nil {
		return false, err
	}
	return true, nil
}

// AppendTaskActivity validates the event and task write access before
// appending one immutable activity row.
func (s *TaskCollabService) AppendTaskActivity(
	ctx context.Context,
	actor Actor,
	input store.AppendTaskActivityInput,
) (*store.TaskActivityRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateTaskCollabTaskID(input.TaskID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Type) == "" {
		return nil, fmt.Errorf("%w: activity type is required", store.ErrInvalidInput)
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, input.TaskID, true); err != nil {
		return nil, err
	}
	rec, err := s.activityStore(actor).AppendActivity(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.activity_appended", "task_activity", rec.ID, map[string]any{
		"taskId": rec.TaskID,
		"type":   rec.Type,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetTaskActivity returns one activity row belonging to one visible task.
func (s *TaskCollabService) GetTaskActivity(
	ctx context.Context,
	actor Actor,
	taskID string,
	activityID string,
) (*store.TaskActivityRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateTaskCollabIDPair(taskID, activityID, "activity id"); err != nil {
		return nil, err
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, taskID, false); err != nil {
		return nil, err
	}
	rec, err := s.activityStore(actor).FindActivity(ctx, taskID, activityID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("%w: activity not found", store.ErrTaskActivityNotFound)
	}
	return rec, nil
}

func normalizeTaskActivityFilter(
	filter store.TaskActivityFilter,
) (store.TaskActivityFilter, error) {
	if err := validateTaskCollabTaskID(filter.TaskID); err != nil {
		return filter, err
	}
	pageLimit, pageOffset, err := core.NormalizeTaskCollabPage(filter.Limit, filter.Offset)
	if err != nil {
		return filter, fmt.Errorf("%w: %v", store.ErrInvalidInput, err)
	}
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	filter.Limit = int32(pageLimit)
	filter.Offset = int32(pageOffset)
	if len(filter.Types) > 0 {
		types := make([]string, 0, len(filter.Types))
		for _, activityType := range filter.Types {
			activityType = strings.TrimSpace(activityType)
			if activityType == "" {
				return filter, fmt.Errorf("%w: activity type filter must not be blank", store.ErrInvalidInput)
			}
			types = append(types, activityType)
		}
		filter.Types = types
	}
	filter.UserID = trimTaskCollabFilter(filter.UserID)
	filter.ActorUserID = trimTaskCollabFilter(filter.ActorUserID)
	filter.ActorAgentID = trimTaskCollabFilter(filter.ActorAgentID)
	if filter.CreatedAfter != nil && filter.CreatedBefore != nil &&
		filter.CreatedAfter.After(*filter.CreatedBefore) {
		return filter, fmt.Errorf("%w: created_after must not be after created_before", store.ErrInvalidInput)
	}
	return filter, nil
}

func trimTaskCollabFilter(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// ListTaskActivities lists one visible task's activities with normalized
// filters and page bounds.
func (s *TaskCollabService) ListTaskActivities(
	ctx context.Context,
	actor Actor,
	filter store.TaskActivityFilter,
) (store.TaskActivityListResult, error) {
	if err := validateTaskActor(actor); err != nil {
		return store.TaskActivityListResult{}, err
	}
	normalized, err := normalizeTaskActivityFilter(filter)
	if err != nil {
		return store.TaskActivityListResult{}, err
	}
	if _, err := s.taskService().authorizeTaskAccess(ctx, actor, normalized.TaskID, false); err != nil {
		return store.TaskActivityListResult{}, err
	}
	return s.activityStore(actor).ListActivities(ctx, normalized)
}
