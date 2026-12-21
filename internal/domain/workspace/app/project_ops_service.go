package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ProjectOpsService is the app-layer entry point for project completion
// reviews, sites, agent bindings and chat-group bindings. Each method binds
// the verified actor scope and shared clock to a per-request store.
type ProjectOpsService struct {
	db  *sql.DB
	now func() time.Time
}

// NewProjectOpsService creates a project operations service over db.
func NewProjectOpsService(db *sql.DB, opts ...ServiceOption) *ProjectOpsService {
	probe := &LifecycleService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(probe)
		}
	}
	return &ProjectOpsService{db: db, now: probe.now}
}

func validateProjectOpsActor(actor Actor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return fmt.Errorf("%w: user id is required", store.ErrInvalidInput)
	}
	return nil
}

func (s *ProjectOpsService) projectOpsOptions(actor Actor) store.ProjectOpsStoreOptions {
	return store.ProjectOpsStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	}
}

func (s *ProjectOpsService) reviewStore(actor Actor) *store.ProjectCompletionReviewStore {
	return store.NewProjectCompletionReviewStore(s.db, s.projectOpsOptions(actor))
}

func (s *ProjectOpsService) siteStore(actor Actor) *store.ProjectSiteStore {
	return store.NewProjectSiteStore(s.db, s.projectOpsOptions(actor))
}

func (s *ProjectOpsService) agentStore(actor Actor) *store.ProjectAgentStore {
	return store.NewProjectAgentStore(s.db, s.projectOpsOptions(actor))
}

func (s *ProjectOpsService) chatGroupStore(actor Actor) *store.ProjectChatGroupStore {
	return store.NewProjectChatGroupStore(s.db, s.projectOpsOptions(actor))
}

// RequestProjectCompletion moves a project into reviewing status.
func (s *ProjectOpsService) RequestProjectCompletion(
	ctx context.Context,
	actor Actor,
	projectID string,
) (*store.ProjectRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.reviewStore(actor).RequestCompletion(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.completion_requested", "project", rec.ID, nil); err != nil {
		return nil, err
	}
	return rec, nil
}

// AcceptProjectCompletion records an accepted review and completes the
// project.
func (s *ProjectOpsService) AcceptProjectCompletion(
	ctx context.Context,
	actor Actor,
	projectID string,
	comment *string,
) (*store.ProjectCompletionReviewResult, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	result, err := s.reviewStore(actor).Accept(ctx, projectID, comment)
	if err != nil {
		return nil, err
	}
	reviewID := ""
	if result.Review != nil {
		reviewID = result.Review.ID
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.completion_accepted", "project_completion_review", reviewID, map[string]any{
		"projectId": projectID,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// RejectProjectCompletion records a rejected review and returns the project to
// active.
func (s *ProjectOpsService) RejectProjectCompletion(
	ctx context.Context,
	actor Actor,
	projectID string,
	comment string,
) (*store.ProjectCompletionReviewResult, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	result, err := s.reviewStore(actor).Reject(ctx, projectID, comment)
	if err != nil {
		return nil, err
	}
	reviewID := ""
	if result.Review != nil {
		reviewID = result.Review.ID
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.completion_rejected", "project_completion_review", reviewID, map[string]any{
		"projectId": projectID,
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// ReopenProject reopens a completed or archived completed project.
func (s *ProjectOpsService) ReopenProject(
	ctx context.Context,
	actor Actor,
	projectID string,
) (*store.ProjectRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.reviewStore(actor).Reopen(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.reopened", "project", rec.ID, nil); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetProjectCompletionReview resolves one review by id or round.
func (s *ProjectOpsService) GetProjectCompletionReview(
	ctx context.Context,
	actor Actor,
	projectID string,
	id string,
	round *int32,
) (*store.ProjectCompletionReviewRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	return s.reviewStore(actor).Get(ctx, projectID, id, round)
}

// ListProjectCompletionReviews lists a visible project's reviews.
func (s *ProjectOpsService) ListProjectCompletionReviews(
	ctx context.Context,
	actor Actor,
	projectID string,
	params store.ListProjectCompletionReviewsParams,
) ([]store.ProjectCompletionReviewRecord, int64, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, 0, err
	}
	return s.reviewStore(actor).List(ctx, projectID, params)
}

// ListProjectSites lists a visible project's sites.
func (s *ProjectOpsService) ListProjectSites(
	ctx context.Context,
	actor Actor,
	projectID string,
	params store.ListProjectSitesParams,
) ([]store.ProjectSiteRecord, int64, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, 0, err
	}
	return s.siteStore(actor).List(ctx, projectID, params)
}

// GetProjectSite returns one site of a visible project.
func (s *ProjectOpsService) GetProjectSite(
	ctx context.Context,
	actor Actor,
	projectID string,
	siteID string,
) (*store.ProjectSiteRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	return s.siteStore(actor).Get(ctx, projectID, siteID)
}

// CreateProjectSite creates one site in a writable project.
func (s *ProjectOpsService) CreateProjectSite(
	ctx context.Context,
	actor Actor,
	input store.CreateProjectSiteInput,
) (*store.ProjectSiteRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.siteStore(actor).Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.site_created", "project_site", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectSite patches one site in a writable project.
func (s *ProjectOpsService) UpdateProjectSite(
	ctx context.Context,
	actor Actor,
	projectID string,
	siteID string,
	patch store.UpdateProjectSiteInput,
) (*store.ProjectSiteRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.siteStore(actor).Update(ctx, projectID, siteID, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.site_updated", "project_site", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// TouchProjectSite stamps last_seen_at at most once per hour.
func (s *ProjectOpsService) TouchProjectSite(
	ctx context.Context,
	actor Actor,
	projectID string,
	siteID string,
) (*store.ProjectSiteRecord, bool, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, false, err
	}
	rec, touched, err := s.siteStore(actor).Touch(ctx, projectID, siteID)
	if err != nil {
		return nil, false, err
	}
	if touched {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.site_touched", "project_site", rec.ID, map[string]any{
			"projectId": rec.ProjectID,
		}); err != nil {
			return nil, false, err
		}
	}
	return rec, touched, nil
}

// DeleteProjectSite removes one site from a writable project.
func (s *ProjectOpsService) DeleteProjectSite(
	ctx context.Context,
	actor Actor,
	projectID string,
	siteID string,
) (bool, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return false, err
	}
	deleted, err := s.siteStore(actor).Delete(ctx, projectID, siteID)
	if err != nil {
		return false, err
	}
	if deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.site_deleted", "project_site", siteID, map[string]any{
			"projectId": projectID,
		}); err != nil {
			return false, err
		}
	}
	return deleted, nil
}

