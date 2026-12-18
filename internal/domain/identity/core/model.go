// Package core contains the pure identity domain model: resource permission
// types, access-level invariants, RBAC role/permission semantics, and the
// side-effect-free PermissionEvaluator port implementation.
//
// The package is intentionally I/O-free. It must not import database, cache,
// queue, HTTP or transport packages (enforced by the depguard rules).
package core

// ResourceType enumerates the polymorphic resource kinds that support
// per-resource permission grants (packages/database/src/schemas/resourcePermission.ts
// PERMISSION_RESOURCE_TYPES).
type ResourceType string

const (
	ResourceAgent         ResourceType = "agent"
	ResourceAgentGroup    ResourceType = "agentGroup"
	ResourceDocument      ResourceType = "document"
	ResourceKnowledgeBase ResourceType = "knowledgeBase"
)

// MaxResourceCollaboratorsPerAdd is the per-call cap on userIds accepted by
// addCollaborators, mirroring MAX_RESOURCE_COLLABORATORS_PER_ADD
// (packages/const/src/workspace.ts:18).
const MaxResourceCollaboratorsPerAdd = 100

// IsValid reports whether t is a supported resource type.
func (t ResourceType) IsValid() bool {
	switch t {
	case ResourceAgent, ResourceAgentGroup, ResourceDocument, ResourceKnowledgeBase:
		return true
	default:
		return false
	}
}

// AccessLevel enumerates the resource access grades
// (packages/database/src/schemas/resourcePermission.ts RESOURCE_ACCESS_LEVELS).
type AccessLevel string

const (
	AccessView AccessLevel = "view"
	AccessUse  AccessLevel = "use"
	AccessEdit AccessLevel = "edit"
)

// IsValid reports whether l is one of the three known levels.
func (l AccessLevel) IsValid() bool {
	switch l {
	case AccessView, AccessUse, AccessEdit:
		return true
	default:
		return false
	}
}

// AccessLevelRank mirrors the baseline ACCESS_LEVEL_RANK map in
// apps/server/src/services/resourcePermission/index.ts (edit=2, use=1, view=0).
func AccessLevelRank(level AccessLevel) (int, bool) {
	switch level {
	case AccessView:
		return 0, true
	case AccessUse:
		return 1, true
	case AccessEdit:
		return 2, true
	default:
		return 0, false
	}
}

var accessLevelsByType = map[ResourceType][]AccessLevel{
	ResourceAgent:         {AccessView, AccessUse, AccessEdit},
	ResourceAgentGroup:    {AccessView, AccessUse, AccessEdit},
	ResourceDocument:      {AccessView, AccessEdit},
	ResourceKnowledgeBase: {AccessUse, AccessEdit},
}

// AccessLevelsFor returns the legal access levels for a resource type in the
// baseline declaration order (RESOURCE_ACCESS_LEVELS_BY_TYPE).
func AccessLevelsFor(t ResourceType) []AccessLevel {
	levels, ok := accessLevelsByType[t]
	if !ok {
		return nil
	}
	copied := make([]AccessLevel, len(levels))
	copy(copied, levels)
	return copied
}

// IsAccessLevelAllowed reports whether level is legal for the resource type
// (isResourceAccessLevelAllowed).
func IsAccessLevelAllowed(t ResourceType, level AccessLevel) bool {
	for _, allowed := range accessLevelsByType[t] {
		if allowed == level {
			return true
		}
	}
	return false
}

// DefaultAccessLevel returns the resource-specific default workspace-wide
// level (DEFAULT_RESOURCE_ACCESS_LEVELS). Every baseline type defaults to edit.
func DefaultAccessLevel(t ResourceType) (AccessLevel, bool) {
	switch t {
	case ResourceAgent, ResourceAgentGroup, ResourceDocument, ResourceKnowledgeBase:
		return AccessEdit, true
	default:
		return "", false
	}
}

// LegacyViewerAccessLevel returns what the released clients' "viewer" option
// maps onto (LEGACY_VIEWER_ACCESS_LEVELS). It deliberately differs from the
// default map.
func LegacyViewerAccessLevel(t ResourceType) (AccessLevel, bool) {
	switch t {
	case ResourceAgent, ResourceAgentGroup:
		return AccessUse, true
	case ResourceDocument:
		return AccessView, true
	case ResourceKnowledgeBase:
		return AccessUse, true
	default:
		return "", false
	}
}

// ResourceVisibility models the resource table's visibility column.
// VisibilityUnset represents SQL NULL (treated as public in team reads).
type ResourceVisibility string

const (
	VisibilityUnset   ResourceVisibility = ""
	VisibilityPublic  ResourceVisibility = "public"
	VisibilityPrivate ResourceVisibility = "private"
	VisibilityOwner   ResourceVisibility = "owner"
)

