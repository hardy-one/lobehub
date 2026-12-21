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
