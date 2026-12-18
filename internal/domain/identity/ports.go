// Package identity is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package identity

import "github.com/hardy-one/lobehub-native/internal/domain/identity/core"

// PermissionEvaluator is the unified resource permission port re-exported at
// the identity bounded-context boundary. Callers outside the identity context
// import only this package.
type PermissionEvaluator = core.PermissionEvaluator

// Permission request/response and domain types re-exported from the pure core.
type (
	ResourceType          = core.ResourceType
	AccessLevel           = core.AccessLevel
	ResourceVisibility    = core.ResourceVisibility
	CallerAgentVisibility = core.CallerAgentVisibility
	Action                = core.Action
	WorkspaceRole         = core.WorkspaceRole
	MembershipState       = core.MembershipState
	WorkspaceMembership   = core.WorkspaceMembership
	Actor                 = core.Actor
	WorkspaceContext      = core.WorkspaceContext
	ResourceMeta          = core.ResourceMeta
	ShareVisibility       = core.ShareVisibility
	SharePermission       = core.SharePermission
	PublicShareState      = core.PublicShareState
	PermissionRequest     = core.PermissionRequest
	PermissionDecision    = core.PermissionDecision
	ReasonCode            = core.ReasonCode
	PermissionGrant       = core.PermissionGrant
	ResourceActionCodes   = core.ResourceActionCodes
	Evaluator             = core.Evaluator
)

// NewPermissionEvaluator returns the default pure PermissionEvaluator.
func NewPermissionEvaluator() PermissionEvaluator {
	return core.NewEvaluator()
}

// EvaluatePermission evaluates one request with the default pure evaluator.
func EvaluatePermission(req PermissionRequest) PermissionDecision {
	return core.EvaluatePermission(req)
}

// Key resource/action/visibility/role constants re-exported for cross-domain
// callers that only import the identity ports package.
const (
	ResourceAgent         = core.ResourceAgent
	ResourceAgentGroup    = core.ResourceAgentGroup
	ResourceDocument      = core.ResourceDocument
	ResourceKnowledgeBase = core.ResourceKnowledgeBase

	MaxResourceCollaboratorsPerAdd = core.MaxResourceCollaboratorsPerAdd

	AccessView = core.AccessView
	AccessUse  = core.AccessUse
	AccessEdit = core.AccessEdit

	VisibilityUnset   = core.VisibilityUnset
	VisibilityPublic  = core.VisibilityPublic
	VisibilityPrivate = core.VisibilityPrivate
	VisibilityOwner   = core.VisibilityOwner

	CallerAgentVisibilityDefault = core.CallerAgentVisibilityDefault
	CallerAgentVisibilityPrivate = core.CallerAgentVisibilityPrivate
	CallerAgentVisibilityPublic  = core.CallerAgentVisibilityPublic

	ActionView             = core.ActionView
	ActionUse              = core.ActionUse
	ActionEdit             = core.ActionEdit
	ActionManage           = core.ActionManage
	ActionDelete           = core.ActionDelete
	ActionTransfer         = core.ActionTransfer
	ActionChangeVisibility = core.ActionChangeVisibility

	WorkspaceRoleOwner  = core.WorkspaceRoleOwner
	WorkspaceRoleAdmin  = core.WorkspaceRoleAdmin
	WorkspaceRoleMember = core.WorkspaceRoleMember
	WorkspaceRoleViewer = core.WorkspaceRoleViewer

	MembershipStateNone      = core.MembershipStateNone
	MembershipStateNonMember = core.MembershipStateNonMember
	MembershipStateActive    = core.MembershipStateActive
	MembershipStateRemoved   = core.MembershipStateRemoved

	ShareVisibilityPrivate = core.ShareVisibilityPrivate
	ShareVisibilityLink    = core.ShareVisibilityLink
	ShareVisibilityCard    = core.ShareVisibilityCard

	SharePermissionRead    = core.SharePermissionRead
	SharePermissionComment = core.SharePermissionComment
	SharePermissionEdit    = core.SharePermissionEdit
)

