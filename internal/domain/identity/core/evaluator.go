package core

// Evaluator is the pure, stateless implementation of PermissionEvaluator.
// It holds no connections, caches or clocks: every fact comes from the request.
type Evaluator struct{}

// NewEvaluator constructs the default pure permission evaluator.
func NewEvaluator() *Evaluator {
	return &Evaluator{}
}

// EvaluatePermission is a package-level convenience wrapper around the default
// evaluator.
func EvaluatePermission(req PermissionRequest) PermissionDecision {
	return NewEvaluator().Evaluate(req)
}

// Evaluate resolves one resource-permission request into an allow/deny verdict
// with a reason code. See README.md for the rule table and precedence.
func (e *Evaluator) Evaluate(req PermissionRequest) PermissionDecision {
	resource := req.Resource

	if !resource.Type.IsValid() {
		return denyDecision(ReasonDenyUnsupportedResourceType, "", "")
	}

	action, reason, ok := normalizeAction(req)
	if !ok {
		return denyDecision(reason, "", "")
	}
	if !action.isSupportedForResourceType(resource.Type) {
		return denyDecision(ReasonDenyUnsupportedAction, "", "")
	}
	if !resource.Visibility.IsValid() {
		return denyDecision(ReasonDenyVisibilityInvalid, "", "")
	}
	if resource.Deleted {
		return denyDecision(ReasonDenyResourceDeleted, "", "")
	}

	if req.Share != nil && req.Share.Presented {
		return evaluateShare(req, action)
	}

	if resource.IsPersonal() {
		if req.Actor.IsAuthenticated() && req.Actor.UserID == resource.OwnerID {
			return allowDecision(
				ReasonAllowPersonalOwner,
				requiredLevelOrEmpty(resource.Type, action),
				"",
			)
		}
		return denyDecision(ReasonDenyPersonalScopeDenied, "", "")
	}

	if req.Workspace.WorkspaceID != resource.WorkspaceID {
		return denyDecision(ReasonDenyWorkspaceMismatch, "", "")
	}
	if !req.Actor.IsAuthenticated() {
		return denyDecision(ReasonDenyNotAuthenticated, "", "")
	}
	switch req.Workspace.Membership.State {
	case MembershipStateActive:
	case MembershipStateRemoved:
		return denyDecision(ReasonDenyWorkspaceMemberRemoved, "", "")
	default:
		return denyDecision(ReasonDenyNotWorkspaceMember, "", "")
	}

	// LOBE-608/616 public-agent tightening: a workspace-public calling agent
	// only sees NULL/public rows, never the creator's private/owner rows.
	if req.Workspace.CallerAgentVisibility == CallerAgentVisibilityPublic {
		if resource.Visibility != VisibilityUnset && resource.Visibility != VisibilityPublic {
			return denyDecision(ReasonDenyCallerAgentPublicVisibility, "", "")
		}
	}

	isPrivateOrOwner := resource.Visibility == VisibilityPrivate || resource.Visibility == VisibilityOwner
	isCreator := resource.OwnerID == req.Actor.UserID
	if isPrivateOrOwner && !isCreator {
		return denyDecision(ReasonDenyVisibilityRestricted, "", "")
	}

	baseCode, ok := RBACActionFor(resource.Type, action)
	if !ok {
		return denyDecision(ReasonDenyUnsupportedAction, "", "")
	}
	codes := codeSet(req.Actor.PermissionCodes)
	hasAll := codes[ScopedPermissionCode(baseCode, "all")]
	hasOwner := codes[ScopedPermissionCode(baseCode, "owner")]
	if !hasAll && !hasOwner {
		return denyDecision(ReasonDenyMissingRBACCcapability, "", "")
	}

	required := requiredLevelOrEmpty(resource.Type, action)

	switch action {
	case ActionChangeVisibility:
		if isCreator {
			return allowDecision(ReasonAllowOwner, "", "")
		}
		return denyDecision(ReasonDenyChangeVisibilityCreatorOnly, "", "")
	case ActionTransfer:
		if isCreator {
			return allowDecision(ReasonAllowOwner, "", "")
		}
		if req.Workspace.Membership.IsPrimaryOwner {
			return allowDecision(ReasonAllowPrimaryOwnerTransfer, "", "")
		}
		return denyDecision(ReasonDenyTransferForbidden, "", "")
	case ActionManage:
		if isCreator {
			return allowDecision(ReasonAllowOwner, "", "")
		}
		if !isPrivateOrOwner && hasAll {
			return allowDecision(ReasonAllowWorkspaceAllScope, "", "")
		}
		return denyDecision(ReasonDenyManageRequiresAllScope, "", "")
	case ActionDelete:
		if isCreator {
			return allowDecision(ReasonAllowOwner, "", "")
		}
		if !isPrivateOrOwner && hasAll {
			return allowDecision(ReasonAllowWorkspaceAllScope, "", "")
		}
		return denyDecision(ReasonDenyDeleteRequiresAllScope, "", "")
	}

	// view / use / edit level-gated actions.
	if isCreator {
		return allowDecision(ReasonAllowOwner, required, "")
	}

	// Collaborative builtin workspace agents act as shared infrastructure:
	// capable members may view/use/configure them when no explicit General
	// Access row exists. manage/delete/transfer/changeVisibility were handled
	// above and never take this bypass.
	bypassesImplicitDefault := resource.IsCollaborativeBuiltinAgent() &&
		!isPrivateOrOwner &&
		req.GeneralAccess == nil
	if bypassesImplicitDefault {
		return allowDecision(ReasonAllowBuiltinImplicit, required, "")
	}

	// Resource admins holding UPDATE:all bypass General access for view/use/edit
	// (but never the RBAC capability check above, nor private resources).
	resourceCodes := resourceActionCodes[resource.Type]
	if codes[ScopedPermissionCode(resourceCodes.Update, "all")] {
		return allowDecision(ReasonAllowWorkspaceAllScope, required, "")
	}

	// Effective workspace-wide level: explicit workspace row (userId IS NULL)
	// wins over the resource-type default.
	workspaceLevel, levelReason, invalid := effectiveWorkspaceLevel(resource.Type, req.GeneralAccess)
	if invalid {
		return denyDecision(ReasonDenyGeneralAccessInvalid, required, "")
	}

	requiredRank, _ := AccessLevelRank(required)
	workspaceRank, _ := AccessLevelRank(workspaceLevel)
	if workspaceRank >= requiredRank {
		return allowDecision(levelReason, required, workspaceLevel)
	}

	// Explicit per-member collaborator grant raises access above the workspace
	// level; it never demotes, pierces visibility, or bypasses RBAC.
	if req.CollaboratorGrant != nil {
		grant := *req.CollaboratorGrant
		if !IsAccessLevelAllowed(resource.Type, grant) {
			return denyDecision(ReasonDenyCollaboratorGrantInvalid, required, workspaceLevel)
		}
		grantRank, _ := AccessLevelRank(grant)
		if grantRank >= requiredRank {
			return allowDecision(
				ReasonAllowCollaboratorGrant,
				required,
				higherAccessLevel(workspaceLevel, grant),
			)
		}
	}

	return denyDecision(ReasonDenyInsufficientAccessLevel, required, workspaceLevel)
}

