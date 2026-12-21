package api

import (
	"fmt"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func workVisibilityToProto(visibility string) (workspacev1.WorkVisibility, error) {
	switch visibility {
	case "private":
		return workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE, nil
	case "public":
		return workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC, nil
	default:
		return workspacev1.WorkVisibility_WORK_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported work visibility %q", visibility)
	}
}

func workVisibilityFromProto(
	visibility workspacev1.WorkVisibility,
	allowUnspecified bool,
) (string, error) {
	switch visibility {
	case workspacev1.WorkVisibility_WORK_VISIBILITY_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("visibility must be private or public")
	case workspacev1.WorkVisibility_WORK_VISIBILITY_PRIVATE:
		return "private", nil
	case workspacev1.WorkVisibility_WORK_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("invalid work visibility")
	}
}

func workVersionChangeTypeToProto(value string) (workspacev1.WorkVersionChangeType, error) {
	switch value {
	case "created":
		return workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_CREATED, nil
	case "updated":
		return workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_UPDATED, nil
	default:
		return workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_UNSPECIFIED,
			fmt.Errorf("unsupported work version change type %q", value)
	}
}

func workVersionChangeTypeFromProto(
	value workspacev1.WorkVersionChangeType,
	allowUnspecified bool,
) (string, error) {
	switch value {
	case workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_UNSPECIFIED:
		if allowUnspecified {
			return "", nil
		}
		return "", invalidArgument("change type must be created or updated")
	case workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_CREATED:
		return "created", nil
	case workspacev1.WorkVersionChangeType_WORK_VERSION_CHANGE_TYPE_UPDATED:
		return "updated", nil
	default:
		return "", invalidArgument("invalid work version change type")
	}
}

func workRecordToProto(rec *store.WorkRecord) (*workspacev1.Work, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil work record")
	}
	visibility, err := workVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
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
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.Work{
		Id:               rec.ID,
		Type:             rec.Type,
		CurrentVersionId: copyString(rec.CurrentVersionID),
		ResourceType:     rec.ResourceType,
		ResourceId:       copyString(rec.ResourceID),
		Title:            copyString(rec.Title),
		Description:      copyString(rec.Description),
		Identifier:       copyString(rec.Identifier),
		Status:           copyString(rec.Status),
		Url:              copyString(rec.URL),
		ToolName:         rec.ToolName,
		ToolIdentifier:   rec.ToolIdentifier,
		OriginTopicId:    copyString(rec.OriginTopicID),
		OriginThreadId:   copyString(rec.OriginThreadID),
		OriginAgentId:    copyString(rec.OriginAgentID),
		UserId:           rec.UserID,
		WorkspaceId:      copyString(rec.WorkspaceID),
		Visibility:       visibility,
		Metadata:         metadata,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
		DeletedAt:        deletedAt,
		IsDeleted:        copyBool(rec.IsDeleted),
	}, nil
}

func workVersionRecordToProto(rec *store.WorkVersionRecord) (*workspacev1.WorkVersion, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil work version record")
	}
	changeType, err := workVersionChangeTypeToProto(rec.ChangeType)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	usage, err := toProtoStruct(rec.CumulativeUsage)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.WorkVersion{
		Id:              rec.ID,
		WorkId:          rec.WorkID,
		Version:         rec.Version,
		Title:           copyString(rec.Title),
		Description:     copyString(rec.Description),
		Content:         copyString(rec.Content),
		Identifier:      copyString(rec.Identifier),
		Status:          copyString(rec.Status),
		Url:             copyString(rec.URL),
		ChangeType:      changeType,
		ToolName:        rec.ToolName,
		ToolIdentifier:  rec.ToolIdentifier,
		TopicId:         copyString(rec.TopicID),
		ThreadId:        copyString(rec.ThreadID),
		MessageId:       copyString(rec.MessageID),
		RootOperationId: copyString(rec.RootOperationID),
		ToolCallId:      copyString(rec.ToolCallID),
		AgentId:         copyString(rec.AgentID),
		Metadata:        metadata,
		CumulativeCost:  copyString(rec.CumulativeCost),
		CumulativeUsage: usage,
		CreatedAt:       createdAt,
	}, nil
}

func projectWorkRecordToProto(rec *store.ProjectWorkRecord) (*workspacev1.ProjectWork, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil project work record")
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
	var work *workspacev1.Work
	if rec.Work != nil {
		work, err = workRecordToProto(rec.Work)
		if err != nil {
			return nil, err
		}
	}
	return &workspacev1.ProjectWork{
		Id:            rec.ID,
		ProjectId:     rec.ProjectID,
		WorkId:        rec.WorkID,
		AddedByUserId: copyString(rec.AddedByUserID),
		WorkspaceId:   copyString(rec.WorkspaceID),
		SortOrder:     rec.SortOrder,
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
		Work:          work,
	}, nil
}

func projectKnowledgeBaseRecordToProto(
	rec *store.ProjectKnowledgeBaseRecord,
) (*workspacev1.ProjectKnowledgeBase, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil project knowledge base record")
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
	return &workspacev1.ProjectKnowledgeBase{
		Id:              rec.ID,
		ProjectId:       rec.ProjectID,
		KnowledgeBaseId: rec.KnowledgeBaseID,
		AddedByUserId:   copyString(rec.AddedByUserID),
		WorkspaceId:     copyString(rec.WorkspaceID),
		Enabled:         rec.Enabled,
		SortOrder:       rec.SortOrder,
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func workNullableStringPatch(msg *workspacev1.NullableString) store.Optional[*string] {
	if msg == nil {
		return store.Optional[*string]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[*string]()
	}
	value := *msg.Value
	return store.SetOptional(&value)
}

func workNullableStructPatch(
	msg *workspacev1.WorkNullableStruct,
) store.Optional[map[string]any] {
	if msg == nil {
		return store.Optional[map[string]any]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(structFromProto(msg.Value))
}

func workOptionalInt32(value *int32) store.Optional[int32] {
	if value == nil {
		return store.Optional[int32]{}
	}
	return store.SetOptional(*value)
}

func workOptionalBool(value *bool) store.Optional[bool] {
	if value == nil {
		return store.Optional[bool]{}
	}
	return store.SetOptional(*value)
}
