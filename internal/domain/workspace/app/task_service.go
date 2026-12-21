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
	return tasks.Create(ctx, input)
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
	return tasks.Update(ctx, id, patch)
}

// DeleteTask hard-deletes one visible task.
func (s *TaskService) DeleteTask(ctx context.Context, actor Actor, id string) (bool, error) {
	tasks, err := s.authorizeTaskAccess(ctx, actor, id, true)
	if err != nil {
		return false, err
	}
	return tasks.Delete(ctx, id)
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
	return tasks.Archive(ctx, id)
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
	return tasks.Restore(ctx, id)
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
	return s.labelStore(actor).Create(ctx, input)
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
	return s.labelStore(actor).Update(ctx, id, patch)
}

// DeleteTaskLabel hard-deletes one registry label.
func (s *TaskService) DeleteTaskLabel(ctx context.Context, actor Actor, id string) (bool, error) {
	if err := validateTaskActor(actor); err != nil {
		return false, err
	}
	if err := s.taskStore(actor).AuthorizeScope(ctx, true); err != nil {
		return false, err
	}
	return s.labelStore(actor).Delete(ctx, id)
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
	return tasks.AddDependency(ctx, input)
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
	return tasks.RemoveDependency(ctx, taskID, dependsOnID)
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
	return tasks.CreateExternalLink(ctx, input)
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
	return tasks.UpdateExternalLink(ctx, taskID, patch)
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
	return tasks.DeleteExternalLink(ctx, taskID)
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
	return tasks.PinDocument(ctx, taskID, documentID, pinnedBy)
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
	return tasks.UnpinDocument(ctx, taskID, documentID)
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
	return tasks.AddTopic(ctx, input)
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
	return tasks.RemoveTopic(ctx, taskID, topicID)
}
