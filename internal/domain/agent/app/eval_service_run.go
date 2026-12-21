package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateRun creates one run row. A supplied id is idempotent when immutable
// create parameters match an existing run in the same scope.
func (s *AgentEvalService) CreateRun(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalRunInput,
) (*store.AgentEvalRunRecord, bool, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, false, err
	}
	status, err := core.NormalizeEvalRunInitialStatus(input.Status)
	if err != nil {
		return nil, false, validationError(err)
	}
	input.Status = status
	input.DatasetID = strings.TrimSpace(input.DatasetID)
	if input.DatasetID == "" {
		return nil, false, badRequest("datasetId is required")
	}
	if input.TargetAgentID, err = normalizeEvalOptionalID(
		input.TargetAgentID, "targetAgentId"); err != nil {
		return nil, false, err
	}
	if input.ExperimentID, err = normalizeEvalOptionalID(
		input.ExperimentID, "experimentId"); err != nil {
		return nil, false, err
	}
	if input.ParentRunID, err = normalizeEvalOptionalID(
		input.ParentRunID, "parentRunId"); err != nil {
		return nil, false, err
	}
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		generated, idErr := generateEvalPrefixedID("run_")
		if idErr != nil {
			return nil, false, internalError("generate run id", idErr)
		}
		input.ID = generated
	}
	rec, created, err := s.evalStore(normalized).CreateRun(ctx, input)
	if err != nil {
		return nil, false, mapEvalStoreError("create run", err)
	}
	return rec, created, nil
}

// GetRun returns one scoped run.
func (s *AgentEvalService) GetRun(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalRunRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetRun(ctx, id)
	if err != nil {
		return nil, mapEvalStoreError("get run", err)
	}
	return rec, nil
}

func validateRunListParams(
	params store.ListAgentEvalRunsParams,
) (store.ListAgentEvalRunsParams, error) {
	limit, offset, err := validateEvalListLimit(params.Limit, params.Offset)
	if err != nil {
		return params, err
	}
	params.Limit = limit
	params.Offset = offset
	if params.Status != nil {
		status := strings.TrimSpace(*params.Status)
		if !core.IsEvalRunStatus(status) {
			return params, badRequest("invalid run status filter")
		}
		params.Status = &status
	}
	return params, nil
}

// ListRuns lists scoped runs with filters and normalized pagination.
func (s *AgentEvalService) ListRuns(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalRunsParams,
) ([]*store.AgentEvalRunRecord, int, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, 0, err
	}
	params, err = validateRunListParams(params)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.evalStore(normalized).ListRuns(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list runs", err)
	}
	return items, total, nil
}

// UpdateRun patches one scoped run.
func (s *AgentEvalService) UpdateRun(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalRunInput,
) (*store.AgentEvalRunRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	if input.DatasetID != nil {
		value := strings.TrimSpace(*input.DatasetID)
		if value == "" {
			return nil, badRequest("datasetId must not be blank")
		}
		input.DatasetID = &value
	}
	if input.TargetAgentID.Set && input.TargetAgentID.Value != nil {
		value, normalizeErr := normalizeEvalOptionalID(
			input.TargetAgentID.Value, "targetAgentId")
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		input.TargetAgentID.Value = value
	}
	if input.ExperimentID.Set && input.ExperimentID.Value != nil {
		value, normalizeErr := normalizeEvalOptionalID(
			input.ExperimentID.Value, "experimentId")
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		input.ExperimentID.Value = value
	}
	rec, err := s.evalStore(normalized).UpdateRun(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update run", err)
	}
	return rec, nil
}

// UpdateRunStatus advances one run through its state machine.
func (s *AgentEvalService) UpdateRunStatus(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalRunStatusInput,
) (*store.AgentEvalRunRecord, bool, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, false, err
	}
	if !core.IsEvalRunStatus(input.Status) {
		return nil, false, badRequest("invalid run status")
	}
	if input.ExpectedStatus != nil && !core.IsEvalRunStatus(*input.ExpectedStatus) {
		return nil, false, badRequest("invalid expected run status")
	}
	rec, idempotent, err := s.evalStore(normalized).UpdateRunStatus(ctx, id, input)
	if err != nil {
		return nil, false, mapEvalStoreError("update run status", err)
	}
	return rec, idempotent, nil
}

