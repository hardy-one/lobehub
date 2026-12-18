package core

import "time"

// Permission action base codes used by per-resource permission checks
// (packages/const/src/rbac.ts PERMISSION_ACTIONS and
// apps/server/src/services/resourcePermission/index.ts RESOURCE_ACTIONS).
const (
	PermissionAgentRead       = "agent:read"
	PermissionAgentUpdate     = "agent:update"
	PermissionAgentDelete     = "agent:delete"
	PermissionDocumentRead    = "document:read"
	PermissionDocumentUpdate  = "document:update"
	PermissionDocumentDelete  = "document:delete"
	PermissionKnowledgeRead   = "knowledge_base:read"
	PermissionKnowledgeUpdate = "knowledge_base:update"
	PermissionKnowledgeDelete = "knowledge_base:delete"
	PermissionAIModelInvoke   = "ai_model:invoke"
)

// ResourceActionCodes names the RBAC base actions for one resource type.
type ResourceActionCodes struct {
	Read   string
	Update string
	Delete string
}

var resourceActionCodes = map[ResourceType]ResourceActionCodes{
	ResourceAgent: {
		Read:   PermissionAgentRead,
		Update: PermissionAgentUpdate,
		Delete: PermissionAgentDelete,
	},
	ResourceAgentGroup: {
		Read:   PermissionAgentRead,
		Update: PermissionAgentUpdate,
		Delete: PermissionAgentDelete,
	},
	ResourceDocument: {
		Read:   PermissionDocumentRead,
		Update: PermissionDocumentUpdate,
		Delete: PermissionDocumentDelete,
	},
	ResourceKnowledgeBase: {
		Read:   PermissionKnowledgeRead,
		Update: PermissionKnowledgeUpdate,
		Delete: PermissionKnowledgeDelete,
	},
}

// ResourceActionCodesFor returns the RBAC base actions for a resource type.
func ResourceActionCodesFor(t ResourceType) (ResourceActionCodes, bool) {
	codes, ok := resourceActionCodes[t]
	return codes, ok
}

// RBACActionFor maps a resource type and requested action to the base
// permission action code used for capability checks, mirroring getRbacAction.
func RBACActionFor(t ResourceType, action Action) (string, bool) {
	codes, ok := resourceActionCodes[t]
	if !ok {
		return "", false
	}
	switch action {
	case ActionView:
		return codes.Read, true
	case ActionUse:
		return PermissionAIModelInvoke, true
	case ActionDelete:
		return codes.Delete, true
	case ActionEdit, ActionManage, ActionTransfer, ActionChangeVisibility:
		return codes.Update, true
	default:
		return "", false
	}
}

// ScopedPermissionCode returns "<base>:all" or "<base>:owner".
func ScopedPermissionCode(baseCode, scope string) string {
	return baseCode + ":" + scope
}

// WorkspaceRolePermissionCodes returns the in-code permission matrix for one
// built-in workspace role (WORKSPACE_ROLE_PERMISSIONS). The returned slice is
// a copy and may be mutated by the caller.
func WorkspaceRolePermissionCodes(role WorkspaceRole) []string {
	var codes []string
	switch role {
	case WorkspaceRoleOwner:
		codes = workspaceOwnerRoleCodes
	case WorkspaceRoleAdmin:
		codes = workspaceAdminRoleCodes
	case WorkspaceRoleMember:
		codes = workspaceMemberRoleCodes
	case WorkspaceRoleViewer:
		codes = workspaceViewerRoleCodes
	default:
		return nil
	}
	out := make([]string, len(codes))
	copy(out, codes)
	return out
}

// PermissionGrant is one globally-scoped (rbac_user_roles.workspace_id IS NULL)
// role-to-permission assignment as read by RbacModel. RoleActive mirrors
// rbac_roles.is_active, PermissionActive mirrors rbac_permissions.is_active,
// and ExpiresAt mirrors rbac_user_roles.expires_at (nil = never expires).
type PermissionGrant struct {
	Code             string
	RoleActive       bool
	PermissionActive bool
	ExpiresAt        *time.Time
}

