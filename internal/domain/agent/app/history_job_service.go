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

// HistoryJobService implements history job bookkeeping and association rules
// over PostgreSQL. It does not drain, replay or execute history jobs.
type HistoryJobService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewHistoryJobService creates the history job application service.
func NewHistoryJobService(db *sql.DB, opts ...ResourceServiceOption) *HistoryJobService {
	cfg := newResourceServiceConfig(opts)
	return &HistoryJobService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     cfg.clock,
	}
}

func (s *HistoryJobService) historyStore(actor Actor) *store.AgentHistoryJobStore {
	return store.NewAgentHistoryJobStore(s.db, store.AgentHistoryJobStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapHistoryJobError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("target reference not found")
	}
	if errors.Is(err, store.ErrNotFound) {
		return notFound("history job not found")
	}
	return mapStoreError(operation, err)
}

// CreateJob creates one pending history job and its associations.
func (s *HistoryJobService) CreateJob(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentHistoryJobInput,
) (*store.AgentHistoryJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	jobType := strings.TrimSpace(input.Type)
	if err := core.ValidateHistoryJobType(jobType); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateHistoryJobPayload(jobType, input.Payload); err != nil {
		return nil, validationError(err)
	}
	targetUser := strings.TrimSpace(input.TargetUserID)
	if targetUser == "" {
		targetUser = normalized.UserID
	}
	if targetUser != normalized.UserID {
		return nil, badRequest("target_user_id must be the caller")
	}
	targetWorkspace := ""
	if input.TargetWorkspaceID != nil {
		targetWorkspace = strings.TrimSpace(*input.TargetWorkspaceID)
	}
	if targetWorkspace != "" && targetWorkspace != normalized.WorkspaceID {
		role, roleErr := s.members.ActiveRole(ctx, targetWorkspace, normalized.UserID)
		if errors.Is(roleErr, store.ErrNotMember) {
			return nil, forbidden("target workspace membership required")
		}
		if roleErr != nil {
			return nil, mapStoreError("resolve target workspace role", roleErr)
		}
		if !core.CanWriteWorkspace(role) {
			return nil, forbidden("target workspace viewers cannot perform this action")
		}
	}
	if jobType == core.HistoryJobTypeTransfer && normalized.WorkspaceID == targetWorkspace {
		return nil, failedPrecondition("source and target scopes must differ for transfer jobs")
	}
	input.Type = jobType
	input.TargetUserID = targetUser
	input.TargetWorkspaceID = workspaceIDPtr(targetWorkspace)
	now := s.now().UTC()
	topics := make([]store.AgentHistoryJobTopicInput, len(input.Topics))
	for index, topic := range input.Topics {
		activityAt := topic.ActivityAt
		if activityAt.IsZero() {
			activityAt = now
		}
		topics[index] = topic
		topics[index].ActivityAt = activityAt.UTC()
	}
	input.Topics = topics
	if input.TotalTopics < 0 {
		return nil, badRequest("total_topics must not be negative")
	}
	if len(topics) > 0 && input.TotalTopics > 0 && input.TotalTopics != len(topics) {
		return nil, badRequest("total_topics must match topics length")
	}
	id, err := generateHistoryJobID()
	if err != nil {
		return nil, internalError("generate history job id", err)
	}
	input.ID = id
	rec, err := s.historyStore(normalized).Create(ctx, input)
	if err != nil {
		return nil, mapHistoryJobError("create agent history job", err)
	}
	return rec, nil
}

// GetJob returns one visible history job with associations.
func (s *HistoryJobService) GetJob(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentHistoryJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("history job id is required")
	}
	rec, err := s.historyStore(normalized).Get(ctx, id)
	if err != nil {
		return nil, mapHistoryJobError("get agent history job", err)
	}
	return rec, nil
}

// ListJobs lists visible history jobs with associations.
func (s *HistoryJobService) ListJobs(
	ctx context.Context,
	actor Actor,
	params store.ListAgentHistoryJobsParams,
) ([]*store.AgentHistoryJobRecord, int, error) {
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
	if params.Status != nil && strings.TrimSpace(*params.Status) != "" {
		if err := core.ValidateHistoryJobStatus(*params.Status); err != nil {
			return nil, 0, validationError(err)
		}
	}
	if params.Type != nil && strings.TrimSpace(*params.Type) != "" {
		if err := core.ValidateHistoryJobType(*params.Type); err != nil {
			return nil, 0, validationError(err)
		}
	}
	items, total, err := s.historyStore(normalized).List(ctx, params)
	if err != nil {
		return nil, 0, mapHistoryJobError("list agent history jobs", err)
	}
	return items, total, nil
}

// UpdateStatus advances one visible job's status and progress.
func (s *HistoryJobService) UpdateStatus(
	ctx context.Context,
	actor Actor,
	id string,
	input store.UpdateAgentHistoryJobStatusInput,
) (*store.AgentHistoryJobRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("history job id is required")
	}
	if err := core.ValidateHistoryJobStatus(input.Status); err != nil {
		return nil, validationError(err)
	}
	if input.CompletedTopics != nil && *input.CompletedTopics < 0 {
		return nil, badRequest("completed_topics must not be negative")
	}
	rec, err := s.historyStore(normalized).UpdateStatus(ctx, id, input)
	if err != nil {
		return nil, mapHistoryJobError("update agent history job status", err)
	}
	return rec, nil
}

// PrioritizeTopic marks one pending job's topic as prioritized.
func (s *HistoryJobService) PrioritizeTopic(
	ctx context.Context,
	actor Actor,
	jobID, topicID string,
) (*store.AgentHistoryJobTopicRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(jobID) == "" || strings.TrimSpace(topicID) == "" {
		return nil, badRequest("job id and topic id are required")
	}
	rec, err := s.historyStore(normalized).PrioritizeTopic(ctx, jobID, topicID)
	if err != nil {
		return nil, mapHistoryJobError("prioritize agent history job topic", err)
	}
	return rec, nil
}

// DeleteJob deletes one visible history job; junction rows cascade.
func (s *HistoryJobService) DeleteJob(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("history job id is required")
	}
	deleted, err := s.historyStore(normalized).Delete(ctx, id)
	if err != nil {
		return false, mapHistoryJobError("delete agent history job", err)
	}
	return deleted, nil
}
