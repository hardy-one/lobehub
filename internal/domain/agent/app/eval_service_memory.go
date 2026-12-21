package app

import (
	"context"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// CreateMemory creates one eval memory row for a visible run and attempt.
func (s *AgentEvalService) CreateMemory(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentEvalMemoryInput,
) (*store.AgentEvalMemoryRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	input.RunID = strings.TrimSpace(input.RunID)
	input.AttemptID = strings.TrimSpace(input.AttemptID)
	if input.RunID == "" || input.AttemptID == "" {
		return nil, badRequest("runId and attemptId are required")
	}
	if err := core.ValidateEvalMemoryLayer(input.Layer); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateEvalMemorySource(input.Source); err != nil {
		return nil, validationError(err)
	}
	if input.Payload == nil {
		return nil, badRequest("payload is required")
	}
	if err := core.ValidateEvalEmbedding(input.Embedding); err != nil {
		return nil, validationError(err)
	}
	if input.TopicID, err = normalizeEvalOptionalID(input.TopicID, "topicId"); err != nil {
		return nil, err
	}
	if input.ThreadID, err = normalizeEvalOptionalID(input.ThreadID, "threadId"); err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).CreateMemory(ctx, input)
	if err != nil {
		return nil, mapEvalStoreError("create memory", err)
	}
	return rec, nil
}

// GetMemory returns one scoped eval memory.
func (s *AgentEvalService) GetMemory(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentEvalMemoryRecord, error) {
	normalized, err := s.evalScope(ctx, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.evalStore(normalized).GetMemory(ctx, id)
	if err != nil {
		return nil, mapEvalStoreError("get memory", err)
	}
	return rec, nil
}

// ListMemories lists scoped eval memories with normalized pagination.
func (s *AgentEvalService) ListMemories(
	ctx context.Context,
	actor Actor,
	params store.ListAgentEvalMemoriesParams,
) ([]*store.AgentEvalMemoryRecord, int, error) {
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
	if params.Layer != nil {
		layer := strings.TrimSpace(*params.Layer)
		if err := core.ValidateEvalMemoryLayer(layer); err != nil {
			return nil, 0, validationError(err)
		}
		params.Layer = &layer
	}
	if params.Source != nil {
		source := strings.TrimSpace(*params.Source)
		if err := core.ValidateEvalMemorySource(source); err != nil {
			return nil, 0, validationError(err)
		}
		params.Source = &source
	}
	items, total, err := s.evalStore(normalized).ListMemories(ctx, params)
	if err != nil {
		return nil, 0, mapEvalStoreError("list memories", err)
	}
	return items, total, nil
}

// UpdateMemory patches one scoped eval memory.
func (s *AgentEvalService) UpdateMemory(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentEvalMemoryInput,
) (*store.AgentEvalMemoryRecord, error) {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return nil, err
	}
	if input.Payload.Set && input.Payload.Value == nil {
		return nil, badRequest("payload must not be null")
	}
	if input.Embedding.Set {
		if err := core.ValidateEvalEmbedding(input.Embedding.Value); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.evalStore(normalized).UpdateMemory(ctx, id, input)
	if err != nil {
		return nil, mapEvalStoreError("update memory", err)
	}
	return rec, nil
}

// DeleteMemory removes one scoped eval memory.
func (s *AgentEvalService) DeleteMemory(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, err := s.evalScope(ctx, actor, true)
	if err != nil {
		return err
	}
	if err := s.evalStore(normalized).DeleteMemory(ctx, id); err != nil {
		return mapEvalStoreError("delete memory", err)
	}
	return nil
}