// IsValid reports whether v is one of the baseline visibility states.
func (v ResourceVisibility) IsValid() bool {
	switch v {
	case VisibilityUnset, VisibilityPublic, VisibilityPrivate, VisibilityOwner:
		return true
	default:
		return false
	}
}

// CallerAgentVisibility mirrors packages/database/src/utils/workspace.ts
// ctx.callerAgentVisibility and internal/platform/postgres/workspace.go.
type CallerAgentVisibility string

const (
	CallerAgentVisibilityDefault CallerAgentVisibility = ""
	CallerAgentVisibilityPrivate CallerAgentVisibility = "private"
	CallerAgentVisibilityPublic  CallerAgentVisibility = "public"
)

// Action enumerates the resource actions accepted by the baseline
// canPerformResourceAction evaluator.
type Action string

const (
	ActionView             Action = "view"
	ActionUse              Action = "use"
	ActionEdit             Action = "edit"
	ActionManage           Action = "manage"
	ActionDelete           Action = "delete"
	ActionTransfer         Action = "transfer"
	ActionChangeVisibility Action = "changeVisibility"
)

// IsValid reports whether a is a known baseline resource action.
func (a Action) IsValid() bool {
	switch a {
	case ActionView, ActionUse, ActionEdit, ActionManage, ActionDelete, ActionTransfer, ActionChangeVisibility:
		return true
	default:
		return false
	}
}

// isSupportedForResourceType reports whether an action is meaningful for the
// resource type. Knowledge bases have no "view" access level but the "view"
// action remains valid and maps to the edit grade (browsing); documents have no
// "use" level so the "use" action is rejected.
func (a Action) isSupportedForResourceType(t ResourceType) bool {
	switch a {
	case ActionView, ActionEdit, ActionManage, ActionDelete, ActionTransfer, ActionChangeVisibility:
		return t.IsValid()
	case ActionUse:
		return t == ResourceAgent || t == ResourceAgentGroup || t == ResourceKnowledgeBase
	default:
		return false
	}
}

// WorkspaceRole enumerates the built-in workspace RBAC role names
// (packages/const/src/rbac.ts WORKSPACE_SYSTEM_ROLES).
type WorkspaceRole string

const (
	WorkspaceRoleNone   WorkspaceRole = ""
	WorkspaceRoleOwner  WorkspaceRole = "workspace_owner"
	WorkspaceRoleAdmin  WorkspaceRole = "workspace_admin"
	WorkspaceRoleMember WorkspaceRole = "workspace_member"
	WorkspaceRoleViewer WorkspaceRole = "workspace_viewer"
)

// NormalizeWorkspaceRole translates the membership's stored role label into a
// built-in workspace role. Both the legacy labels stored in
// workspace_members.role (owner/admin/member/viewer) and the workspace_* role
// names are accepted.
//
// Owner is bound to workspaces.primary_owner_id: a legacy non-primary "owner"
// label expands as Admin everywhere, matching RbacModel.loadWorkspacePermissions
// and getActiveWorkspaceMembershipRole.
func NormalizeWorkspaceRole(rawRole string, isPrimaryOwner bool) WorkspaceRole {
	switch rawRole {
	case "owner", "workspace_owner":
		if isPrimaryOwner {
			return WorkspaceRoleOwner
		}
		return WorkspaceRoleAdmin
	case "admin", "workspace_admin":
		return WorkspaceRoleAdmin
	case "member", "workspace_member":
		return WorkspaceRoleMember
	case "viewer", "workspace_viewer":
		return WorkspaceRoleViewer
	default:
		return WorkspaceRoleNone
	}
}

// MembershipState models the active/removed/non-member state of a user in a
// workspace. workspace_members removal is a soft delete (deleted_at), so a
// removed row is not an active membership.
type MembershipState string

const (
	MembershipStateNone      MembershipState = ""
	MembershipStateNonMember MembershipState = "non_member"
	MembershipStateActive    MembershipState = "active"
	MembershipStateRemoved   MembershipState = "removed"
)

// WorkspaceMembership carries the caller's membership facts for a workspace.
type WorkspaceMembership struct {
	State          MembershipState
	RawRole        string
	IsPrimaryOwner bool
}

// IsActive reports whether the membership row exists and is not soft-deleted.
func (m WorkspaceMembership) IsActive() bool { return m.State == MembershipStateActive }

// NormalizedRole returns the built-in workspace role for this membership.
func (m WorkspaceMembership) NormalizedRole() WorkspaceRole {
	return NormalizeWorkspaceRole(m.RawRole, m.IsPrimaryOwner)
}

