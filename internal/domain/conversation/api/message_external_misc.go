package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
)

func (h *MessageHandler) AssertToolDispatch(ctx context.Context, req *connect.Request[conversationv1.AssertToolDispatchRequest]) (*connect.Response[conversationv1.AssertToolDispatchResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	input := app.ToolDispatchInput{
		AgentID:            strings.TrimSpace(req.Msg.GetAgentId()),
		TopicID:            copyString(req.Msg.TopicId),
		Identifier:         strings.TrimSpace(req.Msg.GetIdentifier()),
		APIName:            strings.TrimSpace(req.Msg.GetApiName()),
		CredentialKeys:     req.Msg.GetCredentialKeys(),
		ExpectedDeviceID:   copyString(req.Msg.ExpectedDeviceId),
		AssistantMessageID: copyString(req.Msg.AssistantMessageId),
	}
	if input.AgentID == "" || input.Identifier == "" || input.APIName == "" {
		return nil, invalidArgument("agent_id, identifier and api_name are required")
	}
	if err := h.messageService(actor).AssertToolDispatch(ctx, input); err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.AssertToolDispatchResponse{Ok: true}), nil
}
