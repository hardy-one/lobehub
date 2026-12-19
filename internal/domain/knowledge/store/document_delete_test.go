package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func documentParentID(t *testing.T, id string) string {
	t.Helper()
	var parent string
	if err := testDB.QueryRowContext(
		context.Background(),
		`SELECT COALESCE(parent_id, '') FROM documents WHERE id = $1`,
		id,
	).Scan(&parent); err != nil {
		t.Fatalf("query parent_id of %q: %v", id, err)
	}
	return parent
}

func TestDocumentStoreDeleteSubtreePersonal(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")

	insertDocument(t, documentFixture{
		ID: "folder", UserID: "alice", FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{ID: "child", UserID: "alice", ParentID: "folder"})
	insertDocument(t, documentFixture{ID: "grandchild", UserID: "alice", ParentID: "child"})
	insertDocument(t, documentFixture{
		ID: "subfolder", UserID: "alice", ParentID: "folder",
		FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{ID: "subfolder_child", UserID: "alice", ParentID: "subfolder"})
	insertDocument(t, documentFixture{ID: "sibling", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "trashed_child", UserID: "alice", ParentID: "folder", IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "agent_share_child", UserID: "alice", ParentID: "folder",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "bob_doc", UserID: "bob"})
	insertDocument(t, documentFixture{ID: "workspace_doc", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{
		ID: "agent_share_root", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	affected, err := alice.DeleteSubtree(ctx, "folder")
	if err != nil {
		t.Fatalf("DeleteSubtree(folder): %v", err)
	}
	if affected != 5 {
		t.Fatalf("DeleteSubtree(folder) affected = %d, want 5", affected)
	}
	for _, id := range []string{"folder", "child", "subfolder", "subfolder_child", "agent_share_child"} {
		if existsInDB(t, id) {
			t.Fatalf("%q still present after subtree delete", id)
		}
	}
	for _, id := range []string{"grandchild", "sibling", "trashed_child", "bob_doc", "workspace_doc", "agent_share_root"} {
		if !existsInDB(t, id) {
			t.Fatalf("%q was unexpectedly deleted", id)
		}
	}
	// The foreign key ON DELETE SET NULL detaches rows the scoped walk skipped
	// or did not recurse into (the baseline only recurses folders).
	for _, id := range []string{"grandchild", "trashed_child"} {
		if parent := documentParentID(t, id); parent != "" {
			t.Fatalf("%s parent = %q, want empty after parent delete", id, parent)
		}
	}

	// The root predicate keeps the ordinary readScope, including agent-share
	// provenance, so a direct DeleteSubtree on such a row removes nothing.
	if affected, err = alice.DeleteSubtree(ctx, "agent_share_root"); err != nil || affected != 0 {
		t.Fatalf("DeleteSubtree(agent_share_root) = (%d, %v), want (0, nil)", affected, err)
	}
	if !existsInDB(t, "agent_share_root") {
		t.Fatalf("agent_share_root was deleted despite ordinary read scope")
	}

	// Out-of-scope roots are untouched.
	for _, id := range []string{"bob_doc", "workspace_doc"} {
		if affected, err = alice.DeleteSubtree(ctx, id); err != nil || affected != 0 {
			t.Fatalf("DeleteSubtree(%q) = (%d, %v), want (0, nil)", id, affected, err)
		}
		if !existsInDB(t, id) {
			t.Fatalf("out-of-scope row %q was deleted", id)
		}
	}

	// A repeat delete, empty id and repeated call are no-ops.
	if affected, err = alice.DeleteSubtree(ctx, "folder"); err != nil || affected != 0 {
		t.Fatalf("DeleteSubtree(folder) repeat = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err = alice.DeleteSubtree(ctx, ""); err != nil || affected != 0 {
		t.Fatalf("DeleteSubtree(empty) = (%d, %v), want (0, nil)", affected, err)
	}
	if affected, err = alice.DeleteSubtree(ctx, "sibling"); err != nil || affected != 1 {
		t.Fatalf("DeleteSubtree(sibling) = (%d, %v), want (1, nil)", affected, err)
	}
}

func TestDocumentStoreDeleteSubtreeWorkspace(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertDocument(t, documentFixture{
		ID: "ws_folder", UserID: "alice", WorkspaceID: ptr("ws_1"),
		FileType: store.DocumentFolderFileType, Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "ws_public_child", UserID: "bob", WorkspaceID: ptr("ws_1"),
		ParentID: "ws_folder", Visibility: "public",
		FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "ws_alice_private_child", UserID: "alice", WorkspaceID: ptr("ws_1"),
		ParentID: "ws_folder", Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "ws_bob_private_child", UserID: "bob", WorkspaceID: ptr("ws_1"),
		ParentID: "ws_folder", Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "ws_folder_grandchild", UserID: "bob", WorkspaceID: ptr("ws_1"),
		ParentID: "ws_public_child", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "ws1_other", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "ws2_doc", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	ctx := testContext(t)
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	affected, err := aliceWS.DeleteSubtree(ctx, "ws_folder")
	if err != nil {
		t.Fatalf("alice DeleteSubtree(ws_folder): %v", err)
	}
	// folder + bob's public child + grandchild + alice's own private child.
	if affected != 4 {
		t.Fatalf("alice DeleteSubtree affected = %d, want 4", affected)
	}
	for _, id := range []string{"ws_folder", "ws_public_child", "ws_folder_grandchild", "ws_alice_private_child"} {
		if existsInDB(t, id) {
			t.Fatalf("%q still present after workspace subtree delete", id)
		}
	}
	if !existsInDB(t, "ws_bob_private_child") {
		t.Fatalf("bob's private child was deleted by alice")
	}
	if parent := documentParentID(t, "ws_bob_private_child"); parent != "" {
		t.Fatalf("bob private child parent = %q, want empty (FK set null)", parent)
	}
	for _, id := range []string{"ws1_other", "ws2_doc"} {
		if !existsInDB(t, id) {
			t.Fatalf("%q was unexpectedly deleted", id)
		}
	}

	// A public-agent read scope hides the caller's own private rows.
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{
		ID: "pa_folder", UserID: "alice", WorkspaceID: ptr("ws_1"),
		FileType: store.DocumentFolderFileType, Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "pa_public_child", UserID: "bob", WorkspaceID: ptr("ws_1"),
		ParentID: "pa_folder", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "pa_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		ParentID: "pa_folder", Visibility: "private",
	})

	publicAgent := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	affected, err = publicAgent.DeleteSubtree(ctx, "pa_folder")
	if err != nil {
		t.Fatalf("public-agent DeleteSubtree: %v", err)
	}
	if affected != 2 {
		t.Fatalf("public-agent DeleteSubtree affected = %d, want 2", affected)
	}
	if !existsInDB(t, "pa_alice_private") {
		t.Fatalf("public-agent scope deleted the caller's own private child")
	}
	if parent := documentParentID(t, "pa_alice_private"); parent != "" {
		t.Fatalf("private child parent = %q, want empty after folder delete", parent)
	}
}

func TestDocumentStoreDeleteSubtreeCycleTerminates(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "cycle_a", UserID: "alice", FileType: store.DocumentFolderFileType})
	insertDocument(t, documentFixture{ID: "cycle_b", UserID: "alice", FileType: store.DocumentFolderFileType})
	// Build a two-node parent cycle outside the normal write path.
	setDocumentParent(t, "cycle_a", "cycle_b")
	setDocumentParent(t, "cycle_b", "cycle_a")

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	affected, err := alice.DeleteSubtree(ctx, "cycle_a")
	if err != nil {
		t.Fatalf("DeleteSubtree(cycle_a): %v", err)
	}
	if affected != 2 {
		t.Fatalf("DeleteSubtree(cycle_a) affected = %d, want 2", affected)
	}
	if existsInDB(t, "cycle_a") || existsInDB(t, "cycle_b") {
		t.Fatalf("cycle rows remain after DeleteSubtree")
	}
}

func TestDocumentStoreDeleteSubtreeErrors(t *testing.T) {
	ctx := testContext(t)
	var nilStore *store.DocumentStore
	if _, err := nilStore.DeleteSubtree(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil receiver error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentStore(nil, store.DocumentStoreOptions{}).DeleteSubtree(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_cancel", UserID: "alice"})
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.DeleteSubtree(canceled, "doc_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v, want context.Canceled", err)
	}
	if !existsInDB(t, "doc_cancel") {
		t.Fatalf("canceled DeleteSubtree deleted the row")
	}
}
