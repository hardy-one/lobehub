package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// TaskHandler adapts the workspace TaskService RPCs to the app TaskService
// and PostgreSQL stores. Actor and workspace scope come exclusively from the
// verified kernel.ActorContext injected by the edge authn layer; request
// messages never carry a caller identity.
type TaskHandler struct {
	db *sql.DB
}

var _ workspacev1connect.TaskServiceHandler = (*TaskHandler)(nil)

// NewTaskHandler builds a task handler over the PostgreSQL pool.
func NewTaskHandler(db *sql.DB) *TaskHandler {
	return &TaskHandler{db: db}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *TaskHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return workspacev1connect.NewTaskServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *TaskHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func resolveTaskActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func taskActor(actor *kernel.ActorContext) workspaceapp.Actor {
	if actor == nil {
		return workspaceapp.Actor{}
	}
	return workspaceapp.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

func (h *TaskHandler) taskService() *workspaceapp.TaskService {
	return workspaceapp.NewTaskService(h.db)
}

// CreateTask creates one task in caller scope.
func (h *TaskHandler) CreateTask(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateTaskRequest],
) (*connect.Response[workspacev1.CreateTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateTaskInput{
		CreatedByAgentID:  copyString(msg.CreatedByAgentId),
		AssigneeUserID:    copyString(msg.AssigneeUserId),
		AssigneeAgentID:   copyString(msg.AssigneeAgentId),
		ParentTaskID:      copyString(msg.ParentTaskId),
		Name:              copyString(msg.Name),
		Description:       copyString(msg.Description),
		Instruction:       msg.Instruction,
		Priority:          copyInt32(msg.Priority),
		SortOrder:         copyInt32(msg.SortOrder),
		HeartbeatInterval: copyInt32(msg.HeartbeatInterval),
		HeartbeatTimeout:  copyInt32(msg.HeartbeatTimeout),
		SchedulePattern:   copyString(msg.SchedulePattern),
		ScheduleTimezone:  copyString(msg.ScheduleTimezone),
		MaxTopics:         copyInt32(msg.MaxTopics),
		Context:           structFromProto(msg.Context),
		Config:            structFromProto(msg.Config),
		EditorData:        jsonValueFromProto(msg.EditorData),
		ProjectID:         copyString(msg.ProjectId),
	}
	if msg.Status != nil {
		status, statusErr := taskStatusFromProto(*msg.Status)
		if statusErr != nil {
			return nil, statusErr
		}
		input.Status = status
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := taskVisibilityFromProto(*msg.Visibility)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		input.Visibility = visibility
	}
	if msg.AutomationMode != nil {
		mode, modeErr := taskAutomationModeFromProto(*msg.AutomationMode)
		if modeErr != nil {
			return nil, modeErr
		}
		input.AutomationMode = &mode
	}
	rec, err := h.taskService().CreateTask(ctx, taskActor(actor), input)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateTaskResponse{Task: task}), nil
}

// GetTask returns one visible task by id.
func (h *TaskHandler) GetTask(
	ctx context.Context,
	req *connect.Request[workspacev1.GetTaskRequest],
) (*connect.Response[workspacev1.GetTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.taskService().GetTask(ctx, taskActor(actor), id)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	if rec == nil {
		return nil, taskNotFoundError()
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetTaskResponse{Task: task}), nil
}

// FindTask resolves one visible task by id or identifier.
func (h *TaskHandler) FindTask(
	ctx context.Context,
	req *connect.Request[workspacev1.FindTaskRequest],
) (*connect.Response[workspacev1.FindTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	reference := strings.TrimSpace(req.Msg.Reference)
	if reference == "" {
		return nil, invalidArgument("reference is required")
	}
	rec, err := h.taskService().FindTask(ctx, taskActor(actor), reference)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	if rec == nil {
		return nil, taskNotFoundError()
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.FindTaskResponse{Task: task}), nil
}

// ListTasks lists visible tasks with filters and pagination.
func (h *TaskHandler) ListTasks(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTasksRequest],
) (*connect.Response[workspacev1.ListTasksResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	params := store.TaskListParams{
		Statuses:        make([]string, 0, len(msg.Statuses)),
		Priorities:      append([]int32(nil), msg.Priorities...),
		ProjectID:       copyString(msg.ProjectId),
		ParentTaskID:    taskNullableStringPatch(msg.ParentTaskId),
		AssigneeUserID:  copyString(msg.AssigneeUserId),
		AssigneeAgentID: copyString(msg.AssigneeAgentId),
		CreatedByUserID: copyString(msg.CreatedByUserId),
		IncludeArchived: msg.IncludeArchived,
		Automated:       copyBool(msg.Automated),
		Search:          msg.Search,
		Limit:           int(msg.Limit),
		Offset:          int(msg.Offset),
	}
	for _, status := range msg.Statuses {
		value, statusErr := taskStatusFromProto(status)
		if statusErr != nil {
			return nil, statusErr
		}
		params.Statuses = append(params.Statuses, value)
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := taskVisibilityFromProto(*msg.Visibility)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		params.Visibility = &visibility
	}
	if params.CreatedAfter, err = timestampFromProto(msg.CreatedAfter); err != nil {
		return nil, err
	}
	if params.CreatedBefore, err = timestampFromProto(msg.CreatedBefore); err != nil {
		return nil, err
	}
	if params.UpdatedAfter, err = timestampFromProto(msg.UpdatedAfter); err != nil {
		return nil, err
	}
	if params.UpdatedBefore, err = timestampFromProto(msg.UpdatedBefore); err != nil {
		return nil, err
	}
	if params.OrderBy, err = taskOrderByFromProto(msg.OrderBy); err != nil {
		return nil, err
	}
	result, err := h.taskService().ListTasks(ctx, taskActor(actor), params)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items := make([]*workspacev1.Task, 0, len(result.Items))
	for _, rec := range result.Items {
		item, mapErr := taskRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTasksResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// UpdateTask patches one visible task.
func (h *TaskHandler) UpdateTask(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateTaskRequest],
) (*connect.Response[workspacev1.UpdateTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id := strings.TrimSpace(msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	patch := store.TaskUpdate{
		Name:              taskNullableStringPatch(msg.Name),
		Description:       taskNullableStringPatch(msg.Description),
		ParentTaskID:      taskNullableStringPatch(msg.ParentTaskId),
		ProjectID:         taskNullableStringPatch(msg.ProjectId),
		AssigneeUserID:    taskNullableStringPatch(msg.AssigneeUserId),
		AssigneeAgentID:   taskNullableStringPatch(msg.AssigneeAgentId),
		Priority:          taskNullableInt32Patch(msg.Priority),
		SortOrder:         taskNullableInt32Patch(msg.SortOrder),
		HeartbeatInterval: taskNullableInt32Patch(msg.HeartbeatInterval),
		HeartbeatTimeout:  taskNullableInt32Patch(msg.HeartbeatTimeout),
		SchedulePattern:   taskNullableStringPatch(msg.SchedulePattern),
		ScheduleTimezone:  taskNullableStringPatch(msg.ScheduleTimezone),
		MaxTopics:         taskNullableInt32Patch(msg.MaxTopics),
		Context:           taskNullableStructPatch(msg.Context),
		Config:            taskNullableStructPatch(msg.Config),
		Error:             taskNullableStringPatch(msg.Error),
		EditorData:        taskNullableValuePatch(msg.EditorData),
		CurrentTopicID:    taskNullableStringPatch(msg.CurrentTopicId),
	}
	if msg.Instruction != nil {
		patch.Instruction = store.SetOptional(*msg.Instruction)
	}
	if msg.Status != nil {
		status, statusErr := taskStatusFromProto(*msg.Status)
		if statusErr != nil {
			return nil, statusErr
		}
		patch.Status = store.SetOptional(status)
	}
	if msg.Visibility != nil {
		visibility, visibilityErr := taskVisibilityFromProto(*msg.Visibility)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		patch.Visibility = store.SetOptional(visibility)
	}
	if patch.AutomationMode, err = taskNullableAutomationModePatch(msg.AutomationMode); err != nil {
		return nil, err
	}
	if patch.StartedAt, err = taskNullableTimestampPatch(msg.StartedAt); err != nil {
		return nil, err
	}
	if patch.CompletedAt, err = taskNullableTimestampPatch(msg.CompletedAt); err != nil {
		return nil, err
	}
	rec, err := h.taskService().UpdateTask(ctx, taskActor(actor), id, patch)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateTaskResponse{Task: task}), nil
}

// DeleteTask hard-deletes one visible task.
func (h *TaskHandler) DeleteTask(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteTaskRequest],
) (*connect.Response[workspacev1.DeleteTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	deleted, err := h.taskService().DeleteTask(ctx, taskActor(actor), id)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	if !deleted {
		return nil, taskNotFoundError()
	}
	return connect.NewResponse(&workspacev1.DeleteTaskResponse{Deleted: true}), nil
}

// ArchiveTask archives one visible task.
func (h *TaskHandler) ArchiveTask(
	ctx context.Context,
	req *connect.Request[workspacev1.ArchiveTaskRequest],
) (*connect.Response[workspacev1.ArchiveTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.taskService().ArchiveTask(ctx, taskActor(actor), id)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ArchiveTaskResponse{Task: task}), nil
}

// RestoreTask clears one visible task's archive stamp.
func (h *TaskHandler) RestoreTask(
	ctx context.Context,
	req *connect.Request[workspacev1.RestoreTaskRequest],
) (*connect.Response[workspacev1.RestoreTaskResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.taskService().RestoreTask(ctx, taskActor(actor), id)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RestoreTaskResponse{Task: task}), nil
}

// MoveTaskTreeToProject files a root task and its subtree under a project.
func (h *TaskHandler) MoveTaskTreeToProject(
	ctx context.Context,
	req *connect.Request[workspacev1.MoveTaskTreeToProjectRequest],
) (*connect.Response[workspacev1.MoveTaskTreeToProjectResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	projectID := strings.TrimSpace(req.Msg.ProjectId)
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	result, err := h.taskService().MoveTaskTreeToProject(ctx, taskActor(actor), id, projectID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(result.Root)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.MoveTaskTreeToProjectResponse{
		Task:       task,
		MovedCount: result.MovedCount,
	}), nil
}

// UpdateTaskSubtreeVisibility cascades a visibility change through a subtree.
func (h *TaskHandler) UpdateTaskSubtreeVisibility(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateTaskSubtreeVisibilityRequest],
) (*connect.Response[workspacev1.UpdateTaskSubtreeVisibilityResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.Id)
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	visibility, err := taskVisibilityFromProto(req.Msg.Visibility)
	if err != nil {
		return nil, err
	}
	result, err := h.taskService().UpdateTaskSubtreeVisibility(
		ctx, taskActor(actor), id, visibility, req.Msg.TakeOwnership,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	task, err := taskRecordToProto(result.Root)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateTaskSubtreeVisibilityResponse{
		Task:         task,
		UpdatedCount: result.UpdatedCount,
	}), nil
}

func batchOutcomesToProto(outcomes []store.TaskBatchOutcome) ([]*workspacev1.BatchTaskOutcome, int64, error) {
	items := make([]*workspacev1.BatchTaskOutcome, 0, len(outcomes))
	var updated int64
	for _, outcome := range outcomes {
		item := &workspacev1.BatchTaskOutcome{
			Id:      outcome.ID,
			Outcome: outcome.Outcome,
		}
		if outcome.Reason != "" {
			reason := outcome.Reason
			item.Reason = &reason
		}
		if outcome.Outcome == "updated" {
			updated++
			if outcome.Task != nil {
				task, err := taskRecordToProto(outcome.Task)
				if err != nil {
					return nil, 0, err
				}
				item.Task = task
			}
		}
		items = append(items, item)
	}
	return items, updated, nil
}

// BatchUpdateTasks patches up to 500 tasks with per-task outcomes.
func (h *TaskHandler) BatchUpdateTasks(
	ctx context.Context,
	req *connect.Request[workspacev1.BatchUpdateTasksRequest],
) (*connect.Response[workspacev1.BatchUpdateTasksResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	patch := store.TaskBatchPatch{
		Priority:        taskNullableInt32Patch(req.Msg.Priority),
		AssigneeUserID:  taskNullableStringPatch(req.Msg.AssigneeUserId),
		AssigneeAgentID: taskNullableStringPatch(req.Msg.AssigneeAgentId),
	}
	if req.Msg.Status != nil {
		status, statusErr := taskStatusFromProto(*req.Msg.Status)
		if statusErr != nil {
			return nil, statusErr
		}
		patch.Status = store.SetOptional(status)
	}
	outcomes, err := h.taskService().BatchUpdateTasks(ctx, taskActor(actor), req.Msg.Ids, patch)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items, updated, convErr := batchOutcomesToProto(outcomes)
	if convErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.BatchUpdateTasksResponse{
		Items:        items,
		UpdatedCount: updated,
	}), nil
}

// BatchArchiveTasks archives or restores up to 500 tasks.
func (h *TaskHandler) BatchArchiveTasks(
	ctx context.Context,
	req *connect.Request[workspacev1.BatchArchiveTasksRequest],
) (*connect.Response[workspacev1.BatchArchiveTasksResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	outcomes, err := h.taskService().BatchArchiveTasks(
		ctx, taskActor(actor), req.Msg.Ids, req.Msg.Archived,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items, updated, convErr := batchOutcomesToProto(outcomes)
	if convErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.BatchArchiveTasksResponse{
		Items:        items,
		UpdatedCount: updated,
	}), nil
}

// BatchDeleteTasks hard-deletes up to 500 tasks.
func (h *TaskHandler) BatchDeleteTasks(
	ctx context.Context,
	req *connect.Request[workspacev1.BatchDeleteTasksRequest],
) (*connect.Response[workspacev1.BatchDeleteTasksResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	outcomes, err := h.taskService().BatchDeleteTasks(ctx, taskActor(actor), req.Msg.Ids)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items, deleted, convErr := batchOutcomesToProto(outcomes)
	if convErr != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.BatchDeleteTasksResponse{
		Items:        items,
		DeletedCount: deleted,
	}), nil
}
