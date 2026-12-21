package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	maxWorkspaceNameLength        = 255
	maxWorkspaceDescriptionLength = 1000
)

// WorkspaceHandler adapts the workspace WorkspaceService RPCs to the
// PostgreSQL WorkspaceStore / WorkspaceMemberStore. Actor and workspace scope
// come exclusively from the kernel.ActorContext injected into the request
// context by the edge authn layer; request messages never carry a caller
// identity. A new scoped store pair is constructed for every request.
type WorkspaceHandler struct {
	db        *sql.DB
	lifecycle *workspaceapp.LifecycleService
}

var _ workspacev1connect.WorkspaceServiceHandler = (*WorkspaceHandler)(nil)

// NewWorkspaceHandler builds a handler over the PostgreSQL pool.
func NewWorkspaceHandler(db *sql.DB) *WorkspaceHandler {
	return &WorkspaceHandler{db: db, lifecycle: workspaceapp.NewLifecycleService(db)}
}

func (h *WorkspaceHandler) recordAudit(
	ctx context.Context,
	actor *kernel.ActorContext,
	workspaceID string,
	action string,
	resourceType string,
	resourceID string,
	metadata map[string]any,
) error {
	return workspaceapp.EmitWorkspaceAudit(
		ctx, h.db, time.Now, workspaceID, actor.UserID(),
		action, resourceType, resourceID, metadata,
	)
}

