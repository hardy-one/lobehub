package api

import (
	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messageGroupToProto(group *store.MessageGroupRecord) (*conversationv1.MessageGroup, error) {
	if group == nil {
		return nil, nil
	}
	accessedAt, err := toProtoTimestamp(group.AccessedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(group.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(group.UpdatedAt)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(group.EditorData)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(group.Metadata)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MessageGroup{
		Id:              group.ID,
		TopicId:         copyString(group.TopicID),
		UserId:          group.UserID,
		ParentGroupId:   copyString(group.ParentGroupID),
		ParentMessageId: copyString(group.ParentMessageID),
		Title:           copyString(group.Title),
		Description:     copyString(group.Description),
		ClientId:        copyString(group.ClientID),
		Type:            copyString(group.Type),
		Content:         copyString(group.Content),
		EditorData:      editorData,
		Metadata:        metadata,
		WorkspaceId:     copyString(group.WorkspaceID),
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func messageTranslateToProto(translate *store.MessageTranslateRecord) *conversationv1.MessageTranslate {
	if translate == nil {
		return nil
	}
	return &conversationv1.MessageTranslate{
		Id:          translate.ID,
		Content:     copyString(translate.Content),
		From:        copyString(translate.From),
		To:          copyString(translate.To),
		UserId:      translate.UserID,
		ClientId:    copyString(translate.ClientID),
		WorkspaceId: copyString(translate.WorkspaceID),
	}
}

func messageTTSToProto(tts *store.MessageTTSRecord) *conversationv1.MessageTTS {
	if tts == nil {
		return nil
	}
	return &conversationv1.MessageTTS{
		Id:          tts.ID,
		ContentMd5:  copyString(tts.ContentMD5),
		FileId:      copyString(tts.FileID),
		Voice:       copyString(tts.Voice),
		UserId:      tts.UserID,
		ClientId:    copyString(tts.ClientID),
		WorkspaceId: copyString(tts.WorkspaceID),
	}
}

// end group mapping
