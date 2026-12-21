package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func copyString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func toProtoValue(value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewValue(value)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	return converted, nil
}

func taskStatusToProto(status string) (workspacev1.TaskStatus, error) {
	switch status {
	case "backlog":
		return workspacev1.TaskStatus_TASK_STATUS_BACKLOG, nil
	case "running":
		return workspacev1.TaskStatus_TASK_STATUS_RUNNING, nil
	case "paused":
		return workspacev1.TaskStatus_TASK_STATUS_PAUSED, nil
	case "completed":
		return workspacev1.TaskStatus_TASK_STATUS_COMPLETED, nil
	case "failed":
		return workspacev1.TaskStatus_TASK_STATUS_FAILED, nil
	case "canceled":
		return workspacev1.TaskStatus_TASK_STATUS_CANCELED, nil
	case "scheduled":
		return workspacev1.TaskStatus_TASK_STATUS_SCHEDULED, nil
	default:
		return workspacev1.TaskStatus_TASK_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported task status %q", status)
	}
}

func taskStatusFromProto(status workspacev1.TaskStatus) (string, error) {
	switch status {
	case workspacev1.TaskStatus_TASK_STATUS_BACKLOG:
		return "backlog", nil
	case workspacev1.TaskStatus_TASK_STATUS_RUNNING:
		return "running", nil
	case workspacev1.TaskStatus_TASK_STATUS_PAUSED:
		return "paused", nil
	case workspacev1.TaskStatus_TASK_STATUS_COMPLETED:
		return "completed", nil
	case workspacev1.TaskStatus_TASK_STATUS_FAILED:
		return "failed", nil
	case workspacev1.TaskStatus_TASK_STATUS_CANCELED:
		return "canceled", nil
	case workspacev1.TaskStatus_TASK_STATUS_SCHEDULED:
		return "scheduled", nil
	default:
		return "", invalidArgument("task status is required")
	}
}

func taskVisibilityToProto(visibility string) (workspacev1.TaskVisibility, error) {
	switch visibility {
	case "private":
		return workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE, nil
	case "public":
		return workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC, nil
	default:
		return workspacev1.TaskVisibility_TASK_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported task visibility %q", visibility)
	}
}

func taskVisibilityFromProto(visibility workspacev1.TaskVisibility) (string, error) {
	switch visibility {
	case workspacev1.TaskVisibility_TASK_VISIBILITY_PRIVATE:
		return "private", nil
	case workspacev1.TaskVisibility_TASK_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("task visibility is required")
	}
}

func taskAutomationModeToProto(mode *string) (workspacev1.TaskAutomationMode, error) {
	if mode == nil {
		return workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_UNSPECIFIED, nil
	}
	switch *mode {
	case "heartbeat":
		return workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_HEARTBEAT, nil
	case "schedule":
		return workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_SCHEDULE, nil
	default:
		return workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_UNSPECIFIED,
			fmt.Errorf("unsupported task automation mode %q", *mode)
	}
}

func taskAutomationModeFromProto(mode workspacev1.TaskAutomationMode) (string, error) {
	switch mode {
	case workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_HEARTBEAT:
		return "heartbeat", nil
	case workspacev1.TaskAutomationMode_TASK_AUTOMATION_MODE_SCHEDULE:
		return "schedule", nil
	default:
		return "", invalidArgument("automation mode must be heartbeat or schedule")
	}
}

func taskDependencyTypeToProto(dependencyType string) (workspacev1.TaskDependencyType, error) {
	switch dependencyType {
	case "blocks":
		return workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS, nil
	case "relates":
		return workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_RELATES, nil
	default:
		return workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_UNSPECIFIED,
			fmt.Errorf("unsupported task dependency type %q", dependencyType)
	}
}

func taskDependencyTypeFromProto(dependencyType workspacev1.TaskDependencyType) (string, error) {
	switch dependencyType {
	case workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_UNSPECIFIED,
		workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_BLOCKS:
		return "blocks", nil
	case workspacev1.TaskDependencyType_TASK_DEPENDENCY_TYPE_RELATES:
		return "relates", nil
	default:
		return "", invalidArgument("dependency type must be blocks or relates")
	}
}

func taskOrderByFromProto(orderBy workspacev1.TaskListOrderBy) (string, error) {
	switch orderBy {
	case workspacev1.TaskListOrderBy_TASK_LIST_ORDER_BY_UNSPECIFIED,
		workspacev1.TaskListOrderBy_TASK_LIST_ORDER_BY_CREATED_AT:
		return "createdAt", nil
	case workspacev1.TaskListOrderBy_TASK_LIST_ORDER_BY_UPDATED_AT:
		return "updatedAt", nil
	default:
		return "", invalidArgument("order_by must be created_at or updated_at")
	}
}

