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

// ConnectorScopeHandler adapts ConnectorScopeService RPCs to the app-layer
// ConnectorScopeService.
type ConnectorScopeHandler struct {
	service *app.ConnectorScopeService
}

var _ integrationv1connect.ConnectorScopeServiceHandler = (*ConnectorScopeHandler)(nil)

// NewConnectorScopeHandler builds a handler over the PostgreSQL pool.
func NewConnectorScopeHandler(db *sql.DB, opts ...HandlerOption) *ConnectorScopeHandler {
	cfg := newHandlerConfig(opts)
	serviceOpts := make([]app.ConnectorScopeServiceOption, 0, 1)
	if cfg.clock != nil {
		serviceOpts = append(serviceOpts, app.WithConnectorScopeClock(cfg.clock))
	}
	return &ConnectorScopeHandler{service: app.NewConnectorScopeService(db, serviceOpts...)}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ConnectorScopeHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return integrationv1connect.NewConnectorScopeServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ConnectorScopeHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func toProtoConnectors(
	records []*store.ConnectorRecord,
) ([]*integrationv1.Connector, error) {
	items := make([]*integrationv1.Connector, 0, len(records))
	for _, rec := range records {
		connector, err := toProtoConnector(rec)
		if err != nil {
			return nil, err
		}
		items = append(items, connector)
	}
	return items, nil
}

// CountPrivateConnectorBindings counts private workspace connectors for an
// agent.
func (h *ConnectorScopeHandler) CountPrivateConnectorBindings(
	ctx context.Context,
	req *connect.Request[integrationv1.CountPrivateConnectorBindingsRequest],
) (*connect.Response[integrationv1.CountPrivateConnectorBindingsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.service.CountPrivateConnectorBindings(
		ctx, appActor(actor), req.Msg.GetAgentId(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.CountPrivateConnectorBindingsResponse{
		Count: count,
	}), nil
}

// ListConnectorBaseHolders lists base rows holding one identifier.
func (h *ConnectorScopeHandler) ListConnectorBaseHolders(
	ctx context.Context,
	req *connect.Request[integrationv1.ListConnectorBaseHoldersRequest],
) (*connect.Response[integrationv1.ListConnectorBaseHoldersResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	var visibility *string
	if msg.Visibility != nil {
		converted, err := connectorVisibilityFromProto(*msg.Visibility, true)
		if err != nil {
			return nil, err
		}
		visibility = &converted
	}
	records, err := h.service.ListConnectorBaseHolders(
		ctx, appActor(actor), msg.GetIdentifier(), visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectors(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ListConnectorBaseHoldersResponse{
		Items: items,
	}), nil
}

// MoveConnectorToBase moves an agent-owned connector into the base scope.
func (h *ConnectorScopeHandler) MoveConnectorToBase(
	ctx context.Context,
	req *connect.Request[integrationv1.MoveConnectorToBaseRequest],
) (*connect.Response[integrationv1.MoveConnectorToBaseResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.MoveConnectorToBase(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.MoveConnectorToBaseResponse{
		Connector: connector,
		Moved:     true,
	}), nil
}

// ChangeConnectorVisibility changes one base connector's workspace visibility.
func (h *ConnectorScopeHandler) ChangeConnectorVisibility(
	ctx context.Context,
	req *connect.Request[integrationv1.ChangeConnectorVisibilityRequest],
) (*connect.Response[integrationv1.ChangeConnectorVisibilityResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	visibility, err := connectorVisibilityFromProto(req.Msg.GetVisibility(), true)
	if err != nil {
		return nil, err
	}
	rec, err := h.service.ChangeConnectorVisibility(
		ctx, appActor(actor), req.Msg.GetId(), visibility,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	connector, err := toProtoConnector(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ChangeConnectorVisibilityResponse{
		Connector: connector,
	}), nil
}

// ResolveConnectors resolves at most one connector per identifier for a run.
func (h *ConnectorScopeHandler) ResolveConnectors(
	ctx context.Context,
	req *connect.Request[integrationv1.ResolveConnectorsRequest],
) (*connect.Response[integrationv1.ResolveConnectorsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ResolveConnectors(
		ctx, appActor(actor),
		connectorRunTargetFromProto(req.Msg.GetTarget()),
		req.Msg.GetIdentifiers(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoConnectors(records)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&integrationv1.ResolveConnectorsResponse{Items: items}), nil
}

// ResolveConnectorToolSets resolves a run's connector rows as tool sets.
func (h *ConnectorScopeHandler) ResolveConnectorToolSets(
	ctx context.Context,
	req *connect.Request[integrationv1.ResolveConnectorToolSetsRequest],
) (*connect.Response[integrationv1.ResolveConnectorToolSetsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	records, err := h.service.ResolveConnectorToolSets(
		ctx, appActor(actor),
		connectorRunTargetFromProto(req.Msg.GetTarget()),
		req.Msg.GetIdentifiers(),
		req.Msg.GetExcludedIdentifiers(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.ResolvedConnectorToolSet, 0, len(records))
	for _, rec := range records {
		connector, err := toProtoConnector(rec.Connector)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, &integrationv1.ResolvedConnectorToolSet{
			Connector:      connector,
			ToolIdentifier: rec.ToolIdentifier,
		})
	}
	return connect.NewResponse(&integrationv1.ResolveConnectorToolSetsResponse{
		Items: items,
	}), nil
}

// ListConfigurableConnectors lists connectors an agent configuration may name.
func (h *ConnectorScopeHandler) ListConfigurableConnectors(
	ctx context.Context,
	req *connect.Request[integrationv1.ListConfigurableConnectorsRequest],
) (*connect.Response[integrationv1.ListConfigurableConnectorsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID := ""
	if req.Msg.AgentId != nil {
		agentID = *req.Msg.AgentId
	}
	records, err := h.service.ListConfigurableConnectors(ctx, appActor(actor), agentID)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*integrationv1.ConfigurableConnector, 0, len(records))
	for _, rec := range records {
		connector, err := toProtoConfigurableConnector(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, connector)
	}
	return connect.NewResponse(&integrationv1.ListConfigurableConnectorsResponse{
		Items: items,
	}), nil
}

// UpdateConnectorMetadataIfContains replaces metadata while it still contains
// match.
func (h *ConnectorScopeHandler) UpdateConnectorMetadataIfContains(
	ctx context.Context,
	req *connect.Request[integrationv1.UpdateConnectorMetadataIfContainsRequest],
) (*connect.Response[integrationv1.UpdateConnectorMetadataIfContainsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	updated, err := h.service.UpdateConnectorMetadataIfContains(
		ctx, appActor(actor), msg.GetId(),
		structFromProto(msg.GetMatch()), structFromProto(msg.GetMetadata()),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.UpdateConnectorMetadataIfContainsResponse{
		Updated: updated,
	}), nil
}

// DeleteConnectorIfMetadataContains deletes a connector while its metadata
// still contains match.
func (h *ConnectorScopeHandler) DeleteConnectorIfMetadataContains(
	ctx context.Context,
	req *connect.Request[integrationv1.DeleteConnectorIfMetadataContainsRequest],
) (*connect.Response[integrationv1.DeleteConnectorIfMetadataContainsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	deleted, err := h.service.DeleteConnectorIfMetadataContains(
		ctx, appActor(actor), msg.GetId(), structFromProto(msg.GetMatch()),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.DeleteConnectorIfMetadataContainsResponse{
		Deleted: deleted,
	}), nil
}