// Actor is the authenticated principal (or anonymous when UserID is empty)
// together with its effective workspace permission codes. Permission codes are
// expected to be resolved from active roles/permissions only; see
// ResolveWorkspacePermissionCodes.
type Actor struct {
	UserID          string
	PermissionCodes []string
}

// IsAuthenticated reports whether the actor carries a user identity.
func (a Actor) IsAuthenticated() bool { return a.UserID != "" }

// WorkspaceContext is the workspace request context.
type WorkspaceContext struct {
	// WorkspaceID is the active workspace; empty means personal space.
	WorkspaceID string
	Membership  WorkspaceMembership
	// CallerAgentVisibility narrows team visibility when the caller is a
	// workspace-public agent (LOBE-608/616).
	CallerAgentVisibility CallerAgentVisibility
}

// ResourceMeta is the permission-relevant metadata of one resource row,
// without any I/O. It mirrors the ResourceMeta shape in
// apps/server/src/services/resourcePermission/index.ts plus the agent builtin
// markers used to classify shared workspace infrastructure.
type ResourceMeta struct {
	Type        ResourceType
	ID          string
	OwnerID     string
	WorkspaceID string
	Visibility  ResourceVisibility
	// Deleted is the recycle-bin state (is_deleted IS TRUE / deleted_at set).
	Deleted bool
	// Slug and Virtual are agents.slug / agents.virtual and only carry
	// authorization meaning for agent resources.
	Slug    string
	Virtual bool
}

// IsPersonal reports whether the resource belongs to a personal (workspace-less)
// space.
func (r ResourceMeta) IsPersonal() bool { return r.WorkspaceID == "" }

// collaborativeBuiltinAgentSlugs mirrors
// packages/builtin-agents/src/collaborative.ts COLLABORATIVE_BUILTIN_AGENT_SLUGS.
var collaborativeBuiltinAgentSlugs = map[string]struct{}{
	"agent-builder":       {},
	"group-agent-builder": {},
	"inbox":               {},
	"page-agent":          {},
}

// IsCollaborativeBuiltinAgent mirrors isCollaborativeBuiltinAgentRow: a
// workspace agent that is virtually provisioned and carries one of the shared
// builtin slugs. Internal automation builtins are deliberately excluded.
func (r ResourceMeta) IsCollaborativeBuiltinAgent() bool {
	if r.Type != ResourceAgent || r.WorkspaceID == "" || !r.Virtual {
		return false
	}
	_, ok := collaborativeBuiltinAgentSlugs[r.Slug]
	return ok
}

// ShareVisibility models the share-table visibility semantics (distinct from
// the resource's own visibility column).
type ShareVisibility string

const (
	ShareVisibilityPrivate ShareVisibility = "private"
	ShareVisibilityLink    ShareVisibility = "link"
	ShareVisibilityCard    ShareVisibility = "card"
)

// SharePermission models document_shares.permission.
type SharePermission string

const (
	SharePermissionRead    SharePermission = "read"
	SharePermissionComment SharePermission = "comment"
	SharePermissionEdit    SharePermission = "edit"
)

// PublicShareState describes a presented public share token/link and the
// state of its backing share row. It is the pure snapshot of agent_shares /
// document_shares + agent_share_grants relevant to one evaluation.
type PublicShareState struct {
	// Presented is true when the request carries a share link/token/slug.
	Presented bool
	// Found is true when the token resolves to a share row for this resource.
	Found bool
	// TokenMatches binds the resolved share row to the requested resource.
	TokenMatches bool
	Expired      bool
	Revoked      bool
	Visibility   ShareVisibility
	// Permission is document_shares.permission; agent shares leave it empty.
	Permission SharePermission
	// CardGrantActive is true for a signed-in visitor with an active
	// (unrevoked) agent_share_grants row on a card share.
	CardGrantActive bool
}

// PermissionRequest is the complete pure input of one permission evaluation.
//
// A request either names an Action or a RequestedAccessLevel (not both). The
// access-level form is validated against the resource type's legal levels and
// mapped to the equivalent view/use/edit action.
type PermissionRequest struct {
	Actor     Actor
	Workspace WorkspaceContext
	Resource  ResourceMeta
	Action    Action
	Share     *PublicShareState
	// GeneralAccess is the explicit workspace-wide access row (userId IS NULL);
	// nil means no row, so the resource default applies.
	GeneralAccess *AccessLevel
	// CollaboratorGrant is the explicit per-member grant row for the actor;
	// nil means no grant. Grants only raise access.
	CollaboratorGrant *AccessLevel
	// RequestedAccessLevel is an alternative to Action for direct
	// access-level requests.
	RequestedAccessLevel AccessLevel
}

