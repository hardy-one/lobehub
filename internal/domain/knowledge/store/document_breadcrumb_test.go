package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireBreadcrumb(t *testing.T, label string, got []store.FolderBreadcrumbItem, want []store.FolderBreadcrumbItem) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %+v, want %+v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s[%d] = %+v, want %+v (full %+v)", label, i, got[i], want[i], got)
		}
	}
}

func TestFolderBreadcrumbChainAndFallbacks(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	insertDocument(t, documentFixture{
		ID: "root", UserID: "alice", Title: "Root", Filename: "root.md", Slug: "root-slug",
	})
	insertDocument(t, documentFixture{
		ID: "mid", UserID: "alice", Title: "", Filename: "mid.md", Slug: "", ParentID: "root",
	})
	insertDocument(t, documentFixture{
		ID: "leaf", UserID: "alice", Title: "Leaf", Filename: "leaf.md", Slug: "leaf-slug", ParentID: "mid",
	})
	insertDocument(t, documentFixture{
		ID: "untitled", UserID: "alice", Title: "", Filename: "", Slug: "", ParentID: "leaf",
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	got, err := alice.FolderBreadcrumb(ctx, "leaf-slug")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(leaf-slug): %v", err)
	}
	requireBreadcrumb(t, "leaf-slug chain", got, []store.FolderBreadcrumbItem{
		{ID: "root", Name: "Root", Slug: "root-slug"},
		{ID: "mid", Name: "mid.md", Slug: "mid"},
		{ID: "leaf", Name: "Leaf", Slug: "leaf-slug"},
	})

	// Folder URLs carry the id: resolution falls back to id when no slug matches.
	byID, err := alice.FolderBreadcrumb(ctx, "leaf")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(leaf id): %v", err)
	}
	requireBreadcrumb(t, "leaf id chain", byID, got)

	// Name falls back to "Untitled"; slug falls back to id.
	untitled, err := alice.FolderBreadcrumb(ctx, "untitled")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(untitled): %v", err)
	}
	requireBreadcrumb(t, "untitled chain", untitled, []store.FolderBreadcrumbItem{
		{ID: "root", Name: "Root", Slug: "root-slug"},
		{ID: "mid", Name: "mid.md", Slug: "mid"},
		{ID: "leaf", Name: "Leaf", Slug: "leaf-slug"},
		{ID: "untitled", Name: "Untitled", Slug: "untitled"},
	})

	root, err := alice.FolderBreadcrumb(ctx, "root-slug")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(root-slug): %v", err)
	}
	requireBreadcrumb(t, "root chain", root, []store.FolderBreadcrumbItem{
		{ID: "root", Name: "Root", Slug: "root-slug"},
	})

	// Slug resolution takes precedence over id resolution (baseline findBySlug ?? findById).
	insertDocument(t, documentFixture{
		ID: "id_collision", UserID: "alice", Title: "Id row", Slug: "", ParentID: "root",
	})
	insertDocument(t, documentFixture{
		ID: "slug_row", UserID: "alice", Title: "Slug row", Slug: "id_collision",
	})
	preferred, err := alice.FolderBreadcrumb(ctx, "id_collision")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(slug collision): %v", err)
	}
	requireBreadcrumb(t, "slug wins over id", preferred, []store.FolderBreadcrumbItem{
		{ID: "slug_row", Name: "Slug row", Slug: "id_collision"},
	})

	missing, err := alice.FolderBreadcrumb(ctx, "missing")
	if err != nil {
		t.Fatalf("FolderBreadcrumb(missing): %v", err)
	}
	if missing == nil || len(missing) != 0 {
		t.Fatalf("FolderBreadcrumb(missing) = %#v (nil=%v), want non-nil empty", missing, missing == nil)
	}
}

func TestFolderBreadcrumbScopeIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	ws1 := ptr("ws_1")
	ws2 := ptr("ws_2")

	// Personal tree.
	insertDocument(t, documentFixture{ID: "p_root", UserID: "alice", Title: "Personal root"})
	insertDocument(t, documentFixture{ID: "p_child", UserID: "alice", Title: "Personal child", ParentID: "p_root"})
	insertDocument(t, documentFixture{ID: "p_trashed", UserID: "alice", Title: "Trashed", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{ID: "p_child_of_trashed", UserID: "alice", Title: "Live under trashed", ParentID: "p_trashed"})

	// Workspace ws_1 tree.
	insertDocument(t, documentFixture{ID: "ws_pub_root", UserID: "alice", WorkspaceID: ws1, Visibility: "public", Title: "WS root"})
	insertDocument(t, documentFixture{ID: "ws_pub_child", UserID: "bob", WorkspaceID: ws1, Visibility: "public", Title: "WS child", ParentID: "ws_pub_root"})
	insertDocument(t, documentFixture{ID: "ws_priv", UserID: "alice", WorkspaceID: ws1, Visibility: "private", Title: "WS private", ParentID: "ws_pub_root"})
	insertDocument(t, documentFixture{ID: "ws_priv_child", UserID: "alice", WorkspaceID: ws1, Visibility: "public", Title: "Child of private", ParentID: "ws_priv"})
	insertDocument(t, documentFixture{ID: "ws_trashed", UserID: "alice", WorkspaceID: ws1, Visibility: "public", IsDeleted: boolPtr(true), Title: "WS trashed"})
	insertDocument(t, documentFixture{ID: "ws_child_of_trashed", UserID: "alice", WorkspaceID: ws1, Visibility: "public", Title: "Live under ws trashed", ParentID: "ws_trashed"})

	// Cross-workspace child under a ws_1 parent.
	insertDocument(t, documentFixture{ID: "ws2_child", UserID: "carol", WorkspaceID: ws2, Visibility: "public", Title: "WS2 child", ParentID: "ws_pub_root"})

	// agentShare provenance on documents and files.
	insertFileRow(t, fileFixture{
		ID: "file_share_bc", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{
		ID: "share_doc", UserID: "alice", Title: "Shared doc",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})
	insertDocument(t, documentFixture{ID: "share_child", UserID: "alice", Title: "Child of shared doc", ParentID: "share_doc"})
	insertDocument(t, documentFixture{ID: "share_file_doc", UserID: "alice", Title: "Shared file doc", FileID: "file_share_bc"})
	insertDocument(t, documentFixture{ID: "share_file_child", UserID: "alice", Title: "Child of shared file doc", ParentID: "share_file_doc"})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ws1})
	bobWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ws1})
	publicAgentWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "bob", WorkspaceID: ws1,
		CallerAgentVisibility: store.CallerAgentVisibilityPublic,
	})
	carolWS2 := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ws2})

	// Personal scope and cross-user isolation.
	personal, err := alice.FolderBreadcrumb(ctx, "p_child")
	if err != nil {
		t.Fatalf("alice personal breadcrumb: %v", err)
	}
	requireBreadcrumb(t, "personal chain", personal, []store.FolderBreadcrumbItem{
		{ID: "p_root", Name: "Personal root", Slug: "p_root"},
		{ID: "p_child", Name: "Personal child", Slug: "p_child"},
	})
	if got, err := bob.FolderBreadcrumb(ctx, "p_child"); err != nil || len(got) != 0 {
		t.Fatalf("bob personal breadcrumb = (%+v, %v), want empty", got, err)
	}
	if got, err := bob.FolderBreadcrumb(ctx, "p_root"); err != nil || len(got) != 0 {
		t.Fatalf("bob personal root breadcrumb = (%+v, %v), want empty", got, err)
	}

	// Trashed rows: start hidden; invisible parent stops the chain.
	if got, err := alice.FolderBreadcrumb(ctx, "p_trashed"); err != nil || len(got) != 0 {
		t.Fatalf("trashed breadcrumb = (%+v, %v), want empty", got, err)
	}
	requireBreadcrumb(t, "child of trashed parent",
		mustBreadcrumb(t, alice, "p_child_of_trashed"),
		[]store.FolderBreadcrumbItem{{ID: "p_child_of_trashed", Name: "Live under trashed", Slug: "p_child_of_trashed"}},
	)
	trashedStore := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", IncludeTrashed: true})
	if got, err := trashedStore.FolderBreadcrumb(ctx, "p_trashed"); err != nil || len(got) != 0 {
		t.Fatalf("IncludeTrashed breadcrumb = (%+v, %v), want empty (baseline router readScope)", got, err)
	}

	// Workspace public sharing and private visibility.
	requireBreadcrumb(t, "bob ws public chain",
		mustBreadcrumb(t, bobWS, "ws_pub_child"),
		[]store.FolderBreadcrumbItem{
			{ID: "ws_pub_root", Name: "WS root", Slug: "ws_pub_root"},
			{ID: "ws_pub_child", Name: "WS child", Slug: "ws_pub_child"},
		},
	)
	requireBreadcrumb(t, "alice ws private chain",
		mustBreadcrumb(t, aliceWS, "ws_priv_child"),
		[]store.FolderBreadcrumbItem{
			{ID: "ws_pub_root", Name: "WS root", Slug: "ws_pub_root"},
			{ID: "ws_priv", Name: "WS private", Slug: "ws_priv"},
			{ID: "ws_priv_child", Name: "Child of private", Slug: "ws_priv_child"},
		},
	)
	if got, err := bobWS.FolderBreadcrumb(ctx, "ws_priv"); err != nil || len(got) != 0 {
		t.Fatalf("bob ws private breadcrumb = (%+v, %v), want empty", got, err)
	}
	// Visible child under an invisible private parent stops at the child.
	requireBreadcrumb(t, "bob ws child of private parent",
		mustBreadcrumb(t, bobWS, "ws_priv_child"),
		[]store.FolderBreadcrumbItem{{ID: "ws_priv_child", Name: "Child of private", Slug: "ws_priv_child"}},
	)
	// public-agent visibility hides creator-private parents as well.
	requireBreadcrumb(t, "public agent child of private parent",
		mustBreadcrumb(t, publicAgentWS, "ws_priv_child"),
		[]store.FolderBreadcrumbItem{{ID: "ws_priv_child", Name: "Child of private", Slug: "ws_priv_child"}},
	)
	if got, err := publicAgentWS.FolderBreadcrumb(ctx, "ws_priv"); err != nil || len(got) != 0 {
		t.Fatalf("public agent private breadcrumb = (%+v, %v), want empty", got, err)
	}

	// Cross-workspace and personal<->workspace isolation.
	requireBreadcrumb(t, "carol ws2 cross-workspace parent",
		mustBreadcrumb(t, carolWS2, "ws2_child"),
		[]store.FolderBreadcrumbItem{{ID: "ws2_child", Name: "WS2 child", Slug: "ws2_child"}},
	)
	if got, err := aliceWS.FolderBreadcrumb(ctx, "ws2_child"); err != nil || len(got) != 0 {
		t.Fatalf("alice ws1 ws2_child breadcrumb = (%+v, %v), want empty", got, err)
	}
	if got, err := alice.FolderBreadcrumb(ctx, "ws_pub_root"); err != nil || len(got) != 0 {
		t.Fatalf("alice personal ws_pub_root breadcrumb = (%+v, %v), want empty", got, err)
	}
	if got, err := aliceWS.FolderBreadcrumb(ctx, "p_root"); err != nil || len(got) != 0 {
		t.Fatalf("alice ws1 p_root breadcrumb = (%+v, %v), want empty", got, err)
	}

	// Trashed workspace parent stops the chain; trashed start is empty.
	requireBreadcrumb(t, "ws child of trashed",
		mustBreadcrumb(t, aliceWS, "ws_child_of_trashed"),
		[]store.FolderBreadcrumbItem{{ID: "ws_child_of_trashed", Name: "Live under ws trashed", Slug: "ws_child_of_trashed"}},
	)
	if got, err := aliceWS.FolderBreadcrumb(ctx, "ws_trashed"); err != nil || len(got) != 0 {
		t.Fatalf("ws trashed breadcrumb = (%+v, %v), want empty", got, err)
	}

	// agentShare provenance: start hidden, visible child stops at the hidden parent.
	if got, err := alice.FolderBreadcrumb(ctx, "share_doc"); err != nil || len(got) != 0 {
		t.Fatalf("agentShare doc breadcrumb = (%+v, %v), want empty", got, err)
	}
	requireBreadcrumb(t, "child of agentShare doc",
		mustBreadcrumb(t, alice, "share_child"),
		[]store.FolderBreadcrumbItem{{ID: "share_child", Name: "Child of shared doc", Slug: "share_child"}},
	)
	if got, err := alice.FolderBreadcrumb(ctx, "share_file_doc"); err != nil || len(got) != 0 {
		t.Fatalf("agentShare file doc breadcrumb = (%+v, %v), want empty", got, err)
	}
	requireBreadcrumb(t, "child of agentShare file doc",
		mustBreadcrumb(t, alice, "share_file_child"),
		[]store.FolderBreadcrumbItem{{ID: "share_file_child", Name: "Child of shared file doc", Slug: "share_file_child"}},
	)
}

