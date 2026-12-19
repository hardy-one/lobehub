package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ApiKeyHandler adapts the identity ApiKeyService RPCs to the app-layer
// APIKeyService. Actor and scope come exclusively from the verified
// kernel.ActorContext injected by edge authn; request messages never carry a
// caller user id or workspace id.
type ApiKeyHandler struct {
	service *app.APIKeyService
}

var _ identityv1connect.ApiKeyServiceHandler = (*ApiKeyHandler)(nil)

// NewApiKeyHandler builds a handler over the PostgreSQL pool.
func NewApiKeyHandler(db *sql.DB) *ApiKeyHandler {
	return &ApiKeyHandler{service: app.NewAPIKeyService(db)}
}

// NewApiKeyHandlerWithService builds a handler over an existing app service
// (used by tests and future wiring options).
func NewApiKeyHandlerWithService(service *app.APIKeyService) *ApiKeyHandler {
	return &ApiKeyHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ApiKeyHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewApiKeyServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ApiKeyHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *ApiKeyHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

// CreateApiKey issues a key and returns the plaintext once.
func (h *ApiKeyHandler) CreateApiKey(ctx context.Context, req *connect.Request[identityv1.CreateApiKeyRequest]) (*connect.Response[identityv1.CreateApiKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetName() == "" {
		return nil, invalidArgument("name is required")
	}
	expiresAt, err := protoTimestampValue(msg.GetExpiresAt())
	if err != nil {
		return nil, err
	}
	created, err := h.service.CreateAPIKey(ctx, apiKeyActorFromKernel(actor), app.CreateAPIKeyInput{
		Name:      msg.GetName(),
		ExpiresAt: expiresAt,
		Scopes:    append([]string(nil), msg.GetScopes()...),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	apiKey, err := toProtoAPIKey(created.APIKeyRecord, actor.UserID())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateApiKeyResponse{
		ApiKey: apiKey,
		Key:    created.Key,
	}), nil
}

// CreateAgentInboxKey mints an inbox-only key for a hosted External Agent.
func (h *ApiKeyHandler) CreateAgentInboxKey(ctx context.Context, req *connect.Request[identityv1.CreateAgentInboxKeyRequest]) (*connect.Response[identityv1.CreateAgentInboxKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetAgentId() == "" {
		return nil, invalidArgument("agentId is required")
	}
	var expiresInDays *int32
	if msg.ExpiresInDays != nil {
		copied := *msg.ExpiresInDays
		expiresInDays = &copied
	}
	result, err := h.service.CreateAgentInboxKey(ctx, apiKeyActorFromKernel(actor), msg.GetAgentId(), expiresInDays)
	if err != nil {
		return nil, mapAppError(err)
	}
	var expiresAt *timestamppb.Timestamp
	if result.ExpiresAt != nil {
		expiresAt, err = toProtoTimestampOrErr(*result.ExpiresAt, "expires_at")
		if err != nil {
			return nil, internalError()
		}
	}
	return connect.NewResponse(&identityv1.CreateAgentInboxKeyResponse{
		Id:        result.ID,
		Name:      result.Name,
		Key:       result.Key,
		ExpiresAt: expiresAt,
	}), nil
}

// GetApiKeys lists visible metadata rows.
func (h *ApiKeyHandler) GetApiKeys(ctx context.Context, req *connect.Request[identityv1.GetApiKeysRequest]) (*connect.Response[identityv1.GetApiKeysResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListAPIKeys(ctx, apiKeyActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.ApiKey, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoAPIKey(rec, actor.UserID())
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.GetApiKeysResponse{Items: items}), nil
}

// GetApiKey looks up a visible key by plaintext value.
func (h *ApiKeyHandler) GetApiKey(ctx context.Context, req *connect.Request[identityv1.GetApiKeyRequest]) (*connect.Response[identityv1.GetApiKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetKey() == "" {
		return nil, invalidArgument("key is required")
	}
	rec, err := h.service.GetAPIKeyByKey(ctx, apiKeyActorFromKernel(actor), req.Msg.GetKey())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoAPIKey(*rec, actor.UserID())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetApiKeyResponse{ApiKey: mapped}), nil
}

// GetApiKeyById returns one visible key by id.
func (h *ApiKeyHandler) GetApiKeyById(ctx context.Context, req *connect.Request[identityv1.GetApiKeyByIdRequest]) (*connect.Response[identityv1.GetApiKeyByIdResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.service.GetAPIKeyByID(ctx, apiKeyActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoAPIKey(*rec, actor.UserID())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetApiKeyByIdResponse{ApiKey: mapped}), nil
}

// UpdateApiKey applies a creator-only partial update.
func (h *ApiKeyHandler) UpdateApiKey(ctx context.Context, req *connect.Request[identityv1.UpdateApiKeyRequest]) (*connect.Response[identityv1.UpdateApiKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	input, err := updateAPIKeyInputFromProto(req.Msg.GetValue())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateAPIKey(ctx, apiKeyActorFromKernel(actor), req.Msg.GetId(), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoAPIKey(*rec, actor.UserID())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateApiKeyResponse{ApiKey: mapped}), nil
}

// DeleteApiKey permanently removes one visible key.
func (h *ApiKeyHandler) DeleteApiKey(ctx context.Context, req *connect.Request[identityv1.DeleteApiKeyRequest]) (*connect.Response[identityv1.DeleteApiKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetId() == "" {
		return nil, invalidArgument("id is required")
	}
	deleted, err := h.service.DeleteAPIKey(ctx, apiKeyActorFromKernel(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteApiKeyResponse{Deleted: deleted}), nil
}

// DeleteAllApiKeys removes every key owned by the caller in caller scope.
func (h *ApiKeyHandler) DeleteAllApiKeys(ctx context.Context, req *connect.Request[identityv1.DeleteAllApiKeysRequest]) (*connect.Response[identityv1.DeleteAllApiKeysResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.service.DeleteAllAPIKeys(ctx, apiKeyActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*identityv1.DeletedApiKey, 0, len(items))
	for _, item := range items {
		out = append(out, toProtoDeletedAPIKey(item))
	}
	return connect.NewResponse(&identityv1.DeleteAllApiKeysResponse{Items: out}), nil
}

// ValidateApiKey reports whether key is visible, enabled and not expired.
func (h *ApiKeyHandler) ValidateApiKey(ctx context.Context, req *connect.Request[identityv1.ValidateApiKeyRequest]) (*connect.Response[identityv1.ValidateApiKeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if req.Msg.GetKey() == "" {
		return nil, invalidArgument("key is required")
	}
	valid, err := h.service.ValidateAPIKey(ctx, apiKeyActorFromKernel(actor), req.Msg.GetKey())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.ValidateApiKeyResponse{Valid: valid}), nil
}
