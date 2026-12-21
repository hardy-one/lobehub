package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
)

// OperationHandler adapts OperationService RPCs to app.OperationService.
type OperationHandler struct {
	service *app.OperationService
}

var _ agentv1connect.OperationServiceHandler = (*OperationHandler)(nil)

// NewOperationHandler builds an operation handler over the PostgreSQL pool.
func NewOperationHandler(db *sql.DB, opts ...HandlerOption) *OperationHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &OperationHandler{service: app.NewOperationService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *OperationHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return agentv1connect.NewOperationServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *OperationHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateOperation creates or idempotently reinitializes one operation.
func (h *OperationHandler) CreateOperation(
	ctx context.Context,
	req *connect.Request[agentv1.CreateOperationRequest],
) (*connect.Response[agentv1.CreateOperationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := createOperationInputFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	rec, created, err := h.service.CreateOperation(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	operation, err := operationToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateOperationResponse{
		Operation: operation,
		Created:   created,
	}), nil
}

// GetOperation returns one operation visible in the caller's scope.
func (h *OperationHandler) GetOperation(
	ctx context.Context,
	req *connect.Request[agentv1.GetOperationRequest],
) (*connect.Response[agentv1.GetOperationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetOperation(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	operation, err := operationToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetOperationResponse{
		Operation: operation,
	}), nil
}

// ListOperations lists scoped operations with filters and pagination.
func (h *OperationHandler) ListOperations(
	ctx context.Context,
	req *connect.Request[agentv1.ListOperationsRequest],
) (*connect.Response[agentv1.ListOperationsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := operationListParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListOperations(ctx, appActor(actor), params)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentOperation, 0, len(items))
	for _, rec := range items {
		operation, mapErr := operationToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, operation)
	}
	return connect.NewResponse(&agentv1.ListOperationsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// UpdateOperationStatus advances one operation through the state machine.
func (h *OperationHandler) UpdateOperationStatus(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateOperationStatusRequest],
) (*connect.Response[agentv1.UpdateOperationStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := updateOperationStatusInputFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	rec, idempotent, err := h.service.UpdateOperationStatus(
		ctx, appActor(actor), req.Msg.GetId(), input,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	operation, err := operationToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateOperationStatusResponse{
		Operation:  operation,
		Idempotent: idempotent,
	}), nil
}
