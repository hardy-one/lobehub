package store_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestLoaderToEvaluatorEndToEndMatrix(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Now().UTC()

	for _, id := range []string{"user_owner", "user_admin", "user_member", "user_viewer", "user_outsider", "user_removed"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspace(t, "ws_2", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_viewer", "viewer", false)
	insertWorkspaceMember(t, "ws_1", "user_removed", "member", true)

	ws1 := nullString("ws_1")
	insertAgent(t, "agent_public", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_private", "user_owner", ws1, "private", "", false, false)
	insertAgent(t, "agent_collab", "user_owner", ws1, "public", "", false, false)
	insertAgentGroup(t, "group_public", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_public", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_deleted", "user_owner", ws1, "public", true)
	insertKnowledgeBase(t, "kb_public", "user_owner", ws1, "public", false)
	insertKnowledgeBase(t, "kb_restricted", "user_owner", ws1, "public", false)
	insertAgent(t, "agent_personal", "user_owner", sql.NullString{}, "public", "", false, false)

	insertResourcePermission(t, "ws_1", "agent", "agent_collab", "view", sql.NullString{})
	insertResourcePermission(t, "ws_1", "agent", "agent_collab", "edit", nullString("user_member"))
	insertResourcePermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", sql.NullString{})
	insertResourcePermission(t, "ws_1", "knowledgeBase", "kb_restricted", "edit", nullString("user_viewer"))

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	type testCase struct {
		name           string
		actor          string
		workspaceID    string
		resourceType   identity.ResourceType
		resourceID     string
		action         identity.Action
		requestedLevel identity.AccessLevel
		wantAllowed    bool
		wantReason     identity.ReasonCode
		wantRequired   identity.AccessLevel
		wantEffective  identity.AccessLevel
	}

	ws1Cases := []testCase{
		{
			name: "owner views public agent", actor: "user_owner", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowOwner, wantRequired: identity.AccessView,
		},
		{
			name: "owner deletes public agent", actor: "user_owner", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionDelete,
			wantAllowed: true, wantReason: identity.ReasonAllowOwner,
		},
		{
			name: "member edits via default edit", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name: "member cannot manage public agent", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionManage,
			wantAllowed: false, wantReason: identity.ReasonDenyManageRequiresAllScope,
		},
		{
			name: "member cannot delete another document", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceDocument, resourceID: "doc_public", action: identity.ActionDelete,
			wantAllowed: false, wantReason: identity.ReasonDenyDeleteRequiresAllScope,
		},
		{
			name: "member views agent group via default edit", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgentGroup, resourceID: "group_public", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessView, wantEffective: identity.AccessEdit,
		},
		{
			name: "admin edits public agent via update all scope", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowWorkspaceAllScope, wantRequired: identity.AccessEdit,
		},
		{
			name: "admin manages public agent via update all scope", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionManage,
			wantAllowed: true, wantReason: identity.ReasonAllowWorkspaceAllScope,
		},
		{
			name: "admin edits document via general access default", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceDocument, resourceID: "doc_public", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name: "admin cannot manage document without update all", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceDocument, resourceID: "doc_public", action: identity.ActionManage,
			wantAllowed: false, wantReason: identity.ReasonDenyManageRequiresAllScope,
		},
		{
			name: "admin edits agent group via agent update all", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceAgentGroup, resourceID: "group_public", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowWorkspaceAllScope, wantRequired: identity.AccessEdit,
		},
		{
			name: "viewer views public agent via default edit", actor: "user_viewer", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessView, wantEffective: identity.AccessEdit,
		},
		{
			name: "viewer edit denied by missing rbac capability", actor: "user_viewer", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionEdit,
			wantAllowed: false, wantReason: identity.ReasonDenyMissingRBACCcapability,
		},
		{
			name: "viewer kb view maps to edit level and succeeds by default", actor: "user_viewer", workspaceID: "ws_1",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_public", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name: "member kb view denied when workspace level is use", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_restricted", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyInsufficientAccessLevel,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessUse,
		},
		{
			name: "member kb use allowed at explicit use level", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_restricted", action: identity.ActionUse,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessExplicit,
			wantRequired: identity.AccessUse, wantEffective: identity.AccessUse,
		},
		{
			name: "member kb edit denied without collaborator grant", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_restricted", action: identity.ActionEdit,
			wantAllowed: false, wantReason: identity.ReasonDenyInsufficientAccessLevel,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessUse,
		},
		{
			name: "viewer kb view raised by collaborator edit grant", actor: "user_viewer", workspaceID: "ws_1",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_restricted", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowCollaboratorGrant,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name: "member edit agent raised by collaborator grant", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_collab", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowCollaboratorGrant,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name: "member view agent allowed by explicit workspace row", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_collab", action: identity.ActionView,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessExplicit,
			wantRequired: identity.AccessView, wantEffective: identity.AccessView,
		},
		{
			name: "viewer collaborator grant cannot pierce rbac ceiling", actor: "user_viewer", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_collab", action: identity.ActionEdit,
			wantAllowed: false, wantReason: identity.ReasonDenyMissingRBACCcapability,
		},
		{
			name: "admin cannot read another creator private agent", actor: "user_admin", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_private", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyVisibilityRestricted,
		},
		{
			name: "owner reads own private agent", actor: "user_owner", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_private", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowOwner, wantRequired: identity.AccessEdit,
		},
		{
			name: "non member denied", actor: "user_outsider", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyNotWorkspaceMember,
		},
		{
			name: "removed member denied", actor: "user_removed", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyWorkspaceMemberRemoved,
		},
		{
			name: "deleted resource denied for owner", actor: "user_owner", workspaceID: "ws_1",
			resourceType: identity.ResourceDocument, resourceID: "doc_deleted", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyResourceDeleted,
		},
		{
			name: "workspace mismatch denied", actor: "user_member", workspaceID: "ws_2",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyWorkspaceMismatch,
		},
		{
			name: "document use action unsupported", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceDocument, resourceID: "doc_public", action: identity.ActionUse,
			wantAllowed: false, wantReason: identity.ReasonDenyUnsupportedAction,
		},
		{
			name: "anonymous workspace request denied", actor: "", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", action: identity.ActionView,
			wantAllowed: false, wantReason: identity.ReasonDenyNotAuthenticated,
		},
		{
			name: "requested access level form resolves like action", actor: "user_member", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_public", requestedLevel: identity.AccessView,
			wantAllowed: true, wantReason: identity.ReasonAllowGeneralAccessDefault,
			wantRequired: identity.AccessView, wantEffective: identity.AccessEdit,
		},
		{
			name: "personal owner allowed", actor: "user_owner", workspaceID: "",
			resourceType: identity.ResourceAgent, resourceID: "agent_personal", action: identity.ActionEdit,
			wantAllowed: true, wantReason: identity.ReasonAllowPersonalOwner, wantRequired: identity.AccessEdit,
		},
		{
			name: "personal non owner denied", actor: "user_member", workspaceID: "",
			resourceType: identity.ResourceAgent, resourceID: "agent_personal", action: identity.ActionEdit,
			wantAllowed: false, wantReason: identity.ReasonDenyPersonalScopeDenied,
		},
	}

	for _, tc := range ws1Cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
				ActorUserID:          tc.actor,
				WorkspaceID:          tc.workspaceID,
				ResourceType:         tc.resourceType,
				ResourceID:           tc.resourceID,
				Action:               tc.action,
				RequestedAccessLevel: tc.requestedLevel,
			})
			if err != nil {
				t.Fatalf("LoadPermissionContext: %v", err)
			}
			decision := identity.EvaluatePermission(req)
			if decision.Allowed != tc.wantAllowed || decision.Reason != tc.wantReason {
				t.Fatalf("decision = %#v, want allowed=%v reason=%q",
					decision, tc.wantAllowed, tc.wantReason)
			}
			if decision.RequiredAccessLevel != tc.wantRequired {
				t.Fatalf("RequiredAccessLevel = %q, want %q",
					decision.RequiredAccessLevel, tc.wantRequired)
			}
			if decision.EffectiveAccessLevel != tc.wantEffective {
				t.Fatalf("EffectiveAccessLevel = %q, want %q",
					decision.EffectiveAccessLevel, tc.wantEffective)
			}
		})
	}
}