// ListProjectAgents lists visible bindings of a visible project.
func (s *ProjectOpsService) ListProjectAgents(
	ctx context.Context,
	actor Actor,
	projectID string,
	params store.ListProjectAgentsParams,
) ([]store.ProjectAgentRecord, int64, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, 0, err
	}
	return s.agentStore(actor).List(ctx, projectID, params)
}

// GetProjectAgent returns one visible project agent binding.
func (s *ProjectOpsService) GetProjectAgent(
	ctx context.Context,
	actor Actor,
	projectID string,
	agentID string,
) (*store.ProjectAgentRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	return s.agentStore(actor).Get(ctx, projectID, agentID)
}

// AddProjectAgent upserts one visible agent into a manageable project.
func (s *ProjectOpsService) AddProjectAgent(
	ctx context.Context,
	actor Actor,
	input store.AddProjectAgentInput,
) (*store.ProjectAgentRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.agentStore(actor).Add(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.agent_added", "project_agent", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
		"agentId":   rec.AgentID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectAgent patches one existing binding.
func (s *ProjectOpsService) UpdateProjectAgent(
	ctx context.Context,
	actor Actor,
	projectID string,
	agentID string,
	patch store.UpdateProjectAgentInput,
) (*store.ProjectAgentRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.agentStore(actor).Update(ctx, projectID, agentID, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.agent_updated", "project_agent", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
		"agentId":   rec.AgentID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveProjectAgent removes one project agent binding.
func (s *ProjectOpsService) RemoveProjectAgent(
	ctx context.Context,
	actor Actor,
	projectID string,
	agentID string,
) (bool, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return false, err
	}
	removed, err := s.agentStore(actor).Remove(ctx, projectID, agentID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.agent_removed", "project", projectID, map[string]any{
			"agentId": agentID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// ListProjectChatGroups lists visible bindings of a visible project.
func (s *ProjectOpsService) ListProjectChatGroups(
	ctx context.Context,
	actor Actor,
	projectID string,
	params store.ListProjectChatGroupsParams,
) ([]store.ProjectChatGroupRecord, int64, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, 0, err
	}
	return s.chatGroupStore(actor).List(ctx, projectID, params)
}

// GetProjectChatGroup returns one visible project chat group binding.
func (s *ProjectOpsService) GetProjectChatGroup(
	ctx context.Context,
	actor Actor,
	projectID string,
	chatGroupID string,
) (*store.ProjectChatGroupRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	return s.chatGroupStore(actor).Get(ctx, projectID, chatGroupID)
}

// AddProjectChatGroup upserts one visible chat group into a manageable
// project.
func (s *ProjectOpsService) AddProjectChatGroup(
	ctx context.Context,
	actor Actor,
	input store.AddProjectChatGroupInput,
) (*store.ProjectChatGroupRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.chatGroupStore(actor).Add(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.chat_group_added", "project_chat_group", rec.ID, map[string]any{
		"projectId":   rec.ProjectID,
		"chatGroupId": rec.ChatGroupID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectChatGroup patches one existing binding.
func (s *ProjectOpsService) UpdateProjectChatGroup(
	ctx context.Context,
	actor Actor,
	projectID string,
	chatGroupID string,
	patch store.UpdateProjectChatGroupInput,
) (*store.ProjectChatGroupRecord, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.chatGroupStore(actor).Update(ctx, projectID, chatGroupID, patch)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.chat_group_updated", "project_chat_group", rec.ID, map[string]any{
		"projectId":   rec.ProjectID,
		"chatGroupId": rec.ChatGroupID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveProjectChatGroup removes one project chat group binding.
func (s *ProjectOpsService) RemoveProjectChatGroup(
	ctx context.Context,
	actor Actor,
	projectID string,
	chatGroupID string,
) (bool, error) {
	if err := validateProjectOpsActor(actor); err != nil {
		return false, err
	}
	removed, err := s.chatGroupStore(actor).Remove(ctx, projectID, chatGroupID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.chat_group_removed", "project", projectID, map[string]any{
			"chatGroupId": chatGroupID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}
