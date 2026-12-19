package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicStoreScopeIsolationPersonalAndWorkspace(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	deletedAt := at.Add(time.Hour)
	visitor := ptr("visitor-1")

	rows := []topicFixture{
		{ID: "alice_personal", UserID: "alice", Title: ptr("alice personal"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_personal_private", UserID: "alice", Title: ptr("alice personal private"), Favorite: boolPtr(false), Visibility: ptr("private"), CreatedAt: at},
		{ID: "bob_personal", UserID: "bob", Title: ptr("bob personal"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "carol_personal", UserID: "carol", Title: ptr("carol personal"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_public", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("alice ws1 public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_private", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("private"), Title: ptr("alice ws1 private"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_nullvis", UserID: "alice", WorkspaceID: ws1, Title: ptr("alice ws1 null visibility"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_owner", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("owner"), Title: ptr("alice ws1 legacy owner"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_ws1_public", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("bob ws1 public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "bob_ws1_private", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("private"), Title: ptr("bob ws1 private"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "carol_ws2_public", UserID: "carol", WorkspaceID: ws2, Visibility: ptr("public"), Title: ptr("carol ws2 public"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_deleted_true", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("deleted true"), Favorite: boolPtr(false), CreatedAt: at, IsDeleted: boolPtr(true), DeletedAt: &deletedAt},
		{ID: "alice_ws1_deleted_false", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("deleted false"), Favorite: boolPtr(false), CreatedAt: at, IsDeleted: boolPtr(false)},
		{ID: "alice_ws1_deleted_at_only", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("deleted_at only"), Favorite: boolPtr(false), CreatedAt: at, DeletedAt: &deletedAt},
		{ID: "alice_personal_visitor", UserID: "alice", SenderID: visitor, Title: ptr("personal visitor"), Favorite: boolPtr(false), CreatedAt: at},
		{ID: "alice_ws1_visitor", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), SenderID: ptr("visitor-2"), Title: ptr("ws1 visitor"), Favorite: boolPtr(false), CreatedAt: at},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	aliceVisitor := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", IncludeShareVisitor: true})
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1})
	bobWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob", WorkspaceID: ws1})
	aliceWSVisitor := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", WorkspaceID: ws1, IncludeShareVisitor: true,
	})
	aliceBlankWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ptr("   ")})
	aliceWS2 := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws2})

	allIDs := make([]string, len(rows))
	for i, row := range rows {
		allIDs[i] = row.ID
	}

	findAll := func(s *store.TopicStore) []string {
		t.Helper()
		records, err := s.FindByIDs(ctx, allIDs)
		if err != nil {
			t.Fatalf("FindByIDs: %v", err)
		}
		return topicIDs(records)
	}
	requireSet := func(label string, got []string, want ...string) {
		t.Helper()
		gotSet := make(map[string]struct{}, len(got))
		for _, id := range got {
			gotSet[id] = struct{}{}
		}
		if len(gotSet) != len(want) {
			t.Fatalf("%s = %v, want set %v", label, got, want)
		}
		for _, id := range want {
			if _, ok := gotSet[id]; !ok {
				t.Fatalf("%s = %v, want set %v", label, got, want)
			}
		}
	}

	requireSet("alice personal", findAll(alice),
		"alice_personal", "alice_personal_private")
	requireSet("alice personal include visitor", findAll(aliceVisitor),
		"alice_personal", "alice_personal_private", "alice_personal_visitor")
	requireSet("bob personal", findAll(bob), "bob_personal")
	requireSet("alice workspace ws1", findAll(aliceWS),
		"alice_ws1_public", "alice_ws1_private", "alice_ws1_nullvis",
		"alice_ws1_owner", "bob_ws1_public", "alice_ws1_deleted_false",
		"alice_ws1_deleted_at_only")
	requireSet("bob workspace ws1", findAll(bobWS),
		"alice_ws1_public", "alice_ws1_nullvis",
		"bob_ws1_public", "bob_ws1_private", "alice_ws1_deleted_false",
		"alice_ws1_deleted_at_only")
	requireSet("alice workspace ws1 include visitor", findAll(aliceWSVisitor),
		"alice_ws1_public", "alice_ws1_private", "alice_ws1_nullvis",
		"alice_ws1_owner", "bob_ws1_public", "alice_ws1_deleted_false",
		"alice_ws1_deleted_at_only", "alice_ws1_visitor")
	requireSet("alice blank workspace = personal", findAll(aliceBlankWS),
		"alice_personal", "alice_personal_private")
	requireSet("alice workspace ws2", findAll(aliceWS2), "carol_ws2_public")

	// Personal reads cannot reach workspace rows or other users; workspace
	// reads cannot reach personal rows, another workspace, or another member's
	// private rows.
	cases := []struct {
		name string
		s    *store.TopicStore
		id   string
		want bool
	}{
		{"alice personal own", alice, "alice_personal", true},
		{"alice personal own private", alice, "alice_personal_private", true},
		{"alice personal other user", alice, "bob_personal", false},
		{"alice personal workspace row", alice, "alice_ws1_public", false},
		{"alice personal visitor", alice, "alice_personal_visitor", false},
		{"alice visitor opt-in", aliceVisitor, "alice_personal_visitor", true},
		{"alice workspace public", aliceWS, "alice_ws1_public", true},
		{"alice workspace own private", aliceWS, "alice_ws1_private", true},
		{"alice workspace null visibility", aliceWS, "alice_ws1_nullvis", true},
		{"alice workspace own legacy owner", aliceWS, "alice_ws1_owner", true},
		{"alice workspace teammate public", aliceWS, "bob_ws1_public", true},
		{"alice workspace teammate private", aliceWS, "bob_ws1_private", false},
		{"bob workspace own private", bobWS, "bob_ws1_private", true},
		{"bob workspace teammate private", bobWS, "alice_ws1_private", false},
		{"alice workspace personal row", aliceWS, "alice_personal", false},
		{"alice workspace other workspace", aliceWS, "carol_ws2_public", false},
		{"alice workspace visitor default", aliceWS, "alice_ws1_visitor", false},
		{"alice workspace visitor opt-in", aliceWSVisitor, "alice_ws1_visitor", true},
		{"alice workspace deleted true", aliceWS, "alice_ws1_deleted_true", false},
		{"alice workspace deleted false", aliceWS, "alice_ws1_deleted_false", true},
		{"alice workspace deleted_at only", aliceWS, "alice_ws1_deleted_at_only", true},
	}
	for _, tc := range cases {
		rec, err := tc.s.FindByID(ctx, tc.id)
		if err != nil {
			t.Fatalf("%s: FindByID error %v", tc.name, err)
		}
		if (rec != nil) != tc.want {
			t.Fatalf("%s: FindByID found=%v, want %v", tc.name, rec != nil, tc.want)
		}
	}

	// FindByIDs preserves input order and deduplicates within scope.
	got, err := alice.FindByIDs(ctx, []string{
		"alice_personal_private", "bob_personal", "alice_personal",
		"alice_personal_private", "alice_personal_visitor",
	})
	if err != nil {
		t.Fatalf("FindByIDs ordered: %v", err)
	}
	wantOrder := []string{"alice_personal_private", "alice_personal"}
	if !reflect.DeepEqual(topicIDs(got), wantOrder) {
		t.Fatalf("FindByIDs ordered = %v, want %v", topicIDs(got), wantOrder)
	}
}