// DeleteRun removes one scoped run.
func (s *AgentEvalService) DeleteRun(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteRun(ctx, id); err != nil {
		return mapEvalStoreError("delete run", err)
	}
	return nil
}

// GetRunResults returns one run and all its run-topic results.
func (s *AgentEvalService) GetRunResults(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalRunRecord, []*store.AgentEvalRunTopicRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, nil, err
	}
	run, items, err := s.evalStore(normalized).GetRunResults(ctx, id)
	if err != nil {
		return nil, nil, mapEvalStoreError("get run results", err)
	}
	return run, items, nil
}

// CreateRunTopic links one case result to a run.
func (s *AgentEvalService) CreateRunTopic(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalRunTopicInput,
) (*store.AgentEvalRunTopicRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	status, err := core.NormalizeEvalRunTopicInitialStatus(input.Status)
	if err != nil {
		return nil, validationError(err)
	}
	input.Status = status
	input.RunID = strings.TrimSpace(input.RunID)
	input.TopicID = strings.TrimSpace(input.TopicID)
	input.TestCaseID = strings.TrimSpace(input.TestCaseID)
	if input.RunID == "" || input.TopicID == "" || input.TestCaseID == "" {
		return nil, badRequest("runId, topicId and testCaseId are required")
	}
	rec, err := s.evalStore(normalized).CreateRunTopic(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create run topic", err)
	}
	return rec, nil
}

// GetRunTopic returns one run-topic association.
func (s *AgentEvalService) GetRunTopic(
	ctx context.Context,
	actor Actor,
	runID, topicID string,
) (*store.AgentEvalRunTopicRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetRunTopic(ctx, runID, topicID)
	if err != nil {
		return nil, mapEvalStoreError("get run topic", err)
	}
	return rec, nil
}

// ListRunTopics lists run-topic associations with pagination.
func (s *AgentEvalService) ListRunTopics(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalRunTopicsParams,
) ([]*store.AgentEvalRunTopicRecord, int, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, 0, err
	}
	limit, offset, err := validateEvalListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	if params.Status != nil {
		status := strings.TrimSpace(*params.Status)
		if !core.IsEvalRunTopicStatus(status) {
			return nil, 0, badRequest("invalid run topic status filter")
		}
		params.Status = &status
	}
	items, total, err := s.evalStore(normalized).ListRunTopics(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list run topics", err)
	}
	return items, total, nil
}

// UpdateRunTopic patches one case result.
func (s *AgentEvalService) UpdateRunTopic(
	ctx context.Context,
	actor Actor,
	runID, topicID string,
	input store.UpdateAgentEvalRunTopicInput,
) (*store.AgentEvalRunTopicRecord, bool, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, false, err
	}
	if input.Status != nil && !core.IsEvalRunTopicStatus(*input.Status) {
		return nil, false, badRequest("invalid run topic status")
	}
	if input.ExpectedStatus != nil && !core.IsEvalRunTopicStatus(*input.ExpectedStatus) {
		return nil, false, badRequest("invalid expected run topic status")
	}
	rec, idempotent, err := s.evalStore(normalized).UpdateRunTopic(
		ctx, runID, topicID, input)
	if err != nil {
		return nil, false, mapEvalStoreError("update run topic", err)
	}
	return rec, idempotent, nil
}

// DeleteRunTopic removes one run-topic association.
func (s *AgentEvalService) DeleteRunTopic(
	ctx context.Context,
	actor Actor,
	runID, topicID string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteRunTopic(ctx, runID, topicID); err != nil {
		return mapEvalStoreError("delete run topic", err)
	}
	return nil
}
