package api

import (
	"context"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

// CreateInteraction creates one hashed interaction capability.
func (h *OauthServerHandler) CreateInteraction(
	ctx context.Context,
	req *connect.Request[identityv1.CreateInteractionRequest],
) (*connect.Response[identityv1.CreateInteractionResponse], error) {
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
	issue, err := h.service.CreateInteraction(ctx, oauthServerActorFromKernel(actor),
		app.CreateOAuthInteractionInput{
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthInteraction(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateInteractionResponse{
		InteractionId: issue.InteractionID,
		Record:        rec,
	}), nil
}

// GetInteraction returns one unexpired interaction by plaintext capability.
func (h *OauthServerHandler) GetInteraction(
	ctx context.Context,
	req *connect.Request[identityv1.GetInteractionRequest],
) (*connect.Response[identityv1.GetInteractionResponse], error) {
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
	rec, err := h.service.GetInteraction(ctx, oauthServerActorFromKernel(actor), req.Msg.GetInteractionId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthInteraction(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetInteractionResponse{Record: mapped}), nil
}

// UpdateInteraction replaces one interaction's data and expiry.
func (h *OauthServerHandler) UpdateInteraction(
	ctx context.Context,
	req *connect.Request[identityv1.UpdateInteractionRequest],
) (*connect.Response[identityv1.UpdateInteractionResponse], error) {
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
	rec, err := h.service.UpdateInteraction(ctx, oauthServerActorFromKernel(actor),
		msg.GetInteractionId(), app.UpdateOAuthInteractionInput{
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthInteraction(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateInteractionResponse{Record: mapped}), nil
}

// DeleteInteraction deletes one interaction by plaintext capability.
func (h *OauthServerHandler) DeleteInteraction(
	ctx context.Context,
	req *connect.Request[identityv1.DeleteInteractionRequest],
) (*connect.Response[identityv1.DeleteInteractionResponse], error) {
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
	deleted, err := h.service.DeleteInteraction(ctx, oauthServerActorFromKernel(actor),
		req.Msg.GetInteractionId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteInteractionResponse{Deleted: deleted}), nil
}

// CreateOauthSession creates one hashed provider session capability.
func (h *OauthServerHandler) CreateOauthSession(
	ctx context.Context,
	req *connect.Request[identityv1.CreateOauthSessionRequest],
) (*connect.Response[identityv1.CreateOauthSessionResponse], error) {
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
	issue, err := h.service.CreateOAuthSession(ctx, oauthServerActorFromKernel(actor),
		app.CreateOAuthSessionInput{
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthSession(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateOauthSessionResponse{
		SessionId: issue.SessionID,
		Record:    rec,
	}), nil
}

// GetOauthSession returns one unexpired session owned by the actor.
func (h *OauthServerHandler) GetOauthSession(
	ctx context.Context,
	req *connect.Request[identityv1.GetOauthSessionRequest],
) (*connect.Response[identityv1.GetOauthSessionResponse], error) {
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
	rec, err := h.service.GetOAuthSession(ctx, oauthServerActorFromKernel(actor), req.Msg.GetSessionId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthSession(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetOauthSessionResponse{Record: mapped}), nil
}

// UpdateOauthSession replaces one session's data and expiry.
func (h *OauthServerHandler) UpdateOauthSession(
	ctx context.Context,
	req *connect.Request[identityv1.UpdateOauthSessionRequest],
) (*connect.Response[identityv1.UpdateOauthSessionResponse], error) {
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
	rec, err := h.service.UpdateOAuthSession(ctx, oauthServerActorFromKernel(actor),
		msg.GetSessionId(), app.UpdateOAuthSessionInput{
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthSession(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateOauthSessionResponse{Record: mapped}), nil
}

// ListOauthSessions lists the actor's sessions.
func (h *OauthServerHandler) ListOauthSessions(
	ctx context.Context,
	req *connect.Request[identityv1.ListOauthSessionsRequest],
) (*connect.Response[identityv1.ListOauthSessionsResponse], error) {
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
	records, err := h.service.ListOAuthSessions(ctx, oauthServerActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.OauthSession, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoOauthSession(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListOauthSessionsResponse{Items: items}), nil
}

// DeleteOauthSession deletes one session owned by the actor.
func (h *OauthServerHandler) DeleteOauthSession(
	ctx context.Context,
	req *connect.Request[identityv1.DeleteOauthSessionRequest],
) (*connect.Response[identityv1.DeleteOauthSessionResponse], error) {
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
	deleted, err := h.service.DeleteOAuthSession(ctx, oauthServerActorFromKernel(actor),
		req.Msg.GetSessionId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteOauthSessionResponse{Deleted: deleted}), nil
}

// CreateDeviceCode creates one hashed device_code/user_code pair.
func (h *OauthServerHandler) CreateDeviceCode(
	ctx context.Context,
	req *connect.Request[identityv1.CreateDeviceCodeRequest],
) (*connect.Response[identityv1.CreateDeviceCodeResponse], error) {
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
	issue, err := h.service.CreateDeviceCode(ctx, oauthServerActorFromKernel(actor),
		app.CreateOAuthDeviceCodeInput{
			ClientID:  msg.GetClientId(),
			GrantID:   msg.GetGrantId(),
			Data:      fromProtoStruct(msg.GetData()),
			ExpiresAt: expiresAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	rec, err := toProtoOauthDeviceCode(*issue.Record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateDeviceCodeResponse{
		DeviceCode: issue.DeviceCode,
		UserCode:   issue.UserCode,
		Record:     rec,
	}), nil
}

// PollDeviceCode reports the derived lifecycle state of one device code.
func (h *OauthServerHandler) PollDeviceCode(
	ctx context.Context,
	req *connect.Request[identityv1.PollDeviceCodeRequest],
) (*connect.Response[identityv1.PollDeviceCodeResponse], error) {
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
	rec, status, err := h.service.PollDeviceCode(ctx, oauthServerActorFromKernel(actor),
		msg.GetDeviceCode(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mappedStatus, err := toProtoOAuthDeviceCodeStatus(status)
	if err != nil {
		return nil, internalError()
	}
	mapped, err := toProtoOauthDeviceCode(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.PollDeviceCodeResponse{
		Status: mappedStatus,
		Record: mapped,
	}), nil
}

// ApproveDeviceCode binds one pending device code to the actor by user_code.
func (h *OauthServerHandler) ApproveDeviceCode(
	ctx context.Context,
	req *connect.Request[identityv1.ApproveDeviceCodeRequest],
) (*connect.Response[identityv1.ApproveDeviceCodeResponse], error) {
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
	rec, err := h.service.ApproveDeviceCode(ctx, oauthServerActorFromKernel(actor), req.Msg.GetUserCode())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthDeviceCode(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ApproveDeviceCodeResponse{Record: mapped}), nil
}

// DenyDeviceCode consumes one pending device code without binding a user.
func (h *OauthServerHandler) DenyDeviceCode(
	ctx context.Context,
	req *connect.Request[identityv1.DenyDeviceCodeRequest],
) (*connect.Response[identityv1.DenyDeviceCodeResponse], error) {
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
	rec, err := h.service.DenyDeviceCode(ctx, oauthServerActorFromKernel(actor), req.Msg.GetUserCode())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthDeviceCode(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.DenyDeviceCodeResponse{Record: mapped}), nil
}

// ConsumeDeviceCode consumes one approved unexpired device code.
func (h *OauthServerHandler) ConsumeDeviceCode(
	ctx context.Context,
	req *connect.Request[identityv1.ConsumeDeviceCodeRequest],
) (*connect.Response[identityv1.ConsumeDeviceCodeResponse], error) {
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
	rec, err := h.service.ConsumeDeviceCode(ctx, oauthServerActorFromKernel(actor),
		msg.GetDeviceCode(), msg.GetClientId())
	if err != nil {
		return nil, mapAppError(err)
	}
	mapped, err := toProtoOauthDeviceCode(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ConsumeDeviceCodeResponse{Record: mapped}), nil
}

// CleanupExpiredOAuthArtifacts deletes expired authorization-server artifacts
// for the caller user and workspace scope.
func (h *OauthServerHandler) CleanupExpiredOAuthArtifacts(
	ctx context.Context,
	req *connect.Request[identityv1.CleanupExpiredOAuthArtifactsRequest],
) (*connect.Response[identityv1.CleanupExpiredOAuthArtifactsResponse], error) {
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
	result, err := h.service.CleanupExpiredOAuthArtifacts(ctx, oauthServerActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	if result == nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CleanupExpiredOAuthArtifactsResponse{
		AuthorizationCodesDeleted: result.AuthorizationCodesDeleted,
		AccessTokensDeleted:       result.AccessTokensDeleted,
		RefreshTokensDeleted:      result.RefreshTokensDeleted,
		GrantsDeleted:             result.GrantsDeleted,
		ConsentsDeleted:           result.ConsentsDeleted,
		InteractionsDeleted:       result.InteractionsDeleted,
		SessionsDeleted:           result.SessionsDeleted,
		DeviceCodesDeleted:        result.DeviceCodesDeleted,
		TotalDeleted:              result.TotalDeleted,
	}), nil
}
