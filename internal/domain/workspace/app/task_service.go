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

// TaskServiceOption customizes a TaskService.
type TaskServiceOption func(*TaskService)

// WithTaskClock overrides the clock used by task store writes.
func WithTaskClock(now func() time.Time) TaskServiceOption {
	return func(s *TaskService) {
		if now != nil {
			s.now = now
		}
	}
}

// TaskService orchestrates the workspace Task aggregate over the PostgreSQL
// task/label stores. Actor and workspace scope come from verified
// kernel.ActorContext through the API adapter; request payloads never carry a
// caller identity. Every entry point repeats the scope/member guard and the
// project-member guard before delegating to the store, which enforces the same
// boundaries atomically for direct callers.
type TaskService struct {
	db  *sql.DB
	now func() time.Time
}

// NewTaskService builds the task service over db.
func NewTaskService(db *sql.DB, opts ...TaskServiceOption) *TaskService {
	s := &TaskService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func taskWorkspaceOption(actor Actor) *string {
	trimmed := strings.TrimSpace(actor.WorkspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *TaskService) taskStore(actor Actor) *store.TaskStore {
	return store.NewTaskStore(s.db, store.TaskStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: taskWorkspaceOption(actor),
		Clock:       s.now,
	})
}

func (s *TaskService) labelStore(actor Actor) *store.TaskLabelStore {
	return store.NewTaskLabelStore(s.db, store.TaskLabelStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: taskWorkspaceOption(actor),
		Clock:       s.now,
	})
}

func validateTaskActor(actor Actor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return fmt.Errorf("%w: user id is required", store.ErrInvalidInput)
	}
	return nil
}

