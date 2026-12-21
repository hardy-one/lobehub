package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ProjectHandler adapts the ProjectService and ProjectWorkingDirectoryService
// RPCs to the app.ProjectService. Actor and workspace scope come exclusively
// from kernel.ActorContext injected by the edge authn layer.
type ProjectHandler struct {
	db      *sql.DB
	service *workspaceapp.ProjectService
}

var _ workspacev1connect.ProjectServiceHandler = (*ProjectHandler)(nil)
var _ workspacev1connect.ProjectWorkingDirectoryServiceHandler = (*ProjectHandler)(nil)

// NewProjectHandler builds a project handler over the PostgreSQL pool.
func NewProjectHandler(db *sql.DB, opts ...workspaceapp.ServiceOption) *ProjectHandler {
	return &ProjectHandler{
		db:      db,
		service: workspaceapp.NewProjectService(db, opts...),
	}
}

// Handler returns the ProjectService ConnectRPC path and HTTP handler.
func (h *ProjectHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return workspacev1connect.NewProjectServiceHandler(h, opts...)
}

// WorkingDirectoryHandler returns the ProjectWorkingDirectoryService ConnectRPC
// path and HTTP handler.
func (h *ProjectHandler) WorkingDirectoryHandler(
	opts ...connect.HandlerOption,
) (string, http.Handler) {
	return workspacev1connect.NewProjectWorkingDirectoryServiceHandler(h, opts...)
}

// Mount registers both project services on mux at their generated paths.
func (h *ProjectHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	projectPath, projectHandler := h.Handler(opts...)
	mux.Handle(projectPath, projectHandler)
	directoryPath, directoryHandler := h.WorkingDirectoryHandler(opts...)
	mux.Handle(directoryPath, directoryHandler)
}

func (h *ProjectHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *ProjectHandler) actor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	return actor, nil
}

func requiredProjectID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("projectId is required")
	}
	return id, nil
}

func requiredProjectReference(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("id is required")
	}
	return id, nil
}

func requiredUserID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("userId is required")
	}
	return id, nil
}

func requiredLinkID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", invalidArgument("id is required")
	}
	return id, nil
}

func validateProjectNameInput(name string) error {
	if strings.TrimSpace(name) == "" {
		return invalidArgument("name is required")
	}
	if utf8.RuneCountInString(name) > core.ProjectNameMax {
		return invalidArgument("name must be at most 255 characters")
	}
	return nil
}

func validateProjectSlugInput(slug string) error {
	if !core.IsProjectSlugValid(slug) {
		return invalidArgument("invalid project slug")
	}
	return nil
}

func validateProjectIdentifierInput(raw string) (string, error) {
	normalized := core.NormalizeProjectIdentifier(raw)
	if !core.IsProjectIdentifierFormatValid(normalized) {
		return "", invalidArgument("invalid project identifier")
	}
	return normalized, nil
}