func appActor(actor *kernel.ActorContext) workspaceapp.Actor {
	if actor == nil {
		return workspaceapp.Actor{}
	}
	return workspaceapp.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *WorkspaceHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return workspacev1connect.NewWorkspaceServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *WorkspaceHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// resolveActor obtains the verified actor from the authn-injected context.
func (h *WorkspaceHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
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

func workspaceIDOption(actor *kernel.ActorContext) *string {
	if actor == nil {
		return nil
	}
	if workspaceID := strings.TrimSpace(actor.WorkspaceID()); workspaceID != "" {
		return &workspaceID
	}
	return nil
}

func (h *WorkspaceHandler) workspaceStore(actor *kernel.ActorContext) *store.WorkspaceStore {
	return store.NewWorkspaceStore(h.db, store.WorkspaceStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func (h *WorkspaceHandler) memberStore(actor *kernel.ActorContext) *store.WorkspaceMemberStore {
	return store.NewWorkspaceMemberStore(h.db, store.WorkspaceMemberStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func (h *WorkspaceHandler) teamStore(actor *kernel.ActorContext) *store.WorkspaceTeamStore {
	return store.NewWorkspaceTeamStore(h.db, store.WorkspaceTeamStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func (h *WorkspaceHandler) userSettingsStore(actor *kernel.ActorContext) *store.WorkspaceUserSettingsStore {
	return store.NewWorkspaceUserSettingsStore(h.db, store.WorkspaceUserSettingsStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

func (h *WorkspaceHandler) invitationStore(actor *kernel.ActorContext) *store.WorkspaceInvitationStore {
	return store.NewWorkspaceInvitationStore(h.db, store.WorkspaceInvitationStoreOptions{
		UserID:      actor.UserID(),
		WorkspaceID: workspaceIDOption(actor),
	})
}

// invitationTokenStore intentionally leaves WorkspaceID unpinned. Invitation
// tokens are global capabilities and the invitee is not a member yet, so an
// actor currently scoped to another workspace must still be able to inspect
// and accept an invitation addressed to them.
func (h *WorkspaceHandler) invitationTokenStore(actor *kernel.ActorContext) *store.WorkspaceInvitationStore {
	return store.NewWorkspaceInvitationStore(h.db, store.WorkspaceInvitationStoreOptions{
		UserID: actor.UserID(),
	})
}

// effectiveWorkspaceID resolves the target workspace: an explicit request id
// wins (the store validates it against the actor's scope), and an empty id
// falls back to the actor's workspace when present.
func effectiveWorkspaceID(requested string, actor *kernel.ActorContext) (string, error) {
	id := strings.TrimSpace(requested)
	if id != "" {
		return id, nil
	}
	if actor != nil {
		if scoped := strings.TrimSpace(actor.WorkspaceID()); scoped != "" {
			return scoped, nil
		}
	}
	return "", invalidArgument("workspaceId is required")
}

func validateWorkspaceName(name string) error {
	if strings.TrimSpace(name) == "" {
		return invalidArgument("name is required")
	}
	if utf8.RuneCountInString(name) > maxWorkspaceNameLength {
		return invalidArgument("name must be at most 255 characters")
	}
	return nil
}

func validateWorkspaceSlug(slug string) error {
	if !core.IsWorkspaceSlugValid(slug) {
		return invalidArgument("invalid slug")
	}
	return nil
}

func validateWorkspaceDescription(description string) error {
	if utf8.RuneCountInString(description) > maxWorkspaceDescriptionLength {
		return invalidArgument("description must be at most 1000 characters")
	}
	return nil
}

// CheckWorkspaceSlugAvailable reports whether a slug is free globally. The
// unique index spans all workspaces, so the lookup intentionally runs
// unscoped by workspace (still per-request and actor-bound).
func (h *WorkspaceHandler) CheckWorkspaceSlugAvailable(ctx context.Context, req *connect.Request[workspacev1.CheckWorkspaceSlugAvailableRequest]) (*connect.Response[workspacev1.CheckWorkspaceSlugAvailableResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	slug := req.Msg.GetSlug()
	if err := validateWorkspaceSlug(slug); err != nil {
		return nil, err
	}
	lookup := store.NewWorkspaceStore(h.db, store.WorkspaceStoreOptions{UserID: actor.UserID()})
	existing, err := lookup.FindBySlug(ctx, slug)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.CheckWorkspaceSlugAvailableResponse{
		Available: existing == nil,
	}), nil
}

// CreateWorkspace creates a workspace with the caller as primary owner.
func (h *WorkspaceHandler) CreateWorkspace(ctx context.Context, req *connect.Request[workspacev1.CreateWorkspaceRequest]) (*connect.Response[workspacev1.CreateWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	if err := validateWorkspaceName(msg.GetName()); err != nil {
		return nil, err
	}
	if err := validateWorkspaceSlug(msg.GetSlug()); err != nil {
		return nil, err
	}
	input := store.CreateWorkspaceInput{
		Name: msg.GetName(),
		Slug: msg.GetSlug(),
	}
	if msg.Description != nil {
		if err := validateWorkspaceDescription(*msg.Description); err != nil {
			return nil, err
		}
		value := *msg.Description
		input.Description = &value
	}
	if msg.Avatar != nil {
		value := *msg.Avatar
		input.Avatar = &value
	}

	record, err := h.workspaceStore(actor).Create(ctx, input)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if err := h.recordAudit(ctx, actor, record.ID, "workspace.created", "workspace", record.ID, map[string]any{
		"slug": record.Slug,
		"name": record.Name,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	workspace, err := toProtoWorkspace(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.CreateWorkspaceResponse{Workspace: workspace}), nil
}

// GetWorkspace returns one workspace visible to the caller by id.
func (h *WorkspaceHandler) GetWorkspace(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceRequest]) (*connect.Response[workspacev1.GetWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetId(), actor)
	if err != nil {
		return nil, err
	}
	record, err := h.workspaceStore(actor).FindByID(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace not found")
	}
	hasMembership, err := h.memberStore(actor).HasActiveMembership(ctx, workspaceID, actor.UserID())
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if !hasMembership {
		return nil, notFoundError("workspace not found")
	}
	workspace, err := toProtoWorkspace(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceResponse{Workspace: workspace}), nil
}

// GetWorkspaceBySlug resolves one workspace visible to the caller by slug.
func (h *WorkspaceHandler) GetWorkspaceBySlug(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceBySlugRequest]) (*connect.Response[workspacev1.GetWorkspaceBySlugResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	slug := strings.TrimSpace(req.Msg.GetSlug())
	if slug == "" {
		return nil, invalidArgument("slug is required")
	}
	record, err := h.workspaceStore(actor).FindBySlug(ctx, slug)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace not found")
	}
	hasMembership, err := h.memberStore(actor).HasActiveMembership(ctx, record.ID, actor.UserID())
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if !hasMembership {
		return nil, notFoundError("workspace not found")
	}
	workspace, err := toProtoWorkspace(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceBySlugResponse{Workspace: workspace}), nil
}

// ListWorkspaces lists workspaces where the caller holds an active membership.
func (h *WorkspaceHandler) ListWorkspaces(ctx context.Context, req *connect.Request[workspacev1.ListWorkspacesRequest]) (*connect.Response[workspacev1.ListWorkspacesResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	items, err := h.workspaceStore(actor).ListUserWorkspaces(ctx)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	response := &workspacev1.ListWorkspacesResponse{
		Items: make([]*workspacev1.WorkspaceMembership, 0, len(items)),
	}
	for _, item := range items {
		mapped, mapErr := toProtoWorkspaceMembership(item)
		if mapErr != nil {
			return nil, internalError()
		}
		response.Items = append(response.Items, mapped)
	}
	return connect.NewResponse(response), nil
}

// UpdateWorkspace patches name, slug, description and avatar.
func (h *WorkspaceHandler) UpdateWorkspace(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceRequest]) (*connect.Response[workspacev1.UpdateWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	workspaceID, err := effectiveWorkspaceID(msg.GetId(), actor)
	if err != nil {
		return nil, err
	}
	var patch store.WorkspaceUpdate
	if msg.Name != nil {
		if err := validateWorkspaceName(*msg.Name); err != nil {
			return nil, err
		}
		patch.Name = store.SetOptional(*msg.Name)
	}
	if msg.Slug != nil {
		if err := validateWorkspaceSlug(*msg.Slug); err != nil {
			return nil, err
		}
		patch.Slug = store.SetOptional(*msg.Slug)
	}
	if msg.Description != nil {
		if msg.Description.Value == nil {
			patch.Description = store.ClearOptional[*string]()
		} else {
			if err := validateWorkspaceDescription(*msg.Description.Value); err != nil {
				return nil, err
			}
			value := *msg.Description.Value
			patch.Description = store.SetOptional(&value)
		}
	}
	if msg.Avatar != nil {
		if msg.Avatar.Value == nil {
			patch.Avatar = store.ClearOptional[*string]()
		} else {
			value := *msg.Avatar.Value
			patch.Avatar = store.SetOptional(&value)
		}
	}

	record, err := h.workspaceStore(actor).Update(ctx, workspaceID, patch)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "workspace.updated", "workspace", workspaceID, nil); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	workspace, err := toProtoWorkspace(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceResponse{Workspace: workspace}), nil
}

// DeleteWorkspace hard-deletes a workspace owned by the caller.
func (h *WorkspaceHandler) DeleteWorkspace(ctx context.Context, req *connect.Request[workspacev1.DeleteWorkspaceRequest]) (*connect.Response[workspacev1.DeleteWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetId(), actor)
	if err != nil {
		return nil, err
	}
	record, err := h.workspaceStore(actor).FindByID(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace not found")
	}
	role, err := h.memberStore(actor).GetActiveMembershipRole(ctx, workspaceID, actor.UserID())
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if role == "" {
		return nil, notFoundError("workspace not found")
	}
	if role != core.RoleOwner || record.PrimaryOwnerID != actor.UserID() {
		return nil, newConnectError(connect.CodePermissionDenied, "only the primary owner can delete a workspace")
	}
	deleted, err := h.lifecycle.DeleteWorkspace(ctx, appActor(actor), workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if deleted == 0 {
		return nil, notFoundError("workspace not found")
	}
	return connect.NewResponse(&workspacev1.DeleteWorkspaceResponse{
		Deleted:     true,
		WorkspaceId: workspaceID,
	}), nil
}

// TransferWorkspaceOwnership swaps primary ownership in one transaction.
func (h *WorkspaceHandler) TransferWorkspaceOwnership(ctx context.Context, req *connect.Request[workspacev1.TransferWorkspaceOwnershipRequest]) (*connect.Response[workspacev1.TransferWorkspaceOwnershipResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	newOwner := strings.TrimSpace(req.Msg.GetNewPrimaryOwnerUserId())
	if newOwner == "" {
		return nil, invalidArgument("newPrimaryOwnerUserId is required")
	}
	result, err := h.workspaceStore(actor).TransferPrimaryOwnership(ctx, workspaceID, newOwner)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if result == nil {
		return nil, internalError()
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "workspace.primary_ownership_transferred", "workspace", workspaceID, map[string]any{
		"previousPrimaryOwnerUserId": result.PreviousPrimaryOwnerUserID,
		"newPrimaryOwnerUserId":      result.NewPrimaryOwnerUserID,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	updatedAt, err := toProtoTimestamp(result.UpdatedAt)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.TransferWorkspaceOwnershipResponse{
		WorkspaceId:                result.WorkspaceID,
		PreviousPrimaryOwnerUserId: result.PreviousPrimaryOwnerUserID,
		NewPrimaryOwnerUserId:      result.NewPrimaryOwnerUserID,
		UpdatedAt:                  updatedAt,
	}), nil
}

// GetWorkspaceMember returns one active membership visible to the caller.
func (h *WorkspaceHandler) GetWorkspaceMember(ctx context.Context, req *connect.Request[workspacev1.GetWorkspaceMemberRequest]) (*connect.Response[workspacev1.GetWorkspaceMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	record, err := h.memberStore(actor).GetMember(ctx, workspaceID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace member not found")
	}
	member, err := toProtoWorkspaceMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.GetWorkspaceMemberResponse{Member: member}), nil
}

// ListWorkspaceMembers lists active memberships (or all with tombstones).
func (h *WorkspaceHandler) ListWorkspaceMembers(ctx context.Context, req *connect.Request[workspacev1.ListWorkspaceMembersRequest]) (*connect.Response[workspacev1.ListWorkspaceMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	records, err := h.memberStore(actor).ListMembers(ctx, workspaceID, store.ListMembersOptions{
		IncludeDeleted: req.Msg.GetIncludeDeleted(),
	})
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	response := &workspacev1.ListWorkspaceMembersResponse{
		Items: make([]*workspacev1.WorkspaceMember, 0, len(records)),
	}
	for i := range records {
		member, mapErr := toProtoWorkspaceMember(&records[i])
		if mapErr != nil {
			return nil, internalError()
		}
		response.Items = append(response.Items, member)
	}
	return connect.NewResponse(response), nil
}

// AddWorkspaceMember inserts or revives a membership.
func (h *WorkspaceHandler) AddWorkspaceMember(ctx context.Context, req *connect.Request[workspacev1.AddWorkspaceMemberRequest]) (*connect.Response[workspacev1.AddWorkspaceMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	role, err := roleFromProtoForAdd(req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	record, err := h.memberStore(actor).AddMember(ctx, store.AddMemberInput{
		WorkspaceID: workspaceID,
		UserID:      userID,
		Role:        role,
	})
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "member.added", "member", userID, map[string]any{
		"role": role,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	member, err := toProtoWorkspaceMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.AddWorkspaceMemberResponse{Member: member}), nil
}

// UpdateWorkspaceMemberRole changes an active non-owner membership's role.
func (h *WorkspaceHandler) UpdateWorkspaceMemberRole(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceMemberRoleRequest]) (*connect.Response[workspacev1.UpdateWorkspaceMemberRoleResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	role, err := roleFromProtoForUpdate(req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	affected, err := h.memberStore(actor).UpdateMemberRole(ctx, workspaceID, userID, role)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if affected == 0 {
		return nil, notFoundError("workspace member not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "member.role_updated", "member", userID, map[string]any{
		"role": role,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceMemberRoleResponse{
		Updated:     true,
		WorkspaceId: workspaceID,
		UserId:      userID,
	}), nil
}

// UpdateWorkspaceMemberProfile patches title/responsibilities and config keys.
func (h *WorkspaceHandler) UpdateWorkspaceMemberProfile(ctx context.Context, req *connect.Request[workspacev1.UpdateWorkspaceMemberProfileRequest]) (*connect.Response[workspacev1.UpdateWorkspaceMemberProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	patch := store.MemberProfileUpdate{
		Title:            nullableStringPatch(req.Msg.Title),
		Responsibilities: nullableStringPatch(req.Msg.Responsibilities),
		Nickname:         nullableStringPatch(req.Msg.Nickname),
		BadgeColor:       nullableStringPatch(req.Msg.BadgeColor),
	}
	record, err := h.memberStore(actor).UpdateMemberProfile(ctx, workspaceID, userID, patch)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("workspace member not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "member.profile_updated", "member", userID, nil); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	member, err := toProtoWorkspaceMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.UpdateWorkspaceMemberProfileResponse{Member: member}), nil
}

// RemoveWorkspaceMember soft-deletes an active non-owner membership.
func (h *WorkspaceHandler) RemoveWorkspaceMember(ctx context.Context, req *connect.Request[workspacev1.RemoveWorkspaceMemberRequest]) (*connect.Response[workspacev1.RemoveWorkspaceMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	result, err := h.lifecycle.RemoveMember(ctx, appActor(actor), workspaceID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.RemoveWorkspaceMemberResponse{
		Removed:                result.Removed,
		TeamMembershipsRemoved: result.TeamMembershipsRemoved,
	}), nil
}

// LeaveWorkspace removes the authenticated actor from the workspace.
func (h *WorkspaceHandler) LeaveWorkspace(ctx context.Context, req *connect.Request[workspacev1.LeaveWorkspaceRequest]) (*connect.Response[workspacev1.LeaveWorkspaceResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	result, err := h.lifecycle.LeaveWorkspace(ctx, appActor(actor), workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	return connect.NewResponse(&workspacev1.LeaveWorkspaceResponse{
		Left:                   result.Removed,
		WorkspaceId:            workspaceID,
		TeamMembershipsRemoved: result.TeamMembershipsRemoved,
	}), nil
}

// RestoreWorkspaceMember revives a soft-deleted membership with a new role.
func (h *WorkspaceHandler) RestoreWorkspaceMember(ctx context.Context, req *connect.Request[workspacev1.RestoreWorkspaceMemberRequest]) (*connect.Response[workspacev1.RestoreWorkspaceMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	role, err := roleFromProtoForUpdate(req.Msg.GetRole())
	if err != nil {
		return nil, err
	}
	record, err := h.memberStore(actor).RestoreRemovedMember(ctx, workspaceID, userID, role)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if record == nil {
		return nil, notFoundError("removed workspace member not found")
	}
	if err := h.recordAudit(ctx, actor, workspaceID, "member.restored", "member", userID, map[string]any{
		"role": role,
	}); err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	member, err := toProtoWorkspaceMember(record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&workspacev1.RestoreWorkspaceMemberResponse{Member: member}), nil
}

// PurgeWorkspaceMember hard-deletes a soft-deleted membership tombstone.
func (h *WorkspaceHandler) PurgeWorkspaceMember(ctx context.Context, req *connect.Request[workspacev1.PurgeWorkspaceMemberRequest]) (*connect.Response[workspacev1.PurgeWorkspaceMemberResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(req.Msg.GetUserId())
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}
	purged, err := h.memberStore(actor).PurgeRemovedMember(ctx, workspaceID, userID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	if purged {
		if err := h.recordAudit(ctx, actor, workspaceID, "member.purged", "member", userID, nil); err != nil {
			return nil, mapWorkspaceStoreError(err)
		}
	}
	return connect.NewResponse(&workspacev1.PurgeWorkspaceMemberResponse{Purged: purged}), nil
}

// ListWorkspaceRemovedMembers lists removed memberships with profile and
// audit attribution. Owner/admin only.
func (h *WorkspaceHandler) ListWorkspaceRemovedMembers(
	ctx context.Context,
	req *connect.Request[workspacev1.ListWorkspaceRemovedMembersRequest],
) (*connect.Response[workspacev1.ListWorkspaceRemovedMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	records, err := h.memberStore(actor).ListRemovedMembers(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.WorkspaceRemovedMember, 0, len(records))
	for _, record := range records {
		role, roleErr := roleRecordToProto(record.Role)
		if roleErr != nil {
			return nil, internalError()
		}
		removedAt, tsErr := toProtoTimestamp(record.RemovedAt)
		if tsErr != nil {
			return nil, internalError()
		}
		items = append(items, &workspacev1.WorkspaceRemovedMember{
			WorkspaceId: record.WorkspaceID,
			UserId:      record.UserID,
			Role:        role,
			Avatar:      optionalString(record.Avatar),
			Email:       optionalString(record.Email),
			FullName:    optionalString(record.FullName),
			Username:    optionalString(record.Username),
			Title:       optionalString(record.Title),
			RemovedAt:   removedAt,
			Reason:      record.Reason,
			RemovedBy:   optionalString(record.RemovedBy),
		})
	}
	return connect.NewResponse(&workspacev1.ListWorkspaceRemovedMembersResponse{Items: items}), nil
}

// SearchWorkspaceAssignableMembers searches active members who may own tasks.
func (h *WorkspaceHandler) SearchWorkspaceAssignableMembers(
	ctx context.Context,
	req *connect.Request[workspacev1.SearchWorkspaceAssignableMembersRequest],
) (*connect.Response[workspacev1.SearchWorkspaceAssignableMembersResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	workspaceID, err := effectiveWorkspaceID(req.Msg.GetWorkspaceId(), actor)
	if err != nil {
		return nil, err
	}
	result, err := h.memberStore(actor).SearchAssignableMembers(
		ctx, workspaceID, req.Msg.GetQuery(), req.Msg.GetLimit(),
	)
	if err != nil {
		return nil, mapWorkspaceStoreError(err)
	}
	items := make([]*workspacev1.WorkspaceAssignableMember, 0, len(result.Items))
	for _, record := range result.Items {
		role, roleErr := roleRecordToProto(record.Role)
		if roleErr != nil {
			return nil, internalError()
		}
		items = append(items, &workspacev1.WorkspaceAssignableMember{
			UserId:   record.UserID,
			Role:     role,
			Nickname: optionalString(record.Nickname),
		})
	}
	return connect.NewResponse(&workspacev1.SearchWorkspaceAssignableMembersResponse{
		Items: items,
		Total: result.Total,
	}), nil
}
