package store_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireDocument(t *testing.T, s *store.DocumentStore, id string) *store.DocumentRecord {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindByID(%q) = nil, want document", id)
	}
	return rec
}

func requireNoDocument(t *testing.T, s *store.DocumentStore, id string) {
	t.Helper()
	rec, err := s.FindByID(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByID(%q) error: %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindByID(%q) = %+v, want nil", id, rec)
	}
}

func TestDocumentStorePersonalScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	insertDocument(t, documentFixture{
		ID: "alice_personal_public", UserID: "alice", Visibility: "public",
		Title: "Public page", Filename: "public.md",
		Metadata: map[string]any{"source": "upload"},
	})
	insertDocument(t, documentFixture{
		ID: "alice_personal_private", UserID: "alice", Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "alice_personal_deleted_false", UserID: "alice", IsDeleted: boolPtr(false),
	})
	insertDocument(t, documentFixture{
		ID: "alice_personal_deleted_null", UserID: "alice", IsDeleted: nil,
	})
	insertDocument(t, documentFixture{
		ID: "bob_personal", UserID: "bob",
	})
	insertDocument(t, documentFixture{
		ID: "alice_workspace", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	rec := requireDocument(t, alice, "alice_personal_public")
	if rec.UserID != "alice" || rec.WorkspaceID != "" {
		t.Fatalf("unexpected ownership: %+v", rec)
	}
	if rec.Title != "Public page" || rec.Filename != "public.md" {
		t.Fatalf("unexpected title/filename: %+v", rec)
	}
	if rec.Metadata["source"] != "upload" {
		t.Fatalf("metadata = %#v, want source=upload", rec.Metadata)
	}
	if rec.SoftDeleted || rec.DeletedAt != nil {
		t.Fatalf("live row marked deleted: %+v", rec)
	}
	if rec.CreatedAt.IsZero() || rec.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not populated: %+v", rec)
	}

	requireDocument(t, alice, "alice_personal_private")
	requireDocument(t, alice, "alice_personal_deleted_false")
	requireDocument(t, alice, "alice_personal_deleted_null")
	requireNoDocument(t, alice, "bob_personal")
	requireNoDocument(t, alice, "alice_workspace")
	requireNoDocument(t, alice, "missing")

	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	requireDocument(t, bob, "bob_personal")
	requireNoDocument(t, bob, "alice_personal_public")

	// baseline normalizeWorkspaceId: blank workspace falls back to personal.
	blankWorkspace := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("   "),
	})
	requireDocument(t, blankWorkspace, "alice_personal_public")
	requireNoDocument(t, blankWorkspace, "alice_workspace")

	// non-blank workspace ids are trimmed like normalizeWorkspaceId.
	trimmedWorkspace := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("  ws_1  "),
	})
	requireDocument(t, trimmedWorkspace, "alice_workspace")
	requireNoDocument(t, trimmedWorkspace, "alice_personal_public")
}

