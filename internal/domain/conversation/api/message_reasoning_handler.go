package api

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) GetReasonings(ctx context.Context, req *connect.Request[conversationv1.GetReasoningsRequest]) (*connect.Response[conversationv1.GetReasoningsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if len(req.Msg.GetMessageIds()) == 0 || len(req.Msg.GetMessageIds()) > 500 {
		return nil, invalidArgument("message_ids must contain 1..500 items")
	}
	reasonings, err := h.messageService(actor).FindReasonings(ctx, req.Msg.GetMessageIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make(map[string]*structpb.Value, len(reasonings))
	for id, value := range reasonings {
		protoValue, err := toProtoValue(value)
		if err != nil {
			return nil, internalError()
		}
		mapped[id] = protoValue
	}
	return connect.NewResponse(&conversationv1.GetReasoningsResponse{Reasonings: mapped}), nil
}
