package app_test

import (
	"database/sql"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestPersonalModeRejectedBadRequest(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	actor := app.ActorContext{UserID: "user_owner", WorkspaceID: ""}
	wantMessage := "Resource permissions only apply inside a workspace"

	t.Run("getGeneralAccess", func(t *testing.T) {
		_, err := svc.GetGeneralAccess(ctx, actor, identity.ResourceAgent, "agent-1")
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != wantMessage {
			t.Fatalf("message = %q, want %q", appErr.Message(), wantMessage)
		}
	})

	t.Run("listCollaborators", func(t *testing.T) {
		_, err := svc.ListCollaborators(ctx, actor, identity.ResourceAgent, "agent-1")
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("addCollaborators", func(t *testing.T) {
		_, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent-1",
			AccessLevel:  identity.AccessView,
			UserIDs:      []string{"u1"},
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("removeCollaborator", func(t *testing.T) {
		_, err := svc.RemoveCollaborator(ctx, actor, identity.ResourceAgent, "agent-1", "u1")
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})

	t.Run("setGeneralAccess", func(t *testing.T) {
		level := identity.AccessView
		_, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
			ResourceType: identity.ResourceAgent,
			ResourceID:   "agent-1",
			AccessLevel:  &level,
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})
}

func TestUnauthenticatedActorRejected(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()
	insertUser(t, "user_owner")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertAgent(t, "agent_a", "user_owner", nullString("ws_1"), "public", "", false, false)

	actor := app.ActorContext{UserID: "", WorkspaceID: "ws_1"}
	_, err := svc.ListCollaborators(ctx, actor, identity.ResourceAgent, "agent_a")
	requireErrorKind(t, err, app.ErrorKindUnauthenticated)
}

func TestResourceNotFoundMatrix(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{"user_owner", "user_member", "user_other"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspace(t, "ws_2", "user_other")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_2", "user_other", "owner", false)

	ws1 := nullString("ws_1")
	ws2 := nullString("ws_2")
	insertAgent(t, "agent_missing_peer", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_cross_ws", "user_other", ws2, "public", "", false, false)
	insertAgent(t, "agent_private", "user_member", ws1, "private", "", false, false)
	insertAgent(t, "agent_deleted", "user_owner", ws1, "public", "", false, true)
	insertDocument(t, "doc_private", "user_owner", ws1, "private", false)

	memberActor := resolveActor(t, svc, "user_member", "ws_1")
	ownerActor := resolveActor(t, svc, "user_owner", "ws_1")
	level := identity.AccessView
	input := func(resourceType identity.ResourceType, resourceID string) (app.AddCollaboratorsInput, app.SetGeneralAccessInput) {
		return app.AddCollaboratorsInput{
				ResourceType: resourceType,
				ResourceID:   resourceID,
				AccessLevel:  identity.AccessView,
				UserIDs:      []string{"user_member"},
			}, app.SetGeneralAccessInput{
				ResourceType: resourceType,
				ResourceID:   resourceID,
				AccessLevel:  &level,
			}
	}

	assertAllNotFound := func(t *testing.T, actor app.ActorContext, resourceType identity.ResourceType, resourceID string) {
		t.Helper()
		if _, err := svc.GetGeneralAccess(ctx, actor, resourceType, resourceID); !app.IsNotFound(err) {
			t.Fatalf("GetGeneralAccess error = %v, want NOT_FOUND", err)
		}
		if _, err := svc.ListCollaborators(ctx, actor, resourceType, resourceID); !app.IsNotFound(err) {
			t.Fatalf("ListCollaborators error = %v, want NOT_FOUND", err)
		}
		addInput, setInput := input(resourceType, resourceID)
		if _, err := svc.AddCollaborators(ctx, actor, addInput); !app.IsNotFound(err) {
			t.Fatalf("AddCollaborators error = %v, want NOT_FOUND", err)
		}
		if _, err := svc.RemoveCollaborator(ctx, actor, resourceType, resourceID, "user_member"); !app.IsNotFound(err) {
			t.Fatalf("RemoveCollaborator error = %v, want NOT_FOUND", err)
		}
		if _, err := svc.SetGeneralAccess(ctx, actor, setInput); !app.IsNotFound(err) {
			t.Fatalf("SetGeneralAccess error = %v, want NOT_FOUND", err)
		}
	}

	t.Run("missing resource", func(t *testing.T) {
		assertAllNotFound(t, memberActor, identity.ResourceAgent, "does_not_exist")
		assertAllNotFound(t, ownerActor, identity.ResourceAgent, "does_not_exist")
	})

	t.Run("cross workspace resource", func(t *testing.T) {
		assertAllNotFound(t, memberActor, identity.ResourceAgent, "agent_cross_ws")
		// Even the primary owner of ws_1 cannot manage a ws_2 row through ws_1.
		assertAllNotFound(t, ownerActor, identity.ResourceAgent, "agent_cross_ws")
	})

	t.Run("another member private resource leaks nothing", func(t *testing.T) {
		// Workspace owner is not the creator of another member's private row.
		assertAllNotFound(t, ownerActor, identity.ResourceAgent, "agent_private")
		assertAllNotFound(t, memberActor, identity.ResourceDocument, "doc_private")
	})

	t.Run("soft-deleted resource reads as missing", func(t *testing.T) {
		// Baseline getResourceMeta applies notTrashed, so a trashed row is null
		// and every management procedure answers NOT_FOUND (not deleted).
		assertAllNotFound(t, ownerActor, identity.ResourceAgent, "agent_deleted")
	})

	t.Run("creator can read own private resource", func(t *testing.T) {
		// doc_private is owned by user_owner; agent_private is owned by user_member.
		ownDoc, err := svc.GetGeneralAccess(ctx, ownerActor, identity.ResourceDocument, "doc_private")
		if err != nil {
			t.Fatalf("GetGeneralAccess own private document: %v", err)
		}
		if ownDoc.Visibility != "private" || ownDoc.CreatorID != "user_owner" || !ownDoc.CanManage {
			t.Fatalf("own private document = %+v, want private creator canManage", ownDoc)
		}
		ownAgent, err := svc.GetGeneralAccess(ctx, memberActor, identity.ResourceAgent, "agent_private")
		if err != nil {
			t.Fatalf("GetGeneralAccess own private agent: %v", err)
		}
		if ownAgent.Visibility != "private" || ownAgent.CreatorID != "user_member" || !ownAgent.CanManage {
			t.Fatalf("own private agent = %+v, want private creator with member capability", ownAgent)
		}
	})

	t.Run("invalid resource type is bad request", func(t *testing.T) {
		_, err := svc.ListCollaborators(ctx, memberActor, identity.ResourceType("unknown"), "id")
		requireErrorKind(t, err, app.ErrorKindBadRequest)
	})
}

func TestManagePermissionMatrix(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	svc := newService()

	for _, id := range []string{
		"user_owner", "user_admin", "user_member", "user_viewer",
		"user_removed", "user_outsider", "user_collab",
	} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_admin", "admin", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_viewer", "viewer", false)
	insertWorkspaceMember(t, "ws_1", "user_collab", "member", false)
	insertWorkspaceMember(t, "ws_1", "user_removed", "member", true)

	ws1 := nullString("ws_1")
	insertAgent(t, "agent_member", "user_member", ws1, "public", "", false, false)
	insertDocument(t, "doc_member", "user_member", ws1, "public", false)
	insertAgentGroup(t, "group_member", "user_member", ws1, "public", false)
	insertKnowledgeBase(t, "kb_member", "user_member", ws1, "public", false)
	insertAgent(t, "agent_owner", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_viewer", "user_viewer", ws1, "public", "", false, false)
	insertAgent(t, "agent_collab", "user_member", ws1, "public", "", false, false)
	// The collaborator holds an edit grant but grants never include manage.
	insertResourcePermission(t, "ws_1", "agent", "agent_collab", "edit", nullString("user_collab"))

	actors := map[string]app.ActorContext{
		"owner":    resolveActor(t, svc, "user_owner", "ws_1"),
		"admin":    resolveActor(t, svc, "user_admin", "ws_1"),
		"member":   resolveActor(t, svc, "user_member", "ws_1"),
		"viewer":   resolveActor(t, svc, "user_viewer", "ws_1"),
		"removed":  resolveActor(t, svc, "user_removed", "ws_1"),
		"outsider": resolveActor(t, svc, "user_outsider", "ws_1"),
		"collab":   resolveActor(t, svc, "user_collab", "ws_1"),
	}

	cases := []struct {
		name        string
		actorKey    string
		resourceTyp identity.ResourceType
		resourceID  string
		wantErr     app.ErrorKind
		wantManage  bool
	}{
		{"creator member manages own agent", "member", identity.ResourceAgent, "agent_member", "", true},
		{"creator member manages own document", "member", identity.ResourceDocument, "doc_member", "", true},
		{"creator member manages own group", "member", identity.ResourceAgentGroup, "group_member", "", true},
		{"creator member manages own kb", "member", identity.ResourceKnowledgeBase, "kb_member", "", true},
		{"workspace owner manages another member agent", "owner", identity.ResourceAgent, "agent_member", "", true},
		{"workspace owner manages another member document", "owner", identity.ResourceDocument, "doc_member", "", true},
		{"workspace owner manages another member group", "owner", identity.ResourceAgentGroup, "group_member", "", true},
		{"workspace owner manages another member kb", "owner", identity.ResourceKnowledgeBase, "kb_member", "", true},
		{"admin manages agent via agent update all", "admin", identity.ResourceAgent, "agent_member", "", true},
		{"admin manages group via agent update all", "admin", identity.ResourceAgentGroup, "group_member", "", true},
		{"admin manages kb via kb update all", "admin", identity.ResourceKnowledgeBase, "kb_member", "", true},
		// Workspace admin only holds document:update:owner, not :all.
		{"admin cannot manage another member document", "admin", identity.ResourceDocument, "doc_member", app.ErrorKindForbidden, false},
		{"regular member cannot manage another member agent", "member", identity.ResourceAgent, "agent_owner", app.ErrorKindForbidden, false},
		{"viewer cannot manage own agent (missing capability)", "viewer", identity.ResourceAgent, "agent_viewer", app.ErrorKindForbidden, false},
		{"collaborator with edit grant cannot manage", "collab", identity.ResourceAgent, "agent_collab", app.ErrorKindForbidden, false},
		{"removed member cannot manage", "removed", identity.ResourceAgent, "agent_member", app.ErrorKindForbidden, false},
		{"outsider non-member cannot manage", "outsider", identity.ResourceAgent, "agent_member", app.ErrorKindForbidden, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actor := actors[tc.actorKey]
			title := tc.name
			_ = title

			// ListCollaborators is manager-only; check its typed outcome.
			_, err := svc.ListCollaborators(ctx, actor, tc.resourceTyp, tc.resourceID)
			if tc.wantErr != "" {
				requireErrorKind(t, err, tc.wantErr)
			} else if err != nil {
				t.Fatalf("ListCollaborators unexpected error: %v", err)
			}

			// SetGeneralAccess uses the same manage matrix with its own message.
			level := identity.AccessView
			if tc.resourceTyp == identity.ResourceKnowledgeBase {
				level = identity.AccessUse
			}
			_, err = svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{
				ResourceType: tc.resourceTyp,
				ResourceID:   tc.resourceID,
				AccessLevel:  &level,
			})
			if tc.wantErr != "" {
				requireErrorKind(t, err, tc.wantErr)
			} else if err != nil {
				t.Fatalf("SetGeneralAccess unexpected error: %v", err)
			}

			// GetGeneralAccess reports the same authority through canManage.
			general, err := svc.GetGeneralAccess(ctx, actor, tc.resourceTyp, tc.resourceID)
			if err != nil {
				t.Fatalf("GetGeneralAccess unexpected error: %v", err)
			}
			if general.CanManage != tc.wantManage {
				t.Fatalf("canManage = %v, want %v", general.CanManage, tc.wantManage)
			}
		})
	}
}

func TestInternalErrorHidesStoreDetails(t *testing.T) {
	// A nil *sql.DB makes the store return ErrNilDB; the app must expose a
	// generic internal error message while keeping the cause for logs.
	svc := app.NewResourcePermissionService((*sql.DB)(nil))
	ctx := testContext(t)
	actor := app.ActorContext{
		UserID:          "user_owner",
		WorkspaceID:     "ws_1",
		Membership:      identity.WorkspaceMembership{State: identity.MembershipStateActive, RawRole: "owner", IsPrimaryOwner: true},
		PermissionCodes: identity.WorkspaceRolePermissionCodes(identity.WorkspaceRoleOwner),
	}
	_, err := svc.GetGeneralAccess(ctx, actor, identity.ResourceAgent, "agent_1")
	appErr := requireErrorKind(t, err, app.ErrorKindInternal)
	if appErr.Message() != "internal error" {
		t.Fatalf("message = %q, want generic internal error", appErr.Message())
	}
	if appErr.Unwrap() == nil {
		t.Fatal("internal error must keep an unwrap-able cause for logs")
	}
}
