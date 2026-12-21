package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateBenchmark creates one scoped benchmark row.
func (s *AgentEvalService) CreateBenchmark(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalBenchmarkInput,
) (*store.AgentEvalBenchmarkRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	input.Identifier = strings.TrimSpace(input.Identifier)
	input.Name = strings.TrimSpace(input.Name)
	if err := validateEvalIdentifier(input.Identifier); err != nil {
		return nil, err
	}
	if err := validateEvalName("name", input.Name); err != nil {
		return nil, err
	}
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		generated, idErr := generateEvalPrefixedID("evb_")
		if idErr != nil {
			return nil, internalError("generate benchmark id", idErr)
		}
		input.ID = generated
	}
	rec, err := s.evalStore(normalized).CreateBenchmark(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create benchmark", err)
	}
	return rec, nil
}

// GetBenchmark returns one scoped or system benchmark.
func (s *AgentEvalService) GetBenchmark(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalBenchmarkRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetBenchmark(ctx, id)
	if err != nil {
		return nil, mapEvalStoreError("get benchmark", err)
	}
	return rec, nil
}

// ListBenchmarks lists visible benchmarks with normalized pagination.
func (s *AgentEvalService) ListBenchmarks(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalBenchmarksParams,
) ([]*store.AgentEvalBenchmarkRecord, int, error) {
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
	items, total, err := s.evalStore(normalized).ListBenchmarks(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list benchmarks", err)
	}
	return items, total, nil
}

// UpdateBenchmark patches one mutable scoped benchmark.
func (s *AgentEvalService) UpdateBenchmark(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalBenchmarkInput,
) (*store.AgentEvalBenchmarkRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if err := validateEvalName("name", name); err != nil {
			return nil, err
		}
		input.Name = &name
	}
	rec, err := s.evalStore(normalized).UpdateBenchmark(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update benchmark", err)
	}
	return rec, nil
}

// DeleteBenchmark removes one mutable scoped benchmark.
func (s *AgentEvalService) DeleteBenchmark(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteBenchmark(ctx, id); err != nil {
		return mapEvalStoreError("delete benchmark", err)
	}
	return nil
}

// CreateDataset creates one scoped dataset row.
func (s *AgentEvalService) CreateDataset(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalDatasetInput,
) (*store.AgentEvalDatasetRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	input.Identifier = strings.TrimSpace(input.Identifier)
	input.Name = strings.TrimSpace(input.Name)
	if err := validateEvalIdentifier(input.Identifier); err != nil {
		return nil, err
	}
	if err := validateEvalName("name", input.Name); err != nil {
		return nil, err
	}
	if input.BenchmarkID, err = normalizeEvalOptionalID(input.BenchmarkID, "benchmarkId"); err != nil {
		return nil, err
	}
	if input.SourceExperimentID, err = normalizeEvalOptionalID(
		input.SourceExperimentID, "sourceExperimentId"); err != nil {
		return nil, err
	}
	if input.EvalMode, err = validateEvalMode(input.EvalMode); err != nil {
		return nil, err
	}
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		generated, idErr := generateEvalPrefixedID("ds_")
		if idErr != nil {
			return nil, internalError("generate dataset id", idErr)
		}
		input.ID = generated
	}
	rec, err := s.evalStore(normalized).CreateDataset(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create dataset", err)
	}
	return rec, nil
}

// GetDataset returns one dataset and its active test cases.
func (s *AgentEvalService) GetDataset(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalDatasetRecord, []*store.AgentEvalTestCaseRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, nil, err
	}
	evalStore := s.evalStore(normalized)
	dataset, err := evalStore.GetDataset(ctx, id)
	if err != nil {
		return nil, nil, mapEvalStoreError("get dataset", err)
	}
	cases, _, err := evalStore.ListTestCases(ctx, store.ListAgentEvalTestCasesParams{
		DatasetID: dataset.ID,
	})
	if err != nil {
		return nil, nil, mapEvalStoreError("list dataset test cases", err)
	}
	return dataset, cases, nil
}

// ListDatasets lists visible datasets with normalized pagination.
func (s *AgentEvalService) ListDatasets(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalDatasetsParams,
) ([]*store.AgentEvalDatasetRecord, int, error) {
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
	items, total, err := s.evalStore(normalized).ListDatasets(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list datasets", err)
	}
	return items, total, nil
}

// UpdateDataset patches one mutable scoped dataset.
func (s *AgentEvalService) UpdateDataset(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalDatasetInput,
) (*store.AgentEvalDatasetRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if err := validateEvalName("name", name); err != nil {
			return nil, err
		}
		input.Name = &name
	}
	if input.BenchmarkID.Set && input.BenchmarkID.Value != nil {
		value, normalizeErr := normalizeEvalOptionalID(input.BenchmarkID.Value, "benchmarkId")
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		input.BenchmarkID.Value = value
	}
	if input.SourceExperimentID.Set && input.SourceExperimentID.Value != nil {
		value, normalizeErr := normalizeEvalOptionalID(
			input.SourceExperimentID.Value, "sourceExperimentId")
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		input.SourceExperimentID.Value = value
	}
	if input.EvalMode.Set && input.EvalMode.Value != nil {
		value, modeErr := validateEvalMode(input.EvalMode.Value)
		if modeErr != nil {
			return nil, modeErr
		}
		input.EvalMode.Value = value
	}
	rec, err := s.evalStore(normalized).UpdateDataset(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update dataset", err)
	}
	return rec, nil
}

// DeleteDataset removes one mutable scoped dataset.
func (s *AgentEvalService) DeleteDataset(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteDataset(ctx, id); err != nil {
		return mapEvalStoreError("delete dataset", err)
	}
	return nil
}
