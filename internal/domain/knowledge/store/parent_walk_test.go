package store_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func insertDepthChain(t *testing.T, maxIndex int, prefix string) {
	t.Helper()
	execSQL(t, `INSERT INTO documents
		(id, user_id, file_type, total_char_count, total_line_count, source_type, source)
		SELECT $1 || lpad(g::text, 3, '0'), 'alice', 'custom/folder', 0, 0, 'api', 'test'
		FROM generate_series(0, $2) AS g`, prefix, maxIndex)
	execSQL(t, `UPDATE documents
		SET parent_id = $1 || lpad((substr(id, length($1) + 1)::int - 1)::text, 3, '0')
		WHERE left(id, length($1)) = $1 AND id <> $1 || '000'`, prefix)
}

func requireAncestor(t *testing.T, s *store.DocumentStore, ancestorID, nodeID string, want bool) {
	t.Helper()
	got, err := s.IsAncestorOf(testContext(t), ancestorID, nodeID)
	if err != nil {
		t.Fatalf("IsAncestorOf(%q, %q): %v", ancestorID, nodeID, err)
	}
	if got != want {
		t.Fatalf("IsAncestorOf(%q, %q) = %v, want %v", ancestorID, nodeID, got, want)
	}
}

func requireFileOnParentChain(t *testing.T, s *store.DocumentStore, fileID, nodeID string, want bool) {
	t.Helper()
	got, err := s.IsFileOnParentChain(testContext(t), fileID, nodeID)
	if err != nil {
		t.Fatalf("IsFileOnParentChain(%q, %q): %v", fileID, nodeID, err)
	}
	if got != want {
		t.Fatalf("IsFileOnParentChain(%q, %q) = %v, want %v", fileID, nodeID, got, want)
	}
}

func TestIsAncestorOfTreeAndSelf(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertDocument(t, documentFixture{ID: "root", UserID: "alice", WorkspaceID: ws1})
	insertDocument(t, documentFixture{ID: "child", UserID: "alice", WorkspaceID: ws1, ParentID: "root"})
	insertDocument(t, documentFixture{ID: "grandchild", UserID: "alice", WorkspaceID: ws1, ParentID: "child"})
	insertDocument(t, documentFixture{ID: "sibling", UserID: "alice", WorkspaceID: ws1, ParentID: "root"})
	insertDocument(t, documentFixture{ID: "other", UserID: "alice", WorkspaceID: ws1})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	requireAncestor(t, s, "root", "root", true)
	requireAncestor(t, s, "root", "child", true)
	requireAncestor(t, s, "root", "grandchild", true)
	requireAncestor(t, s, "child", "grandchild", true)
	requireAncestor(t, s, "grandchild", "root", false)
	requireAncestor(t, s, "sibling", "grandchild", false)
	requireAncestor(t, s, "other", "grandchild", false)
	requireAncestor(t, s, "missing", "grandchild", false)
	requireAncestor(t, s, "root", "missing", false)
	requireAncestor(t, s, "", "grandchild", false)
}

func TestIsAncestorOfCycleTerminates(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertDocument(t, documentFixture{ID: "cycle_a", UserID: "alice", WorkspaceID: ws1})
	insertDocument(t, documentFixture{ID: "cycle_b", UserID: "alice", WorkspaceID: ws1})
	insertDocument(t, documentFixture{ID: "cycle_unrelated", UserID: "alice", WorkspaceID: ws1})
	setDocumentParent(t, "cycle_a", "cycle_b")
	setDocumentParent(t, "cycle_b", "cycle_a")
	insertDocument(t, documentFixture{ID: "self_cycle", UserID: "alice", WorkspaceID: ws1})
	setDocumentParent(t, "self_cycle", "self_cycle")

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	start := time.Now()
	requireAncestor(t, s, "cycle_a", "cycle_b", true)
	requireAncestor(t, s, "cycle_b", "cycle_a", true)
	requireAncestor(t, s, "cycle_unrelated", "cycle_b", false)
	requireAncestor(t, s, "self_cycle", "self_cycle", true)
	requireAncestor(t, s, "cycle_unrelated", "self_cycle", false)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cycle walks took %s, want bounded time", elapsed)
	}
}

func TestIsAncestorOfDepthBoundary512(t *testing.T) {
	if store.MaxParentWalkDepth != 512 {
		t.Fatalf("MaxParentWalkDepth = %d, want 512", store.MaxParentWalkDepth)
	}
	resetDatabase(t)
	insertUser(t, "alice")
	insertDepthChain(t, 512, "depth_")

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	start := time.Now()

	// depth_512 is the start node at depth 1; depth_001 is reached at depth
	// 512 and counts. depth_000 would be depth 513 and is cut off.
	requireAncestor(t, s, "depth_512", "depth_512", true)
	requireAncestor(t, s, "depth_001", "depth_512", true)
	requireAncestor(t, s, "depth_002", "depth_512", true)
	requireAncestor(t, s, "depth_000", "depth_512", false)
	requireAncestor(t, s, "depth_512", "depth_000", false)

	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("depth-512 walk took %s, want bounded time", elapsed)
	}
}

