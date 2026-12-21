package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) CountByTopic(ctx context.Context, req *connect.Request[conversationv1.CountByTopicRequest]) (*connect.Response[conversationv1.CountByTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.messageService(actor).CountByTopic(ctx, messageAnalyticsFiltersFromProto(req.Msg.Filters))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make([]*conversationv1.TopicMessageCount, len(items))
	for index, item := range items {
		mapped[index] = &conversationv1.TopicMessageCount{TopicId: item.TopicID, Count: item.Count}
	}
	return connect.NewResponse(&conversationv1.CountByTopicResponse{Items: mapped}), nil
}
