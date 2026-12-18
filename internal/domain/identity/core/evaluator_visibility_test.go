package core

import (
	"testing"
	"time"
)

func TestEvaluateMembershipAndTenancy(t *testing.T) {
	ev := NewEvaluator()

	t.Run("workspace mismatch", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionView)
		req.Workspace.WorkspaceID = "ws-2"
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyWorkspaceMismatch, "", "")
	})

	t.Run("anonymous team request", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionView)
		req.Actor.UserID = ""
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyNotAuthenticated, "", "")
	})

	t.Run("non-member with stale codes denied", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Workspace.Membership.State = MembershipStateNonMember
		req.Actor.PermissionCodes = roleCodes("owner", true)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyNotWorkspaceMember, "", "")
	})

	t.Run("removed member with stale codes denied", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Workspace.Membership.State = MembershipStateRemoved
		req.Actor.PermissionCodes = roleCodes("owner", true)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyWorkspaceMemberRemoved, "", "")
	})

	t.Run("unknown membership state denied", func(t *testing.T) {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Workspace.Membership.State = MembershipStateNone
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyNotWorkspaceMember, "", "")
	})

	t.Run("unknown role with no codes lacks capability", func(t *testing.T) {
		req := activeRequest("member-1", "super_admin", false, teamResource(ResourceAgent, "creator"), ActionView)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyMissingRBACCcapability, "", "")
	})

	t.Run("personal owner allowed regardless of visibility and workspace context", func(t *testing.T) {
		for _, action := range []Action{ActionView, ActionUse, ActionEdit, ActionManage, ActionDelete, ActionTransfer, ActionChangeVisibility} {
			t.Run(string(action), func(t *testing.T) {
				resource := ResourceMeta{
					Type:        ResourceAgent,
					OwnerID:     "alice",
					WorkspaceID: "",
					Visibility:  VisibilityPrivate,
				}
				req := PermissionRequest{
					Actor: Actor{UserID: "alice"},
					Workspace: WorkspaceContext{
						WorkspaceID:           "other-ws",
						CallerAgentVisibility: CallerAgentVisibilityPublic,
						Membership:            WorkspaceMembership{State: MembershipStateNonMember},
					},
					Resource: resource,
					Action:   action,
				}
				got := ev.Evaluate(req)
				if !got.Allowed || got.Reason != ReasonAllowPersonalOwner {
					t.Fatalf("personal owner decision = %+v, want allow_personal_owner", got)
				}
			})
		}
	})

	t.Run("personal non-owner denied", func(t *testing.T) {
		resource := ResourceMeta{Type: ResourceDocument, OwnerID: "alice", Visibility: VisibilityPublic}
		req := PermissionRequest{
			Actor:    Actor{UserID: "bob", PermissionCodes: roleCodes("owner", true)},
			Resource: resource,
			Action:   ActionView,
		}
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyPersonalScopeDenied, "", "")
	})

	t.Run("personal anonymous denied", func(t *testing.T) {
		resource := ResourceMeta{Type: ResourceDocument, OwnerID: "alice", Visibility: VisibilityPublic}
		req := PermissionRequest{Resource: resource, Action: ActionView}
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyPersonalScopeDenied, "", "")
	})

	t.Run("personal deleted resource denied", func(t *testing.T) {
		resource := ResourceMeta{Type: ResourceDocument, OwnerID: "alice", Deleted: true}
		req := PermissionRequest{Actor: Actor{UserID: "alice"}, Resource: resource, Action: ActionView}
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyResourceDeleted, "", "")
	})

	t.Run("non-primary owner expands as admin in evaluation", func(t *testing.T) {
		req := activeRequest("legacy-owner", "owner", false, teamResource(ResourceAgent, "creator"), ActionDelete)
		got := ev.Evaluate(req)
		assertDecision(t, got, false, ReasonDenyDeleteRequiresAllScope, "", "")

		req = activeRequest("primary-owner", "owner", true, teamResource(ResourceAgent, "creator"), ActionDelete)
		got = ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowWorkspaceAllScope, "", "")
	})
}