func TestParentWalkMatchesBaselineUnscopedSemantics(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")
	insertFile(t, "file_ws2", "bob", nil)
	insertFile(t, "file_trashed", "alice", nil)

	// The baseline CTEs walk parent_id and filter on file_id without workspace,
	// visibility, provenance or trash predicates. The scoped FindByID is the
	// gate, but the walks themselves are unscoped.
	insertDocument(t, documentFixture{
		ID: "root_ws2", UserID: "bob", WorkspaceID: ptr("ws_2"),
		Visibility: "private", FileID: "file_ws2",
	})
	insertDocument(t, documentFixture{
		ID: "child_ws1", UserID: "alice", WorkspaceID: ptr("ws_1"), ParentID: "root_ws2",
	})
	insertDocument(t, documentFixture{
		ID: "trashed_parent", UserID: "alice", WorkspaceID: ptr("ws_1"),
		IsDeleted: boolPtr(true), FileID: "file_trashed",
	})
	insertDocument(t, documentFixture{
		ID: "child_of_trashed", UserID: "alice", WorkspaceID: ptr("ws_1"), ParentID: "trashed_parent",
	})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")})
	requireNoDocument(t, s, "root_ws2")
	requireAncestor(t, s, "root_ws2", "child_ws1", true)
	requireAncestor(t, s, "trashed_parent", "child_of_trashed", true)
	requireFileOnParentChain(t, s, "file_ws2", "child_ws1", true)
	requireFileOnParentChain(t, s, "file_trashed", "child_of_trashed", true)
}

func TestIsFileOnParentChainTree(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertFile(t, "file_root", "alice", nil)
	insertFile(t, "file_child", "alice", nil)
	insertFile(t, "file_other", "alice", nil)

	ws1 := ptr("ws_1")
	insertDocument(t, documentFixture{
		ID: "page_root", UserID: "alice", WorkspaceID: ws1, FileID: "file_root",
	})
	insertDocument(t, documentFixture{
		ID: "folder_mid", UserID: "alice", WorkspaceID: ws1, ParentID: "page_root",
		FileType: "custom/folder",
	})
	insertDocument(t, documentFixture{
		ID: "page_child", UserID: "alice", WorkspaceID: ws1, ParentID: "folder_mid",
		FileID: "file_child",
	})
	insertDocument(t, documentFixture{
		ID: "folder_below", UserID: "alice", WorkspaceID: ws1, ParentID: "page_child",
		FileType: "custom/folder",
	})
	insertDocument(t, documentFixture{
		ID: "unrelated", UserID: "alice", WorkspaceID: ws1, FileID: "file_other",
	})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	// node's own page counts
	requireFileOnParentChain(t, s, "file_root", "page_root", true)
	requireFileOnParentChain(t, s, "file_child", "page_child", true)
	// direct and multi-level ancestors
	requireFileOnParentChain(t, s, "file_root", "folder_mid", true)
	requireFileOnParentChain(t, s, "file_root", "page_child", true)
	requireFileOnParentChain(t, s, "file_root", "folder_below", true)
	requireFileOnParentChain(t, s, "file_child", "folder_below", true)
	// descendants do not satisfy the check
	requireFileOnParentChain(t, s, "file_child", "folder_mid", false)
	requireFileOnParentChain(t, s, "file_child", "page_root", false)
	// unrelated / missing
	requireFileOnParentChain(t, s, "file_other", "page_child", false)
	requireFileOnParentChain(t, s, "file_root", "unrelated", false)
	requireFileOnParentChain(t, s, "missing_file", "page_child", false)
	requireFileOnParentChain(t, s, "file_root", "missing_node", false)
	requireFileOnParentChain(t, s, "", "page_child", false)
}

func TestIsFileOnParentChainCycleAndDepthBoundary(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFile(t, "file_a", "alice", nil)
	insertFile(t, "file_b", "alice", nil)
	insertFile(t, "file_c", "alice", nil)
	insertDocument(t, documentFixture{ID: "cycle_a", UserID: "alice", FileID: "file_a"})
	insertDocument(t, documentFixture{ID: "cycle_b", UserID: "alice", FileID: "file_b"})
	setDocumentParent(t, "cycle_a", "cycle_b")
	setDocumentParent(t, "cycle_b", "cycle_a")
	insertDocument(t, documentFixture{ID: "self_cycle", UserID: "alice", FileID: "file_c"})
	setDocumentParent(t, "self_cycle", "self_cycle")

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	start := time.Now()
	requireFileOnParentChain(t, s, "file_a", "cycle_b", true)
	requireFileOnParentChain(t, s, "file_b", "cycle_a", true)
	requireFileOnParentChain(t, s, "file_c", "cycle_a", false)
	requireFileOnParentChain(t, s, "file_c", "self_cycle", true)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cycle file walks took %s, want bounded time", elapsed)
	}

	resetDatabase(t)
	insertUser(t, "alice")
	insertDepthChain(t, 512, "file_depth_")
	insertFile(t, "f_000", "alice", nil)
	insertFile(t, "f_001", "alice", nil)
	insertFile(t, "f_512", "alice", nil)
	execSQL(t, `UPDATE documents SET file_id = CASE id
		WHEN 'file_depth_000' THEN 'f_000'
		WHEN 'file_depth_001' THEN 'f_001'
		WHEN 'file_depth_512' THEN 'f_512'
		END
		WHERE id IN ('file_depth_000', 'file_depth_001', 'file_depth_512')`)

	requireFileOnParentChain(t, s, "f_512", "file_depth_512", true)
	requireFileOnParentChain(t, s, "f_001", "file_depth_512", true)
	requireFileOnParentChain(t, s, "f_000", "file_depth_512", false)
	requireFileOnParentChain(t, s, "f_000", "file_depth_000", true)
}
