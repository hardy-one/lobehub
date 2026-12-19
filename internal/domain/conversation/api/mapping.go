package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func toProtoTimestamp(value time.Time) (*timestamppb.Timestamp, error) {
	ts := timestamppb.New(value)
	if err := ts.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid timestamp: %w", err)
	}
	return ts, nil
}

func toProtoOptionalTimestamp(value *time.Time) (*timestamppb.Timestamp, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoTimestamp(*value)
}

func toProtoStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewStruct(value)
	if err != nil {
		return nil, fmt.Errorf("encode struct: %w", err)
	}
	return converted, nil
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

func copyString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func stringPtr(value string) *string {
	return &value
}

func topicStatusFromProto(value conversationv1.TopicStatus) (string, error) {
	switch value {
	case conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE:
		return "active", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_RUNNING:
		return "running", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_WAITING_FOR_HUMAN:
		return "waitingForHuman", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED:
		return "scheduled", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_FAILED:
		return "failed", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED:
		return "completed", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_ARCHIVED:
		return "archived", nil
	case conversationv1.TopicStatus_TOPIC_STATUS_UNREAD:
		return "unread", nil
	default:
		return "", invalidArgument("status must be a known topic status")
	}
}

func topicStatusRecordToProto(value *string) (*conversationv1.TopicStatus, error) {
	if value == nil {
		return nil, nil
	}
	var mapped conversationv1.TopicStatus
	switch *value {
	case "active":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE
	case "running":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_RUNNING
	case "waitingForHuman":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_WAITING_FOR_HUMAN
	case "scheduled":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED
	case "failed":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_FAILED
	case "completed":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED
	case "archived":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_ARCHIVED
	case "unread":
		mapped = conversationv1.TopicStatus_TOPIC_STATUS_UNREAD
	default:
		return nil, fmt.Errorf("unsupported topic status %q", *value)
	}
	return &mapped, nil
}

func topicStatusesFromProto(values []conversationv1.TopicStatus) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	mapped := make([]string, len(values))
	for i, value := range values {
		status, err := topicStatusFromProto(value)
		if err != nil {
			return nil, err
		}
		mapped[i] = status
	}
	return mapped, nil
}

func topicVisibilityFromProto(value conversationv1.TopicVisibility) (string, error) {
	switch value {
	case conversationv1.TopicVisibility_TOPIC_VISIBILITY_PRIVATE:
		return "private", nil
	case conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func topicVisibilityRecordToProto(value *string) (*conversationv1.TopicVisibility, error) {
	if value == nil {
		return nil, nil
	}
	var mapped conversationv1.TopicVisibility
	switch *value {
	case "private":
		mapped = conversationv1.TopicVisibility_TOPIC_VISIBILITY_PRIVATE
	case "public":
		mapped = conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC
	case "owner":
		mapped = conversationv1.TopicVisibility_TOPIC_VISIBILITY_OWNER
	default:
		return nil, fmt.Errorf("unsupported topic visibility %q", *value)
	}
	return &mapped, nil
}

func topicSortByFromProto(value *conversationv1.TopicQuerySortBy) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case conversationv1.TopicQuerySortBy_TOPIC_QUERY_SORT_BY_UNSPECIFIED:
		return "", nil
	case conversationv1.TopicQuerySortBy_TOPIC_QUERY_SORT_BY_UPDATED_AT:
		return "updatedAt", nil
	case conversationv1.TopicQuerySortBy_TOPIC_QUERY_SORT_BY_STATUS:
		return "status", nil
	default:
		return "", invalidArgument("sortBy must be updatedAt or status")
	}
}

func restrictToCreatorFromScope(scope conversationv1.TopicBulkScope) (bool, error) {
	switch scope {
	case conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_UNSPECIFIED,
		conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_OWN:
		return true, nil
	case conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE:
		return false, nil
	default:
		return false, invalidArgument("invalid bulk scope")
	}
}

