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

// OauthHandoffHandler adapts the public OAuth handoff ConnectRPCs.
type OauthHandoffHandler struct {
	service *app.OAuthHandoffService
}

var _ identityv1connect.OauthHandoffServiceHandler = (*OauthHandoffHandler)(nil)

// NewOauthHandoffHandler builds a handler over the PostgreSQL pool.
func NewOauthHandoffHandler(
	db *sql.DB,
	opts ...app.OAuthHandoffServiceOption,
) *OauthHandoffHandler {
	return NewOauthHandoffHandlerWithService(app.NewOAuthHandoffService(db, opts...))
}

// NewOauthHandoffHandlerWithService builds a handler over an existing service.
func NewOauthHandoffHandlerWithService(service *app.OAuthHandoffService) *OauthHandoffHandler {
	return &OauthHandoffHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *OauthHandoffHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewOauthHandoffServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *OauthHandoffHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateOauthHandoff stores one one-time handoff without echoing its payload.
func (h *OauthHandoffHandler) CreateOauthHandoff(
	ctx context.Context,
	req *connect.Request[identityv1.CreateOauthHandoffRequest],
) (*connect.Response[identityv1.CreateOauthHandoffResponse], error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	result, err := h.service.Create(ctx, msg.GetId(), msg.GetClient(), fromProtoStruct(msg.Payload))
	if err != nil {
		return nil, mapAppError(err)
	}
	createdAt, err := toProtoTimestamp(result.Record.CreatedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateOauthHandoffResponse{
		Id:        result.Record.ID,
		Client:    result.Record.Client,
		Created:   result.Created,
		CreatedAt: createdAt,
	}), nil
}

// FetchAndConsumeOauthHandoff atomically consumes one unexpired handoff.
func (h *OauthHandoffHandler) FetchAndConsumeOauthHandoff(
	ctx context.Context,
	req *connect.Request[identityv1.FetchAndConsumeOauthHandoffRequest],
) (*connect.Response[identityv1.FetchAndConsumeOauthHandoffResponse], error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.FetchAndConsume(ctx, req.Msg.GetId(), req.Msg.GetClient())
	if err != nil {
		return nil, mapAppError(err)
	}
	payload, err := toProtoStruct(rec.Payload)
	if err != nil {
		return nil, internalError()
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.FetchAndConsumeOauthHandoffResponse{
		Id:        rec.ID,
		Client:    rec.Client,
		Payload:   payload,
		CreatedAt: createdAt,
	}), nil
}

// OauthHandoffExists reports whether an unexpired handoff is present.
func (h *OauthHandoffHandler) OauthHandoffExists(
	ctx context.Context,
	req *connect.Request[identityv1.OauthHandoffExistsRequest],
) (*connect.Response[identityv1.OauthHandoffExistsResponse], error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	exists, err := h.service.Exists(ctx, req.Msg.GetId(), req.Msg.GetClient())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.OauthHandoffExistsResponse{Exists: exists}), nil
}

// CleanupExpiredOauthHandoffs deletes handoffs older than the TTL.
func (h *OauthHandoffHandler) CleanupExpiredOauthHandoffs(
	ctx context.Context,
	req *connect.Request[identityv1.CleanupExpiredOauthHandoffsRequest],
) (*connect.Response[identityv1.CleanupExpiredOauthHandoffsResponse], error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.CleanupExpired(ctx)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.CleanupExpiredOauthHandoffsResponse{Deleted: deleted}), nil
}
