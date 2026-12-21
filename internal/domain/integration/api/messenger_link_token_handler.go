package api

import (
	"context"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
)

func toProtoMessengerLinkTokenPayload(
	payload *messengerlink.Payload,
) *integrationv1.MessengerLinkTokenPayload {
	if payload == nil {
		return nil
	}
	response := &integrationv1.MessengerLinkTokenPayload{
		CreatedAt:      payload.CreatedAt,
		Platform:       payload.Platform,
		PlatformUserId: payload.PlatformUserID,
	}
	if payload.PlatformUsername != "" {
		value := payload.PlatformUsername
		response.PlatformUsername = &value
	}
	if payload.TenantID != "" {
		value := payload.TenantID
		response.TenantId = &value
	}
	if payload.TenantName != "" {
		value := payload.TenantName
		response.TenantName = &value
	}
	return response
}

func toProtoMessengerLinkTokenConsumed(
	marker *messengerlink.ConsumedMarker,
) *integrationv1.MessengerLinkTokenConsumed {
	if marker == nil {
		return nil
	}
	response := &integrationv1.MessengerLinkTokenConsumed{
		ConsumedAt: marker.ConsumedAt,
		Platform:   marker.Platform,
	}
	if marker.TenantID != "" {
		value := marker.TenantID
		response.TenantId = &value
	}
	return response
}

// IssueMessengerLinkToken issues or reuses a one-shot link token.
func (h *MessengerAccountLinkHandler) IssueMessengerLinkToken(
	ctx context.Context,
	req *connect.Request[integrationv1.IssueMessengerLinkTokenRequest],
) (*connect.Response[integrationv1.IssueMessengerLinkTokenResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	token, payload, err := h.service.IssueMessengerLinkToken(
		ctx, appActor(actor), msg.GetPlatform(), msg.GetPlatformUserId(),
		msg.PlatformUsername, msg.TenantId, msg.TenantName,
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.IssueMessengerLinkTokenResponse{
		Token:   token,
		Payload: toProtoMessengerLinkTokenPayload(payload),
	}), nil
}

// PeekMessengerLinkToken returns a live payload or nil.
func (h *MessengerAccountLinkHandler) PeekMessengerLinkToken(
	ctx context.Context,
	req *connect.Request[integrationv1.PeekMessengerLinkTokenRequest],
) (*connect.Response[integrationv1.PeekMessengerLinkTokenResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	payload, err := h.service.PeekMessengerLinkToken(ctx, appActor(actor), req.Msg.GetToken())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.PeekMessengerLinkTokenResponse{
		Payload: toProtoMessengerLinkTokenPayload(payload),
	}), nil
}

// ConsumeMessengerLinkToken atomically consumes one link token.
func (h *MessengerAccountLinkHandler) ConsumeMessengerLinkToken(
	ctx context.Context,
	req *connect.Request[integrationv1.ConsumeMessengerLinkTokenRequest],
) (*connect.Response[integrationv1.ConsumeMessengerLinkTokenResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	payload, marker, err := h.service.ConsumeMessengerLinkToken(
		ctx, appActor(actor), req.Msg.GetToken(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.ConsumeMessengerLinkTokenResponse{
		Payload:  toProtoMessengerLinkTokenPayload(payload),
		Consumed: toProtoMessengerLinkTokenConsumed(marker),
	}), nil
}

// PeekConsumedMessengerLinkToken returns the post-consume marker.
func (h *MessengerAccountLinkHandler) PeekConsumedMessengerLinkToken(
	ctx context.Context,
	req *connect.Request[integrationv1.PeekConsumedMessengerLinkTokenRequest],
) (*connect.Response[integrationv1.PeekConsumedMessengerLinkTokenResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	marker, err := h.service.PeekConsumedMessengerLinkToken(
		ctx, appActor(actor), req.Msg.GetToken(),
	)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&integrationv1.PeekConsumedMessengerLinkTokenResponse{
		Consumed: toProtoMessengerLinkTokenConsumed(marker),
	}), nil
}
