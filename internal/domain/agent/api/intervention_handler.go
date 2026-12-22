package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
)

// InterventionHandler adapts InterventionService RPCs to
// app.InterventionService.
type InterventionHandler struct {
	service *app.InterventionService
}

var _ agentv1connect.InterventionServiceHandler = (*InterventionHandler)(nil)

// NewInterventionHandler builds an intervention handler over PostgreSQL.
func NewInterventionHandler(
	db *sql.DB,
	opts ...HandlerOption,
) *InterventionHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 3)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	if cfg.interventionResolvedHook != nil {
		serviceOpts = append(serviceOpts, app.WithInterventionResolvedHook(cfg.interventionResolvedHook))
	}
	if cfg.interventionCancelHook != nil {
		serviceOpts = append(serviceOpts, app.WithInterventionCancelledHook(cfg.interventionCancelHook))
	}
	return &InterventionHandler{
		service: app.NewInterventionService(db, serviceOpts...),
	}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *InterventionHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return agentv1connect.NewInterventionServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *InterventionHandler) Mount(
	mux *http.ServeMux,
	opts ...connect.HandlerOption,
) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateInterventionBatch seals and persists one complete batch.
func (h *InterventionHandler) CreateInterventionBatch(
	ctx context.Context,
	req *connect.Request[agentv1.CreateInterventionBatchRequest],
) (*connect.Response[agentv1.CreateInterventionBatchResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := createInterventionBatchInputFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	items, created, err := h.service.CreateBatch(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentIntervention, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := interventionToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.CreateInterventionBatchResponse{
		Interventions: out,
		Created:       created,
	}), nil
}

// GetIntervention returns one intervention and its linked resolution.
func (h *InterventionHandler) GetIntervention(
	ctx context.Context,
	req *connect.Request[agentv1.GetInterventionRequest],
) (*connect.Response[agentv1.GetInterventionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetIntervention(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	intervention, err := interventionToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	var resolution *agentv1.AgentInterventionResolution
	if rec.ResolutionID != nil {
		resolutionRec, getErr := h.service.GetResolution(
			ctx, appActor(actor), *rec.ResolutionID,
		)
		if getErr != nil {
			return nil, mapAppError(getErr)
		}
		resolution, err = resolutionToProto(resolutionRec)
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&agentv1.GetInterventionResponse{
		Intervention: intervention,
		Resolution:   resolution,
	}), nil
}

// ListInterventions lists scoped interventions with filters and pagination.
func (h *InterventionHandler) ListInterventions(
	ctx context.Context,
	req *connect.Request[agentv1.ListInterventionsRequest],
) (*connect.Response[agentv1.ListInterventionsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := interventionListParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListInterventions(
		ctx, appActor(actor), params,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentIntervention, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := interventionToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListInterventionsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

// ResolveInterventionBatch atomically records a decision and links targets.
func (h *InterventionHandler) ResolveInterventionBatch(
	ctx context.Context,
	req *connect.Request[agentv1.ResolveInterventionBatchRequest],
) (*connect.Response[agentv1.ResolveInterventionBatchResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := resolveInterventionBatchInputFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	items, resolutionRec, idempotent, err := h.service.ResolveBatch(
		ctx, appActor(actor), input,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentIntervention, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := interventionToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	resolution, err := resolutionToProto(resolutionRec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.ResolveInterventionBatchResponse{
		Interventions: out,
		Resolution:    resolution,
		Idempotent:    idempotent,
	}), nil
}

// CancelIntervention cancels one pending intervention item.
func (h *InterventionHandler) CancelIntervention(
	ctx context.Context,
	req *connect.Request[agentv1.CancelInterventionRequest],
) (*connect.Response[agentv1.CancelInterventionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, idempotent, err := h.service.Cancel(
		ctx, appActor(actor), req.Msg.GetId(), intPtrFromInt32(req.Msg.ExpectedVersion),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	intervention, err := interventionToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CancelInterventionResponse{
		Intervention: intervention,
		Idempotent:   idempotent,
	}), nil
}

// GetInterventionResolution returns one resolution by id or request id.
func (h *InterventionHandler) GetInterventionResolution(
	ctx context.Context,
	req *connect.Request[agentv1.GetInterventionResolutionRequest],
) (*connect.Response[agentv1.GetInterventionResolutionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	identifier, err := resolutionIdentifier(req.Msg)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetResolution(ctx, appActor(actor), identifier)
	if err != nil {
		return nil, mapAppError(err)
	}
	resolution, err := resolutionToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetInterventionResolutionResponse{
		Resolution: resolution,
	}), nil
}

func resolutionIdentifier(
	msg *agentv1.GetInterventionResolutionRequest,
) (string, error) {
	id := ""
	if msg.Id != nil {
		id = strings.TrimSpace(*msg.Id)
	}
	requestID := ""
	if msg.ResolutionRequestId != nil {
		requestID = strings.TrimSpace(*msg.ResolutionRequestId)
	}
	if id != "" && requestID != "" && id != requestID {
		return "", invalidArgument("provide only one of id or resolution_request_id")
	}
	if id != "" {
		return id, nil
	}
	if requestID != "" {
		return requestID, nil
	}
	return "", invalidArgument("id or resolution_request_id is required")
}

// ListInterventionResolutions lists scoped resolutions with pagination.
func (h *InterventionHandler) ListInterventionResolutions(
	ctx context.Context,
	req *connect.Request[agentv1.ListInterventionResolutionsRequest],
) (*connect.Response[agentv1.ListInterventionResolutionsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params, err := resolutionListParamsFromProto(req.Msg)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListResolutions(
		ctx, appActor(actor), params,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentInterventionResolution, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := resolutionToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListInterventionResolutionsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}
