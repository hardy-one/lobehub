package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

// UpdateMessageGroupMetadata merges metadata into one message_groups row.
func (h *MessageHandler) UpdateMessageGroupMetadata(ctx context.Context, req *connect.Request[conversationv1.UpdateMessageGroupMetadataRequest]) (*connect.Response[conversationv1.UpdateMessageGroupMetadataResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	groupID := strings.TrimSpace(req.Msg.GetMessageGroupId())
	if groupID == "" {
		return nil, invalidArgument("message_group_id is required")
	}
	if req.Msg.Metadata == nil {
		return nil, invalidArgument("metadata is required")
	}
	group, err := h.messageService(actor).UpdateMessageGroupMetadata(ctx, groupID, req.Msg.Metadata.AsMap())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped, err := messageGroupToProto(group)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMessageGroupMetadataResponse{MessageGroup: mapped}), nil
}

// CreateCompressionGroup creates a compression group and marks its members.
func (h *MessageHandler) CreateCompressionGroup(ctx context.Context, req *connect.Request[conversationv1.CreateCompressionGroupRequest]) (*connect.Response[conversationv1.CreateCompressionGroupResponse], error) {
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
	if len(req.Msg.GetMessageIds()) == 0 && len(req.Msg.GetSourceGroupIds()) == 0 {
		return nil, invalidArgument("message_ids or source_group_ids is required")
	}
	svc := h.messageService(actor)
	result, err := svc.CreateCompressionGroup(
		ctx, topicID, copyString(req.Msg.ThreadId),
		req.Msg.GetMessageIds(), req.Msg.GetSourceGroupIds(),
	)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, svc, result.MessagesToSummarize)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CreateCompressionGroupResponse{
		MessageGroupId:      result.MessageGroupID,
		ExistingSummary:     copyString(result.ExistingSummary),
		MessagesToSummarize: messages,
		Success:             true,
	}), nil
}

// FinalizeCompression updates the summary and supersedes source groups.
func (h *MessageHandler) FinalizeCompression(ctx context.Context, req *connect.Request[conversationv1.FinalizeCompressionRequest]) (*connect.Response[conversationv1.FinalizeCompressionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	groupID := strings.TrimSpace(req.Msg.GetMessageGroupId())
	content := req.Msg.GetContent()
	if topicID == "" || groupID == "" {
		return nil, invalidArgument("topic_id and message_group_id are required")
	}
	if strings.TrimSpace(content) == "" {
		return nil, invalidArgument("content is required")
	}
	result, err := h.messageService(actor).FinalizeCompression(
		ctx, topicID, copyString(req.Msg.ThreadId), groupID, content, req.Msg.GetSourceGroupIds(),
	)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	group, err := messageGroupToProto(result.Group)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.FinalizeCompressionResponse{MessageGroup: group, Success: true}), nil
}

// CancelCompression clears member links and deletes the group.
func (h *MessageHandler) CancelCompression(ctx context.Context, req *connect.Request[conversationv1.CancelCompressionRequest]) (*connect.Response[conversationv1.CancelCompressionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	groupID := strings.TrimSpace(req.Msg.GetMessageGroupId())
	if topicID == "" || groupID == "" {
		return nil, invalidArgument("topic_id and message_group_id are required")
	}
	if err := h.messageService(actor).CancelCompression(
		ctx, topicID, copyString(req.Msg.ThreadId), groupID,
	); err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CancelCompressionResponse{Success: true}), nil
}

// GetCompressedGroupMembers pages backwards through a compression group.
func (h *MessageHandler) GetCompressedGroupMembers(ctx context.Context, req *connect.Request[conversationv1.GetCompressedGroupMembersRequest]) (*connect.Response[conversationv1.GetCompressedGroupMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	groupID := strings.TrimSpace(req.Msg.GetGroupId())
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	untilID := strings.TrimSpace(req.Msg.GetUntilId())
	if groupID == "" || topicID == "" {
		return nil, invalidArgument("group_id and topic_id are required")
	}
	limit := 0
	if req.Msg.Limit != nil {
		limit = int(*req.Msg.Limit)
		if limit < 1 || limit > 300 {
			return nil, invalidArgument("limit must be between 1 and 300")
		}
	}
	if untilID == "" {
		return connect.NewResponse(&conversationv1.GetCompressedGroupMembersResponse{}), nil
	}
	svc := h.messageService(actor)
	records, nextUntilID, err := svc.GetCompressedGroupMembers(ctx, groupID, topicID, untilID, limit)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	messages, err := messageRecordsWithRelationsToProto(ctx, svc, records)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	return connect.NewResponse(&conversationv1.GetCompressedGroupMembersResponse{
		Messages:    messages,
		NextUntilId: copyString(nextUntilID),
	}), nil
}