// Re-exported decision reason codes.
const (
	ReasonAllowOwner                 = core.ReasonAllowOwner
	ReasonAllowPersonalOwner         = core.ReasonAllowPersonalOwner
	ReasonAllowWorkspaceAllScope     = core.ReasonAllowWorkspaceAllScope
	ReasonAllowPrimaryOwnerTransfer  = core.ReasonAllowPrimaryOwnerTransfer
	ReasonAllowBuiltinImplicit       = core.ReasonAllowBuiltinImplicit
	ReasonAllowGeneralAccessExplicit = core.ReasonAllowGeneralAccessExplicit
	ReasonAllowGeneralAccessDefault  = core.ReasonAllowGeneralAccessDefault
	ReasonAllowCollaboratorGrant     = core.ReasonAllowCollaboratorGrant
	ReasonAllowShareLink             = core.ReasonAllowShareLink
	ReasonAllowShareCard             = core.ReasonAllowShareCard
	ReasonAllowShareOwner            = core.ReasonAllowShareOwner

	ReasonDenyInvalidRequest              = core.ReasonDenyInvalidRequest
	ReasonDenyUnsupportedResourceType     = core.ReasonDenyUnsupportedResourceType
	ReasonDenyUnsupportedAction           = core.ReasonDenyUnsupportedAction
	ReasonDenyInvalidAccessLevel          = core.ReasonDenyInvalidAccessLevel
	ReasonDenyResourceDeleted             = core.ReasonDenyResourceDeleted
	ReasonDenyVisibilityInvalid           = core.ReasonDenyVisibilityInvalid
	ReasonDenyWorkspaceMismatch           = core.ReasonDenyWorkspaceMismatch
	ReasonDenyNotAuthenticated            = core.ReasonDenyNotAuthenticated
	ReasonDenyNotWorkspaceMember          = core.ReasonDenyNotWorkspaceMember
	ReasonDenyWorkspaceMemberRemoved      = core.ReasonDenyWorkspaceMemberRemoved
	ReasonDenyCallerAgentPublicVisibility = core.ReasonDenyCallerAgentPublicVisibility
	ReasonDenyVisibilityRestricted        = core.ReasonDenyVisibilityRestricted
	ReasonDenyPersonalScopeDenied         = core.ReasonDenyPersonalScopeDenied
	ReasonDenyMissingRBACCcapability      = core.ReasonDenyMissingRBACCcapability
	ReasonDenyChangeVisibilityCreatorOnly = core.ReasonDenyChangeVisibilityCreatorOnly
	ReasonDenyTransferForbidden           = core.ReasonDenyTransferForbidden
	ReasonDenyManageRequiresAllScope      = core.ReasonDenyManageRequiresAllScope
	ReasonDenyDeleteRequiresAllScope      = core.ReasonDenyDeleteRequiresAllScope
	ReasonDenyGeneralAccessInvalid        = core.ReasonDenyGeneralAccessInvalid
	ReasonDenyCollaboratorGrantInvalid    = core.ReasonDenyCollaboratorGrantInvalid
	ReasonDenyInsufficientAccessLevel     = core.ReasonDenyInsufficientAccessLevel
	ReasonDenyShareNotSupported           = core.ReasonDenyShareNotSupported
	ReasonDenyShareTokenInvalid           = core.ReasonDenyShareTokenInvalid
	ReasonDenyShareExpired                = core.ReasonDenyShareExpired
	ReasonDenyShareRevoked                = core.ReasonDenyShareRevoked
	ReasonDenyShareVisibilityInvalid      = core.ReasonDenyShareVisibilityInvalid
	ReasonDenySharePrivate                = core.ReasonDenySharePrivate
	ReasonDenyShareCardGrantRequired      = core.ReasonDenyShareCardGrantRequired
	ReasonDenyShareAnonymousAuth          = core.ReasonDenyShareAnonymousAuth
	ReasonDenyShareScopeLimited           = core.ReasonDenyShareScopeLimited
	ReasonDenySharePermissionInvalid      = core.ReasonDenySharePermissionInvalid
)

// Re-exported RBAC helpers.
var (
	AccessLevelsFor                 = core.AccessLevelsFor
	IsAccessLevelAllowed            = core.IsAccessLevelAllowed
	DefaultAccessLevel              = core.DefaultAccessLevel
	LegacyViewerAccessLevel         = core.LegacyViewerAccessLevel
	AccessLevelRank                 = core.AccessLevelRank
	NormalizeWorkspaceRole          = core.NormalizeWorkspaceRole
	ResourceActionCodesFor          = core.ResourceActionCodesFor
	RBACActionFor                   = core.RBACActionFor
	ScopedPermissionCode            = core.ScopedPermissionCode
	WorkspaceRolePermissionCodes    = core.WorkspaceRolePermissionCodes
	ResolveWorkspacePermissionCodes = core.ResolveWorkspacePermissionCodes
)
