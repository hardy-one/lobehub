package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireFileUsage(t *testing.T, s *store.KnowledgeBaseStore, id string, want int64) {
	t.Helper()
	got, err := s.CountFileUsage(testContext(t), id)
	if err != nil {
		t.Fatalf("CountFileUsage(%q) error: %v", id, err)
	}
	if got != want {
		t.Fatalf("CountFileUsage(%q) = %d, want %d", id, got, want)
	}
}

func requireForeignLinkedRows(t *testing.T, s *store.KnowledgeBaseStore, id string, want bool) {
	t.Helper()
	got, err := s.HasForeignLinkedRows(testContext(t), id)
	if err != nil {
		t.Fatalf("HasForeignLinkedRows(%q) error: %v", id, err)
	}
	if got != want {
		t.Fatalf("HasForeignLinkedRows(%q) = %v, want %v", id, got, want)
	}
}

func requireExclusiveFileIDs(
	t *testing.T,
	s *store.KnowledgeBaseStore,
	knowledgeBaseID string,
	want []string,
) {
	t.Helper()
	got, err := s.FindExclusiveFileIDs(testContext(t), knowledgeBaseID)
	if err != nil {
		t.Fatalf("FindExclusiveFileIDs(%q) error: %v", knowledgeBaseID, err)
	}
	slices.Sort(got)
	expected := slices.Clone(want)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Fatalf("FindExclusiveFileIDs(%q) = %v, want %v", knowledgeBaseID, got, expected)
	}
}

func TestKnowledgeBaseStoreCountFileUsage(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_personal", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_empty", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	insertFileRow(t, fileFixture{ID: "f_a", UserID: "alice", Size: 120})
	insertFileRow(t, fileFixture{ID: "f_b", UserID: "alice", Size: 80})
	insertFileRow(t, fileFixture{
		ID: "f_trashed", UserID: "alice", Size: 30, IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob", UserID: "bob", Size: 500, WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws1_other", UserID: "bob", Size: 40, WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws2", UserID: "alice", Size: 1000, WorkspaceID: ptr("ws_2"),
	})

	insertKnowledgeBaseFile(t, "kb_personal", "f_a", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_personal", "f_b", "alice", nil)
	// The join does not filter files.is_deleted; a scoped link to a trashed
	// file still contributes its size, matching the baseline.
	insertKnowledgeBaseFile(t, "kb_personal", "f_trashed", "alice", nil)
	// A link owned by another user is outside personal scope.
	insertKnowledgeBaseFile(t, "kb_personal", "f_bob", "bob", nil)
	// Scope is applied to the link row, not the joined file row.
	insertKnowledgeBaseFile(t, "kb_personal", "f_ws1_other", "alice", nil)

	insertKnowledgeBaseFile(t, "kb_ws1", "f_bob", "alice", ptr("ws_1"))
	// Workspace scope ignores the link creator: every link in the workspace
	// counts.
	insertKnowledgeBaseFile(t, "kb_ws1", "f_ws1_other", "bob", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1", "f_ws2", "alice", ptr("ws_2"))

	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice",
	})
	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob",
	})
	aliceWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	aliceWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_2"),
	})

	requireFileUsage(t, alicePersonal, "kb_personal", 270) // 120 + 80 + 30 + 40
	requireFileUsage(t, bobPersonal, "kb_personal", 500)   // bob's own link
	requireFileUsage(t, aliceWS1, "kb_ws1", 540)           // 500 + 40
	requireFileUsage(t, bobWS1, "kb_ws1", 540)             // workspace ignores creator
	requireFileUsage(t, aliceWS2, "kb_ws1", 1000)
	requireFileUsage(t, aliceWS1, "kb_personal", 0)
	requireFileUsage(t, alicePersonal, "kb_empty", 0)
	requireFileUsage(t, aliceWS1, "kb_empty", 0)
	requireFileUsage(t, alicePersonal, "kb_missing", 0)
	requireFileUsage(t, alicePersonal, "' OR '1'='1", 0)
	requireFileUsage(t, alicePersonal, "", 0)
}

