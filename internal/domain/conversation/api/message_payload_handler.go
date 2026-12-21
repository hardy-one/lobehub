package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) GetToolResultPayload(ctx context.Context, req *connect.Request[conversationv1.GetToolResultPayloadRequest]) (*connect.Response[conversationv1.GetToolResultPayloadResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	messageID := strings.TrimSpace(req.Msg.GetMessageId())
	if messageID == "" {
		return nil, invalidArgument("message_id is required")
	}
	items, err := h.messageService(actor).GetToolResultPayloads(ctx, []string{messageID})
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	if len(items) == 0 {
		return connect.NewResponse(&conversationv1.GetToolResultPayloadResponse{Found: false}), nil
	}
	state, err := toProtoValue(items[0].PluginState)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetToolResultPayloadResponse{
		Found:       true,
		Content:     items[0].Content,
		PluginState: state,
	}), nil
}

func (h *MessageHandler) GetToolResultPayloads(ctx context.Context, req *connect.Request[conversationv1.GetToolResultPayloadsRequest]) (*connect.Response[conversationv1.GetToolResultPayloadsResponse], error) {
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
	items, err := h.messageService(actor).GetToolResultPayloads(ctx, req.Msg.GetMessageIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make([]*conversationv1.ToolResultPayload, len(items))
	for index, item := range items {
		state, err := toProtoValue(item.PluginState)
		if err != nil {
			return nil, internalError()
		}
		mapped[index] = &conversationv1.ToolResultPayload{Id: item.ID, Content: item.Content, PluginState: state}
	}
	return connect.NewResponse(&conversationv1.GetToolResultPayloadsResponse{Items: mapped}), nil
}
