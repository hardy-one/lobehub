package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
)

func (h *MessageHandler) UpdateMessageRAG(ctx context.Context, req *connect.Request[conversationv1.UpdateMessageRAGRequest]) (*connect.Response[conversationv1.UpdateMessageRAGResponse], error) {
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
	if err := h.messageService(actor).UpdateMessageRAG(ctx, id, app.RAGPatch{
		RAGQueryID: req.Msg.GetRagQueryId(),
		ChunkIDs:   req.Msg.GetChunkIds(),
	}); err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.UpdateMessageRAGResponse{}), nil
}

func (h *MessageHandler) UpdateTranslate(ctx context.Context, req *connect.Request[conversationv1.UpdateTranslateRequest]) (*connect.Response[conversationv1.UpdateTranslateResponse], error) {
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
	if err := h.messageService(actor).UpdateTranslate(ctx, id, app.TranslatePatch{
		Content: copyString(req.Msg.Content),
		From:    copyString(req.Msg.From),
		To:      copyString(req.Msg.To),
		Clear:   req.Msg.GetClear(),
	}); err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.UpdateTranslateResponse{}), nil
}
