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

// AgentBotProviderHandler adapts the integration AgentBotProviderService RPCs
// to the app-layer service.
type AgentBotProviderHandler struct {
	service *app.AgentBotProviderService
}

var _ integrationv1connect.AgentBotProviderServiceHandler = (*AgentBotProviderHandler)(nil)

// NewAgentBotProviderHandler builds a handler over the PostgreSQL pool.
func NewAgentBotProviderHandler(db *sql.DB, opts ...HandlerOption) *AgentBotProviderHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.AgentBotProviderServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithAgentBotProviderClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithAgentBotProviderSecretCipher(cfg.cipher))
	}
	return &AgentBotProviderHandler{service: app.NewAgentBotProviderService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *AgentBotProviderHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return integrationv1connect.NewAgentBotProviderServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AgentBotProviderHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateBotProvider binds a platform application to an agent.
func (h *AgentBotProviderHandler) CreateBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.CreateBotProviderRequest],
) (*connect.Response[integrationv1.CreateBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.CreateBotProvider(ctx, appActor(actor), app.CreateAgentBotProviderInput{
		AgentID:       msg.GetAgentId(),
		Platform:      msg.GetPlatform(),
		ApplicationID: msg.GetApplicationId(),
		Credentials:   structFromProto(msg.GetCredentials()),
		Enabled:       msg.Enabled,
		Settings:      structFromProto(msg.GetSettings()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoAgentBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CreateBotProviderResponse{
		Provider: provider,
	}), nil
}

// GetBotProvider returns one visible provider without credentials.
func (h *AgentBotProviderHandler) GetBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.GetBotProviderRequest],
) (*connect.Response[integrationv1.GetBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetBotProvider(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoAgentBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetBotProviderResponse{
		Provider: provider,
	}), nil
}

// ListBotProviders lists visible providers filtered by agent/platform.
func (h *AgentBotProviderHandler) ListBotProviders(
	ctx context.Context,
	req *connect.Request[integrationv1.ListBotProvidersRequest],
) (*connect.Response[integrationv1.ListBotProvidersResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.ListBotProviders(ctx, appActor(actor), store.AgentBotProviderQuery{
		AgentID:  req.Msg.AgentId,
		Platform: req.Msg.Platform,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*integrationv1.AgentBotProvider, 0, len(items))
	for _, item := range items {
		provider, err := toProtoAgentBotProvider(item)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, provider)
	}
	return connect.NewResponse(&integrationv1.ListBotProvidersResponse{Items: out}), nil
}

// UpdateBotProvider patches one visible provider.
func (h *AgentBotProviderHandler) UpdateBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateBotProviderRequest],
) (*connect.Response[integrationv1.UpdateBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := app.UpdateAgentBotProviderInput{
		Credentials: optionalStructFromProto(msg.Credentials),
		Settings:    optionalStructFromProto(msg.Settings),
	}
	if msg.Platform != nil {
		if msg.Platform.Value == nil {
			return nil, invalidArgument("platform cannot be cleared")
		}
		input.Platform = store.SetOptional(*msg.Platform.Value)
	}
	if msg.ApplicationId != nil {
		if msg.ApplicationId.Value == nil {
			return nil, invalidArgument("applicationId cannot be cleared")
		}
		input.ApplicationID = store.SetOptional(*msg.ApplicationId.Value)
	}
	if msg.Enabled != nil {
		if msg.Enabled.Value == nil {
			return nil, invalidArgument("enabled cannot be cleared")
		}
		input.Enabled = store.SetOptional(*msg.Enabled.Value)
	}
	rec, err := h.service.UpdateBotProvider(ctx, appActor(actor), msg.GetId(), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoAgentBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateBotProviderResponse{
		Provider: provider,
	}), nil
}

// DeleteBotProvider hard-deletes one visible provider.
func (h *AgentBotProviderHandler) DeleteBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteBotProviderRequest],
) (*connect.Response[integrationv1.DeleteBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteBotProvider(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteBotProviderResponse{Deleted: deleted}), nil
}

// MarkBotProviderActive records activity without changing updated_at.
func (h *AgentBotProviderHandler) MarkBotProviderActive(
	ctx context.Context,
	req *connect.Request[integrationv1.MarkBotProviderActiveRequest],
) (*connect.Response[integrationv1.MarkBotProviderActiveResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.MarkBotProviderActive(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoAgentBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.MarkBotProviderActiveResponse{
		Provider: provider,
	}), nil
}

// SystemBotProviderHandler adapts SystemBotProviderService RPCs.
type SystemBotProviderHandler struct {
	service *app.SystemBotProviderService
}

var _ integrationv1connect.SystemBotProviderServiceHandler = (*SystemBotProviderHandler)(nil)

// NewSystemBotProviderHandler builds a handler over the PostgreSQL pool.
func NewSystemBotProviderHandler(db *sql.DB, opts ...HandlerOption) *SystemBotProviderHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.SystemBotProviderServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithSystemBotProviderClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithSystemBotProviderSecretCipher(cfg.cipher))
	}
	return &SystemBotProviderHandler{service: app.NewSystemBotProviderService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *SystemBotProviderHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return integrationv1connect.NewSystemBotProviderServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *SystemBotProviderHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// UpsertSystemBotProvider inserts or replaces the provider for a platform.
func (h *SystemBotProviderHandler) UpsertSystemBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.UpsertSystemBotProviderRequest],
) (*connect.Response[integrationv1.UpsertSystemBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.Credentials == nil {
		return nil, invalidArgument("credentials are required")
	}
	rec, created, err := h.service.UpsertSystemBotProvider(
		ctx,
		appActor(actor),
		app.UpsertSystemBotProviderInput{
			Platform:       msg.GetPlatform(),
			Credentials:    msg.Credentials.AsMap(),
			Enabled:        msg.Enabled,
			ApplicationID:  msg.ApplicationId,
			ConnectionMode: msg.ConnectionMode,
			Settings:       structFromProto(msg.Settings),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoSystemBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpsertSystemBotProviderResponse{
		Provider: provider,
		Created:  created,
	}), nil
}

// GetSystemBotProvider returns one system provider.
func (h *SystemBotProviderHandler) GetSystemBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.GetSystemBotProviderRequest],
) (*connect.Response[integrationv1.GetSystemBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetSystemBotProvider(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoSystemBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetSystemBotProviderResponse{
		Provider: provider,
	}), nil
}

// ListSystemBotProviders lists all system providers.
func (h *SystemBotProviderHandler) ListSystemBotProviders(
	ctx context.Context,
	req *connect.Request[integrationv1.ListSystemBotProvidersRequest],
) (*connect.Response[integrationv1.ListSystemBotProvidersResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListSystemBotProviders(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.SystemBotProvider, 0, len(records))
	for _, rec := range records {
		provider, err := toProtoSystemBotProvider(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, provider)
	}
	return connect.NewResponse(&integrationv1.ListSystemBotProvidersResponse{
		Items: items,
	}), nil
}

// UpdateSystemBotProvider patches one system provider.
func (h *SystemBotProviderHandler) UpdateSystemBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateSystemBotProviderRequest],
) (*connect.Response[integrationv1.UpdateSystemBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := app.UpdateSystemBotProviderInput{
		ApplicationID:  optionalStringFromProto(msg.ApplicationId),
		ConnectionMode: optionalStringFromProto(msg.ConnectionMode),
		Settings:       optionalStructFromProto(msg.Settings),
		Credentials:    optionalStructFromProto(msg.Credentials),
	}
	if input.Credentials.Set && input.Credentials.Value == nil {
		return nil, invalidArgument("credentials cannot be cleared")
	}
	if msg.Enabled != nil {
		if msg.Enabled.Value == nil {
			return nil, invalidArgument("enabled cannot be cleared")
		}
		input.Enabled = store.SetOptional(*msg.Enabled.Value)
	}
	rec, err := h.service.UpdateSystemBotProvider(ctx, appActor(actor), msg.GetId(), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoSystemBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateSystemBotProviderResponse{
		Provider: provider,
	}), nil
}

// SetSystemBotProviderEnabled toggles one system provider.
func (h *SystemBotProviderHandler) SetSystemBotProviderEnabled(
	ctx context.Context,
	req *connect.Request[integrationv1.SetSystemBotProviderEnabledRequest],
) (*connect.Response[integrationv1.SetSystemBotProviderEnabledResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.SetSystemBotProviderEnabled(
		ctx, appActor(actor), req.Msg.GetId(), req.Msg.GetEnabled(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	provider, err := toProtoSystemBotProvider(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SetSystemBotProviderEnabledResponse{
		Provider: provider,
	}), nil
}

// DeleteSystemBotProvider hard-deletes one system provider.
func (h *SystemBotProviderHandler) DeleteSystemBotProvider(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteSystemBotProviderRequest],
) (*connect.Response[integrationv1.DeleteSystemBotProviderResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteSystemBotProvider(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteSystemBotProviderResponse{
		Deleted: deleted,
	}), nil
}
