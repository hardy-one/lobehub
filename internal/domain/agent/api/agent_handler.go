package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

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
	if cfg.objectDeleter != nil {
		serviceOpts = append(serviceOpts, app.WithObjectDeleter(cfg.objectDeleter))
	}
	if cfg.platformCatalog != nil {
		serviceOpts = append(serviceOpts, app.WithPlatformAgentCatalog(cfg.platformCatalog))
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
	input, err := createAgentInputFromProto(req.Msg)
	if err != nil {
		return nil, err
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

func createAgentInputFromProto(msg *agentv1.CreateAgentRequest) (store.CreateAgentInput, error) {
	if msg == nil {
		return store.CreateAgentInput{}, nil
	}
	visibility, err := agentVisibilityFromProto(msg.GetVisibility(), false)
	if err != nil {
		return store.CreateAgentInput{}, err
	}
	return store.CreateAgentInput{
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
	}, nil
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
	rec, err := h.service.UpdateAgentConfig(ctx, appActor(actor), msg.GetAgentId(), store.AgentUpdate{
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
	}, app.UpdateAgentOptions{
		ParamsDeleteKeys:           msg.GetParamsDeleteKeys(),
		ReplaceWorkingDirDeviceIDs: msg.GetReplaceWorkingDirDeviceIds(),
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

func targetWorkspaceIDFromProto(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func toProtoTransferredAgent(result store.TransferAgentResult) (*agentv1.TransferredAgent, error) {
	agent, err := toProtoAgent(result.Agent)
	if err != nil {
		return nil, err
	}
	return &agentv1.TransferredAgent{
		AgentId: result.AgentID,
		Slug:    result.Slug,
		Agent:   agent,
	}, nil
}

// TransferAgent moves one visible live agent to another scope.
func (h *AgentHandler) TransferAgent(
	ctx context.Context,
	req *connect.Request[agentv1.TransferAgentRequest],
) (*connect.Response[agentv1.TransferAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.TargetMemberId != nil {
		if strings.TrimSpace(msg.GetTargetMemberId()) == "" {
			return nil, invalidArgument("target member id is required")
		}
		if strings.TrimSpace(msg.GetTargetWorkspaceId()) != "" {
			return nil, invalidArgument("member transfer happens inside the current workspace")
		}
		request, err := h.service.RequestAgentOwnershipTransfer(
			ctx, appActor(actor), msg.GetAgentId(), msg.GetTargetMemberId(),
		)
		if err != nil {
			return nil, mapAppError(err)
		}
		status := request.Status
		return connect.NewResponse(&agentv1.TransferAgentResponse{
			RequestId:     &request.ID,
			RequestStatus: &status,
		}), nil
	}
	visibility, err := agentVisibilityFromProto(msg.GetTargetVisibility(), false)
	if err != nil {
		return nil, err
	}
	results, err := h.service.TransferAgents(
		ctx,
		appActor(actor),
		[]string{msg.GetAgentId()},
		targetWorkspaceIDFromProto(msg.GetTargetWorkspaceId()),
		visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	moved, err := toProtoTransferredAgent(results[0])
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.TransferAgentResponse{Agent: moved}), nil
}

// TransferAgents moves several visible live agents atomically.
func (h *AgentHandler) TransferAgents(
	ctx context.Context,
	req *connect.Request[agentv1.TransferAgentsRequest],
) (*connect.Response[agentv1.TransferAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	visibility, err := agentVisibilityFromProto(msg.GetTargetVisibility(), false)
	if err != nil {
		return nil, err
	}
	results, err := h.service.TransferAgents(
		ctx,
		appActor(actor),
		msg.GetAgentIds(),
		targetWorkspaceIDFromProto(msg.GetTargetWorkspaceId()),
		visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*agentv1.TransferredAgent, 0, len(results))
	for _, result := range results {
		item, err := toProtoTransferredAgent(result)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&agentv1.TransferAgentsResponse{Items: items}), nil
}

// DuplicateAgent copies one visible live agent into a caller-owned row.
func (h *AgentHandler) DuplicateAgent(
	ctx context.Context,
	req *connect.Request[agentv1.DuplicateAgentRequest],
) (*connect.Response[agentv1.DuplicateAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.DuplicateAgent(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.NewTitle,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.DuplicateAgentResponse{
		AgentId: rec.ID,
		Agent:   agent,
	}), nil
}

// DeleteAgents moves several visible live agents to the recycle bin atomically.
func (h *AgentHandler) DeleteAgents(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteAgentsRequest],
) (*connect.Response[agentv1.DeleteAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.DeleteAgents(ctx, appActor(actor), req.Msg.GetAgentIds())
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*agentv1.DeletedAgent, 0, len(records))
	for _, rec := range records {
		deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, &agentv1.DeletedAgent{
			AgentId:   rec.ID,
			DeletedAt: deletedAt,
		})
	}
	return connect.NewResponse(&agentv1.DeleteAgentsResponse{Items: items}), nil
}

// PurgeAgent permanently deletes one trashed visible agent.
func (h *AgentHandler) PurgeAgent(
	ctx context.Context,
	req *connect.Request[agentv1.PurgeAgentRequest],
) (*connect.Response[agentv1.PurgeAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID, err := h.service.PurgeAgent(ctx, appActor(actor), req.Msg.GetAgentId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.PurgeAgentResponse{AgentId: agentID}), nil
}

// PurgeAgents permanently deletes several trashed visible agents atomically.
func (h *AgentHandler) PurgeAgents(
	ctx context.Context,
	req *connect.Request[agentv1.PurgeAgentsRequest],
) (*connect.Response[agentv1.PurgeAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentIDs, err := h.service.PurgeAgents(ctx, appActor(actor), req.Msg.GetAgentIds())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.PurgeAgentsResponse{AgentIds: agentIDs}), nil
}

// EmptyAgentTrash permanently deletes every trashed agent in the caller's bin.
func (h *AgentHandler) EmptyAgentTrash(
	ctx context.Context,
	req *connect.Request[agentv1.EmptyAgentTrashRequest],
) (*connect.Response[agentv1.EmptyAgentTrashResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentIDs, err := h.service.EmptyAgentTrash(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.EmptyAgentTrashResponse{
		AgentIds: agentIDs,
		Purged:   int32(len(agentIDs)),
	}), nil
}

// GetBuiltinAgent returns a builtin agent by slug, lazily provisioning it.
func (h *AgentHandler) GetBuiltinAgent(
	ctx context.Context,
	req *connect.Request[agentv1.GetBuiltinAgentRequest],
) (*connect.Response[agentv1.GetBuiltinAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, found, err := h.service.GetBuiltinAgent(ctx, appActor(actor), req.Msg.GetSlug())
	if err != nil {
		return nil, mapAppError(err)
	}
	response := &agentv1.GetBuiltinAgentResponse{Found: found}
	if found && rec != nil {
		agent, mapErr := toProtoAgent(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		response.Agent = agent
	}
	return connect.NewResponse(response), nil
}

// CreateAgentOnly creates an agent and links it into a chat group.
func (h *AgentHandler) CreateAgentOnly(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentOnlyRequest],
) (*connect.Response[agentv1.CreateAgentOnlyResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input, err := createAgentInputFromProto(req.Msg.GetConfig())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateAgentOnly(
		ctx, appActor(actor), req.Msg.GetGroupId(), input,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentOnlyResponse{
		AgentId: rec.ID,
		Agent:   agent,
	}), nil
}

// AddPlatformAgent adds a platform agent to the caller's scope idempotently.
func (h *AgentHandler) AddPlatformAgent(
	ctx context.Context,
	req *connect.Request[agentv1.AddPlatformAgentRequest],
) (*connect.Response[agentv1.AddPlatformAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID, created, err := h.service.AddPlatformAgent(
		ctx, appActor(actor), req.Msg.GetId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.AddPlatformAgentResponse{
		AgentId: agentID,
		Created: created,
	}), nil
}

// ListPlatformAgents returns the deployment's platform agent catalog.
func (h *AgentHandler) ListPlatformAgents(
	ctx context.Context,
	req *connect.Request[agentv1.ListPlatformAgentsRequest],
) (*connect.Response[agentv1.ListPlatformAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.ListPlatformAgents(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	responseItems := make([]*agentv1.PlatformAgentSummary, 0, len(items))
	for _, item := range items {
		responseItems = append(responseItems, toProtoPlatformAgentSummary(item))
	}
	return connect.NewResponse(&agentv1.ListPlatformAgentsResponse{
		Items: responseItems,
	}), nil
}

// UpdateAgentPinned pins or unpins one visible agent.
func (h *AgentHandler) UpdateAgentPinned(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentPinnedRequest],
) (*connect.Response[agentv1.UpdateAgentPinnedResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.UpdateAgentPinned(
		ctx, appActor(actor), req.Msg.GetAgentId(), req.Msg.GetPinned(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentPinnedResponse{Agent: agent}), nil
}

// RankAgents ranks visible agents by live creator topic count.
func (h *AgentHandler) RankAgents(
	ctx context.Context,
	req *connect.Request[agentv1.RankAgentsRequest],
) (*connect.Response[agentv1.RankAgentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.service.RankAgents(
		ctx, appActor(actor), intPtrFromInt32(req.Msg.Limit),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	responseItems := make([]*agentv1.RankedAgent, 0, len(items))
	for _, item := range items {
		responseItems = append(responseItems, toProtoRankedAgent(item))
	}
	return connect.NewResponse(&agentv1.RankAgentsResponse{Items: responseItems}), nil
}

// GetAgentDeleteImpact reports what deleting the agent would take down.
func (h *AgentHandler) GetAgentDeleteImpact(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentDeleteImpactRequest],
) (*connect.Response[agentv1.GetAgentDeleteImpactResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	impact, err := h.service.GetAgentDeleteImpact(
		ctx, appActor(actor), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.GetAgentDeleteImpactResponse{
		CreatedByOther:    impact.CreatedByOther,
		CreatorName:       impact.CreatorName,
		ForeignTopicCount: int32(impact.ForeignTopicCount),
		HasForeignContent: impact.HasForeignContent,
	}), nil
}

// GetGroupMembershipImpact reports group links blocked or dropped by transfer.
func (h *AgentHandler) GetGroupMembershipImpact(
	ctx context.Context,
	req *connect.Request[agentv1.GetGroupMembershipImpactRequest],
) (*connect.Response[agentv1.GetGroupMembershipImpactResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	impact, err := h.service.GetGroupMembershipImpact(
		ctx, appActor(actor), req.Msg.GetAgentIds(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	blocked := make([]*agentv1.AgentGroupMembershipRef, 0, len(impact.Blocked))
	for _, ref := range impact.Blocked {
		blocked = append(blocked, toProtoAgentGroupMembershipRef(ref))
	}
	leaving := make([]*agentv1.AgentGroupMembershipRef, 0, len(impact.Leaving))
	for _, ref := range impact.Leaving {
		leaving = append(leaving, toProtoAgentGroupMembershipRef(ref))
	}
	return connect.NewResponse(&agentv1.GetGroupMembershipImpactResponse{
		Blocked: blocked,
		Leaving: leaving,
	}), nil
}

// QueryAgentsBoundToDevice returns visible agents routed to a device.
func (h *AgentHandler) QueryAgentsBoundToDevice(
	ctx context.Context,
	req *connect.Request[agentv1.QueryAgentsBoundToDeviceRequest],
) (*connect.Response[agentv1.QueryAgentsBoundToDeviceResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.QueryAgentsBoundToDevice(
		ctx, appActor(actor), req.Msg.GetDeviceId(), req.Msg.GetExtraAgentIds(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*agentv1.DeviceBoundAgent, 0, len(records))
	for _, rec := range records {
		item, mapErr := toProtoDeviceBoundAgent(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&agentv1.QueryAgentsBoundToDeviceResponse{Items: items}), nil
}

// TransferAgentOwnership accepts a pending same-workspace handover request.
func (h *AgentHandler) TransferAgentOwnership(
	ctx context.Context,
	req *connect.Request[agentv1.TransferAgentOwnershipRequest],
) (*connect.Response[agentv1.TransferAgentOwnershipResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.TransferAgentOwnership(
		ctx, appActor(actor), req.Msg.GetRequestId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	agent, err := toProtoAgent(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.TransferAgentOwnershipResponse{
		Agent:     agent,
		RequestId: req.Msg.GetRequestId(),
	}), nil
}