func TestKnowledgeBaseStoreHasForeignLinkedRows(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_own", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_foreign_file", UserID: "alice",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_foreign_doc_kb", UserID: "alice",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_foreign_doc_file", UserID: "alice",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_own_doc", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_unscoped", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_cross_workspace_own", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_trashed_file", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_no_links", UserID: "alice"})

	insertFileRow(t, fileFixture{ID: "f_kb_own", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_kb_foreign_file", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", WorkspaceID: ptr("ws_1")})
	insertFileRow(t, fileFixture{ID: "f_kb_doc_kb", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_kb_doc_file", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_kb_own_doc", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_unlinked", UserID: "bob"})
	insertFileRow(t, fileFixture{ID: "f_bob_ws2", UserID: "bob", WorkspaceID: ptr("ws_2")})
	insertFileRow(t, fileFixture{ID: "f_alice_ws2", UserID: "alice", WorkspaceID: ptr("ws_2")})
	insertFileRow(t, fileFixture{ID: "f_kb_trashed_own", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "f_bob_trashed", UserID: "bob", IsDeleted: boolPtr(true),
	})

	insertKnowledgeBaseFile(t, "kb_own", "f_kb_own", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_foreign_file", "f_kb_foreign_file", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_foreign_file", "f_bob", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_foreign_doc_kb", "f_kb_doc_kb", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_foreign_doc_file", "f_kb_doc_file", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_own_doc", "f_kb_own_doc", "alice", nil)
	// The link row lives in ws_1 but points at a file owned by bob in ws_2;
	// the baseline never filters files or links by workspace here.
	insertKnowledgeBaseFile(t, "kb_unscoped", "f_bob_ws2", "alice", ptr("ws_1"))
	// An own file from another workspace is not foreign.
	insertKnowledgeBaseFile(t, "kb_cross_workspace_own", "f_alice_ws2", "alice", ptr("ws_2"))
	insertKnowledgeBaseFile(t, "kb_trashed_file", "f_kb_trashed_own", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_trashed_file", "f_bob_trashed", "alice", nil)

	// Own rows only, including own documents attached via knowledge_base_id
	// and via a linked file.
	insertDocument(t, documentFixture{
		ID: "doc_own_kb", UserID: "alice", KnowledgeBaseID: "kb_own",
	})
	insertDocument(t, documentFixture{
		ID: "doc_own_file", UserID: "alice", FileID: "f_kb_own",
	})
	insertDocument(t, documentFixture{
		ID: "doc_own_doc", UserID: "alice", KnowledgeBaseID: "kb_own_doc",
	})
	// Unrelated foreign document does not attach to any of the KBs.
	insertDocument(t, documentFixture{
		ID: "doc_bob_unrelated", UserID: "bob", FileID: "f_unlinked",
	})

	// A trashed foreign document attached through knowledge_base_id still
	// counts (no soft-delete filter).
	insertDocument(t, documentFixture{
		ID: "doc_bob_by_kb", UserID: "bob", KnowledgeBaseID: "kb_foreign_doc_kb",
		WorkspaceID: ptr("ws_2"), IsDeleted: boolPtr(true),
	})
	// A foreign document attached only through a linked file_id still counts.
	insertDocument(t, documentFixture{
		ID: "doc_bob_by_file", UserID: "bob", FileID: "f_kb_doc_file",
		WorkspaceID: ptr("ws_2"),
	})

	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice",
	})
	requireForeignLinkedRows(t, alice, "kb_own", false)
	requireForeignLinkedRows(t, alice, "kb_foreign_file", true)
	requireForeignLinkedRows(t, alice, "kb_foreign_doc_kb", true)
	requireForeignLinkedRows(t, alice, "kb_foreign_doc_file", true)
	requireForeignLinkedRows(t, alice, "kb_own_doc", false)
	requireForeignLinkedRows(t, alice, "kb_unscoped", true)
	requireForeignLinkedRows(t, alice, "kb_cross_workspace_own", false)
	requireForeignLinkedRows(t, alice, "kb_trashed_file", true)
	requireForeignLinkedRows(t, alice, "kb_no_links", false)
	requireForeignLinkedRows(t, alice, "kb_missing", false)
	requireForeignLinkedRows(t, alice, "", false)

	// The caller is the reference owner: alice's linked file is foreign to bob.
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	requireForeignLinkedRows(t, bob, "kb_own", true)

	aliceWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	requireForeignLinkedRows(t, aliceWS1, "kb_foreign_file", true)
}

func TestKnowledgeBaseStoreFindExclusiveFileIDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb1", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb2", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_empty", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_only1", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_shared", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_only2", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_unlinked", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_bob_link", UserID: "bob"})

	insertKnowledgeBaseFile(t, "kb1", "f_only1", "alice", nil)
	insertKnowledgeBaseFile(t, "kb1", "f_shared", "alice", nil)
	insertKnowledgeBaseFile(t, "kb2", "f_shared", "alice", nil)
	insertKnowledgeBaseFile(t, "kb2", "f_only2", "alice", nil)
	// Out of alice's personal scope, counted only for bob.
	insertKnowledgeBaseFile(t, "kb1", "f_bob_link", "bob", nil)

	// Documents mirror a file_id but only knowledge_base_files participates in
	// exclusivity, matching the baseline.
	insertDocument(t, documentFixture{
		ID: "doc_page_1", UserID: "alice", KnowledgeBaseID: "kb1", FileID: "f_only1",
	})
	insertDocument(t, documentFixture{
		ID: "doc_unlinked", UserID: "alice", KnowledgeBaseID: "kb1", FileID: "f_unlinked",
	})

	// Workspace cases.
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_a", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws1_b", UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2", UserID: "bob", WorkspaceID: ptr("ws_2"),
	})
	insertFileRow(t, fileFixture{ID: "f_ws_only_a", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertFileRow(t, fileFixture{ID: "f_ws_shared", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertFileRow(t, fileFixture{ID: "f_ws_cross", UserID: "alice", WorkspaceID: ptr("ws_1")})

	insertKnowledgeBaseFile(t, "kb_ws1_a", "f_ws_only_a", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1_a", "f_ws_shared", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1_b", "f_ws_shared", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws1_a", "f_ws_cross", "alice", ptr("ws_1"))
	insertKnowledgeBaseFile(t, "kb_ws2", "f_ws_cross", "alice", ptr("ws_2"))

	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice",
	})
	requireExclusiveFileIDs(t, alicePersonal, "kb1", []string{"f_only1"})
	requireExclusiveFileIDs(t, alicePersonal, "kb2", []string{"f_only2"})
	requireExclusiveFileIDs(t, alicePersonal, "kb_empty", nil)
	requireExclusiveFileIDs(t, alicePersonal, "kb_missing", nil)
	requireExclusiveFileIDs(t, alicePersonal, "", nil)

	// On bob's side, only bob's link is in scope, so the shared kb1 link set
	// collapses to bob's single file. This follows the baseline scope filter.
	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob",
	})
	requireExclusiveFileIDs(t, bobPersonal, "kb1", []string{"f_bob_link"})

	aliceWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	requireExclusiveFileIDs(
		t, aliceWS1, "kb_ws1_a", []string{"f_ws_cross", "f_ws_only_a"},
	)
	requireExclusiveFileIDs(t, aliceWS1, "kb_ws1_b", nil)
	requireExclusiveFileIDs(t, aliceWS1, "kb1", nil) // personal links are out of scope

	aliceWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_2"),
	})
	requireExclusiveFileIDs(t, aliceWS2, "kb_ws2", []string{"f_ws_cross"})
	requireExclusiveFileIDs(t, aliceWS2, "kb_ws1_a", nil)
}

func TestKnowledgeBaseStoreContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_cancel", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_cancel", UserID: "alice", Size: 10})
	insertKnowledgeBaseFile(t, "kb_cancel", "f_cancel", "alice", nil)

	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	checkCanceled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s canceled error = %v, want context.Canceled", name, err)
		}
	}

	_, err := s.FindByID(canceled, "kb_cancel")
	checkCanceled("FindByID", err)
	_, err = s.Query(canceled, store.KnowledgeBaseQueryOptions{})
	checkCanceled("Query", err)
	_, err = s.CountFileUsage(canceled, "kb_cancel")
	checkCanceled("CountFileUsage", err)
	_, err = s.HasForeignLinkedRows(canceled, "kb_cancel")
	checkCanceled("HasForeignLinkedRows", err)
	_, err = s.FindExclusiveFileIDs(canceled, "kb_cancel")
	checkCanceled("FindExclusiveFileIDs", err)
}
