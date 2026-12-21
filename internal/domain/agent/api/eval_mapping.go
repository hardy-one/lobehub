package api

import (
	"google.golang.org/protobuf/types/known/structpb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func evalRunStatusFromProto(value agentv1.AgentEvalRunStatus) (string, error) {
	switch value {
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_UNSPECIFIED:
		return "", nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE:
		return core.EvalRunStatusIdle, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_PENDING:
		return core.EvalRunStatusPending, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING:
		return core.EvalRunStatusRunning, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED:
		return core.EvalRunStatusCompleted, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_FAILED:
		return core.EvalRunStatusFailed, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_ABORTED:
		return core.EvalRunStatusAborted, nil
	case agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_EXTERNAL:
		return core.EvalRunStatusExternal, nil
	default:
		return "", invalidArgument("invalid run status")
	}
}

func evalRunStatusToProto(value string) agentv1.AgentEvalRunStatus {
	switch value {
	case core.EvalRunStatusIdle:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE
	case core.EvalRunStatusPending:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_PENDING
	case core.EvalRunStatusRunning:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING
	case core.EvalRunStatusCompleted:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED
	case core.EvalRunStatusFailed:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_FAILED
	case core.EvalRunStatusAborted:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_ABORTED
	case core.EvalRunStatusExternal:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_EXTERNAL
	default:
		return agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_UNSPECIFIED
	}
}

func evalRunTopicStatusFromProto(value agentv1.AgentEvalRunTopicStatus) (string, error) {
	switch value {
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_UNSPECIFIED:
		return "", nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PENDING:
		return core.EvalRunTopicStatusPending, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_RUNNING:
		return core.EvalRunTopicStatusRunning, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PASSED:
		return core.EvalRunTopicStatusPassed, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_FAILED:
		return core.EvalRunTopicStatusFailed, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_ERROR:
		return core.EvalRunTopicStatusError, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_TIMEOUT:
		return core.EvalRunTopicStatusTimeout, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_EXTERNAL:
		return core.EvalRunTopicStatusExternal, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_COMPLETED:
		return core.EvalRunTopicStatusCompleted, nil
	case agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_JUDGE_ERROR:
		return core.EvalRunTopicStatusJudgeError, nil
	default:
		return "", invalidArgument("invalid run topic status")
	}
}

func evalRunTopicStatusToProto(value string) agentv1.AgentEvalRunTopicStatus {
	switch value {
	case core.EvalRunTopicStatusPending:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PENDING
	case core.EvalRunTopicStatusRunning:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_RUNNING
	case core.EvalRunTopicStatusPassed:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PASSED
	case core.EvalRunTopicStatusFailed:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_FAILED
	case core.EvalRunTopicStatusError:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_ERROR
	case core.EvalRunTopicStatusTimeout:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_TIMEOUT
	case core.EvalRunTopicStatusExternal:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_EXTERNAL
	case core.EvalRunTopicStatusCompleted:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_COMPLETED
	case core.EvalRunTopicStatusJudgeError:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_JUDGE_ERROR
	default:
		return agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_UNSPECIFIED
	}
}

func evalMemoryLayerFromProto(value agentv1.AgentEvalMemoryLayer) (string, error) {
	switch value {
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_UNSPECIFIED:
		return "", nil
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_ACTIVITY:
		return core.EvalMemoryLayerActivity, nil
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT:
		return core.EvalMemoryLayerContext, nil
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_IDENTITY:
		return core.EvalMemoryLayerIdentity, nil
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_PERSONA:
		return core.EvalMemoryLayerPersona, nil
	case agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_PREFERENCE:
		return core.EvalMemoryLayerPreference, nil
	default:
		return "", invalidArgument("invalid eval memory layer")
	}
}

func evalMemoryLayerToProto(value string) agentv1.AgentEvalMemoryLayer {
	switch value {
	case core.EvalMemoryLayerActivity:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_ACTIVITY
	case core.EvalMemoryLayerContext:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT
	case core.EvalMemoryLayerIdentity:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_IDENTITY
	case core.EvalMemoryLayerPersona:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_PERSONA
	case core.EvalMemoryLayerPreference:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_PREFERENCE
	default:
		return agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_UNSPECIFIED
	}
}

func evalMemorySourceFromProto(value agentv1.AgentEvalMemorySource) (string, error) {
	switch value {
	case agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_UNSPECIFIED:
		return "", nil
	case agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT:
		return core.EvalMemorySourceAgent, nil
	case agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_FIXTURE:
		return core.EvalMemorySourceFixture, nil
	default:
		return "", invalidArgument("invalid eval memory source")
	}
}

func evalMemorySourceToProto(value string) agentv1.AgentEvalMemorySource {
	switch value {
	case core.EvalMemorySourceAgent:
		return agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT
	case core.EvalMemorySourceFixture:
		return agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_FIXTURE
	default:
		return agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_UNSPECIFIED
	}
}

