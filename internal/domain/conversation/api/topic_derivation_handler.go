package api

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// CloneTopic copies a visible topic and its messages into a new topic.
func (h *TopicHandler) CloneTopic(
	ctx context.Context,
	req *connect.Request[conversationv1.CloneTopicRequest],
) (*connect.Response[conversationv1.CloneTopicResponse], error) {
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
	result, err := h.topicStore(actor).DuplicateTopic(ctx, id, req.Msg.NewTitle, nil)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.CloneTopicResponse{
		TopicId: result.Topic.ID,
	}), nil
}

// ForkTopic copies the conversation prefix up to one message into a new topic.
func (h *TopicHandler) ForkTopic(
	ctx context.Context,
	req *connect.Request[conversationv1.ForkTopicRequest],
) (*connect.Response[conversationv1.ForkTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	messageID := strings.TrimSpace(req.Msg.GetMessageId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if messageID == "" {
		return nil, invalidArgument("messageId is required")
	}
	result, err := h.topicStore(actor).DuplicateTopic(ctx, id, req.Msg.NewTitle, &messageID)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ForkTopicResponse{
		TopicId: result.Topic.ID,
	}), nil
}

// BranchTopicAtMessage creates a topic from an edited user-message ancestor.
func (h *TopicHandler) BranchTopicAtMessage(
	ctx context.Context,
	req *connect.Request[conversationv1.BranchTopicAtMessageRequest],
) (*connect.Response[conversationv1.BranchTopicAtMessageResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	messageID := strings.TrimSpace(req.Msg.GetMessageId())
	if topicID == "" {
		return nil, invalidArgument("topicId is required")
	}
	if messageID == "" {
		return nil, invalidArgument("messageId is required")
	}
	var editorData any
	hasEditorData := req.Msg.EditorData != nil
	if hasEditorData {
		editorData = req.Msg.EditorData.AsInterface()
	}
	result, err := h.topicStore(actor).BranchAtMessage(
		ctx, topicID, messageID, req.Msg.GetContent(), editorData, hasEditorData, req.Msg.Title,
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BranchTopicAtMessageResponse{
		TopicId:   result.Topic.ID,
		MessageId: result.MessageID,
	}), nil
}

// ImportTopic imports a JSON transcript as a new topic.
func (h *TopicHandler) ImportTopic(
	ctx context.Context,
	req *connect.Request[conversationv1.ImportTopicRequest],
) (*connect.Response[conversationv1.ImportTopicResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	agentID := strings.TrimSpace(req.Msg.GetAgentId())
	if agentID == "" {
		return nil, invalidArgument("agentId is required")
	}
	result, err := h.topicStore(actor).ImportTopic(
		ctx, agentID, optionalStringPtr(req.Msg.GroupId), req.Msg.GetData(),
	)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.ImportTopicResponse{
		TopicId:      result.TopicID,
		MessageCount: int32(result.MessageCount),
	}), nil
}

// UpdateTopicModel switches the topic's pinned model and effort metadata.
func (h *TopicHandler) UpdateTopicModel(
	ctx context.Context,
	req *connect.Request[conversationv1.UpdateTopicModelRequest],
) (*connect.Response[conversationv1.UpdateTopicModelResponse], error) {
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
	model := strings.TrimSpace(req.Msg.GetModel())
	provider := strings.TrimSpace(req.Msg.GetProvider())
	if model == "" || provider == "" {
		return nil, invalidArgument("model and provider are required")
	}
	input := store.UpdateModelPinInput{Model: model, Provider: provider}
	if req.Msg.Metadata != nil {
		metadata := structMap(req.Msg.Metadata)
		if raw, exists := metadata["heteroEffort"]; exists && raw != nil {
			value, ok := raw.(string)
			if !ok {
				return nil, invalidArgument("metadata.heteroEffort must be a string")
			}
			input.HeteroEffort = &value
		}
		if raw, exists := metadata["heteroSpeed"]; exists && raw != nil {
			value, ok := raw.(string)
			if !ok {
				return nil, invalidArgument("metadata.heteroSpeed must be a string")
			}
			input.HeteroSpeed = &value
		}
		if raw, exists := metadata["reasoningConfig"]; exists {
			input.HasReasoning = true
			input.ReasoningRaw = raw
		}
	}
	rec, err := h.topicStore(actor).UpdateModelPin(ctx, id, input)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	if rec == nil {
		return nil, topicNotFoundError()
	}
	topic, err := topicRecordToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.UpdateTopicModelResponse{Topic: topic}), nil
}

// BatchMoveTopics moves topics, messages and threads to another agent.
func (h *TopicHandler) BatchMoveTopics(
	ctx context.Context,
	req *connect.Request[conversationv1.BatchMoveTopicsRequest],
) (*connect.Response[conversationv1.BatchMoveTopicsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	targetAgentID := strings.TrimSpace(req.Msg.GetTargetAgentId())
	if targetAgentID == "" {
		return nil, invalidArgument("targetAgentId is required")
	}
	moved, err := h.topicStore(actor).BatchMoveTopics(ctx, req.Msg.GetTopicIds(), targetAgentID)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	return connect.NewResponse(&conversationv1.BatchMoveTopicsResponse{
		MovedTopicIds: moved.MovedTopicIDs,
		MovedGoalIds:  moved.MovedGoalIDs,
	}), nil
}

// CancelRateLimitContinuation cancels an unclaimed rate-limit continuation.
func (h *TopicHandler) CancelRateLimitContinuation(
	ctx context.Context,
	req *connect.Request[conversationv1.CancelRateLimitContinuationRequest],
) (*connect.Response[conversationv1.CancelRateLimitContinuationResponse], error) {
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
	result, err := h.topicStore(actor).CancelRateLimitContinuation(ctx, id)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	switch result.Status {
	case "busy":
		return nil, newConnectError(
			connect.CodeFailedPrecondition,
			"The source continuation has already been claimed or started.",
		)
	case "cancelled":
		metadata, err := toProtoStruct(result.Metadata)
		if err != nil {
			return nil, internalError()
		}
		return connect.NewResponse(&conversationv1.CancelRateLimitContinuationResponse{
			Cancelled: true,
			Metadata:  metadata,
		}), nil
	default:
		return connect.NewResponse(&conversationv1.CancelRateLimitContinuationResponse{
			Cancelled: false,
		}), nil
	}
}

// SettleRunningOperation settles the topic's running-operation marker.
func (h *TopicHandler) SettleRunningOperation(
	ctx context.Context,
	req *connect.Request[conversationv1.SettleRunningOperationRequest],
) (*connect.Response[conversationv1.SettleRunningOperationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id := strings.TrimSpace(req.Msg.GetId())
	operationID := strings.TrimSpace(req.Msg.GetOperationId())
	if id == "" {
		return nil, invalidArgument("id is required")
	}
	if operationID == "" {
		return nil, invalidArgument("operationId is required")
	}
	var status *string
	if req.Msg.Status != nil {
		value, err := topicStatusFromProto(*req.Msg.Status)
		if err != nil {
			return nil, err
		}
		status = &value
	}
	result, err := h.topicStore(actor).SettleRunningOperation(ctx, id, operationID, status)
	if err != nil {
		return nil, mapTopicStoreError(err)
	}
	hooks, err := toProtoValue(result.Hooks)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&conversationv1.SettleRunningOperationResponse{
		Outcome:            settleOutcomeToProto(result.Status),
		ActiveOperationId:  copyString(result.ActiveOperationID),
		OperationStatus:    copyString(result.OperationStatus),
		AssistantMessageId: copyString(result.AssistantMessageID),
		ThreadId:           copyString(result.ThreadID),
		OrchestrationRole:  copyString(result.OrchestrationRole),
		Hooks:              hooks,
	}), nil
}

func settleOutcomeToProto(status string) conversationv1.TopicSettleOutcome {
	switch status {
	case "missing":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_MISSING
	case "settled":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_SETTLED
	case "corrected":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_CORRECTED
	case "conflict":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_CONFLICT
	case "in_flight":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_IN_FLIGHT
	case "not_owner":
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_NOT_OWNER
	default:
		return conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_UNSPECIFIED
	}
}
