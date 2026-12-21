package wiring_test

import (
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func TestDocumentViewAccessResolverAndRestrictedIDsWithRealPG(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "bob", "dave", "removed", "outsider", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)
	insertWorkspaceMemberForTest(t, "ws_1", "dave", "viewer", false)
	insertWorkspaceMemberForTest(t, "ws_1", "removed", "member", true)
	insertWorkspaceMemberForTest(t, "ws_2", "carol", "owner", false)

	insertDocument(t, documentFixture{
		ID: "docs_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		Title: "Public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_private_alice", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		Title: "Alice private",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws2_public", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		Title: "WS2",
	})
	insertDocument(t, documentFixture{
		ID: "docs_personal_alice", UserID: "alice", Visibility: "private", Title: "Personal",
	})
	insertDocument(t, documentFixture{
		ID: "docs_trashed", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		IsDeleted: boolPtr(true),
	})

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_open", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted_a", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_restricted_b", UserID: "bob", WorkspaceID: "ws_1", Visibility: "public",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_private_use", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_a", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_b", "use", "", "bob")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_private_use", "use", "", "alice")
	insertResourcePermissionFixture(t, "ws_1", "knowledgeBase", "kb_restricted_a", "edit", "dave", "alice")

	ctx := testContext(t)
	resolver := wiring.NewDocumentViewAccessResolver(testDB)
	access := wiring.NewKnowledgeBaseAccess(testDB)
	actorFor := func(userID, workspaceID string) app.Actor {
		return app.Actor{UserID: userID, WorkspaceID: workspaceID}
	}

	cases := []struct {
		name     string
		actor    app.Actor
		document string
		want     wiring.DocumentViewAccess
	}{
		{"owner public", actorFor("alice", "ws_1"), "docs_public", wiring.DocumentViewAccessAllowed},
		{"member public", actorFor("bob", "ws_1"), "docs_public", wiring.DocumentViewAccessAllowed},
		{"viewer public", actorFor("dave", "ws_1"), "docs_public", wiring.DocumentViewAccessAllowed},
		{"removed member public", actorFor("removed", "ws_1"), "docs_public", wiring.DocumentViewAccessDenied},
		{"non-member public", actorFor("outsider", "ws_1"), "docs_public", wiring.DocumentViewAccessDenied},
		{"other member private", actorFor("bob", "ws_1"), "docs_private_alice", wiring.DocumentViewAccessDenied},
		{"owner private", actorFor("alice", "ws_1"), "docs_private_alice", wiring.DocumentViewAccessAllowed},
		{"cross workspace", actorFor("alice", "ws_1"), "docs_ws2_public", wiring.DocumentViewAccessNone},
		{"missing", actorFor("alice", "ws_1"), "missing_doc", wiring.DocumentViewAccessNone},
		{"trashed", actorFor("alice", "ws_1"), "docs_trashed", wiring.DocumentViewAccessNone},
		{"workspace on personal", actorFor("alice", "ws_1"), "docs_personal_alice", wiring.DocumentViewAccessNone},
		{"personal owner", actorFor("alice", ""), "docs_personal_alice", wiring.DocumentViewAccessAllowed},
		{"personal non-owner", actorFor("bob", ""), "docs_personal_alice", wiring.DocumentViewAccessNone},
	}
	for _, tc := range cases {
		t.Run("document/"+tc.name, func(t *testing.T) {
			got, err := resolver.ResolveDocumentViewAccess(ctx, tc.actor, tc.document)
			if err != nil {
				t.Fatalf("ResolveDocumentViewAccess: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ResolveDocumentViewAccess = %q, want %q", got, tc.want)
			}
		})
	}

	for name, tc := range map[string]struct {
		actor app.Actor
		want  bool
	}{
		"owner":          {actorFor("alice", "ws_1"), true},
		"member":         {actorFor("bob", "ws_1"), true},
		"viewer":         {actorFor("dave", "ws_1"), true},
		"removed":        {actorFor("removed", "ws_1"), false},
		"outsider":       {actorFor("outsider", "ws_1"), false},
		"personal":       {actorFor("alice", ""), false},
		"other ws owner": {actorFor("carol", "ws_2"), true},
	} {
		t.Run("member/"+name, func(t *testing.T) {
			active, err := resolver.IsActiveWorkspaceMember(ctx, tc.actor)
			if err != nil {
				t.Fatalf("IsActiveWorkspaceMember: %v", err)
			}
			if active != tc.want {
				t.Fatalf("IsActiveWorkspaceMember = %v, want %v", active, tc.want)
			}
		})
	}

	restrictedCases := []struct {
		name  string
		actor app.Actor
		want  []string
	}{
		{"owner curator exempt", actorFor("alice", "ws_1"), nil},
		{"member restricted a", actorFor("bob", "ws_1"), []string{"kb_restricted_a"}},
		{"collaborator edit exempts a", actorFor("dave", "ws_1"), []string{"kb_restricted_b"}},
		{"other workspace none", actorFor("carol", "ws_2"), nil},
		{"personal none", actorFor("bob", ""), nil},
	}
	for _, tc := range restrictedCases {
		t.Run("restricted/"+tc.name, func(t *testing.T) {
			got, err := access.RestrictedKnowledgeBaseIDs(ctx, tc.actor)
			if err != nil {
				t.Fatalf("RestrictedKnowledgeBaseIDs: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("RestrictedKnowledgeBaseIDs = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("RestrictedKnowledgeBaseIDs = %v, want %v", got, tc.want)
				}
			}
		})
	}

	// Nil receiver / nil database / canceled context keep existing contracts.
	if _, err := wiring.NewDocumentViewAccessResolver(nil).
		ResolveDocumentViewAccess(ctx, actorFor("alice", "ws_1"), "docs_public"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db resolver error = %v", err)
	}
	if _, err := wiring.NewKnowledgeBaseAccess(nil).
		RestrictedKnowledgeBaseIDs(ctx, actorFor("alice", "ws_1")); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db access error = %v", err)
	}
}
