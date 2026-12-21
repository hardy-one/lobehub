package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func (h *MessageHandler) SearchByKeyword(ctx context.Context, req *connect.Request[conversationv1.SearchByKeywordRequest]) (*connect.Response[conversationv1.SearchByKeywordResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	params := store.MessageKeywordSearchParams{
		Keyword:                req.Msg.GetKeywords(),
		Exact:                  req.Msg.GetExact(),
		IncludeAutomatedPrompt: req.Msg.GetIncludeAutomatedPrompts(),
		Roles:                  req.Msg.GetRoles(),
		AgentID:                copyString(req.Msg.AgentId),
		TopicID:                copyString(req.Msg.TopicId),
	}
	if req.Msg.StartDate != nil {
		parsed, err := protoTimestampToTime(req.Msg.StartDate, "start_date", true)
		if err != nil {
			return nil, err
		}
		params.StartDate = parsed
	}
	if req.Msg.EndDate != nil {
		parsed, err := protoTimestampToTime(req.Msg.EndDate, "end_date", true)
		if err != nil {
			return nil, err
		}
		params.EndDate = parsed
	}
	if req.Msg.Limit != nil {
		if *req.Msg.Limit < 1 || *req.Msg.Limit > 100 {
			return nil, invalidArgument("limit must be between 1 and 100")
		}
		params.Limit = int(*req.Msg.Limit)
	}
	if req.Msg.Offset != nil {
		if *req.Msg.Offset < 0 {
			return nil, invalidArgument("offset must be non-negative")
		}
		params.Offset = int(*req.Msg.Offset)
	}
	result, err := h.messageService(actor).SearchByKeyword(ctx, params)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	items := make([]*conversationv1.SearchByKeywordItem, len(result.Items))
	for index, item := range result.Items {
		createdAt, err := toProtoTimestamp(item.CreatedAt)
		if err != nil {
			return nil, internalError()
		}
		items[index] = &conversationv1.SearchByKeywordItem{
			Id:            item.ID,
			Role:          item.Role,
			Content:       copyString(item.Content),
			Snippet:       item.Snippet,
			ContentLength: item.ContentLength,
			TopicId:       copyString(item.TopicID),
			TopicTitle:    copyString(item.TopicTitle),
			AgentId:       copyString(item.AgentID),
			GroupId:       copyString(item.GroupID),
			ThreadId:      copyString(item.ThreadID),
			CreatedAt:     createdAt,
		}
	}
	return connect.NewResponse(&conversationv1.SearchByKeywordResponse{
		Items:     items,
		HasMore:   result.HasMore,
		Truncated: result.Truncated,
	}), nil
}
