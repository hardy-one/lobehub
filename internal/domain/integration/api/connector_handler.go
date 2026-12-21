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

// ConnectorHandler adapts the integration ConnectorService RPCs to the
// app-layer ConnectorService.
type ConnectorHandler struct {
	service *app.ConnectorService
}

var _ integrationv1connect.ConnectorServiceHandler = (*ConnectorHandler)(nil)

// NewConnectorHandler builds a handler over the PostgreSQL pool.
func NewConnectorHandler(db *sql.DB, opts ...HandlerOption) *ConnectorHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ConnectorServiceOption, 0, 2)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorClock(cfg.clock))
	}
	if cfg.cipher != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorSecretCipher(cfg.cipher))
	}
	return &ConnectorHandler{service: app.NewConnectorService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ConnectorHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewConnectorServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ConnectorHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// CreateConnector creates or idempotently updates a base connector.
func (h *ConnectorHandler) CreateConnector(
	ctx context.Context,
	req *connect.Request[integrationv1.CreateConnectorRequest],
) (*connect.Response[integrationv1.CreateConnectorResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	sourceType, err := connectorSourceTypeFromProto(msg.GetSourceType())
	if err != nil {
		return nil, err
	}
	mcpConnectionType, err := connectorMCPConnectionTypeFromProto(msg.GetMcpConnectionType(), false)
	if err != nil {
		return nil, err
	}
	var mcpConnectionTypePtr *string
	if mcpConnectionType != "" {
		mcpConnectionTypePtr = &mcpConnectionType
	}
	visibility, err := connectorVisibilityFromProto(msg.GetVisibility(), false)
	if err != nil {
		return nil, err
	}
	credentials, err := connectorCredentialsFromProto(msg.GetCredentials())
	if err != nil {
		return nil, err
	}
	result, err := h.service.CreateConnector(ctx, appActor(actor), app.CreateConnectorInput{
		Identifier:        msg.GetIdentifier(),
		Name:              msg.GetName(),
		SourceType:        sourceType,
		MCPServerURL:      msg.McpServerUrl,
		MCPConnectionType: mcpConnectionTypePtr,
		MCPStdioConfig:    structFromProto(msg.McpStdioConfig),
		OIDCConfig:        structFromProto(msg.OidcConfig),
		Credentials:       credentials,
		Metadata:          structFromProto(msg.Metadata),
		Visibility:        visibility,
		IsEnabled:         msg.IsEnabled,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(result.Connector)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CreateConnectorResponse{
		Connector: connector,
		Created:   result.Created,
	}), nil
}

// GetConnector returns one visible base connector without credentials.
func (h *ConnectorHandler) GetConnector(
	ctx context.Context,
	req *connect.Request[integrationv1.GetConnectorRequest],
) (*connect.Response[integrationv1.GetConnectorResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetConnector(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.GetConnectorResponse{Connector: connector}), nil
}

// ListConnectors lists visible base connectors in caller scope.
func (h *ConnectorHandler) ListConnectors(
	ctx context.Context,
	req *connect.Request[integrationv1.ListConnectorsRequest],
) (*connect.Response[integrationv1.ListConnectorsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ListConnectors(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.Connector, 0, len(records))
	for _, rec := range records {
		connector, err := toProtoConnector(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, connector)
	}
	return connect.NewResponse(&integrationv1.ListConnectorsResponse{Items: items}), nil
}

// UpdateConnector patches one visible base connector.
func (h *ConnectorHandler) UpdateConnector(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorRequest],
) (*connect.Response[integrationv1.UpdateConnectorResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	input := app.UpdateConnectorInput{
		Name:           optionalRequiredStringFromProto(msg.Name),
		MCPServerURL:   optionalStringFromProto(msg.McpServerUrl),
		MCPStdioConfig: optionalStructFromProto(msg.McpStdioConfig),
		OIDCConfig:     optionalStructFromProto(msg.OidcConfig),
		Metadata:       optionalStructFromProto(msg.Metadata),
	}
	if msg.McpConnectionType != nil {
		if msg.McpConnectionType.Value == nil {
			input.MCPConnectionType = store.ClearOptional[*string]()
		} else {
			converted, err := connectorMCPConnectionTypeFromProto(*msg.McpConnectionType.Value, true)
			if err != nil {
				return nil, err
			}
			input.MCPConnectionType = store.SetOptional(&converted)
		}
	}
	if msg.Credentials != nil {
		if msg.Credentials.Value == nil {
			input.ClearCredentials = true
		} else {
			credentials, err := connectorCredentialsFromProto(msg.Credentials.Value)
			if err != nil {
				return nil, err
			}
			input.Credentials = credentials
		}
	}
	if msg.IsEnabled != nil {
		if msg.IsEnabled.Value == nil {
			return nil, invalidArgument("isEnabled cannot be cleared")
		}
		input.IsEnabled = store.SetOptional(*msg.IsEnabled.Value)
	}
	if msg.Visibility != nil {
		if msg.Visibility.Value == nil {
			return nil, invalidArgument("visibility cannot be cleared")
		}
		visibility, err := connectorVisibilityFromProto(*msg.Visibility.Value, true)
		if err != nil {
			return nil, err
		}
		input.Visibility = store.SetOptional(visibility)
	}
	if msg.Status != nil {
		if msg.Status.Value == nil {
			return nil, invalidArgument("status cannot be cleared")
		}
		status, err := connectorStatusFromProto(*msg.Status.Value, true)
		if err != nil {
			return nil, err
		}
		input.Status = store.SetOptional(status)
	}
	rec, err := h.service.UpdateConnector(ctx, appActor(actor), msg.GetId(), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorResponse{Connector: connector}), nil
}

// UpdateConnectorStatus updates one connector's connection status.
func (h *ConnectorHandler) UpdateConnectorStatus(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorStatusRequest],
) (*connect.Response[integrationv1.UpdateConnectorStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	status, err := connectorStatusFromProto(req.Msg.GetStatus(), true)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateConnectorStatus(
		ctx, appActor(actor), req.Msg.GetId(), status,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorStatusResponse{
		Connector: connector,
	}), nil
}

// DeleteConnector hard-deletes one visible base connector.
func (h *ConnectorHandler) DeleteConnector(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteConnectorRequest],
) (*connect.Response[integrationv1.DeleteConnectorResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteConnector(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteConnectorResponse{Deleted: deleted}), nil
}

func connectorToProtoResponse(rec *store.ConnectorRecord) (*integrationv1.Connector, error) {
	return toProtoConnector(rec)
}

// BindConnectorAgent binds one visible connector to an editable agent.
func (h *ConnectorHandler) BindConnectorAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.BindConnectorAgentRequest],
) (*connect.Response[integrationv1.BindConnectorAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.BindConnectorAgent(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := connectorToProtoResponse(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.BindConnectorAgentResponse{Connector: connector}), nil
}

// UnbindConnectorAgent returns an agent connector to base scope.
func (h *ConnectorHandler) UnbindConnectorAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.UnbindConnectorAgentRequest],
) (*connect.Response[integrationv1.UnbindConnectorAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.UnbindConnectorAgent(ctx, appActor(actor), req.Msg.GetConnectorId())
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := connectorToProtoResponse(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UnbindConnectorAgentResponse{Connector: connector}), nil
}

// CopyConnectorToAgent clones one connector into an agent-owned row.
func (h *ConnectorHandler) CopyConnectorToAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.CopyConnectorToAgentRequest],
) (*connect.Response[integrationv1.CopyConnectorToAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.CopyConnectorToAgent(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := connectorToProtoResponse(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.CopyConnectorToAgentResponse{Connector: connector}), nil
}

// MountConnectorToAgent reference-locks a connector onto an agent.
func (h *ConnectorHandler) MountConnectorToAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.MountConnectorToAgentRequest],
) (*connect.Response[integrationv1.MountConnectorToAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.MountConnectorToAgent(
		ctx, appActor(actor), req.Msg.GetConnectorId(), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := connectorToProtoResponse(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.MountConnectorToAgentResponse{Connector: connector}), nil
}

// UnmountConnectorFromAgent clears an agent mount lock.
func (h *ConnectorHandler) UnmountConnectorFromAgent(
	ctx context.Context,
	req *connect.Request[integrationv1.UnmountConnectorFromAgentRequest],
) (*connect.Response[integrationv1.UnmountConnectorFromAgentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.UnmountConnectorFromAgent(ctx, appActor(actor), req.Msg.GetConnectorId())
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := connectorToProtoResponse(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.UnmountConnectorFromAgentResponse{Connector: connector}), nil
}

func toProtoConnectorManagePolicy(policy *app.ConnectorManagePolicy) *integrationv1.ConnectorManagePolicy {
	if policy == nil {
		return nil
	}
	return &integrationv1.ConnectorManagePolicy{
		MemberManage:  policy.MemberManage,
		CanEditPolicy: policy.CanEditPolicy,
		CanManage:     policy.CanManage,
	}
}

// GetConnectorManagePolicy returns the caller's standing under the policy.
func (h *ConnectorHandler) GetConnectorManagePolicy(
	ctx context.Context,
	req *connect.Request[integrationv1.GetConnectorManagePolicyRequest],
) (*connect.Response[integrationv1.GetConnectorManagePolicyResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	policy, err := h.service.GetConnectorManagePolicy(ctx, appActor(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.GetConnectorManagePolicyResponse{
		Policy: toProtoConnectorManagePolicy(policy),
	}), nil
}

// UpdateConnectorManagePolicy updates the workspace policy and audits it.
func (h *ConnectorHandler) UpdateConnectorManagePolicy(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorManagePolicyRequest],
) (*connect.Response[integrationv1.UpdateConnectorManagePolicyResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	policy, err := h.service.UpdateConnectorManagePolicy(
		ctx, appActor(actor), req.Msg.GetMemberManage(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorManagePolicyResponse{
		Policy: toProtoConnectorManagePolicy(policy),
	}), nil
}
