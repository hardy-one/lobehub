package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) SearchInTopic(ctx context.Context, req *connect.Request[conversationv1.SearchInTopicRequest]) (*connect.Response[conversationv1.SearchInTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	if topicID == "" {
		return nil, invalidArgument("topic_id is required")
	}
	if len([]rune(req.Msg.GetKeyword())) > 200 {
		return nil, invalidArgument("keyword must be at most 200 characters")
	}
	limit := 0
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 1 || *req.Msg.Limit > 200 {
			return nil, invalidArgument("limit must be between 1 and 200")
		}
		limit = int(*req.Msg.Limit)
	}
	matches, err := h.messageService(actor).SearchInTopic(ctx, topicID, req.Msg.GetKeyword(), limit)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	items := make([]*conversationv1.TopicMessageSearchMatch, len(matches))
	for index, match := range matches {
		createdAt, err := toProtoTimestamp(match.CreatedAt)
		if err != nil {
			return nil, internalError()
		}
		items[index] = &conversationv1.TopicMessageSearchMatch{
			Id:         match.ID,
			Role:       match.Role,
			Content:    match.Content,
			Snippet:    match.Snippet,
			MatchCount: int32(match.MatchCount),
			CreatedAt:  createdAt,
		}
	}
	return connect.NewResponse(&conversationv1.SearchInTopicResponse{Items: items}), nil
}

func (h *MessageHandler) SearchMessages(ctx context.Context, req *connect.Request[conversationv1.SearchMessagesRequest]) (*connect.Response[conversationv1.SearchMessagesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	svc := h.messageService(actor)
	records, err := svc.SearchMessages(ctx, req.Msg.GetKeywords())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	items, err := messageRecordsWithRelationsToProto(ctx, svc, records)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.SearchMessagesResponse{Items: items}), nil
}