// CheckProjectIdentifierAvailable reports identifier availability in the
// actor's scope.
func (h *ProjectHandler) CheckProjectIdentifierAvailable(
	ctx context.Context,
	req *connect.Request[workspacev1.CheckProjectIdentifierAvailableRequest],
) (*connect.Response[workspacev1.CheckProjectIdentifierAvailableResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	identifier := strings.TrimSpace(req.Msg.GetIdentifier())
	if identifier != "" {
		normalized := core.NormalizeProjectIdentifier(identifier)
		if !core.IsProjectIdentifierFormatValid(normalized) {
			return nil, invalidArgument("invalid project identifier")
		}
	}
	available, err := h.service.CheckProjectIdentifierAvailable(
		ctx, appActor(actor), identifier, strings.TrimSpace(req.Msg.GetExcludeProjectId()),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.CheckProjectIdentifierAvailableResponse{
		Available: available,
	}), nil
}

// CreateProject creates a project in the actor's scope.
func (h *ProjectHandler) CreateProject(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateProjectRequest],
) (*connect.Response[workspacev1.CreateProjectResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := validateProjectNameInput(msg.GetName()); err != nil {
		return nil, err
	}
	input := store.CreateProjectInput{Name: msg.GetName()}
	if msg.Id != nil {
		id := strings.TrimSpace(*msg.Id)
		if !core.IsProjectIDValid(id) {
			return nil, invalidArgument("invalid project id")
		}
		input.ID = id
	}
	if msg.Slug != nil {
		if err := validateProjectSlugInput(*msg.Slug); err != nil {
			return nil, err
		}
		slug := *msg.Slug
		input.Slug = &slug
	}
	if msg.Description != nil {
		value := *msg.Description
		input.Description = &value
	}
	if msg.Avatar != nil {
		value := *msg.Avatar
		input.Avatar = &value
	}
	if msg.Identifier != nil {
		identifier, err := validateProjectIdentifierInput(*msg.Identifier)
		if err != nil {
			return nil, err
		}
		input.Identifier = &identifier
	}
	visibility, err := projectVisibilityFromProto(msg.GetVisibility(), true)
	if err != nil {
		return nil, err
	}
	input.Visibility = visibility
	if msg.CoordinatorAgentId != nil {
		value := strings.TrimSpace(*msg.CoordinatorAgentId)
		if value != "" {
			input.CoordinatorAgentID = &value
		}
	}
	record, err := h.service.CreateProject(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateProjectResponse{Project: project}), nil
}

// GetProject resolves a project by id, slug or case-insensitive identifier.
func (h *ProjectHandler) GetProject(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectRequest],
) (*connect.Response[workspacev1.GetProjectResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	reference, err := requiredProjectReference(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProject(ctx, appActor(actor), reference)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectResponse{Project: project}), nil
}

// ListProjects lists projects visible in the actor's scope.
func (h *ProjectHandler) ListProjects(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectsRequest],
) (*connect.Response[workspacev1.ListProjectsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if msg.GetLimit() < 0 || msg.GetLimit() > 100 {
		return nil, invalidArgument("limit must be between 1 and 100")
	}
	if msg.GetOffset() < 0 {
		return nil, invalidArgument("offset must not be negative")
	}
	statuses := make([]string, 0, len(msg.GetStatuses()))
	for _, status := range msg.GetStatuses() {
		mapped, err := projectStatusFromProto(status)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, mapped)
	}
	records, err := h.service.ListProjects(ctx, appActor(actor), store.ListProjectsOptions{
		Limit:    msg.GetLimit(),
		Offset:   msg.GetOffset(),
		Statuses: statuses,
	})
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.Project, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProject(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectsResponse{Items: items}), nil
}

// UpdateProject patches a project the actor may edit.
func (h *ProjectHandler) UpdateProject(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectRequest],
) (*connect.Response[workspacev1.UpdateProjectResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	id, err := requiredProjectReference(msg.GetId())
	if err != nil {
		return nil, err
	}
	var patch store.ProjectUpdate
	if msg.Name != nil {
		if err := validateProjectNameInput(*msg.Name); err != nil {
			return nil, err
		}
		patch.Name = store.SetOptional(*msg.Name)
	}
	if msg.Slug != nil {
		if msg.Slug.Value != nil {
			if err := validateProjectSlugInput(*msg.Slug.Value); err != nil {
				return nil, err
			}
		}
		patch.Slug = nullableStringPatch(msg.Slug)
	}
	if msg.Description != nil {
		patch.Description = nullableStringPatch(msg.Description)
	}
	if msg.Avatar != nil {
		patch.Avatar = nullableStringPatch(msg.Avatar)
	}
	if msg.Visibility != nil {
		visibility, err := projectVisibilityFromProto(*msg.Visibility, false)
		if err != nil {
			return nil, err
		}
		patch.Visibility = store.SetOptional(visibility)
	}
	record, err := h.service.UpdateProject(ctx, appActor(actor), id, patch)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectResponse{Project: project}), nil
}