func nullableStringPatch(value *conversationv1.NullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func nullableBoolPatch(value *conversationv1.NullableBool) store.Optional[*bool] {
	if value == nil {
		return store.Optional[*bool]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*bool]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func nullableInt64Patch(value *conversationv1.NullableInt64) store.Optional[*int64] {
	if value == nil {
		return store.Optional[*int64]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*int64]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func nullableDoublePatch(value *conversationv1.NullableDouble) store.Optional[*float64] {
	if value == nil {
		return store.Optional[*float64]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*float64]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func nullableTimestampPatch(value *conversationv1.NullableTimestamp) (store.Optional[*time.Time], error) {
	if value == nil {
		return store.Optional[*time.Time]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*time.Time](), nil
	}
	if err := value.Value.CheckValid(); err != nil {
		return store.Optional[*time.Time]{}, invalidArgument("invalid timestamp")
	}
	at := value.Value.AsTime()
	return store.SetOptional(&at), nil
}

func nullableStructPatch(value *conversationv1.NullableStruct) store.Optional[map[string]any] {
	if value == nil {
		return store.Optional[map[string]any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(value.Value.AsMap())
}

func nullableValuePatch(value *conversationv1.NullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[any]()
	}
	return store.SetOptional(value.Value.AsInterface())
}

func nullableTopicStatusPatch(value *conversationv1.NullableTopicStatus) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mapped, err := topicStatusFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mapped), nil
}

func nullableTopicVisibilityPatch(value *conversationv1.NullableTopicVisibility) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mapped, err := topicVisibilityFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mapped), nil
}