func evalNullableStringFromProto(value *agentv1.EvalNullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(value.Value)
}

func evalNullableValueFromProto(value *agentv1.EvalNullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.SetOptional[any](nil)
	}
	return store.SetOptional[any](value.Value.AsInterface())
}

func evalNullableInt32FromProto(value *agentv1.EvalNullableInt32) store.Optional[*int] {
	if value == nil {
		return store.Optional[*int]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*int]()
	}
	converted := int(*value.Value)
	return store.SetOptional(&converted)
}

func evalNullableBoolFromProto(value *agentv1.EvalNullableBool) store.Optional[*bool] {
	if value == nil {
		return store.Optional[*bool]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*bool]()
	}
	return store.SetOptional(value.Value)
}

func evalNullableDoubleFromProto(value *agentv1.EvalNullableDouble) store.Optional[*float64] {
	if value == nil {
		return store.Optional[*float64]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*float64]()
	}
	return store.SetOptional(value.Value)
}

func evalNullableStringListFromProto(
	value *agentv1.EvalNullableStringList,
) store.Optional[[]string] {
	if value == nil {
		return store.Optional[[]string]{}
	}
	items := make([]string, len(value.Values))
	copy(items, value.Values)
	return store.SetOptional(items)
}

func evalNullableDoubleListFromProto(
	value *agentv1.EvalNullableDoubleList,
) store.Optional[[]float64] {
	if value == nil {
		return store.Optional[[]float64]{}
	}
	items := make([]float64, len(value.Values))
	copy(items, value.Values)
	return store.SetOptional(items)
}

func evalTagsToProto(tags []string) (*structpb.Value, error) {
	if tags == nil {
		return nil, nil
	}
	values := make([]any, len(tags))
	for index, tag := range tags {
		values[index] = tag
	}
	return structpb.NewValue(values)
}

func agentEvalBenchmarkToProto(
	rec *store.AgentEvalBenchmarkRecord,
) (*agentv1.AgentEvalBenchmark, error) {
	if rec == nil {
		return nil, nil
	}
	rubrics, err := toProtoValue(rec.Rubrics)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalBenchmark{
		Id:           rec.ID,
		Identifier:   rec.Identifier,
		Name:         rec.Name,
		Description:  rec.Description,
		Rubrics:      rubrics,
		ReferenceUrl: rec.ReferenceURL,
		Metadata:     metadata,
		IsSystem:     rec.IsSystem,
		AccessedAt:   accessed,
		CreatedAt:    created,
		UpdatedAt:    updated,
		UserId:       rec.UserID,
		WorkspaceId:  rec.WorkspaceID,
	}, nil
}

func agentEvalDatasetToProto(
	rec *store.AgentEvalDatasetRecord,
) (*agentv1.AgentEvalDataset, error) {
	if rec == nil {
		return nil, nil
	}
	evalConfig, err := toProtoValue(rec.EvalConfig)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalDataset{
		Id:                 rec.ID,
		BenchmarkId:        rec.BenchmarkID,
		Identifier:         rec.Identifier,
		UserId:             rec.UserID,
		Name:               rec.Name,
		Description:        rec.Description,
		EvalMode:           rec.EvalMode,
		EvalConfig:         evalConfig,
		Metadata:           metadata,
		AccessedAt:         accessed,
		CreatedAt:          created,
		UpdatedAt:          updated,
		SourceExperimentId: rec.SourceExperimentID,
		WorkspaceId:        rec.WorkspaceID,
	}, nil
}

func agentEvalEnvironmentToProto(
	rec *store.AgentEvalEnvironmentRecord,
) (*agentv1.AgentEvalEnvironment, error) {
	if rec == nil {
		return nil, nil
	}
	config, err := toProtoValue(rec.Config)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalEnvironment{
		Id:          rec.ID,
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		Identifier:  rec.Identifier,
		Name:        rec.Name,
		Description: rec.Description,
		Config:      config,
		Metadata:    metadata,
		AccessedAt:  accessed,
		CreatedAt:   created,
		UpdatedAt:   updated,
	}, nil
}

