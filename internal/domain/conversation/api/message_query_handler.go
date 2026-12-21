package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// GetMessagesByCursor returns one round-aligned mainline page.
func (h *MessageHandler) GetMessagesByCursor(ctx context.Context, req *connect.Request[conversationv1.GetMessagesByCursorRequest]) (*connect.Response[conversationv1.GetMessagesByCursorResponse], error) {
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
	cursor, err := messageCursorFromProto(req.Msg.Cursor)
	if err != nil {
		return nil, err
	}
	params := store.MessageCursorPageParams{
		TopicID:   topicID,
		GroupID:   copyString(req.Msg.GroupId),
		Direction: req.Msg.GetDirection(),
		Cursor:    cursor,
	}
	if req.Msg.RoundLimit != nil {
		if *req.Msg.RoundLimit < 1 || *req.Msg.RoundLimit > 1000 {
			return nil, invalidArgument("round_limit must be between 1 and 1000")
		}
		params.RoundLimit = int(*req.Msg.RoundLimit)
	}
	if req.Msg.CountBudget != nil {
		if *req.Msg.CountBudget < 1 || *req.Msg.CountBudget > 2000 {
			return nil, invalidArgument("count_budget must be between 1 and 2000")
		}
		params.CountBudget = int(*req.Msg.CountBudget)
	}
	svc := h.messageService(actor)
	result, err := svc.GetMessagesByCursor(ctx, params)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, svc, result.Messages)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	nextCursor, err := messageCursorToProto(result.NextCursor)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.GetMessagesByCursorResponse{
		Messages:   messages,
		HasMore:    result.HasMore,
		NextCursor: nextCursor,
		Direction:  result.Direction,
	}), nil
}
