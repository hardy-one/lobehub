package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

// PushTokenHandler adapts the PushTokenService ConnectRPCs to the app layer.
type PushTokenHandler struct {
	service *app.PushTokenService
}

var _ identityv1connect.PushTokenServiceHandler = (*PushTokenHandler)(nil)

// NewPushTokenHandler builds a handler over the PostgreSQL pool.
func NewPushTokenHandler(
	db *sql.DB,
	opts ...app.PushTokenServiceOption,
) *PushTokenHandler {
	return NewPushTokenHandlerWithService(app.NewPushTokenService(db, opts...))
}

// NewPushTokenHandlerWithService builds a handler over an existing service.
func NewPushTokenHandlerWithService(service *app.PushTokenService) *PushTokenHandler {
	return &PushTokenHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *PushTokenHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewPushTokenServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *PushTokenHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// RegisterPushToken registers or refreshes one caller device token.
func (h *PushTokenHandler) RegisterPushToken(
	ctx context.Context,
	req *connect.Request[identityv1.RegisterPushTokenRequest],
) (*connect.Response[identityv1.RegisterPushTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.RegisterPushToken(ctx, pushTokenActorFromKernel(actor),
		app.RegisterPushTokenInput{
			DeviceID:                     msg.GetDeviceId(),
			ExpoToken:                    msg.GetExpoToken(),
			Platform:                     msg.GetPlatform(),
			App:                          copyStringPointer(msg.App),
			AppVersion:                   copyStringPointer(msg.AppVersion),
			Locale:                       copyStringPointer(msg.Locale),
			APNSEnvironment:              copyStringPointer(msg.ApnsEnvironment),
			LiveActivityPushToStartToken: copyStringPointer(msg.LiveActivityPushToStartToken),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoPushToken(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.RegisterPushTokenResponse{Token: mapped}), nil
}

// UnregisterPushToken removes one caller device registration.
func (h *PushTokenHandler) UnregisterPushToken(
	ctx context.Context,
	req *connect.Request[identityv1.UnregisterPushTokenRequest],
) (*connect.Response[identityv1.UnregisterPushTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.UnregisterPushToken(
		ctx, pushTokenActorFromKernel(actor), req.Msg.GetDeviceId(),
		copyStringPointer(req.Msg.ExpoToken)); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.UnregisterPushTokenResponse{Success: true}), nil
}
