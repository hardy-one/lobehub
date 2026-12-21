package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// AgentEvalService coordinates scoped eval data management, state machines,
// references and persistence. It never executes evaluations or calls models.
type AgentEvalService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewAgentEvalService creates the eval application service.
func NewAgentEvalService(db *sql.DB, opts ...ResourceServiceOption) *AgentEvalService {
	cfg := newResourceServiceConfig(opts)
	return &AgentEvalService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *AgentEvalService) evalStore(actor Actor) *store.AgentEvalStore {
	return store.NewAgentEvalStore(s.db, store.AgentEvalStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *AgentEvalService) evalScope(
	ctx context.Context,
	actor Actor,
	requireWrite bool,
) (Actor, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, requireWrite)
	return normalized, err
}

func mapEvalStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrEvalIDConflict):
		return conflict("eval resource already exists")
	case errors.Is(err, store.ErrEvalIdentifierConflict):
		return conflict("eval identifier already exists in this scope")
	case errors.Is(err, store.ErrEvalAssociationConflict):
		return conflict("eval association already exists")
	case errors.Is(err, store.ErrEvalInvalidState):
		return failedPrecondition("eval state transition is not allowed")
	case errors.Is(err, store.ErrEvalFixedDataset):
		return failedPrecondition("Lobe Bench dataset cases are fixed after creation")
	default:
		return mapStoreError(operation, err)
	}
}

func normalizeEvalOptionalID(value *string, field string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, badRequest(field + " must not be blank")
	}
	return &trimmed, nil
}

func validateEvalName(field string, value string) error {
	if err := core.ValidateEvalName(field, value); err != nil {
		return validationError(err)
	}
	return nil
}

func validateEvalIdentifier(value string) error {
	if err := core.ValidateEvalIdentifier(value); err != nil {
		return validationError(err)
	}
	return nil
}

func validateEvalMode(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, badRequest("evalMode must not be blank")
	}
	if err := core.ValidateEvalMode(&trimmed); err != nil {
		return nil, validationError(err)
	}
	return &trimmed, nil
}

func validateEvalOptionalIdentifier(value *string, field string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, badRequest(field + " must not be blank")
	}
	if err := core.ValidateOptionalEvalIdentifier(&trimmed); err != nil {
		return nil, validationError(err)
	}
	return &trimmed, nil
}

func validateEvalListLimit(limit, offset int) (int, int, error) {
	return normalizeResourceListLimit(limit, offset)
}
