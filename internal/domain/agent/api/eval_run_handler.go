package api

import (
	"context"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func (h *AgentEvalHandler) CreateRun(
	ctx context.Context,
	req *connect.Request[agentv1.CreateRunRequest],
) (*connect.Response[agentv1.CreateRunResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunStatusFromProto(msg.GetStatus())
	if err != nil {
		return nil, err
	}
	rec, created, err := h.service.CreateRun(ctx, appActor(actor),
		store.CreateAgentEvalRunInput{
			ID:            msg.GetId(),
			DatasetID:     msg.GetDatasetId(),
			TargetAgentID: msg.TargetAgentId,
			Name:          msg.Name,
			Status:        status,
			Config:        valueToAny(msg.GetConfig()),
			ExperimentID:  msg.ExperimentId,
			ParentRunID:   msg.ParentRunId,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateRunResponse{
		Run:     out,
		Created: created,
	}), nil
}

func (h *AgentEvalHandler) GetRun(
	ctx context.Context,
	req *connect.Request[agentv1.GetRunRequest],
) (*connect.Response[agentv1.GetRunResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetRun(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetRunResponse{Run: out}), nil
}

func (h *AgentEvalHandler) ListRuns(
	ctx context.Context,
	req *connect.Request[agentv1.ListRunsRequest],
) (*connect.Response[agentv1.ListRunsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunStatusOptional(msg.Status)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListRuns(ctx, appActor(actor),
		store.ListAgentEvalRunsParams{
			DatasetID:     msg.DatasetId,
			ExperimentID:  msg.ExperimentId,
			BenchmarkID:   msg.BenchmarkId,
			TargetAgentID: msg.TargetAgentId,
			Status:        status,
			Keyword:       msg.Keyword,
			Limit:         int(msg.GetLimit()),
			Offset:        int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := mapRuns(items)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.ListRunsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateRun(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateRunRequest],
) (*connect.Response[agentv1.UpdateRunResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	var datasetID *string
	datasetPatch := evalNullableStringFromProto(msg.DatasetId)
	if datasetPatch.Set {
		if datasetPatch.Value == nil {
			return nil, invalidArgument("datasetId must not be blank")
		}
		datasetID = datasetPatch.Value
	}
	rec, err := h.service.UpdateRun(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalRunInput{
			Name:          evalNullableStringFromProto(msg.Name),
			DatasetID:     datasetID,
			TargetAgentID: evalNullableStringFromProto(msg.TargetAgentId),
			ExperimentID:  evalNullableStringFromProto(msg.ExperimentId),
			Config:        evalNullableValueFromProto(msg.Config),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateRunResponse{Run: out}), nil
}

func (h *AgentEvalHandler) UpdateRunStatus(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateRunStatusRequest],
) (*connect.Response[agentv1.UpdateRunStatusResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunStatusRequired(msg.GetStatus())
	if err != nil {
		return nil, err
	}
	expected, err := evalRunStatusOptional(msg.ExpectedStatus)
	if err != nil {
		return nil, err
	}
	startedAt, err := timeFromProtoOptional(msg.GetStartedAt())
	if err != nil {
		return nil, err
	}
	rec, idempotent, err := h.service.UpdateRunStatus(ctx, appActor(actor), msg.GetId(),
		store.UpdateAgentEvalRunStatusInput{
			Status:         status,
			ExpectedStatus: expected,
			Metrics:        evalNullableValueFromProto(msg.Metrics),
			StartedAt:      startedAt,
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateRunStatusResponse{
		Run:        out,
		Idempotent: idempotent,
	}), nil
}

func (h *AgentEvalHandler) DeleteRun(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteRunRequest],
) (*connect.Response[agentv1.DeleteRunResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.DeleteRun(ctx, appActor(actor), req.Msg.GetId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteRunResponse{Deleted: true}), nil
}

func (h *AgentEvalHandler) GetRunResults(
	ctx context.Context,
	req *connect.Request[agentv1.GetRunResultsRequest],
) (*connect.Response[agentv1.GetRunResultsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	run, items, err := h.service.GetRunResults(ctx, appActor(actor), req.Msg.GetId())
	if err != nil {
		return nil, mapAppError(err)
	}
	runOut, err := agentEvalRunToProto(run)
	if err != nil {
		return nil, internalError()
	}
	itemOut := make([]*agentv1.AgentEvalRunTopic, 0, len(items))
	for _, item := range items {
		mapped, mapErr := agentEvalRunTopicToProto(item)
		if mapErr != nil {
			return nil, internalError()
		}
		itemOut = append(itemOut, mapped)
	}
	return connect.NewResponse(&agentv1.GetRunResultsResponse{
		Run:   runOut,
		Items: itemOut,
		Total: int32Value(len(itemOut)),
	}), nil
}

func (h *AgentEvalHandler) CreateRunTopic(
	ctx context.Context,
	req *connect.Request[agentv1.CreateRunTopicRequest],
) (*connect.Response[agentv1.CreateRunTopicResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunTopicStatusFromProto(msg.GetStatus())
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateRunTopic(ctx, appActor(actor),
		store.CreateAgentEvalRunTopicInput{
			RunID:      msg.GetRunId(),
			TopicID:    msg.GetTopicId(),
			TestCaseID: msg.GetTestCaseId(),
			Status:     status,
			Score:      msg.Score,
			Passed:     msg.Passed,
			EvalResult: valueToAny(msg.GetEvalResult()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunTopicToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.CreateRunTopicResponse{RunTopic: out}), nil
}

func (h *AgentEvalHandler) GetRunTopic(
	ctx context.Context,
	req *connect.Request[agentv1.GetRunTopicRequest],
) (*connect.Response[agentv1.GetRunTopicResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.GetRunTopic(
		ctx, appActor(actor), msg.GetRunId(), msg.GetTopicId())
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunTopicToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.GetRunTopicResponse{RunTopic: out}), nil
}

func (h *AgentEvalHandler) ListRunTopics(
	ctx context.Context,
	req *connect.Request[agentv1.ListRunTopicsRequest],
) (*connect.Response[agentv1.ListRunTopicsResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunTopicStatusOptional(msg.Status)
	if err != nil {
		return nil, err
	}
	items, total, err := h.service.ListRunTopics(ctx, appActor(actor),
		store.ListAgentEvalRunTopicsParams{
			RunID:      msg.RunId,
			TestCaseID: msg.TestCaseId,
			TopicID:    msg.TopicId,
			Status:     status,
			Limit:      int(msg.GetLimit()),
			Offset:     int(msg.GetOffset()),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out := make([]*agentv1.AgentEvalRunTopic, 0, len(items))
	for _, rec := range items {
		mapped, mapErr := agentEvalRunTopicToProto(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		out = append(out, mapped)
	}
	return connect.NewResponse(&agentv1.ListRunTopicsResponse{
		Items: out,
		Total: int32Value(total),
	}), nil
}

func (h *AgentEvalHandler) UpdateRunTopic(
	ctx context.Context,
	req *connect.Request[agentv1.UpdateRunTopicRequest],
) (*connect.Response[agentv1.UpdateRunTopicResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	status, err := evalRunTopicStatusOptional(msg.Status)
	if err != nil {
		return nil, err
	}
	expected, err := evalRunTopicStatusOptional(msg.ExpectedStatus)
	if err != nil {
		return nil, err
	}
	rec, idempotent, err := h.service.UpdateRunTopic(
		ctx, appActor(actor), msg.GetRunId(), msg.GetTopicId(),
		store.UpdateAgentEvalRunTopicInput{
			Status:         status,
			ExpectedStatus: expected,
			Score:          evalNullableDoubleFromProto(msg.Score),
			Passed:         evalNullableBoolFromProto(msg.Passed),
			EvalResult:     evalNullableValueFromProto(msg.EvalResult),
		})
	if err != nil {
		return nil, mapAppError(err)
	}
	out, err := agentEvalRunTopicToProto(rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&agentv1.UpdateRunTopicResponse{
		RunTopic:   out,
		Idempotent: idempotent,
	}), nil
}

func (h *AgentEvalHandler) DeleteRunTopic(
	ctx context.Context,
	req *connect.Request[agentv1.DeleteRunTopicRequest],
) (*connect.Response[agentv1.DeleteRunTopicResponse], error) {
	actor, err := resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := h.service.DeleteRunTopic(
		ctx, appActor(actor), msg.GetRunId(), msg.GetTopicId()); err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&agentv1.DeleteRunTopicResponse{Deleted: true}), nil
}
