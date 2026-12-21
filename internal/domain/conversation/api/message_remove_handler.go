package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

// RemoveMessageQuery deletes one message_queries row in caller scope.
func (h *MessageHandler) RemoveMessageQuery(ctx context.Context, req *connect.Request[conversationv1.RemoveMessageQueryRequest]) (*connect.Response[conversationv1.RemoveMessageQueryResponse], error) {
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
	deleted, err := h.messageService(actor).DeleteMessageQuery(ctx, id)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RemoveMessageQueryResponse{Deleted: deleted}), nil
}

// RemoveMessagesByAssistant hard-deletes visible messages for a resolved assistant context.
func (h *MessageHandler) RemoveMessagesByAssistant(ctx context.Context, req *connect.Request[conversationv1.RemoveMessagesByAssistantRequest]) (*connect.Response[conversationv1.RemoveMessagesByAssistantResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID := copyString(req.Msg.AgentId)
	sessionID := copyString(req.Msg.SessionId)
	topicID := copyString(req.Msg.TopicId)
	groupID := copyString(req.Msg.GroupId)
	if isBlankPtr(agentID) && isBlankPtr(sessionID) && isBlankPtr(topicID) && isBlankPtr(groupID) {
		return nil, invalidArgument("at least one filter is required")
	}
	deleted, err := h.messageService(actor).RemoveMessagesByAssistant(ctx, agentID, sessionID, topicID, groupID)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RemoveMessagesByAssistantResponse{Deleted: deleted}), nil
}

func isBlankPtr(value *string) bool {
	return value == nil || strings.TrimSpace(*value) == ""
}

// RemoveMessagesByGroup hard-deletes visible messages of a group/topic.
func (h *MessageHandler) RemoveMessagesByGroup(ctx context.Context, req *connect.Request[conversationv1.RemoveMessagesByGroupRequest]) (*connect.Response[conversationv1.RemoveMessagesByGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	groupID := strings.TrimSpace(req.Msg.GetGroupId())
	if groupID == "" {
		return nil, invalidArgument("group_id is required")
	}
	deleted, err := h.messageService(actor).RemoveMessagesByGroup(ctx, groupID, copyString(req.Msg.TopicId))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.RemoveMessagesByGroupResponse{Deleted: deleted}), nil
}
