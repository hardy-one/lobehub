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

// ConnectorOAuthHandler adapts ConnectorOAuthService RPCs to the app-layer
// ConnectorLinkService.
type ConnectorOAuthHandler struct {
	service *app.ConnectorLinkService
}

var _ integrationv1connect.ConnectorOAuthServiceHandler = (*ConnectorOAuthHandler)(nil)

// NewConnectorOAuthHandler builds a handler over the PostgreSQL pool.
func NewConnectorOAuthHandler(db *sql.DB, opts ...HandlerOption) *ConnectorOAuthHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ConnectorLinkServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorLinkClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorLinkSecretCipher(cfg.cipher))
	}
	return &ConnectorOAuthHandler{service: app.NewConnectorLinkService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ConnectorOAuthHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewConnectorOAuthServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ConnectorOAuthHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// ListConnectorLinks lists every OAuth account of one visible connector.
func (h *ConnectorOAuthHandler) ListConnectorLinks(
	ctx context.Context,
	req *connect.Request[integrationv1.ListConnectorLinksRequest],
) (*connect.Response[integrationv1.ListConnectorLinksResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListConnectorLinks(
		ctx, appActor(actor), req.Msg.GetConnectorId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.ConnectorLink, 0, len(records))
	for _, rec := range records {
		link, err := toProtoConnectorLink(rec, h.service.IsLinkExpired(rec))
		if err != nil {
			return nil, internalError()
		}
		items = append(items, link)
	}
	return connect.NewResponse(&integrationv1.ListConnectorLinksResponse{Items: items}), nil
}

// GetConnectorLink returns one OAuth account of one visible connector.
func (h *ConnectorOAuthHandler) GetConnectorLink(
	ctx context.Context,
	req *connect.Request[integrationv1.GetConnectorLinkRequest],
) (*connect.Response[integrationv1.GetConnectorLinkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetConnectorLink(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetLinkId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoConnectorLink(rec, h.service.IsLinkExpired(rec))
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetConnectorLinkResponse{Link: link}), nil
}

// ApplyConnectorAuthorization stores one completed OAuth authorization.
func (h *ConnectorOAuthHandler) ApplyConnectorAuthorization(
	ctx context.Context,
	req *connect.Request[integrationv1.ApplyConnectorAuthorizationRequest],
) (*connect.Response[integrationv1.ApplyConnectorAuthorizationResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	target, err := connectorLinkTargetModeFromProto(msg.GetTarget())
	if err != nil {
		return nil, err
	}
	credentials, err := connectorOAuthCredentialsFromProto(msg.GetCredentials())
	if err != nil {
		return nil, err
	}
	result, err := h.service.ApplyConnectorAuthorization(
		ctx, appActor(actor), msg.GetConnectorId(),
		app.ConnectorAuthorizationInput{
			Target:            target,
			TargetLinkID:      msg.GetTargetLinkId(),
			ExternalAccountID: msg.ExternalAccountId,
			Profile:           structFromProto(msg.GetProfile()),
			Credentials:       credentials,
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoConnectorLink(result.Link, h.service.IsLinkExpired(result.Link))
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ApplyConnectorAuthorizationResponse{
		LinkId:  result.LinkID,
		Outcome: connectorLinkOutcomeRecordToProto(result.Outcome),
		Link:    link,
	}), nil
}

// UpdateConnectorLinkCredentials replaces one account's tokens.
func (h *ConnectorOAuthHandler) UpdateConnectorLinkCredentials(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorLinkCredentialsRequest],
) (*connect.Response[integrationv1.UpdateConnectorLinkCredentialsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	credentials, err := connectorOAuthCredentialsFromProto(msg.GetCredentials())
	if err != nil {
		return nil, err
	}
	status, err := connectorLinkStatusFromProto(msg.GetStatus(), false)
	if err != nil {
		return nil, err
	}
	var statusPtr *string
	if status != "" {
		statusPtr = &status
	}
	rec, err := h.service.UpdateConnectorLinkCredentials(
		ctx, appActor(actor), msg.GetConnectorId(), msg.GetLinkId(), credentials, statusPtr,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoConnectorLink(rec, h.service.IsLinkExpired(rec))
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorLinkCredentialsResponse{
		Link: link,
	}), nil
}

// UpdateConnectorLinkStatus updates one account's connection status.
func (h *ConnectorOAuthHandler) UpdateConnectorLinkStatus(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorLinkStatusRequest],
) (*connect.Response[integrationv1.UpdateConnectorLinkStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	status, err := connectorLinkStatusFromProto(req.Msg.GetStatus(), true)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateConnectorLinkStatus(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetLinkId(), status,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoConnectorLink(rec, h.service.IsLinkExpired(rec))
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorLinkStatusResponse{
		Link: link,
	}), nil
}

// RenameConnectorLink renames one OAuth account.
func (h *ConnectorOAuthHandler) RenameConnectorLink(
	ctx context.Context,
	req *connect.Request[integrationv1.RenameConnectorLinkRequest],
) (*connect.Response[integrationv1.RenameConnectorLinkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RenameConnectorLink(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetLinkId(), req.Msg.GetName(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	link, err := toProtoConnectorLink(rec, h.service.IsLinkExpired(rec))
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.RenameConnectorLinkResponse{Link: link}), nil
}

// RemoveConnectorLink removes one OAuth account.
func (h *ConnectorOAuthHandler) RemoveConnectorLink(
	ctx context.Context,
	req *connect.Request[integrationv1.RemoveConnectorLinkRequest],
) (*connect.Response[integrationv1.RemoveConnectorLinkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	remaining, err := h.service.RemoveConnectorLink(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetLinkId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.RemoveConnectorLinkResponse{
		Remaining: int32(remaining),
		Removed:   true,
	}), nil
}

// RevokeConnectorOAuth removes every OAuth account of one connector.
func (h *ConnectorOAuthHandler) RevokeConnectorOAuth(
	ctx context.Context,
	req *connect.Request[integrationv1.RevokeConnectorOAuthRequest],
) (*connect.Response[integrationv1.RevokeConnectorOAuthResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	removed, err := h.service.RevokeConnectorOAuth(
		ctx, appActor(actor), req.Msg.GetConnectorId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.RevokeConnectorOAuthResponse{
		RemovedCount: int32(removed),
	}), nil
}
