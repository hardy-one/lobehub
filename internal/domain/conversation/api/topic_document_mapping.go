package api

import (
	"fmt"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func topicDocumentAssociationRecordToProto(
	rec *store.TopicDocumentAssociationRecord,
) (*conversationv1.TopicDocumentAssociation, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic document association record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicDocumentAssociation{
		DocumentId:  rec.DocumentID,
		TopicId:     rec.TopicID,
		UserId:      rec.UserID,
		WorkspaceId: copyString(rec.WorkspaceID),
		CreatedAt:   createdAt,
	}, nil
}

func topicDocumentRecordToProto(rec *store.TopicDocumentRecord) (*conversationv1.TopicDocument, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic document record")
	}
	metadata, err := toProtoStruct(rec.Metadata)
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
	associatedAt, err := toProtoTimestamp(rec.AssociatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TopicDocument{
		Id:             rec.ID,
		Title:          copyString(rec.Title),
		Content:        copyString(rec.Content),
		Description:    copyString(rec.Description),
		FileType:       rec.FileType,
		Metadata:       metadata,
		TotalCharCount: rec.TotalCharCount,
		TotalLineCount: rec.TotalLineCount,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		AssociatedAt:   associatedAt,
	}, nil
}
