package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// AgentHandler adapts the agent AgentService RPCs to the app-layer
// AgentService. Actor and workspace scope come exclusively from the
// kernel.ActorContext injected by the edge authn layer; request messages never
// carry a caller identity.
type AgentHandler struct {
	service *app.AgentService
}

var _ agentv1connect.AgentServiceHandler = (*AgentHandler)(nil)

// NewAgentHandler builds a handler over the PostgreSQL pool.
func NewAgentHandler(db *sql.DB, opts ...HandlerOption) *AgentHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithSecretCipher(cfg.cipher))
	}
	return &AgentHandler{service: app.NewAgentService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *AgentHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return agentv1connect.NewAgentServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AgentHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateAgent creates an agent in the caller's personal or workspace scope.
func (h *AgentHandler) CreateAgent(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentRequest],
) (*connect.Response[agentv1.CreateAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	visibility, err := agentVisibilityFromProto(msg.GetVisibility(), false)
	if err != nil {
		return nil, err
	}
	input := store.CreateAgentInput{
		Slug:             msg.Slug,
		Title:            msg.Title,
		Name:             msg.Name,
		Description:      msg.Description,
		Tags:             msg.GetTags(),
		Avatar:           msg.Avatar,
		BackgroundColor:  msg.BackgroundColor,
		Plugins:          valueToAny(msg.Plugins),
		ChatConfig:       valueToAny(msg.ChatConfig),
		FewShots:         valueToAny(msg.FewShots),
		Model:            msg.Model,
		Params:           valueToAny(msg.Params),
		Provider:         msg.Provider,
		SystemRole:       msg.SystemRole,
		TTS:              valueToAny(msg.Tts),
		ClientID:         msg.ClientId,
		OpeningMessage:   msg.OpeningMessage,
		OpeningQuestions: msg.GetOpeningQuestions(),
		Virtual:          msg.GetVirtual(),
		MarketIdentifier: msg.MarketIdentifier,
		EditorData:       valueToAny(msg.EditorData),
		Pinned:           msg.Pinned,
		SessionGroupID:   msg.SessionGroupId,
		AgencyConfig:     valueToAny(msg.AgencyConfig),
		Visibility:       visibility,
		Metadata:         valueToAny(msg.Metadata),
		Profile:          valueToAny(msg.Profile),
		SocietyID:        msg.SocietyId,
	}
	rec, err := h.service.CreateAgent(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentResponse{Agent: agent}), nil
}

// GetAgent returns one visible live agent by id.
func (h *AgentHandler) GetAgent(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentRequest],
) (*connect.Response[agentv1.GetAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetAgent(ctx, appActor(actor), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentResponse{Agent: agent}), nil
}

// ResolveAgentIdBySlug resolves a caller-scoped slug to an agent id.
func (h *AgentHandler) ResolveAgentIdBySlug(
	ctx context.Context,
	req *connect.Request[agentv1.ResolveAgentIdBySlugRequest],
) (*connect.Response[agentv1.ResolveAgentIdBySlugResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID, found, err := h.service.ResolveAgentIdBySlug(ctx, appActor(actor), req.Msg.GetSlug())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.ResolveAgentIdBySlugResponse{
		Found:   found,
		AgentId: agentID,
	}), nil
}

// ListAgents lists visible live agents with filters and pagination.
func (h *AgentHandler) ListAgents(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentsRequest],
) (*connect.Response[agentv1.ListAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	records, total, err := h.service.ListAgents(ctx, appActor(actor), store.ListAgentsParams{
		Keyword:        msg.Keyword,
		Tag:            msg.Tag,
		IncludeInbox:   msg.GetIncludeInbox(),
		IncludeVirtual: msg.GetIncludeVirtual(),
		Limit:          int(msg.GetLimit()),
		Offset:         int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*agentv1.Agent, 0, len(records))
	for _, rec := range records {
		item, err := toProtoAgent(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&agentv1.ListAgentsResponse{
		Items: items,
		Total: int32(total),
	}), nil
}

// CountAgents counts visible live agents matching the list filters.
func (h *AgentHandler) CountAgents(
	ctx context.Context,
	req *connect.Request[agentv1.CountAgentsRequest],
) (*connect.Response[agentv1.CountAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	total, err := h.service.CountAgents(ctx, appActor(actor), store.ListAgentsParams{
		Keyword:        msg.Keyword,
		Tag:            msg.Tag,
		IncludeInbox:   msg.GetIncludeInbox(),
		IncludeVirtual: msg.GetIncludeVirtual(),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.CountAgentsResponse{Total: int32(total)}), nil
}

// UpdateAgent patches mutable agent configuration fields.
func (h *AgentHandler) UpdateAgent(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentRequest],
) (*connect.Response[agentv1.UpdateAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.UpdateAgent(ctx, appActor(actor), msg.GetAgentId(), store.AgentUpdate{
		Title:            optionalStringFromProto(msg.Title),
		Name:             optionalStringFromProto(msg.Name),
		Description:      optionalStringFromProto(msg.Description),
		Tags:             optionalStringListFromProto(msg.Tags),
		Avatar:           optionalStringFromProto(msg.Avatar),
		BackgroundColor:  optionalStringFromProto(msg.BackgroundColor),
		Plugins:          optionalValueFromProto(msg.Plugins),
		ChatConfig:       optionalValueFromProto(msg.ChatConfig),
		FewShots:         optionalValueFromProto(msg.FewShots),
		Model:            optionalStringFromProto(msg.Model),
		Params:           optionalValueFromProto(msg.Params),
		Provider:         optionalStringFromProto(msg.Provider),
		SystemRole:       optionalStringFromProto(msg.SystemRole),
		TTS:              optionalValueFromProto(msg.Tts),
		OpeningMessage:   optionalStringFromProto(msg.OpeningMessage),
		OpeningQuestions: optionalStringListFromProto(msg.OpeningQuestions),
		AgencyConfig:     optionalValueFromProto(msg.AgencyConfig),
		Metadata:         optionalValueFromProto(msg.Metadata),
		Profile:          optionalValueFromProto(msg.Profile),
		EditorData:       optionalValueFromProto(msg.EditorData),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentResponse{Agent: agent}), nil
}

// UpdateAgentSlug renames one visible agent's slug.
func (h *AgentHandler) UpdateAgentSlug(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentSlugRequest],
) (*connect.Response[agentv1.UpdateAgentSlugResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	result, err := h.service.UpdateAgentSlug(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.GetSlug(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.UpdateAgentSlugResponse{
		Success: result.Success,
		Reason:  agentSlugUpdateReasonToProto(result.Reason),
		Slug:    result.Slug,
	}), nil
}

// SetAgentVisibility toggles a workspace agent's visibility.
func (h *AgentHandler) SetAgentVisibility(
	ctx context.Context,
	req *connect.Request[agentv1.SetAgentVisibilityRequest],
) (*connect.Response[agentv1.SetAgentVisibilityResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	visibility, err := agentVisibilityFromProto(req.Msg.GetVisibility(), true)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.SetAgentVisibility(
		ctx, appActor(actor), req.Msg.GetAgentId(), visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.SetAgentVisibilityResponse{Agent: agent}), nil
}

// DeleteAgent moves one visible live agent to the recycle bin.
func (h *AgentHandler) DeleteAgent(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentRequest],
) (*connect.Response[agentv1.DeleteAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.DeleteAgent(ctx, appActor(actor), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.DeleteAgentResponse{
		Deleted:   true,
		AgentId:   rec.ID,
		DeletedAt: deletedAt,
	}), nil
}

// RestoreAgent restores one trashed agent.
func (h *AgentHandler) RestoreAgent(
	ctx context.Context,
	req *connect.Request[agentv1.RestoreAgentRequest],
) (*connect.Response[agentv1.RestoreAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.RestoreAgent(ctx, appActor(actor), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.RestoreAgentResponse{Agent: agent}), nil
}
