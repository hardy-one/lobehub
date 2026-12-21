package api

import (
	"context"
	"encoding/json"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// AddFilesToMessage associates visible files with one visible live message.
func (h *MessageHandler) AddFilesToMessage(ctx context.Context, req *connect.Request[conversationv1.AddFilesToMessageRequest]) (*connect.Response[conversationv1.AddFilesToMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	files, err := h.messageService(actor).AddFilesToMessage(ctx, id, req.Msg.GetFileIds())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped, err := messageFilesToProto(files)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.AddFilesToMessageResponse{Files: mapped, Success: true}), nil
}

// BatchMutate applies create/update/updateToolMessage operations in order.
func (h *MessageHandler) BatchMutate(ctx context.Context, req *connect.Request[conversationv1.BatchMutateRequest]) (*connect.Response[conversationv1.BatchMutateResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if len(req.Msg.GetOperations()) == 0 || len(req.Msg.GetOperations()) > 200 {
		return nil, invalidArgument("operations must contain 1..200 items")
	}
	operations, err := batchMutateOperationsFromProto(req.Msg.GetOperations())
	if err != nil {
		return nil, err
	}
	results, success, err := h.messageService(actor).BatchMutate(ctx, operations)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped := make([]*conversationv1.BatchMutateResult, len(results))
	for index, result := range results {
		mapped[index] = &conversationv1.BatchMutateResult{
			Index:   int32(result.Index),
			Type:    result.Type,
			Id:      result.ID,
			Success: result.Success,
			Error:   result.Error,
		}
	}
	return connect.NewResponse(&conversationv1.BatchMutateResponse{Results: mapped, Success: success}), nil
}

// UpdateMessagePlugin patches one visible live message_plugins row.
func (h *MessageHandler) UpdateMessagePlugin(ctx context.Context, req *connect.Request[conversationv1.UpdateMessagePluginRequest]) (*connect.Response[conversationv1.UpdateMessagePluginResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	plugin, err := h.messageService(actor).UpdateMessagePlugin(ctx, id, messagePluginUpdateFromProto(req.Msg.Value))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped, err := messagePluginToProto(plugin)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateMessagePluginResponse{Plugin: mapped}), nil
}

// UpdatePluginState merges top-level keys into plugin state.
func (h *MessageHandler) UpdatePluginState(ctx context.Context, req *connect.Request[conversationv1.UpdatePluginStateRequest]) (*connect.Response[conversationv1.UpdatePluginStateResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	plugin, err := h.messageService(actor).UpdatePluginState(ctx, id, req.Msg.Value.AsMap())
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped, err := messagePluginToProto(plugin)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdatePluginStateResponse{Plugin: mapped}), nil
}

// UpdatePluginError writes or clears a plugin error column.
func (h *MessageHandler) UpdatePluginError(ctx context.Context, req *connect.Request[conversationv1.UpdatePluginErrorRequest]) (*connect.Response[conversationv1.UpdatePluginErrorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	var value any
	if req.Msg.Value != nil {
		value = req.Msg.Value.AsInterface()
	}
	plugin, err := h.messageService(actor).UpdatePluginError(ctx, id, value)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	mapped, err := messagePluginToProto(plugin)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdatePluginErrorResponse{Plugin: mapped}), nil
}

// UpdateToolMessage updates tool message content/metadata/plugin fields.
func (h *MessageHandler) UpdateToolMessage(ctx context.Context, req *connect.Request[conversationv1.UpdateToolMessageRequest]) (*connect.Response[conversationv1.UpdateToolMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	svc := h.messageService(actor)
	result, err := svc.UpdateToolMessage(ctx, id, toolMessageUpdateFromProto(req.Msg.Value))
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	message, err := messageRecordsWithRelationsToProto(ctx, svc, []*store.MessageRecord{result.Message})
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	plugin, err := messagePluginToProto(result.Plugin)
	if err != nil {
		return nil, internalError()
	}
	var mappedMessage *conversationv1.Message
	if len(message) > 0 {
		mappedMessage = message[0]
	}
	return connect.NewResponse(&conversationv1.UpdateToolMessageResponse{
		Message:     mappedMessage,
		Plugin:      plugin,
		Applied:     result.Applied,
		SnapshotSeq: result.SnapshotSeq,
	}), nil
}

// UpdateToolArguments updates tool call arguments on plugin and parent message.
func (h *MessageHandler) UpdateToolArguments(ctx context.Context, req *connect.Request[conversationv1.UpdateToolArgumentsRequest]) (*connect.Response[conversationv1.UpdateToolArgumentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	toolCallID := strings.TrimSpace(req.Msg.GetToolCallId())
	if toolCallID == "" {
		return nil, invalidArgument("tool_call_id is required")
	}
	if req.Msg.Value == nil {
		return nil, invalidArgument("value is required")
	}
	var args string
	if stringValue := req.Msg.Value.GetStringValue(); req.Msg.Value.Kind != nil {
		if _, ok := req.Msg.Value.Kind.(*structpb.Value_StringValue); ok {
			args = stringValue
		} else if structValue := req.Msg.Value.GetStructValue(); structValue != nil {
			encoded, marshalErr := json.Marshal(structValue.AsMap())
			if marshalErr != nil {
				return nil, invalidArgument("value must be a string or object")
			}
			args = string(encoded)
		} else {
			return nil, invalidArgument("value must be a string or object")
		}
	} else {
		return nil, invalidArgument("value is required")
	}
	svc := h.messageService(actor)
	parent, plugin, err := svc.UpdateToolArguments(ctx, toolCallID, args)
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	parentMessages, err := messageRecordsWithRelationsToProto(ctx, svc, []*store.MessageRecord{parent})
	if err != nil {
		return nil, mapMessageStoreError(err)
	}
	pluginProto, err := messagePluginToProto(plugin)
	if err != nil {
		return nil, internalError()
	}
	var parentProto *conversationv1.Message
	if len(parentMessages) > 0 {
		parentProto = parentMessages[0]
	}
	return connect.NewResponse(&conversationv1.UpdateToolArgumentsResponse{
		ParentMessage: parentProto,
		Plugin:        pluginProto,
		Success:       true,
	}), nil
}