// ResolveWorkspacePermissionCodes expands a workspace membership role through
// the in-code matrix and unions active global DB grants, mirroring
// RbacModel.loadWorkspacePermissions. Only grants whose role and permission are
// active and whose assignment has not expired (expires_at > now) contribute.
// Duplicate codes are removed while preserving order.
//
// The caller must separately enforce active workspace membership; this helper
// only resolves codes for a role/global-grant snapshot.
func ResolveWorkspacePermissionCodes(
	rawRole string,
	isPrimaryOwner bool,
	globalGrants []PermissionGrant,
	now time.Time,
) []string {
	role := NormalizeWorkspaceRole(rawRole, isPrimaryOwner)
	seen := make(map[string]struct{})
	codes := make([]string, 0, 32)
	add := func(code string) {
		if code == "" {
			return
		}
		if _, ok := seen[code]; ok {
			return
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}

	for _, code := range WorkspaceRolePermissionCodes(role) {
		add(code)
	}
	for _, grant := range globalGrants {
		if !grant.RoleActive || !grant.PermissionActive {
			continue
		}
		if grant.ExpiresAt != nil && !grant.ExpiresAt.After(now) {
			continue
		}
		add(grant.Code)
	}
	return codes
}

var workspaceOwnerRoleCodes = []string{
	"workspace:read:all",
	"workspace:update:all",
	"workspace:delete:all",
	"workspace:settings_update:all",
	"workspace:billing_read:all",
	"workspace:billing_manage:all",
	"workspace_member:read:all",
	"workspace_member:invite:all",
	"workspace_member:remove:all",
	"workspace_member:update_role:all",
	"workspace_audit:read:all",
	"workspace_role:read:all",
	"workspace_role:create:all",
	"workspace_role:update:all",
	"workspace_role:delete:all",
	"agent:read:all",
	"agent:create:all",
	"agent:update:all",
	"agent:delete:all",
	"agent:fork:all",
	"agent_label:read:all",
	"agent_label:create:all",
	"agent_label:update:all",
	"agent_label:delete:all",
	"session:read:all",
	"session:create:all",
	"session:update:all",
	"session:delete:all",
	"session_group:read:all",
	"session_group:create:all",
	"session_group:update:all",
	"session_group:delete:all",
	"message:read:all",
	"message:create:all",
	"message:update:all",
	"message:delete:all",
	"topic:read:all",
	"topic:create:all",
	"topic:update:all",
	"topic:delete:all",
	"topic_comment:read:all",
	"topic_comment:create:all",
	"topic_comment:update:all",
	"topic_comment:delete:all",
	"topic_comment:restore:all",
	"file:read:all",
	"file:upload:all",
	"file:update:all",
	"file:delete:all",
	"document:read:all",
	"document:create:all",
	"document:update:all",
	"document:delete:all",
	"document_comment:read:all",
	"document_comment:create:all",
	"document_comment:update:all",
	"document_comment:delete:all",
	"knowledge_base:read:all",
	"knowledge_base:create:all",
	"knowledge_base:update:all",
	"knowledge_base:delete:all",
	"ai_model:read:all",
	"ai_model:invoke:all",
	"ai_model:create:all",
	"ai_model:update:all",
	"ai_model:delete:all",
	"ai_provider:read:all",
	"ai_provider:create:all",
	"ai_provider:update:all",
	"ai_provider:delete:all",
	"api_key:read:all",
	"api_key:create:all",
	"api_key:update:all",
	"api_key:delete:all",
}

var workspaceAdminRoleCodes = []string{
	"workspace:read:all",
	"workspace:update:all",
	"workspace:settings_update:all",
	"workspace_member:read:all",
	"workspace_member:invite:all",
	"workspace_member:remove:all",
	"workspace_member:update_role:all",
	"workspace_audit:read:all",
	"workspace_role:read:all",
	"workspace_role:create:all",
	"workspace_role:update:all",
	"workspace_role:delete:all",
	"agent:read:all",
	"agent:create:owner",
	"agent:update:all",
	"agent:delete:owner",
	"agent:fork:owner",
	"agent_label:read:all",
	"agent_label:create:all",
	"agent_label:update:all",
	"agent_label:delete:all",
	"session:read:all",
	"session:create:owner",
	"session:update:owner",
	"session:delete:owner",
	"session_group:read:all",
	"session_group:create:all",
	"session_group:update:all",
	"session_group:delete:all",
	"message:read:all",
	"message:create:owner",
	"message:update:owner",
	"message:delete:owner",
	"topic:read:all",
	"topic:create:owner",
	"topic:update:owner",
	"topic:delete:owner",
	"topic_comment:read:all",
	"topic_comment:create:owner",
	"topic_comment:update:owner",
	"topic_comment:delete:owner",
	"file:read:all",
	"file:upload:owner",
	"file:update:owner",
	"file:delete:owner",
	"document:read:all",
	"document:create:owner",
	"document:update:owner",
	"document:delete:owner",
	"document_comment:read:all",
	"document_comment:create:owner",
	"document_comment:update:owner",
	"document_comment:delete:all",
	"knowledge_base:read:all",
	"knowledge_base:create:owner",
	"knowledge_base:update:all",
	"knowledge_base:delete:owner",
	"ai_model:read:all",
	"ai_model:invoke:all",
	"ai_model:create:all",
	"ai_model:update:all",
	"ai_model:delete:all",
	"ai_provider:read:all",
	"ai_provider:create:all",
	"ai_provider:update:all",
	"ai_provider:delete:all",
	"api_key:read:all",
	"api_key:create:all",
	"api_key:update:all",
	"api_key:delete:all",
}

var workspaceMemberRoleCodes = []string{
	"workspace:read:all",
	"workspace_member:read:all",
	"agent:read:all",
	"agent:create:owner",
	"agent:update:owner",
	"agent:delete:owner",
	"agent:fork:owner",
	"agent_label:read:all",
	"session:read:all",
	"session:create:owner",
	"session:update:owner",
	"session:delete:owner",
	"session_group:read:all",
	"session_group:create:all",
	"session_group:update:all",
	"session_group:delete:all",
	"message:read:all",
	"message:create:owner",
	"message:update:owner",
	"message:delete:owner",
	"topic:read:all",
	"topic:create:owner",
	"topic:update:owner",
	"topic:delete:owner",
	"topic_comment:read:all",
	"topic_comment:create:owner",
	"topic_comment:update:owner",
	"topic_comment:delete:owner",
	"file:read:all",
	"file:upload:owner",
	"file:update:owner",
	"file:delete:owner",
	"document:read:all",
	"document:create:owner",
	"document:update:owner",
	"document:delete:owner",
	"document_comment:read:all",
	"document_comment:create:owner",
	"document_comment:update:owner",
	"document_comment:delete:owner",
	"knowledge_base:read:all",
	"knowledge_base:create:owner",
	"knowledge_base:update:owner",
	"knowledge_base:delete:owner",
	"ai_model:read:all",
	"ai_model:invoke:all",
	"ai_provider:read:all",
	"api_key:read:owner",
	"api_key:create:owner",
	"api_key:update:owner",
	"api_key:delete:owner",
}

var workspaceViewerRoleCodes = []string{
	"workspace:read:all",
	"workspace_member:read:all",
	"agent:read:all",
	"agent_label:read:all",
	"session:read:all",
	"session_group:read:all",
	"message:read:all",
	"topic:read:all",
	"topic_comment:read:all",
	"file:read:all",
	"document:read:all",
	"document_comment:read:all",
	"knowledge_base:read:all",
	"ai_model:read:all",
	"ai_provider:read:all",
}
