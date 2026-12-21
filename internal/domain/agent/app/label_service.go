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

// LabelService implements agent label registry and assignment application
// rules over the PostgreSQL store.
type LabelService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewLabelService creates the agent label application service.
func NewLabelService(db *sql.DB, opts ...ResourceServiceOption) *LabelService {
	cfg := newResourceServiceConfig(opts)
	return &LabelService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *LabelService) labelStore(actor Actor) *store.AgentLabelStore {
	return store.NewAgentLabelStore(s.db, store.AgentLabelStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func labelStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound("resource not found")
	default:
		return mapStoreError("agent label", err)
	}
}

// CreateLabel creates one scoped label.
func (s *LabelService) CreateLabel(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentLabelInput,
) (*store.AgentLabelRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if err := core.ValidateLabelName(input.Name); err != nil {
		return nil, validationError(err)
	}
	if input.Color != nil {
		if err := core.ValidateLabelColor(*input.Color); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.labelStore(normalized).CreateLabel(ctx, input)
	if err != nil {
		return nil, mapStoreError("create agent label", err)
	}
	return rec, nil
}

// GetLabel returns one scoped label.
func (s *LabelService) GetLabel(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentLabelRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := s.labelStore(normalized).GetLabel(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent label not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent label", err)
	}
	return rec, nil
}

// ListLabels lists scoped labels with optional query/archived filtering.
func (s *LabelService) ListLabels(
	ctx context.Context,
	actor Actor,
	params store.ListAgentLabelsParams,
) ([]*store.AgentLabelRecord, int, error) {
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.labelStore(normalized).ListLabels(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list agent labels", err)
	}
	return items, total, nil
}

// UpdateLabel patches one scoped label.
func (s *LabelService) UpdateLabel(
	ctx context.Context,
	actor Actor,
	id string,
	update store.AgentLabelUpdate,
) (*store.AgentLabelRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if update.Empty() {
		return nil, badRequest("at least one updatable field is required")
	}
	if update.Name.Set {
		trimmed := strings.TrimSpace(update.Name.Value)
		if err := core.ValidateLabelName(trimmed); err != nil {
			return nil, validationError(err)
		}
		update.Name = store.SetOptional(trimmed)
	}
	if update.Color.Set && update.Color.Value != nil {
		if err := core.ValidateLabelColor(*update.Color.Value); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.labelStore(normalized).UpdateLabel(ctx, id, update)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent label not found")
	}
	if err != nil {
		return nil, mapStoreError("update agent label", err)
	}
	return rec, nil
}

// DeleteLabel hard-deletes one scoped label and cascades assignments.
func (s *LabelService) DeleteLabel(ctx context.Context, actor Actor, id string) (string, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", false, err
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "", false, badRequest("id is required")
	}
	deleted, err := s.labelStore(normalized).DeleteLabel(ctx, trimmed)
	if err != nil {
		return "", false, mapStoreError("delete agent label", err)
	}
	return trimmed, deleted, nil
}

// SetAgentLabels replaces the full label set of one visible listed agent.
func (s *LabelService) SetAgentLabels(
	ctx context.Context,
	actor Actor,
	agentID string,
	labelIDs []string,
) ([]string, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, badRequest("agent id is required")
	}
	ids, err := s.labelStore(normalized).SetAgentLabels(ctx, agentID, labelIDs)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, notFound("agent not found in current scope")
		case errors.Is(err, store.ErrLabelNotFound):
			return nil, notFound("agent label not found in current scope")
		default:
			return nil, mapStoreError("set agent labels", err)
		}
	}
	return ids, nil
}

// ToggleAgentLabel applies or removes one label for one visible listed agent.
func (s *LabelService) ToggleAgentLabel(
	ctx context.Context,
	actor Actor,
	agentID, labelID string,
	assigned bool,
) ([]string, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, badRequest("agent id is required")
	}
	if strings.TrimSpace(labelID) == "" {
		return nil, badRequest("label id is required")
	}
	ids, err := s.labelStore(normalized).ToggleAgentLabel(ctx, agentID, labelID, assigned)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, notFound("agent not found in current scope")
		case errors.Is(err, store.ErrLabelNotFound):
			return nil, notFound("agent label not found in current scope")
		default:
			return nil, mapStoreError("toggle agent label", err)
		}
	}
	return ids, nil
}

// ListAssignments lists scoped label assignments with optional filters.
func (s *LabelService) ListAssignments(
	ctx context.Context,
	actor Actor,
	params store.ListAgentLabelAssignmentsParams,
) ([]*store.AgentLabelAssignmentRecord, int, error) {
	limit, offset, err := normalizeResourceListLimit(params.Limit, params.Offset)
	if err != nil {
		return nil, 0, err
	}
	params.Limit = limit
	params.Offset = offset
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.labelStore(normalized).ListAssignments(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list agent label assignments", err)
	}
	return items, total, nil
}
