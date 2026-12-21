package api

import (
	"context"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func (h *AgentEvalHandler) CreateBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.CreateBenchmarkRequest],
) (*connect.Response[agentv1.CreateBenchmarkResponse], error) {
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
	input := store.CreateAgentEvalBenchmarkInput{
		Identifier:   msg.GetIdentifier(),
		Name:         msg.GetName(),
		Description:  msg.Description,
		Rubrics:      valueToAny(msg.GetRubrics()),
		ReferenceURL: msg.ReferenceUrl,
		Metadata:     metadata,
		IsSystem:     msg.GetIsSystem(),
	}
	rec, err := h.service.CreateBenchmark(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalBenchmarkToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateBenchmarkResponse{Benchmark: out}), nil
}

func (h *AgentEvalHandler) GetBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.GetBenchmarkRequest],
) (*connect.Response[agentv1.GetBenchmarkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetBenchmark(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalBenchmarkToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetBenchmarkResponse{Benchmark: out}), nil
}

func (h *AgentEvalHandler) ListBenchmarks(
	ctx context.Context,
	req *connect.Request[agentv1.ListBenchmarksRequest],
) (*connect.Response[agentv1.ListBenchmarksResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListBenchmarks(ctx, appActor(actor),
		store.ListAgentEvalBenchmarksParams{
			IncludeSystem: evalBoolOr(msg.IncludeSystem, true),
			Keyword:       msg.Keyword,
			Limit:         int(msg.GetLimit()),
			Offset:        int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalBenchmark, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalBenchmarkToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListBenchmarksResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateBenchmarkRequest],
) (*connect.Response[agentv1.UpdateBenchmarkResponse], error) {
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
	rec, err := h.service.UpdateBenchmark(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalBenchmarkInput{
			Name:         msg.Name,
			Description:  evalNullableStringFromProto(msg.Description),
			Rubrics:      valueToAny(msg.Rubrics),
			ReferenceURL: evalNullableStringFromProto(msg.ReferenceUrl),
			Metadata:     metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalBenchmarkToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateBenchmarkResponse{Benchmark: out}), nil
}

func (h *AgentEvalHandler) DeleteBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteBenchmarkRequest],
) (*connect.Response[agentv1.DeleteBenchmarkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteBenchmark(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteBenchmarkResponse{Deleted: true}), nil
}

func (h *AgentEvalHandler) CreateDataset(
	ctx context.Context,
	req *connect.Request[agentv1.CreateDatasetRequest],
) (*connect.Response[agentv1.CreateDatasetResponse], error) {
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
	rec, err := h.service.CreateDataset(ctx, appActor(actor), store.CreateAgentEvalDatasetInput{
		BenchmarkID:        msg.BenchmarkId,
		SourceExperimentID: msg.SourceExperimentId,
		Identifier:         msg.GetIdentifier(),
		Name:               msg.GetName(),
		Description:        msg.Description,
		EvalMode:           msg.EvalMode,
		EvalConfig:         evalConfig,
		Metadata:           metadata,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalDatasetToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateDatasetResponse{Dataset: out}), nil
}

func (h *AgentEvalHandler) GetDataset(
	ctx context.Context,
	req *connect.Request[agentv1.GetDatasetRequest],
) (*connect.Response[agentv1.GetDatasetResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	dataset, cases, err := h.service.GetDataset(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalDatasetToProto(dataset)
	if err != nil {
		return nil, internalError()
	}
	casesOut := make([]*agentv1.AgentEvalTestCase, 0, len(cases))
	for _, rec := range cases {
		mapped, mapErr := agentEvalTestCaseToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		casesOut = append(casesOut, mapped)
	}
	return connect.NewResponse(&agentv1.GetDatasetResponse{
		Dataset:   out,
		TestCases: casesOut,
	}), nil
}

func (h *AgentEvalHandler) ListDatasets(
	ctx context.Context,
	req *connect.Request[agentv1.ListDatasetsRequest],
) (*connect.Response[agentv1.ListDatasetsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListDatasets(ctx, appActor(actor),
		store.ListAgentEvalDatasetsParams{
			BenchmarkID:        msg.BenchmarkId,
			SourceExperimentID: msg.SourceExperimentId,
			Keyword:            msg.Keyword,
			IncludeSystem:      evalBoolOr(msg.IncludeSystem, true),
			Limit:              int(msg.GetLimit()),
			Offset:             int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalDataset, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalDatasetToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListDatasetsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateDataset(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateDatasetRequest],
) (*connect.Response[agentv1.UpdateDatasetResponse], error) {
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
	rec, err := h.service.UpdateDataset(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalDatasetInput{
			BenchmarkID:        evalNullableStringFromProto(msg.BenchmarkId),
			SourceExperimentID: evalNullableStringFromProto(msg.SourceExperimentId),
			Name:               msg.Name,
			Description:        evalNullableStringFromProto(msg.Description),
			EvalMode:           evalNullableStringFromProto(msg.EvalMode),
			EvalConfig:         evalConfig,
			Metadata:           metadata,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalDatasetToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateDatasetResponse{Dataset: out}), nil
}

func (h *AgentEvalHandler) DeleteDataset(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteDatasetRequest],
) (*connect.Response[agentv1.DeleteDatasetResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteDataset(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteDatasetResponse{Deleted: true}), nil
}
