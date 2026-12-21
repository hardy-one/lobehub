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

// CronJobService implements cron job configuration and state management over
// PostgreSQL. It does not run a scheduler or execute jobs.
type CronJobService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewCronJobService creates the cron job application service.
func NewCronJobService(db *sql.DB, opts ...ResourceServiceOption) *CronJobService {
	cfg := newResourceServiceConfig(opts)
	return &CronJobService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *CronJobService) cronStore(actor Actor) *store.AgentCronJobStore {
	return store.NewAgentCronJobStore(s.db, store.AgentCronJobStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapCronJobError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("agent or group not found")
	}
	if errors.Is(err, store.ErrNotFound) {
		return notFound("cron job not found")
	}
	return mapStoreError(operation, err)
}

// CreateJob creates one scoped cron job for a visible live agent.
func (s *CronJobService) CreateJob(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentCronJobInput,
) (*store.AgentCronJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.AgentID) == "" {
		return nil, badRequest("agent id is required")
	}
	if err := core.ValidateCronPattern(input.CronPattern); err != nil {
		return nil, validationError(err)
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, badRequest("content is required")
	}
	if err := core.ValidateCronMaxExecutions(input.MaxExecutions); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateExecutionConditions(input.ExecutionConditions); err != nil {
		return nil, validationError(err)
	}
	if input.Timezone != nil && strings.TrimSpace(*input.Timezone) != "" {
		if err := core.ValidateCronTimezone(*input.Timezone); err != nil {
			return nil, validationError(err)
		}
	}
	id, err := generateCronJobID()
	if err != nil {
		return nil, internalError("generate cron job id", err)
	}
	input.ID = id
	rec, err := s.cronStore(normalized).Create(ctx, input)
	if err != nil {
		return nil, mapCronJobError("create agent cron job", err)
	}
	return rec, nil
}

// GetJob returns one live scoped cron job.
func (s *CronJobService) GetJob(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentCronJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("cron job id is required")
	}
	rec, err := s.cronStore(normalized).Get(ctx, id)
	if err != nil {
		return nil, mapCronJobError("get agent cron job", err)
	}
	return rec, nil
}

// ListJobs lists scoped cron jobs for visible live agents.
func (s *CronJobService) ListJobs(
	ctx context.Context,
	actor Actor,
	params store.ListAgentCronJobsParams,
) ([]*store.AgentCronJobRecord, int, error) {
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
	items, total, err := s.cronStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapCronJobError("list agent cron jobs", err)
	}
	return items, total, nil
}

// UpdateJob patches one live scoped cron job.
func (s *CronJobService) UpdateJob(
	ctx context.Context,
	actor Actor,
	id string,
	update store.AgentCronJobUpdate,
) (*store.AgentCronJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("cron job id is required")
	}
	if update.Empty() {
		return nil, badRequest("at least one updatable field is required")
	}
	if update.CronPattern.Set {
		if err := core.ValidateCronPattern(update.CronPattern.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Timezone.Set && update.Timezone.Value != nil {
		if err := core.ValidateCronTimezone(*update.Timezone.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Content.Set && strings.TrimSpace(update.Content.Value) == "" {
		return nil, badRequest("content must not be blank")
	}
	if update.MaxExecutions.Set {
		if err := core.ValidateCronMaxExecutions(update.MaxExecutions.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.ExecutionConditions.Set {
		if err := core.ValidateExecutionConditions(update.ExecutionConditions.Value); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.cronStore(normalized).Update(ctx, id, update)
	if err != nil {
		return nil, mapCronJobError("update agent cron job", err)
	}
	return rec, nil
}

// DeleteJob soft-deletes one live scoped cron job.
func (s *CronJobService) DeleteJob(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, *time.Time, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, nil, err
	}
	if strings.TrimSpace(id) == "" {
		return false, nil, badRequest("cron job id is required")
	}
	deleted, deletedAt, err := s.cronStore(normalized).Delete(ctx, id)
	if err != nil {
		return false, nil, mapCronJobError("delete agent cron job", err)
	}
	return deleted, deletedAt, nil
}

// PauseJob sets enabled=false on one live scoped cron job.
func (s *CronJobService) PauseJob(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentCronJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("cron job id is required")
	}
	rec, err := s.cronStore(normalized).Pause(ctx, id)
	if err != nil {
		return nil, mapCronJobError("pause agent cron job", err)
	}
	return rec, nil
}

// ResumeJob enables one live scoped cron job, optionally resetting counters.
func (s *CronJobService) ResumeJob(
	ctx context.Context,
	actor Actor,
	id string,
	resetExecutions bool,
	maxExecutions *int,
) (*store.AgentCronJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("cron job id is required")
	}
	if maxExecutions != nil {
		if err := core.ValidateCronMaxExecutions(maxExecutions); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.cronStore(normalized).Resume(ctx, id, resetExecutions, maxExecutions)
	if err != nil {
		return nil, mapCronJobError("resume agent cron job", err)
	}
	return rec, nil
}
