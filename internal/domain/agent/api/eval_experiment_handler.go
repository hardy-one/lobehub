package api

import (
	"context"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func mapExperimentBenchmarks(
	recs []*store.AgentEvalExperimentBenchmarkRecord,
) ([]*agentv1.AgentEvalExperimentBenchmark, error) {
	out := make([]*agentv1.AgentEvalExperimentBenchmark, 0, len(recs))
	for _, rec := range recs {
		mapped, err := agentEvalExperimentBenchmarkToProto(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func mapDatasets(
	recs []*store.AgentEvalDatasetRecord,
) ([]*agentv1.AgentEvalDataset, error) {
	out := make([]*agentv1.AgentEvalDataset, 0, len(recs))
	for _, rec := range recs {
		mapped, err := agentEvalDatasetToProto(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func mapRuns(recs []*store.AgentEvalRunRecord) ([]*agentv1.AgentEvalRun, error) {
	out := make([]*agentv1.AgentEvalRun, 0, len(recs))
	for _, rec := range recs {
		mapped, err := agentEvalRunToProto(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func (h *AgentEvalHandler) CreateExperiment(
	ctx context.Context,
	req *connect.Request[agentv1.CreateExperimentRequest],
) (*connect.Response[agentv1.CreateExperimentResponse], error) {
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
	rec, links, created, err := h.service.CreateExperiment(ctx, appActor(actor),
		store.CreateAgentEvalExperimentInput{
			ID:           msg.GetId(),
			Name:         msg.GetName(),
			Description:  msg.Description,
			Metadata:     metadata,
			BenchmarkIDs: msg.GetBenchmarkIds(),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	experiment, err := agentEvalExperimentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	benchmarks, err := mapExperimentBenchmarks(links)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateExperimentResponse{
		Experiment: experiment,
		Benchmarks: benchmarks,
		Created:    created,
	}), nil
}

func (h *AgentEvalHandler) GetExperiment(
	ctx context.Context,
	req *connect.Request[agentv1.GetExperimentRequest],
) (*connect.Response[agentv1.GetExperimentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, links, datasets, runs, err := h.service.GetExperiment(
		ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	experiment, err := agentEvalExperimentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	benchmarks, err := mapExperimentBenchmarks(links)
	if err != nil {
		return nil, internalError()
	}
	datasetsOut, err := mapDatasets(datasets)
	if err != nil {
		return nil, internalError()
	}
	runsOut, err := mapRuns(runs)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetExperimentResponse{
		Experiment: experiment,
		Benchmarks: benchmarks,
		Datasets:   datasetsOut,
		Runs:       runsOut,
	}), nil
}

func (h *AgentEvalHandler) ListExperiments(
	ctx context.Context,
	req *connect.Request[agentv1.ListExperimentsRequest],
) (*connect.Response[agentv1.ListExperimentsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	items, total, err := h.service.ListExperiments(ctx, appActor(actor),
		store.ListAgentEvalExperimentsParams{
			Keyword: msg.Keyword,
			Limit:   int(msg.GetLimit()),
			Offset:  int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalExperiment, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalExperimentToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListExperimentsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateExperiment(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateExperimentRequest],
) (*connect.Response[agentv1.UpdateExperimentResponse], error) {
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
	rec, links, err := h.service.UpdateExperiment(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalExperimentInput{
			Name:         msg.Name,
			Description:  evalNullableStringFromProto(msg.Description),
			Metadata:     metadata,
			BenchmarkIDs: evalNullableStringListFromProto(msg.BenchmarkIds),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	experiment, err := agentEvalExperimentToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	benchmarks, err := mapExperimentBenchmarks(links)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateExperimentResponse{
		Experiment: experiment,
		Benchmarks: benchmarks,
	}), nil
}

func (h *AgentEvalHandler) DeleteExperiment(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteExperimentRequest],
) (*connect.Response[agentv1.DeleteExperimentResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := h.service.DeleteExperiment(
		ctx, appActor(actor), msg.GetId(), msg.GetDeleteRuns()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteExperimentResponse{Deleted: true}), nil
}

func (h *AgentEvalHandler) AddExperimentBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.AddExperimentBenchmarkRequest],
) (*connect.Response[agentv1.AddExperimentBenchmarkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	link, created, err := h.service.AddExperimentBenchmark(
		ctx, appActor(actor), msg.GetExperimentId(), msg.GetBenchmarkId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalExperimentBenchmarkToProto(link)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.AddExperimentBenchmarkResponse{
		Benchmark: out,
		Created:   created,
	}), nil
}

func (h *AgentEvalHandler) RemoveExperimentBenchmark(
	ctx context.Context,
	req *connect.Request[agentv1.RemoveExperimentBenchmarkRequest],
) (*connect.Response[agentv1.RemoveExperimentBenchmarkResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	removed, err := h.service.RemoveExperimentBenchmark(
		ctx, appActor(actor), msg.GetExperimentId(), msg.GetBenchmarkId())
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.RemoveExperimentBenchmarkResponse{
		Removed: removed,
	}), nil
}
