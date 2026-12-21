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

// MessengerInstallationHandler adapts MessengerInstallationService RPCs.
type MessengerInstallationHandler struct {
	service *app.MessengerInstallationService
}

var _ integrationv1connect.MessengerInstallationServiceHandler = (*MessengerInstallationHandler)(nil)

// NewMessengerInstallationHandler builds a handler over the PostgreSQL pool.
func NewMessengerInstallationHandler(
	db *sql.DB,
	opts ...HandlerOption,
) *MessengerInstallationHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.MessengerInstallationServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithMessengerInstallationClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithMessengerInstallationSecretCipher(cfg.cipher))
	}
	return &MessengerInstallationHandler{
		service: app.NewMessengerInstallationService(db, serviceOpts...),
	}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *MessengerInstallationHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return integrationv1connect.NewMessengerInstallationServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *MessengerInstallationHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// UpsertInstallation inserts or refreshes one installation.
func (h *MessengerInstallationHandler) UpsertInstallation(
	ctx context.Context,
	req *connect.Request[integrationv1.UpsertInstallationRequest],
) (*connect.Response[integrationv1.UpsertInstallationResponse], error) {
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
	tokenExpiresAt, err := timestampFromProto(msg.TokenExpiresAt, "tokenExpiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpsertInstallation(
		ctx,
		appActor(actor),
		app.UpsertMessengerInstallationInput{
			Platform:                  msg.GetPlatform(),
			TenantID:                  msg.GetTenantId(),
			ApplicationID:             msg.GetApplicationId(),
			AccountID:                 msg.AccountId,
			Credentials:               msg.Credentials.AsMap(),
			Metadata:                  structFromProto(msg.Metadata),
			TokenExpiresAt:            tokenExpiresAt,
			InstalledByPlatformUserID: msg.InstalledByPlatformUserId,
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	installation, err := toProtoMessengerInstallation(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpsertInstallationResponse{
		Installation: installation,
	}), nil
}

// GetInstallation returns one caller-owned installation.
func (h *MessengerInstallationHandler) GetInstallation(
	ctx context.Context,
	req *connect.Request[integrationv1.GetInstallationRequest],
) (*connect.Response[integrationv1.GetInstallationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetInstallation(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	installation, err := toProtoMessengerInstallation(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetInstallationResponse{
		Installation: installation,
	}), nil
}

// ListInstallations returns the caller's active installations.
func (h *MessengerInstallationHandler) ListInstallations(
	ctx context.Context,
	req *connect.Request[integrationv1.ListInstallationsRequest],
) (*connect.Response[integrationv1.ListInstallationsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListInstallations(ctx, appActor(actor), req.Msg.Platform)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.MessengerInstallation, 0, len(records))
	for _, rec := range records {
		installation, err := toProtoMessengerInstallation(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, installation)
	}
	return connect.NewResponse(&integrationv1.ListInstallationsResponse{Items: items}), nil
}

// RevokeInstallation revokes one caller-owned installation.
func (h *MessengerInstallationHandler) RevokeInstallation(
	ctx context.Context,
	req *connect.Request[integrationv1.RevokeInstallationRequest],
) (*connect.Response[integrationv1.RevokeInstallationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RevokeInstallation(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	installation, err := toProtoMessengerInstallation(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RevokeInstallationResponse{
		Installation: installation,
	}), nil
}

// RotateInstallationCredentials replaces encrypted credentials and expiry.
func (h *MessengerInstallationHandler) RotateInstallationCredentials(
	ctx context.Context,
	req *connect.Request[integrationv1.RotateInstallationCredentialsRequest],
) (*connect.Response[integrationv1.RotateInstallationCredentialsResponse], error) {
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
	tokenExpiresAt, err := timestampFromProto(msg.TokenExpiresAt, "tokenExpiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.RotateInstallationCredentials(
		ctx, appActor(actor), msg.GetId(), msg.Credentials.AsMap(), tokenExpiresAt,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	installation, err := toProtoMessengerInstallation(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RotateInstallationCredentialsResponse{
		Installation: installation,
	}), nil
}

// MessengerAccountLinkHandler adapts MessengerAccountLinkService RPCs.
type MessengerAccountLinkHandler struct {
	service *app.MessengerAccountLinkService
}

var _ integrationv1connect.MessengerAccountLinkServiceHandler = (*MessengerAccountLinkHandler)(nil)

// NewMessengerAccountLinkHandler builds a handler over the PostgreSQL pool.
func NewMessengerAccountLinkHandler(
	db *sql.DB,
	opts ...HandlerOption,
) *MessengerAccountLinkHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.MessengerAccountLinkServiceOption, 0, 3)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithMessengerAccountLinkClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithMessengerAccountLinkSecretCipher(cfg.cipher))
	}
	if cfg.linkTokens != nil {
		serviceOpts = append(serviceOpts, app.WithMessengerLinkTokenStore(cfg.linkTokens))
	}
	return &MessengerAccountLinkHandler{
		service: app.NewMessengerAccountLinkService(db, serviceOpts...),
	}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *MessengerAccountLinkHandler) Handler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return integrationv1connect.NewMessengerAccountLinkServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *MessengerAccountLinkHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// UpsertMessengerLink creates or refreshes the caller's messenger link.
func (h *MessengerAccountLinkHandler) UpsertMessengerLink(
	ctx context.Context,
	req *connect.Request[integrationv1.UpsertMessengerLinkRequest],
) (*connect.Response[integrationv1.UpsertMessengerLinkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	tenantID := ""
	if msg.TenantId != nil {
		tenantID = *msg.TenantId
	}
	rec, err := h.service.UpsertMessengerLink(
		ctx,
		appActor(actor),
		app.UpsertMessengerLinkInput{
			Platform:         msg.GetPlatform(),
			TenantID:         tenantID,
			PlatformUserID:   msg.GetPlatformUserId(),
			PlatformUsername: msg.PlatformUsername,
			ApplicationID:    optionalApplicationIDFromProto(msg.ApplicationId),
			Credentials:      structFromProto(msg.Credentials),
			ActiveAgentID:    optionalStringFromProto(msg.ActiveAgentId),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoMessengerAccountLink(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpsertMessengerLinkResponse{Link: link}), nil
}

// GetMessengerLink returns the caller's link for a platform/tenant.
func (h *MessengerAccountLinkHandler) GetMessengerLink(
	ctx context.Context,
	req *connect.Request[integrationv1.GetMessengerLinkRequest],
) (*connect.Response[integrationv1.GetMessengerLinkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetMessengerLink(
		ctx, appActor(actor), req.Msg.GetPlatform(), req.Msg.TenantId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoMessengerAccountLink(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetMessengerLinkResponse{Link: link}), nil
}

// ListMessengerLinks lists all links owned by the caller.
func (h *MessengerAccountLinkHandler) ListMessengerLinks(
	ctx context.Context,
	req *connect.Request[integrationv1.ListMessengerLinksRequest],
) (*connect.Response[integrationv1.ListMessengerLinksResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListMessengerLinks(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.MessengerAccountLink, 0, len(records))
	for _, rec := range records {
		link, err := toProtoMessengerAccountLink(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, link)
	}
	return connect.NewResponse(&integrationv1.ListMessengerLinksResponse{Items: items}), nil
}

// SetMessengerLinkActiveAgent switches or clears the active routing agent.
func (h *MessengerAccountLinkHandler) SetMessengerLinkActiveAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.SetMessengerLinkActiveAgentRequest],
) (*connect.Response[integrationv1.SetMessengerLinkActiveAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.SetMessengerLinkActiveAgent(
		ctx,
		appActor(actor),
		msg.GetPlatform(),
		msg.TenantId,
		optionalStringFromProto(msg.ActiveAgentId),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoMessengerAccountLink(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SetMessengerLinkActiveAgentResponse{
		Link: link,
	}), nil
}

// UnlinkMessenger deletes the caller's links for a platform/tenant.
func (h *MessengerAccountLinkHandler) UnlinkMessenger(
	ctx context.Context,
	req *connect.Request[integrationv1.UnlinkMessengerRequest],
) (*connect.Response[integrationv1.UnlinkMessengerResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.UnlinkMessenger(
		ctx, appActor(actor), req.Msg.GetPlatform(), req.Msg.TenantId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.UnlinkMessengerResponse{
		DeletedCount: int32(deleted),
	}), nil
}