// ReasonCode is a stable, machine-readable explanation of a decision.
type ReasonCode string

const (
	// Allow reasons.
	ReasonAllowOwner                 ReasonCode = "allow_owner"
	ReasonAllowPersonalOwner         ReasonCode = "allow_personal_owner"
	ReasonAllowWorkspaceAllScope     ReasonCode = "allow_workspace_all_scope"
	ReasonAllowPrimaryOwnerTransfer  ReasonCode = "allow_primary_owner_transfer"
	ReasonAllowBuiltinImplicit       ReasonCode = "allow_builtin_implicit_default"
	ReasonAllowGeneralAccessExplicit ReasonCode = "allow_general_access_explicit"
	ReasonAllowGeneralAccessDefault  ReasonCode = "allow_general_access_default"
	ReasonAllowCollaboratorGrant     ReasonCode = "allow_collaborator_grant"
	ReasonAllowShareLink             ReasonCode = "allow_share_link"
	ReasonAllowShareCard             ReasonCode = "allow_share_card"
	ReasonAllowShareOwner            ReasonCode = "allow_share_owner"

	// Deny reasons: validation and lifecycle.
	ReasonDenyInvalidRequest          ReasonCode = "deny_invalid_request"
	ReasonDenyUnsupportedResourceType ReasonCode = "deny_unsupported_resource_type"
	ReasonDenyUnsupportedAction       ReasonCode = "deny_unsupported_action"
	ReasonDenyInvalidAccessLevel      ReasonCode = "deny_invalid_access_level"
	ReasonDenyResourceDeleted         ReasonCode = "deny_resource_deleted"
	ReasonDenyVisibilityInvalid       ReasonCode = "deny_visibility_invalid"

	// Deny reasons: tenancy and visibility.
	ReasonDenyWorkspaceMismatch           ReasonCode = "deny_workspace_mismatch"
	ReasonDenyNotAuthenticated            ReasonCode = "deny_not_authenticated"
	ReasonDenyNotWorkspaceMember          ReasonCode = "deny_not_workspace_member"
	ReasonDenyWorkspaceMemberRemoved      ReasonCode = "deny_workspace_member_removed"
	ReasonDenyCallerAgentPublicVisibility ReasonCode = "deny_caller_agent_public_visibility"
	ReasonDenyVisibilityRestricted        ReasonCode = "deny_visibility_restricted"
	ReasonDenyPersonalScopeDenied         ReasonCode = "deny_personal_scope_denied"

	// Deny reasons: RBAC and action-specific gates.
	ReasonDenyMissingRBACCcapability      ReasonCode = "deny_missing_rbac_capability"
	ReasonDenyChangeVisibilityCreatorOnly ReasonCode = "deny_change_visibility_creator_only"
	ReasonDenyTransferForbidden           ReasonCode = "deny_transfer_forbidden"
	ReasonDenyManageRequiresAllScope      ReasonCode = "deny_manage_requires_all_scope"
	ReasonDenyDeleteRequiresAllScope      ReasonCode = "deny_delete_requires_all_scope"

	// Deny reasons: general access, defaults and explicit grants.
	ReasonDenyGeneralAccessInvalid     ReasonCode = "deny_general_access_invalid"
	ReasonDenyCollaboratorGrantInvalid ReasonCode = "deny_collaborator_grant_invalid"
	ReasonDenyInsufficientAccessLevel  ReasonCode = "deny_insufficient_access_level"

	// Deny reasons: public share tokens.
	ReasonDenyShareNotSupported      ReasonCode = "deny_share_not_supported"
	ReasonDenyShareTokenInvalid      ReasonCode = "deny_share_token_invalid"
	ReasonDenyShareExpired           ReasonCode = "deny_share_expired"
	ReasonDenyShareRevoked           ReasonCode = "deny_share_revoked"
	ReasonDenyShareVisibilityInvalid ReasonCode = "deny_share_visibility_invalid"
	ReasonDenySharePrivate           ReasonCode = "deny_share_private"
	ReasonDenyShareCardGrantRequired ReasonCode = "deny_share_card_grant_required"
	ReasonDenyShareAnonymousAuth     ReasonCode = "deny_share_anonymous_requires_auth"
	ReasonDenyShareScopeLimited      ReasonCode = "deny_share_scope_limited"
	ReasonDenySharePermissionInvalid ReasonCode = "deny_share_permission_invalid"
)

// PermissionDecision is the evaluator output: an allow/deny verdict plus a
// stable reason code and, for level-gated actions, the required and effective
// access levels.
type PermissionDecision struct {
	Allowed              bool
	Reason               ReasonCode
	RequiredAccessLevel  AccessLevel
	EffectiveAccessLevel AccessLevel
}
