package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func queryTopicFeedItemToProto(
	item store.QueryTopicFeedItem,
) (*conversationv1.QueryTopicsItem, error) {
	topic, err := topicRecordToProto(item.Topic)
	if err != nil {
		return nil, err
	}
	out := &conversationv1.QueryTopicsItem{
		Topic:                topic,
		LastAssistantMessage: copyString(item.LastAssistantMessage),
		ParentVisibility:     copyString(item.ParentVisibility),
	}
	if item.RunStartedAt != nil {
		ts := timestamppb.New(*item.RunStartedAt)
		if err := ts.CheckValid(); err != nil {
			return nil, fmt.Errorf("invalid run started timestamp: %w", err)
		}
		out.RunStartedAt = ts
	}
	return out, nil
}

func queryTopicFeedItemsToProto(
	items []store.QueryTopicFeedItem,
) ([]*conversationv1.QueryTopicsItem, error) {
	out := make([]*conversationv1.QueryTopicsItem, 0, len(items))
	for _, item := range items {
		mapped, err := queryTopicFeedItemToProto(item)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func topicRankItemToProto(item store.TopicRankItem) *conversationv1.TopicRankItem {
	return &conversationv1.TopicRankItem{
		Id:      item.ID,
		Title:   copyString(item.Title),
		AgentId: copyString(item.AgentID),
		Count:   item.Count,
	}
}

func topicRankItemsToProto(items []store.TopicRankItem) []*conversationv1.TopicRankItem {
	out := make([]*conversationv1.TopicRankItem, 0, len(items))
	for _, item := range items {
		out = append(out, topicRankItemToProto(item))
	}
	return out
}

func recentTopicToProto(item store.RecentTopic) (*conversationv1.RecentTopic, error) {
	updatedAt := timestamppb.New(item.UpdatedAt)
	if err := updatedAt.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid recent topic timestamp: %w", err)
	}
	out := &conversationv1.RecentTopic{
		Id:        item.ID,
		Title:     copyString(item.Title),
		Type:      item.Type,
		UpdatedAt: updatedAt,
	}
	if item.Agent != nil {
		out.Agent = &conversationv1.RecentTopicAgent{
			Id:              item.Agent.ID,
			Title:           copyString(item.Agent.Title),
			Avatar:          copyString(item.Agent.Avatar),
			BackgroundColor: copyString(item.Agent.BackgroundColor),
		}
	}
	if item.Group != nil {
		members := make([]*conversationv1.RecentTopicGroupMember, 0, len(item.Group.Members))
		for _, member := range item.Group.Members {
			members = append(members, &conversationv1.RecentTopicGroupMember{
				Avatar:          copyString(member.Avatar),
				BackgroundColor: copyString(member.BackgroundColor),
			})
		}
		out.Group = &conversationv1.RecentTopicGroup{
			Id:      item.Group.ID,
			Title:   copyString(item.Group.Title),
			Members: members,
		}
	}
	return out, nil
}

func recentTopicsToProto(items []store.RecentTopic) ([]*conversationv1.RecentTopic, error) {
	out := make([]*conversationv1.RecentTopic, 0, len(items))
	for _, item := range items {
		mapped, err := recentTopicToProto(item)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func transcriptMessageToProto(message store.TranscriptMessage) (*conversationv1.TopicTranscriptMessage, error) {
	createdAt := timestamppb.New(message.CreatedAt)
	if err := createdAt.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid transcript timestamp: %w", err)
	}
	metadata, err := toProtoStruct(message.Metadata)
	if err != nil {
		return nil, err
	}
	usage, err := toProtoStruct(message.Usage)
	if err != nil {
		return nil, err
	}
	errorValue, err := toProtoValue(message.Error)
	if err != nil {
		return nil, err
	}
	reasoning, err := toProtoValue(message.Reasoning)
	if err != nil {
		return nil, err
	}
	tools, err := toProtoValue(message.Tools)
	if err != nil {
		return nil, err
	}
	pluginError, err := toProtoValue(message.PluginError)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicTranscriptMessage{
		Id:             message.ID,
		Role:           message.Role,
		Content:        copyString(message.Content),
		AgentId:        copyString(message.AgentID),
		Error:          errorValue,
		Metadata:       metadata,
		Model:          copyString(message.Model),
		Provider:       copyString(message.Provider),
		Reasoning:      reasoning,
		Tools:          tools,
		Usage:          usage,
		MessageGroupId: copyString(message.MessageGroupID),
		ParentId:       copyString(message.ParentID),
		ThreadId:       copyString(message.ThreadID),
		ToolCallId:     copyString(message.ToolCallID),
		PluginError:    pluginError,
		CreatedAt:      createdAt,
	}, nil
}

func transcriptMessagesToProto(items []store.TranscriptMessage) ([]*conversationv1.TopicTranscriptMessage, error) {
	out := make([]*conversationv1.TopicTranscriptMessage, 0, len(items))
	for _, item := range items {
		mapped, err := transcriptMessageToProto(item)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func ownedWorktreeToProto(entry *core.OwnedWorktree) *conversationv1.OwnedWorktree {
	if entry == nil {
		return nil
	}
	out := &conversationv1.OwnedWorktree{
		Branch:     copyString(entry.Branch),
		CreatedAt:  entry.CreatedAt,
		DeviceId:   copyString(entry.DeviceID),
		OwnerNonce: copyString(entry.OwnerNonce),
		OwnerToken: copyString(entry.OwnerToken),
		Path:       entry.Path,
		SourcePath: entry.SourcePath,
	}
	if entry.Cleanup != nil {
		cleanup := &conversationv1.OwnedWorktreeCleanup{
			At:      entry.Cleanup.At,
			Reason:  copyString(entry.Cleanup.Reason),
			State:   entry.Cleanup.State,
			Trigger: copyString(entry.Cleanup.Trigger),
		}
		if entry.Cleanup.DirtyFiles != nil {
			dirty := int32(*entry.Cleanup.DirtyFiles)
			cleanup.DirtyFiles = &dirty
		}
		out.Cleanup = cleanup
	}
	return out
}

func worktreeRestoreResultToProto(
	result store.WorktreeRestoreResult,
) *conversationv1.OwnedWorktreeRestoreResult {
	return &conversationv1.OwnedWorktreeRestoreResult{
		Branch:  copyString(result.Branch),
		Error:   copyString(result.Error),
		Outcome: result.Outcome,
	}
}

func worktreeReceiptToProto(receipt *app.WorktreeReceipt) *conversationv1.WorktreeReceipt {
	if receipt == nil {
		return nil
	}
	return &conversationv1.WorktreeReceipt{
		Nonce: receipt.Nonce,
		Token: receipt.Token,
	}
}
func structMap(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}
