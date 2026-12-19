package api

import (
	"context"
	"net/http"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// LLMGenerationTracingHandler adapts the model LLMGenerationTracingService
// RPCs to tracing.TracingService. Actor and workspace come exclusively from
// the kernel.ActorContext injected into the request context by the edge authn
// layer; request messages never carry identity.
type LLMGenerationTracingHandler struct {
	service Service
}

var _ modelv1connect.LLMGenerationTracingServiceHandler = (*LLMGenerationTracingHandler)(nil)

// NewLLMGenerationTracingHandler builds a handler over service.
func NewLLMGenerationTracingHandler(service Service) *LLMGenerationTracingHandler {
	return &LLMGenerationTracingHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *LLMGenerationTracingHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return modelv1connect.NewLLMGenerationTracingServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *LLMGenerationTracingHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// RecordFeedback patches feedback onto one tracing row visible to the caller's
// actor scope.
func (h *LLMGenerationTracingHandler) RecordFeedback(ctx context.Context, req *connect.Request[modelv1.RecordFeedbackRequest]) (*connect.Response[modelv1.RecordFeedbackResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	tracingID := msg.GetTracingId()
	if tracingID == "" {
		return nil, invalidArgument("tracingId is required")
	}
	if _, parseErr := uuid.Parse(tracingID); parseErr != nil {
		return nil, invalidArgument("tracingId must be a valid UUID")
	}

	signal, err := mapFeedbackSignal(msg.GetSignal())
	if err != nil {
		return nil, err
	}
	source := msg.GetSource()
	if source == "" {
		return nil, invalidArgument("source must not be empty")
	}
	score, err := mapFeedbackScore(msg.Score)
	if err != nil {
		return nil, err
	}

	var data map[string]any
	if msg.Data != nil {
		data = msg.Data.AsMap()
	}

	err = h.service.RecordFeedback(ctx, actor.UserID(), actor.WorkspaceID(), tracingID, tracing.FeedbackParams{
		Data:   data,
		Score:  score,
		Signal: signal,
		Source: source,
	})
	if err != nil {
		return nil, mapServiceError(err)
	}
	return connect.NewResponse(&modelv1.RecordFeedbackResponse{Ok: true}), nil
}

// GetTracing returns one tracing row visible to the caller's actor scope.
func (h *LLMGenerationTracingHandler) GetTracing(ctx context.Context, req *connect.Request[modelv1.GetTracingRequest]) (*connect.Response[modelv1.GetTracingResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	tracingID := req.Msg.GetTracingId()
	if tracingID == "" {
		return nil, invalidArgument("tracingId is required")
	}
	if _, parseErr := uuid.Parse(tracingID); parseErr != nil {
		return nil, invalidArgument("tracingId must be a valid UUID")
	}

	record, err := h.service.FindByID(ctx, actor.UserID(), actor.WorkspaceID(), tracingID)
	if err != nil {
		return nil, mapServiceError(err)
	}
	if record == nil {
		return nil, notFoundError()
	}
	message, err := mapTracingRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&modelv1.GetTracingResponse{Tracing: message}), nil
}

// ListRecentTracings returns caller-scoped tracing rows ordered newest-first.
func (h *LLMGenerationTracingHandler) ListRecentTracings(ctx context.Context, req *connect.Request[modelv1.ListRecentTracingsRequest]) (*connect.Response[modelv1.ListRecentTracingsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}

	limit := 0
	if req.Msg.Limit != nil {
		limit = int(req.Msg.GetLimit())
	}
	records, err := h.service.ListRecent(ctx, actor.UserID(), actor.WorkspaceID(), limit)
	if err != nil {
		return nil, mapServiceError(err)
	}
	tracings := make([]*modelv1.LlmGenerationTracing, 0, len(records))
	for i := range records {
		message, mapErr := mapTracingRecord(records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		tracings = append(tracings, message)
	}
	return connect.NewResponse(&modelv1.ListRecentTracingsResponse{Tracings: tracings}), nil
}

// resolveActor obtains the verified actor from the authn-injected context.
func (h *LLMGenerationTracingHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}
