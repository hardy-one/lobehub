package api

import (
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const maxMessageQueryPageSize = 1000

func protoTimestampToTime(value *timestamppb.Timestamp, field string, required bool) (*time.Time, error) {
	if value == nil {
		if required {
			return nil, invalidArgument(field + " is required")
		}
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument(field + " must be a valid timestamp")
	}
	at := value.AsTime()
	return &at, nil
}

func protoStructMap(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func protoValueAny(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

func messageRecordToProto(rec *store.MessageRecord) (*conversationv1.Message, error) {
	if rec == nil {
		return nil, nil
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
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
	if err != nil {
		return nil, err
	}
	reasoning, err := toProtoValue(rec.Reasoning)
	if err != nil {
		return nil, err
	}
	search, err := toProtoValue(rec.Search)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	usage, err := toProtoStruct(rec.Usage)
	if err != nil {
		return nil, err
	}
	errorValue, err := toProtoValue(rec.Error)
	if err != nil {
		return nil, err
	}
	tools, err := toProtoValue(rec.Tools)
	if err != nil {
		return nil, err
	}
	return &conversationv1.Message{
		Id:             rec.ID,
		Role:           rec.Role,
		Content:        copyString(rec.Content),
		EditorData:     editorData,
		Summary:        copyString(rec.Summary),
		Reasoning:      reasoning,
		Search:         search,
		Metadata:       metadata,
		Usage:          usage,
		Model:          copyString(rec.Model),
		Provider:       copyString(rec.Provider),
		Favorite:       copyBool(rec.Favorite),
		Error:          errorValue,
		Tools:          tools,
		TraceId:        copyString(rec.TraceID),
		ObservationId:  copyString(rec.ObservationID),
		ClientId:       copyString(rec.ClientID),
		UserId:         rec.UserID,
		SessionId:      copyString(rec.SessionID),
		TopicId:        copyString(rec.TopicID),
		ParentId:       copyString(rec.ParentID),
		QuotaId:        copyString(rec.QuotaID),
		AgentId:        copyString(rec.AgentID),
		GroupId:        copyString(rec.GroupID),
		TargetId:       copyString(rec.TargetID),
		MessageGroupId: copyString(rec.MessageGroupID),
		ThreadId:       copyString(rec.ThreadID),
		WorkspaceId:    copyString(rec.WorkspaceID),
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		AccessedAt:     accessedAt,
		DeletedAt:      deletedAt,
		IsDeleted:      copyBool(rec.IsDeleted),
	}, nil
}

func messageRecordsToProto(records []*store.MessageRecord) ([]*conversationv1.Message, error) {
	messages := make([]*conversationv1.Message, len(records))
	for i, rec := range records {
		mapped, err := messageRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		messages[i] = mapped
	}
	return messages, nil
}

func messageCreateInputFromProto(msg *conversationv1.MessageCreateInput) (store.CreateMessageInput, error) {
	if msg == nil {
		return store.CreateMessageInput{}, invalidArgument("input is required")
	}
	createdAt, err := protoTimestampToTime(msg.CreatedAt, "created_at", false)
	if err != nil {
		return store.CreateMessageInput{}, err
	}
	updatedAt, err := protoTimestampToTime(msg.UpdatedAt, "updated_at", false)
	if err != nil {
		return store.CreateMessageInput{}, err
	}
	return store.CreateMessageInput{
		ID:             msg.GetId(),
		Role:           msg.GetRole(),
		Content:        copyString(msg.Content),
		EditorData:     protoValueAny(msg.EditorData),
		Summary:        copyString(msg.Summary),
		Reasoning:      protoValueAny(msg.Reasoning),
		Search:         protoValueAny(msg.Search),
		Metadata:       protoStructMap(msg.Metadata),
		Usage:          protoStructMap(msg.Usage),
		Model:          copyString(msg.Model),
		Provider:       copyString(msg.Provider),
		Favorite:       copyBool(msg.Favorite),
		Error:          protoValueAny(msg.Error),
		Tools:          protoValueAny(msg.Tools),
		TraceID:        copyString(msg.TraceId),
		ObservationID:  copyString(msg.ObservationId),
		ClientID:       copyString(msg.ClientId),
		SessionID:      copyString(msg.SessionId),
		TopicID:        copyString(msg.TopicId),
		ParentID:       copyString(msg.ParentId),
		QuotaID:        copyString(msg.QuotaId),
		AgentID:        copyString(msg.AgentId),
		GroupID:        copyString(msg.GroupId),
		TargetID:       copyString(msg.TargetId),
		MessageGroupID: copyString(msg.MessageGroupId),
		ThreadID:       copyString(msg.ThreadId),
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func messageUpdateFromProto(value *conversationv1.MessageUpdateValue) (store.MessageUpdate, error) {
	if value == nil {
		return store.MessageUpdate{}, nil
	}
	return store.MessageUpdate{
		Role:          nullableStringPatch(value.Role),
		Content:       nullableStringPatch(value.Content),
		EditorData:    nullableValuePatch(value.EditorData),
		Reasoning:     nullableValuePatch(value.Reasoning),
		Search:        nullableValuePatch(value.Search),
		Metadata:      nullableStructPatch(value.Metadata),
		Usage:         nullableStructPatch(value.Usage),
		Model:         nullableStringPatch(value.Model),
		Provider:      nullableStringPatch(value.Provider),
		Error:         nullableValuePatch(value.Error),
		Tools:         nullableValuePatch(value.Tools),
		TraceID:       nullableStringPatch(value.TraceId),
		ObservationID: nullableStringPatch(value.ObservationId),
	}, nil
}

func messageQueryParamsFromProto(
	msg *conversationv1.GetMessagesRequest,
) (store.QueryMessagesParams, error) {
	params := store.QueryMessagesParams{
		TopicID:        copyString(msg.TopicId),
		SessionID:      copyString(msg.SessionId),
		GroupID:        copyString(msg.GroupId),
		ThreadID:       copyString(msg.ThreadId),
		AgentID:        copyString(msg.AgentId),
		ParentID:       copyString(msg.ParentId),
		Role:           copyString(msg.Role),
		MessageGroupID: copyString(msg.MessageGroupId),
	}
	if msg.Before != nil {
		createdAt, err := protoTimestampToTime(msg.Before.CreatedAt, "before.created_at", true)
		if err != nil {
			return store.QueryMessagesParams{}, err
		}
		cursorID := strings.TrimSpace(msg.Before.Id)
		if cursorID == "" {
			return store.QueryMessagesParams{}, invalidArgument("before.id is required")
		}
		params.Before = &store.MessageCursor{CreatedAt: *createdAt, ID: cursorID}
	}
	if msg.Current != nil {
		if *msg.Current < 0 {
			return store.QueryMessagesParams{}, invalidArgument("current must be non-negative")
		}
		params.Current = int(*msg.Current)
	}
	if msg.PageSize != nil {
		pageSize := *msg.PageSize
		if pageSize < 1 {
			pageSize = 1
		}
		if pageSize > maxMessageQueryPageSize {
			pageSize = maxMessageQueryPageSize
		}
		params.PageSize = int(pageSize)
	}
	return params, nil
}

func softDeletedMessageToProto(entry *store.SoftDeletedMessage) *conversationv1.SoftDeletedMessage {
	if entry == nil {
		return nil
	}
	return &conversationv1.SoftDeletedMessage{
		Id:          entry.ID,
		ParentId:    copyString(entry.ParentID),
		TopicId:     copyString(entry.TopicID),
		ProjectId:   copyString(entry.ProjectID),
		Role:        entry.Role,
		Content:     copyString(entry.Content),
		OwnerId:     copyString(entry.OwnerID),
		IsCompanion: entry.IsCompanion,
		ChildIds:    copyStrings(entry.ChildIDs),
	}
}

func softDeletedMessagesToProto(entries []*store.SoftDeletedMessage) []*conversationv1.SoftDeletedMessage {
	mapped := make([]*conversationv1.SoftDeletedMessage, len(entries))
	for i, entry := range entries {
		mapped[i] = softDeletedMessageToProto(entry)
	}
	return mapped
}

func restoreEntriesFromProto(
	entries []*conversationv1.RestoreMessageEntry,
) ([]store.RestoreMessageEntry, error) {
	mapped := make([]store.RestoreMessageEntry, len(entries))
	for i, entry := range entries {
		if entry == nil {
			return nil, invalidArgument("restore entry is required")
		}
		id := strings.TrimSpace(entry.GetId())
		if id == "" {
			return nil, invalidArgument("restore entry id is required")
		}
		mapped[i] = store.RestoreMessageEntry{
			ID:       entry.GetId(),
			ChildIDs: copyStrings(entry.GetChildIds()),
		}
	}
	return mapped, nil
}

func messageTreeNodesToProto(nodes []store.MessageTreeNode) []*conversationv1.MessageTreeNode {
	mapped := make([]*conversationv1.MessageTreeNode, len(nodes))
	for i, node := range nodes {
		mapped[i] = &conversationv1.MessageTreeNode{
			Id:             node.ID,
			ParentId:       copyString(node.ParentID),
			MessageGroupId: copyString(node.MessageGroupID),
		}
	}
	return mapped
}