// normalizeAction resolves Action vs RequestedAccessLevel into one Action.
// normalizeAction resolves Action vs RequestedAccessLevel into one Action.
func normalizeAction(req PermissionRequest) (Action, ReasonCode, bool) {
	if req.Action != "" && req.RequestedAccessLevel != "" {
		return "", ReasonDenyInvalidRequest, false
	}
	if req.Action == "" {
		if req.RequestedAccessLevel == "" {
			return "", ReasonDenyInvalidRequest, false
		}
		if !IsAccessLevelAllowed(req.Resource.Type, req.RequestedAccessLevel) {
			return "", ReasonDenyInvalidAccessLevel, false
		}
		return Action(req.RequestedAccessLevel), "", true
	}
	if !req.Action.IsValid() {
		return "", ReasonDenyInvalidRequest, false
	}
	return req.Action, "", true
}

func requiredAccessLevelFor(resourceType ResourceType, action Action) (AccessLevel, bool) {
	switch action {
	case ActionEdit:
		return AccessEdit, true
	case ActionUse:
		return AccessUse, true
	case ActionView:
		if resourceType == ResourceKnowledgeBase {
			return AccessEdit, true
		}
		return AccessView, true
	default:
		return "", false
	}
}

func requiredLevelOrEmpty(resourceType ResourceType, action Action) AccessLevel {
	level, _ := requiredAccessLevelFor(resourceType, action)
	return level
}

func effectiveWorkspaceLevel(resourceType ResourceType, explicit *AccessLevel) (AccessLevel, ReasonCode, bool) {
	if explicit != nil {
		if !IsAccessLevelAllowed(resourceType, *explicit) {
			return "", "", true
		}
		return *explicit, ReasonAllowGeneralAccessExplicit, false
	}
	level, _ := DefaultAccessLevel(resourceType)
	return level, ReasonAllowGeneralAccessDefault, false
}

func higherAccessLevel(a, b AccessLevel) AccessLevel {
	ar, _ := AccessLevelRank(a)
	br, _ := AccessLevelRank(b)
	if br >= ar {
		return b
	}
	return a
}

