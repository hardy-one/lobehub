package wiring_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func TestKnowledgeBaseAccessWorkspaceScopedPermissionsPG(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "admin", "bob", "viewer", "removed", "outsider", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "admin", "admin", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "viewer", "viewer", false)
	insertWorkspaceMemberForTest(t, "ws_1", "removed", "member", true)
	insertWorkspaceMemberForTest(t, "ws_2", "carol", "owner", false)

	ctx := testContext(t)
	access := wiring.NewKnowledgeBaseAccess(testDB)

	t.Run("workspace scoped permission matches", func(t *testing.T) {
		cases := []struct {
			name      string
			userID    string
			workspace string
			all       bool
			owner     bool
		}{
			{name: "owner", userID: "alice", workspace: "ws_1", all: true},
			{name: "admin", userID: "admin", workspace: "ws_1", all: true},
			{name: "member", userID: "bob", workspace: "ws_1", owner: true},
			{name: "viewer", userID: "viewer", workspace: "ws_1"},
			{name: "removed member", userID: "removed", workspace: "ws_1"},
			{name: "non member", userID: "outsider", workspace: "ws_1"},
			{name: "personal scope", userID: "alice", workspace: ""},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				all, owner, err := access.WorkspaceScopedPermissionMatches(
					ctx,
					app.Actor{UserID: tc.userID, WorkspaceID: tc.workspace},
					"knowledge_base:update",
				)
				if err != nil {
					t.Fatalf("WorkspaceScopedPermissionMatches: %v", err)
				}
				if all != tc.all || owner != tc.owner {
					t.Fatalf("matches = (all=%v, owner=%v), want (%v, %v)", all, owner, tc.all, tc.owner)
				}
			})
		}
	})

	t.Run("assert scoped permission", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			actor     app.Actor
			action    string
			wantAllow bool
		}{
			{
				name:      "member create owner scope",
				actor:     app.Actor{UserID: "bob", WorkspaceID: "ws_1"},
				action:    "knowledge_base:create",
				wantAllow: true,
			},
			{
				name:      "owner update all scope",
				actor:     app.Actor{UserID: "alice", WorkspaceID: "ws_1"},
				action:    "knowledge_base:update",
				wantAllow: true,
			},
			{
				name:      "viewer denied",
				actor:     app.Actor{UserID: "viewer", WorkspaceID: "ws_1"},
				action:    "knowledge_base:update",
				wantAllow: false,
			},
			{
				name:      "removed member denied",
				actor:     app.Actor{UserID: "removed", WorkspaceID: "ws_1"},
				action:    "knowledge_base:delete",
				wantAllow: false,
			},
			{
				name:      "personal scope passes through",
				actor:     app.Actor{UserID: "viewer"},
				action:    "knowledge_base:update",
				wantAllow: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := access.AssertWorkspaceScopedPermission(ctx, tc.actor, tc.action)
				if tc.wantAllow {
					requireNilError(t, err)
					return
				}
				requireAppErrorKind(
					t, err, app.ErrorKindForbidden,
					"You do not have permission to perform this action",
				)
			})
		}
	})

	t.Run("global rbac grant expands scope", func(t *testing.T) {
		insertRBACRoleForTest(t, "role_kb_editor", true, "")
		insertRBACPermissionForTest(t, "perm_kb_create_all", "knowledge_base:create:all", true)
		linkRolePermissionForTest(t, "role_kb_editor", "perm_kb_create_all")
		expired := time.Now().Add(-time.Hour)
		assignUserRoleForTest(t, "viewer", "role_kb_editor", "", &expired)
		requireAppErrorKind(
			t,
			access.AssertWorkspaceScopedPermission(
				ctx, app.Actor{UserID: "viewer", WorkspaceID: "ws_1"}, "knowledge_base:create",
			),
			app.ErrorKindForbidden,
			"You do not have permission to perform this action",
		)
		execSQL(t, `UPDATE rbac_user_roles SET expires_at = NULL
			WHERE user_id = 'viewer' AND role_id = 'role_kb_editor' AND workspace_id IS NULL`)
		requireNilError(t, access.AssertWorkspaceScopedPermission(
			ctx, app.Actor{UserID: "viewer", WorkspaceID: "ws_1"}, "knowledge_base:create",
		))
	})

	t.Run("target workspace permission and owner role", func(t *testing.T) {
		allowed, err := access.HasWorkspaceScopedPermission(ctx, "carol", "ws_2", "knowledge_base:create")
		requireNilError(t, err)
		if !allowed {
			t.Fatal("target workspace owner should have create permission")
		}
		allowed, err = access.HasWorkspaceScopedPermission(ctx, "alice", "ws_2", "knowledge_base:create")
		requireNilError(t, err)
		if allowed {
			t.Fatal("non-member should not have target workspace permission")
		}
		insertWorkspaceMemberForTest(t, "ws_2", "alice", "member", false)
		allowed, err = access.HasWorkspaceScopedPermission(ctx, "alice", "ws_2", "knowledge_base:create")
		requireNilError(t, err)
		if !allowed {
			t.Fatal("target workspace member should have create permission")
		}
		allowed, err = access.HasWorkspaceScopedPermission(ctx, "viewer", "ws_1", "knowledge_base:update")
		requireNilError(t, err)
		if allowed {
			t.Fatal("viewer should not have update permission")
		}

		owner, err := access.IsWorkspaceOwner(ctx, "alice", "ws_1")
		requireNilError(t, err)
		if !owner {
			t.Fatal("alice should be workspace owner")
		}
		owner, err = access.IsWorkspaceOwner(ctx, "admin", "ws_1")
		requireNilError(t, err)
		if owner {
			t.Fatal("admin is not the workspace owner")
		}
		owner, err = access.IsWorkspaceOwner(ctx, "bob", "ws_1")
		requireNilError(t, err)
		if owner {
			t.Fatal("member is not the workspace owner")
		}
	})
}

func TestKnowledgeBaseAccessUseLevelIDsPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")
	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_public_use", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_private_use", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_collaborator_use", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_public_edit", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_other_ws", UserID: "bob", WorkspaceID: "ws_2", Visibility: "public",
	})

	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_public_use", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_private_use", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_collaborator_use", "use", "bob", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_public_edit", "edit", "", "alice")
	insertResourcePermissionFixture(t, "ws_2", "knowledgeBase", "kb_other_ws", "use", "", "bob")

	ctx := testContext(t)
	access := wiring.NewKnowledgeBaseAccess(testDB)
	ids, err := access.UseLevelKnowledgeBaseIDs(ctx, "ws_1")
	requireNilError(t, err)
	if len(ids) != 1 || ids[0] != "kb_public_use" {
		t.Fatalf("use-level ids = %v, want [kb_public_use]", ids)
	}
	ids, err = access.UseLevelKnowledgeBaseIDs(ctx, "")
	requireNilError(t, err)
	if len(ids) != 0 {
		t.Fatalf("empty workspace ids = %v, want empty", ids)
	}
}
