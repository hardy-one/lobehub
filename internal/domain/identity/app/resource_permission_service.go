// Package app contains the app layer of the identity bounded context.
//
// ResourcePermissionService implements the five permission-management
// operations of lobehub.v1.identity.ResourcePermissionService over the identity
// store and pure core evaluator. Rules mirror the baseline tRPC router
// (apps/server/src/routers/lambda/resourcePermission.ts) and
// ResourcePermissionModel (packages/database/src/models/resourcePermission.ts);
// see README.md for the rule table and baseline file:line references.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

// ServiceOption customizes a ResourcePermissionService.
type ServiceOption func(*ResourcePermissionService)

// WithClock overrides the clock used when resolving workspace permission-code
// expiry through ResolveActor.
func WithClock(now func() time.Time) ServiceOption {
	return func(s *ResourcePermissionService) {
		if now != nil {
			s.now = now
		}
	}
}

// ResourcePermissionService is the identity permission-management service.
type ResourcePermissionService struct {
	writer    *store.Writer
	evaluator identity.PermissionEvaluator
	now       func() time.Time
}

// NewResourcePermissionService creates the service over db.
func NewResourcePermissionService(db *sql.DB, opts ...ServiceOption) *ResourcePermissionService {
	return newResourcePermissionService(store.NewWriter(db), opts...)
}

// NewResourcePermissionServiceWithWriter creates the service over a store writer.
func NewResourcePermissionServiceWithWriter(writer *store.Writer, opts ...ServiceOption) *ResourcePermissionService {
	return newResourcePermissionService(writer, opts...)
}

