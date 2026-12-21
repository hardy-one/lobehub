package api

import (
	"fmt"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// topicCommentRecordToProto maps one store row to the API message. Moderated
// rows keep only their placeholder shape: content and editorData are redacted
// unless the row is no longer moderated (restore clears moderated_at).
func topicCommentRecordToProto(rec *store.TopicCommentRecord) (*conversationv1.TopicComment, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic comment record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	moderatedAt, err := toProtoOptionalTimestamp(rec.ModeratedAt)
	if err != nil {
		return nil, err
	}
	moderationExpiresAt, err := toProtoOptionalTimestamp(rec.ModerationExpiresAt)
	if err != nil {
		return nil, err
	}
	anchorPreview, err := toProtoStruct(rec.AnchorPreview)
	if err != nil {
		return nil, err
	}
	content := rec.Content
	editorDataRaw := rec.EditorData
	if rec.ModeratedAt != nil {
		content = ""
		editorDataRaw = nil
	}
	editorData, err := toProtoValue(editorDataRaw)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicComment{
		Id:                  rec.ID,
		TopicId:             rec.TopicID,
		MessageId:           copyString(rec.MessageID),
		ParentCommentId:     copyString(rec.ParentCommentID),
		AuthorUserId:        copyString(rec.AuthorUserID),
		WorkspaceId:         rec.WorkspaceID,
		Content:             content,
		EditorData:          editorData,
		ClientId:            rec.ClientID,
		AnchorPreview:       anchorPreview,
		DeletedAt:           deletedAt,
		ModeratedAt:         moderatedAt,
		ModerationExpiresAt: moderationExpiresAt,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
	}, nil
}

func topicCommentsToProto(records []*store.TopicCommentRecord) ([]*conversationv1.TopicComment, error) {
	items := make([]*conversationv1.TopicComment, 0, len(records))
	for _, rec := range records {
		item, err := topicCommentRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func topicCommentDeleteModeToProto(mode string) (conversationv1.TopicCommentDeleteMode, error) {
	switch mode {
	case "hard":
		return conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_HARD, nil
	case "soft":
		return conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_SOFT, nil
	case "moderated":
		return conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_MODERATED, nil
	default:
		return conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_UNSPECIFIED,
			fmt.Errorf("unsupported topic comment delete mode %q", mode)
	}
}
