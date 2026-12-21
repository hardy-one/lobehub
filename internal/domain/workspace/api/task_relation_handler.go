package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ListTaskDependencies lists dependencies of one visible task.
func (h *TaskHandler) ListTaskDependencies(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskDependenciesRequest],
) (*connect.Response[workspacev1.ListTaskDependenciesResponse], error) {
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
	records, err := h.taskService().ListTaskDependencies(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items := make([]*workspacev1.TaskDependency, 0, len(records))
	for _, rec := range records {
		item, mapErr := taskDependencyRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTaskDependenciesResponse{Items: items}), nil
}

// AddTaskDependency adds one typed dependency edge.
func (h *TaskHandler) AddTaskDependency(
	ctx context.Context,
	req *connect.Request[workspacev1.AddTaskDependencyRequest],
) (*connect.Response[workspacev1.AddTaskDependencyResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	dependencyType, err := taskDependencyTypeFromProto(msg.Type)
	if err != nil {
		return nil, err
	}
	rec, err := h.taskService().AddTaskDependency(ctx, taskActor(actor), store.AddTaskDependencyInput{
		TaskID:      msg.TaskId,
		DependsOnID: msg.DependsOnId,
		Type:        dependencyType,
		Condition:   jsonValueFromProto(msg.Condition),
	})
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	dependency, err := taskDependencyRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddTaskDependencyResponse{Dependency: dependency}), nil
}

// RemoveTaskDependency removes one dependency edge.
func (h *TaskHandler) RemoveTaskDependency(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveTaskDependencyRequest],
) (*connect.Response[workspacev1.RemoveTaskDependencyResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.taskService().RemoveTaskDependency(
		ctx, taskActor(actor), req.Msg.TaskId, req.Msg.DependsOnId,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	return connect.NewResponse(&workspacev1.RemoveTaskDependencyResponse{Removed: removed}), nil
}

// GetTaskExternalLink returns the external link attached to one task.
func (h *TaskHandler) GetTaskExternalLink(
	ctx context.Context,
	req *connect.Request[workspacev1.GetTaskExternalLinkRequest],
) (*connect.Response[workspacev1.GetTaskExternalLinkResponse], error) {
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
	rec, err := h.taskService().GetTaskExternalLink(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	if rec == nil {
		return nil, notFoundError("task external link not found")
	}
	link, err := taskExternalLinkRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetTaskExternalLinkResponse{Link: link}), nil
}

// CreateTaskExternalLink creates the external link of one task.
func (h *TaskHandler) CreateTaskExternalLink(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateTaskExternalLinkRequest],
) (*connect.Response[workspacev1.CreateTaskExternalLinkResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	externalUpdatedAt, err := timestampFromProto(msg.ExternalUpdatedAt)
	if err != nil {
		return nil, err
	}
	rec, err := h.taskService().CreateTaskExternalLink(ctx, taskActor(actor), store.CreateTaskExternalLinkInput{
		TaskID:              msg.TaskId,
		Provider:            msg.Provider,
		ExternalID:          msg.ExternalId,
		ExternalIdentifier:  msg.ExternalIdentifier,
		ExternalURL:         msg.ExternalUrl,
		ExternalContainerID: copyString(msg.ExternalContainerId),
		ExternalUpdatedAt:   externalUpdatedAt,
		SyncedHash:          msg.SyncedHash,
		Metadata:            structFromProto(msg.Metadata),
	})
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	link, err := taskExternalLinkRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateTaskExternalLinkResponse{Link: link}), nil
}

// UpdateTaskExternalLink patches the external link of one task.
func (h *TaskHandler) UpdateTaskExternalLink(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateTaskExternalLinkRequest],
) (*connect.Response[workspacev1.UpdateTaskExternalLinkResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	taskID := strings.TrimSpace(msg.TaskId)
	if taskID == "" {
		return nil, invalidArgument("taskId is required")
	}
	patch := store.TaskExternalLinkUpdate{
		ExternalIdentifier:  taskNullableStringPatch(msg.ExternalIdentifier),
		ExternalURL:         taskNullableStringPatch(msg.ExternalUrl),
		ExternalContainerID: taskNullableStringPatch(msg.ExternalContainerId),
		SyncedHash:          taskNullableStringPatch(msg.SyncedHash),
	}
	if msg.Metadata != nil {
		patch.Metadata = store.SetOptional(msg.Metadata.AsMap())
	}
	if patch.ExternalUpdatedAt, err = taskNullableTimestampPatch(msg.ExternalUpdatedAt); err != nil {
		return nil, err
	}
	rec, err := h.taskService().UpdateTaskExternalLink(ctx, taskActor(actor), taskID, patch)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	link, err := taskExternalLinkRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateTaskExternalLinkResponse{Link: link}), nil
}

