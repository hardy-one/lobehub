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
	return s.projectStore(actor).Create(ctx, input)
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
	return s.projectStore(actor).Update(ctx, id, patch)
}

// UpdateProjectStatus applies a direct project status transition.
func (s *ProjectService) UpdateProjectStatus(
	ctx context.Context,
	actor Actor,
	id string,
	status string,
) (*store.ProjectRecord, error) {
	return s.projectStore(actor).UpdateStatus(ctx, id, status)
}

// DeleteProject hard-deletes a project the actor may edit.
func (s *ProjectService) DeleteProject(
	ctx context.Context,
	actor Actor,
	id string,
) (store.ProjectDeleteResult, error) {
	return s.projectStore(actor).Delete(ctx, id)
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
	return s.memberStore(actor).Add(ctx, input)
}

// UpdateProjectMemberRole updates an existing project member override role.
func (s *ProjectService) UpdateProjectMemberRole(
	ctx context.Context,
	actor Actor,
	projectID string,
	userID string,
	role string,
) (*store.ProjectMemberRecord, error) {
	return s.memberStore(actor).UpdateRole(ctx, projectID, userID, role)
}

// RemoveProjectMember removes a project member override.
func (s *ProjectService) RemoveProjectMember(
	ctx context.Context,
	actor Actor,
	projectID string,
	userID string,
) (bool, error) {
	return s.memberStore(actor).Remove(ctx, projectID, userID)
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
	return s.environmentStore(actor).Add(ctx, input)
}

// UpdateProjectEnvironment patches a project environment link.
func (s *ProjectService) UpdateProjectEnvironment(
	ctx context.Context,
	actor Actor,
	projectID string,
	linkID string,
	patch store.UpdateProjectEnvironmentInput,
) (*store.ProjectEnvironmentRecord, error) {
	return s.environmentStore(actor).Update(ctx, projectID, linkID, patch)
}

// RemoveProjectEnvironment removes a project environment link.
func (s *ProjectService) RemoveProjectEnvironment(
	ctx context.Context,
	actor Actor,
	projectID string,
	linkID string,
) (bool, error) {
	return s.environmentStore(actor).Remove(ctx, projectID, linkID)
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
	return s.directoryStore(actor).Create(ctx, input)
}

// UpdateProjectWorkingDirectory patches a working directory binding.
func (s *ProjectService) UpdateProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	projectID string,
	directoryID string,
	patch store.ProjectWorkingDirectoryUpdate,
) (*store.ProjectWorkingDirectoryRecord, error) {
	return s.directoryStore(actor).Update(ctx, projectID, directoryID, patch)
}

// DeleteProjectWorkingDirectory removes a working directory binding.
func (s *ProjectService) DeleteProjectWorkingDirectory(
	ctx context.Context,
	actor Actor,
	projectID string,
	directoryID string,
) (bool, error) {
	return s.directoryStore(actor).Delete(ctx, projectID, directoryID)
}
