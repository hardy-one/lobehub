package api

import (
	"fmt"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func topicShareVisibilityFromProto(value conversationv1.TopicShareVisibility) (string, error) {
	switch value {
	case conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE:
		return "private", nil
	case conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK:
		return "link", nil
	default:
		return "", invalidArgument("visibility must be private or link")
	}
}

func topicShareVisibilityRecordToProto(value string) (conversationv1.TopicShareVisibility, error) {
	switch value {
	case "private":
		return conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_PRIVATE, nil
	case "link":
		return conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_LINK, nil
	default:
		return conversationv1.TopicShareVisibility_TOPIC_SHARE_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported topic share visibility %q", value)
	}
}

func topicShareRecordToProto(rec *store.TopicShareRecord) (*conversationv1.TopicShare, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic share record")
	}
	visibility, err := topicShareVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicShare{
		Id:            rec.ID,
		TopicId:       rec.TopicID,
		UserId:        rec.UserID,
		Visibility:    visibility,
		PageViewCount: rec.PageViewCount,
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
		WorkspaceId:   copyString(rec.WorkspaceID),
	}, nil
}

func topicShareAccessRecordToProto(
	rec *store.TopicShareAccessRecord,
) (*conversationv1.TopicShareAccessMetadata, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic share access record")
	}
	visibility, err := topicShareVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicShareAccessMetadata{
		ShareId:       rec.ShareID,
		TopicId:       rec.TopicID,
		OwnerId:       rec.OwnerID,
		Visibility:    visibility,
		WorkspaceId:   copyString(rec.WorkspaceID),
		Title:         copyString(rec.Title),
		AgentId:       copyString(rec.AgentID),
		GroupId:       copyString(rec.GroupID),
		PageViewCount: rec.PageViewCount,
	}, nil
}
