package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) DiagnoseTopic(ctx context.Context, req *connect.Request[conversationv1.DiagnoseTopicRequest]) (*connect.Response[conversationv1.DiagnoseTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetTopicId()) == "" {
		return nil, invalidArgument("topic_id is required")
	}
	err = h.messageService(actor).DiagnoseTopic(ctx, copyString(req.Msg.AgentId), req.Msg.GetTopicId())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.DiagnoseTopicResponse{}), nil
}

func (h *MessageHandler) RepairTopic(ctx context.Context, req *connect.Request[conversationv1.RepairTopicRequest]) (*connect.Response[conversationv1.RepairTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil || strings.TrimSpace(req.Msg.GetTopicId()) == "" {
		return nil, invalidArgument("topic_id is required")
	}
	err = h.messageService(actor).RepairTopic(ctx, copyString(req.Msg.AgentId), req.Msg.GetTopicId())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RepairTopicResponse{}), nil
}