func newResourcePermissionService(writer *store.Writer, opts ...ServiceOption) *ResourcePermissionService {
	s := &ResourcePermissionService{
		writer:    writer,
		evaluator: identity.NewPermissionEvaluator(),
		now:       time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ResolveActor loads the caller's workspace membership state and effective
// permission codes at the service clock. Callers that already hold those facts
// may build ActorContext directly; API handlers should use this helper so the
// membership/RBAC rules stay DB-backed.
func (s *ResourcePermissionService) ResolveActor(ctx context.Context, userID, workspaceID string) (ActorContext, error) {
	if workspaceID == "" {
		return ActorContext{UserID: userID}, nil
	}
	access, err := s.writer.LoadActorAccess(ctx, userID, workspaceID, s.now())
	if err != nil {
		return ActorContext{}, internalError("resolve actor access", err)
	}
	return ActorContext{
		UserID:          userID,
		WorkspaceID:     workspaceID,
		Membership:      access.Membership,
		PermissionCodes: access.PermissionCodes,
	}, nil
}

// AddCollaborators grants/re-grades a batch of active workspace members on one
// resource. The creator is silently skipped, duplicate targets are collapsed,
// and every remaining target must be an active member. The response lists the
// resulting collaborator grants for the requested user ids.
func (s *ResourcePermissionService) AddCollaborators(ctx context.Context, actor ActorContext, input AddCollaboratorsInput) (AddedCollaborators, error) {
	if err := validateActor(actor); err != nil {
		return AddedCollaborators{}, err
	}
	if err := validateResourceType(input.ResourceType); err != nil {
		return AddedCollaborators{}, err
	}
	if len(input.UserIDs) < 1 || len(input.UserIDs) > identity.MaxResourceCollaboratorsPerAdd {
		return AddedCollaborators{}, badRequest(fmt.Sprintf(
			"userIds must contain between 1 and %d items", identity.MaxResourceCollaboratorsPerAdd))
	}
	if !input.AccessLevel.IsValid() {
		return AddedCollaborators{}, badRequest(fmt.Sprintf("invalid access level: %s", input.AccessLevel))
	}

	meta, err := s.loadManageableResource(ctx, actor, input.ResourceType, input.ResourceID,
		"Only the creator or a workspace owner can manage member permissions")
	if err != nil {
		return AddedCollaborators{}, err
	}
	if !identity.IsAccessLevelAllowed(input.ResourceType, input.AccessLevel) {
		return AddedCollaborators{}, badRequest(fmt.Sprintf(
			"%s access is not supported for %s", input.AccessLevel, input.ResourceType))
	}

	requested := make(map[string]struct{}, len(input.UserIDs))
	seen := make(map[string]struct{}, len(input.UserIDs))
	targetIDs := make([]string, 0, len(input.UserIDs))
	for _, userID := range input.UserIDs {
		requested[userID] = struct{}{}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		if userID == meta.OwnerID {
			continue
		}
		targetIDs = append(targetIDs, userID)
	}

	if len(targetIDs) > 0 {
		err := s.writer.AddCollaborators(ctx, store.AddCollaboratorsParams{
			WorkspaceID:  actor.WorkspaceID,
			ResourceType: input.ResourceType,
			ResourceID:   input.ResourceID,
			AccessLevel:  input.AccessLevel,
			CreatedBy:    actor.UserID,
			UserIDs:      targetIDs,
		})
		if err != nil {
			if errors.Is(err, store.ErrNotActiveMember) {
				return AddedCollaborators{}, badRequest("Every collaborator must be an active member of the workspace")
			}
			return AddedCollaborators{}, internalError("add collaborators", err)
		}
	}

	rows, err := s.writer.ListCollaborators(ctx, actor.WorkspaceID, input.ResourceType, input.ResourceID)
	if err != nil {
		return AddedCollaborators{}, internalError("list collaborators", err)
	}
	items := make([]Collaborator, 0, len(rows))
	for _, row := range rows {
		if _, ok := requested[row.UserID]; !ok {
			continue
		}
		items = append(items, toCollaborator(row))
	}
	return AddedCollaborators{Items: items}, nil
}

// GetGeneralAccess returns the resource visibility, effective General access
// level, creator id and whether the caller may manage permissions. It does not
// require management authority (it reports canManage instead).
func (s *ResourcePermissionService) GetGeneralAccess(ctx context.Context, actor ActorContext, resourceType identity.ResourceType, resourceID string) (GeneralAccess, error) {
	if err := validateActor(actor); err != nil {
		return GeneralAccess{}, err
	}
	if err := validateResourceType(resourceType); err != nil {
		return GeneralAccess{}, err
	}

	meta, err := s.loadVisibleResource(ctx, actor, resourceType, resourceID)
	if err != nil {
		return GeneralAccess{}, err
	}

	explicit, err := s.writer.GetGeneralAccessLevel(ctx, actor.WorkspaceID, resourceType, resourceID)
	if err != nil {
		return GeneralAccess{}, internalError("get general access level", err)
	}

	accessLevel, err := effectiveGeneralAccessLevel(meta, explicit)
	if err != nil {
		return GeneralAccess{}, err
	}

	return GeneralAccess{
		AccessLevel: accessLevel,
		CanManage:   s.canManage(actor, meta),
		CreatorID:   meta.OwnerID,
		Visibility:  responseVisibility(meta.Visibility),
	}, nil
}

// ListCollaborators returns the member-level grants of one resource joined with
// each member's display profile. Manager-only. Workspace-wide rows are excluded.
func (s *ResourcePermissionService) ListCollaborators(ctx context.Context, actor ActorContext, resourceType identity.ResourceType, resourceID string) ([]Collaborator, error) {
	if err := validateActor(actor); err != nil {
		return nil, err
	}
	if err := validateResourceType(resourceType); err != nil {
		return nil, err
	}
	if _, err := s.loadManageableResource(ctx, actor, resourceType, resourceID,
		"Only the creator or a workspace owner can manage member permissions"); err != nil {
		return nil, err
	}

	rows, err := s.writer.ListCollaborators(ctx, actor.WorkspaceID, resourceType, resourceID)
	if err != nil {
		return nil, internalError("list collaborators", err)
	}
	items := make([]Collaborator, 0, len(rows))
	for _, row := range rows {
		items = append(items, toCollaborator(row))
	}
	return items, nil
}

// RemoveCollaborator revokes one member's grant on one resource. Manager-only;
// workspace-wide rows and other members' grants stay intact. Idempotent: a
// missing grant is still a successful delete.
func (s *ResourcePermissionService) RemoveCollaborator(ctx context.Context, actor ActorContext, resourceType identity.ResourceType, resourceID, targetUserID string) (DeletedResource, error) {
	if err := validateActor(actor); err != nil {
		return DeletedResource{}, err
	}
	if err := validateResourceType(resourceType); err != nil {
		return DeletedResource{}, err
	}
	if _, err := s.loadManageableResource(ctx, actor, resourceType, resourceID,
		"Only the creator or a workspace owner can manage member permissions"); err != nil {
		return DeletedResource{}, err
	}

	if err := s.writer.RemoveCollaborator(ctx, actor.WorkspaceID, resourceType, resourceID, targetUserID); err != nil {
		return DeletedResource{}, internalError("remove collaborator", err)
	}
	return DeletedResource{Deleted: true, ID: targetUserID}, nil
}

// SetGeneralAccess upserts the explicit workspace-wide (user_id IS NULL) access
// level. Manager-only. Supports the released clients' legacy role (editor ->
// edit; viewer -> LegacyViewerAccessLevel(type)). For agentGroup the same level
// is cascaded to the group's virtual (group-owned) agents inside one
// transaction; standalone linked agents keep their own ACL.
func (s *ResourcePermissionService) SetGeneralAccess(ctx context.Context, actor ActorContext, input SetGeneralAccessInput) (GeneralAccess, error) {
	if err := validateActor(actor); err != nil {
		return GeneralAccess{}, err
	}
	if err := validateResourceType(input.ResourceType); err != nil {
		return GeneralAccess{}, err
	}
	if input.AccessLevel == nil && input.LegacyRole == "" {
		return GeneralAccess{}, badRequest("accessLevel is required")
	}
	if input.LegacyRole != "" && input.LegacyRole != "editor" && input.LegacyRole != "viewer" {
		return GeneralAccess{}, badRequest("role must be one of editor or viewer")
	}
	if input.AccessLevel != nil && !input.AccessLevel.IsValid() {
		return GeneralAccess{}, badRequest(fmt.Sprintf("invalid access level: %s", *input.AccessLevel))
	}

	meta, err := s.loadVisibleResource(ctx, actor, input.ResourceType, input.ResourceID)
	if err != nil {
		return GeneralAccess{}, err
	}
	if !s.canManage(actor, meta) {
		return GeneralAccess{}, forbidden("Only the creator or a workspace owner can change general access")
	}

	var accessLevel identity.AccessLevel
	switch {
	case input.AccessLevel != nil:
		accessLevel = *input.AccessLevel
	case input.LegacyRole == "editor":
		accessLevel = identity.AccessEdit
	default:
		legacyLevel, ok := identity.LegacyViewerAccessLevel(input.ResourceType)
		if !ok {
			return GeneralAccess{}, badRequest(fmt.Sprintf("unsupported resource type: %s", input.ResourceType))
		}
		accessLevel = legacyLevel
	}
	if !identity.IsAccessLevelAllowed(input.ResourceType, accessLevel) {
		return GeneralAccess{}, badRequest(fmt.Sprintf(
			"%s access is not supported for %s", accessLevel, input.ResourceType))
	}

	if err := s.writer.SetGeneralAccess(ctx, store.SetGeneralAccessParams{
		WorkspaceID:       actor.WorkspaceID,
		ResourceType:      input.ResourceType,
		ResourceID:        input.ResourceID,
		AccessLevel:       accessLevel,
		CreatedBy:         actor.UserID,
		CascadeAgentGroup: input.ResourceType == identity.ResourceAgentGroup,
	}); err != nil {
		return GeneralAccess{}, internalError("set general access", err)
	}

	return GeneralAccess{
		AccessLevel: accessLevel,
		CanManage:   true,
		CreatorID:   meta.OwnerID,
		Visibility:  responseVisibility(meta.Visibility),
	}, nil
}

func validateActor(actor ActorContext) error {
	if actor.WorkspaceID == "" {
		return badRequest("Resource permissions only apply inside a workspace")
	}
	if actor.UserID == "" {
		return unauthenticated("authentication required")
	}
	return nil
}

func validateResourceType(resourceType identity.ResourceType) error {
	if !resourceType.IsValid() {
		return badRequest(fmt.Sprintf("unsupported resource type: %s", resourceType))
	}
	return nil
}

func (s *ResourcePermissionService) loadManageableResource(ctx context.Context, actor ActorContext, resourceType identity.ResourceType, resourceID, forbiddenMessage string) (identity.ResourceMeta, error) {
	meta, err := s.loadVisibleResource(ctx, actor, resourceType, resourceID)
	if err != nil {
		return meta, err
	}
	if !s.canManage(actor, meta) {
		return meta, forbidden(forbiddenMessage)
	}
	return meta, nil
}

// loadVisibleResource mirrors loadManageableResource/getGeneralAccess resource
// resolution: missing, trashed, other-workspace and another member's creator-
// only (private/owner) resource all answer NOT_FOUND without leaking existence.
func (s *ResourcePermissionService) loadVisibleResource(ctx context.Context, actor ActorContext, resourceType identity.ResourceType, resourceID string) (identity.ResourceMeta, error) {
	meta, err := s.writer.LoadResourceMeta(ctx, resourceType, resourceID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrResourceNotFound):
			return meta, notFound()
		case errors.Is(err, store.ErrUnsupportedResourceType):
			return meta, badRequest(fmt.Sprintf("unsupported resource type: %s", resourceType))
		default:
			return meta, internalError("load resource metadata", err)
		}
	}
	if meta.Deleted {
		return meta, notFound()
	}
	if meta.WorkspaceID != actor.WorkspaceID {
		return meta, notFound()
	}
	if isCreatorOnlyVisibility(meta.Visibility) && meta.OwnerID != actor.UserID {
		return meta, notFound()
	}
	return meta, nil
}

