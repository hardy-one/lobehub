package core

import "testing"

func TestEvaluateActionMatrix(t *testing.T) {
	ev := NewEvaluator()
	ws := "ws-1"
	creator := "creator"
	memberID := "member-1"
	adminID := "admin-1"
	ownerID := "owner-1"
	viewerID := "viewer-1"

	cases := []struct {
		name       string
		userID     string
		rawRole    string
		primary    bool
		owner      string
		resType    ResourceType
		action     Action
		wantAllow  bool
		wantReason ReasonCode
		wantReq    AccessLevel
		wantEff    AccessLevel
	}{
		// Agent / AgentGroup read/use/edit levels and default General access.
		{
			name: "agent view member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "agent use member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionUse,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessUse, wantEff: AccessEdit,
		},
		{
			name: "agent edit member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "agent edit viewer lacks update capability", userID: viewerID, rawRole: "viewer",
			owner: creator, resType: ResourceAgent, action: ActionEdit,
			wantAllow: false, wantReason: ReasonDenyMissingRBACCcapability,
		},
		{
			name: "agent view viewer has read capability", userID: viewerID, rawRole: "viewer",
			owner: creator, resType: ResourceAgent, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "agent edit creator member", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowOwner, wantReq: AccessEdit,
		},
		{
			name: "agent manage creator member", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionManage,
			wantAllow: true, wantReason: ReasonAllowOwner,
		},
		{
			name: "agent manage admin non-creator all scope", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceAgent, action: ActionManage,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope,
		},
		{
			name: "agent manage primary owner non-creator all scope", userID: ownerID, rawRole: "owner", primary: true,
			owner: creator, resType: ResourceAgent, action: ActionManage,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope,
		},
		{
			name: "agent manage member non-creator denied", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionManage,
			wantAllow: false, wantReason: ReasonDenyManageRequiresAllScope,
		},
		{
			name: "agent delete admin non-creator keeps owner scope", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceAgent, action: ActionDelete,
			wantAllow: false, wantReason: ReasonDenyDeleteRequiresAllScope,
		},
		{
			name: "agent delete workspace owner non-creator all scope", userID: ownerID, rawRole: "owner", primary: true,
			owner: creator, resType: ResourceAgent, action: ActionDelete,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope,
		},
		{
			name: "agent delete creator member", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionDelete,
			wantAllow: true, wantReason: ReasonAllowOwner,
		},
		{
			name: "agent changeVisibility admin non-creator denied", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceAgent, action: ActionChangeVisibility,
			wantAllow: false, wantReason: ReasonDenyChangeVisibilityCreatorOnly,
		},
		{
			name: "agent changeVisibility creator member", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionChangeVisibility,
			wantAllow: true, wantReason: ReasonAllowOwner,
		},
		{
			name: "agent transfer co-admin denied", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceAgent, action: ActionTransfer,
			wantAllow: false, wantReason: ReasonDenyTransferForbidden,
		},
		{
			name: "agent transfer primary owner allowed", userID: ownerID, rawRole: "owner", primary: true,
			owner: creator, resType: ResourceAgent, action: ActionTransfer,
			wantAllow: true, wantReason: ReasonAllowPrimaryOwnerTransfer,
		},
		{
			name: "agent transfer creator member allowed", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceAgent, action: ActionTransfer,
			wantAllow: true, wantReason: ReasonAllowOwner,
		},

		// Agent groups share the agent RBAC action codes.
		{
			name: "agentGroup edit member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceAgentGroup, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "agentGroup view viewer public", userID: viewerID, rawRole: "viewer",
			owner: creator, resType: ResourceAgentGroup, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "agentGroup manage admin non-creator", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceAgentGroup, action: ActionManage,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope,
		},

		// Documents.
		{
			name: "document edit member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceDocument, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "document delete member non-creator denied", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceDocument, action: ActionDelete,
			wantAllow: false, wantReason: ReasonDenyDeleteRequiresAllScope,
		},
		{
			name: "document delete workspace owner non-creator allowed", userID: ownerID, rawRole: "owner", primary: true,
			owner: creator, resType: ResourceDocument, action: ActionDelete,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope,
		},
		{
			name: "document manage admin non-creator missing all scope", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceDocument, action: ActionManage,
			wantAllow: false, wantReason: ReasonDenyManageRequiresAllScope,
		},
		{
			name: "document delete creator member", userID: creator, rawRole: "member",
			owner: creator, resType: ResourceDocument, action: ActionDelete,
			wantAllow: true, wantReason: ReasonAllowOwner,
		},
		{
			name: "document edit admin non-creator not all scope bypass", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceDocument, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "document view workspace owner hits update-all bypass", userID: ownerID, rawRole: "owner", primary: true,
			owner: creator, resType: ResourceDocument, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope, wantReq: AccessView,
		},

		// Knowledge bases: view action requires edit grade; use/edit levels work.
		{
			name: "knowledgeBase view member public default edit", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceKnowledgeBase, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "knowledgeBase use member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceKnowledgeBase, action: ActionUse,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessUse, wantEff: AccessEdit,
		},
		{
			name: "knowledgeBase edit member public default", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceKnowledgeBase, action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "knowledgeBase delete member non-creator denied", userID: memberID, rawRole: "member",
			owner: creator, resType: ResourceKnowledgeBase, action: ActionDelete,
			wantAllow: false, wantReason: ReasonDenyDeleteRequiresAllScope,
		},
		{
			name: "knowledgeBase view admin update-all curator bypass", userID: adminID, rawRole: "admin",
			owner: creator, resType: ResourceKnowledgeBase, action: ActionView,
			wantAllow: true, wantReason: ReasonAllowWorkspaceAllScope, wantReq: AccessEdit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource := teamResource(tc.resType, tc.owner)
			req := activeRequest(tc.userID, tc.rawRole, tc.primary, resource, tc.action)
			req.Workspace.WorkspaceID = ws
			got := ev.Evaluate(req)
			assertDecision(t, got, tc.wantAllow, tc.wantReason, tc.wantReq, tc.wantEff)
		})
	}
}

