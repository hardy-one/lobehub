package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateExperiment creates one experiment and its benchmark links.
func (s *AgentEvalService) CreateExperiment(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalExperimentInput,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	bool,
	error,
) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, nil, false, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if err := validateEvalName("name", input.Name); err != nil {
		return nil, nil, false, err
	}
	benchmarkIDs, err := core.NormalizeExperimentBenchmarkIDs(input.BenchmarkIDs, true)
	if err != nil {
		return nil, nil, false, validationError(err)
	}
	input.BenchmarkIDs = benchmarkIDs
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		generated, idErr := generateEvalPrefixedID("exp_")
		if idErr != nil {
			return nil, nil, false, internalError("generate experiment id", idErr)
		}
		input.ID = generated
	}
	rec, links, created, err := s.evalStore(normalized).CreateExperiment(ctx, input)
	if err != nil {
		return nil, nil, false, mapEvalStoreError("create experiment", err)
	}
	return rec, links, created, nil
}

// GetExperiment returns an experiment and its linked rows.
func (s *AgentEvalService) GetExperiment(
	ctx context.Context,
	actor Actor,
	id string,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	[]*store.AgentEvalDatasetRecord,
	[]*store.AgentEvalRunRecord,
	error,
) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	rec, links, datasets, runs, err := s.evalStore(normalized).GetExperiment(ctx, id)
	if err != nil {
		return nil, nil, nil, nil, mapEvalStoreError("get experiment", err)
	}
	return rec, links, datasets, runs, nil
}

// ListExperiments lists scoped experiments with normalized pagination.
func (s *AgentEvalService) ListExperiments(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalExperimentsParams,
) ([]*store.AgentEvalExperimentRecord, int, error) {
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
	items, total, err := s.evalStore(normalized).ListExperiments(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list experiments", err)
	}
	return items, total, nil
}

// UpdateExperiment patches one scoped experiment and optionally replaces its
// benchmark links.
func (s *AgentEvalService) UpdateExperiment(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalExperimentInput,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	error,
) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, nil, err
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if err := validateEvalName("name", name); err != nil {
			return nil, nil, err
		}
		input.Name = &name
	}
	if input.BenchmarkIDs.Set {
		ids, normalizeErr := core.NormalizeExperimentBenchmarkIDs(
			input.BenchmarkIDs.Value, false)
		if normalizeErr != nil {
			return nil, nil, validationError(normalizeErr)
		}
		input.BenchmarkIDs.Value = ids
	}
	rec, links, err := s.evalStore(normalized).UpdateExperiment(ctx, id, input)
	if err != nil {
		return nil, nil, mapEvalStoreError("update experiment", err)
	}
	return rec, links, nil
}

// DeleteExperiment detaches or deletes its runs before deleting the experiment.
func (s *AgentEvalService) DeleteExperiment(
	ctx context.Context,
	actor Actor,
	id string,
	deleteRuns bool,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteExperiment(ctx, id, deleteRuns); err != nil {
		return mapEvalStoreError("delete experiment", err)
	}
	return nil
}

// AddExperimentBenchmark idempotently links one benchmark to an experiment.
func (s *AgentEvalService) AddExperimentBenchmark(
	ctx context.Context,
	actor Actor,
	experimentID, benchmarkID string,
) (*store.AgentEvalExperimentBenchmarkRecord, bool, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, false, err
	}
	link, created, err := s.evalStore(normalized).AddExperimentBenchmark(
		ctx, experimentID, benchmarkID)
	if err != nil {
		return nil, false, mapEvalStoreError("add experiment benchmark", err)
	}
	return link, created, nil
}

// RemoveExperimentBenchmark detaches one benchmark from an experiment.
func (s *AgentEvalService) RemoveExperimentBenchmark(
	ctx context.Context,
	actor Actor,
	experimentID, benchmarkID string,
) (bool, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return false, err
	}
	removed, err := s.evalStore(normalized).RemoveExperimentBenchmark(
		ctx, experimentID, benchmarkID)
	if err != nil {
		return false, mapEvalStoreError("remove experiment benchmark", err)
	}
	return removed, nil
}
