package api

import (
	"fmt"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func threadTypeFromProto(value conversationv1.ThreadType) (string, error) {
	switch value {
	case conversationv1.ThreadType_THREAD_TYPE_CONTINUATION:
		return "continuation", nil
	case conversationv1.ThreadType_THREAD_TYPE_STANDALONE:
		return "standalone", nil
	case conversationv1.ThreadType_THREAD_TYPE_ISOLATION:
		return "isolation", nil
	case conversationv1.ThreadType_THREAD_TYPE_EVAL:
		return "eval", nil
	default:
		return "", invalidArgument("type must be a known thread type")
	}
}

func threadTypeRecordToProto(value string) (conversationv1.ThreadType, error) {
	switch value {
	case "continuation":
		return conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, nil
	case "standalone":
		return conversationv1.ThreadType_THREAD_TYPE_STANDALONE, nil
	case "isolation":
		return conversationv1.ThreadType_THREAD_TYPE_ISOLATION, nil
	case "eval":
		return conversationv1.ThreadType_THREAD_TYPE_EVAL, nil
	default:
		return conversationv1.ThreadType_THREAD_TYPE_UNSPECIFIED, fmt.Errorf("unsupported thread type %q", value)
	}
}

func threadStatusFromProto(value conversationv1.ThreadStatus) (string, error) {
	switch value {
	case conversationv1.ThreadStatus_THREAD_STATUS_ACTIVE:
		return "active", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_PROCESSING:
		return "processing", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_PENDING:
		return "pending", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_IN_REVIEW:
		return "inReview", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_TODO:
		return "todo", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_CANCEL:
		return "cancel", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_COMPLETED:
		return "completed", nil
	case conversationv1.ThreadStatus_THREAD_STATUS_FAILED:
		return "failed", nil
	default:
		return "", invalidArgument("status must be a known thread status")
	}
}

func threadStatusRecordToProto(value *string) (*conversationv1.ThreadStatus, error) {
	if value == nil {
		return nil, nil
	}
	var mapped conversationv1.ThreadStatus
	switch *value {
	case "active":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_ACTIVE
	case "processing":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_PROCESSING
	case "pending":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_PENDING
	case "inReview":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_IN_REVIEW
	case "todo":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_TODO
	case "cancel":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_CANCEL
	case "completed":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_COMPLETED
	case "failed":
		mapped = conversationv1.ThreadStatus_THREAD_STATUS_FAILED
	default:
		return nil, fmt.Errorf("unsupported thread status %q", *value)
	}
	return &mapped, nil
}

func threadTypesFromProto(values []conversationv1.ThreadType) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	mapped := make([]string, len(values))
	for i, value := range values {
		item, err := threadTypeFromProto(value)
		if err != nil {
			return nil, err
		}
		mapped[i] = item
	}
	return mapped, nil
}

func threadStatusesFromProto(values []conversationv1.ThreadStatus) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	mapped := make([]string, len(values))
	for i, value := range values {
		item, err := threadStatusFromProto(value)
		if err != nil {
			return nil, err
		}
		mapped[i] = item
	}
	return mapped, nil
}

func nullableThreadTypePatch(value *conversationv1.NullableThreadType) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[*string]{}, invalidArgument("type cannot be cleared")
	}
	mapped, err := threadTypeFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mapped), nil
}

func nullableThreadStatusPatch(value *conversationv1.NullableThreadStatus) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mapped, err := threadStatusFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mapped), nil
}

func threadCreateInputFromProto(msg *conversationv1.ThreadCreateInput) (store.CreateThreadInput, error) {
	if msg == nil {
		return store.CreateThreadInput{}, invalidArgument("input is required")
	}
	threadType, err := threadTypeFromProto(msg.GetType())
	if err != nil {
		return store.CreateThreadInput{}, err
	}
	topicID := msg.GetTopicId()
	if topicID == "" {
		return store.CreateThreadInput{}, invalidArgument("topicId is required")
	}
	input := store.CreateThreadInput{
		ID:              msg.GetId(),
		Title:           copyString(msg.Title),
		Content:         copyString(msg.Content),
		Type:            threadType,
		TopicID:         topicID,
		SourceMessageID: copyString(msg.SourceMessageId),
		ParentThreadID:  copyString(msg.ParentThreadId),
		ClientID:        copyString(msg.ClientId),
		AgentID:         copyString(msg.AgentId),
		GroupID:         copyString(msg.GroupId),
	}
	if msg.EditorData != nil {
		input.EditorData = msg.EditorData.AsInterface()
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	if msg.Status != nil {
		status, statusErr := threadStatusFromProto(*msg.Status)
		if statusErr != nil {
			return store.CreateThreadInput{}, statusErr
		}
		input.Status = &status
	}
	return input, nil
}

func threadUpdateFromProto(value *conversationv1.ThreadUpdateValue) (store.ThreadUpdate, error) {
	var patch store.ThreadUpdate
	if value == nil {
		return patch, nil
	}
	patch.Title = nullableStringPatch(value.Title)
	patch.Content = nullableStringPatch(value.Content)
	patch.EditorData = nullableValuePatch(value.EditorData)
	threadType, err := nullableThreadTypePatch(value.Type)
	if err != nil {
		return store.ThreadUpdate{}, err
	}
	patch.Type = threadType
	threadStatus, err := nullableThreadStatusPatch(value.Status)
	if err != nil {
		return store.ThreadUpdate{}, err
	}
	patch.Status = threadStatus
	patch.SourceMessageID = nullableStringPatch(value.SourceMessageId)
	patch.ParentThreadID = nullableStringPatch(value.ParentThreadId)
	patch.ClientID = nullableStringPatch(value.ClientId)
	patch.AgentID = nullableStringPatch(value.AgentId)
	patch.GroupID = nullableStringPatch(value.GroupId)
	patch.Metadata = nullableStructPatch(value.Metadata)
	return patch, nil
}

func threadRecordToProto(rec *store.ThreadRecord) (*conversationv1.Thread, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil thread record")
	}
	threadType, err := threadTypeRecordToProto(rec.Type)
	if err != nil {
		return nil, err
	}
	status, err := threadStatusRecordToProto(rec.Status)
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
	lastActiveAt, err := toProtoOptionalTimestamp(rec.LastActiveAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.Thread{
		Id:              rec.ID,
		Title:           copyString(rec.Title),
		EditorData:      editorData,
		Type:            threadType,
		Status:          status,
		TopicId:         rec.TopicID,
		SourceMessageId: copyString(rec.SourceMessageID),
		ParentThreadId:  copyString(rec.ParentThreadID),
		UserId:          rec.UserID,
		LastActiveAt:    lastActiveAt,
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
		ClientId:        copyString(rec.ClientID),
		Content:         copyString(rec.Content),
		AgentId:         copyString(rec.AgentID),
		GroupId:         copyString(rec.GroupID),
		Metadata:        metadata,
		WorkspaceId:     copyString(rec.WorkspaceID),
		DeletedAt:       deletedAt,
		IsDeleted:       copyBool(rec.IsDeleted),
	}, nil
}

func threadRecordsToProto(records []*store.ThreadRecord) ([]*conversationv1.Thread, error) {
	threads := make([]*conversationv1.Thread, 0, len(records))
	for _, rec := range records {
		mapped, err := threadRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		threads = append(threads, mapped)
	}
	return threads, nil
}
