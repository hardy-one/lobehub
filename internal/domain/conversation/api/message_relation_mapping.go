package api

import (
	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messagePluginToProto(plugin *store.MessagePluginRecord) (*conversationv1.MessagePlugin, error) {
	if plugin == nil {
		return nil, nil
	}
	state, err := toProtoValue(plugin.State)
	if err != nil {
		return nil, err
	}
	errorValue, err := toProtoValue(plugin.Error)
	if err != nil {
		return nil, err
	}
	intervention, err := toProtoValue(plugin.Intervention)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MessagePlugin{
		Id:           plugin.ID,
		ToolCallId:   copyString(plugin.ToolCallID),
		Type:         copyString(plugin.Type),
		ApiName:      copyString(plugin.APIName),
		Arguments:    copyString(plugin.Arguments),
		Identifier:   copyString(plugin.Identifier),
		State:        state,
		Error:        errorValue,
		UserId:       plugin.UserID,
		ClientId:     copyString(plugin.ClientID),
		Intervention: intervention,
		WorkspaceId:  copyString(plugin.WorkspaceID),
	}, nil
}

func messageFileToProto(file *store.MessageFileRecord) (*conversationv1.MessageRelatedFile, error) {
	if file == nil {
		return nil, nil
	}
	metadata, err := toProtoValue(file.Metadata)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MessageRelatedFile{
		FileId:       file.FileID,
		MessageId:    file.MessageID,
		UserId:       file.UserID,
		WorkspaceId:  copyString(file.WorkspaceID),
		Name:         copyString(file.Name),
		FileType:     copyString(file.FileType),
		Size:         file.Size,
		Url:          copyString(file.URL),
		Metadata:     metadata,
		Inaccessible: file.Inaccessible,
	}, nil
}

func messageFilesToProto(files []store.MessageFileRecord) ([]*conversationv1.MessageRelatedFile, error) {
	mapped := make([]*conversationv1.MessageRelatedFile, len(files))
	for index := range files {
		item, err := messageFileToProto(&files[index])
		if err != nil {
			return nil, err
		}
		mapped[index] = item
	}
	return mapped, nil
}
