package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func (h *MessageHandler) GetInterventionSnapshot(ctx context.Context, req *connect.Request[conversationv1.GetInterventionSnapshotRequest]) (*connect.Response[conversationv1.GetInterventionSnapshotResponse], error) {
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
	if len(req.Msg.GetMessageIds()) == 0 || len(req.Msg.GetMessageIds()) > 50 {
		return nil, invalidArgument("message_ids must contain 1..50 items")
	}
	revision, entries, err := h.messageService(actor).GetInterventionSnapshot(ctx, topicID, req.Msg.GetMessageIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make([]*conversationv1.InterventionStatusEntry, len(entries))
	for index, entry := range entries {
		mapped[index] = &conversationv1.InterventionStatusEntry{Id: entry.ID, Status: copyString(entry.Status)}
	}
	return connect.NewResponse(&conversationv1.GetInterventionSnapshotResponse{
		Revision: revision,
		Statuses: mapped,
	}), nil
}
