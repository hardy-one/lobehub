package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func taskCommentRecordToProto(rec *store.TaskCommentRecord) (*workspacev1.TaskComment, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task comment record")
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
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
	return &workspacev1.TaskComment{
		Id:            rec.ID,
		TaskId:        rec.TaskID,
		UserId:        rec.UserID,
		AuthorUserId:  optionalString(rec.AuthorUserID),
		AuthorAgentId: optionalString(rec.AuthorAgentID),
		Content:       rec.Content,
		EditorData:    editorData,
		BriefId:       optionalString(rec.BriefID),
		TopicId:       optionalString(rec.TopicID),
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
		WorkspaceId:   optionalString(rec.WorkspaceID),
		Visibility:    visibility,
	}, nil
}

func taskActivityRecordToProto(rec *store.TaskActivityRecord) (*workspacev1.TaskActivity, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task activity record")
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	payload, err := toProtoValue(rec.Payload)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.TaskActivity{
		Id:           rec.ID,
		TaskId:       rec.TaskID,
		UserId:       rec.UserID,
		WorkspaceId:  optionalString(rec.WorkspaceID),
		ActorUserId:  optionalString(rec.ActorUserID),
		ActorAgentId: optionalString(rec.ActorAgentID),
		Type:         rec.Type,
		Payload:      payload,
		Visibility:   visibility,
		CreatedAt:    createdAt,
	}, nil
}
