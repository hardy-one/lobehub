package api

import (
	"context"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func (h *AgentEvalHandler) CreateMemory(
	ctx context.Context,
	req *connect.Request[agentv1.CreateMemoryRequest],
) (*connect.Response[agentv1.CreateMemoryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	layer, err := evalMemoryLayerRequired(msg.GetLayer())
	if err != nil {
		return nil, err
	}
	source, err := evalMemorySourceRequired(msg.GetSource())
	if err != nil {
		return nil, err
	}
	tags, err := evalStringListFromValue(msg.GetTags(), "tags")
	if err != nil {
		return nil, err
	}
	metadata, err := evalJSONObjectFromValue(msg.GetMetadata(), "metadata")
	if err != nil {
		return nil, err
	}
	capturedAt, err := timeFromProtoOptional(msg.GetCapturedAt())
	if err != nil {
		return nil, err
	}
	var captured time.Time
	if capturedAt != nil {
		captured = *capturedAt
	}
	rec, err := h.service.CreateMemory(ctx, appActor(actor),
		store.CreateAgentEvalMemoryInput{
			RunID:          msg.GetRunId(),
			TopicID:        msg.TopicId,
			ThreadID:       msg.ThreadId,
			AttemptID:      msg.GetAttemptId(),
			Layer:          layer,
			Source:         source,
			FixtureHash:    msg.FixtureHash,
			Title:          msg.Title,
			Summary:        msg.Summary,
			Details:        msg.Details,
			MemoryCategory: msg.MemoryCategory,
			MemoryType:     msg.MemoryType,
			Tags:           tags,
			Payload:        valueToAny(msg.GetPayload()),
			Embedding:      append([]float64(nil), msg.GetEmbedding()...),
			CapturedAt:     captured,
			RemovedReason:  msg.RemovedReason,
			Metadata:       metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalMemoryToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateMemoryResponse{Memory: out}), nil
}

func (h *AgentEvalHandler) GetMemory(
	ctx context.Context,
	req *connect.Request[agentv1.GetMemoryRequest],
) (*connect.Response[agentv1.GetMemoryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetMemory(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalMemoryToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetMemoryResponse{Memory: out}), nil
}

func (h *AgentEvalHandler) ListMemories(
	ctx context.Context,
	req *connect.Request[agentv1.ListMemoriesRequest],
) (*connect.Response[agentv1.ListMemoriesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	layer, err := evalMemoryLayerOptional(msg.Layer)
	if err != nil {
		return nil, err
	}
	source, err := evalMemorySourceOptional(msg.Source)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListMemories(ctx, appActor(actor),
		store.ListAgentEvalMemoriesParams{
			RunID:          msg.RunId,
			TopicID:        msg.TopicId,
			ThreadID:       msg.ThreadId,
			AttemptID:      msg.AttemptId,
			Layer:          layer,
			Source:         source,
			IncludeRemoved: msg.GetIncludeRemoved(),
			Keyword:        msg.Keyword,
			Limit:          int(msg.GetLimit()),
			Offset:         int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalMemory, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalMemoryToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListMemoriesResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateMemory(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateMemoryRequest],
) (*connect.Response[agentv1.UpdateMemoryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	tags, err := evalNullableStringListValueFromProto(msg.Tags, "tags")
	if err != nil {
		return nil, err
	}
	metadata, err := evalNullableObjectFromProto(msg.Metadata, "metadata")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateMemory(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalMemoryInput{
			FixtureHash:    evalNullableStringFromProto(msg.FixtureHash),
			Title:          evalNullableStringFromProto(msg.Title),
			Summary:        evalNullableStringFromProto(msg.Summary),
			Details:        evalNullableStringFromProto(msg.Details),
			MemoryCategory: evalNullableStringFromProto(msg.MemoryCategory),
			MemoryType:     evalNullableStringFromProto(msg.MemoryType),
			Tags:           tags,
			Payload:        evalNullableValueFromProto(msg.Payload),
			Embedding:      evalNullableDoubleListFromProto(msg.Embedding),
			RemovedReason:  evalNullableStringFromProto(msg.RemovedReason),
			Metadata:       metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalMemoryToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateMemoryResponse{Memory: out}), nil
}

func (h *AgentEvalHandler) DeleteMemory(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteMemoryRequest],
) (*connect.Response[agentv1.DeleteMemoryResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteMemory(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteMemoryResponse{Deleted: true}), nil
}
