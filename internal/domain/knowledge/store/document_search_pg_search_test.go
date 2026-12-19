package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requirePgSearchExtension(t *testing.T) bool {
	t.Helper()
	var installed bool
	if err := testDB.QueryRowContext(
		context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search')`,
	).Scan(&installed); err != nil {
		t.Fatalf("check pg_search extension: %v", err)
	}
	if !installed {
		t.Skip("pg_search extension is not installed in the temporary PostgreSQL database; " +
			"BM25 SQL and sanitizer unit tests cover the dialect without claiming a ParadeDB run")
	}
	return true
}

func TestDocumentStoreSearchKnowledgeBaseDocumentsPgSearchWithRealPG(t *testing.T) {
	requirePgSearchExtension(t)
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := "ws_1"
	insertKnowledgeBase(t, "kb_1", "alice", nil)
	insertKnowledgeBase(t, "kb_2", "alice", nil)
	insertKnowledgeBase(t, "kb_ws", "alice", &ws1)

	insertFile(t, "file_linked", "alice", nil)
	insertFile(t, "file_other_kb", "alice", nil)
	insertFile(t, "file_agent_share", "alice", map[string]any{
		"agentShare": map[string]any{"shareId": "share_1"},
	})
	insertFile(t, "file_ws", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_1", "file_linked", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_2", "file_other_kb", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_1", "file_agent_share", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_ws", "file_ws", "alice", &ws1)

	insertDocument(t, documentFixture{
		ID: "docs_title", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/document", Title: "Kubernetes Guide", Filename: "kube.md",
		Slug: "kube-guide", Content: ptr("run containers"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_content", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/document", Title: "Notes", Filename: "notes.md",
		Content: ptr("deploy kubernetes cluster"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_file", UserID: "alice", FileID: "file_linked",
		FileType: "custom/document", Title: "Kubernetes PDF", Filename: "file_linked.pdf",
		Content: ptr("kubernetes pdf body"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_file_other_kb", UserID: "alice", FileID: "file_other_kb",
		FileType: "custom/document", Title: "Kubernetes other file", Content: ptr("kubernetes"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_folder", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/folder", Title: "Kubernetes folder", Content: ptr("kubernetes"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_text_plain", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "text/plain", Title: "Kubernetes plain", Content: ptr("kubernetes"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_other_kb", UserID: "alice", KnowledgeBaseID: "kb_2",
		FileType: "custom/document", Title: "Kubernetes other", Content: ptr("kubernetes"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_deleted", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/document", Title: "Kubernetes deleted", Content: ptr("kubernetes"),
		IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "docs_agent_share", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/document", Title: "Kubernetes Secret", Content: ptr("kubernetes"),
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share_1"}},
	})
	insertDocument(t, documentFixture{
		ID: "docs_agent_share_file", UserID: "alice", FileID: "file_agent_share",
		FileType: "custom/document", Title: "Kubernetes Shared PDF",
		Content: ptr("kubernetes shared pdf"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_bob", UserID: "bob", KnowledgeBaseID: "kb_1",
		FileType: "custom/document", Title: "Kubernetes bob", Content: ptr("kubernetes"),
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws", UserID: "alice", WorkspaceID: &ws1, KnowledgeBaseID: "kb_ws",
		FileType: "custom/document", Title: "Workspace Kubernetes", Content: ptr("team kubernetes"),
		Slug: "workspace-kube", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_private_bob", UserID: "bob", WorkspaceID: &ws1, KnowledgeBaseID: "kb_ws",
		FileType: "custom/document", Title: "Workspace Kubernetes private",
		Content: ptr("private kubernetes"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_private_alice", UserID: "alice", WorkspaceID: &ws1, KnowledgeBaseID: "kb_ws",
		FileType: "custom/document", Title: "Workspace Kubernetes alice private",
		Content: ptr("alice private kubernetes"), Visibility: "private",
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: &ws1,
	})

	t.Run("inline and file-backed BM25 hits merge and rank by score", func(t *testing.T) {
		got, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_1"}, 10,
		)
		if err != nil {
			t.Fatalf("SearchKnowledgeBaseDocumentsPgSearch: %v", err)
		}
		wantIDs := []string{"docs_title", "docs_content", "docs_file", "docs_text_plain"}
		if len(got) != len(wantIDs) {
			t.Fatalf("got %d rows: %#v", len(got), got)
		}
		byID := make(map[string]store.DocumentSearchHit, len(got))
		for index, row := range got {
			byID[row.DocumentID] = row
			if row.Score <= 0 {
				t.Fatalf("row[%d] score = %v, want > 0: %#v", index, row.Score, row)
			}
			if index > 0 && got[index].Score > got[index-1].Score {
				t.Fatalf("scores not descending: %v then %v", got[index-1].Score, row.Score)
			}
		}
		for _, id := range wantIDs {
			if _, ok := byID[id]; !ok {
				t.Fatalf("missing %s in %#v", id, got)
			}
		}
		if fileHit := byID["docs_file"]; fileHit.FileID == nil ||
			*fileHit.FileID != "file_linked" ||
			fileHit.KnowledgeBaseID == nil || *fileHit.KnowledgeBaseID != "kb_1" {
			t.Fatalf("file-backed hit mapping = %#v", fileHit)
		}
		if titleHit := byID["docs_title"]; titleHit.KnowledgeBaseID == nil ||
			*titleHit.KnowledgeBaseID != "kb_1" {
			t.Fatalf("inline hit mapping = %#v", titleHit)
		}
	})

	t.Run("limit, multi-term AND and validation", func(t *testing.T) {
		limited, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_1"}, 1,
		)
		if err != nil {
			t.Fatalf("limited search: %v", err)
		}
		if len(limited) != 1 {
			t.Fatalf("limited = %#v, want 1 row", limited)
		}
		multi, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "Kubernetes Guide", []string{"kb_1"}, 10,
		)
		if err != nil {
			t.Fatalf("multi-term search: %v", err)
		}
		if len(multi) != 1 || multi[0].DocumentID != "docs_title" {
			t.Fatalf("multi-term = %#v, want only docs_title", multi)
		}
		emptyQuery, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "   ", []string{"kb_1"}, 10,
		)
		if err != nil || len(emptyQuery) != 0 {
			t.Fatalf("blank query = (%#v, %v)", emptyQuery, err)
		}
		emptyKB, err := alice.SearchKnowledgeBaseDocumentsPgSearch(ctx, "kubernetes", nil, 10)
		if err != nil || len(emptyKB) != 0 {
			t.Fatalf("empty kb = (%#v, %v)", emptyKB, err)
		}
		if _, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_1"}, 0,
		); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("zero limit err = %v, want ErrInvalidInput", err)
		}
		if _, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "AND OR NOT", []string{"kb_1"}, 10,
		); !errors.Is(err, store.ErrInvalidInput) ||
			err == nil || !strings.Contains(err.Error(), "Query is empty after sanitization") {
			t.Fatalf("boolean-only query err = %v", err)
		}
		if _, err := (*store.DocumentStore)(nil).SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_1"}, 10,
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil store err = %v", err)
		}
	})

	t.Run("scope, visibility, agentShare and soft-delete boundaries", func(t *testing.T) {
		other, err := alice.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_2"}, 10,
		)
		if err != nil {
			t.Fatalf("kb_2 search: %v", err)
		}
		otherIDs := make([]string, 0, len(other))
		for _, row := range other {
			otherIDs = append(otherIDs, row.DocumentID)
		}
		if len(otherIDs) != 2 || !containsString(otherIDs, "docs_other_kb") ||
			!containsString(otherIDs, "docs_file_other_kb") {
			t.Fatalf("kb_2 rows = %#v", other)
		}
		bobRows, err := bob.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_1"}, 10,
		)
		if err != nil {
			t.Fatalf("bob search: %v", err)
		}
		if len(bobRows) != 1 || bobRows[0].DocumentID != "docs_bob" {
			t.Fatalf("bob rows = %#v", bobRows)
		}
		wsRows, err := aliceWS.SearchKnowledgeBaseDocumentsPgSearch(
			ctx, "kubernetes", []string{"kb_ws"}, 10,
		)
		if err != nil {
			t.Fatalf("workspace search: %v", err)
		}
		wsIDs := make([]string, 0, len(wsRows))
		for _, row := range wsRows {
			wsIDs = append(wsIDs, row.DocumentID)
		}
		if len(wsIDs) != 2 || !containsString(wsIDs, "docs_ws") ||
			!containsString(wsIDs, "docs_ws_private_alice") ||
			containsString(wsIDs, "docs_ws_private_bob") {
			t.Fatalf("workspace rows = %#v", wsRows)
		}
	})
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