func mustBreadcrumb(t *testing.T, s *store.DocumentStore, slugOrID string) []store.FolderBreadcrumbItem {
	t.Helper()
	got, err := s.FolderBreadcrumb(testContext(t), slugOrID)
	if err != nil {
		t.Fatalf("FolderBreadcrumb(%q): %v", slugOrID, err)
	}
	return got
}

func TestFolderBreadcrumbCyclesAndDepthBoundary(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	// Self cycle.
	insertDocument(t, documentFixture{ID: "self_cycle", UserID: "alice", Title: "Self"})
	setDocumentParent(t, "self_cycle", "self_cycle")
	requireBreadcrumb(t, "self cycle",
		mustBreadcrumb(t, alice, "self_cycle"),
		[]store.FolderBreadcrumbItem{{ID: "self_cycle", Name: "Self", Slug: "self_cycle"}},
	)

	// Two-node cycle a <-> b.
	insertDocument(t, documentFixture{ID: "cycle_a", UserID: "alice", Title: "A"})
	insertDocument(t, documentFixture{ID: "cycle_b", UserID: "alice", Title: "B"})
	setDocumentParent(t, "cycle_a", "cycle_b")
	setDocumentParent(t, "cycle_b", "cycle_a")
	start := time.Now()
	requireBreadcrumb(t, "cycle from a",
		mustBreadcrumb(t, alice, "cycle_a"),
		[]store.FolderBreadcrumbItem{
			{ID: "cycle_b", Name: "B", Slug: "cycle_b"},
			{ID: "cycle_a", Name: "A", Slug: "cycle_a"},
		},
	)
	requireBreadcrumb(t, "cycle from b",
		mustBreadcrumb(t, alice, "cycle_b"),
		[]store.FolderBreadcrumbItem{
			{ID: "cycle_a", Name: "A", Slug: "cycle_a"},
			{ID: "cycle_b", Name: "B", Slug: "cycle_b"},
		},
	)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cycle breadcrumb took %s, want bounded time", elapsed)
	}
	// IsAncestorOf semantics are unchanged by the breadcrumb cycle guard.
	ancestor, err := alice.IsAncestorOf(ctx, "cycle_b", "cycle_a")
	if err != nil || !ancestor {
		t.Fatalf("IsAncestorOf(cycle_b, cycle_a) = (%v, %v), want true", ancestor, err)
	}

	// Depth boundary: 513-node chain br_000 <- br_001 <- ... <- br_512.
	resetDatabase(t)
	insertUser(t, "alice")
	insertDepthChain(t, 512, "br_")
	alice = store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	start = time.Now()
	deep := mustBreadcrumb(t, alice, "br_512")
	if len(deep) != store.MaxParentWalkDepth {
		t.Fatalf("deep chain len = %d, want %d", len(deep), store.MaxParentWalkDepth)
	}
	if deep[0].ID != "br_001" {
		t.Fatalf("deep chain first = %q, want br_001", deep[0].ID)
	}
	if deep[len(deep)-1].ID != "br_512" {
		t.Fatalf("deep chain last = %q, want br_512", deep[len(deep)-1].ID)
	}
	for _, item := range deep {
		if item.ID == "br_000" {
			t.Fatalf("deep chain unexpectedly reached br_000 beyond depth %d", store.MaxParentWalkDepth)
		}
		if item.Name != "Untitled" || item.Slug != item.ID {
			t.Fatalf("deep chain fallback fields = %+v", item)
		}
	}
	requireBreadcrumb(t, "chain root start",
		mustBreadcrumb(t, alice, "br_000"),
		[]store.FolderBreadcrumbItem{{ID: "br_000", Name: "Untitled", Slug: "br_000"}},
	)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("depth-512 breadcrumb took %s, want bounded time", elapsed)
	}
}

func TestFolderBreadcrumbNilDBAndCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)

	var nilStore *store.DocumentStore
	if _, err := nilStore.FolderBreadcrumb(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store error = %v, want ErrNilDB", err)
	}
	nilDB := store.NewDocumentStore(nil, store.DocumentStoreOptions{UserID: "alice"})
	if _, err := nilDB.FolderBreadcrumb(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}

	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.FolderBreadcrumb(canceled, "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FolderBreadcrumb error = %v, want context.Canceled", err)
	}

	missing, err := alice.FolderBreadcrumb(ctx, "does-not-exist")
	if err != nil {
		t.Fatalf("missing FolderBreadcrumb: %v", err)
	}
	if missing == nil || len(missing) != 0 {
		t.Fatalf("missing FolderBreadcrumb = %#v (nil=%v), want non-nil empty", missing, missing == nil)
	}
}
