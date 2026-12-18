package api

import (
	"context"
	"net/http"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// ResourcePermissionHandler adapts the five identity ResourcePermissionService
// RPCs to the app-layer ResourcePermissionService. Actor and workspace come
// exclusively from the kernel.ActorContext injected into the request context
// by the edge authn layer; request messages never carry identity.
type ResourcePermissionHandler struct {
	service Service
}

var _ identityv1connect.ResourcePermissionServiceHandler = (*ResourcePermissionHandler)(nil)

// NewResourcePermissionHandler builds a handler over service.
func NewResourcePermissionHandler(service Service) *ResourcePermissionHandler {
	return &ResourcePermissionHandler{service: service}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ResourcePermissionHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewResourcePermissionServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ResourcePermissionHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

// AddCollaborators grants or re-grades a batch of workspace members on one
// resource.
func (h *ResourcePermissionHandler) AddCollaborators(ctx context.Context, req *connect.Request[identityv1.AddCollaboratorsRequest]) (*connect.Response[identityv1.AddCollaboratorsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	resourceType, err := mapResourceType(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	resourceID := msg.GetResourceId()
	if resourceID == "" {
		return nil, invalidArgument("resourceId is required")
	}
	accessLevel, err := mapAccessLevel(msg.GetAccessLevel())
	if err != nil {
		return nil, err
	}
	userIDs := msg.GetUserIds()
	if len(userIDs) == 0 {
		return nil, invalidArgument("userIds must contain at least 1 item")
	}
	for _, userID := range userIDs {
		if userID == "" {
			return nil, invalidArgument("userIds must not contain empty values")
		}
	}

	added, err := h.service.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		AccessLevel:  accessLevel,
		UserIDs:      userIDs,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoCollaborators(added.Items)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&identityv1.AddCollaboratorsResponse{Items: items}), nil
}

// GetGeneralAccess reports the resource's visibility, effective general access
// level, creator id and whether the caller may manage permissions.
func (h *ResourcePermissionHandler) GetGeneralAccess(ctx context.Context, req *connect.Request[identityv1.GetGeneralAccessRequest]) (*connect.Response[identityv1.GetGeneralAccessResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	resourceType, err := mapResourceType(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	resourceID := msg.GetResourceId()
	if resourceID == "" {
		return nil, invalidArgument("resourceId is required")
	}

	general, err := h.service.GetGeneralAccess(ctx, actor, resourceType, resourceID)
	if err != nil {
		return nil, mapAppError(err)
	}
	accessLevel, visibility, err := toProtoGeneralAccess(general)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&identityv1.GetGeneralAccessResponse{
		AccessLevel: accessLevel,
		CanManage:   general.CanManage,
		CreatorId:   general.CreatorID,
		Visibility:  visibility,
	}), nil
}

// ListCollaborators lists the member-level grants joined with member profiles.
func (h *ResourcePermissionHandler) ListCollaborators(ctx context.Context, req *connect.Request[identityv1.ListCollaboratorsRequest]) (*connect.Response[identityv1.ListCollaboratorsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	resourceType, err := mapResourceType(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	resourceID := msg.GetResourceId()
	if resourceID == "" {
		return nil, invalidArgument("resourceId is required")
	}

	collaborators, err := h.service.ListCollaborators(ctx, actor, resourceType, resourceID)
	if err != nil {
		return nil, mapAppError(err)
	}
	items, err := toProtoCollaborators(collaborators)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&identityv1.ListCollaboratorsResponse{Items: items}), nil
}

// RemoveCollaborator revokes one member's grant on one resource.
func (h *ResourcePermissionHandler) RemoveCollaborator(ctx context.Context, req *connect.Request[identityv1.RemoveCollaboratorRequest]) (*connect.Response[identityv1.RemoveCollaboratorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	resourceType, err := mapResourceType(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	resourceID := msg.GetResourceId()
	if resourceID == "" {
		return nil, invalidArgument("resourceId is required")
	}
	userID := msg.GetUserId()
	if userID == "" {
		return nil, invalidArgument("userId is required")
	}

	deleted, err := h.service.RemoveCollaborator(ctx, actor, resourceType, resourceID, userID)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RemoveCollaboratorResponse{
		Deleted: deleted.Deleted,
		Id:      deleted.ID,
	}), nil
}

// SetGeneralAccess sets the workspace-wide general access level on a resource,
// including the legacy client role mapping.
func (h *ResourcePermissionHandler) SetGeneralAccess(ctx context.Context, req *connect.Request[identityv1.SetGeneralAccessRequest]) (*connect.Response[identityv1.SetGeneralAccessResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	resourceType, err := mapResourceType(msg.GetResourceType())
	if err != nil {
		return nil, err
	}
	resourceID := msg.GetResourceId()
	if resourceID == "" {
		return nil, invalidArgument("resourceId is required")
	}

	var accessLevel *identity.AccessLevel
	if msg.AccessLevel != nil {
		level, err := mapAccessLevel(*msg.AccessLevel)
		if err != nil {
			return nil, err
		}
		accessLevel = &level
	}
	role := ""
	if msg.Role != nil {
		role, err = mapLegacyRole(*msg.Role)
		if err != nil {
			return nil, err
		}
	}
	if accessLevel == nil && role == "" {
		return nil, invalidArgument("accessLevel is required")
	}

	input := app.SetGeneralAccessInput{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		AccessLevel:  accessLevel,
		LegacyRole:   role,
	}

	general, err := h.service.SetGeneralAccess(ctx, actor, input)
	if err != nil {
		return nil, mapAppError(err)
	}
	protoAccessLevel, visibility, err := toProtoGeneralAccess(general)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&identityv1.SetGeneralAccessResponse{
		AccessLevel: protoAccessLevel,
		CanManage:   general.CanManage,
		CreatorId:   general.CreatorID,
		Visibility:  visibility,
	}), nil
}

// resolveActor obtains the verified actor from the authn-injected context and
// loads its workspace membership/RBAC facts through the app service.
func (h *ResourcePermissionHandler) resolveActor(ctx context.Context) (app.ActorContext, error) {
	if h == nil || h.service == nil {
		return app.ActorContext{}, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return app.ActorContext{}, unauthenticatedError()
	}
	resolved, err := h.service.ResolveActor(ctx, actor.UserID(), actor.WorkspaceID())
	if err != nil {
		return app.ActorContext{}, mapAppError(err)
	}
	return resolved, nil
}