func TestEvaluateVisibilityAndPublicAgentTightening(t *testing.T) {
	ev := NewEvaluator()

	cases := []struct {
		name        string
		visibility  ResourceVisibility
		userID      string
		role        string
		owner       string
		callerAgent CallerAgentVisibility
		action      Action
		wantAllow   bool
		wantReason  ReasonCode
		wantReq     AccessLevel
		wantEff     AccessLevel
	}{
		{
			name: "public visibility visible to member", visibility: VisibilityPublic,
			userID: "member-1", role: "member", owner: "creator", action: ActionView,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "null visibility treated as public", visibility: VisibilityUnset,
			userID: "member-1", role: "member", owner: "creator", action: ActionUse,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessUse, wantEff: AccessEdit,
		},
		{
			name: "private non-creator member denied", visibility: VisibilityPrivate,
			userID: "member-1", role: "member", owner: "creator", action: ActionEdit,
			wantAllow: false, wantReason: ReasonDenyVisibilityRestricted,
		},
		{
			name: "private non-creator admin denied", visibility: VisibilityPrivate,
			userID: "admin-1", role: "admin", owner: "creator", action: ActionEdit,
			wantAllow: false, wantReason: ReasonDenyVisibilityRestricted,
		},
		{
			name: "private creator allowed", visibility: VisibilityPrivate,
			userID: "creator", role: "member", owner: "creator", action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowOwner, wantReq: AccessEdit,
		},
		{
			name: "owner visibility non-creator denied", visibility: VisibilityOwner,
			userID: "member-1", role: "member", owner: "creator", action: ActionView,
			wantAllow: false, wantReason: ReasonDenyVisibilityRestricted,
		},
		{
			name: "owner visibility creator allowed", visibility: VisibilityOwner,
			userID: "creator", role: "member", owner: "creator", action: ActionView,
			wantAllow: true, wantReason: ReasonAllowOwner, wantReq: AccessView,
		},
		{
			name: "public-agent caller sees public rows", visibility: VisibilityPublic,
			userID: "member-1", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPublic,
			action: ActionView, wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "public-agent caller sees null visibility rows", visibility: VisibilityUnset,
			userID: "member-1", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPublic,
			action: ActionUse, wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessUse, wantEff: AccessEdit,
		},
		{
			name: "public-agent caller cannot see creator private row", visibility: VisibilityPrivate,
			userID: "creator", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPublic,
			action: ActionView, wantAllow: false, wantReason: ReasonDenyCallerAgentPublicVisibility,
		},
		{
			name: "public-agent caller cannot see other private row", visibility: VisibilityPrivate,
			userID: "member-1", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPublic,
			action: ActionEdit, wantAllow: false, wantReason: ReasonDenyCallerAgentPublicVisibility,
		},
		{
			name: "public-agent caller cannot see owner row", visibility: VisibilityOwner,
			userID: "creator", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPublic,
			action: ActionView, wantAllow: false, wantReason: ReasonDenyCallerAgentPublicVisibility,
		},
		{
			name: "private caller-agent keeps standard filter", visibility: VisibilityPrivate,
			userID: "creator", role: "member", owner: "creator", callerAgent: CallerAgentVisibilityPrivate,
			action: ActionView, wantAllow: true, wantReason: ReasonAllowOwner, wantReq: AccessView,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource := teamResource(ResourceAgent, tc.owner)
			resource.Visibility = tc.visibility
			req := activeRequest(tc.userID, tc.role, false, resource, tc.action)
			req.Workspace.CallerAgentVisibility = tc.callerAgent
			got := ev.Evaluate(req)
			assertDecision(t, got, tc.wantAllow, tc.wantReason, tc.wantReq, tc.wantEff)
		})
	}
}

func TestEvaluateSoftDeletedResource(t *testing.T) {
	ev := NewEvaluator()

	cases := []struct {
		name   string
		mutate func(*PermissionRequest)
	}{
		{
			name: "workspace owner",
			mutate: func(r *PermissionRequest) {
				r.Actor = actorFor("creator", "member", false)
				r.Resource.OwnerID = "creator"
				r.Resource.Deleted = true
			},
		},
		{
			name: "workspace owner role",
			mutate: func(r *PermissionRequest) {
				r.Actor = actorFor("owner-1", "owner", true)
				r.Resource.Deleted = true
			},
		},
		{
			name: "public share token",
			mutate: func(r *PermissionRequest) {
				r.Resource.Deleted = true
				r.Share = &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionView)
			tc.mutate(&req)
			got := ev.Evaluate(req)
			assertDecision(t, got, false, ReasonDenyResourceDeleted, "", "")
		})
	}
}

