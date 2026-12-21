package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
)

func (h *MessageHandler) UpdateTTS(ctx context.Context, req *connect.Request[conversationv1.UpdateTTSRequest]) (*connect.Response[conversationv1.UpdateTTSResponse], error) {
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
	patch := app.TTSPatch{
		ContentMD5: copyString(req.Msg.ContentMd5),
		File:       copyString(req.Msg.File),
		Voice:      copyString(req.Msg.Voice),
		Clear:      req.Msg.GetClear(),
	}
	if err := h.messageService(actor).UpdateTTS(ctx, id, patch); err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.UpdateTTSResponse{}), nil
}