func agentEvalExperimentToProto(
	rec *store.AgentEvalExperimentRecord,
) (*agentv1.AgentEvalExperiment, error) {
	if rec == nil {
		return nil, nil
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalExperiment{
		Id:          rec.ID,
		UserId:      rec.UserID,
		Name:        rec.Name,
		Description: rec.Description,
		Metadata:    metadata,
		AccessedAt:  accessed,
		CreatedAt:   created,
		UpdatedAt:   updated,
		WorkspaceId: rec.WorkspaceID,
	}, nil
}

func agentEvalExperimentBenchmarkToProto(
	rec *store.AgentEvalExperimentBenchmarkRecord,
) (*agentv1.AgentEvalExperimentBenchmark, error) {
	if rec == nil {
		return nil, nil
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalExperimentBenchmark{
		ExperimentId: rec.ExperimentID,
		BenchmarkId:  rec.BenchmarkID,
		UserId:       rec.UserID,
		CreatedAt:    created,
		WorkspaceId:  rec.WorkspaceID,
	}, nil
}

func agentEvalRunToProto(rec *store.AgentEvalRunRecord) (*agentv1.AgentEvalRun, error) {
	if rec == nil {
		return nil, nil
	}
	config, err := toProtoValue(rec.Config)
	if err != nil {
		return nil, err
	}
	metrics, err := toProtoValue(rec.Metrics)
	if err != nil {
		return nil, err
	}
	startedAt, err := toProtoOptionalTimestamp(rec.StartedAt)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalRun{
		Id:            rec.ID,
		DatasetId:     rec.DatasetID,
		TargetAgentId: rec.TargetAgentID,
		UserId:        rec.UserID,
		Name:          rec.Name,
		Status:        evalRunStatusToProto(rec.Status),
		Config:        config,
		Metrics:       metrics,
		StartedAt:     startedAt,
		AccessedAt:    accessed,
		CreatedAt:     created,
		UpdatedAt:     updated,
		ExperimentId:  rec.ExperimentID,
		ParentRunId:   rec.ParentRunID,
		WorkspaceId:   rec.WorkspaceID,
	}, nil
}

func agentEvalRunTopicToProto(
	rec *store.AgentEvalRunTopicRecord,
) (*agentv1.AgentEvalRunTopic, error) {
	if rec == nil {
		return nil, nil
	}
	evalResult, err := toProtoValue(rec.EvalResult)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	status := agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_UNSPECIFIED
	if rec.Status != nil {
		status = evalRunTopicStatusToProto(*rec.Status)
	}
	return &agentv1.AgentEvalRunTopic{
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		RunId:       rec.RunID,
		TopicId:     rec.TopicID,
		TestCaseId:  rec.TestCaseID,
		Status:      status,
		Score:       rec.Score,
		Passed:      rec.Passed,
		EvalResult:  evalResult,
		CreatedAt:   created,
	}, nil
}

func agentEvalTestCaseToProto(
	rec *store.AgentEvalTestCaseRecord,
) (*agentv1.AgentEvalTestCase, error) {
	if rec == nil {
		return nil, nil
	}
	content, err := toProtoValue(rec.Content)
	if err != nil {
		return nil, err
	}
	evalConfig, err := toProtoValue(rec.EvalConfig)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &agentv1.AgentEvalTestCase{
		Id:            rec.ID,
		UserId:        rec.UserID,
		DatasetId:     rec.DatasetID,
		Content:       content,
		EvalMode:      rec.EvalMode,
		EvalConfig:    evalConfig,
		Metadata:      metadata,
		SortOrder:     int32PtrFromInt(rec.SortOrder),
		AccessedAt:    accessed,
		CreatedAt:     created,
		UpdatedAt:     updated,
		WorkspaceId:   rec.WorkspaceID,
		EnvironmentId: rec.EnvironmentID,
	}, nil
}

func agentEvalMemoryToProto(
	rec *store.AgentEvalMemoryRecord,
) (*agentv1.AgentEvalMemory, error) {
	if rec == nil {
		return nil, nil
	}
	tags, err := evalTagsToProto(rec.Tags)
	if err != nil {
		return nil, err
	}
	payload, err := toProtoValue(rec.Payload)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	capturedAt, err := toProtoTimestamp(rec.CapturedAt)
	if err != nil {
		return nil, err
	}
	accessed, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	created, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	embedding := make([]float64, len(rec.Embedding))
	copy(embedding, rec.Embedding)
	return &agentv1.AgentEvalMemory{
		Id:             rec.ID,
		UserId:         rec.UserID,
		WorkspaceId:    rec.WorkspaceID,
		RunId:          rec.RunID,
		TopicId:        rec.TopicID,
		ThreadId:       rec.ThreadID,
		AttemptId:      rec.AttemptID,
		Layer:          evalMemoryLayerToProto(rec.Layer),
		Source:         evalMemorySourceToProto(rec.Source),
		FixtureHash:    rec.FixtureHash,
		Title:          rec.Title,
		Summary:        rec.Summary,
		Details:        rec.Details,
		MemoryCategory: rec.MemoryCategory,
		MemoryType:     rec.MemoryType,
		Tags:           tags,
		Payload:        payload,
		Embedding:      embedding,
		CapturedAt:     capturedAt,
		RemovedReason:  rec.RemovedReason,
		Metadata:       metadata,
		AccessedAt:     accessed,
		CreatedAt:      created,
		UpdatedAt:      updated,
	}, nil
}
