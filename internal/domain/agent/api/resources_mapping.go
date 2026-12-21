package api

import (
	"fmt"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func optionalStringFromResourceNullable(value *agentv1.ResourceNullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(value.Value)
}

func optionalRequiredStringFromResourceNullable(
	value *agentv1.ResourceNullableString,
) store.Optional[string] {
	if value == nil {
		return store.Optional[string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[string]()
	}
	return store.SetOptional(*value.Value)
}
func optionalValueFromResourceNullable(value *agentv1.ResourceNullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[any]()
	}
	return store.SetOptional[any](value.Value.AsInterface())
}

func optionalMapFromResourceNullable(
	value *agentv1.ResourceNullableValue,
	field string,
) (store.Optional[map[string]any], error) {
	if value == nil {
		return store.Optional[map[string]any]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any](), nil
	}
	object, ok := value.Value.AsInterface().(map[string]any)
	if !ok {
		return store.Optional[map[string]any]{}, invalidArgument(field + " must be a JSON object")
	}
	return store.SetOptional(object), nil
}

func optionalInt32ToInt(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

func toProtoAgentDocument(rec *store.AgentDocumentRecord) (*agentv1.AgentDocument, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent document record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	documentCreatedAt, err := toProtoTimestamp(rec.DocumentCreatedAt)
	if err != nil {
		return nil, err
	}
	documentUpdatedAt, err := toProtoTimestamp(rec.DocumentUpdatedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	policy, err := toProtoValue(rec.Policy)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	title := ""
	if rec.Title != nil && *rec.Title != "" {
		title = *rec.Title
	} else if rec.Filename != nil {
		title = *rec.Filename
	}
	filename := ""
	if rec.Filename != nil {
		filename = *rec.Filename
	}
	return &agentv1.AgentDocument{
		Id:                 rec.ID,
		UserId:             rec.UserID,
		WorkspaceId:        rec.WorkspaceID,
		AgentId:            rec.AgentID,
		DocumentId:         rec.DocumentID,
		TemplateId:         rec.TemplateID,
		AccessSelf:         int32(rec.AccessSelf),
		AccessShared:       int32(rec.AccessShared),
		AccessPublic:       int32(rec.AccessPublic),
		PolicyLoad:         rec.PolicyLoad,
		Policy:             policy,
		PolicyLoadPosition: rec.PolicyLoadPos,
		PolicyLoadFormat:   rec.PolicyLoadFormat,
		PolicyLoadRule:     rec.PolicyLoadRule,
		DeletedAt:          deletedAt,
		DeletedByUserId:    rec.DeletedByUserID,
		DeletedByAgentId:   rec.DeletedByAgentID,
		DeleteReason:       rec.DeleteReason,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		Title:              title,
		Filename:           filename,
		Description:        rec.Description,
		FileType:           rec.FileType,
		SourceType:         rec.SourceType,
		Source:             rec.Source,
		FileId:             rec.FileID,
		ParentId:           rec.ParentID,
		Metadata:           metadata,
		Content:            rec.Content,
		EditorData:         editorData,
		DocumentCreatedAt:  documentCreatedAt,
		DocumentUpdatedAt:  documentUpdatedAt,
	}, nil
}

func toProtoAgentShare(rec *store.AgentShareRecord) (*agentv1.AgentShare, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent share record")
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
	config, err := toProtoStruct(rec.ShareConfig)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentShare{
		Id:            rec.ID,
		AgentId:       rec.AgentID,
		Visibility:    rec.Visibility,
		ShareConfig:   config,
		UserViewCount: int32(rec.UserViewCount),
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}

func toProtoAgentShareGrant(rec *store.AgentShareGrantRecord) (*agentv1.AgentShareGrant, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent share grant record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	source, err := toProtoStruct(rec.Source)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentShareGrant{
		Id:        rec.ID,
		ShareId:   rec.ShareID,
		UserId:    rec.UserID,
		Source:    source,
		RevokedAt: revokedAt,
		CreatedAt: createdAt,
	}, nil
}

func toProtoAgentLabel(rec *store.AgentLabelRecord) (*agentv1.AgentLabel, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent label record")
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
	return &agentv1.AgentLabel{
		Id:          rec.ID,
		Name:        rec.Name,
		Description: rec.Description,
		Color:       rec.Color,
		Archived:    rec.Archived,
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		UsageCount:  int32(rec.UsageCount),
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func toProtoAgentLabelAssignment(
	rec *store.AgentLabelAssignmentRecord,
) (*agentv1.AgentLabelAssignment, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent label assignment record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentLabelAssignment{
		Id:          rec.ID,
		LabelId:     rec.LabelID,
		AgentId:     rec.AgentID,
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}
