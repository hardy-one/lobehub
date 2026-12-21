package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) GetMessageOrigin(ctx context.Context, req *connect.Request[conversationv1.GetMessageOriginRequest]) (*connect.Response[conversationv1.GetMessageOriginResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	rec, err := h.messageService(actor).GetMessageOrigin(ctx, id)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if rec == nil {
		return connect.NewResponse(&conversationv1.GetMessageOriginResponse{Found: false}), nil
	}
	var agentSender any
	if rec.Metadata != nil {
		agentSender = rec.Metadata["agentSender"]
	}
	senderValue, err := toProtoValue(agentSender)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessageOriginResponse{
		Found:       true,
		Id:          rec.ID,
		Role:        rec.Role,
		TopicId:     copyString(rec.TopicID),
		ThreadId:    copyString(rec.ThreadID),
		AgentId:     copyString(rec.AgentID),
		AgentSender: senderValue,
	}), nil
}
