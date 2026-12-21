package api

import (
	"context"
	"net/http"

	"connectrpc.com/connect"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
)

// GenerationHandler adapts GenerationService to app.GenerationService.
type GenerationHandler struct {
	service GenerationService
}

var _ modelv1connect.GenerationServiceHandler = (*GenerationHandler)(nil)

// NewGenerationHandler builds a GenerationService handler over service.
func NewGenerationHandler(service GenerationService) *GenerationHandler {
	return &GenerationHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *GenerationHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return modelv1connect.NewGenerationServiceHandler(h, opts...)
}

// Mount registers GenerationService on mux at its generated path.
func (h *GenerationHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *GenerationHandler) actor(ctx context.Context) (*actorPair, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	raw, err := resolveBusinessActor(ctx)
	if err != nil {
		return nil, err
	}
	return &actorPair{raw: raw, app: toAppActor(raw)}, nil
}

// GetGenerationStatus returns the async task status and generation.
func (h *GenerationHandler) GetGenerationStatus(
	ctx context.Context,
	req *connect.Request[modelv1.GetGenerationStatusRequest],
) (*connect.Response[modelv1.GetGenerationStatusResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	view, err := h.service.GetGenerationStatus(
		ctx, actor.app, req.Msg.GetAsyncTaskId(), req.Msg.GetGenerationId())
	if err != nil {
		return nil, mapAppError(err)
	}
	message, err := mapGenerationStatus(view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(message), nil
}

// ListGenerationBatches returns the batches of one topic.
func (h *GenerationHandler) ListGenerationBatches(
	ctx context.Context,
	req *connect.Request[modelv1.ListGenerationBatchesRequest],
) (*connect.Response[modelv1.ListGenerationBatchesResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	views, err := h.service.ListGenerationBatches(
		ctx, actor.app, req.Msg.GetTopicId(), req.Msg.GetType())
	if err != nil {
		return nil, mapAppError(err)
	}
	batches := make([]*modelv1.GenerationBatch, 0, len(views))
	for _, view := range views {
		mapped, mapErr := mapGenerationBatch(view)
		if mapErr != nil {
			return nil, internalError()
		}
		batches = append(batches, mapped)
	}
	return connect.NewResponse(&modelv1.ListGenerationBatchesResponse{Batches: batches}), nil
}

// ListRecentGenerationBatches returns one page of recent batches.
func (h *GenerationHandler) ListRecentGenerationBatches(
	ctx context.Context,
	req *connect.Request[modelv1.ListRecentGenerationBatchesRequest],
) (*connect.Response[modelv1.ListRecentGenerationBatchesResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	views, next, err := h.service.ListRecentGenerationBatches(
		ctx, actor.app, msg.GetCursor(), msg.GetLimit(), msg.GetType())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*modelv1.GenerationBatch, 0, len(views))
	for _, view := range views {
		mapped, mapErr := mapGenerationBatch(view)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&modelv1.ListRecentGenerationBatchesResponse{
		Items:      items,
		NextCursor: copyString(next),
	}), nil
}

// ListGenerationTopics returns caller-scoped generation topics.
func (h *GenerationHandler) ListGenerationTopics(
	ctx context.Context,
	req *connect.Request[modelv1.ListGenerationTopicsRequest],
) (*connect.Response[modelv1.ListGenerationTopicsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	views, err := h.service.ListGenerationTopics(ctx, actor.app, req.Msg.GetType())
	if err != nil {
		return nil, mapAppError(err)
	}
	topics := make([]*modelv1.GenerationTopic, 0, len(views))
	for _, view := range views {
		mapped, mapErr := mapGenerationTopic(view)
		if mapErr != nil {
			return nil, internalError()
		}
		topics = append(topics, mapped)
	}
	return connect.NewResponse(&modelv1.ListGenerationTopicsResponse{Topics: topics}), nil
}

// CreateGenerationTopic creates one topic.
func (h *GenerationHandler) CreateGenerationTopic(
	ctx context.Context,
	req *connect.Request[modelv1.CreateGenerationTopicRequest],
) (*connect.Response[modelv1.CreateGenerationTopicResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	view, err := h.service.CreateGenerationTopic(
		ctx, actor.app, msg.GetTitle(), msg.GetType(), msg.GetVisibility())
	if err != nil {
		return nil, mapAppError(err)
	}
	topic, err := mapGenerationTopic(*view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.CreateGenerationTopicResponse{
		Id:    view.ID,
		Topic: topic,
	}), nil
}

// UpdateGenerationTopic patches a topic title.
func (h *GenerationHandler) UpdateGenerationTopic(
	ctx context.Context,
	req *connect.Request[modelv1.UpdateGenerationTopicRequest],
) (*connect.Response[modelv1.UpdateGenerationTopicResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	title := optionalNullableText(msg.Title)
	view, err := h.service.UpdateGenerationTopic(ctx, actor.app, msg.GetId(), title)
	if err != nil {
		return nil, mapAppError(err)
	}
	topic, err := mapGenerationTopic(*view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.UpdateGenerationTopicResponse{Topic: topic}), nil
}

// SetGenerationTopicVisibility toggles topic visibility.
func (h *GenerationHandler) SetGenerationTopicVisibility(
	ctx context.Context,
	req *connect.Request[modelv1.SetGenerationTopicVisibilityRequest],
) (*connect.Response[modelv1.SetGenerationTopicVisibilityResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	success, err := h.service.SetGenerationTopicVisibility(
		ctx, actor.app, req.Msg.GetId(), req.Msg.GetVisibility())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&modelv1.SetGenerationTopicVisibilityResponse{Success: success}), nil
}

// GetAsyncTask returns one async task.
func (h *GenerationHandler) GetAsyncTask(
	ctx context.Context,
	req *connect.Request[modelv1.GetAsyncTaskRequest],
) (*connect.Response[modelv1.GetAsyncTaskResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.GetAsyncTask(ctx, actor.app, req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	task, err := mapAsyncTask(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.GetAsyncTaskResponse{Task: task}), nil
}

// ListAsyncTasksByType returns async tasks of one type.
func (h *GenerationHandler) ListAsyncTasksByType(
	ctx context.Context,
	req *connect.Request[modelv1.ListAsyncTasksByTypeRequest],
) (*connect.Response[modelv1.ListAsyncTasksByTypeResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListAsyncTasksByType(ctx, actor.app, req.Msg.GetType())
	if err != nil {
		return nil, mapAppError(err)
	}
	tasks := make([]*modelv1.AsyncTask, 0, len(records))
	for index := range records {
		mapped, mapErr := mapAsyncTask(&records[index])
		if mapErr != nil {
			return nil, internalError()
		}
		tasks = append(tasks, mapped)
	}
	return connect.NewResponse(&modelv1.ListAsyncTasksByTypeResponse{Tasks: tasks}), nil
}