func taskRecordToProto(rec *store.TaskRecord) (*workspacev1.Task, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task record")
	}
	status, err := taskStatusToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	automationMode, err := taskAutomationModeToProto(rec.AutomationMode)
	if err != nil {
		return nil, err
	}
	contextValue, err := toProtoStruct(rec.Context)
	if err != nil {
		return nil, err
	}
	configValue, err := toProtoStruct(rec.Config)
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
	lastHeartbeatAt, err := toProtoOptionalTimestamp(rec.LastHeartbeatAt)
	if err != nil {
		return nil, err
	}
	startedAt, err := toProtoOptionalTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	completedAt, err := toProtoOptionalTimestamp(rec.CompletedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	archivedAt, err := toProtoOptionalTimestamp(rec.ArchivedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.Task{
		Id:                rec.ID,
		Identifier:        rec.Identifier,
		Seq:               rec.Seq,
		CreatedByUserId:   rec.CreatedByUserID,
		CreatedByAgentId:  copyString(rec.CreatedByAgentID),
		AssigneeUserId:    copyString(rec.AssigneeUserID),
		AssigneeAgentId:   copyString(rec.AssigneeAgentID),
		ParentTaskId:      copyString(rec.ParentTaskID),
		Name:              copyString(rec.Name),
		Description:       copyString(rec.Description),
		Instruction:       rec.Instruction,
		Status:            status,
		Priority:          copyInt32(rec.Priority),
		SortOrder:         copyInt32(rec.SortOrder),
		HeartbeatInterval: copyInt32(rec.HeartbeatInterval),
		HeartbeatTimeout:  copyInt32(rec.HeartbeatTimeout),
		LastHeartbeatAt:   lastHeartbeatAt,
		SchedulePattern:   copyString(rec.SchedulePattern),
		ScheduleTimezone:  copyString(rec.ScheduleTimezone),
		TotalTopics:       copyInt32(rec.TotalTopics),
		MaxTopics:         copyInt32(rec.MaxTopics),
		CurrentTopicId:    copyString(rec.CurrentTopicID),
		Context:           contextValue,
		Config:            configValue,
		Error:             copyString(rec.Error),
		StartedAt:         startedAt,
		CompletedAt:       completedAt,
		AccessedAt:        accessedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
		AutomationMode:    automationMode,
		EditorData:        editorData,
		WorkspaceId:       copyString(rec.WorkspaceID),
		Visibility:        visibility,
		ProjectId:         copyString(rec.ProjectID),
		DeletedAt:         deletedAt,
		IsDeleted:         copyBool(rec.IsDeleted),
		ArchivedAt:        archivedAt,
	}, nil
}

func copyBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func taskLabelRecordToProto(rec *store.TaskLabelRecord) (*workspacev1.TaskLabel, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task label record")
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
	return &workspacev1.TaskLabel{
		Id:          rec.ID,
		UserId:      copyString(rec.UserID),
		WorkspaceId: copyString(rec.WorkspaceID),
		ParentId:    copyString(rec.ParentID),
		IsGroup:     rec.IsGroup,
		Name:        rec.Name,
		Description: copyString(rec.Description),
		Color:       copyString(rec.Color),
		SortOrder:   rec.SortOrder,
		UsageCount:  rec.UsageCount,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func taskLabelRecordsToProto(records []*store.TaskLabelRecord) ([]*workspacev1.TaskLabel, error) {
	labels := make([]*workspacev1.TaskLabel, 0, len(records))
	for _, rec := range records {
		label, err := taskLabelRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		labels = append(labels, label)
	}
	return labels, nil
}

func taskDependencyRecordToProto(rec *store.TaskDependencyRecord) (*workspacev1.TaskDependency, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task dependency record")
	}
	dependencyType, err := taskDependencyTypeToProto(rec.Type)
	if err != nil {
		return nil, err
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	condition, err := toProtoValue(rec.Condition)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.TaskDependency{
		Id:          rec.ID,
		TaskId:      rec.TaskID,
		DependsOnId: rec.DependsOnID,
		UserId:      rec.UserID,
		WorkspaceId: copyString(rec.WorkspaceID),
		Type:        dependencyType,
		Condition:   condition,
		Visibility:  visibility,
		CreatedAt:   createdAt,
	}, nil
}

func taskExternalLinkRecordToProto(rec *store.TaskExternalLinkRecord) (*workspacev1.TaskExternalLink, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task external link record")
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	externalUpdatedAt, err := toProtoOptionalTimestamp(rec.ExternalUpdatedAt)
	if err != nil {
		return nil, err
	}
	lastSyncedAt, err := toProtoTimestamp(rec.LastSyncedAt)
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
	return &workspacev1.TaskExternalLink{
		Id:                  rec.ID,
		TaskId:              rec.TaskID,
		UserId:              rec.UserID,
		WorkspaceId:         copyString(rec.WorkspaceID),
		Provider:            rec.Provider,
		ExternalId:          rec.ExternalID,
		ExternalIdentifier:  rec.ExternalIdentifier,
		ExternalUrl:         rec.ExternalURL,
		ExternalContainerId: copyString(rec.ExternalContainerID),
		ExternalUpdatedAt:   externalUpdatedAt,
		SyncedHash:          rec.SyncedHash,
		LastSyncedAt:        lastSyncedAt,
		Metadata:            metadata,
		AccessedAt:          accessedAt,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
	}, nil
}

func taskDocumentRecordToProto(rec *store.TaskDocumentRecord) (*workspacev1.TaskDocument, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task document record")
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &workspacev1.TaskDocument{
		Id:          rec.ID,
		TaskId:      rec.TaskID,
		DocumentId:  rec.DocumentID,
		UserId:      rec.UserID,
		WorkspaceId: copyString(rec.WorkspaceID),
		PinnedBy:    rec.PinnedBy,
		Visibility:  visibility,
		CreatedAt:   createdAt,
	}, nil
}

func taskTopicRecordToProto(rec *store.TaskTopicRecord) (*workspacev1.TaskTopic, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil task topic record")
	}
	visibility, err := taskVisibilityToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	handoff, err := toProtoValue(rec.Handoff)
	if err != nil {
		return nil, err
	}
	reviewScores, err := toProtoValue(rec.ReviewScores)
	if err != nil {
		return nil, err
	}
	reviewedAt, err := toProtoOptionalTimestamp(rec.ReviewedAt)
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
	return &workspacev1.TaskTopic{
		Id:              rec.ID,
		TaskId:          rec.TaskID,
		TopicId:         copyString(rec.TopicID),
		UserId:          rec.UserID,
		WorkspaceId:     copyString(rec.WorkspaceID),
		Seq:             rec.Seq,
		OperationId:     copyString(rec.OperationID),
		Status:          rec.Status,
		Handoff:         handoff,
		ReviewPassed:    copyInt32(rec.ReviewPassed),
		ReviewScore:     copyInt32(rec.ReviewScore),
		ReviewScores:    reviewScores,
		ReviewIteration: copyInt32(rec.ReviewIteration),
		ReviewedAt:      reviewedAt,
		Visibility:      visibility,
		Trigger:         copyString(rec.Trigger),
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func taskNullableStringPatch(msg *workspacev1.TaskNullableString) store.Optional[*string] {
	if msg == nil {
		return store.Optional[*string]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(copyString(msg.Value))
}

func taskNullableInt32Patch(msg *workspacev1.TaskNullableInt32) store.Optional[*int32] {
	if msg == nil {
		return store.Optional[*int32]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[*int32]()
	}
	return store.SetOptional(copyInt32(msg.Value))
}

func taskNullableStructPatch(msg *workspacev1.TaskNullableStruct) store.Optional[map[string]any] {
	if msg == nil {
		return store.Optional[map[string]any]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(msg.Value.AsMap())
}

func taskNullableValuePatch(msg *workspacev1.TaskNullableValue) store.Optional[any] {
	if msg == nil {
		return store.Optional[any]{}
	}
	if msg.Value == nil {
		return store.ClearOptional[any]()
	}
	return store.SetOptional(msg.Value.AsInterface())
}

func taskNullableTimestampPatch(msg *workspacev1.TaskNullableTimestamp) (store.Optional[*time.Time], error) {
	if msg == nil {
		return store.Optional[*time.Time]{}, nil
	}
	if msg.Value == nil {
		return store.ClearOptional[*time.Time](), nil
	}
	if err := msg.Value.CheckValid(); err != nil {
		return store.Optional[*time.Time]{}, invalidArgument("invalid timestamp")
	}
	value := msg.Value.AsTime()
	return store.SetOptional(&value), nil
}

func taskNullableAutomationModePatch(
	msg *workspacev1.TaskNullableAutomationMode,
) (store.Optional[*string], error) {
	if msg == nil {
		return store.Optional[*string]{}, nil
	}
	if msg.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mode, err := taskAutomationModeFromProto(*msg.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mode), nil
}

func jsonValueFromProto(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

func structFromProto(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func timestampFromProto(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument("invalid timestamp")
	}
	t := value.AsTime()
	return &t, nil
}
