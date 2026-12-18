package store_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestLoadResourcePermissionIsolationAndDefaults(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Now().UTC()

	insertUser(t, "user_owner")
	insertUser(t, "user_actor")
	insertUser(t, "user_other")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_actor", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_other", "member", false)
	insertWorkspace(t, "ws_2", "user_owner")
	insertWorkspaceMember(t, "ws_2", "user_owner", "owner", false)

	ws1 := nullString("ws_1")
	insertAgent(t, "agent_default", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_policy", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_general_only", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_collab_only", "user_owner", ws1, "public", "", false, false)

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	// No rows: GeneralAccess and CollaboratorGrant stay nil so the core
	// resolves the resource-type default (edit).
	req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
		ActorUserID: "user_actor", WorkspaceID: "ws_1",
		ResourceType: identity.ResourceAgent, ResourceID: "agent_default",
		Action: identity.ActionView,
	})
	if err != nil {
		t.Fatalf("load default: %v", err)
	}
	if req.GeneralAccess != nil || req.CollaboratorGrant != nil {
		t.Fatalf("default GeneralAccess=%v CollaboratorGrant=%v, want both nil", req.GeneralAccess, req.CollaboratorGrant)
	}
	decision := identity.EvaluatePermission(req)
	if !decision.Allowed || decision.Reason != identity.ReasonAllowGeneralAccessDefault {
		t.Fatalf("default decision = %#v", decision)
	}

	// Workspace-wide row (user_id IS NULL) + actor collaborator grant.
	insertResourcePermission(t, "ws_1", "agent", "agent_policy", "view", sql.NullString{})
	insertResourcePermission(t, "ws_1", "agent", "agent_policy", "edit", nullString("user_actor"))
	// Same polymorphic key in another workspace must not be read for ws_1.
	insertResourcePermission(t, "ws_2", "agent", "agent_policy", "edit", sql.NullString{})
	// A collaborator row must never be mistaken for the workspace-wide row.
	insertResourcePermission(t, "ws_1", "agent", "agent_collab_only", "view", nullString("user_actor"))
	// A workspace-wide row must never be mistaken for a collaborator grant.
	insertResourcePermission(t, "ws_1", "agent", "agent_general_only", "view", sql.NullString{})

	t.Run("workspace row and collaborator grant stay separate", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_actor", WorkspaceID: "ws_1",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_policy",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if req.GeneralAccess == nil || *req.GeneralAccess != identity.AccessView {
			t.Fatalf("GeneralAccess = %v, want view (ws_2 row must not leak)", req.GeneralAccess)
		}
		if req.CollaboratorGrant == nil || *req.CollaboratorGrant != identity.AccessEdit {
			t.Fatalf("CollaboratorGrant = %v, want edit", req.CollaboratorGrant)
		}

		viewDecision := identity.EvaluatePermission(req)
		if !viewDecision.Allowed || viewDecision.Reason != identity.ReasonAllowGeneralAccessExplicit {
			t.Fatalf("view decision = %#v, want allow_general_access_explicit", viewDecision)
		}

		editReq := req
		editReq.Action = identity.ActionEdit
		editDecision := identity.EvaluatePermission(editReq)
		if !editDecision.Allowed || editDecision.Reason != identity.ReasonAllowCollaboratorGrant {
			t.Fatalf("edit decision = %#v, want allow_collaborator_grant", editDecision)
		}
		if editDecision.RequiredAccessLevel != identity.AccessEdit ||
			editDecision.EffectiveAccessLevel != identity.AccessEdit {
			t.Fatalf("edit levels = required %q effective %q, want edit/edit",
				editDecision.RequiredAccessLevel, editDecision.EffectiveAccessLevel)
		}
	})

	t.Run("other member sees workspace row only", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_other", WorkspaceID: "ws_1",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_policy",
			Action: identity.ActionEdit,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if req.GeneralAccess == nil || *req.GeneralAccess != identity.AccessView {
			t.Fatalf("GeneralAccess = %v, want view", req.GeneralAccess)
		}
		if req.CollaboratorGrant != nil {
			t.Fatalf("CollaboratorGrant = %v, want nil for another member", req.CollaboratorGrant)
		}
		decision := identity.EvaluatePermission(req)
		if decision.Allowed || decision.Reason != identity.ReasonDenyInsufficientAccessLevel {
			t.Fatalf("decision = %#v, want deny_insufficient_access_level", decision)
		}
		if decision.EffectiveAccessLevel != identity.AccessView {
			t.Fatalf("effective = %q, want view", decision.EffectiveAccessLevel)
		}
	})

	t.Run("collaborator row is not workspace-wide", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_other", WorkspaceID: "ws_1",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_collab_only",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if req.GeneralAccess != nil {
			t.Fatalf("GeneralAccess = %v, want nil (collaborator row must not leak)", req.GeneralAccess)
		}
		if req.CollaboratorGrant != nil {
			t.Fatalf("CollaboratorGrant = %v, want nil for other member", req.CollaboratorGrant)
		}
	})

	t.Run("workspace-wide row is not a collaborator grant", func(t *testing.T) {
		req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
			ActorUserID: "user_actor", WorkspaceID: "ws_1",
			ResourceType: identity.ResourceAgent, ResourceID: "agent_general_only",
			Action: identity.ActionView,
		})
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if req.GeneralAccess == nil || *req.GeneralAccess != identity.AccessView {
			t.Fatalf("GeneralAccess = %v, want view", req.GeneralAccess)
		}
		if req.CollaboratorGrant != nil {
			t.Fatalf("CollaboratorGrant = %v, want nil (workspace row must not leak)", req.CollaboratorGrant)
		}
	})
}