// UpdateProjectStatus applies a direct project status transition.
func (h *ProjectHandler) UpdateProjectStatus(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectStatusRequest],
) (*connect.Response[workspacev1.UpdateProjectStatusResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredProjectReference(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	status, err := projectStatusFromProtoForUpdate(req.Msg.GetStatus())
	if err != nil {
		return nil, err
	}
	record, err := h.service.UpdateProjectStatus(ctx, appActor(actor), id, status)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	project, err := toProtoProject(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectStatusResponse{Project: project}), nil
}

// DeleteProject hard-deletes a project the actor may edit.
func (h *ProjectHandler) DeleteProject(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteProjectRequest],
) (*connect.Response[workspacev1.DeleteProjectResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredProjectReference(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	result, err := h.service.DeleteProject(ctx, appActor(actor), id)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if !result.Deleted {
		return nil, notFoundError("project not found")
	}
	return connect.NewResponse(&workspacev1.DeleteProjectResponse{
		Deleted:   true,
		ProjectId: result.ProjectID,
	}), nil
}

// GetProjectMember returns one active project member override.
func (h *ProjectHandler) GetProjectMember(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectMemberRequest],
) (*connect.Response[workspacev1.GetProjectMemberResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	userID, err := requiredUserID(req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectMember(ctx, appActor(actor), projectID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project member not found")
	}
	member, err := toProtoProjectMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectMemberResponse{Member: member}), nil
}

// ListProjectMembers lists active project member overrides.
func (h *ProjectHandler) ListProjectMembers(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectMembersRequest],
) (*connect.Response[workspacev1.ListProjectMembersResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListProjectMembers(ctx, appActor(actor), projectID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if records == nil {
		return nil, notFoundError("project not found")
	}
	items := make([]*workspacev1.ProjectMember, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectMember(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectMembersResponse{Items: items}), nil
}

// AddProjectMember upserts a project member override.
func (h *ProjectHandler) AddProjectMember(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectMemberRequest],
) (*connect.Response[workspacev1.AddProjectMemberResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	userID, err := requiredUserID(req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	role, err := projectMemberRoleFromProto(req.Msg.GetRole(), true)
	if err != nil {
		return nil, err
	}
	record, err := h.service.AddProjectMember(ctx, appActor(actor), store.AddProjectMemberInput{
		ProjectID: projectID,
		UserID:    userID,
		Role:      role,
	})
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	member, err := toProtoProjectMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectMemberResponse{Member: member}), nil
}

// UpdateProjectMemberRole updates a project member override role.
func (h *ProjectHandler) UpdateProjectMemberRole(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectMemberRoleRequest],
) (*connect.Response[workspacev1.UpdateProjectMemberRoleResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	userID, err := requiredUserID(req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	role, err := projectMemberRoleFromProto(req.Msg.GetRole(), false)
	if err != nil {
		return nil, err
	}
	record, err := h.service.UpdateProjectMemberRole(
		ctx, appActor(actor), projectID, userID, role,
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project member not found")
	}
	member, err := toProtoProjectMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectMemberRoleResponse{Member: member}), nil
}

// RemoveProjectMember removes a project member override.
func (h *ProjectHandler) RemoveProjectMember(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectMemberRequest],
) (*connect.Response[workspacev1.RemoveProjectMemberResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	userID, err := requiredUserID(req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectMember(ctx, appActor(actor), projectID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFoundError("project not found")
		}
		return nil, mapWorkspaceStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project member not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectMemberResponse{
		Removed:   true,
		ProjectId: projectID,
		UserId:    userID,
	}), nil
}

// GetProjectEnvironment returns one project environment link.
func (h *ProjectHandler) GetProjectEnvironment(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectEnvironmentRequest],
) (*connect.Response[workspacev1.GetProjectEnvironmentResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	linkID, err := requiredLinkID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectEnvironment(ctx, appActor(actor), projectID, linkID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project environment not found")
	}
	environment, err := toProtoProjectEnvironment(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectEnvironmentResponse{
		Environment: environment,
	}), nil
}

// ListProjectEnvironments lists a project's environment links.
func (h *ProjectHandler) ListProjectEnvironments(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectEnvironmentsRequest],
) (*connect.Response[workspacev1.ListProjectEnvironmentsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListProjectEnvironments(ctx, appActor(actor), projectID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if records == nil {
		return nil, notFoundError("project not found")
	}
	items := make([]*workspacev1.ProjectEnvironment, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectEnvironment(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectEnvironmentsResponse{Items: items}), nil
}

// AddProjectEnvironment links or updates a project environment link.
func (h *ProjectHandler) AddProjectEnvironment(
	ctx context.Context,
	req *connect.Request[workspacev1.AddProjectEnvironmentRequest],
) (*connect.Response[workspacev1.AddProjectEnvironmentResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredProjectID(msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	environmentID := strings.TrimSpace(msg.GetEnvironmentId())
	if environmentID == "" {
		return nil, invalidArgument("environmentId is required")
	}
	input := store.AddProjectEnvironmentInput{
		ProjectID:     projectID,
		EnvironmentID: environmentID,
		Enabled:       msg.Enabled,
		IsDefault:     msg.IsDefault,
		SortOrder:     msg.SortOrder,
	}
	if msg.DefaultInstanceId != nil {
		value := *msg.DefaultInstanceId
		input.DefaultInstanceID = &value
	}
	record, err := h.service.AddProjectEnvironment(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	environment, err := toProtoProjectEnvironment(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddProjectEnvironmentResponse{
		Environment: environment,
	}), nil
}

// UpdateProjectEnvironment patches one project environment link.
func (h *ProjectHandler) UpdateProjectEnvironment(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectEnvironmentRequest],
) (*connect.Response[workspacev1.UpdateProjectEnvironmentResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredProjectID(msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	linkID, err := requiredLinkID(msg.GetId())
	if err != nil {
		return nil, err
	}
	patch := store.UpdateProjectEnvironmentInput{
		DefaultInstanceID: nullableStringPatch(msg.DefaultInstanceId),
	}
	if msg.Enabled != nil {
		patch.Enabled = store.SetOptional(*msg.Enabled)
	}
	if msg.IsDefault != nil {
		patch.IsDefault = store.SetOptional(*msg.IsDefault)
	}
	if msg.SortOrder != nil {
		patch.SortOrder = store.SetOptional(*msg.SortOrder)
	}
	record, err := h.service.UpdateProjectEnvironment(
		ctx, appActor(actor), projectID, linkID, patch,
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project environment not found")
	}
	environment, err := toProtoProjectEnvironment(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectEnvironmentResponse{
		Environment: environment,
	}), nil
}

// RemoveProjectEnvironment removes a project environment link.
func (h *ProjectHandler) RemoveProjectEnvironment(
	ctx context.Context,
	req *connect.Request[workspacev1.RemoveProjectEnvironmentRequest],
) (*connect.Response[workspacev1.RemoveProjectEnvironmentResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	linkID, err := requiredLinkID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	removed, err := h.service.RemoveProjectEnvironment(ctx, appActor(actor), projectID, linkID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFoundError("project not found")
		}
		return nil, mapWorkspaceStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project environment not found")
	}
	return connect.NewResponse(&workspacev1.RemoveProjectEnvironmentResponse{
		Removed:   true,
		ProjectId: projectID,
		Id:        linkID,
	}), nil
}

// ListProjectWorkingDirectories lists a project's working directories.
func (h *ProjectHandler) ListProjectWorkingDirectories(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectWorkingDirectoriesRequest],
) (*connect.Response[workspacev1.ListProjectWorkingDirectoriesResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListProjectWorkingDirectories(ctx, appActor(actor), projectID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if records == nil {
		return nil, notFoundError("project not found")
	}
	items := make([]*workspacev1.ProjectWorkingDirectory, 0, len(records))
	for i := range records {
		item, mapErr := toProtoProjectWorkingDirectory(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectWorkingDirectoriesResponse{Items: items}), nil
}

// GetProjectWorkingDirectory returns one working directory of the project.
func (h *ProjectHandler) GetProjectWorkingDirectory(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectWorkingDirectoryRequest],
) (*connect.Response[workspacev1.GetProjectWorkingDirectoryResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	directoryID, err := requiredLinkID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	record, err := h.service.GetProjectWorkingDirectory(
		ctx, appActor(actor), projectID, directoryID,
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project working directory not found")
	}
	directory, err := toProtoProjectWorkingDirectory(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetProjectWorkingDirectoryResponse{
		Directory: directory,
	}), nil
}

// CreateProjectWorkingDirectory creates a working directory binding.
func (h *ProjectHandler) CreateProjectWorkingDirectory(
	ctx context.Context,
	req *connect.Request[workspacev1.CreateProjectWorkingDirectoryRequest],
) (*connect.Response[workspacev1.CreateProjectWorkingDirectoryResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredProjectID(msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(msg.GetPath()) == "" {
		return nil, invalidArgument("path is required")
	}
	if strings.TrimSpace(msg.GetName()) == "" {
		return nil, invalidArgument("name is required")
	}
	if utf8.RuneCountInString(msg.GetName()) > 255 {
		return nil, invalidArgument("name must be at most 255 characters")
	}
	permission, err := workingDirectoryPermissionFromProto(msg.GetPermission(), true)
	if err != nil {
		return nil, err
	}
	input := store.CreateProjectWorkingDirectoryInput{
		ProjectID:  projectID,
		Path:       msg.GetPath(),
		Name:       msg.GetName(),
		Permission: permission,
	}
	if msg.DeviceId != nil {
		value := *msg.DeviceId
		input.DeviceID = &value
	}
	if msg.IsPrimary != nil {
		input.IsPrimary = *msg.IsPrimary
	}
	if msg.SortOrder != nil {
		input.SortOrder = *msg.SortOrder
	}
	record, err := h.service.CreateProjectWorkingDirectory(ctx, appActor(actor), input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project not found")
	}
	directory, err := toProtoProjectWorkingDirectory(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateProjectWorkingDirectoryResponse{
		Directory: directory,
	}), nil
}

// UpdateProjectWorkingDirectory patches a working directory binding.
func (h *ProjectHandler) UpdateProjectWorkingDirectory(
	ctx context.Context,
	req *connect.Request[workspacev1.UpdateProjectWorkingDirectoryRequest],
) (*connect.Response[workspacev1.UpdateProjectWorkingDirectoryResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	projectID, err := requiredProjectID(msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	directoryID, err := requiredLinkID(msg.GetId())
	if err != nil {
		return nil, err
	}
	patch := store.ProjectWorkingDirectoryUpdate{
		DeviceID: nullableStringPatch(msg.DeviceId),
	}
	if msg.Path != nil {
		if strings.TrimSpace(*msg.Path) == "" {
			return nil, invalidArgument("path must not be empty")
		}
		patch.Path = store.SetOptional(*msg.Path)
	}
	if msg.Name != nil {
		if strings.TrimSpace(*msg.Name) == "" {
			return nil, invalidArgument("name must not be empty")
		}
		if utf8.RuneCountInString(*msg.Name) > 255 {
			return nil, invalidArgument("name must be at most 255 characters")
		}
		patch.Name = store.SetOptional(*msg.Name)
	}
	if msg.Permission != nil {
		permission, err := workingDirectoryPermissionFromProto(*msg.Permission, false)
		if err != nil {
			return nil, err
		}
		patch.Permission = store.SetOptional(permission)
	}
	if msg.IsPrimary != nil {
		patch.IsPrimary = store.SetOptional(*msg.IsPrimary)
	}
	if msg.SortOrder != nil {
		patch.SortOrder = store.SetOptional(*msg.SortOrder)
	}
	record, err := h.service.UpdateProjectWorkingDirectory(
		ctx, appActor(actor), projectID, directoryID, patch,
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project working directory not found")
	}
	directory, err := toProtoProjectWorkingDirectory(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateProjectWorkingDirectoryResponse{
		Directory: directory,
	}), nil
}

// DeleteProjectWorkingDirectory removes a working directory binding.
func (h *ProjectHandler) DeleteProjectWorkingDirectory(
	ctx context.Context,
	req *connect.Request[workspacev1.DeleteProjectWorkingDirectoryRequest],
) (*connect.Response[workspacev1.DeleteProjectWorkingDirectoryResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	directoryID, err := requiredLinkID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	removed, err := h.service.DeleteProjectWorkingDirectory(
		ctx, appActor(actor), projectID, directoryID,
	)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFoundError("project not found")
		}
		return nil, mapWorkspaceStoreError(err)
	}
	if !removed {
		return nil, notFoundError("project working directory not found")
	}
	return connect.NewResponse(&workspacev1.DeleteProjectWorkingDirectoryResponse{
		Deleted:   true,
		ProjectId: projectID,
		Id:        directoryID,
	}), nil
}

// MoveProject reorders one visible project next to an anchor project.
func (h *ProjectHandler) MoveProject(
	ctx context.Context,
	req *connect.Request[workspacev1.MoveProjectRequest],
) (*connect.Response[workspacev1.MoveProjectResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := requiredProjectID(req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	anchor := store.ProjectMoveAnchor{BeforeID: req.Msg.BeforeId, AfterID: req.Msg.AfterId}
	if err := h.service.MoveProject(ctx, appActor(actor), id, anchor); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.MoveProjectResponse{Moved: true}), nil
}

// ListProjectOverviews returns folder-card content for visible projects.
func (h *ProjectHandler) ListProjectOverviews(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectOverviewsRequest],
) (*connect.Response[workspacev1.ListProjectOverviewsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	overviews, err := h.service.ListProjectOverviews(ctx, appActor(actor))
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.ProjectOverview, 0, len(overviews))
	for _, overview := range overviews {
		item := &workspacev1.ProjectOverview{
			ProjectId:     overview.ProjectID,
			TaskCount:     overview.TaskCount,
			TaskDoneCount: overview.TaskDone,
			AgentCount:    overview.AgentCount,
		}
		for _, task := range overview.RecentTasks {
			updatedAt, tsErr := toProtoTimestamp(task.UpdatedAt)
			if tsErr != nil {
				return nil, internalError()
			}
			item.RecentTasks = append(item.RecentTasks, &workspacev1.ProjectOverviewTask{
				Id:         task.ID,
				Identifier: optionalString(task.Identifier),
				Name:       optionalString(task.Name),
				Status:     task.Status,
				Summary:    optionalString(task.Summary),
				UpdatedAt:  updatedAt,
			})
		}
		for _, agent := range overview.Agents {
			item.Agents = append(item.Agents, &workspacev1.ProjectOverviewAgent{
				Id:              agent.ID,
				Name:            optionalString(agent.Name),
				Title:           optionalString(agent.Title),
				Avatar:          optionalString(agent.Avatar),
				BackgroundColor: optionalString(agent.BackgroundColor),
			})
		}
		items = append(items, item)
	}
	return connect.NewResponse(&workspacev1.ListProjectOverviewsResponse{Items: items}), nil
}

// MoveProjectTask preserves the baseline disabled moveTask contract.
func (h *ProjectHandler) MoveProjectTask(
	ctx context.Context,
	req *connect.Request[workspacev1.MoveProjectTaskRequest],
) (*connect.Response[workspacev1.MoveProjectTaskResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	if err := h.service.MoveProjectTask(
		ctx, appActor(actor), req.Msg.GetProjectId(), req.Msg.GetTaskId(),
	); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.MoveProjectTaskResponse{Moved: true}), nil
}

// ResolveProjectWorkingDirectory resolves one visible working directory.
func (h *ProjectHandler) ResolveProjectWorkingDirectory(
	ctx context.Context,
	req *connect.Request[workspacev1.ResolveProjectWorkingDirectoryRequest],
) (*connect.Response[workspacev1.ResolveProjectWorkingDirectoryResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	record, err := h.service.ResolveProjectWorkingDirectory(
		ctx, appActor(actor), strings.TrimSpace(req.Msg.GetId()),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("project working directory not found")
	}
	directory, err := toProtoProjectWorkingDirectory(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.ResolveProjectWorkingDirectoryResponse{
		Directory: directory,
	}), nil
}

// ListProjectWorkingDirectoryTopics lists a directory's bound conversations.
func (h *ProjectHandler) ListProjectWorkingDirectoryTopics(
	ctx context.Context,
	req *connect.Request[workspacev1.ListProjectWorkingDirectoryTopicsRequest],
) (*connect.Response[workspacev1.ListProjectWorkingDirectoryTopicsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	topics, err := h.service.ListProjectWorkingDirectoryTopics(
		ctx, appActor(actor), strings.TrimSpace(req.Msg.GetId()),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.ProjectWorkingDirectoryTopic, 0, len(topics))
	for _, topic := range topics {
		updatedAt, tsErr := toProtoTimestamp(topic.UpdatedAt)
		if tsErr != nil {
			return nil, internalError()
		}
		items = append(items, &workspacev1.ProjectWorkingDirectoryTopic{
			Id:          topic.ID,
			Title:       optionalString(topic.Title),
			AgentId:     optionalString(topic.AgentID),
			AgentTitle:  optionalString(topic.AgentTitle),
			AgentName:   optionalString(topic.AgentName),
			AgentAvatar: optionalString(topic.AgentAvatar),
			Status:      optionalString(topic.Status),
			UpdatedAt:   updatedAt,
		})
	}
	return connect.NewResponse(&workspacev1.ListProjectWorkingDirectoryTopicsResponse{
		Items: items,
	}), nil
}

// AssociateProjectTopic files one topic into a project/directory.
func (h *ProjectHandler) AssociateProjectTopic(
	ctx context.Context,
	req *connect.Request[workspacev1.AssociateProjectTopicRequest],
) (*connect.Response[workspacev1.AssociateProjectTopicResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	projectID, err := requiredProjectID(req.Msg.GetProjectId())
	if err != nil {
		return nil, err
	}
	topicID := strings.TrimSpace(req.Msg.GetTopicId())
	if topicID == "" {
		return nil, invalidArgument("topic_id is required")
	}
	directory, updated, err := h.service.AssociateProjectTopic(
		ctx, appActor(actor), projectID, topicID, req.Msg.DirectoryId,
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	resp := &workspacev1.AssociateProjectTopicResponse{
		ProjectId: projectID,
		TopicId:   topicID,
		Updated:   updated,
	}
	if directory != nil {
		dirID := directory.ID
		resp.DirectoryId = &dirID
	}
	return connect.NewResponse(resp), nil
}

// GetProjectExecutionOrder returns the project's ordered runner ids.
func (h *ProjectHandler) GetProjectExecutionOrder(
	ctx context.Context,
	req *connect.Request[workspacev1.GetProjectExecutionOrderRequest],
) (*connect.Response[workspacev1.GetProjectExecutionOrderResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	order, err := h.service.GetProjectExecutionOrder(
		ctx, appActor(actor), strings.TrimSpace(req.Msg.GetProjectId()),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.GetProjectExecutionOrderResponse{Order: order}), nil
}

// ReorderProjectExecutionEnvironments rewrites the project runner order.
func (h *ProjectHandler) ReorderProjectExecutionEnvironments(
	ctx context.Context,
	req *connect.Request[workspacev1.ReorderProjectExecutionEnvironmentsRequest],
) (*connect.Response[workspacev1.ReorderProjectExecutionEnvironmentsResponse], error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	order, err := h.service.ReorderProjectExecutionEnvironments(
		ctx, appActor(actor), strings.TrimSpace(req.Msg.GetProjectId()), req.Msg.GetOrder(),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.ReorderProjectExecutionEnvironmentsResponse{
		Order: order,
	}), nil
}
