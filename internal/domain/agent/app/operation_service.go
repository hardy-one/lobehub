package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// OperationService coordinates scoped operation persistence and transitions.
type OperationService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewOperationService creates the operation application service.
func NewOperationService(
	db *sql.DB,
	opts ...ResourceServiceOption,
) *OperationService {
	cfg := newResourceServiceConfig(opts)
	return &OperationService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *OperationService) operationStore(actor Actor) *store.AgentOperationStore {
	return store.NewAgentOperationStore(s.db, store.AgentOperationStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

// CreateOperation creates or idempotently reinitializes one operation.
func (s *OperationService) CreateOperation(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentOperationInput,
) (*store.AgentOperationRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	rec, created, err := s.operationStore(normalized).Create(ctx, input)
	if err != nil {
		return nil, false, mapStoreError("create operation", err)
	}
	return rec, created, nil
}

// GetOperation returns one operation visible in the caller's scope.
func (s *OperationService) GetOperation(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentOperationRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.operationStore(normalized).Get(ctx, id)
	if err != nil {
		return nil, mapStoreError("get operation", err)
	}
	return rec, nil
}

// ListOperations lists scoped operations with normalized pagination.
func (s *OperationService) ListOperations(
	ctx context.Context,
	actor Actor,
	params store.ListAgentOperationsParams,
) ([]*store.AgentOperationRecord, int, error) {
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
	items, total, err := s.operationStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list operations", err)
	}
	return items, total, nil
}

// UpdateOperationStatus advances one operation through its state machine.
func (s *OperationService) UpdateOperationStatus(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentOperationStatusInput,
) (*store.AgentOperationRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	rec, idempotent, err := s.operationStore(normalized).UpdateStatus(ctx, id, input)
	if err != nil {
		return nil, false, mapStoreError("update operation status", err)
	}
	return rec, idempotent, nil
}