func TestEvaluateRequestValidation(t *testing.T) {
	ev := NewEvaluator()
	base := func() PermissionRequest {
		return activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionView)
	}

	cases := []struct {
		name       string
		mutate     func(*PermissionRequest)
		wantReason ReasonCode
	}{
		{
			name: "unknown resource type",
			mutate: func(r *PermissionRequest) {
				r.Resource.Type = ResourceType("workspace")
			},
			wantReason: ReasonDenyUnsupportedResourceType,
		},
		{
			name: "missing action and level",
			mutate: func(r *PermissionRequest) {
				r.Action = ""
			},
			wantReason: ReasonDenyInvalidRequest,
		},
		{
			name: "action and level both set",
			mutate: func(r *PermissionRequest) {
				r.RequestedAccessLevel = AccessView
			},
			wantReason: ReasonDenyInvalidRequest,
		},
		{
			name: "unknown action",
			mutate: func(r *PermissionRequest) {
				r.Action = Action("frobnicate")
			},
			wantReason: ReasonDenyInvalidRequest,
		},
		{
			name: "document use action unsupported",
			mutate: func(r *PermissionRequest) {
				r.Resource.Type = ResourceDocument
				r.Action = ActionUse
			},
			wantReason: ReasonDenyUnsupportedAction,
		},
		{
			name: "knowledge base requested view level invalid",
			mutate: func(r *PermissionRequest) {
				r.Resource.Type = ResourceKnowledgeBase
				r.Action = ""
				r.RequestedAccessLevel = AccessView
			},
			wantReason: ReasonDenyInvalidAccessLevel,
		},
		{
			name: "document requested use level invalid",
			mutate: func(r *PermissionRequest) {
				r.Resource.Type = ResourceDocument
				r.Action = ""
				r.RequestedAccessLevel = AccessUse
			},
			wantReason: ReasonDenyInvalidAccessLevel,
		},
		{
			name: "invalid resource visibility",
			mutate: func(r *PermissionRequest) {
				r.Resource.Visibility = ResourceVisibility("secret")
			},
			wantReason: ReasonDenyVisibilityInvalid,
		},
		{
			name: "soft deleted resource",
			mutate: func(r *PermissionRequest) {
				r.Actor = actorFor("creator", "member", false)
				r.Resource.OwnerID = "creator"
				r.Resource.Deleted = true
			},
			wantReason: ReasonDenyResourceDeleted,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := base()
			tc.mutate(&req)
			got := ev.Evaluate(req)
			if got.Allowed {
				t.Fatalf("expected denial, got %+v", got)
			}
			if got.Reason != tc.wantReason {
				t.Fatalf("Reason = %q, want %q", got.Reason, tc.wantReason)
			}
		})
	}

	t.Run("requested access level maps to view", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), "")
		req.RequestedAccessLevel = AccessView
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowGeneralAccessDefault, AccessView, AccessEdit)
	})

	t.Run("requested access level maps to use", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceKnowledgeBase, "creator"), "")
		req.RequestedAccessLevel = AccessUse
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowGeneralAccessDefault, AccessUse, AccessEdit)
	})

	t.Run("requested access level maps to edit", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceDocument, "creator"), "")
		req.RequestedAccessLevel = AccessEdit
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowGeneralAccessDefault, AccessEdit, AccessEdit)
	})
}