// DeleteTaskExternalLink removes the external link of one task.
func (h *TaskHandler) DeleteTaskExternalLink(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteTaskExternalLinkRequest],
) (*connect.Response[workspacev1.DeleteTaskExternalLinkResponse], error) {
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
	deleted, err := h.taskService().DeleteTaskExternalLink(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	return connect.NewResponse(&workspacev1.DeleteTaskExternalLinkResponse{Deleted: deleted}), nil
}

// ListTaskDocuments lists documents pinned to one task.
func (h *TaskHandler) ListTaskDocuments(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskDocumentsRequest],
) (*connect.Response[workspacev1.ListTaskDocumentsResponse], error) {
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
	records, err := h.taskService().ListTaskDocuments(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items := make([]*workspacev1.TaskDocument, 0, len(records))
	for _, rec := range records {
		item, mapErr := taskDocumentRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTaskDocumentsResponse{Items: items}), nil
}

// PinTaskDocument pins one accessible document to a task.
func (h *TaskHandler) PinTaskDocument(
	ctx context.Context,
	req *connect.Request[workspacev1.PinTaskDocumentRequest],
) (*connect.Response[workspacev1.PinTaskDocumentResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	pinnedBy := ""
	if msg.PinnedBy != nil {
		pinnedBy = *msg.PinnedBy
	}
	rec, err := h.taskService().PinTaskDocument(
		ctx, taskActor(actor), msg.TaskId, msg.DocumentId, pinnedBy,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	document, err := taskDocumentRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.PinTaskDocumentResponse{Document: document}), nil
}

// UnpinTaskDocument removes one document from a task.
func (h *TaskHandler) UnpinTaskDocument(
	ctx context.Context,
	req *connect.Request[workspacev1.UnpinTaskDocumentRequest],
) (*connect.Response[workspacev1.UnpinTaskDocumentResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.taskService().UnpinTaskDocument(
		ctx, taskActor(actor), req.Msg.TaskId, req.Msg.DocumentId,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	return connect.NewResponse(&workspacev1.UnpinTaskDocumentResponse{Removed: removed}), nil
}

// ListTaskTopics lists run associations of one task.
func (h *TaskHandler) ListTaskTopics(
	ctx context.Context,
	req *connect.Request[workspacev1.ListTaskTopicsRequest],
) (*connect.Response[workspacev1.ListTaskTopicsResponse], error) {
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
	records, err := h.taskService().ListTaskTopics(ctx, taskActor(actor), taskID)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	items := make([]*workspacev1.TaskTopic, 0, len(records))
	for _, rec := range records {
		item, mapErr := taskTopicRecordToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListTaskTopicsResponse{Items: items}), nil
}

// AddTaskTopic associates one accessible topic with a task.
func (h *TaskHandler) AddTaskTopic(
	ctx context.Context,
	req *connect.Request[workspacev1.AddTaskTopicRequest],
) (*connect.Response[workspacev1.AddTaskTopicResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status := ""
	if msg.Status != nil {
		status = *msg.Status
	}
	rec, err := h.taskService().AddTaskTopic(ctx, taskActor(actor), store.AddTaskTopicInput{
		TaskID:      msg.TaskId,
		TopicID:     msg.TopicId,
		Seq:         msg.Seq,
		OperationID: copyString(msg.OperationId),
		Status:      status,
		Trigger:     copyString(msg.Trigger),
		Handoff:     jsonValueFromProto(msg.Handoff),
	})
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	topic, err := taskTopicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddTaskTopicResponse{Topic: topic}), nil
}

// RemoveTaskTopic removes a topic association from a task.
func (h *TaskHandler) RemoveTaskTopic(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveTaskTopicRequest],
) (*connect.Response[workspacev1.RemoveTaskTopicResponse], error) {
	actor, err := resolveTaskActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.taskService().RemoveTaskTopic(
		ctx, taskActor(actor), req.Msg.TaskId, req.Msg.TopicId,
	)
	if err != nil {
		return nil, mapTaskStoreError(err)
	}
	return connect.NewResponse(&workspacev1.RemoveTaskTopicResponse{Removed: removed}), nil
}