func TestDocumentStoreWorkspaceScopeMatrix(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertDocument(t, documentFixture{ID: "personal_alice", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws1_alice_owner", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "owner"})
	insertDocument(t, documentFixture{ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws1_bob_owner", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "owner"})
	insertDocument(t, documentFixture{ID: "ws1_live_false", UserID: "bob", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(false)})
	insertDocument(t, documentFixture{ID: "ws1_deleted", UserID: "bob", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{ID: "ws1_alice_private_deleted", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "ws2_alice_public", UserID: "alice", WorkspaceID: ptr("ws_2"), Visibility: "public"})

	allIDs := []string{
		"personal_alice",
		"ws1_alice_public", "ws1_alice_private", "ws1_alice_owner",
		"ws1_bob_public", "ws1_bob_private", "ws1_bob_owner",
		"ws1_live_false", "ws1_deleted", "ws1_alice_private_deleted",
		"ws2_carol_public", "ws2_alice_public",
	}

	standardAlice := map[string]bool{
		"ws1_alice_public": true, "ws1_alice_private": true, "ws1_alice_owner": true,
		"ws1_bob_public": true, "ws1_live_false": true,
	}
	standardBob := map[string]bool{
		"ws1_alice_public": true, "ws1_bob_public": true, "ws1_bob_private": true,
		"ws1_bob_owner": true, "ws1_live_false": true,
	}
	publicAgentAlice := map[string]bool{
		"ws1_alice_public": true, "ws1_bob_public": true, "ws1_live_false": true,
	}
	carolWS2 := map[string]bool{
		"ws2_carol_public": true, "ws2_alice_public": true,
	}
	aliceWS2 := map[string]bool{
		"ws2_carol_public": true, "ws2_alice_public": true,
	}

	cases := []struct {
		name    string
		opts    store.DocumentStoreOptions
		visible map[string]bool
	}{
		{
			name:    "alice workspace standard",
			opts:    store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")},
			visible: standardAlice,
		},
		{
			name: "explicit private caller keeps standard filter",
			opts: store.DocumentStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPrivate,
			},
			visible: standardAlice,
		},
		{
			name:    "bob workspace standard",
			opts:    store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")},
			visible: standardBob,
		},
		{
			name: "public caller agent hides creator-private rows",
			opts: store.DocumentStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPublic,
			},
			visible: publicAgentAlice,
		},
		{
			name:    "carol in ws_2",
			opts:    store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")},
			visible: carolWS2,
		},
		{
			name:    "alice in ws_2 sees public rows only in ws_2",
			opts:    store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_2")},
			visible: aliceWS2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := store.NewDocumentStore(testDB, tc.opts)
			for _, id := range allIDs {
				rec, err := s.FindByID(testContext(t), id)
				if err != nil {
					t.Fatalf("FindByID(%q): %v", id, err)
				}
				want := tc.visible[id]
				if (rec != nil) != want {
					t.Errorf("FindByID(%q) found=%v, want %v (rec=%+v)", id, rec != nil, want, rec)
				}
			}
		})
	}
}

func TestDocumentStoreNullVisibilityTreatedAsPublic(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	// The baseline buildScopeWhere treats NULL visibility as public for
	// pre-column rows. db/schema.sql declares visibility NOT NULL, so relax the
	// constraint temporarily in the throwaway test database.
	execSQL(t, `ALTER TABLE documents ALTER COLUMN visibility DROP NOT NULL`)
	defer func() {
		execSQL(t, `UPDATE documents SET visibility = 'public' WHERE visibility IS NULL`)
		execSQL(t, `ALTER TABLE documents ALTER COLUMN visibility SET NOT NULL`)
	}()

	insertDocument(t, documentFixture{ID: "null_visibility", UserID: "alice", WorkspaceID: ptr("ws_1")})
	execSQL(t, `UPDATE documents SET visibility = NULL WHERE id = 'null_visibility'`)

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")})
	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})

	requireDocument(t, alice, "null_visibility")
	requireDocument(t, bob, "null_visibility")
	requireDocument(t, publicAgent, "null_visibility")
}

