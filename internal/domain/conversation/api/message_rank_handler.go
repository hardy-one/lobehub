package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) RankModels(ctx context.Context, req *connect.Request[conversationv1.RankModelsRequest]) (*connect.Response[conversationv1.RankModelsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	limit := 0
	if req.Msg.Limit != nil {
		limit = int(*req.Msg.Limit)
		if limit < 1 || limit > 100 {
			return nil, invalidArgument("limit must be between 1 and 100")
		}
	}
	items, err := h.messageService(actor).RankModels(ctx, limit)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make([]*conversationv1.ModelRankItem, len(items))
	for index, item := range items {
		mapped[index] = &conversationv1.ModelRankItem{Id: item.ID, Count: item.Count}
	}
	return connect.NewResponse(&conversationv1.RankModelsResponse{Items: mapped}), nil
}
