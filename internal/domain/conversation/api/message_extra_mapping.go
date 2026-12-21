package api

import (
	"strings"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messagePluginUpdateFromProto(value *conversationv1.MessagePluginUpdate) store.MessagePluginUpdate {
	if value == nil {
		return store.MessagePluginUpdate{}
	}
	return store.MessagePluginUpdate{
		ToolCallID:   nullableStringPatch(value.ToolCallId),
		Type:         nullableStringPatch(value.Type),
		APIName:      nullableStringPatch(value.ApiName),
		Arguments:    nullableStringPatch(value.Arguments),
		Identifier:   nullableStringPatch(value.Identifier),
		State:        nullableValuePatch(value.State),
		Error:        nullableValuePatch(value.Error),
		Intervention: nullableValuePatch(value.Intervention),
	}
}

func toolMessageUpdateFromProto(value *conversationv1.UpdateToolMessageValue) store.ToolMessageUpdate {
	if value == nil {
		return store.ToolMessageUpdate{}
	}
	patch := store.ToolMessageUpdate{}
	if value.Content != nil {
		content := *value.Content
		patch.Content = &content
	}
	if value.Metadata != nil {
		patch.Metadata = value.Metadata.AsMap()
	}
	if value.PluginError != nil {
		patch.PluginError = store.Optional[any]{Set: true, Value: value.PluginError.AsInterface()}
	}
	if value.PluginState != nil {
		patch.PluginState = store.Optional[map[string]any]{Set: true, Value: value.PluginState.AsMap()}
	}
	if value.HeterogeneousToolState != nil {
		patch.HeterogeneousToolState = &store.HeterogeneousToolStateSnapshot{
			OperationID: value.HeterogeneousToolState.GetOperationId(),
			SnapshotSeq: value.HeterogeneousToolState.GetSnapshotSeq(),
		}
	}
	return patch
}

func batchMutateOperationsFromProto(
	operations []*conversationv1.MessageBatchOperation,
) ([]app.BatchMutateOperation, error) {
	result := make([]app.BatchMutateOperation, len(operations))
	for index, operation := range operations {
		if operation == nil {
			return nil, invalidArgument("batch operation is required")
		}
		switch operation.GetType() {
		case "createMessage":
			if operation.Message == nil {
				return nil, invalidArgument("createMessage message is required")
			}
			input, err := messageCreateInputFromProto(operation.Message)
			if err != nil {
				return nil, err
			}
			result[index] = app.BatchMutateOperation{
				Type:    operation.GetType(),
				Message: &input,
			}
		case "updateMessage":
			id := strings.TrimSpace(operation.GetId())
			if id == "" || operation.Value == nil {
				return nil, invalidArgument("updateMessage id and value are required")
			}
			value, err := messageUpdateFromProto(operation.Value)
			if err != nil {
				return nil, err
			}
			result[index] = app.BatchMutateOperation{
				Type:  operation.GetType(),
				ID:    operation.GetId(),
				Value: &value,
			}
		case "updateToolMessage":
			id := strings.TrimSpace(operation.GetId())
			if id == "" || operation.ToolMessage == nil {
				return nil, invalidArgument("updateToolMessage id and value are required")
			}
			value := toolMessageUpdateFromProto(operation.ToolMessage)
			result[index] = app.BatchMutateOperation{
				Type:        operation.GetType(),
				ID:          operation.GetId(),
				ToolMessage: &value,
			}
		default:
			return nil, invalidArgument("unknown batch operation type")
		}
	}
	return result, nil
}

func messageAnalyticsFiltersFromProto(filters *conversationv1.MessageAnalyticsFilters) store.MessageAnalyticsFilters {
	if filters == nil {
		return store.MessageAnalyticsFilters{}
	}
	return store.MessageAnalyticsFilters{
		AgentID:    copyString(filters.AgentId),
		TopicID:    copyString(filters.TopicId),
		Role:       copyString(filters.Role),
		StartDate:  copyString(filters.StartDate),
		EndDate:    copyString(filters.EndDate),
		RangeStart: copyString(filters.RangeStart),
		RangeEnd:   copyString(filters.RangeEnd),
	}
}

func messageCursorFromProto(cursor *conversationv1.MessageCursor) (*store.MessageCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	createdAt, err := protoTimestampToTime(cursor.CreatedAt, "cursor.created_at", true)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(cursor.GetId())
	if id == "" {
		return nil, invalidArgument("cursor.id is required")
	}
	return &store.MessageCursor{CreatedAt: *createdAt, ID: id}, nil
}

func messageCursorToProto(cursor *store.MessageCursor) (*conversationv1.MessageCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	createdAt, err := toProtoTimestamp(cursor.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.MessageCursor{CreatedAt: createdAt, Id: cursor.ID}, nil
}
