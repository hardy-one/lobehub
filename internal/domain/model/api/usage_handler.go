package api

import (
	"context"
	"net/http"

	"connectrpc.com/connect"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
)

// UsageHandler adapts UsageService to app.UsageService.
type UsageHandler struct {
	service UsageService
}

var _ modelv1connect.UsageServiceHandler = (*UsageHandler)(nil)

// NewUsageHandler builds a UsageService handler over service.
func NewUsageHandler(service UsageService) *UsageHandler {
	return &UsageHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *UsageHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return modelv1connect.NewUsageServiceHandler(h, opts...)
}

// Mount registers UsageService on mux at its generated path.
func (h *UsageHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *UsageHandler) actor(ctx context.Context) (*actorPair, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	raw, err := resolveBusinessActor(ctx)
	if err != nil {
		return nil, err
	}
	return &actorPair{raw: raw, app: toAppActor(raw)}, nil
}

// FindUsageRecordsByDateRange returns usage records in the date range.
func (h *UsageHandler) FindUsageRecordsByDateRange(
	ctx context.Context,
	req *connect.Request[modelv1.FindUsageRecordsByDateRangeRequest],
) (*connect.Response[modelv1.FindUsageRecordsByDateRangeResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.FindUsageRecordsByDateRange(
		ctx, actor.app, req.Msg.GetStartAt(), req.Msg.GetEndAt(), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*modelv1.UsageRecordItem, 0, len(records))
	for _, record := range records {
		items = append(items, mapUsageRecord(record))
	}
	return connect.NewResponse(&modelv1.FindUsageRecordsByDateRangeResponse{Records: items}), nil
}

// FindByMonth returns usage records for one month.
func (h *UsageHandler) FindByMonth(
	ctx context.Context,
	req *connect.Request[modelv1.FindByMonthRequest],
) (*connect.Response[modelv1.FindByMonthResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.FindByMonth(
		ctx, actor.app, req.Msg.GetMonth(), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*modelv1.UsageRecordItem, 0, len(records))
	for _, record := range records {
		items = append(items, mapUsageRecord(record))
	}
	return connect.NewResponse(&modelv1.FindByMonthResponse{Records: items}), nil
}

// FindAndGroupByDateRange returns usage grouped by day without padding.
func (h *UsageHandler) FindAndGroupByDateRange(
	ctx context.Context,
	req *connect.Request[modelv1.FindAndGroupByDateRangeRequest],
) (*connect.Response[modelv1.FindAndGroupByDateRangeResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	logs, err := h.service.FindAndGroupByDateRange(
		ctx, actor.app, req.Msg.GetStartAt(), req.Msg.GetEndAt(), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*modelv1.UsageLog, 0, len(logs))
	for _, log := range logs {
		items = append(items, mapUsageLog(log))
	}
	return connect.NewResponse(&modelv1.FindAndGroupByDateRangeResponse{Logs: items}), nil
}

// FindAndGroupByDay returns usage grouped by day, padded to the month.
func (h *UsageHandler) FindAndGroupByDay(
	ctx context.Context,
	req *connect.Request[modelv1.FindAndGroupByDayRequest],
) (*connect.Response[modelv1.FindAndGroupByDayResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	logs, err := h.service.FindAndGroupByDay(
		ctx, actor.app, req.Msg.GetMonth(), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*modelv1.UsageLog, 0, len(logs))
	for _, log := range logs {
		items = append(items, mapUsageLog(log))
	}
	return connect.NewResponse(&modelv1.FindAndGroupByDayResponse{Logs: items}), nil
}
