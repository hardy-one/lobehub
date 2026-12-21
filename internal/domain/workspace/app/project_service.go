package app

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// ProjectService is the app-layer entry point for the workspace project
// aggregate and its direct relations (members, working directories and
// environment links). It binds the verified actor scope and clock to
// per-request stores; each store keeps its own transaction boundary and
// authorization checks. Handlers only translate RPC payloads and errors.
type ProjectService struct {
	db  *sql.DB
	now func() time.Time
}

// NewProjectService creates a project service over db. ServiceOption is shared
// with LifecycleService so WithClock works identically for both services.
func NewProjectService(db *sql.DB, opts ...ServiceOption) *ProjectService {
	probe := &LifecycleService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(probe)
		}
	}
	return &ProjectService{db: db, now: probe.now}
}

func projectActorOptions(actor Actor) *string {
	trimmed := strings.TrimSpace(actor.WorkspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *ProjectService) projectStore(actor Actor) *store.ProjectStore {
	return store.NewProjectStore(s.db, store.ProjectStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

func (s *ProjectService) memberStore(actor Actor) *store.ProjectMemberStore {
	return store.NewProjectMemberStore(s.db, store.ProjectMemberStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

func (s *ProjectService) directoryStore(actor Actor) *store.ProjectWorkingDirectoryStore {
	return store.NewProjectWorkingDirectoryStore(s.db, store.ProjectWorkingDirectoryStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

func (s *ProjectService) environmentStore(actor Actor) *store.ProjectEnvironmentStore {
	return store.NewProjectEnvironmentStore(s.db, store.ProjectEnvironmentStoreOptions{
		UserID:      strings.TrimSpace(actor.UserID),
		WorkspaceID: projectActorOptions(actor),
		Clock:       s.now,
	})
}

// CheckProjectIdentifierAvailable reports identifier availability in the
// actor's scope.
func (s *ProjectService) CheckProjectIdentifierAvailable(
	ctx context.Context,
	actor Actor,
	identifier string,
	excludeProjectID string,
) (bool, error) {
	return s.projectStore(actor).CheckIdentifierAvailable(ctx, identifier, excludeProjectID)
}

// CreateProject creates a project in the actor's scope.
func (s *ProjectService) CreateProject(
	ctx context.Context,
	actor Actor,
	input store.CreateProjectInput,
) (*store.ProjectRecord, error) {
	rec, err := s.projectStore(actor).Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.created", "project", rec.ID, map[string]any{
		"name":       rec.Name,
		"visibility": rec.Visibility,
		"status":     rec.Status,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// GetProject resolves a visible project by id, slug or identifier.
func (s *ProjectService) GetProject(
	ctx context.Context,
	actor Actor,
	reference string,
) (*store.ProjectRecord, error) {
	return s.projectStore(actor).FindByReference(ctx, reference)
}

// ListProjects lists projects visible in the actor's scope.
func (s *ProjectService) ListProjects(
	ctx context.Context,
	actor Actor,
	options store.ListProjectsOptions,
) ([]store.ProjectRecord, error) {
	return s.projectStore(actor).List(ctx, options)
}

// UpdateProject patches a project the actor may edit.
func (s *ProjectService) UpdateProject(
	ctx context.Context,
	actor Actor,
	id string,
	patch store.ProjectUpdate,
) (*store.ProjectRecord, error) {
	rec, err := s.projectStore(actor).Update(ctx, id, patch)
	if err != nil {
		return nil, err
	}
	if rec != nil {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.updated", "project", rec.ID, map[string]any{
			"visibility": rec.Visibility,
			"status":     rec.Status,
		}); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

// UpdateProjectStatus applies a direct project status transition.
func (s *ProjectService) UpdateProjectStatus(
	ctx context.Context,
	actor Actor,
	id string,
	status string,
) (*store.ProjectRecord, error) {
	rec, err := s.projectStore(actor).UpdateStatus(ctx, id, status)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.status_updated", "project", rec.ID, map[string]any{
		"status": rec.Status,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteProject hard-deletes a project the actor may edit.
func (s *ProjectService) DeleteProject(
	ctx context.Context,
	actor Actor,
	id string,
) (store.ProjectDeleteResult, error) {
	result, err := s.projectStore(actor).Delete(ctx, id)
	if err != nil {
		return result, err
	}
	if result.Deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.deleted", "project", id, nil); err != nil {
			return result, err
		}
	}
	return result, nil
}

// GetProjectMember returns one active project member override.
func (s *ProjectService) GetProjectMember(
	ctx context.Context,
	actor Actor,
	projectID string,
	userID string,
) (*store.ProjectMemberRecord, error) {
	return s.memberStore(actor).GetActive(ctx, projectID, userID)
}

// ListProjectMembers lists active project member overrides.
func (s *ProjectService) ListProjectMembers(
	ctx context.Context,
	actor Actor,
	projectID string,
) ([]store.ProjectMemberRecord, error) {
	return s.memberStore(actor).List(ctx, projectID)
}

// AddProjectMember upserts a project member override.
func (s *ProjectService) AddProjectMember(
	ctx context.Context,
	actor Actor,
	input store.AddProjectMemberInput,
) (*store.ProjectMemberRecord, error) {
	rec, err := s.memberStore(actor).Add(ctx, input)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.member_added", "project_member", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
		"userId":    rec.UserID,
		"role":      rec.Role,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectMemberRole updates an existing project member override role.
func (s *ProjectService) UpdateProjectMemberRole(
	ctx context.Context,
	actor Actor,
	projectID string,
	userID string,
	role string,
) (*store.ProjectMemberRecord, error) {
	rec, err := s.memberStore(actor).UpdateRole(ctx, projectID, userID, role)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.member_role_updated", "project_member", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
		"userId":    rec.UserID,
		"role":      rec.Role,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveProjectMember removes a project member override.
func (s *ProjectService) RemoveProjectMember(
	ctx context.Context,
	actor Actor,
	projectID string,
	userID string,
) (bool, error) {
	removed, err := s.memberStore(actor).Remove(ctx, projectID, userID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.member_removed", "project_member", userID, map[string]any{
			"projectId": projectID,
			"userId":    userID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// GetProjectEnvironment returns one project environment link.
func (s *ProjectService) GetProjectEnvironment(
	ctx context.Context,
	actor Actor,
	projectID string,
	linkID string,
) (*store.ProjectEnvironmentRecord, error) {
	return s.environmentStore(actor).Get(ctx, projectID, linkID)
}

// ListProjectEnvironments lists project environment links.
func (s *ProjectService) ListProjectEnvironments(
	ctx context.Context,
	actor Actor,
	projectID string,
) ([]store.ProjectEnvironmentRecord, error) {
	return s.environmentStore(actor).List(ctx, projectID)
}

// AddProjectEnvironment links or updates a project environment link.
func (s *ProjectService) AddProjectEnvironment(
	ctx context.Context,
	actor Actor,
	input store.AddProjectEnvironmentInput,
) (*store.ProjectEnvironmentRecord, error) {
	rec, err := s.environmentStore(actor).Add(ctx, input)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.environment_added", "project_environment", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectEnvironment patches a project environment link.
func (s *ProjectService) UpdateProjectEnvironment(
	ctx context.Context,
	actor Actor,
	projectID string,
	linkID string,
	patch store.UpdateProjectEnvironmentInput,
) (*store.ProjectEnvironmentRecord, error) {
	rec, err := s.environmentStore(actor).Update(ctx, projectID, linkID, patch)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.environment_updated", "project_environment", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// RemoveProjectEnvironment removes a project environment link.
func (s *ProjectService) RemoveProjectEnvironment(
	ctx context.Context,
	actor Actor,
	projectID string,
	linkID string,
) (bool, error) {
	removed, err := s.environmentStore(actor).Remove(ctx, projectID, linkID)
	if err != nil {
		return false, err
	}
	if removed {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.environment_removed", "project_environment", linkID, map[string]any{
			"projectId": projectID,
		}); err != nil {
			return false, err
		}
	}
	return removed, nil
}

// ListProjectWorkingDirectories lists a project's working directories.
func (s *ProjectService) ListProjectWorkingDirectories(
	ctx context.Context,
	actor Actor,
	projectID string,
) ([]store.ProjectWorkingDirectoryRecord, error) {
	return s.directoryStore(actor).List(ctx, projectID)
}

// GetProjectWorkingDirectory returns one working directory of the project.
func (s *ProjectService) GetProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	projectID string,
	directoryID string,
) (*store.ProjectWorkingDirectoryRecord, error) {
	return s.directoryStore(actor).Get(ctx, projectID, directoryID)
}

// CreateProjectWorkingDirectory creates a working directory binding.
func (s *ProjectService) CreateProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	input store.CreateProjectWorkingDirectoryInput,
) (*store.ProjectWorkingDirectoryRecord, error) {
	rec, err := s.directoryStore(actor).Create(ctx, input)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.directory_created", "project_working_directory", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateProjectWorkingDirectory patches a working directory binding.
func (s *ProjectService) UpdateProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	projectID string,
	directoryID string,
	patch store.ProjectWorkingDirectoryUpdate,
) (*store.ProjectWorkingDirectoryRecord, error) {
	rec, err := s.directoryStore(actor).Update(ctx, projectID, directoryID, patch)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.directory_updated", "project_working_directory", rec.ID, map[string]any{
		"projectId": rec.ProjectID,
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteProjectWorkingDirectory removes a working directory binding.
func (s *ProjectService) DeleteProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	projectID string,
	directoryID string,
) (bool, error) {
	deleted, err := s.directoryStore(actor).Delete(ctx, projectID, directoryID)
	if err != nil {
		return false, err
	}
	if deleted {
		if err := emitActorAudit(ctx, s.db, s.now, actor, "project.directory_deleted", "project_working_directory", directoryID, map[string]any{
			"projectId": projectID,
		}); err != nil {
			return false, err
		}
	}
	return deleted, nil
}

// MoveProject reorders one visible project next to an anchor project.
func (s *ProjectService) MoveProject(
	ctx context.Context,
	actor Actor,
	id string,
	anchor store.ProjectMoveAnchor,
) error {
	if err := s.projectStore(actor).Move(ctx, id, anchor); err != nil {
		return err
	}
	return emitActorAudit(ctx, s.db, s.now, actor, "project.moved", "project", id, nil)
}

// ListProjectOverviews returns folder-card content for every visible project.
func (s *ProjectService) ListProjectOverviews(
	ctx context.Context,
	actor Actor,
) ([]store.ProjectOverview, error) {
	return s.projectStore(actor).ListOverviews(ctx)
}

// MoveProjectTask preserves the baseline disabled moveTask contract.
func (s *ProjectService) MoveProjectTask(
	ctx context.Context,
	actor Actor,
	projectID string,
	taskID string,
) error {
	if _, err := s.projectStore(actor).FindByReference(ctx, projectID); err != nil {
		return err
	}
	return store.ErrProjectTaskMoveDisabled
}

// ResolveProjectWorkingDirectory resolves one visible working directory.
func (s *ProjectService) ResolveProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.ProjectWorkingDirectoryRecord, error) {
	return s.directoryStore(actor).Resolve(ctx, id)
}

// ListProjectWorkingDirectoryTopics lists a directory's bound conversations.
func (s *ProjectService) ListProjectWorkingDirectoryTopics(
	ctx context.Context,
	actor Actor,
	id string,
) ([]store.ProjectWorkingDirectoryTopic, error) {
	return s.directoryStore(actor).ListTopics(ctx, id)
}

// AssociateProjectTopic files a topic into a project/directory.
func (s *ProjectService) AssociateProjectTopic(
	ctx context.Context,
	actor Actor,
	projectID string,
	topicID string,
	directoryID *string,
) (*store.ProjectWorkingDirectoryRecord, bool, error) {
	rec, updated, err := s.directoryStore(actor).AssociateTopic(ctx, projectID, topicID, directoryID)
	if err != nil {
		return nil, false, err
	}
	auditErr := emitActorAudit(ctx, s.db, s.now, actor, "project.topic_associated", "topic", topicID, map[string]any{
		"projectId": projectID,
	})
	if auditErr != nil {
		return nil, false, auditErr
	}
	return rec, updated, nil
}

// GetProjectExecutionOrder returns the project's ordered runner ids.
func (s *ProjectService) GetProjectExecutionOrder(
	ctx context.Context,
	actor Actor,
	projectID string,
) ([]string, error) {
	return s.directoryStore(actor).GetExecutionOrder(ctx, projectID)
}

// ReorderProjectExecutionEnvironments rewrites the project runner order.
func (s *ProjectService) ReorderProjectExecutionEnvironments(
	ctx context.Context,
	actor Actor,
	projectID string,
	order []string,
) ([]string, error) {
	normalized, err := s.directoryStore(actor).ReorderExecutionEnvironments(ctx, projectID, order)
	if err != nil {
		return nil, err
	}
	if err := emitActorAudit(ctx, s.db, s.now, actor, "project.execution_order_updated", "project", projectID, map[string]any{
		"order": normalized,
	}); err != nil {
		return nil, err
	}
	return normalized, nil
}