func topicCreateInputFromProto(msg *conversationv1.TopicCreateInput) (store.CreateTopicInput, error) {
	if msg == nil {
		return store.CreateTopicInput{}, invalidArgument("input is required")
	}
	if msg.GetTitle() == "" {
		return store.CreateTopicInput{}, invalidArgument("title is required")
	}

	input := store.CreateTopicInput{
		ID:                        msg.GetId(),
		Title:                     stringPtr(msg.GetTitle()),
		Favorite:                  copyBool(msg.Favorite),
		SessionID:                 copyString(msg.SessionId),
		Content:                   copyString(msg.Content),
		AgentID:                   copyString(msg.AgentId),
		GroupID:                   copyString(msg.GroupId),
		ProjectID:                 copyString(msg.ProjectId),
		ProjectWorkingDirectoryID: copyString(msg.ProjectWorkingDirectoryId),
		ClientID:                  copyString(msg.ClientId),
		Description:               copyString(msg.Description),
		HistorySummary:            copyString(msg.HistorySummary),
		Trigger:                   copyString(msg.Trigger),
		Mode:                      copyString(msg.Mode),
		TotalCost:                 copyFloat(msg.TotalCost),
		TotalInputTokens:          copyInt64(msg.TotalInputTokens),
		TotalOutputTokens:         copyInt64(msg.TotalOutputTokens),
		TotalTokens:               copyInt64(msg.TotalTokens),
		Model:                     copyString(msg.Model),
		Provider:                  copyString(msg.Provider),
	}
	if msg.EditorData != nil {
		input.EditorData = msg.EditorData.AsInterface()
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	if msg.Cost != nil {
		input.Cost = msg.Cost.AsMap()
	}
	if msg.Usage != nil {
		input.Usage = msg.Usage.AsMap()
	}
	if msg.Status != nil {
		status, err := topicStatusFromProto(*msg.Status)
		if err != nil {
			return store.CreateTopicInput{}, err
		}
		input.Status = &status
	}
	if msg.Visibility != nil {
		visibility, err := topicVisibilityFromProto(*msg.Visibility)
		if err != nil {
			return store.CreateTopicInput{}, err
		}
		input.Visibility = &visibility
	}
	if msg.CompletedAt != nil {
		if err := msg.CompletedAt.CheckValid(); err != nil {
			return store.CreateTopicInput{}, invalidArgument("invalid completedAt timestamp")
		}
		completedAt := msg.CompletedAt.AsTime()
		input.CompletedAt = &completedAt
	}
	return input, nil
}

func topicUpdateFromProto(value *conversationv1.TopicUpdateValue) (store.TopicUpdate, error) {
	var patch store.TopicUpdate
	if value == nil {
		return patch, nil
	}
	patch.Title = nullableStringPatch(value.Title)
	patch.Favorite = nullableBoolPatch(value.Favorite)
	patch.SessionID = nullableStringPatch(value.SessionId)
	patch.Content = nullableStringPatch(value.Content)
	patch.EditorData = nullableValuePatch(value.EditorData)
	patch.AgentID = nullableStringPatch(value.AgentId)
	patch.GroupID = nullableStringPatch(value.GroupId)
	patch.ProjectID = nullableStringPatch(value.ProjectId)
	patch.ProjectWorkingDirectoryID = nullableStringPatch(value.ProjectWorkingDirectoryId)
	patch.ClientID = nullableStringPatch(value.ClientId)
	patch.Description = nullableStringPatch(value.Description)
	patch.HistorySummary = nullableStringPatch(value.HistorySummary)
	patch.Metadata = nullableStructPatch(value.Metadata)
	patch.Trigger = nullableStringPatch(value.Trigger)
	patch.Mode = nullableStringPatch(value.Mode)
	status, err := nullableTopicStatusPatch(value.Status)
	if err != nil {
		return store.TopicUpdate{}, err
	}
	patch.Status = status
	completedAt, err := nullableTimestampPatch(value.CompletedAt)
	if err != nil {
		return store.TopicUpdate{}, err
	}
	patch.CompletedAt = completedAt
	patch.TotalCost = nullableDoublePatch(value.TotalCost)
	patch.TotalInputTokens = nullableInt64Patch(value.TotalInputTokens)
	patch.TotalOutputTokens = nullableInt64Patch(value.TotalOutputTokens)
	patch.TotalTokens = nullableInt64Patch(value.TotalTokens)
	patch.Cost = nullableStructPatch(value.Cost)
	patch.Usage = nullableStructPatch(value.Usage)
	patch.Model = nullableStringPatch(value.Model)
	patch.Provider = nullableStringPatch(value.Provider)
	visibility, err := nullableTopicVisibilityPatch(value.Visibility)
	if err != nil {
		return store.TopicUpdate{}, err
	}
	patch.Visibility = visibility
	return patch, nil
}

func topicRecordToProto(rec *store.TopicRecord) (*conversationv1.Topic, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil topic record")
	}
	status, err := topicStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	visibility, err := topicVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
	if err != nil {
		return nil, err
	}
	cost, err := toProtoStruct(rec.Cost)
	if err != nil {
		return nil, err
	}
	usage, err := toProtoStruct(rec.Usage)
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
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	return &conversationv1.Topic{
		Id:                        rec.ID,
		SessionId:                 copyString(rec.SessionID),
		UserId:                    rec.UserID,
		Favorite:                  copyBool(rec.Favorite),
		Title:                     copyString(rec.Title),
		CreatedAt:                 createdAt,
		UpdatedAt:                 updatedAt,
		ClientId:                  copyString(rec.ClientID),
		AccessedAt:                accessedAt,
		HistorySummary:            copyString(rec.HistorySummary),
		Metadata:                  metadata,
		GroupId:                   copyString(rec.GroupID),
		Content:                   copyString(rec.Content),
		EditorData:                editorData,
		AgentId:                   copyString(rec.AgentID),
		Trigger:                   copyString(rec.Trigger),
		Mode:                      copyString(rec.Mode),
		Description:               copyString(rec.Description),
		Status:                    status,
		CompletedAt:               completedAt,
		TotalCost:                 copyFloat(rec.TotalCost),
		TotalInputTokens:          copyInt64(rec.TotalInputTokens),
		TotalOutputTokens:         copyInt64(rec.TotalOutputTokens),
		TotalTokens:               copyInt64(rec.TotalTokens),
		Cost:                      cost,
		Usage:                     usage,
		Model:                     copyString(rec.Model),
		Provider:                  copyString(rec.Provider),
		SenderId:                  copyString(rec.SenderID),
		WorkspaceId:               copyString(rec.WorkspaceID),
		DeletedAt:                 deletedAt,
		IsDeleted:                 copyBool(rec.IsDeleted),
		ProjectId:                 copyString(rec.ProjectID),
		ProjectWorkingDirectoryId: copyString(rec.ProjectWorkingDirectoryID),
		Visibility:                visibility,
	}, nil
}

func topicRecordsToProto(records []*store.TopicRecord) ([]*conversationv1.Topic, error) {
	topics := make([]*conversationv1.Topic, 0, len(records))
	for _, rec := range records {
		mapped, err := topicRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		topics = append(topics, mapped)
	}
	return topics, nil
}
