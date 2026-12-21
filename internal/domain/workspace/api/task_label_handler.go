package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ListTaskLabels returns the shared label registry in caller scope.
func (h *TaskHandler) ListTaskLabels(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskLabelsRequest],
) (*connect.Response[workspacev1.ListTaskLabelsResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.taskService().ListTaskLabels(ctx, taskActor(actor))
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items, err := taskLabelRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ListTaskLabelsResponse{Items: items}), nil
}

// CreateTaskLabel creates one registry label.
func (h *TaskHandler) CreateTaskLabel(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateTaskLabelRequest],
) (*connect.Response[workspacev1.CreateTaskLabelResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := store.CreateTaskLabelInput{
		Name:        msg.Name,
		Description: copyString(msg.Description),
		Color:       copyString(msg.Color),
		IsGroup:     msg.IsGroup,
		ParentID:    copyString(msg.ParentId),
	}
	if msg.SortOrder != nil {
		input.SortOrder = *msg.SortOrder
	}
	rec, err := h.taskService().CreateTaskLabel(ctx, taskActor(actor), input)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	label, err := taskLabelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateTaskLabelResponse{Label: label}), nil
}

// UpdateTaskLabel patches one registry label.
func (h *TaskHandler) UpdateTaskLabel(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateTaskLabelRequest],
) (*connect.Response[workspacev1.UpdateTaskLabelResponse], error) {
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
	patch := store.TaskLabelUpdate{
		Description: taskNullableStringPatch(msg.Description),
		Color:       taskNullableStringPatch(msg.Color),
		ParentID:    taskNullableStringPatch(msg.ParentId),
	}
	if msg.Name != nil {
		name := ""
		if msg.Name.Value != nil {
			name = *msg.Name.Value
		}
		patch.Name = store.SetOptional(name)
	}
	if msg.SortOrder != nil {
		if msg.SortOrder.Value == nil {
			return nil, invalidArgument("sort_order must not be null")
		}
		patch.SortOrder = store.SetOptional(*msg.SortOrder.Value)
	}
	rec, err := h.taskService().UpdateTaskLabel(ctx, taskActor(actor), id, patch)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	label, err := taskLabelRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateTaskLabelResponse{Label: label}), nil
}

// DeleteTaskLabel hard-deletes one registry label.
func (h *TaskHandler) DeleteTaskLabel(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteTaskLabelRequest],
) (*connect.Response[workspacev1.DeleteTaskLabelResponse], error) {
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
	deleted, err := h.taskService().DeleteTaskLabel(ctx, taskActor(actor), id)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	if !deleted {
		return nil, notFoundError("task label not found")
	}
	return connect.NewResponse(&workspacev1.DeleteTaskLabelResponse{Deleted: true}), nil
}

// AttachTaskLabels adds labels to one task.
func (h *TaskHandler) AttachTaskLabels(
	ctx context.Context,
	req *connect.Request[workspacev1.AttachTaskLabelsRequest],
) (*connect.Response[workspacev1.AttachTaskLabelsResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.TaskId)
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	records, err := h.taskService().AttachTaskLabels(ctx, taskActor(actor), taskID, req.Msg.LabelIds)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	labels, err := taskLabelRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AttachTaskLabelsResponse{Labels: labels}), nil
}

// DetachTaskLabels removes labels from one task.
func (h *TaskHandler) DetachTaskLabels(
	ctx context.Context,
	req *connect.Request[workspacev1.DetachTaskLabelsRequest],
) (*connect.Response[workspacev1.DetachTaskLabelsResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.TaskId)
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	records, err := h.taskService().DetachTaskLabels(ctx, taskActor(actor), taskID, req.Msg.LabelIds)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	labels, err := taskLabelRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.DetachTaskLabelsResponse{Labels: labels}), nil
}

// SetTaskLabels replaces one task's label set.
func (h *TaskHandler) SetTaskLabels(
	ctx context.Context,
	req *connect.Request[workspacev1.SetTaskLabelsRequest],
) (*connect.Response[workspacev1.SetTaskLabelsResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.TaskId)
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	records, err := h.taskService().SetTaskLabels(ctx, taskActor(actor), taskID, req.Msg.LabelIds)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	labels, err := taskLabelRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.SetTaskLabelsResponse{Labels: labels}), nil
}

// GetTaskLabels returns the labels of one visible task.
func (h *TaskHandler) GetTaskLabels(
	ctx context.Context,
	req *connect.Request[workspacev1.GetTaskLabelsRequest],
) (*connect.Response[workspacev1.GetTaskLabelsResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	taskID := strings.TrimSpace(req.Msg.TaskId)
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	records, err := h.taskService().GetTaskLabels(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	labels, err := taskLabelRecordsToProto(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetTaskLabelsResponse{Labels: labels}), nil
}