func TestEvaluateCollaborativeBuiltinAgent(t *testing.T) {
	ev := NewEvaluator()

	builtin := func(resourceType ResourceType, slug string, virtual bool) ResourceMeta {
		return ResourceMeta{
			Type:        resourceType,
			OwnerID:     "someone-else",
			WorkspaceID: "ws-1",
			Visibility:  VisibilityPublic,
			Slug:        slug,
			Virtual:     virtual,
		}
	}

	cases := []struct {
		name       string
		resource   ResourceMeta
		userID     string
		role       string
		action     Action
		general    *AccessLevel
		wantAllow  bool
		wantReason ReasonCode
		wantReq    AccessLevel
		wantEff    AccessLevel
	}{
		{
			name: "member edit builtin bypasses implicit default", resource: builtin(ResourceAgent, "agent-builder", true),
			userID: "member-1", role: "member", action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowBuiltinImplicit, wantReq: AccessEdit,
		},
		{
			name: "member use builtin bypasses implicit default", resource: builtin(ResourceAgent, "inbox", true),
			userID: "member-1", role: "member", action: ActionUse,
			wantAllow: true, wantReason: ReasonAllowBuiltinImplicit, wantReq: AccessUse,
		},
		{
			name: "member view builtin bypasses implicit default", resource: builtin(ResourceAgent, "page-agent", true),
			userID: "member-1", role: "member", action: ActionView,
			wantAllow: true, wantReason: ReasonAllowBuiltinImplicit, wantReq: AccessView,
		},
		{
			name: "explicit general access disables builtin bypass", resource: builtin(ResourceAgent, "group-agent-builder", true),
			userID: "member-1", role: "member", action: ActionEdit, general: levelPtr(AccessUse),
			wantAllow: false, wantReason: ReasonDenyInsufficientAccessLevel, wantReq: AccessEdit, wantEff: AccessUse,
		},
		{
			name: "explicit general access edit passes normally", resource: builtin(ResourceAgent, "agent-builder", true),
			userID: "member-1", role: "member", action: ActionEdit, general: levelPtr(AccessEdit),
			wantAllow: true, wantReason: ReasonAllowGeneralAccessExplicit, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "internal builtin slug does not bypass", resource: builtin(ResourceAgent, "nightly-review", true),
			userID: "member-1", role: "member", action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "reserved slug without virtual does not bypass", resource: builtin(ResourceAgent, "inbox", false),
			userID: "member-1", role: "member", action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "agentGroup slug never counts as builtin", resource: builtin(ResourceAgentGroup, "inbox", true),
			userID: "member-1", role: "member", action: ActionEdit,
			wantAllow: true, wantReason: ReasonAllowGeneralAccessDefault, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "viewer cannot edit builtin", resource: builtin(ResourceAgent, "inbox", true),
			userID: "viewer-1", role: "viewer", action: ActionEdit,
			wantAllow: false, wantReason: ReasonDenyMissingRBACCcapability,
		},
		{
			name: "member cannot manage builtin", resource: builtin(ResourceAgent, "inbox", true),
			userID: "member-1", role: "member", action: ActionManage,
			wantAllow: false, wantReason: ReasonDenyManageRequiresAllScope,
		},
		{
			name: "member cannot delete builtin", resource: builtin(ResourceAgent, "inbox", true),
			userID: "member-1", role: "member", action: ActionDelete,
			wantAllow: false, wantReason: ReasonDenyDeleteRequiresAllScope,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := activeRequest(tc.userID, tc.role, false, tc.resource, tc.action)
			req.GeneralAccess = tc.general
			got := ev.Evaluate(req)
			assertDecision(t, got, tc.wantAllow, tc.wantReason, tc.wantReq, tc.wantEff)
		})
	}
}

func TestEvaluateRoleAndPermissionDeactivation(t *testing.T) {
	ev := NewEvaluator()
	now := testNow
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)

	run := func(grants []PermissionGrant) PermissionDecision {
		req := activeRequest("member-1", "member", false, teamResource(ResourceAgent, "creator"), ActionEdit)
		req.Actor.PermissionCodes = ResolveWorkspacePermissionCodes("member", false, grants, now)
		req.GeneralAccess = levelPtr(AccessUse)
		return ev.Evaluate(req)
	}

	t.Run("inactive role grant cannot widen to all scope", func(t *testing.T) {
		got := run([]PermissionGrant{{Code: "agent:update:all", RoleActive: false, PermissionActive: true}})
		assertDecision(t, got, false, ReasonDenyInsufficientAccessLevel, AccessEdit, AccessUse)
	})

	t.Run("inactive permission grant cannot widen to all scope", func(t *testing.T) {
		got := run([]PermissionGrant{{Code: "agent:update:all", RoleActive: true, PermissionActive: false}})
		assertDecision(t, got, false, ReasonDenyInsufficientAccessLevel, AccessEdit, AccessUse)
	})

	t.Run("expired assignment cannot widen to all scope", func(t *testing.T) {
		got := run([]PermissionGrant{{Code: "agent:update:all", RoleActive: true, PermissionActive: true, ExpiresAt: &past}})
		assertDecision(t, got, false, ReasonDenyInsufficientAccessLevel, AccessEdit, AccessUse)
	})

	t.Run("active non-expiring grant widens to all scope", func(t *testing.T) {
		got := run([]PermissionGrant{{Code: "agent:update:all", RoleActive: true, PermissionActive: true, ExpiresAt: &future}})
		assertDecision(t, got, true, ReasonAllowWorkspaceAllScope, AccessEdit, "")
	})
}
