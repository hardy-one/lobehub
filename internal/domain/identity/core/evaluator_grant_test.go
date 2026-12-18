package core

import "testing"

func TestEvaluateGeneralAccessAndCollaboratorPriority(t *testing.T) {
	ev := NewEvaluator()

	cases := []struct {
		name       string
		resType    ResourceType
		userID     string
		role       string
		action     Action
		general    *AccessLevel
		collab     *AccessLevel
		wantAllow  bool
		wantReason ReasonCode
		wantReq    AccessLevel
		wantEff    AccessLevel
	}{
		{
			name:    "explicit general access edit allows member edit",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionEdit,
			general:   levelPtr(AccessEdit),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name:    "explicit general access view allows view",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionView,
			general:   levelPtr(AccessView),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name:    "explicit general access view blocks use",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionUse,
			general:   levelPtr(AccessView),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessUse, wantEff: AccessView,
		},
		{
			name:    "collaborator grant raises above explicit general access",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionUse,
			general: levelPtr(AccessView), collab: levelPtr(AccessUse),
			wantAllow: true, wantReason: ReasonAllowCollaboratorGrant, wantReq: AccessUse, wantEff: AccessUse,
		},
		{
			name:    "collaborator grant below explicit general access is inert",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionUse,
			general: levelPtr(AccessUse), collab: levelPtr(AccessView),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessUse, wantEff: AccessUse,
		},
		{
			name:    "default edit allows edit when collaborator is lower",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionEdit,
			collab:    levelPtr(AccessView),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name:    "explicit use plus collaborator edit raises to edit",
			resType: ResourceAgent, userID: "member-1", role: "member", action: ActionEdit,
			general: levelPtr(AccessUse), collab: levelPtr(AccessEdit),
			wantAllow: true, wantReason: ReasonAllowCollaboratorGrant, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name:    "invalid general access level fails closed",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionView,
			general:   levelPtr(AccessView),
			wantAllow: false, wantReason: ReasonDenyGeneralAccessInvalid, wantReq: AccessEdit,
		},
		{
			name:    "invalid collaborator grant level rejected",
			resType: ResourceDocument, userID: "member-1", role: "member", action: ActionEdit,
			general: levelPtr(AccessView), collab: levelPtr(AccessUse),
			wantAllow: false, wantReason: ReasonDenyCollaboratorGrantInvalid, wantReq: AccessEdit, wantEff: AccessView,
		},
		{
			name:    "invalid collaborator grant ignored when general access passes",
			resType: ResourceDocument, userID: "member-1", role: "member", action: ActionView,
			general: levelPtr(AccessEdit), collab: levelPtr(AccessUse),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name:    "knowledge base explicit use allows use action",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionUse,
			general:   levelPtr(AccessUse),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessUse, wantEff: AccessUse,
		},
		{
			name:    "knowledge base explicit use blocks edit action",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionEdit,
			general:   levelPtr(AccessUse),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessEdit, wantEff: AccessUse,
		},
		{
			name:    "knowledge base explicit use blocks view browse",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionView,
			general:   levelPtr(AccessUse),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessEdit, wantEff: AccessUse,
		},
		{
			name:    "knowledge base use plus collaborator edit opens browse",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionView,
			general: levelPtr(AccessUse), collab: levelPtr(AccessEdit),
			wantAllow: true, wantReason: ReasonAllowCollaboratorGrant, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name:    "knowledge base use plus collaborator use still cannot browse",
			resType: ResourceKnowledgeBase, userID: "member-1", role: "member", action: ActionView,
			general: levelPtr(AccessUse), collab: levelPtr(AccessUse),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessEdit, wantEff: AccessUse,
		},
		{
			name:    "document explicit view blocks edit",
			resType: ResourceDocument, userID: "member-1", role: "member", action: ActionEdit,
			general:   levelPtr(AccessView),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessEdit, wantEff: AccessView,
		},
		{
			name:    "document explicit view plus collaborator edit allowed",
			resType: ResourceDocument, userID: "member-1", role: "member", action: ActionEdit,
			general: levelPtr(AccessView), collab: levelPtr(AccessEdit),
			wantAllow: true, wantReason: ReasonAllowCollaboratorGrant, wantReq: AccessEdit, wantEff: AccessEdit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := activeRequest(tc.userID, tc.role, false, teamResource(tc.resType, "creator"), tc.action)
			req.GeneralAccess = tc.general
			req.CollaboratorGrant = tc.collab
			got := ev.Evaluate(req)
			assertDecision(t, got, tc.wantAllow, tc.wantReason, tc.wantReq, tc.wantEff)
		})
	}
}

func TestEvaluateCollaboratorGrantBoundaries(t *testing.T) {
	ev := NewEvaluator()

	t.Run("grant never pierces private resource", func(t *testing.T) {
		resource := teamResource(ResourceDocument, "creator")
		resource.Visibility = VisibilityPrivate
		req := activeRequest("member-1", "member", false, resource, ActionEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyVisibilityRestricted, "", "")
	})

	t.Run("grant never pierces owner-only visibility", func(t *testing.T) {
		resource := teamResource(ResourceAgent, "creator")
		resource.Visibility = VisibilityOwner
		req := activeRequest("member-1", "member", false, resource, ActionView)
		req.GeneralAccess = levelPtr(AccessEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyVisibilityRestricted, "", "")
	})

	t.Run("grant never bypasses workspace membership", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Workspace.Membership.State = MembershipStateNonMember
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyNotWorkspaceMember, "", "")
	})

	t.Run("removed member stale grants and codes ignored", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Workspace.Membership.State = MembershipStateRemoved
		req.GeneralAccess = levelPtr(AccessEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyWorkspaceMemberRemoved, "", "")
	})

	t.Run("grant never bypasses RBAC capability ceiling", func(t *testing.T) {
		req := activeRequest("viewer-1", "viewer", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.GeneralAccess = levelPtr(AccessEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyMissingRBACCcapability, "", "")
	})

	t.Run("creator bypasses explicit general access", func(t *testing.T) {
		req := activeRequest("creator", "member", false, teamResource(ResourceKnowledgeBase, "creator"), ActionView)
		req.GeneralAccess = levelPtr(AccessUse)
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowOwner, AccessEdit, "")
	})

	t.Run("edit level does not grant manage", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionManage)
		req.GeneralAccess = levelPtr(AccessEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyManageRequiresAllScope, "", "")
	})

	t.Run("edit level does not grant delete", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceDocument, "creator"), ActionDelete)
		req.GeneralAccess = levelPtr(AccessEdit)
		req.CollaboratorGrant = levelPtr(AccessEdit)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyDeleteRequiresAllScope, "", "")
	})

	t.Run("creator retains manage despite explicit lower general access", func(t *testing.T) {
		req := activeRequest("creator", "member", false, teamResource(ResourceAgent, "creator"), ActionManage)
		req.GeneralAccess = levelPtr(AccessView)
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowOwner, "", "")
	})

	t.Run("workspace all scope grants manage only on public resources", func(t *testing.T) {
		req := activeRequest("admin-1", "admin", false, teamResource(ResourceAgent, "creator"), ActionManage)
		req.GeneralAccess = levelPtr(AccessView)
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowWorkspaceAllScope, "", "")
	})
}