func (s *TaskService) authorizeWrite(ctx context.Context, actor Actor, projectID *string) (*store.TaskStore, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	tasks := s.taskStore(actor)
	if err := tasks.AuthorizeScope(ctx, true); err != nil {
		return nil, err
	}
	if projectID != nil && strings.TrimSpace(*projectID) != "" {
		if err := tasks.AuthorizeProject(ctx, strings.TrimSpace(*projectID), true); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

func (s *TaskService) authorizeRead(ctx context.Context, actor Actor, projectID *string) (*store.TaskStore, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	tasks := s.taskStore(actor)
	if err := tasks.AuthorizeScope(ctx, false); err != nil {
		return nil, err
	}
	if projectID != nil && strings.TrimSpace(*projectID) != "" {
		if err := tasks.AuthorizeProject(ctx, strings.TrimSpace(*projectID), false); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

func (s *TaskService) authorizeTaskAccess(
	ctx context.Context,
	actor Actor,
	taskID string,
	write bool,
) (*store.TaskStore, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, fmt.Errorf("%w: task id is required", store.ErrInvalidInput)
	}
	var (
		tasks *store.TaskStore
		err   error
	)
	if write {
		tasks, err = s.authorizeWrite(ctx, actor, nil)
	} else {
		tasks, err = s.authorizeRead(ctx, actor, nil)
	}
	if err != nil {
		return nil, err
	}
	task, err := tasks.FindByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, fmt.Errorf("%w: task not found", store.ErrTaskNotFound)
	}
	if task.ProjectID != nil {
		if err := tasks.AuthorizeProject(ctx, *task.ProjectID, write); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

// CreateTask validates the create payload and project permission before
// inserting the task.
func (s *TaskService) CreateTask(
	ctx context.Context,
	actor Actor,
	input store.CreateTaskInput,
) (*store.TaskRecord, error) {
	tasks, err := s.authorizeWrite(ctx, actor, input.ProjectID)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.created", "task", rec.ID, map[string]any{
		"identifier": rec.Identifier,
		"projectId":  optionalStringValue(rec.ProjectID),
		"status":     rec.Status,
		"visibility": rec.Visibility,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetTask returns one visible task by id.
func (s *TaskService) GetTask(ctx context.Context, actor Actor, id string) (*store.TaskRecord, error) {
	tasks, err := s.authorizeRead(ctx, actor, nil)
	if err != nil {
		return nil, err
	}
	return tasks.FindByID(ctx, id)
}

// FindTask resolves one visible task by id or identifier.
func (s *TaskService) FindTask(
	ctx context.Context,
	actor Actor,
	reference string,
) (*store.TaskRecord, error) {
	tasks, err := s.authorizeRead(ctx, actor, nil)
	if err != nil {
		return nil, err
	}
	return tasks.FindByReference(ctx, reference)
}

func validateTaskListParams(params store.TaskListParams) (store.TaskListParams, error) {
	if params.Offset < 0 {
		return params, fmt.Errorf("%w: offset must be non-negative", store.ErrInvalidInput)
	}
	if params.Limit < 0 {
		return params, fmt.Errorf("%w: limit must be non-negative", store.ErrInvalidInput)
	}
	if params.Limit == 0 {
		params.Limit = core.TaskDefaultPageLimit
	}
	if params.Limit > core.TaskMaxPageLimit {
		return params, fmt.Errorf("%w: limit must be at most %d", store.ErrInvalidInput, core.TaskMaxPageLimit)
	}
	for i, status := range params.Statuses {
		trimmed := strings.TrimSpace(status)
		if !core.IsTaskStatus(trimmed) {
			return params, fmt.Errorf("%w: unsupported task status %q", store.ErrInvalidInput, status)
		}
		params.Statuses[i] = trimmed
	}
	for _, priority := range params.Priorities {
		if !core.IsTaskPriority(priority) {
			return params, fmt.Errorf("%w: task priority must be between 0 and 4", store.ErrInvalidInput)
		}
	}
	if params.Visibility != nil {
		visibility := strings.TrimSpace(*params.Visibility)
		if !core.IsTaskVisibility(visibility) {
			return params, fmt.Errorf("%w: task visibility must be private or public", store.ErrInvalidInput)
		}
		params.Visibility = &visibility
	}
	switch params.OrderBy {
	case "", "createdAt":
		params.OrderBy = "createdAt"
	case "updatedAt":
	default:
		return params, fmt.Errorf("%w: order_by must be createdAt or updatedAt", store.ErrInvalidInput)
	}
	return params, nil
}

// ListTasks applies pagination defaults/bounds and project read guards before
// querying the store.
func (s *TaskService) ListTasks(
	ctx context.Context,
	actor Actor,
	params store.TaskListParams,
) (store.TaskListResult, error) {
	normalized, err := validateTaskListParams(params)
	if err != nil {
		return store.TaskListResult{}, err
	}
	tasks, err := s.authorizeRead(ctx, actor, normalized.ProjectID)
	if err != nil {
		return store.TaskListResult{}, err
	}
	return tasks.List(ctx, normalized)
}

// UpdateTask validates the status/visibility patch and project permission
// before applying the update.
func (s *TaskService) UpdateTask(
	ctx context.Context,
	actor Actor,
	id string,
	patch store.TaskUpdate,
) (*store.TaskRecord, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: task id is required", store.ErrInvalidInput)
	}
	if patch.Status.Set && !core.IsTaskStatus(patch.Status.Value) {
		return nil, fmt.Errorf("%w: unsupported task status %q", store.ErrInvalidInput, patch.Status.Value)
	}
	if patch.Visibility.Set && !core.IsTaskVisibility(patch.Visibility.Value) {
		return nil, fmt.Errorf("%w: task visibility must be private or public", store.ErrInvalidInput)
	}
	var projectID *string
	if patch.ProjectID.Set {
		projectID = patch.ProjectID.Value
	}
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	if projectID != nil {
		if err := tasks.AuthorizeProject(ctx, strings.TrimSpace(*projectID), true); err != nil {
			return nil, err
		}
	}
	rec, err := tasks.Update(ctx, id, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.updated", "task", rec.ID, map[string]any{
		"status":     rec.Status,
		"visibility": rec.Visibility,
		"projectId":  optionalStringValue(rec.ProjectID),
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteTask hard-deletes one visible task.
func (s *TaskService) DeleteTask(ctx context.Context, actor Actor, id string) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return false, err
	}
	deleted, err := tasks.Delete(ctx, id)
	if err != nil {
		return false, err
	}
	if deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task.deleted", "task", id, nil); err != nil {
			return false, err
		}
	}
	return deleted, nil
}

// ArchiveTask archives one visible task after the store's status/automation
// guard passes.
func (s *TaskService) ArchiveTask(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.TaskRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.Archive(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.archived", "task", rec.ID, nil); err != nil {
		return nil, err
	}
	return rec, nil
}

// RestoreTask clears a task's archive stamp.
func (s *TaskService) RestoreTask(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.TaskRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.Restore(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.restored", "task", rec.ID, nil); err != nil {
		return nil, err
	}
	return rec, nil
}

// ListTaskLabels returns the shared label registry in caller scope.
func (s *TaskService) ListTaskLabels(ctx context.Context, actor Actor) ([]*store.TaskLabelRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	labels := s.labelStore(actor)
	if err := s.taskStore(actor).AuthorizeScope(ctx, false); err != nil {
		return nil, err
	}
	return labels.List(ctx)
}

// CreateTaskLabel creates one registry label.
func (s *TaskService) CreateTaskLabel(
	ctx context.Context,
	actor Actor,
	input store.CreateTaskLabelInput,
) (*store.TaskLabelRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := s.taskStore(actor).AuthorizeScope(ctx, true); err != nil {
		return nil, err
	}
	rec, err := s.labelStore(actor).Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task_label.created", "task_label", rec.ID, map[string]any{
		"name": rec.Name,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateTaskLabel patches one registry label.
func (s *TaskService) UpdateTaskLabel(
	ctx context.Context,
	actor Actor,
	id string,
	patch store.TaskLabelUpdate,
) (*store.TaskLabelRecord, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := s.taskStore(actor).AuthorizeScope(ctx, true); err != nil {
		return nil, err
	}
	rec, err := s.labelStore(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task_label.updated", "task_label", rec.ID, map[string]any{
		"name": rec.Name,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteTaskLabel hard-deletes one registry label.
func (s *TaskService) DeleteTaskLabel(ctx context.Context, actor Actor, id string) (bool, error) {
	if err := validateTaskActor(actor); err != nil {
		return false, err
	}
	if err := s.taskStore(actor).AuthorizeScope(ctx, true); err != nil {
		return false, err
	}
	deleted, err := s.labelStore(actor).Delete(ctx, id)
	if err != nil {
		return false, err
	}
	if deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task_label.deleted", "task_label", id, nil); err != nil {
			return false, err
		}
	}
	return deleted, nil
}

// AttachTaskLabels adds labels to one task.
func (s *TaskService) AttachTaskLabels(
	ctx context.Context,
	actor Actor,
	taskID string,
	labelIDs []string,
) ([]*store.TaskLabelRecord, error) {
	if _, err := s.authorizeTaskAccess(ctx, actor, taskID, true); err != nil {
		return nil, err
	}
	return s.labelStore(actor).Attach(ctx, taskID, labelIDs)
}

// DetachTaskLabels removes labels from one task.
func (s *TaskService) DetachTaskLabels(
	ctx context.Context,
	actor Actor,
	taskID string,
	labelIDs []string,
) ([]*store.TaskLabelRecord, error) {
	if _, err := s.authorizeTaskAccess(ctx, actor, taskID, true); err != nil {
		return nil, err
	}
	return s.labelStore(actor).Detach(ctx, taskID, labelIDs)
}

// SetTaskLabels replaces one task's label set.
func (s *TaskService) SetTaskLabels(
	ctx context.Context,
	actor Actor,
	taskID string,
	labelIDs []string,
) ([]*store.TaskLabelRecord, error) {
	if _, err := s.authorizeTaskAccess(ctx, actor, taskID, true); err != nil {
		return nil, err
	}
	return s.labelStore(actor).Set(ctx, taskID, labelIDs)
}

// GetTaskLabels returns the labels of one visible task.
func (s *TaskService) GetTaskLabels(
	ctx context.Context,
	actor Actor,
	taskID string,
) ([]*store.TaskLabelRecord, error) {
	if _, err := s.authorizeTaskAccess(ctx, actor, taskID, false); err != nil {
		return nil, err
	}
	return s.labelStore(actor).GetTaskLabels(ctx, taskID)
}

// ListTaskDependencies returns dependencies of one visible task.
func (s *TaskService) ListTaskDependencies(
	ctx context.Context,
	actor Actor,
	taskID string,
) ([]*store.TaskDependencyRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, false)
	if err != nil {
		return nil, err
	}
	return tasks.ListDependencies(ctx, taskID)
}

// AddTaskDependency adds a validated dependency edge.
func (s *TaskService) AddTaskDependency(
	ctx context.Context,
	actor Actor,
	input store.AddTaskDependencyInput,
) (*store.TaskDependencyRecord, error) {
	if input.Type != "" && !core.IsTaskDependencyType(input.Type) {
		return nil, fmt.Errorf("%w: dependency type must be blocks or relates", store.ErrTaskDependencyInvalid)
	}
	tasks, err := s.authorizeTaskAccess(ctx, actor, input.TaskID, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.DependsOnID) != "" {
		dependsOn, findErr := tasks.FindByID(ctx, input.DependsOnID)
		if findErr != nil {
			return nil, findErr
		}
		if dependsOn == nil {
			return nil, fmt.Errorf("%w: dependency target task not found", store.ErrTaskNotFound)
		}
		if dependsOn.ProjectID != nil {
			if err := tasks.AuthorizeProject(ctx, *dependsOn.ProjectID, false); err != nil {
				return nil, err
			}
		}
	}
	rec, err := tasks.AddDependency(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.dependency_added", "task_dependency", rec.ID, map[string]any{
		"taskId":      rec.TaskID,
		"dependsOnId": rec.DependsOnID,
		"type":        rec.Type,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveTaskDependency removes one dependency edge.
func (s *TaskService) RemoveTaskDependency(
	ctx context.Context,
	actor Actor,
	taskID string,
	dependsOnID string,
) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return false, err
	}
	removed, err := tasks.RemoveDependency(ctx, taskID, dependsOnID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task.dependency_removed", "task", taskID, map[string]any{
			"dependsOnId": dependsOnID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// GetTaskExternalLink returns the external link of one visible task.
func (s *TaskService) GetTaskExternalLink(
	ctx context.Context,
	actor Actor,
	taskID string,
) (*store.TaskExternalLinkRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, false)
	if err != nil {
		return nil, err
	}
	return tasks.GetExternalLink(ctx, taskID)
}

// CreateTaskExternalLink creates the external link of one visible task.
func (s *TaskService) CreateTaskExternalLink(
	ctx context.Context,
	actor Actor,
	input store.CreateTaskExternalLinkInput,
) (*store.TaskExternalLinkRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, input.TaskID, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.CreateExternalLink(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.external_link_created", "task_external_link", rec.ID, map[string]any{
		"taskId":     rec.TaskID,
		"provider":   rec.Provider,
		"externalId": rec.ExternalID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateTaskExternalLink patches the external link of one visible task.
func (s *TaskService) UpdateTaskExternalLink(
	ctx context.Context,
	actor Actor,
	taskID string,
	patch store.TaskExternalLinkUpdate,
) (*store.TaskExternalLinkRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.UpdateExternalLink(ctx, taskID, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.external_link_updated", "task_external_link", rec.ID, map[string]any{
		"taskId": rec.TaskID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteTaskExternalLink removes the external link of one visible task.
func (s *TaskService) DeleteTaskExternalLink(
	ctx context.Context,
	actor Actor,
	taskID string,
) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return false, err
	}
	deleted, err := tasks.DeleteExternalLink(ctx, taskID)
	if err != nil {
		return false, err
	}
	if deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task.external_link_deleted", "task", taskID, nil); err != nil {
			return false, err
		}
	}
	return deleted, nil
}

// ListTaskDocuments lists documents pinned to one visible task.
func (s *TaskService) ListTaskDocuments(
	ctx context.Context,
	actor Actor,
	taskID string,
) ([]*store.TaskDocumentRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, false)
	if err != nil {
		return nil, err
	}
	return tasks.ListTaskDocuments(ctx, taskID)
}

// PinTaskDocument pins an accessible document to one visible task.
func (s *TaskService) PinTaskDocument(
	ctx context.Context,
	actor Actor,
	taskID string,
	documentID string,
	pinnedBy string,
) (*store.TaskDocumentRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.PinDocument(ctx, taskID, documentID, pinnedBy)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.document_pinned", "task", taskID, map[string]any{
		"documentId": documentID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UnpinTaskDocument removes a document association from one visible task.
func (s *TaskService) UnpinTaskDocument(
	ctx context.Context,
	actor Actor,
	taskID string,
	documentID string,
) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return false, err
	}
	removed, err := tasks.UnpinDocument(ctx, taskID, documentID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task.document_unpinned", "task", taskID, map[string]any{
			"documentId": documentID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// ListTaskTopics lists run associations of one visible task.
func (s *TaskService) ListTaskTopics(
	ctx context.Context,
	actor Actor,
	taskID string,
) ([]*store.TaskTopicRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, false)
	if err != nil {
		return nil, err
	}
	return tasks.ListTaskTopics(ctx, taskID)
}

// AddTaskTopic associates an accessible topic with one visible task.
func (s *TaskService) AddTaskTopic(
	ctx context.Context,
	actor Actor,
	input store.AddTaskTopicInput,
) (*store.TaskTopicRecord, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, input.TaskID, true)
	if err != nil {
		return nil, err
	}
	rec, err := tasks.AddTopic(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.topic_added", "task", input.TaskID, map[string]any{
		"topicId": input.TopicID,
		"seq":     rec.Seq,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveTaskTopic removes a topic association from one visible task.
func (s *TaskService) RemoveTaskTopic(
	ctx context.Context,
	actor Actor,
	taskID string,
	topicID string,
) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, taskID, true)
	if err != nil {
		return false, err
	}
	removed, err := tasks.RemoveTopic(ctx, taskID, topicID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "task.topic_removed", "task", taskID, map[string]any{
			"topicId": topicID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// MoveTaskTreeToProject files a root task and its subtree under projectID.
func (s *TaskService) MoveTaskTreeToProject(
	ctx context.Context,
	actor Actor,
	id string,
	projectID string,
) (*store.TaskTreeMoveResult, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", store.ErrInvalidInput)
	}
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	if err := tasks.AuthorizeProject(ctx, strings.TrimSpace(projectID), true); err != nil {
		return nil, err
	}
	result, err := tasks.MoveTreeToProject(ctx, id, projectID)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.tree_moved", "task", id, map[string]any{
		"projectId":  projectID,
		"movedCount": result.MovedCount,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateTaskSubtreeVisibility cascades a visibility change through a task
// subtree and its mirrored child rows.
func (s *TaskService) UpdateTaskSubtreeVisibility(
	ctx context.Context,
	actor Actor,
	id string,
	visibility string,
	takeOwnership bool,
) (*store.TaskSubtreeVisibilityResult, error) {
	if !core.IsTaskVisibility(visibility) {
		return nil, fmt.Errorf("%w: task visibility must be private or public", store.ErrInvalidInput)
	}
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	result, err := tasks.UpdateSubtreeVisibility(ctx, id, visibility, takeOwnership)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.visibility_updated", "task", id, map[string]any{
		"visibility":   visibility,
		"updatedCount": result.UpdatedCount,
		"takeOver":     takeOwnership,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

func validateBatchTaskIDs(ids []string) error {
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return fmt.Errorf("%w: task id must not be blank", store.ErrInvalidInput)
		}
		unique[trimmed] = struct{}{}
	}
	if len(unique) == 0 {
		return fmt.Errorf("%w: at least one task id is required", store.ErrInvalidInput)
	}
	if len(unique) > core.TaskBatchMaxIDs {
		return fmt.Errorf("%w: at most %d task ids are allowed", store.ErrInvalidInput, core.TaskBatchMaxIDs)
	}
	return nil
}

// BatchUpdateTasks applies one patch to many tasks with per-task outcomes.
func (s *TaskService) BatchUpdateTasks(
	ctx context.Context,
	actor Actor,
	ids []string,
	patch store.TaskBatchPatch,
) ([]store.TaskBatchOutcome, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateBatchTaskIDs(ids); err != nil {
		return nil, err
	}
	if patch.Status.Set && !core.IsTaskBatchStatus(patch.Status.Value) {
		return nil, fmt.Errorf("%w: unsupported batch task status %q", store.ErrInvalidInput, patch.Status.Value)
	}
	if patch.Priority.Set && patch.Priority.Value != nil && !core.IsTaskPriority(*patch.Priority.Value) {
		return nil, fmt.Errorf("%w: task priority must be between 0 and 4", store.ErrInvalidInput)
	}
	tasks, err := s.authorizeWrite(ctx, actor, nil)
	if err != nil {
		return nil, err
	}
	outcomes, err := tasks.BatchUpdateTasks(ctx, ids, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.batch_updated", "task", "", map[string]any{
		"requested": len(ids),
		"outcomes":  len(outcomes),
	}); err != nil {
		return nil, err
	}
	return outcomes, nil
}

// BatchArchiveTasks archives or restores many tasks with per-task outcomes.
func (s *TaskService) BatchArchiveTasks(
	ctx context.Context,
	actor Actor,
	ids []string,
	archived bool,
) ([]store.TaskBatchOutcome, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateBatchTaskIDs(ids); err != nil {
		return nil, err
	}
	tasks, err := s.authorizeWrite(ctx, actor, nil)
	if err != nil {
		return nil, err
	}
	outcomes, err := tasks.BatchArchiveTasks(ctx, ids, archived)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.batch_archived", "task", "", map[string]any{
		"requested": len(ids),
		"archived":  archived,
	}); err != nil {
		return nil, err
	}
	return outcomes, nil
}

// BatchDeleteTasks hard-deletes many tasks with per-task outcomes.
func (s *TaskService) BatchDeleteTasks(
	ctx context.Context,
	actor Actor,
	ids []string,
) ([]store.TaskBatchOutcome, error) {
	if err := validateTaskActor(actor); err != nil {
		return nil, err
	}
	if err := validateBatchTaskIDs(ids); err != nil {
		return nil, err
	}
	tasks, err := s.authorizeWrite(ctx, actor, nil)
	if err != nil {
		return nil, err
	}
	outcomes, err := tasks.BatchDeleteTasks(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "task.batch_deleted", "task", "", map[string]any{
		"requested": len(ids),
	}); err != nil {
		return nil, err
	}
	return outcomes, nil
}
