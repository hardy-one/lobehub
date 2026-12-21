package api

import (
	"context"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) CountWords(ctx context.Context, req *connect.Request[conversationv1.CountWordsRequest]) (*connect.Response[conversationv1.CountWordsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	count, err := h.messageService(actor).CountWords(
		ctx, copyString(req.Msg.StartDate), copyString(req.Msg.EndDate),
		copyString(req.Msg.RangeStart), copyString(req.Msg.RangeEnd),
	)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CountWordsResponse{Count: count}), nil
}
