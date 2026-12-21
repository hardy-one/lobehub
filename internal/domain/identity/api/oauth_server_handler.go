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

// OauthServerHandler adapts OauthServerService ConnectRPCs to the app service.
type OauthServerHandler struct {
	service *app.OAuthServerService
}

var _ identityv1connect.OauthServerServiceHandler = (*OauthServerHandler)(nil)

// NewOauthServerHandler builds a handler over the PostgreSQL pool.
func NewOauthServerHandler(db *sql.DB, opts ...app.OAuthServerServiceOption) *OauthServerHandler {
	return NewOauthServerHandlerWithService(app.NewOAuthServerService(db, opts...))
}

// NewOauthServerHandlerWithService builds a handler over an existing service.
func NewOauthServerHandlerWithService(service *app.OAuthServerService) *OauthServerHandler {
	return &OauthServerHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *OauthServerHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewOauthServerServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *OauthServerHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *OauthServerHandler) ready() error {
	if h == nil || h.service == nil {
		return internalError()
	}
	return nil
}

// CreateAuthorizationCode creates one hashed authorization code.
func (h *OauthServerHandler) CreateAuthorizationCode(
	ctx context.Context,
	req *connect.Request[identityv1.CreateAuthorizationCodeRequest],
) (*connect.Response[identityv1.CreateAuthorizationCodeResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authRequiredProtoTimestamp(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	issue, err := h.service.CreateAuthorizationCode(ctx, oauthServerActorFromKernel(actor),
		app.CreateOAuthAuthorizationCodeInput{
			ClientID:  msg.GetClientId(),
			GrantID:   msg.GetGrantId(),
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthAuthorizationCode(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateAuthorizationCodeResponse{
		Code:   issue.Code,
		Record: rec,
	}), nil
}

// ConsumeAuthorizationCode consumes one one-time authorization code.
func (h *OauthServerHandler) ConsumeAuthorizationCode(
	ctx context.Context,
	req *connect.Request[identityv1.ConsumeAuthorizationCodeRequest],
) (*connect.Response[identityv1.ConsumeAuthorizationCodeResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.ConsumeAuthorizationCode(ctx, oauthServerActorFromKernel(actor),
		msg.GetCode(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthAuthorizationCode(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ConsumeAuthorizationCodeResponse{Record: mapped}), nil
}

// IssueAccessToken issues one hashed access token.
func (h *OauthServerHandler) IssueAccessToken(
	ctx context.Context,
	req *connect.Request[identityv1.IssueAccessTokenRequest],
) (*connect.Response[identityv1.IssueAccessTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authRequiredProtoTimestamp(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	issue, err := h.service.IssueAccessToken(ctx, oauthServerActorFromKernel(actor),
		app.IssueOAuthAccessTokenInput{
			ClientID:  msg.GetClientId(),
			GrantID:   msg.GetGrantId(),
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthAccessToken(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.IssueAccessTokenResponse{
		AccessToken: issue.Token,
		Record:      rec,
	}), nil
}

// ValidateAccessToken validates one access token in actor and client scope.
func (h *OauthServerHandler) ValidateAccessToken(
	ctx context.Context,
	req *connect.Request[identityv1.ValidateAccessTokenRequest],
) (*connect.Response[identityv1.ValidateAccessTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, active, err := h.service.ValidateAccessToken(ctx, oauthServerActorFromKernel(actor),
		msg.GetToken(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthAccessToken(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ValidateAccessTokenResponse{
		Active: active,
		Record: mapped,
	}), nil
}

// RevokeAccessToken revokes one access token in actor and client scope.
func (h *OauthServerHandler) RevokeAccessToken(
	ctx context.Context,
	req *connect.Request[identityv1.RevokeAccessTokenRequest],
) (*connect.Response[identityv1.RevokeAccessTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	revoked, err := h.service.RevokeAccessToken(ctx, oauthServerActorFromKernel(actor),
		msg.GetToken(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeAccessTokenResponse{Revoked: revoked}), nil
}

// IssueRefreshToken issues one hashed refresh token.
func (h *OauthServerHandler) IssueRefreshToken(
	ctx context.Context,
	req *connect.Request[identityv1.IssueRefreshTokenRequest],
) (*connect.Response[identityv1.IssueRefreshTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authRequiredProtoTimestamp(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	issue, err := h.service.IssueRefreshToken(ctx, oauthServerActorFromKernel(actor),
		app.IssueOAuthRefreshTokenInput{
			ClientID:  msg.GetClientId(),
			GrantID:   msg.GetGrantId(),
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthRefreshToken(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.IssueRefreshTokenResponse{
		RefreshToken: issue.Token,
		Record:       rec,
	}), nil
}

// ValidateRefreshToken validates one refresh token in actor and client scope.
func (h *OauthServerHandler) ValidateRefreshToken(
	ctx context.Context,
	req *connect.Request[identityv1.ValidateRefreshTokenRequest],
) (*connect.Response[identityv1.ValidateRefreshTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, active, err := h.service.ValidateRefreshToken(ctx, oauthServerActorFromKernel(actor),
		msg.GetToken(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthRefreshToken(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ValidateRefreshTokenResponse{
		Active: active,
		Record: mapped,
	}), nil
}

// RotateRefreshToken consumes one refresh token and returns its successor.
func (h *OauthServerHandler) RotateRefreshToken(
	ctx context.Context,
	req *connect.Request[identityv1.RotateRefreshTokenRequest],
) (*connect.Response[identityv1.RotateRefreshTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authProtoTimestampValue(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	rotation, err := h.service.RotateRefreshToken(ctx, oauthServerActorFromKernel(actor),
		msg.GetToken(), msg.GetClientId(), expiresAt)
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthRefreshToken(*rotation.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.RotateRefreshTokenResponse{
		RefreshToken: rotation.Token,
		Record:       rec,
	}), nil
}

// RevokeRefreshToken revokes one refresh token in actor and client scope.
func (h *OauthServerHandler) RevokeRefreshToken(
	ctx context.Context,
	req *connect.Request[identityv1.RevokeRefreshTokenRequest],
) (*connect.Response[identityv1.RevokeRefreshTokenResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	revoked, err := h.service.RevokeRefreshToken(ctx, oauthServerActorFromKernel(actor),
		msg.GetToken(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeRefreshTokenResponse{Revoked: revoked}), nil
}

// UpsertGrant creates or updates one grant in actor scope.
func (h *OauthServerHandler) UpsertGrant(
	ctx context.Context,
	req *connect.Request[identityv1.UpsertGrantRequest],
) (*connect.Response[identityv1.UpsertGrantResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authRequiredProtoTimestamp(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpsertGrant(ctx, oauthServerActorFromKernel(actor), app.UpsertOAuthGrantInput{
		ID:        msg.GetId(),
		ClientID:  msg.GetClientId(),
		Data:      fromProtoStruct(msg.GetData()),
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthGrant(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpsertGrantResponse{Record: mapped}), nil
}

// GetGrant returns one grant owned by the actor.
func (h *OauthServerHandler) GetGrant(
	ctx context.Context,
	req *connect.Request[identityv1.GetGrantRequest],
) (*connect.Response[identityv1.GetGrantResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetGrant(ctx, oauthServerActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthGrant(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetGrantResponse{Record: mapped}), nil
}

// ListGrants lists the actor's grants.
func (h *OauthServerHandler) ListGrants(
	ctx context.Context,
	req *connect.Request[identityv1.ListGrantsRequest],
) (*connect.Response[identityv1.ListGrantsResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListGrants(ctx, oauthServerActorFromKernel(actor), req.Msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.OauthGrant, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoOauthGrant(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListGrantsResponse{Items: items}), nil
}

// RevokeGrant deletes one grant and its dependent artifacts.
func (h *OauthServerHandler) RevokeGrant(
	ctx context.Context,
	req *connect.Request[identityv1.RevokeGrantRequest],
) (*connect.Response[identityv1.RevokeGrantResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	revoked, err := h.service.RevokeGrant(ctx, oauthServerActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeGrantResponse{Revoked: revoked}), nil
}

// GrantConsent creates or updates the actor's consent for a client.
func (h *OauthServerHandler) GrantConsent(
	ctx context.Context,
	req *connect.Request[identityv1.GrantConsentRequest],
) (*connect.Response[identityv1.GrantConsentResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	expiresAt, err := authProtoTimestampValue(msg.GetExpiresAt(), "expiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GrantConsent(ctx, oauthServerActorFromKernel(actor), app.GrantOAuthConsentInput{
		ClientID:  msg.GetClientId(),
		Scopes:    append([]string{}, msg.GetScopes()...),
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthConsent(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GrantConsentResponse{Record: mapped}), nil
}

// GetConsent returns the actor's consent for a client.
func (h *OauthServerHandler) GetConsent(
	ctx context.Context,
	req *connect.Request[identityv1.GetConsentRequest],
) (*connect.Response[identityv1.GetConsentResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetConsent(ctx, oauthServerActorFromKernel(actor), req.Msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthConsent(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetConsentResponse{Record: mapped}), nil
}

// ListConsents lists the actor's consents.
func (h *OauthServerHandler) ListConsents(
	ctx context.Context,
	req *connect.Request[identityv1.ListConsentsRequest],
) (*connect.Response[identityv1.ListConsentsResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListConsents(ctx, oauthServerActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.OauthConsent, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoOauthConsent(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListConsentsResponse{Items: items}), nil
}

// RevokeConsent deletes the actor's consent for a client.
func (h *OauthServerHandler) RevokeConsent(
	ctx context.Context,
	req *connect.Request[identityv1.RevokeConsentRequest],
) (*connect.Response[identityv1.RevokeConsentResponse], error) {
	actor, err := resolveDataActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ready(); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	revoked, err := h.service.RevokeConsent(ctx, oauthServerActorFromKernel(actor), req.Msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeConsentResponse{Revoked: revoked}), nil
}
