package api

import (
	"context"
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// ConnectorToolHandler adapts ConnectorToolService RPCs to the app-layer
// ConnectorToolService.
type ConnectorToolHandler struct {
	service *app.ConnectorToolService
}

var _ integrationv1connect.ConnectorToolServiceHandler = (*ConnectorToolHandler)(nil)

// NewConnectorToolHandler builds a handler over the PostgreSQL pool.
func NewConnectorToolHandler(db *sql.DB, opts ...HandlerOption) *ConnectorToolHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ConnectorToolServiceOption, 0, 4)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorToolClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorToolSecretCipher(cfg.cipher))
	}
	if cfg.ssrfConfig != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorToolSSRFConfig(*cfg.ssrfConfig))
	}
	if cfg.mcpTimeout > 0 {
		serviceOpts = append(serviceOpts, app.WithConnectorToolMCPTimeout(cfg.mcpTimeout))
	}
	if cfg.elicitation != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorToolElicitationService(cfg.elicitation))
	}
	if cfg.elicitationTimeout > 0 {
		serviceOpts = append(serviceOpts, app.WithConnectorToolElicitationTimeout(cfg.elicitationTimeout))
	}
	return &ConnectorToolHandler{service: app.NewConnectorToolService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ConnectorToolHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewConnectorToolServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ConnectorToolHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func toProtoConnectorTools(
	records []*store.ConnectorToolRecord,
) ([]*integrationv1.ConnectorTool, error) {
	items := make([]*integrationv1.ConnectorTool, 0, len(records))
	for _, rec := range records {
		tool, err := toProtoConnectorTool(rec)
		if err != nil {
			return nil, err
		}
		items = append(items, tool)
	}
	return items, nil
}

// ListConnectorTools lists one visible connector's tools.
func (h *ConnectorToolHandler) ListConnectorTools(
	ctx context.Context,
	req *connect.Request[integrationv1.ListConnectorToolsRequest],
) (*connect.Response[integrationv1.ListConnectorToolsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListConnectorTools(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetIncludeUnavailable(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectorTools(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ListConnectorToolsResponse{Items: items}), nil
}

// QueryConnectorTools lists tools of several visible connectors.
func (h *ConnectorToolHandler) QueryConnectorTools(
	ctx context.Context,
	req *connect.Request[integrationv1.QueryConnectorToolsRequest],
) (*connect.Response[integrationv1.QueryConnectorToolsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.QueryConnectorTools(
		ctx, appActor(actor), req.Msg.GetConnectorIds(),
		req.Msg.GetIncludeDisabled(), req.Msg.GetIncludeUnavailable(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectorTools(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.QueryConnectorToolsResponse{Items: items}), nil
}

// GetConnectorTool looks up one visible tool by id or tool name.
func (h *ConnectorToolHandler) GetConnectorTool(
	ctx context.Context,
	req *connect.Request[integrationv1.GetConnectorToolRequest],
) (*connect.Response[integrationv1.GetConnectorToolResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	record, err := h.service.GetConnectorTool(
		ctx, appActor(actor), msg.Id, msg.ToolName, msg.ConnectorId,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	tool, err := toProtoConnectorTool(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetConnectorToolResponse{Tool: tool}), nil
}

// SyncConnectorTools upserts or replaces one connector's tool catalog.
func (h *ConnectorToolHandler) SyncConnectorTools(
	ctx context.Context,
	req *connect.Request[integrationv1.SyncConnectorToolsRequest],
) (*connect.Response[integrationv1.SyncConnectorToolsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	inputs, err := connectorToolInputsFromProto(msg.GetTools())
	if err != nil {
		return nil, err
	}
	toolCount, records, connector, err := h.service.SyncConnectorTools(
		ctx, appActor(actor), msg.GetConnectorId(), inputs, msg.GetReplaceCatalog(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectorTools(records)
	if err != nil {
		return nil, internalError()
	}
	protoConnector, err := toProtoConnector(connector)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SyncConnectorToolsResponse{
		ToolCount: int32(toolCount),
		Items:     items,
		Connector: protoConnector,
	}), nil
}

// DeleteConnectorToolsNotIn prunes a connector's tools to keepToolNames.
func (h *ConnectorToolHandler) DeleteConnectorToolsNotIn(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteConnectorToolsNotInRequest],
) (*connect.Response[integrationv1.DeleteConnectorToolsNotInResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteConnectorToolsNotIn(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetKeepToolNames(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteConnectorToolsNotInResponse{
		DeletedCount: int32(deleted),
	}), nil
}

// UpdateConnectorToolPermission updates one visible tool's permission.
func (h *ConnectorToolHandler) UpdateConnectorToolPermission(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorToolPermissionRequest],
) (*connect.Response[integrationv1.UpdateConnectorToolPermissionResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	permission, err := connectorToolPermissionFromProto(req.Msg.GetPermission(), true)
	if err != nil {
		return nil, err
	}
	record, err := h.service.UpdateConnectorToolPermission(
		ctx, appActor(actor), req.Msg.GetToolId(), permission,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	tool, err := toProtoConnectorTool(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorToolPermissionResponse{
		Tool: tool,
	}), nil
}

// ResetConnectorToolPermissions resets every available tool to auto.
func (h *ConnectorToolHandler) ResetConnectorToolPermissions(
	ctx context.Context,
	req *connect.Request[integrationv1.ResetConnectorToolPermissionsRequest],
) (*connect.Response[integrationv1.ResetConnectorToolPermissionsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.service.ResetConnectorToolPermissions(
		ctx, appActor(actor), req.Msg.GetConnectorId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.ResetConnectorToolPermissionsResponse{
		ToolCount: int32(count),
	}), nil
}

// SyncRemoteConnectorTools connects to the connector's remote MCP server,
// lists its tools and synchronizes the connector tool catalog.
func (h *ConnectorToolHandler) SyncRemoteConnectorTools(
	ctx context.Context,
	req *connect.Request[integrationv1.SyncRemoteConnectorToolsRequest],
) (*connect.Response[integrationv1.SyncRemoteConnectorToolsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	toolCount, records, connector, err := h.service.SyncRemoteConnectorTools(
		ctx, appActor(actor), app.ConnectorRemoteSyncInput{
			ConnectorID:    msg.GetConnectorId(),
			LinkID:         msg.GetLinkId(),
			AgentID:        msg.GetAgentId(),
			TopicID:        msg.GetTopicId(),
			ReplaceCatalog: msg.GetReplaceCatalog(),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectorTools(records)
	if err != nil {
		return nil, internalError()
	}
	protoConnector, err := toProtoConnector(connector)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.SyncRemoteConnectorToolsResponse{
		ToolCount: int32(toolCount),
		Items:     items,
		Connector: protoConnector,
	}), nil
}

// CallConnectorTool executes tools/call for one synchronized tool and maps the
// normalized MCP result.
func (h *ConnectorToolHandler) CallConnectorTool(
	ctx context.Context,
	req *connect.Request[integrationv1.CallConnectorToolRequest],
) (*connect.Response[integrationv1.CallConnectorToolResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	result, err := h.service.CallConnectorTool(
		ctx, appActor(actor), app.ConnectorToolCallInput{
			ConnectorID: msg.GetConnectorId(),
			ToolName:    msg.GetToolName(),
			LinkID:      msg.GetLinkId(),
			AgentID:     msg.GetAgentId(),
			TopicID:     msg.GetTopicId(),
			Arguments:   structFromProto(msg.GetArguments()),
			Unattended:  msg.GetUnattended(),
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	protoResult, err := toProtoConnectorToolCallResult(result)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CallConnectorToolResponse{
		Result: protoResult,
	}), nil
}

// StartConnectorToolCall starts a remote tool call that may suspend for input.
func (h *ConnectorToolHandler) StartConnectorToolCall(
	ctx context.Context,
	req *connect.Request[integrationv1.StartConnectorToolCallRequest],
) (*connect.Response[integrationv1.StartConnectorToolCallResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	outcome, err := h.service.StartConnectorToolCall(ctx, appActor(actor), app.ConnectorToolCallInput{
		ConnectorID: msg.GetConnectorId(),
		ToolName:    msg.GetToolName(),
		LinkID:      msg.GetLinkId(),
		AgentID:     msg.GetAgentId(),
		TopicID:     msg.GetTopicId(),
		Arguments:   structFromProto(msg.GetArguments()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	response, err := connectorToolCallOutcomeToStartProto(outcome)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// GetConnectorToolCall returns one remote MCP elicitation projection.
func (h *ConnectorToolHandler) GetConnectorToolCall(
	ctx context.Context,
	req *connect.Request[integrationv1.GetConnectorToolCallRequest],
) (*connect.Response[integrationv1.GetConnectorToolCallResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	pending, err := h.service.GetConnectorToolElicitation(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetElicitationId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	projection, err := toProtoConnectorToolElicitation(pending)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetConnectorToolCallResponse{
		Elicitation: projection,
	}), nil
}

// ResolveConnectorToolCall resolves a pending elicitation and resumes the call.
func (h *ConnectorToolHandler) ResolveConnectorToolCall(
	ctx context.Context,
	req *connect.Request[integrationv1.ResolveConnectorToolCallRequest],
) (*connect.Response[integrationv1.ResolveConnectorToolCallResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	responses, err := connectorToolElicitResponsesFromProto(msg.GetResponses())
	if err != nil {
		return nil, err
	}
	outcome, err := h.service.ResolveConnectorToolCall(
		ctx,
		appActor(actor),
		app.ConnectorToolCallResolveInput{
			ConnectorID:         msg.GetConnectorId(),
			ElicitationID:       msg.GetElicitationId(),
			ResolutionRequestID: msg.GetResolutionRequestId(),
			Responses:           responses,
			Call: app.ConnectorToolCallInput{
				ConnectorID: msg.GetConnectorId(),
				ToolName:    msg.GetToolName(),
				LinkID:      msg.GetLinkId(),
				AgentID:     msg.GetAgentId(),
				TopicID:     msg.GetTopicId(),
				Arguments:   structFromProto(msg.GetArguments()),
				Unattended:  msg.GetUnattended(),
			},
		},
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	response, err := connectorToolCallOutcomeToResolveProto(outcome)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(response), nil
}

// CancelConnectorToolCall cancels a pending remote MCP elicitation.
func (h *ConnectorToolHandler) CancelConnectorToolCall(
	ctx context.Context,
	req *connect.Request[integrationv1.CancelConnectorToolCallRequest],
) (*connect.Response[integrationv1.CancelConnectorToolCallResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	status, err := h.service.CancelConnectorToolElicitation(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetElicitationId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.CancelConnectorToolCallResponse{
		Status: status,
	}), nil
}
