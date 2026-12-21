package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// resourcePermissionMeta mirrors ResourceMeta in
// apps/server/src/services/resourcePermission/index.ts.
type resourcePermissionMeta struct {
	OwnerID     string
	Visibility  string
	WorkspaceID string
	Slug        string
	Virtual     bool
	Deleted     bool
}

func (s *AgentService) loadAgentResourceMeta(
	ctx context.Context,
	agentID string,
) (*resourcePermissionMeta, error) {
	var (
		meta       resourcePermissionMeta
		visibility sql.NullString
		workspace  sql.NullString
		slug       sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, visibility, workspace_id, slug, COALESCE(virtual, false),
			(COALESCE(is_deleted, false) OR deleted_at IS NOT NULL)
		FROM agents WHERE id = $1`, agentID).Scan(
		&meta.OwnerID, &visibility, &workspace, &slug, &meta.Virtual, &meta.Deleted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreError("load agent resource meta", err)
	}
	meta.Visibility = visibility.String
	meta.WorkspaceID = workspace.String
	meta.Slug = slug.String
	return &meta, nil
}

func (s *AgentService) loadGroupResourceMeta(
	ctx context.Context,
	groupID string,
) (*resourcePermissionMeta, error) {
	var (
		meta       resourcePermissionMeta
		visibility sql.NullString
		workspace  sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, visibility, workspace_id,
			(deleted_at IS NOT NULL OR COALESCE(is_deleted, false))
		FROM chat_groups WHERE id = $1`, groupID).Scan(
		&meta.OwnerID, &visibility, &workspace, &meta.Deleted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreError("load agent group resource meta", err)
	}
	meta.Visibility = visibility.String
	meta.WorkspaceID = workspace.String
	return &meta, nil
}

// loadWorkspaceRBAC mirrors RbacModel.loadWorkspacePermissions: the built-in
// role matrix unioned with active, unexpired globally-scoped RBAC grants.
func (s *AgentService) loadWorkspaceRBAC(
	ctx context.Context,
	workspaceID, userID string,
) (identity.WorkspaceMembership, []string, error) {
	var rawRole, primaryOwner string
	err := s.db.QueryRowContext(ctx, `
		SELECT wm.role::text, w.primary_owner_id
		FROM workspace_members wm
		INNER JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.workspace_id = $1 AND wm.user_id = $2 AND wm.deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&rawRole, &primaryOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.WorkspaceMembership{State: identity.MembershipStateNonMember}, nil, nil
	}
	if err != nil {
		return identity.WorkspaceMembership{}, nil, mapStoreError("load workspace membership", err)
	}
	membership := identity.WorkspaceMembership{
		State:          identity.MembershipStateActive,
		RawRole:        rawRole,
		IsPrimaryOwner: primaryOwner == userID,
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT code FROM (
			SELECT DISTINCT p.code::text AS code
			FROM rbac_user_roles AS ur
			INNER JOIN rbac_roles AS r ON r.id = ur.role_id
			INNER JOIN rbac_role_permissions AS rp ON rp.role_id = r.id
			INNER JOIN rbac_permissions AS p ON p.id = rp.permission_id
			WHERE ur.user_id = $1::text
			  AND ur.workspace_id IS NULL
			  AND r.is_active = true
			  AND p.is_active = true
			  AND (ur.expires_at IS NULL OR ur.expires_at > $2::timestamptz)
		) AS effective_codes
		ORDER BY code COLLATE "C"`, userID, s.now())
	if err != nil {
		return identity.WorkspaceMembership{}, nil, mapStoreError("load workspace permission codes", err)
	}
	defer rows.Close()
	grants := make([]identity.PermissionGrant, 0)
	for rows.Next() {
		var code string
		if scanErr := rows.Scan(&code); scanErr != nil {
			return identity.WorkspaceMembership{}, nil, mapStoreError("scan workspace permission code", scanErr)
		}
		grants = append(grants, identity.PermissionGrant{
			Code:             code,
			RoleActive:       true,
			PermissionActive: true,
		})
	}
	if err := rows.Err(); err != nil {
		return identity.WorkspaceMembership{}, nil, mapStoreError("iterate workspace permission codes", err)
	}
	codes := identity.ResolveWorkspacePermissionCodes(
		rawRole, membership.IsPrimaryOwner, grants, s.now(),
	)
	return membership, codes, nil
}