func TestDocumentStoreTrashSemantics(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	deletedAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)

	insertDocument(t, documentFixture{ID: "live_null", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{
		ID: "live_false", UserID: "alice", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(false),
	})
	insertDocument(t, documentFixture{
		ID: "trashed_true", UserID: "alice", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	// is_deleted IS NOT TRUE is the baseline predicate; deleted_at alone does
	// not hide a row.
	insertDocument(t, documentFixture{
		ID: "deleted_at_without_flag", UserID: "alice", WorkspaceID: ptr("ws_1"),
		DeletedAt: &deletedAt,
	})
	insertDocument(t, documentFixture{
		ID: "bob_trashed", UserID: "bob", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertDocument(t, documentFixture{
		ID: "alice_private_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertDocument(t, documentFixture{
		ID: "personal_trashed", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	requireDocument(t, alice, "live_null")
	requireDocument(t, alice, "live_false")
	requireDocument(t, alice, "deleted_at_without_flag")
	requireNoDocument(t, alice, "trashed_true")

	withTrashed := requireDocumentWithTrashed(t, alice, "trashed_true")
	if !withTrashed.SoftDeleted || withTrashed.DeletedAt == nil || !withTrashed.DeletedAt.Equal(deletedAt) {
		t.Fatalf("trashed row fields = %+v", withTrashed)
	}
	live := requireDocumentWithTrashed(t, alice, "live_null")
	if live.SoftDeleted || live.DeletedAt != nil {
		t.Fatalf("live row marked trashed via FindByIDWithTrashed: %+v", live)
	}
	requireNoDocumentWithTrashed(t, alice, "missing")

	// IncludeTrashed makes FindByID see trashed rows but never widens scope.
	recycle := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	rec := requireDocument(t, recycle, "trashed_true")
	if !rec.SoftDeleted {
		t.Fatalf("IncludeTrashed row soft-deleted = false: %+v", rec)
	}
	requireDocument(t, recycle, "alice_private_trashed")
	requireDocument(t, recycle, "bob_trashed")

	bobRecycle := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	requireDocument(t, bobRecycle, "bob_trashed")
	requireNoDocument(t, bobRecycle, "alice_private_trashed")

	publicAgentRecycle := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	requireDocument(t, publicAgentRecycle, "bob_trashed")
	requireNoDocument(t, publicAgentRecycle, "alice_private_trashed")

	// FindByIDWithTrashed always includes trashed rows even when the store
	// option is false, and keeps visibility scoping.
	requireNoDocumentWithTrashed(t, bobRecycle, "alice_private_trashed")

	alicePersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	requireNoDocument(t, alicePersonal, "personal_trashed")
	requireDocumentWithTrashed(t, alicePersonal, "personal_trashed")
}

func requireDocumentWithTrashed(t *testing.T, s *store.DocumentStore, id string) *store.DocumentRecord {
	t.Helper()
	rec, err := s.FindByIDWithTrashed(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByIDWithTrashed(%q): %v", id, err)
	}
	if rec == nil {
		t.Fatalf("FindByIDWithTrashed(%q) = nil, want document", id)
	}
	return rec
}

func requireNoDocumentWithTrashed(t *testing.T, s *store.DocumentStore, id string) {
	t.Helper()
	rec, err := s.FindByIDWithTrashed(testContext(t), id)
	if err != nil {
		t.Fatalf("FindByIDWithTrashed(%q): %v", id, err)
	}
	if rec != nil {
		t.Fatalf("FindByIDWithTrashed(%q) = %+v, want nil", id, rec)
	}
}

func TestDocumentStoreOrdinaryAccessScopeAndAgentShareProvenance(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	shareMetadata := map[string]any{
		"agentShare": map[string]any{
			"shareId":       "share_1",
			"topicId":       "topic_1",
			"visitorUserId": "visitor_1",
		},
	}
	insertFile(t, "file_plain", "alice", nil)
	insertFile(t, "file_other", "alice", map[string]any{"source": "upload"})
	insertFile(t, "file_share", "alice", shareMetadata)
	insertFile(t, "file_share_null", "alice", map[string]any{"agentShare": nil})
	insertFile(t, "file_share_false", "alice", map[string]any{"agentShare": false})
	insertFile(t, "file_bob_share", "bob", shareMetadata)

	insertDocument(t, documentFixture{ID: "meta_nil", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{
		ID: "meta_object", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"source": "upload"},
	})
	insertDocument(t, documentFixture{
		ID: "meta_agent_share", UserID: "alice", WorkspaceID: ptr("ws_1"), Metadata: shareMetadata,
	})
	insertDocument(t, documentFixture{
		ID: "meta_agent_share_null", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": nil},
	})
	insertDocument(t, documentFixture{
		ID: "meta_agent_share_false", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": false},
	})
	insertDocument(t, documentFixture{
		ID: "meta_nested", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"nested": map[string]any{"agentShare": map[string]any{"shareId": "x"}}},
	})
	insertDocument(t, documentFixture{
		ID: "meta_json_null", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: json.RawMessage("null"),
	})
	insertDocument(t, documentFixture{
		ID: "file_plain_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_plain",
	})
	insertDocument(t, documentFixture{
		ID: "file_other_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_other",
	})
	insertDocument(t, documentFixture{
		ID: "file_share_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_share",
	})
	insertDocument(t, documentFixture{
		ID: "file_share_null_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_share_null",
	})
	insertDocument(t, documentFixture{
		ID: "file_share_false_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_share_false",
	})
	insertDocument(t, documentFixture{
		ID: "file_bob_share_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), FileID: "file_bob_share",
	})
	insertDocument(t, documentFixture{
		ID: "personal_share_doc", UserID: "alice", Metadata: shareMetadata,
	})
	insertDocument(t, documentFixture{
		ID: "personal_object_doc", UserID: "alice", Metadata: map[string]any{"source": "upload"},
	})
	insertDocument(t, documentFixture{
		ID: "trashed_share_doc", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: shareMetadata, IsDeleted: boolPtr(true),
	})

	allIDs := []string{
		"meta_nil", "meta_object", "meta_agent_share", "meta_agent_share_null",
		"meta_agent_share_false", "meta_nested", "meta_json_null",
		"file_plain_doc", "file_other_doc", "file_share_doc", "file_share_null_doc",
		"file_share_false_doc", "file_bob_share_doc", "personal_share_doc",
		"trashed_share_doc",
	}
	visible := map[string]bool{
		"meta_nil": true, "meta_object": true, "meta_nested": true, "meta_json_null": true,
		"file_plain_doc": true, "file_other_doc": true,
	}

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	for _, id := range allIDs {
		requireFound := visible[id]
		rec, err := alice.FindByID(testContext(t), id)
		if err != nil {
			t.Fatalf("FindByID(%q): %v", id, err)
		}
		if (rec != nil) != requireFound {
			t.Errorf("FindByID(%q) found=%v, want %v", id, rec != nil, requireFound)
		}
	}

	// Access scope applies in personal mode too.
	alicePersonal := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	requireNoDocument(t, alicePersonal, "personal_share_doc")
	requireDocument(t, alicePersonal, "personal_object_doc")

	// IncludeTrashed never bypasses agent-share provenance.
	aliceRecycle := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	requireNoDocument(t, aliceRecycle, "trashed_share_doc")
	requireNoDocument(t, aliceRecycle, "meta_agent_share")
	requireNoDocument(t, aliceRecycle, "file_share_doc")
}

func TestDocumentStoreFindByIDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{ID: "doc_a", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "doc_b", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "doc_c", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{
		ID: "bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "share_doc", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{
		ID: "deleted_doc", UserID: "alice", WorkspaceID: ptr("ws_1"), IsDeleted: boolPtr(true),
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	empty, err := alice.FindByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("FindByIDs(nil) = (%v, %v), want empty/nil", empty, err)
	}
	empty, err = alice.FindByIDs(ctx, []string{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("FindByIDs([]) = (%v, %v), want empty/nil", empty, err)
	}

	// Input order is preserved and duplicates collapse to one row.
	ids := []string{"doc_c", "missing", "share_doc", "doc_a", "doc_c", "deleted_doc", "bob_private", "doc_b"}
	got, err := alice.FindByIDs(ctx, ids)
	if err != nil {
		t.Fatalf("FindByIDs: %v", err)
	}
	gotIDs := make([]string, len(got))
	for i, rec := range got {
		gotIDs[i] = rec.ID
	}
	wantIDs := []string{"doc_c", "doc_a", "doc_b"}
	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("FindByIDs ids = %v, want %v", gotIDs, wantIDs)
	}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Fatalf("FindByIDs ids = %v, want %v", gotIDs, wantIDs)
		}
	}

	recycle := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), IncludeTrashed: true,
	})
	got, err = recycle.FindByIDs(ctx, []string{"deleted_doc", "doc_a"})
	if err != nil {
		t.Fatalf("FindByIDs with trash: %v", err)
	}
	if len(got) != 2 || got[0].ID != "deleted_doc" || got[1].ID != "doc_a" {
		t.Fatalf("FindByIDs with trash = %+v", got)
	}
	if !got[0].SoftDeleted {
		t.Fatalf("deleted_doc SoftDeleted = false")
	}

	// An empty input must not touch the database: a closed pool succeeds for
	// empty input and fails once the query would run.
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open closed-pool probe db: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close probe db: %v", err)
	}
	closedStore := store.NewDocumentStore(closedDB, store.DocumentStoreOptions{UserID: "alice"})
	empty, err = closedStore.FindByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("closed FindByIDs(nil) = (%v, %v), want empty/nil", empty, err)
	}
	if _, err := closedStore.FindByIDs(ctx, []string{"doc_a"}); err == nil {
		t.Fatalf("closed FindByIDs(non-empty) succeeded, want query error")
	}
	if _, err := closedStore.FindByID(ctx, "doc_a"); err == nil {
		t.Fatalf("closed FindByID succeeded, want query error")
	}
}