func codeSet(codes []string) map[string]bool {
	set := make(map[string]bool, len(codes))
	for _, code := range codes {
		set[code] = true
	}
	return set
}

func allowDecision(reason ReasonCode, required, effective AccessLevel) PermissionDecision {
	return PermissionDecision{
		Allowed:              true,
		Reason:               reason,
		RequiredAccessLevel:  required,
		EffectiveAccessLevel: effective,
	}
}

func denyDecision(reason ReasonCode, required, effective AccessLevel) PermissionDecision {
	return PermissionDecision{
		Allowed:              false,
		Reason:               reason,
		RequiredAccessLevel:  required,
		EffectiveAccessLevel: effective,
	}
}

// evaluateShare handles requests that present a public share link/token. Share
// tokens are a separate share access surface (matching the baseline
// share routers) and are never combined with workspace role/general access.
func evaluateShare(req PermissionRequest, action Action) PermissionDecision {
	resource := req.Resource
	switch resource.Type {
	case ResourceAgent, ResourceDocument:
	default:
		return denyDecision(ReasonDenyShareNotSupported, "", "")
	}

	share := req.Share
	if share == nil || !share.Found || !share.TokenMatches {
		return denyDecision(ReasonDenyShareTokenInvalid, "", "")
	}
	if share.Expired {
		return denyDecision(ReasonDenyShareExpired, "", "")
	}
	if share.Revoked {
		return denyDecision(ReasonDenyShareRevoked, "", "")
	}
	switch share.Visibility {
	case ShareVisibilityPrivate, ShareVisibilityLink, ShareVisibilityCard:
	default:
		return denyDecision(ReasonDenyShareVisibilityInvalid, "", "")
	}

	required := requiredLevelOrEmpty(resource.Type, action)
	isOwner := req.Actor.IsAuthenticated() && resource.OwnerID == req.Actor.UserID
	if isOwner {
		// The share owner can open their own share row, including a paused
		// (private) one; baseline assertShareAccess/findByDocumentIdWithAccessCheck
		// check isOwner before share visibility.
		return allowDecision(ReasonAllowShareOwner, required, "")
	}
	if share.Visibility == ShareVisibilityPrivate {
		return denyDecision(ReasonDenySharePrivate, required, "")
	}

	if action == ActionManage || action == ActionDelete ||
		action == ActionTransfer || action == ActionChangeVisibility {
		return denyDecision(ReasonDenyShareScopeLimited, required, "")
	}

	switch resource.Type {
	case ResourceAgent:
		switch share.Visibility {
		case ShareVisibilityLink:
			switch action {
			case ActionView:
				return allowDecision(ReasonAllowShareLink, AccessView, AccessView)
			case ActionUse:
				if !req.Actor.IsAuthenticated() {
					return denyDecision(ReasonDenyShareAnonymousAuth, AccessUse, "")
				}
				return allowDecision(ReasonAllowShareLink, AccessUse, AccessUse)
			default:
				return denyDecision(ReasonDenyShareScopeLimited, required, "")
			}
		case ShareVisibilityCard:
			if !req.Actor.IsAuthenticated() {
				return denyDecision(ReasonDenyShareAnonymousAuth, required, "")
			}
			if !share.CardGrantActive {
				return denyDecision(ReasonDenyShareCardGrantRequired, required, "")
			}
			switch action {
			case ActionView:
				return allowDecision(ReasonAllowShareCard, AccessView, AccessView)
			case ActionUse:
				return allowDecision(ReasonAllowShareCard, AccessUse, AccessUse)
			default:
				return denyDecision(ReasonDenyShareScopeLimited, required, "")
			}
		}
	case ResourceDocument:
		if share.Visibility == ShareVisibilityCard {
			return denyDecision(ReasonDenyShareVisibilityInvalid, required, "")
		}
		granted, ok := documentShareAccessLevel(share.Permission)
		if !ok {
			return denyDecision(ReasonDenySharePermissionInvalid, required, "")
		}
		requiredRank, _ := AccessLevelRank(required)
		grantedRank, _ := AccessLevelRank(granted)
		if grantedRank >= requiredRank {
			return allowDecision(ReasonAllowShareLink, required, granted)
		}
		return denyDecision(ReasonDenyShareScopeLimited, required, granted)
	}

	return denyDecision(ReasonDenyShareScopeLimited, required, "")
}

func documentShareAccessLevel(permission SharePermission) (AccessLevel, bool) {
	switch permission {
	case "", SharePermissionRead:
		// document_shares.permission defaults to 'read'.
		return AccessView, true
	case SharePermissionComment:
		// Comments are not a distinct action in this core; comment access is
		// read-level here and never grants edit.
		return AccessView, true
	case SharePermissionEdit:
		return AccessEdit, true
	default:
		return "", false
	}
}
