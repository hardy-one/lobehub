package store_test

import (
	"slices"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func containsCode(codes []string, want string) bool {
	return slices.Contains(codes, want)
}

func TestMembershipStatesRolesAndPermissionMatrix(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Now().UTC()

	for _, id := range []string{
		"user_owner", "user_admin", "user_member", "user_viewer",
		"user_removed", "user_outsider", "user_nonprimary_owner", "user_nonprimary_other",
	} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_viewer", "viewer", false)
	insertWorkspaceMember(t, "ws_1", "user_removed", "member", true)

	// Non-primary owner label: workspaces.primary_owner_id points elsewhere, so
	// the stored "owner" role normalizes to workspace_admin (baseline behavior).
	insertWorkspace(t, "ws_2", "user_nonprimary_other")
	insertWorkspaceMember(t, "ws_2", "user_nonprimary_owner", "owner", false)

	insertAgent(t, "agent_ws", "user_owner", nullString("ws_1"), "public", "", false, false)
	insertAgent(t, "agent_ws2", "user_nonprimary_owner", nullString("ws_2"), "public", "", false, false)
	insertAgent(t, "agent_personal", "user_owner", nullString(""), "public", "", false, false)

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	type expectation struct {
		userID         string
		state          identity.MembershipState
		rawRole        string
		isPrimaryOwner bool
		wantCodes      []string
		absentCodes    []string
		wantView       identity.ReasonCode
		wantEdit       identity.ReasonCode
		wantManage     identity.ReasonCode
	}
	activeCases := []expectation{
		{
			userID: "user_owner", state: identity.MembershipStateActive, rawRole: "owner", isPrimaryOwner: true,
			wantCodes:  []string{"agent:update:all", "agent:delete:all", "workspace:billing_manage:all"},
			wantView:   identity.ReasonAllowOwner,
			wantEdit:   identity.ReasonAllowOwner,
			wantManage: identity.ReasonAllowOwner,
		},
		{
			userID: "user_admin", state: identity.MembershipStateActive, rawRole: "admin",
			wantCodes:   []string{"agent:read:all", "agent:update:all", "agent:delete:owner"},
			absentCodes: []string{"agent:delete:all", "workspace:billing_manage:all"},
			wantView:    identity.ReasonAllowWorkspaceAllScope,
			wantEdit:    identity.ReasonAllowWorkspaceAllScope,
			wantManage:  identity.ReasonAllowWorkspaceAllScope,
		},
		{
			userID: "user_member", state: identity.MembershipStateActive, rawRole: "member",
			wantCodes:   []string{"agent:read:all", "agent:update:owner", "ai_model:invoke:all"},
			absentCodes: []string{"agent:update:all", "agent:delete:all"},
			wantView:    identity.ReasonAllowGeneralAccessDefault,
			wantEdit:    identity.ReasonAllowGeneralAccessDefault,
			wantManage:  identity.ReasonDenyManageRequiresAllScope,
		},
		{
			userID: "user_viewer", state: identity.MembershipStateActive, rawRole: "viewer",
			wantCodes:   []string{"agent:read:all"},
			absentCodes: []string{"agent:update:owner", "agent:update:all"},
			wantView:    identity.ReasonAllowGeneralAccessDefault,
			wantEdit:    identity.ReasonDenyMissingRBACCcapability,
			wantManage:  identity.ReasonDenyMissingRBACCcapability,
		},
		{
			userID: "user_removed", state: identity.MembershipStateRemoved, rawRole: "member",
			absentCodes: []string{"agent:read:all", "agent:update:owner"},
			wantView:    identity.ReasonDenyWorkspaceMemberRemoved,
			wantEdit:    identity.ReasonDenyWorkspaceMemberRemoved,
			wantManage:  identity.ReasonDenyWorkspaceMemberRemoved,
		},
		{
			userID: "user_outsider", state: identity.MembershipStateNonMember,
			absentCodes: []string{"agent:read:all", "workspace:read:all"},
			wantView:    identity.ReasonDenyNotWorkspaceMember,
			wantEdit:    identity.ReasonDenyNotWorkspaceMember,
			wantManage:  identity.ReasonDenyNotWorkspaceMember,
		},
	}

	for _, tc := range activeCases {
		t.Run(tc.userID, func(t *testing.T) {
			load := func(action identity.Action) identity.PermissionRequest {
				t.Helper()
				req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
					ActorUserID: tc.userID, WorkspaceID: "ws_1",
					ResourceType: identity.ResourceAgent, ResourceID: "agent_ws",
					Action: action,
				})
				if err != nil {
					t.Fatalf("load %s: %v", action, err)
				}
				return req
			}

			req := load(identity.ActionView)
			if req.Workspace.Membership.State != tc.state ||
				req.Workspace.Membership.RawRole != tc.rawRole ||
				req.Workspace.Membership.IsPrimaryOwner != tc.isPrimaryOwner {
				t.Fatalf("membership = %#v, want state=%q role=%q primary=%v",
					req.Workspace.Membership, tc.state, tc.rawRole, tc.isPrimaryOwner)
			}
			for _, code := range tc.wantCodes {
				if !containsCode(req.Actor.PermissionCodes, code) {
					t.Fatalf("codes missing %q: %v", code, req.Actor.PermissionCodes)
				}
			}
			for _, code := range tc.absentCodes {
				if containsCode(req.Actor.PermissionCodes, code) {
					t.Fatalf("codes unexpectedly contain %q: %v", code, req.Actor.PermissionCodes)
				}
			}
			seen := make(map[string]struct{}, len(req.Actor.PermissionCodes))
			for _, code := range req.Actor.PermissionCodes {
				if _, dup := seen[code]; dup {
					t.Fatalf("duplicate permission code %q in %v", code, req.Actor.PermissionCodes)
				}
				seen[code] = struct{}{}
			}

			for action, wantReason := range map[identity.Action]identity.ReasonCode{
				identity.ActionView:   tc.wantView,
				identity.ActionEdit:   tc.wantEdit,
				identity.ActionManage: tc.wantManage,
			} {
				actionReq := req
				actionReq.Action = action
				decision := identity.EvaluatePermission(actionReq)
				if decision.Reason != wantReason {
					t.Fatalf("%s decision = %#v, want reason %q", action, decision, wantReason)
				}
			}
		})
	}

	t.Run("non-primary stored owner normalizes to admin", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_nonprimary_owner", WorkspaceID: "ws_2",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_ws2",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if req.Workspace.Membership.State != identity.MembershipStateActive ||
			req.Workspace.Membership.RawRole != "owner" ||
			req.Workspace.Membership.IsPrimaryOwner {
			t.Fatalf("membership = %#v, want active/owner/non-primary", req.Workspace.Membership)
		}
		if req.Workspace.Membership.NormalizedRole() != identity.WorkspaceRoleAdmin {
			t.Fatalf("normalized role = %q, want workspace_admin", req.Workspace.Membership.NormalizedRole())
		}
		if !containsCode(req.Actor.PermissionCodes, "agent:update:all") ||
			containsCode(req.Actor.PermissionCodes, "workspace:billing_manage:all") {
			t.Fatalf("codes = %v, want admin matrix (update:all, no billing_manage)", req.Actor.PermissionCodes)
		}
	})

	t.Run("personal context skips membership and keeps owner semantics", func(t *testing.T) {
		ownerReq, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_owner", WorkspaceID: "",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_personal",
			Action: identity.ActionEdit,
		})
		if err != nil {
			t.Fatalf("load owner: %v", err)
		}
		if ownerReq.Workspace.Membership.State != identity.MembershipStateNone {
			t.Fatalf("personal membership state = %q, want none", ownerReq.Workspace.Membership.State)
		}
		if len(ownerReq.Actor.PermissionCodes) != 0 {
			t.Fatalf("personal permission codes = %v, want empty (core does not require codes)", ownerReq.Actor.PermissionCodes)
		}
		if decision := identity.EvaluatePermission(ownerReq); !decision.Allowed ||
			decision.Reason != identity.ReasonAllowPersonalOwner {
			t.Fatalf("personal owner decision = %#v", decision)
		}

		otherReq, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_outsider", WorkspaceID: "",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_personal",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load other: %v", err)
		}
		if decision := identity.EvaluatePermission(otherReq); decision.Allowed ||
			decision.Reason != identity.ReasonDenyPersonalScopeDenied {
			t.Fatalf("personal non-owner decision = %#v", decision)
		}
	})

	t.Run("workspace mismatch is rejected before membership", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_owner", WorkspaceID: "ws_2",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_ws",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		decision := identity.EvaluatePermission(req)
		if decision.Allowed || decision.Reason != identity.ReasonDenyWorkspaceMismatch {
			t.Fatalf("decision = %#v, want deny_workspace_mismatch", decision)
		}
	})
}
