package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
)

// PluginHandler adapts the integration PluginService RPCs to the app-layer
// PluginService.
type PluginHandler struct {
	service *app.PluginService
}

var _ integrationv1connect.PluginServiceHandler = (*PluginHandler)(nil)

// NewPluginHandler builds a handler over the PostgreSQL pool.
func NewPluginHandler(db *sql.DB, opts ...HandlerOption) *PluginHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.PluginServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithPluginClock(cfg.clock))
	}
	return &PluginHandler{service: app.NewPluginService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *PluginHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewPluginServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *PluginHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// ListInstalledPlugins lists visible installed plugins with filters and
// pagination.
func (h *PluginHandler) ListInstalledPlugins(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInstalledPluginsRequest],
) (*connect.Response[integrationv1.ListInstalledPluginsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	pluginType, err := pluginTypeFromProto(msg.GetType(), false)
	if err != nil {
		return nil, err
	}
	items, total, limit, offset, err := h.service.ListInstalledPlugins(
		ctx, appActor(actor), app.ListInstalledPluginsInput{
			Type:   pluginType,
			Source: msg.GetSource(),
			Query:  msg.GetQuery(),
			Limit:  int(msg.GetLimit()),
			Offset: int(msg.GetOffset()),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*integrationv1.InstalledPlugin, 0, len(items))
	for _, item := range items {
		plugin, err := toProtoInstalledPlugin(item)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, plugin)
	}
	return connect.NewResponse(&integrationv1.ListInstalledPluginsResponse{
		Items:  out,
		Total:  total,
		Limit:  int32(limit),
		Offset: int32(offset),
	}), nil
}

// GetInstalledPlugin returns one visible installed plugin by identifier.
func (h *PluginHandler) GetInstalledPlugin(
	ctx context.Context,
	req *connect.Request[integrationv1.GetInstalledPluginRequest],
) (*connect.Response[integrationv1.GetInstalledPluginResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetInstalledPlugin(ctx, appActor(actor), req.Msg.GetIdentifier())
	if err != nil {
		return nil, mapAppError(err)
	}
	plugin, err := toProtoInstalledPlugin(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetInstalledPluginResponse{Plugin: plugin}), nil
}

// InstallPlugin upserts an installed plugin metadata row.
func (h *PluginHandler) InstallPlugin(
	ctx context.Context,
	req *connect.Request[integrationv1.InstallPluginRequest],
) (*connect.Response[integrationv1.InstallPluginResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	pluginType, err := pluginTypeFromProto(msg.GetType(), true)
	if err != nil {
		return nil, err
	}
	rec, created, err := h.service.InstallPlugin(ctx, appActor(actor), app.InstallPluginInput{
		Identifier:   msg.GetIdentifier(),
		Type:         pluginType,
		Manifest:     structFromProto(msg.GetManifest()),
		Settings:     structFromProto(msg.GetSettings()),
		CustomParams: structFromProto(msg.GetCustomParams()),
		Source:       msg.Source,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	plugin, err := toProtoInstalledPlugin(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.InstallPluginResponse{
		Plugin:  plugin,
		Created: created,
	}), nil
}

// UpdateInstalledPlugin patches manifest, settings or custom_params.
func (h *PluginHandler) UpdateInstalledPlugin(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateInstalledPluginRequest],
) (*connect.Response[integrationv1.UpdateInstalledPluginResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.UpdateInstalledPlugin(
		ctx, appActor(actor), msg.GetIdentifier(),
		app.UpdateInstalledPluginInput{
			Manifest:     optionalStructFromProto(msg.Manifest),
			Settings:     optionalStructFromProto(msg.Settings),
			CustomParams: optionalStructFromProto(msg.CustomParams),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	plugin, err := toProtoInstalledPlugin(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateInstalledPluginResponse{Plugin: plugin}), nil
}

// SetInstalledPluginEnabled merges settings.enabled for one plugin.
func (h *PluginHandler) SetInstalledPluginEnabled(
	ctx context.Context,
	req *connect.Request[integrationv1.SetInstalledPluginEnabledRequest],
) (*connect.Response[integrationv1.SetInstalledPluginEnabledResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.SetInstalledPluginEnabled(
		ctx, appActor(actor), msg.GetIdentifier(), msg.GetEnabled(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	plugin, err := toProtoInstalledPlugin(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SetInstalledPluginEnabledResponse{Plugin: plugin}), nil
}

// UninstallPlugin removes the caller's visible installed plugin row(s).
func (h *PluginHandler) UninstallPlugin(
	ctx context.Context,
	req *connect.Request[integrationv1.UninstallPluginRequest],
) (*connect.Response[integrationv1.UninstallPluginResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.UninstallPlugin(ctx, appActor(actor), req.Msg.GetIdentifier())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.UninstallPluginResponse{Deleted: deleted}), nil
}
