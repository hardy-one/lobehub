package api

import (
	"context"

	"connectrpc.com/connect"
	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) GetTopicPreviews(ctx context.Context, req *connect.Request[conversationv1.GetTopicPreviewsRequest]) (*connect.Response[conversationv1.GetTopicPreviewsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if len(req.Msg.GetTopicIds()) == 0 || len(req.Msg.GetTopicIds()) > 5 {
		return nil, invalidArgument("topic_ids must contain 1..5 items")
	}
	err = h.messageService(actor).GetTopicPreviews(ctx, copyString(req.Msg.AgentId), copyString(req.Msg.GroupId), req.Msg.GetTopicIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetTopicPreviewsResponse{}), nil
}