// canManage reuses the pure core evaluator's manage action instead of
// reimplementing creator/:all/RBAC/membership rules. The baseline requires the
// RBAC capability even for the creator, so the core's capability-before-creator
// order is preserved.
func (s *ResourcePermissionService) canManage(actor ActorContext, meta identity.ResourceMeta) bool {
	decision := s.evaluator.Evaluate(identity.PermissionRequest{
		Actor: identity.Actor{
			UserID:          actor.UserID,
			PermissionCodes: actor.PermissionCodes,
		},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: actor.WorkspaceID,
			Membership:  actor.Membership,
		},
		Resource: meta,
		Action:   identity.ActionManage,
	})
	return decision.Allowed
}

func isCreatorOnlyVisibility(visibility identity.ResourceVisibility) bool {
	return visibility == identity.VisibilityPrivate || visibility == identity.VisibilityOwner
}

func effectiveGeneralAccessLevel(meta identity.ResourceMeta, explicit *identity.AccessLevel) (identity.AccessLevel, error) {
	if explicit != nil {
		return *explicit, nil
	}
	if meta.IsCollaborativeBuiltinAgent() {
		return identity.AccessEdit, nil
	}
	level, ok := identity.DefaultAccessLevel(meta.Type)
	if !ok {
		return "", badRequest(fmt.Sprintf("unsupported resource type: %s", meta.Type))
	}
	return level, nil
}

// responseVisibility mirrors `(meta.visibility ?? 'public')`: SQL NULL maps to
// public, otherwise the stored visibility value is returned unchanged.
func responseVisibility(visibility identity.ResourceVisibility) string {
	if visibility == identity.VisibilityUnset {
		return string(identity.VisibilityPublic)
	}
	return string(visibility)
}

func toCollaborator(row store.CollaboratorRow) Collaborator {
	var user *UserProfile
	if row.Profile != nil {
		user = &UserProfile{
			Avatar:   row.Profile.Avatar,
			Email:    row.Profile.Email,
			FullName: row.Profile.FullName,
			ID:       row.Profile.ID,
			Username: row.Profile.Username,
		}
	}
	return Collaborator{
		AccessLevel: row.AccessLevel,
		CreatedAt:   row.CreatedAt,
		User:        user,
		UserID:      row.UserID,
	}
}
