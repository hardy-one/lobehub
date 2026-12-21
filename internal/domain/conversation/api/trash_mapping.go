package api

import (
	"fmt"
	"strings"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func trashResourceTypeFromProto(
	value conversationv1.TrashResourceType,
) (string, error) {
	switch value {
	case conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC:
		return core.TrashResourceTypeTopic, nil
	case conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_MESSAGE:
		return core.TrashResourceTypeMessage, nil
	case conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD:
		return core.TrashResourceTypeThread, nil
	case conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT:
		return core.TrashResourceTypeTopicComment, nil
	case conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT:
		return core.TrashResourceTypeTopicDocument, nil
	default:
		return "", invalidArgument("resourceType must be a known conversation trash type")
	}
}

func trashResourceTypeToProto(value string) (conversationv1.TrashResourceType, error) {
	switch value {
	case core.TrashResourceTypeTopic:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, nil
	case core.TrashResourceTypeMessage:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_MESSAGE, nil
	case core.TrashResourceTypeThread:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD, nil
	case core.TrashResourceTypeTopicComment:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT, nil
	case core.TrashResourceTypeTopicDocument:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT, nil
	default:
		return conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_UNSPECIFIED,
			fmt.Errorf("unknown trash resource type %q", value)
	}
}

func trashResourceTypesFromProto(
	values []conversationv1.TrashResourceType,
) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		mapped, err := trashResourceTypeFromProto(value)
		if err != nil {
			return nil, err
		}
		result = append(result, mapped)
	}
	return result, nil
}

func trashCursorFromProto(cursor *conversationv1.TrashCursor) (*store.TrashCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	if cursor.GetDeletedAt() == nil {
		return nil, invalidArgument("cursor.deletedAt is required")
	}
	if err := cursor.GetDeletedAt().CheckValid(); err != nil {
		return nil, invalidArgument("cursor.deletedAt is invalid")
	}
	if strings.TrimSpace(cursor.GetId()) == "" {
		return nil, invalidArgument("cursor.id is required")
	}
	return &store.TrashCursor{
		DeletedAt: cursor.GetDeletedAt().AsTime(),
		ID:        cursor.GetId(),
	}, nil
}

func trashCursorToProto(cursor *store.TrashCursor) (*conversationv1.TrashCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	deletedAt, err := toProtoTimestamp(cursor.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TrashCursor{DeletedAt: deletedAt, Id: cursor.ID}, nil
}

func trashItemRecordToProto(rec *store.TrashItemRecord) (*conversationv1.TrashItem, error) {
	if rec == nil {
		return nil, nil
	}
	resourceType, err := trashResourceTypeToProto(rec.ResourceType)
	if err != nil {
		return nil, err
	}
	meta, err := toProtoStruct(rec.Meta)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.TrashItem{
		Id:              rec.ID,
		ResourceType:    resourceType,
		ResourceId:      rec.ResourceID,
		Title:           copyString(rec.Title),
		Meta:            meta,
		RootId:          copyString(rec.RootID),
		UserId:          rec.UserID,
		WorkspaceId:     copyString(rec.WorkspaceID),
		DeletedByUserId: copyString(rec.DeletedByUserID),
		DeletedAt:       deletedAt,
		ExpiresAt:       expiresAt,
		CreatedAt:       createdAt,
		ProjectId:       copyString(rec.ProjectID),
	}, nil
}

func trashItemsToProto(records []*store.TrashItemRecord) ([]*conversationv1.TrashItem, error) {
	items := make([]*conversationv1.TrashItem, 0, len(records))
	for _, rec := range records {
		item, err := trashItemRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}
