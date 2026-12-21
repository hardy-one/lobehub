package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// InboundWebhookHandler adapts the integration InboundWebhookService RPCs to
// the app-layer InboundWebhookService.
type InboundWebhookHandler struct {
	service *app.InboundWebhookService
}

var _ integrationv1connect.InboundWebhookServiceHandler = (*InboundWebhookHandler)(nil)

// NewInboundWebhookHandler builds a handler over the PostgreSQL pool.
func NewInboundWebhookHandler(db *sql.DB, opts ...HandlerOption) *InboundWebhookHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.InboundWebhookServiceOption, 0, 3)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithWebhookClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithWebhookSecretCipher(cfg.cipher))
	}
	if cfg.tokens != nil {
		serviceOpts = append(serviceOpts, app.WithWebhookTokenGenerator(cfg.tokens))
	}
	return &InboundWebhookHandler{service: app.NewInboundWebhookService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *InboundWebhookHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewInboundWebhookServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *InboundWebhookHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateInboundWebhook creates one webhook and returns its secret once.
func (h *InboundWebhookHandler) CreateInboundWebhook(
	ctx context.Context,
	req *connect.Request[integrationv1.CreateInboundWebhookRequest],
) (*connect.Response[integrationv1.CreateInboundWebhookResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetKind() == integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_UNSPECIFIED {
		return nil, invalidArgument("kind is required")
	}
	kind, err := webhookKindFromProto(msg.GetKind())
	if err != nil {
		return nil, err
	}
	status, err := webhookStatusFromProto(msg.GetStatus(), false)
	if err != nil {
		return nil, err
	}
	result, err := h.service.CreateInboundWebhook(ctx, appActor(actor), app.CreateInboundWebhookInput{
		AgentID:      msg.GetAgentId(),
		Kind:         kind,
		Name:         msg.Name,
		Status:       status,
		TopicID:      msg.TopicId,
		Instructions: msg.Instructions,
		Secret:       msg.Secret,
		Verification: structFromProto(msg.Verification),
		Config:       structFromProto(msg.Config),
		ConnectorID:  msg.ConnectorId,
		DedupeKey:    msg.DedupeKey,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(result.Webhook)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CreateInboundWebhookResponse{
		Webhook: webhook,
		Secret:  result.Secret,
	}), nil
}

// GetInboundWebhook returns one scoped webhook without its secret.
func (h *InboundWebhookHandler) GetInboundWebhook(
	ctx context.Context,
	req *connect.Request[integrationv1.GetInboundWebhookRequest],
) (*connect.Response[integrationv1.GetInboundWebhookResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetInboundWebhook(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetInboundWebhookResponse{Webhook: webhook}), nil
}

// ListInboundWebhooks lists scoped webhooks without secrets.
func (h *InboundWebhookHandler) ListInboundWebhooks(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInboundWebhooksRequest],
) (*connect.Response[integrationv1.ListInboundWebhooksResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	kind, err := webhookKindFromProto(msg.GetKind())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListInboundWebhooks(ctx, appActor(actor), app.InboundWebhookFilter{
		AgentID:       msg.AgentId,
		ConnectorID:   msg.ConnectorId,
		TopicID:       msg.TopicId,
		Kind:          kind,
		IncludeHidden: msg.GetIncludeHidden(),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.InboundWebhook, 0, len(records))
	for _, rec := range records {
		webhook, err := toProtoInboundWebhook(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, webhook)
	}
	return connect.NewResponse(&integrationv1.ListInboundWebhooksResponse{Items: items}), nil
}

// UpdateInboundWebhook patches one scoped webhook without exposing secrets.
func (h *InboundWebhookHandler) UpdateInboundWebhook(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateInboundWebhookRequest],
) (*connect.Response[integrationv1.UpdateInboundWebhookResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := app.UpdateInboundWebhookInput{
		Name:         optionalStringFromProto(msg.Name),
		Instructions: optionalStringFromProto(msg.Instructions),
		Config:       optionalStructFromProto(msg.Config),
		TopicID:      optionalStringFromProto(msg.TopicId),
	}
	if msg.ExpectedConfig != nil {
		expected := msg.ExpectedConfig.AsMap()
		input.ExpectedConfig = &expected
	}
	if msg.Status != nil {
		if msg.Status.Value == nil {
			return nil, invalidArgument("status cannot be cleared")
		}
		status, err := webhookStatusFromProto(*msg.Status.Value, true)
		if err != nil {
			return nil, err
		}
		input.Status = store.SetOptional(status)
	}
	rec, err := h.service.UpdateInboundWebhook(ctx, appActor(actor), msg.GetId(), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateInboundWebhookResponse{Webhook: webhook}), nil
}

// DeleteInboundWebhook hard-deletes one scoped webhook.
func (h *InboundWebhookHandler) DeleteInboundWebhook(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteInboundWebhookRequest],
) (*connect.Response[integrationv1.DeleteInboundWebhookResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteInboundWebhook(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteInboundWebhookResponse{Deleted: true}), nil
}

// RotateInboundWebhookSecret rotates a webhook secret and returns it once.
func (h *InboundWebhookHandler) RotateInboundWebhookSecret(
	ctx context.Context,
	req *connect.Request[integrationv1.RotateInboundWebhookSecretRequest],
) (*connect.Response[integrationv1.RotateInboundWebhookSecretResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.service.RotateInboundWebhookSecret(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.Secret,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(result.Webhook)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RotateInboundWebhookSecretResponse{
		Webhook: webhook,
		Secret:  result.Secret,
	}), nil
}

// MergeInboundWebhookState merges state keys with optional compare-and-set
// expectations.
func (h *InboundWebhookHandler) MergeInboundWebhookState(
	ctx context.Context,
	req *connect.Request[integrationv1.MergeInboundWebhookStateRequest],
) (*connect.Response[integrationv1.MergeInboundWebhookStateResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	patch := structFromProto(msg.Patch)
	if patch == nil {
		return nil, invalidArgument("patch is required")
	}
	expectations := make([]store.InboundWebhookStateExpectation, 0, len(msg.GetExpect()))
	for _, item := range msg.GetExpect() {
		if item == nil {
			return nil, invalidArgument("expectation is required")
		}
		if item.GetExpectAbsent() {
			if item.GetExpected() != nil {
				return nil, invalidArgument("expected value must be omitted when expect_absent is true")
			}
			expectations = append(expectations, store.InboundWebhookStateExpectation{
				Key:    item.GetKey(),
				Absent: true,
			})
			continue
		}
		value := item.GetExpected()
		if value == nil {
			return nil, invalidArgument("expected value is required unless expect_absent is true")
		}
		expectations = append(expectations, store.InboundWebhookStateExpectation{
			Key:   item.GetKey(),
			Value: value.AsInterface(),
		})
	}
	rec, updated, err := h.service.MergeInboundWebhookState(
		ctx, appActor(actor), msg.GetId(), patch, expectations,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	var webhook *integrationv1.InboundWebhook
	if rec != nil {
		webhook, err = toProtoInboundWebhook(rec)
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&integrationv1.MergeInboundWebhookStateResponse{
		Webhook: webhook,
		Updated: updated,
	}), nil
}

// ReserveInboundWebhookWake reserves one agent run in the webhook's window.
func (h *InboundWebhookHandler) ReserveInboundWebhookWake(
	ctx context.Context,
	req *connect.Request[integrationv1.ReserveInboundWebhookWakeRequest],
) (*connect.Response[integrationv1.ReserveInboundWebhookWakeResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	limit := 0
	if msg.Limit != nil {
		if *msg.Limit <= 0 {
			return nil, invalidArgument("limit must be positive")
		}
		limit = int(*msg.Limit)
	}
	windowMS := int64(0)
	if msg.WindowMs != nil {
		if *msg.WindowMs <= 0 {
			return nil, invalidArgument("window_ms must be positive")
		}
		windowMS = *msg.WindowMs
	}
	rec, window, reserved, err := h.service.ReserveInboundWebhookWake(
		ctx, appActor(actor), msg.GetId(), limit, windowMS,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	var webhook *integrationv1.InboundWebhook
	if rec != nil {
		webhook, err = toProtoInboundWebhook(rec)
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&integrationv1.ReserveInboundWebhookWakeResponse{
		Webhook:    webhook,
		Reserved:   reserved,
		WakeWindow: window,
	}), nil
}

// ReleaseInboundWebhookWake returns one reservation fenced by its window.
func (h *InboundWebhookHandler) ReleaseInboundWebhookWake(
	ctx context.Context,
	req *connect.Request[integrationv1.ReleaseInboundWebhookWakeRequest],
) (*connect.Response[integrationv1.ReleaseInboundWebhookWakeResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, released, err := h.service.ReleaseInboundWebhookWake(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.GetWakeWindow(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	var webhook *integrationv1.InboundWebhook
	if rec != nil {
		webhook, err = toProtoInboundWebhook(rec)
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&integrationv1.ReleaseInboundWebhookWakeResponse{
		Webhook:  webhook,
		Released: released,
	}), nil
}

func inboundWebhookRouteToProto(route map[string]any) *integrationv1.InboundWebhookRoute {
	id, _ := route["id"].(string)
	channelID, _ := route["channelId"].(string)
	instructions, _ := route["instructions"].(string)
	enabled := true
	if raw, ok := route["enabled"].(bool); ok {
		enabled = raw
	}
	var threadID *string
	if raw, ok := route["threadId"].(string); ok && raw != "" {
		copied := raw
		threadID = &copied
	}
	return &integrationv1.InboundWebhookRoute{
		Id:           id,
		ChannelId:    channelID,
		ThreadId:     threadID,
		Instructions: instructions,
		Enabled:      enabled,
	}
}

// ListInboundWebhookDeliveryTargets lists deliverable channels and threads.
func (h *InboundWebhookHandler) ListInboundWebhookDeliveryTargets(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInboundWebhookDeliveryTargetsRequest],
) (*connect.Response[integrationv1.ListInboundWebhookDeliveryTargetsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	targets, err := h.service.ListInboundWebhookDeliveryTargets(
		ctx, appActor(actor), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	channels := make([]*integrationv1.InboundWebhookDeliveryTargetChannel, 0, len(targets.Channels))
	for _, channel := range targets.Channels {
		threads := make([]*integrationv1.InboundWebhookDeliveryTargetThread, 0, len(channel.Threads))
		for _, thread := range channel.Threads {
			threads = append(threads, &integrationv1.InboundWebhookDeliveryTargetThread{
				ThreadId: thread.ThreadID,
				Title:    thread.Title,
			})
		}
		channels = append(channels, &integrationv1.InboundWebhookDeliveryTargetChannel{
			ChannelId: channel.ChannelID,
			Title:     channel.Title,
			Threads:   threads,
		})
	}
	var direct *integrationv1.InboundWebhookDeliveryDirectChannel
	if targets.DirectChannel != nil {
		direct = &integrationv1.InboundWebhookDeliveryDirectChannel{
			ChannelId: targets.DirectChannel.ChannelID,
			Title:     targets.DirectChannel.Title,
		}
	}
	return connect.NewResponse(&integrationv1.ListInboundWebhookDeliveryTargetsResponse{
		Available:     targets.Available,
		Channels:      channels,
		DirectChannel: direct,
	}), nil
}

// UpsertInboundWebhookRoute adds or updates one Channel delivery route.
func (h *InboundWebhookHandler) UpsertInboundWebhookRoute(
	ctx context.Context,
	req *connect.Request[integrationv1.UpsertInboundWebhookRouteRequest],
) (*connect.Response[integrationv1.UpsertInboundWebhookRouteResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, route, err := h.service.UpsertInboundWebhookRoute(ctx, appActor(actor), msg.GetId(), app.InboundWebhookRouteInput{
		ID:           msg.RouteId,
		ChannelID:    msg.GetChannelId(),
		ThreadID:     msg.ThreadId,
		Instructions: msg.GetInstructions(),
		Enabled:      msg.Enabled,
		AutoApprove:  msg.AutoApprove,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpsertInboundWebhookRouteResponse{
		Webhook: webhook,
		Route:   inboundWebhookRouteToProto(route),
	}), nil
}

// RemoveInboundWebhookRoute removes one Channel delivery route.
func (h *InboundWebhookHandler) RemoveInboundWebhookRoute(
	ctx context.Context,
	req *connect.Request[integrationv1.RemoveInboundWebhookRouteRequest],
) (*connect.Response[integrationv1.RemoveInboundWebhookRouteResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.RemoveInboundWebhookRoute(
		ctx, appActor(actor), msg.GetId(), msg.RouteId, msg.ChannelId, msg.ThreadId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RemoveInboundWebhookRouteResponse{
		Webhook: webhook,
	}), nil
}

// RecordInboundWebhookDelivery records one event delivery.
func (h *InboundWebhookHandler) RecordInboundWebhookDelivery(
	ctx context.Context,
	req *connect.Request[integrationv1.RecordInboundWebhookDeliveryRequest],
) (*connect.Response[integrationv1.RecordInboundWebhookDeliveryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RecordInboundWebhookDelivery(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.GetIsEvent(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RecordInboundWebhookDeliveryResponse{
		Webhook: webhook,
	}), nil
}

// RecordInboundWebhookRunStarted records that a wake started a run.
func (h *InboundWebhookHandler) RecordInboundWebhookRunStarted(
	ctx context.Context,
	req *connect.Request[integrationv1.RecordInboundWebhookRunStartedRequest],
) (*connect.Response[integrationv1.RecordInboundWebhookRunStartedResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RecordInboundWebhookRunStarted(
		ctx, appActor(actor), req.Msg.GetId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	webhook, err := toProtoInboundWebhook(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RecordInboundWebhookRunStartedResponse{
		Webhook: webhook,
	}), nil
}

// UpdateInboundWebhookIfStatus applies a status-guarded maintenance patch.
func (h *InboundWebhookHandler) UpdateInboundWebhookIfStatus(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateInboundWebhookIfStatusRequest],
) (*connect.Response[integrationv1.UpdateInboundWebhookIfStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if len(msg.GetAllowedStatuses()) == 0 {
		return nil, invalidArgument("allowed_statuses is required")
	}
	statuses := make([]string, 0, len(msg.GetAllowedStatuses()))
	for _, status := range msg.GetAllowedStatuses() {
		if status == integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_UNSPECIFIED {
			return nil, invalidArgument("allowed statuses must be known statuses")
		}
		value, err := webhookStatusFromProto(status, false)
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, invalidArgument("allowed statuses must be known statuses")
		}
		statuses = append(statuses, value)
	}
	update := store.InboundWebhookMaintenanceUpdate{}
	if msg.Status != nil {
		if msg.Status.Value == nil {
			return nil, invalidArgument("status cannot be cleared")
		}
		status, err := webhookStatusFromProto(*msg.Status.Value, false)
		if err != nil {
			return nil, err
		}
		update.Status = &status
	}
	if msg.Name != nil {
		update.Name = msg.Name.Value
	}
	if msg.Instructions != nil {
		update.Instructions = msg.Instructions.Value
	}
	if msg.LastError != nil {
		update.LastError = msg.LastError.Value
	}
	if msg.NextMaintenanceAt != nil {
		if msg.NextMaintenanceAt.Value == nil {
			return nil, invalidArgument("next_maintenance_at cannot be cleared")
		}
		if err := msg.NextMaintenanceAt.Value.CheckValid(); err != nil {
			return nil, invalidArgument("next_maintenance_at is invalid")
		}
		value := msg.NextMaintenanceAt.Value.AsTime()
		update.NextMaintenanceAt = &value
	}
	if msg.LastDeliveryAt != nil {
		if msg.LastDeliveryAt.Value == nil {
			return nil, invalidArgument("last_delivery_at cannot be cleared")
		}
		if err := msg.LastDeliveryAt.Value.CheckValid(); err != nil {
			return nil, invalidArgument("last_delivery_at is invalid")
		}
		value := msg.LastDeliveryAt.Value.AsTime()
		update.LastDeliveryAt = &value
	}
	if msg.MaintenanceFailures != nil {
		value := *msg.MaintenanceFailures
		update.MaintenanceFailures = &value
	}
	if msg.StatePatch != nil {
		update.StatePatch = msg.StatePatch.AsMap()
	}
	rec, updated, err := h.service.UpdateInboundWebhookIfStatus(
		ctx, appActor(actor), msg.GetId(), update, statuses,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	var webhook *integrationv1.InboundWebhook
	if rec != nil {
		webhook, err = toProtoInboundWebhook(rec)
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&integrationv1.UpdateInboundWebhookIfStatusResponse{
		Webhook: webhook,
		Updated: updated,
	}), nil
}
