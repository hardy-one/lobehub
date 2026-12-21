package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// InterventionService coordinates scoped intervention and resolution writes.
type InterventionService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
	cfg     resourceServiceConfig
}

// NewInterventionService creates the intervention application service.
func NewInterventionService(
	db *sql.DB,
	opts ...ResourceServiceOption,
) *InterventionService {
	cfg := newResourceServiceConfig(opts)
	return &InterventionService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
		cfg:     cfg,
	}
}

func (s *InterventionService) interventionStore(
	actor Actor,
) *store.AgentInterventionStore {
	return store.NewAgentInterventionStore(
		s.db,
		store.AgentInterventionStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
			Clock:       s.now,
		},
	)
}

// CreateBatch seals and persists one complete intervention batch.
func (s *InterventionService) CreateBatch(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentInterventionBatchInput,
) ([]*store.AgentInterventionRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	if input.Deadline.IsZero() || !input.Deadline.After(s.now()) {
		return nil, false, badRequest("deadline must be in the future")
	}
	items, created, err := s.interventionStore(normalized).CreateBatch(ctx, input)
	if err != nil {
		return nil, false, mapStoreError("create intervention batch", err)
	}
	return items, created, nil
}

// GetIntervention returns one scoped intervention item.
func (s *InterventionService) GetIntervention(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentInterventionRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.interventionStore(normalized).Get(ctx, id)
	if err != nil {
		return nil, mapStoreError("get intervention", err)
	}
	return rec, nil
}

// ListInterventions lists scoped intervention items with normalized paging.
func (s *InterventionService) ListInterventions(
	ctx context.Context,
	actor Actor,
	params store.ListAgentInterventionsParams,
) ([]*store.AgentInterventionRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.interventionStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list interventions", err)
	}
	return items, total, nil
}

// ResolveBatch atomically records one decision and links selected items.
func (s *InterventionService) ResolveBatch(
	ctx context.Context,
	actor Actor,
	input store.ResolveAgentInterventionBatchInput,
) (
	[]*store.AgentInterventionRecord,
	*store.AgentInterventionResolutionRecord,
	bool,
	error,
) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, nil, false, err
	}
	items, resolution, idempotent, err := s.interventionStore(normalized).ResolveBatch(ctx, input)
	if err != nil {
		return nil, nil, false, mapStoreError("resolve intervention batch", err)
	}
	if s.cfg.interventionResolvedHook != nil && resolution != nil {
		event := InterventionResolutionEvent{
			OperationID: input.OperationID,
			BatchID:     input.BatchID,
			Source:      resolution.Source,
			ActorID:     normalized.UserID,
			Action:      input.Action,
			Items:       items,
			Resolution:  resolution,
			Idempotent:  idempotent,
		}
		if hookErr := s.cfg.interventionResolvedHook(ctx, event); hookErr != nil {
			return nil, nil, false, mapStoreError("intervention resolved hook", hookErr)
		}
	}
	return items, resolution, idempotent, nil
}

// Cancel cancels one pending intervention item.
func (s *InterventionService) Cancel(
	ctx context.Context,
	actor Actor,
	id string,
	expectedVersion *int,
) (*store.AgentInterventionRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	rec, idempotent, err := s.interventionStore(normalized).Cancel(ctx, id, expectedVersion)
	if err != nil {
		return nil, false, mapStoreError("cancel intervention", err)
	}
	if s.cfg.interventionCancelledHook != nil && rec != nil {
		event := InterventionResolutionEvent{
			OperationID: rec.OperationID,
			BatchID:     rec.BatchID,
			Source:      rec.Source,
			ActorID:     normalized.UserID,
			Items:       []*store.AgentInterventionRecord{rec},
			Idempotent:  idempotent,
		}
		if hookErr := s.cfg.interventionCancelledHook(ctx, event); hookErr != nil {
			return nil, false, mapStoreError("intervention cancelled hook", hookErr)
		}
	}
	return rec, idempotent, nil
}

// GetResolution returns one scoped resolution by id or request id.
func (s *InterventionService) GetResolution(
	ctx context.Context,
	actor Actor,
	idOrRequestID string,
) (*store.AgentInterventionResolutionRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.interventionStore(normalized).GetResolution(ctx, idOrRequestID)
	if err != nil {
		return nil, mapStoreError("get intervention resolution", err)
	}
	return rec, nil
}

// ListResolutions lists scoped resolutions with normalized pagination.
func (s *InterventionService) ListResolutions(
	ctx context.Context,
	actor Actor,
	params store.ListAgentInterventionResolutionsParams,
) ([]*store.AgentInterventionResolutionRecord, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	items, total, err := s.interventionStore(normalized).ListResolutions(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list intervention resolutions", err)
	}
	return items, total, nil
}
