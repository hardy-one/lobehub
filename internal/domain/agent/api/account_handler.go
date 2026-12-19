package api

import (
	"context"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateAgentAccount mounts an existing account handle under an editable agent.
func (h *AgentHandler) CreateAgentAccount(
	ctx context.Context,
	req *connect.Request[agentv1.CreateAgentAccountRequest],
) (*connect.Response[agentv1.CreateAgentAccountResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	kind, err := agentAccountKindFromProto(msg.GetKind())
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return nil, invalidArgument("kind is required")
	}
	rec, err := h.service.CreateAgentAccount(ctx, appActor(actor), store.CreateAgentAccountInput{
		AgentID:      msg.GetAgentId(),
		Kind:         kind,
		Provider:     msg.GetProvider(),
		Identifier:   msg.GetIdentifier(),
		DisplayName:  msg.DisplayName,
		Capabilities: agentCapabilitiesFromProto(msg.Capabilities),
		Metadata:     structToMap(msg.Metadata),
		Settings:     structToMap(msg.Settings),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoAgentAccount(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateAgentAccountResponse{Account: account}), nil
}

// GetAgentAccount returns one visible agent account by uuid.
func (h *AgentHandler) GetAgentAccount(
	ctx context.Context,
	req *connect.Request[agentv1.GetAgentAccountRequest],
) (*connect.Response[agentv1.GetAgentAccountResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetAgentAccount(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoAgentAccount(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetAgentAccountResponse{Account: account}), nil
}

// ListAgentAccounts lists visible accounts with filters and pagination.
func (h *AgentHandler) ListAgentAccounts(
	ctx context.Context,
	req *connect.Request[agentv1.ListAgentAccountsRequest],
) (*connect.Response[agentv1.ListAgentAccountsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	kind, err := agentAccountKindFromProto(msg.GetKind())
	if err != nil {
		return nil, err
	}
	records, total, err := h.service.ListAgentAccounts(ctx, appActor(actor), store.ListAgentAccountsParams{
		AgentID:  msg.AgentId,
		Kind:     kind,
		Provider: msg.Provider,
		LiveOnly: msg.GetLiveOnly(),
		Limit:    int(msg.GetLimit()),
		Offset:   int(msg.GetOffset()),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*agentv1.AgentAccount, 0, len(records))
	for _, rec := range records {
		item, err := toProtoAgentAccount(rec)
		if err != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&agentv1.ListAgentAccountsResponse{
		Items: items,
		Total: int32(total),
	}), nil
}

// UpdateAgentAccount patches non-secret account fields.
func (h *AgentHandler) UpdateAgentAccount(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateAgentAccountRequest],
) (*connect.Response[agentv1.UpdateAgentAccountResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	update := store.AgentAccountUpdate{
		DisplayName: optionalStringFromProto(msg.DisplayName),
	}
	if msg.Capabilities != nil {
		update.Capabilities = store.SetOptional(agentCapabilitiesFromProto(msg.Capabilities))
	}
	if msg.Metadata != nil {
		update.Metadata = store.SetOptional(msg.Metadata.AsMap())
	}
	if msg.Settings != nil {
		update.Settings = store.SetOptional(msg.Settings.AsMap())
	}
	rec, err := h.service.UpdateAgentAccount(ctx, appActor(actor), msg.GetId(), update)
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoAgentAccount(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateAgentAccountResponse{Account: account}), nil
}

// SetAgentAccountCredential installs or rotates account credentials.
func (h *AgentHandler) SetAgentAccountCredential(
	ctx context.Context,
	req *connect.Request[agentv1.SetAgentAccountCredentialRequest],
) (*connect.Response[agentv1.SetAgentAccountCredentialResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	credentials, err := credentialsFromProto(msg.GetCredentials())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.SetAgentAccountCredential(
		ctx,
		appActor(actor),
		msg.GetId(),
		credentials,
		agentCredentialHintFromProto(msg.GetHint()),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoAgentAccount(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.SetAgentAccountCredentialResponse{Account: account}), nil
}

// RevokeAgentAccount revokes one account and purges credentials by default.
func (h *AgentHandler) RevokeAgentAccount(
	ctx context.Context,
	req *connect.Request[agentv1.RevokeAgentAccountRequest],
) (*connect.Response[agentv1.RevokeAgentAccountResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	purge := true
	if req.Msg.PurgeCredential != nil {
		purge = *req.Msg.PurgeCredential
	}
	rec, err := h.service.RevokeAgentAccount(ctx, appActor(actor), req.Msg.GetId(), purge)
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoAgentAccount(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.RevokeAgentAccountResponse{Account: account}), nil
}