func hasScopedPermission(codes []string, baseCode, scope string) bool {
	target := identity.ScopedPermissionCode(baseCode, scope)
	for _, code := range codes {
		if code == target {
			return true
		}
	}
	return false
}

func hasCapability(codes []string, baseCode string) bool {
	return hasScopedPermission(codes, baseCode, "all") ||
		hasScopedPermission(codes, baseCode, "owner")
}

func hasAllCapability(codes []string, baseCode string) bool {
	return hasScopedPermission(codes, baseCode, "all")
}

// requireCapability enforces the workspace RBAC capability ceiling for one
// operation. Personal scope has no workspace capability layer.
func (s *AgentService) requireCapability(
	ctx context.Context,
	normalized Actor,
	baseCode string,
) error {
	if normalized.WorkspaceID == "" {
		return nil
	}
	membership, codes, err := s.loadWorkspaceRBAC(ctx, normalized.WorkspaceID, normalized.UserID)
	if err != nil {
		return err
	}
	if membership.State != identity.MembershipStateActive {
		return forbidden("workspace membership required")
	}
	if !hasCapability(codes, baseCode) {
		return forbidden("missing required workspace permission")
	}
	return nil
}

func (s *AgentService) loadResourceAccessLevels(
	ctx context.Context,
	workspaceID string,
	resourceType identity.ResourceType,
	resourceID, userID string,
) (*identity.AccessLevel, *identity.AccessLevel, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return nil, nil, nil
	}
	var general *identity.AccessLevel
	var level string
	err := s.db.QueryRowContext(ctx, `
		SELECT access_level::text FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2
		  AND resource_id = $3 AND user_id IS NULL
		LIMIT 1`, workspaceID, string(resourceType), resourceID).Scan(&level)
	if err == nil {
		value := identity.AccessLevel(level)
		general = &value
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, mapStoreError("load general access level", err)
	}

	var collaborator *identity.AccessLevel
	err = s.db.QueryRowContext(ctx, `
		SELECT access_level::text FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2
		  AND resource_id = $3 AND user_id = $4
		LIMIT 1`, workspaceID, string(resourceType), resourceID, userID).Scan(&level)
	if err == nil {
		value := identity.AccessLevel(level)
		collaborator = &value
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, mapStoreError("load collaborator access level", err)
	}
	return general, collaborator, nil
}

func (s *AgentService) evaluateResourcePermission(
	ctx context.Context,
	actor Actor,
	resourceType identity.ResourceType,
	resourceID string,
	meta *resourcePermissionMeta,
	action identity.Action,
) (identity.PermissionDecision, error) {
	if meta == nil {
		return identity.PermissionDecision{}, nil
	}
	req := identity.PermissionRequest{
		Actor: identity.Actor{UserID: actor.UserID},
		Workspace: identity.WorkspaceContext{
			WorkspaceID: actor.WorkspaceID,
			Membership:  identity.WorkspaceMembership{State: identity.MembershipStateNone},
		},
		Resource: identity.ResourceMeta{
			Type:        resourceType,
			ID:          resourceID,
			OwnerID:     meta.OwnerID,
			WorkspaceID: meta.WorkspaceID,
			Visibility:  identity.ResourceVisibility(meta.Visibility),
			Deleted:     meta.Deleted,
			Slug:        meta.Slug,
			Virtual:     meta.Virtual,
		},
		Action: action,
	}

	if actor.WorkspaceID != "" && actor.WorkspaceID == meta.WorkspaceID {
		membership, codes, err := s.loadWorkspaceRBAC(ctx, actor.WorkspaceID, actor.UserID)
		if err != nil {
			return identity.PermissionDecision{}, err
		}
		req.Actor.PermissionCodes = codes
		req.Workspace.Membership = membership
	}
	if meta.WorkspaceID != "" {
		general, collaborator, err := s.loadResourceAccessLevels(
			ctx, meta.WorkspaceID, resourceType, resourceID, actor.UserID,
		)
		if err != nil {
			return identity.PermissionDecision{}, err
		}
		req.GeneralAccess = general
		req.CollaboratorGrant = collaborator
	}
	return identity.EvaluatePermission(req), nil
}
