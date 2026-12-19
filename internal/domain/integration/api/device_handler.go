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

// DeviceHandler adapts the integration DeviceService RPCs to the app-layer
// DeviceService. Actor and workspace scope come exclusively from the
// kernel.ActorContext injected by the edge authn layer; request messages never
// carry a caller identity.
type DeviceHandler struct {
	service *app.DeviceService
}

var _ integrationv1connect.DeviceServiceHandler = (*DeviceHandler)(nil)

// NewDeviceHandler builds a handler over the PostgreSQL pool.
func NewDeviceHandler(db *sql.DB, opts ...HandlerOption) *DeviceHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.DeviceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithDeviceClock(cfg.clock))
	}
	return &DeviceHandler{service: app.NewDeviceService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *DeviceHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewDeviceServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *DeviceHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// RegisterDevice creates or refreshes one personal device.
func (h *DeviceHandler) RegisterDevice(
	ctx context.Context,
	req *connect.Request[integrationv1.RegisterDeviceRequest],
) (*connect.Response[integrationv1.RegisterDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input, err := deviceRegistrationFromProto(
		msg.GetDeviceId(),
		msg.GetIdentitySource(),
		msg.Hostname,
		msg.Platform,
		msg.Architecture,
		msg.Metadata,
	)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.RegisterDevice(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	device, err := toProtoDevice(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RegisterDeviceResponse{Device: device}), nil
}

// RegisterWorkspaceDevice enrolls or refreshes one workspace device.
func (h *DeviceHandler) RegisterWorkspaceDevice(
	ctx context.Context,
	req *connect.Request[integrationv1.RegisterWorkspaceDeviceRequest],
) (*connect.Response[integrationv1.RegisterWorkspaceDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input, err := deviceRegistrationFromProto(
		msg.GetDeviceId(),
		msg.GetIdentitySource(),
		msg.Hostname,
		msg.Platform,
		msg.Architecture,
		msg.Metadata,
	)
	if err != nil {
		return nil, err
	}
	input.SharedFromDeviceID = msg.SharedFromDeviceId
	visibility, err := deviceVisibilityFromProto(msg.GetVisibility(), false)
	if err != nil {
		return nil, err
	}
	if visibility != "" {
		input.Visibility = &visibility
	}
	rec, err := h.service.RegisterWorkspaceDevice(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	device, err := toProtoDevice(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RegisterWorkspaceDeviceResponse{Device: device}), nil
}

// ListDevices lists personal or workspace-visible devices.
func (h *DeviceHandler) ListDevices(
	ctx context.Context,
	req *connect.Request[integrationv1.ListDevicesRequest],
) (*connect.Response[integrationv1.ListDevicesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	scope, err := deviceScopeFromProto(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListDevices(ctx, appActor(actor), scope)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.Device, 0, len(records))
	for _, rec := range records {
		device, err := toProtoDevice(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, device)
	}
	return connect.NewResponse(&integrationv1.ListDevicesResponse{Items: items}), nil
}

// GetDevice returns one device in the selected scope.
func (h *DeviceHandler) GetDevice(
	ctx context.Context,
	req *connect.Request[integrationv1.GetDeviceRequest],
) (*connect.Response[integrationv1.GetDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	scope, err := deviceScopeFromProto(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetDevice(ctx, appActor(actor), req.Msg.GetDeviceId(), scope)
	if err != nil {
		return nil, mapAppError(err)
	}
	device, err := toProtoDevice(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetDeviceResponse{Device: device}), nil
}

// UpdateDevice patches user-owned device fields.
func (h *DeviceHandler) UpdateDevice(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateDeviceRequest],
) (*connect.Response[integrationv1.UpdateDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	scope, err := deviceScopeFromProto(msg.GetScope())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateDevice(ctx, appActor(actor), msg.GetDeviceId(), scope, store.DeviceUpdate{
		FriendlyName: optionalStringFromProto(msg.FriendlyName),
		DefaultCWD:   optionalStringFromProto(msg.DefaultCwd),
		WorkingDirs:  optionalValueFromProto(msg.WorkingDirs),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	device, err := toProtoDevice(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateDeviceResponse{Device: device}), nil
}

// DeleteDevice hard-deletes one device in the selected scope.
func (h *DeviceHandler) DeleteDevice(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteDeviceRequest],
) (*connect.Response[integrationv1.DeleteDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	scope, err := deviceScopeFromProto(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteDevice(ctx, appActor(actor), req.Msg.GetDeviceId(), scope); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteDeviceResponse{
		Deleted:  true,
		DeviceId: req.Msg.GetDeviceId(),
	}), nil
}

// SetWorkspaceDeviceVisibility changes one workspace device's visibility.
func (h *DeviceHandler) SetWorkspaceDeviceVisibility(
	ctx context.Context,
	req *connect.Request[integrationv1.SetWorkspaceDeviceVisibilityRequest],
) (*connect.Response[integrationv1.SetWorkspaceDeviceVisibilityResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	visibility, err := deviceVisibilityFromProto(req.Msg.GetVisibility(), true)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.SetWorkspaceDeviceVisibility(
		ctx, appActor(actor), req.Msg.GetDeviceId(), visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	device, err := toProtoDevice(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SetWorkspaceDeviceVisibilityResponse{
		Device: device,
	}), nil
}

// CheckDeviceExecAccess verifies whether the caller may execute on a device.
func (h *DeviceHandler) CheckDeviceExecAccess(
	ctx context.Context,
	req *connect.Request[integrationv1.CheckDeviceExecAccessRequest],
) (*connect.Response[integrationv1.CheckDeviceExecAccessResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	access, err := h.service.CheckDeviceExecAccess(ctx, appActor(actor), req.Msg.GetDeviceId())
	if err != nil {
		return nil, mapAppError(err)
	}
	expiresAt, err := toProtoOptionalTimestamp(access.ExpiresAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CheckDeviceExecAccessResponse{
		Allowed:   access.Allowed,
		IsManager: access.IsManager,
		GrantId:   access.GrantID,
		ExpiresAt: expiresAt,
	}), nil
}

// GrantDeviceExec grants or replaces a member's exec grant.
func (h *DeviceHandler) GrantDeviceExec(
	ctx context.Context,
	req *connect.Request[integrationv1.GrantDeviceExecRequest],
) (*connect.Response[integrationv1.GrantDeviceExecResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := timestampFromProto(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GrantDeviceExec(ctx, appActor(actor), store.GrantDeviceExecInput{
		DeviceID:  msg.GetDeviceId(),
		GranteeID: msg.GetGranteeId(),
		Note:      msg.Note,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	grant, err := toProtoDeviceExecGrant(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GrantDeviceExecResponse{Grant: grant}), nil
}

// RevokeDeviceExec revokes a member's active exec grant.
func (h *DeviceHandler) RevokeDeviceExec(
	ctx context.Context,
	req *connect.Request[integrationv1.RevokeDeviceExecRequest],
) (*connect.Response[integrationv1.RevokeDeviceExecResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	revoked, err := h.service.RevokeDeviceExec(
		ctx, appActor(actor), req.Msg.GetDeviceId(), req.Msg.GetGranteeId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.RevokeDeviceExecResponse{Revoked: revoked}), nil
}

// ListDeviceExecGrants lists active grants on one device.
func (h *DeviceHandler) ListDeviceExecGrants(
	ctx context.Context,
	req *connect.Request[integrationv1.ListDeviceExecGrantsRequest],
) (*connect.Response[integrationv1.ListDeviceExecGrantsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListDeviceExecGrants(ctx, appActor(actor), req.Msg.GetDeviceId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.DeviceExecGrant, 0, len(records))
	for _, rec := range records {
		grant, err := toProtoDeviceExecGrant(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, grant)
	}
	return connect.NewResponse(&integrationv1.ListDeviceExecGrantsResponse{Items: items}), nil
}

// ListManagedDeviceExecGrants lists active grants on editable devices.
func (h *DeviceHandler) ListManagedDeviceExecGrants(
	ctx context.Context,
	req *connect.Request[integrationv1.ListManagedDeviceExecGrantsRequest],
) (*connect.Response[integrationv1.ListManagedDeviceExecGrantsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListManagedDeviceExecGrants(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.ManagedDeviceExecGrant, 0, len(records))
	for _, rec := range records {
		item, err := toProtoManagedExecGrant(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&integrationv1.ListManagedDeviceExecGrantsResponse{Items: items}), nil
}
