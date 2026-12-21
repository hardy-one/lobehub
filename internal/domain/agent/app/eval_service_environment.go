package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateEnvironment creates one reusable case environment.
func (s *AgentEvalService) CreateEnvironment(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalEnvironmentInput,
) (*store.AgentEvalEnvironmentRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if err := validateEvalName("name", input.Name); err != nil {
		return nil, err
	}
	if input.Identifier, err = validateEvalOptionalIdentifier(
		input.Identifier, "identifier"); err != nil {
		return nil, err
	}
	if input.Config == nil {
		return nil, badRequest("config is required")
	}
	rec, err := s.evalStore(normalized).CreateEnvironment(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create environment", err)
	}
	return rec, nil
}

// GetEnvironment returns one scoped or system environment.
func (s *AgentEvalService) GetEnvironment(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalEnvironmentRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetEnvironment(ctx, id)
	if err != nil {
		return nil, mapEvalStoreError("get environment", err)
	}
	return rec, nil
}

// ListEnvironments lists visible environments with normalized pagination.
func (s *AgentEvalService) ListEnvironments(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalEnvironmentsParams,
) ([]*store.AgentEvalEnvironmentRecord, int, error) {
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
	items, total, err := s.evalStore(normalized).ListEnvironments(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list environments", err)
	}
	return items, total, nil
}

// UpdateEnvironment patches one mutable scoped environment.
func (s *AgentEvalService) UpdateEnvironment(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalEnvironmentInput,
) (*store.AgentEvalEnvironmentRecord, error) {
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
	if input.Identifier.Set && input.Identifier.Value != nil {
		value, identifierErr := validateEvalOptionalIdentifier(
			input.Identifier.Value, "identifier")
		if identifierErr != nil {
			return nil, identifierErr
		}
		input.Identifier.Value = value
	}
	rec, err := s.evalStore(normalized).UpdateEnvironment(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update environment", err)
	}
	return rec, nil
}

// DeleteEnvironment removes one mutable scoped environment.
func (s *AgentEvalService) DeleteEnvironment(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteEnvironment(ctx, id); err != nil {
		return mapEvalStoreError("delete environment", err)
	}
	return nil
}

func (s *AgentEvalService) prepareTestCaseInput(
	input store.CreateAgentEvalTestCaseInput,
) (store.CreateAgentEvalTestCaseInput, error) {
	if input.Content == nil {
		return input, badRequest("content is required")
	}
	var err error
	if input.EnvironmentID, err = normalizeEvalOptionalID(
		input.EnvironmentID, "environmentId"); err != nil {
		return input, err
	}
	if input.EvalMode, err = validateEvalMode(input.EvalMode); err != nil {
		return input, err
	}
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		generated, idErr := generateEvalPrefixedID("case_")
		if idErr != nil {
			return input, internalError("generate test case id", idErr)
		}
		input.ID = generated
	}
	return input, nil
}

// CreateTestCase creates one case in a writable dataset.
func (s *AgentEvalService) CreateTestCase(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalTestCaseInput,
) (*store.AgentEvalTestCaseRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	input, err = s.prepareTestCaseInput(input)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).CreateTestCase(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create test case", err)
	}
	return rec, nil
}

// BatchCreateTestCases creates cases in one writable dataset transaction.
func (s *AgentEvalService) BatchCreateTestCases(
	ctx context.Context,
	actor Actor,
	datasetID string,
	inputs []store.CreateAgentEvalTestCaseInput,
) ([]*store.AgentEvalTestCaseRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	datasetID = strings.TrimSpace(datasetID)
	if datasetID == "" {
		return nil, badRequest("datasetId is required")
	}
	if len(inputs) == 0 {
		return []*store.AgentEvalTestCaseRecord{}, nil
	}
	prepared := make([]store.CreateAgentEvalTestCaseInput, 0, len(inputs))
	for _, input := range inputs {
		input.DatasetID = datasetID
		next, prepareErr := s.prepareTestCaseInput(input)
		if prepareErr != nil {
			return nil, prepareErr
		}
		prepared = append(prepared, next)
	}
	recs, err := s.evalStore(normalized).BatchCreateTestCases(ctx, datasetID, prepared)
	if err != nil {
		return nil, mapEvalStoreError("batch create test cases", err)
	}
	return recs, nil
}

// GetTestCase returns one scoped or system test case.
func (s *AgentEvalService) GetTestCase(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalTestCaseRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetTestCase(ctx, id)
	if err != nil {
		return nil, mapEvalStoreError("get test case", err)
	}
	return rec, nil
}

// ListTestCases lists cases for one dataset with pagination.
func (s *AgentEvalService) ListTestCases(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalTestCasesParams,
) ([]*store.AgentEvalTestCaseRecord, int, error) {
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
	items, total, err := s.evalStore(normalized).ListTestCases(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list test cases", err)
	}
	return items, total, nil
}

// UpdateTestCase patches one mutable scoped case.
func (s *AgentEvalService) UpdateTestCase(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalTestCaseInput,
) (*store.AgentEvalTestCaseRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	if input.EnvironmentID.Set && input.EnvironmentID.Value != nil {
		value, normalizeErr := normalizeEvalOptionalID(
			input.EnvironmentID.Value, "environmentId")
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		input.EnvironmentID.Value = value
	}
	if input.EvalMode.Set && input.EvalMode.Value != nil {
		value, modeErr := validateEvalMode(input.EvalMode.Value)
		if modeErr != nil {
			return nil, modeErr
		}
		input.EvalMode.Value = value
	}
	rec, err := s.evalStore(normalized).UpdateTestCase(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update test case", err)
	}
	return rec, nil
}

// DeleteTestCase removes one mutable scoped case.
func (s *AgentEvalService) DeleteTestCase(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteTestCase(ctx, id); err != nil {
		return mapEvalStoreError("delete test case", err)
	}
	return nil
}
