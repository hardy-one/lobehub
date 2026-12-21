package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
)

// ShareHandler adapts AgentShareService RPCs to app.ShareService.
type ShareHandler struct {
	service *app.ShareService
}

var _ agentv1connect.AgentShareServiceHandler = (*ShareHandler)(nil)

// NewShareHandler builds a share handler over the PostgreSQL pool.
func NewShareHandler(db *sql.DB, opts ...HandlerOption) *ShareHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ResourceServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithResourceClock(cfg.clock))
	}
	return &ShareHandler{service: app.NewShareService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler.
func (h *ShareHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentShareServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ShareHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateAgentShare creates one share per agent idempotently.
func (h *ShareHandler) CreateAgentShare(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentShareRequest],
) (*connect.Response[agentv1.CreateAgentShareResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	visibility := ""
	if msg.Visibility != nil {
		visibility = *msg.Visibility
	}
	rec, created, err := h.service.CreateShare(ctx, appActor(actor), msg.GetAgentId(), visibility)
	if err != nil {
		return nil, mapAppError(err)
	}
	share, err := toProtoAgentShare(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentShareResponse{
		Share:   share,
		Created: created,
	}), nil
}

// GetAgentShare returns one scoped share by share id or agent id.
func (h *ShareHandler) GetAgentShare(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentShareRequest],
) (*connect.Response[agentv1.GetAgentShareResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetShare(ctx, appActor(actor), req.Msg.ShareId, req.Msg.AgentId)
	if err != nil {
		return nil, mapAppError(err)
	}
	share, err := toProtoAgentShare(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentShareResponse{Share: share}), nil
}

// UpdateAgentShare patches visibility and/or top-level share config.
func (h *ShareHandler) UpdateAgentShare(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentShareRequest],
) (*connect.Response[agentv1.UpdateAgentShareResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := app.UpdateShareInput{
		Visibility:     msg.Visibility,
		HasConfigPatch: msg.ShareConfigPatch != nil,
	}
	if msg.ShareConfigPatch != nil {
		input.ConfigPatch = structToMap(msg.ShareConfigPatch)
	}
	rec, err := h.service.UpdateShare(
		ctx, appActor(actor), msg.ShareId, msg.AgentId, input)
	if err != nil {
		return nil, mapAppError(err)
	}
	share, err := toProtoAgentShare(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentShareResponse{Share: share}), nil
}

// UpdateAgentShareSlug sets or clears the custom share slug.
func (h *ShareHandler) UpdateAgentShareSlug(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentShareSlugRequest],
) (*connect.Response[agentv1.UpdateAgentShareSlugResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.UpdateShareSlug(
		ctx, appActor(actor), msg.ShareId, msg.AgentId,
		optionalStringFromResourceNullable(msg.Slug))
	if err != nil {
		return nil, mapAppError(err)
	}
	share, err := toProtoAgentShare(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentShareSlugResponse{Share: share}), nil
}

// DeleteAgentShare hard-deletes one scoped share.
func (h *ShareHandler) DeleteAgentShare(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentShareRequest],
) (*connect.Response[agentv1.DeleteAgentShareResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	shareID, deleted, err := h.service.DeleteShare(
		ctx, appActor(actor), req.Msg.ShareId, req.Msg.AgentId)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteAgentShareResponse{
		Deleted: deleted,
		ShareId: shareID,
	}), nil
}

// GrantAgentShare admits user ids directly to one scoped share.
func (h *ShareHandler) GrantAgentShare(
	ctx context.Context,
	req *connect.Request[agentv1.GrantAgentShareRequest],
) (*connect.Response[agentv1.GrantAgentShareResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	shareID, granted, err := h.service.GrantShare(
		ctx, appActor(actor), msg.ShareId, msg.AgentId, msg.GetUserIds())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.GrantAgentShareResponse{
		Granted: granted,
		ShareId: shareID,
	}), nil
}

// ListAgentShareGrants lists grants of one scoped share.
func (h *ShareHandler) ListAgentShareGrants(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentShareGrantsRequest],
) (*connect.Response[agentv1.ListAgentShareGrantsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListGrants(
		ctx, appActor(actor), msg.ShareId, msg.AgentId,
		msg.GetIncludeRevoked(), int(msg.GetLimit()), int(msg.GetOffset()))
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentShareGrant, 0, len(items))
	for _, rec := range items {
		grant, err := toProtoAgentShareGrant(rec)
		if err != nil {
			return nil, internalError()
		}
		out = append(out, grant)
	}
	return connect.NewResponse(&agentv1.ListAgentShareGrantsResponse{
		Items: out,
		Total: int32(total),
	}), nil
}

// RevokeAgentShareGrant withdraws one live grant.
func (h *ShareHandler) RevokeAgentShareGrant(
	ctx context.Context,
	req *connect.Request[agentv1.RevokeAgentShareGrantRequest],
) (*connect.Response[agentv1.RevokeAgentShareGrantResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	shareID, userID, revoked, err := h.service.RevokeGrant(
		ctx, appActor(actor), msg.ShareId, msg.AgentId, msg.GetUserId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.RevokeAgentShareGrantResponse{
		Revoked: revoked,
		ShareId: shareID,
		UserId:  userID,
	}), nil
}

// CheckAgentShareAccess decides share access for the authenticated caller.
func (h *ShareHandler) CheckAgentShareAccess(
	ctx context.Context,
	req *connect.Request[agentv1.CheckAgentShareAccessRequest],
) (*connect.Response[agentv1.CheckAgentShareAccessResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	result, err := h.service.CheckAccess(
		ctx, appActor(actor), msg.ShareId, msg.SlugOrId)
	if err != nil {
		return nil, mapAppError(err)
	}
	resp := &agentv1.CheckAgentShareAccessResponse{
		Allowed: result.Allowed,
		Reason:  result.Reason,
	}
	if result.Share != nil {
		share, err := toProtoAgentShare(result.Share)
		if err != nil {
			return nil, internalError()
		}
		resp.Share = share
	}
	return connect.NewResponse(resp), nil
}
