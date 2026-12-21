package api

import (
	"context"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func (h *AgentEvalHandler) CreateEnvironment(
	ctx context.Context,
	req *connect.Request[agentv1.CreateEnvironmentRequest],
) (*connect.Response[agentv1.CreateEnvironmentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	metadata, err := evalJSONObjectFromValue(msg.GetMetadata(), "metadata")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateEnvironment(ctx, appActor(actor),
		store.CreateAgentEvalEnvironmentInput{
			Identifier:  msg.Identifier,
			Name:        msg.GetName(),
			Description: msg.Description,
			Config:      valueToAny(msg.GetConfig()),
			Metadata:    metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalEnvironmentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateEnvironmentResponse{Environment: out}), nil
}

func (h *AgentEvalHandler) GetEnvironment(
	ctx context.Context,
	req *connect.Request[agentv1.GetEnvironmentRequest],
) (*connect.Response[agentv1.GetEnvironmentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetEnvironment(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalEnvironmentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetEnvironmentResponse{Environment: out}), nil
}

func (h *AgentEvalHandler) ListEnvironments(
	ctx context.Context,
	req *connect.Request[agentv1.ListEnvironmentsRequest],
) (*connect.Response[agentv1.ListEnvironmentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListEnvironments(ctx, appActor(actor),
		store.ListAgentEvalEnvironmentsParams{
			Keyword:       msg.Keyword,
			IncludeSystem: evalBoolOr(msg.IncludeSystem, true),
			Limit:         int(msg.GetLimit()),
			Offset:        int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalEnvironment, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalEnvironmentToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListEnvironmentsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateEnvironment(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateEnvironmentRequest],
) (*connect.Response[agentv1.UpdateEnvironmentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	metadata, err := evalNullableObjectFromProto(msg.Metadata, "metadata")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateEnvironment(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalEnvironmentInput{
			Name:        msg.Name,
			Description: evalNullableStringFromProto(msg.Description),
			Identifier:  evalNullableStringFromProto(msg.Identifier),
			Config:      valueToAny(msg.GetConfig()),
			Metadata:    metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalEnvironmentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateEnvironmentResponse{Environment: out}), nil
}

func (h *AgentEvalHandler) DeleteEnvironment(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteEnvironmentRequest],
) (*connect.Response[agentv1.DeleteEnvironmentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteEnvironment(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteEnvironmentResponse{Deleted: true}), nil
}

func (h *AgentEvalHandler) CreateTestCase(
	ctx context.Context,
	req *connect.Request[agentv1.CreateTestCaseRequest],
) (*connect.Response[agentv1.CreateTestCaseResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	evalConfig, err := evalJSONObjectFromValue(msg.GetEvalConfig(), "evalConfig")
	if err != nil {
		return nil, err
	}
	metadata, err := evalJSONObjectFromValue(msg.GetMetadata(), "metadata")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateTestCase(ctx, appActor(actor),
		store.CreateAgentEvalTestCaseInput{
			DatasetID:     msg.GetDatasetId(),
			Content:       valueToAny(msg.GetContent()),
			EnvironmentID: msg.EnvironmentId,
			EvalMode:      msg.EvalMode,
			EvalConfig:    evalConfig,
			Metadata:      metadata,
			SortOrder:     intPtrFromInt32(msg.SortOrder),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalTestCaseToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateTestCaseResponse{TestCase: out}), nil
}

func (h *AgentEvalHandler) BatchCreateTestCases(
	ctx context.Context,
	req *connect.Request[agentv1.BatchCreateTestCasesRequest],
) (*connect.Response[agentv1.BatchCreateTestCasesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	inputs := make([]store.CreateAgentEvalTestCaseInput, 0, len(msg.GetCases()))
	for _, item := range msg.GetCases() {
		if item == nil {
			return nil, invalidArgument("cases must not contain null entries")
		}
		evalConfig, evalErr := evalJSONObjectFromValue(item.GetEvalConfig(), "evalConfig")
		if evalErr != nil {
			return nil, evalErr
		}
		metadata, metadataErr := evalJSONObjectFromValue(item.GetMetadata(), "metadata")
		if metadataErr != nil {
			return nil, metadataErr
		}
		inputs = append(inputs, store.CreateAgentEvalTestCaseInput{
			DatasetID:     msg.GetDatasetId(),
			Content:       valueToAny(item.GetContent()),
			EnvironmentID: item.EnvironmentId,
			EvalMode:      item.EvalMode,
			EvalConfig:    evalConfig,
			Metadata:      metadata,
			SortOrder:     intPtrFromInt32(item.SortOrder),
		})
	}
	recs, err := h.service.BatchCreateTestCases(
		ctx, appActor(actor), msg.GetDatasetId(), inputs)
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalTestCase, 0, len(recs))
	for _, rec := range recs {
		mapped, mapErr := agentEvalTestCaseToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.BatchCreateTestCasesResponse{
		Items: out,
		Count: int32Value(len(out)),
	}), nil
}

func (h *AgentEvalHandler) GetTestCase(
	ctx context.Context,
	req *connect.Request[agentv1.GetTestCaseRequest],
) (*connect.Response[agentv1.GetTestCaseResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetTestCase(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalTestCaseToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetTestCaseResponse{TestCase: out}), nil
}

func (h *AgentEvalHandler) ListTestCases(
	ctx context.Context,
	req *connect.Request[agentv1.ListTestCasesRequest],
) (*connect.Response[agentv1.ListTestCasesResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListTestCases(ctx, appActor(actor),
		store.ListAgentEvalTestCasesParams{
			DatasetID:      msg.GetDatasetId(),
			IncludeRetired: msg.GetIncludeRetired(),
			Keyword:        msg.Keyword,
			Limit:          int(msg.GetLimit()),
			Offset:         int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalTestCase, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalTestCaseToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListTestCasesResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateTestCase(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateTestCaseRequest],
) (*connect.Response[agentv1.UpdateTestCaseResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	evalConfig, err := evalNullableObjectFromProto(msg.EvalConfig, "evalConfig")
	if err != nil {
		return nil, err
	}
	metadata, err := evalNullableObjectFromProto(msg.Metadata, "metadata")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateTestCase(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalTestCaseInput{
			EnvironmentID: evalNullableStringFromProto(msg.EnvironmentId),
			Content:       valueToAny(msg.GetContent()),
			EvalMode:      evalNullableStringFromProto(msg.EvalMode),
			EvalConfig:    evalConfig,
			Metadata:      metadata,
			SortOrder:     evalNullableInt32FromProto(msg.SortOrder),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalTestCaseToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateTestCaseResponse{TestCase: out}), nil
}

func (h *AgentEvalHandler) DeleteTestCase(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteTestCaseRequest],
) (*connect.Response[agentv1.DeleteTestCaseResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteTestCase(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteTestCaseResponse{Deleted: true}), nil
}
