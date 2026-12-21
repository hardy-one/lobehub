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

// OauthAppHandler adapts the OauthAppService ConnectRPCs to the app service.
type OauthAppHandler struct {
	service *app.OAuthAppService
}

var _ identityv1connect.OauthAppServiceHandler = (*OauthAppHandler)(nil)

// NewOauthAppHandler builds a handler over the PostgreSQL pool.
func NewOauthAppHandler(db *sql.DB, opts ...app.OAuthAppServiceOption) *OauthAppHandler {
	return NewOauthAppHandlerWithService(app.NewOAuthAppService(db, opts...))
}

// NewOauthAppHandlerWithService builds a handler over an existing service.
func NewOauthAppHandlerWithService(service *app.OAuthAppService) *OauthAppHandler {
	return &OauthAppHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *OauthAppHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewOauthAppServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *OauthAppHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateOauthApp creates one OIDC client in caller scope.
func (h *OauthAppHandler) CreateOauthApp(
	ctx context.Context,
	req *connect.Request[identityv1.CreateOauthAppRequest],
) (*connect.Response[identityv1.CreateOauthAppResponse], error) {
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
	appType, err := oauthAppTypeFromProto(msg.GetType())
	if err != nil {
		return nil, err
	}
	result, err := h.service.CreateOauthApp(ctx, oauthAppActorFromKernel(actor), app.CreateOauthAppInput{
		Name:         msg.GetName(),
		Description:  copyStringPointer(msg.Description),
		LogoURI:      copyStringPointer(msg.LogoUri),
		RedirectURIs: append([]string{}, msg.GetRedirectUris()...),
		Scopes:       append([]string{}, msg.GetScopes()...),
		Type:         appType,
		IssueSecret:  copyBoolPointer(msg.IssueSecret),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthApp(*result.Client)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateOauthAppResponse{
		App:          mapped,
		ClientSecret: copyStringPointer(result.Secret),
	}), nil
}

// ListOauthApps lists visible clients without secrets.
func (h *OauthAppHandler) ListOauthApps(
	ctx context.Context,
	req *connect.Request[identityv1.ListOauthAppsRequest],
) (*connect.Response[identityv1.ListOauthAppsResponse], error) {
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
	records, err := h.service.ListOauthApps(ctx, oauthAppActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.OauthApp, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoOauthApp(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListOauthAppsResponse{Items: items}), nil
}

// GetOauthAppById returns one visible client.
func (h *OauthAppHandler) GetOauthAppById(
	ctx context.Context,
	req *connect.Request[identityv1.GetOauthAppByIdRequest],
) (*connect.Response[identityv1.GetOauthAppByIdResponse], error) {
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
	rec, err := h.service.GetOauthAppById(ctx, oauthAppActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthApp(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetOauthAppByIdResponse{App: mapped}), nil
}

// UpdateOauthApp applies a partial update to one visible client.
func (h *OauthAppHandler) UpdateOauthApp(
	ctx context.Context,
	req *connect.Request[identityv1.UpdateOauthAppRequest],
) (*connect.Response[identityv1.UpdateOauthAppResponse], error) {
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
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	rec, err := h.service.UpdateOauthApp(ctx, oauthAppActorFromKernel(actor), req.Msg.GetId(),
		app.UpdateOauthAppInput{
			Name:         copyStringPointer(value.Name),
			Description:  oauthAppStringPatchFromProto(value.Description),
			LogoURI:      oauthAppStringPatchFromProto(value.LogoUri),
			RedirectURIs: oauthAppRedirectURIsPatchFromProto(value.RedirectUris),
			Scopes:       oauthAppScopesPatchFromProto(value.Scopes),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthApp(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateOauthAppResponse{App: mapped}), nil
}

// SetOauthAppEnabled enables or disables one visible client.
func (h *OauthAppHandler) SetOauthAppEnabled(
	ctx context.Context,
	req *connect.Request[identityv1.SetOauthAppEnabledRequest],
) (*connect.Response[identityv1.SetOauthAppEnabledResponse], error) {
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
	rec, err := h.service.SetOauthAppEnabled(ctx, oauthAppActorFromKernel(actor),
		req.Msg.GetId(), req.Msg.GetEnabled())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthApp(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.SetOauthAppEnabledResponse{App: mapped}), nil
}

// RotateOauthAppSecret returns one new plaintext secret.
func (h *OauthAppHandler) RotateOauthAppSecret(
	ctx context.Context,
	req *connect.Request[identityv1.RotateOauthAppSecretRequest],
) (*connect.Response[identityv1.RotateOauthAppSecretResponse], error) {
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
	secret, err := h.service.RotateOauthAppSecret(ctx, oauthAppActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RotateOauthAppSecretResponse{ClientSecret: secret}), nil
}

// DeleteOauthApp deletes one visible client.
func (h *OauthAppHandler) DeleteOauthApp(
	ctx context.Context,
	req *connect.Request[identityv1.DeleteOauthAppRequest],
) (*connect.Response[identityv1.DeleteOauthAppResponse], error) {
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
	deleted, err := h.service.DeleteOauthApp(ctx, oauthAppActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteOauthAppResponse{Deleted: deleted}), nil
}