func TestDocumentStoreSQLInjectionAndSpecialCharacters(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_' OR '1'='1", "alice")
	insertWorkspace(t, "ws_normal", "alice")

	weirdWorkspace := "ws_' OR '1'='1"
	weirdID := "doc' OR '1'='1"
	insertDocument(t, documentFixture{
		ID: weirdID, UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
		Title: "title'); DROP TABLE documents; --",
	})
	insertDocument(t, documentFixture{
		ID: "normal_doc", UserID: "bob", WorkspaceID: ptr("ws_normal"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "doc_percent_%", UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})
	insertDocument(t, documentFixture{
		ID: "doc_underscore_", UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})
	insertDocument(t, documentFixture{
		ID: "doc unicode üñï 文档", UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})
	insertDocument(t, documentFixture{
		ID: "doc_newline\nvalue", UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})
	insertDocument(t, documentFixture{
		ID: "doc_$1", UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})

	ctx := testContext(t)
	weirdStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr(weirdWorkspace),
	})

	rec := requireDocument(t, weirdStore, weirdID)
	if rec.Title != "title'); DROP TABLE documents; --" {
		t.Fatalf("title = %q", rec.Title)
	}
	if rec.WorkspaceID != weirdWorkspace {
		t.Fatalf("workspace id = %q", rec.WorkspaceID)
	}

	for _, id := range []string{
		"doc_percent_%", "doc_underscore_", "doc unicode üñï 文档", "doc_newline\nvalue", "doc_$1",
	} {
		requireDocument(t, weirdStore, id)
	}
	requireNoDocument(t, weirdStore, "abc")
	requireNoDocument(t, weirdStore, "' OR '1'='1")
	requireNoDocument(t, weirdStore, "normal_doc")

	// Injection payloads in the workspace option stay bound parameters.
	injectionWorkspace := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("' OR '1'='1"),
	})
	requireNoDocument(t, injectionWorkspace, "normal_doc")

	normalStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_normal"),
	})
	requireDocument(t, normalStore, "normal_doc")
	requireNoDocument(t, normalStore, weirdID)

	payloadIDs, err := weirdStore.FindByIDs(ctx, []string{"' OR '1'='1", "doc' OR '1'='1 --", "$1"})
	if err != nil {
		t.Fatalf("FindByIDs injection payload: %v", err)
	}
	if len(payloadIDs) != 0 {
		t.Fatalf("FindByIDs injection returned rows: %+v", payloadIDs)
	}

	var count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM documents`).Scan(&count); err != nil {
		t.Fatalf("documents table unreadable after injection probes: %v", err)
	}
	if count != 7 {
		t.Fatalf("documents count = %d, want 7", count)
	}
}

func TestDocumentStoreNilDBAndErrors(t *testing.T) {
	ctx := testContext(t)

	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).FindByID(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByID error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).FindByIDs(ctx, []string{"x"}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByIDs error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).IsAncestorOf(ctx, "a", "b"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db IsAncestorOf error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"}).IsFileOnParentChain(ctx, "f", "b"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db IsFileOnParentChain error = %v, want ErrNilDB", err)
	}

	var nilStore *store.DocumentStore
	if _, err := nilStore.FindByID(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByID error = %v", err)
	}
	if _, err := nilStore.FindByIDs(ctx, nil); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByIDs(nil) error = %v", err)
	}

	lookup := store.NewDocumentParentLookup(nil)
	if _, err := lookup.FindByID(ctx, "x"); !errors.Is(err, store.ErrNilDocumentStore) {
		t.Fatalf("nil lookup FindByID error = %v, want ErrNilDocumentStore", err)
	}
	if _, err := lookup.IsAncestorOf(ctx, "a", "b"); !errors.Is(err, store.ErrNilDocumentStore) {
		t.Fatalf("nil lookup IsAncestorOf error = %v, want ErrNilDocumentStore", err)
	}
}
