package store_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func searchVector(values map[int]float32) []float32 {
	vector := make([]float32, store.EmbeddingVectorDimensions)
	for index, value := range values {
		vector[index] = value
	}
	return vector
}

func TestChunkStoreSemanticSearchForChatWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := "ws_1"
	insertFile(t, "file_a", "alice", nil)
	insertFile(t, "file_b", "alice", nil)
	insertFile(t, "file_ws", "alice", nil)
	insertFile(t, "file_bob", "bob", nil)
	insertFileRow(t, fileFixture{
		ID: "file_ws_scoped", UserID: "alice", WorkspaceID: &ws1, Name: "workspace.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "file_bob_scoped", UserID: "bob", Name: "bob.pdf",
	})

	ctx := testContext(t)
	alicePersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "alice"})
	aliceWorkspace := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID: "alice", WorkspaceID: &ws1,
	})
	bobPersonal := store.NewChunkStore(testDB, store.ChunkStoreOptions{UserID: "bob"})

	aliceChunks, err := alicePersonal.BulkCreate(ctx, []store.ChunkInput{
		{Text: ptr("alpha zero"), Index: intPtr(0), Type: ptr("DocumentChunk")},
		{
			Text:     ptr("alpha one"),
			Index:    intPtr(1),
			Type:     ptr("Table"),
			Metadata: map[string]any{"text_as_html": "<table>cell</table>"},
		},
	}, "file_a")
	if err != nil {
		t.Fatalf("BulkCreate file_a: %v", err)
	}
	fileBChunks, err := alicePersonal.BulkCreate(ctx, []store.ChunkInput{
		{Text: ptr("beta zero"), Index: intPtr(0)},
	}, "file_b")
	if err != nil {
		t.Fatalf("BulkCreate file_b: %v", err)
	}
	wsChunks, err := aliceWorkspace.BulkCreate(ctx, []store.ChunkInput{
		{Text: ptr("workspace chunk"), Index: intPtr(0)},
	}, "file_ws_scoped")
	if err != nil {
		t.Fatalf("BulkCreate workspace: %v", err)
	}
	bobChunks, err := bobPersonal.BulkCreate(ctx, []store.ChunkInput{
		{Text: ptr("bob chunk"), Index: intPtr(0)},
	}, "file_bob_scoped")
	if err != nil {
		t.Fatalf("BulkCreate bob: %v", err)
	}

	embed := func(storeScope store.EmbeddingStoreOptions, chunkID string, vector []float32) {
		t.Helper()
		if _, err := store.NewEmbeddingStore(testDB, storeScope).Create(ctx, store.EmbeddingInput{
			ChunkID:    ptr(chunkID),
			Embeddings: vector,
			Model:      ptr("fake-model"),
		}); err != nil {
			t.Fatalf("create embedding for %s: %v", chunkID, err)
		}
	}
	aliceScope := store.EmbeddingStoreOptions{UserID: "alice"}
	wsScope := store.EmbeddingStoreOptions{UserID: "alice", WorkspaceID: &ws1}
	embed(aliceScope, aliceChunks[0].ID, searchVector(map[int]float32{0: 1}))
	embed(aliceScope, aliceChunks[1].ID, searchVector(map[int]float32{0: 0.8, 1: 0.6}))
	embed(aliceScope, fileBChunks[0].ID, searchVector(map[int]float32{1: 1}))
	embed(wsScope, wsChunks[0].ID, searchVector(map[int]float32{0: 1}))
	embed(store.EmbeddingStoreOptions{UserID: "bob"}, bobChunks[0].ID, searchVector(map[int]float32{0: 1}))

	query := searchVector(map[int]float32{0: 1})

	t.Run("orders by similarity and applies limit", func(t *testing.T) {
		got, err := alicePersonal.SemanticSearchForChat(
			ctx, query, []string{"file_a", "file_b"}, 2,
		)
		if err != nil {
			t.Fatalf("SemanticSearchForChat: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2: %#v", len(got), got)
		}
		if got[0].ChunkID != aliceChunks[0].ID || math.Abs(got[0].Similarity-1) > 1e-5 {
			t.Fatalf("hit[0] = %#v", got[0])
		}
		if got[0].FileID == nil || *got[0].FileID != "file_a" ||
			got[0].FileName == nil || *got[0].FileName != "file_a" ||
			got[0].Index == nil || *got[0].Index != 0 {
			t.Fatalf("hit[0] metadata = %#v", got[0])
		}
		if got[1].ChunkID != aliceChunks[1].ID ||
			math.Abs(got[1].Similarity-0.8) > 1e-5 {
			t.Fatalf("hit[1] = %#v", got[1])
		}
		if got[1].Text == nil || *got[1].Text != "alpha one\n\ncontent in Table html is below:\n<table>cell</table>\n" {
			t.Fatalf("Table text = %v", got[1].Text)
		}
		if got[1].Type == nil || *got[1].Type != "Table" {
			t.Fatalf("Table type = %v", got[1].Type)
		}
	})

	t.Run("empty file ids and non-positive limit return empty", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			fileIDs []string
			topK    int
		}{
			{name: "empty files", fileIDs: nil, topK: 5},
			{name: "zero topK", fileIDs: []string{"file_a"}, topK: 0},
			{name: "negative topK", fileIDs: []string{"file_a"}, topK: -1},
		} {
			got, err := alicePersonal.SemanticSearchForChat(ctx, query, tc.fileIDs, tc.topK)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if len(got) != 0 {
				t.Fatalf("%s: got %d rows, want 0", tc.name, len(got))
			}
		}
	})

	t.Run("scope isolation", func(t *testing.T) {
		personal, err := alicePersonal.SemanticSearchForChat(
			ctx, query, []string{"file_ws_scoped", "file_bob_scoped"}, 10,
		)
		if err != nil {
			t.Fatalf("personal scope query: %v", err)
		}
		if len(personal) != 0 {
			t.Fatalf("personal scope leaked rows: %#v", personal)
		}
		workspace, err := aliceWorkspace.SemanticSearchForChat(
			ctx, query, []string{"file_ws_scoped", "file_a"}, 10,
		)
		if err != nil {
			t.Fatalf("workspace scope query: %v", err)
		}
		if len(workspace) != 1 || workspace[0].ChunkID != wsChunks[0].ID {
			t.Fatalf("workspace rows = %#v", workspace)
		}
		bob, err := bobPersonal.SemanticSearchForChat(
			ctx, query, []string{"file_bob_scoped"}, 10,
		)
		if err != nil {
			t.Fatalf("bob query: %v", err)
		}
		if len(bob) != 1 || bob[0].ChunkID != bobChunks[0].ID {
			t.Fatalf("bob rows = %#v", bob)
		}
	})

	t.Run("validation and errors", func(t *testing.T) {
		if _, err := alicePersonal.SemanticSearchForChat(
			ctx, nil, []string{"file_a"}, 5,
		); err == nil {
			t.Fatal("nil embedding should fail")
		}
		if _, err := alicePersonal.SemanticSearchForChat(
			ctx, make([]float32, 10), []string{"file_a"}, 5,
		); err == nil {
			t.Fatal("wrong dimension should fail")
		}
		if _, err := (*store.ChunkStore)(nil).SemanticSearchForChat(
			ctx, query, []string{"file_a"}, 5,
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil store err = %v", err)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := alicePersonal.SemanticSearchForChat(
			cancelled, query, []string{"file_a"}, 5,
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled err = %v", err)
		}
	})
}

func TestKnowledgeBaseStoreFindFileIDsByKnowledgeBaseIDsWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "zoe")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "zoe")
	ws1 := "ws_1"
	ws2 := "ws_2"
	for _, fileID := range []string{"file_1", "file_2", "file_3", "file_4"} {
		insertFile(t, fileID, "alice", nil)
	}
	insertKnowledgeBase(t, "kb_personal", "alice", nil)
	insertKnowledgeBase(t, "kb_personal_2", "alice", nil)
	insertKnowledgeBase(t, "kb_ws", "alice", &ws1)
	insertKnowledgeBase(t, "kb_other", "zoe", &ws2)

	insertKnowledgeBaseFile(t, "kb_personal", "file_1", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_personal", "file_2", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_personal_2", "file_2", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_ws", "file_3", "alice", &ws1)
	insertKnowledgeBaseFile(t, "kb_other", "file_4", "zoe", &ws2)

	ctx := testContext(t)
	personal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	workspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: &ws1,
	})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})

	got, err := personal.FindFileIDsByKnowledgeBaseIDs(
		ctx, []string{"kb_personal", "kb_personal_2", "kb_ws"},
	)
	if err != nil {
		t.Fatalf("personal FindFileIDsByKnowledgeBaseIDs: %v", err)
	}
	want := []string{"file_1", "file_2", "file_2"}
	if len(got) != len(want) {
		t.Fatalf("personal got = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("personal got = %#v, want %#v", got, want)
		}
	}

	got, err = workspace.FindFileIDsByKnowledgeBaseIDs(
		ctx, []string{"kb_personal", "kb_ws", "kb_other"},
	)
	if err != nil {
		t.Fatalf("workspace FindFileIDsByKnowledgeBaseIDs: %v", err)
	}
	if len(got) != 1 || got[0] != "file_3" {
		t.Fatalf("workspace got = %#v, want [file_3]", got)
	}

	got, err = bob.FindFileIDsByKnowledgeBaseIDs(ctx, []string{"kb_personal", "kb_ws"})
	if err != nil {
		t.Fatalf("bob FindFileIDsByKnowledgeBaseIDs: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("bob got = %#v, want empty", got)
	}

	got, err = personal.FindFileIDsByKnowledgeBaseIDs(ctx, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty ids = (%#v, %v)", got, err)
	}
	if _, err := (*store.KnowledgeBaseStore)(nil).FindFileIDsByKnowledgeBaseIDs(
		ctx, []string{"kb_personal"},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v", err)
	}
}

func TestDocumentStoreSearchKnowledgeBaseDocumentsWithRealPG(t *testing.T) {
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
	insertFile(t, "file_agent_share", "alice", map[string]any{"agentShare": map[string]any{"shareId": "s"}})
	insertKnowledgeBaseFile(t, "kb_1", "file_linked", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_2", "file_other_kb", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_1", "file_agent_share", "alice", nil)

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
		ID: "docs_folder", UserID: "alice", KnowledgeBaseID: "kb_1",
		FileType: "custom/folder", Title: "Kubernetes folder", Content: ptr(""),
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
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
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
		ID: "docs_ws_private", UserID: "bob", WorkspaceID: &ws1, KnowledgeBaseID: "kb_ws",
		FileType: "custom/document", Title: "Workspace Kubernetes private",
		Content: ptr("private kubernetes"), Visibility: "private",
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: &ws1,
	})

	got, err := alice.SearchKnowledgeBaseDocuments(ctx, "kubernetes", []string{"kb_1"}, 10)
	if err != nil {
		t.Fatalf("SearchKnowledgeBaseDocuments: %v", err)
	}
	wantIDs := []string{"docs_file", "docs_title", "docs_content"}
	if len(got) != len(wantIDs) {
		t.Fatalf("got %d rows: %#v", len(got), got)
	}
	for i, wantID := range wantIDs {
		if got[i].DocumentID != wantID {
			t.Fatalf("hit[%d] = %s, want %s (all=%#v)", i, got[i].DocumentID, wantID, got)
		}
	}
	if got[0].Score <= got[1].Score || got[1].Score <= got[2].Score {
		t.Fatalf("scores not descending: %v, %v, %v", got[0].Score, got[1].Score, got[2].Score)
	}
	if got[0].FileID == nil || *got[0].FileID != "file_linked" ||
		got[0].KnowledgeBaseID == nil || *got[0].KnowledgeBaseID != "kb_1" {
		t.Fatalf("file-backed hit mapping = %#v", got[0])
	}

	t.Run("limit and multi-term matching", func(t *testing.T) {
		limited, err := alice.SearchKnowledgeBaseDocuments(ctx, "kubernetes", []string{"kb_1"}, 1)
		if err != nil {
			t.Fatalf("limited search: %v", err)
		}
		if len(limited) != 1 || limited[0].DocumentID != "docs_file" {
			t.Fatalf("limited = %#v", limited)
		}
		multi, err := alice.SearchKnowledgeBaseDocuments(
			ctx, "Kubernetes Guide", []string{"kb_1"}, 10,
		)
		if err != nil {
			t.Fatalf("multi-term search: %v", err)
		}
		if len(multi) != 1 || multi[0].DocumentID != "docs_title" {
			t.Fatalf("multi-term = %#v", multi)
		}
	})

	t.Run("scope, visibility and empty inputs", func(t *testing.T) {
		bobRows, err := bob.SearchKnowledgeBaseDocuments(ctx, "kubernetes", []string{"kb_1"}, 10)
		if err != nil {
			t.Fatalf("bob search: %v", err)
		}
		if len(bobRows) != 1 || bobRows[0].DocumentID != "docs_bob" {
			t.Fatalf("bob rows = %#v", bobRows)
		}
		wsRows, err := aliceWS.SearchKnowledgeBaseDocuments(ctx, "kubernetes", []string{"kb_ws"}, 10)
		if err != nil {
			t.Fatalf("workspace search: %v", err)
		}
		if len(wsRows) != 1 || wsRows[0].DocumentID != "docs_ws" {
			t.Fatalf("workspace rows = %#v", wsRows)
		}
		emptyQuery, err := alice.SearchKnowledgeBaseDocuments(ctx, "   ", []string{"kb_1"}, 10)
		if err != nil || len(emptyQuery) != 0 {
			t.Fatalf("blank query = (%#v, %v)", emptyQuery, err)
		}
		emptyKB, err := alice.SearchKnowledgeBaseDocuments(ctx, "kubernetes", nil, 10)
		if err != nil || len(emptyKB) != 0 {
			t.Fatalf("empty kb = (%#v, %v)", emptyKB, err)
		}
		if _, err := alice.SearchKnowledgeBaseDocuments(ctx, "kubernetes", []string{"kb_1"}, 0); err == nil {
			t.Fatal("zero limit should fail")
		}
		if _, err := (*store.DocumentStore)(nil).SearchKnowledgeBaseDocuments(
			ctx, "kubernetes", []string{"kb_1"}, 10,
		); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("nil store err = %v", err)
		}
	})

	t.Run("wildcard escaping", func(t *testing.T) {
		insertDocument(t, documentFixture{
			ID: "docs_percent", UserID: "alice", KnowledgeBaseID: "kb_1",
			FileType: "custom/document", Title: "Discount 100% today", Content: ptr("save"),
		})
		insertDocument(t, documentFixture{
			ID: "docs_plain", UserID: "alice", KnowledgeBaseID: "kb_1",
			FileType: "custom/document", Title: "Discount 1000 today", Content: ptr("save"),
		})
		rows, err := alice.SearchKnowledgeBaseDocuments(ctx, "100%", []string{"kb_1"}, 10)
		if err != nil {
			t.Fatalf("percent search: %v", err)
		}
		if len(rows) != 1 || rows[0].DocumentID != "docs_percent" {
			t.Fatalf("percent rows = %#v", rows)
		}
	})
}

func TestDocumentStoreListRevokedFromAllAgentsWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agent_1", "alice")
	insertKnowledgeBase(t, "kb_1", "alice", nil)
	insertFile(t, "file_kb", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_1", "file_kb", "alice", nil)

	for _, id := range []string{
		"docs_live", "docs_disabled", "docs_deleted", "docs_kb", "docs_kb_file",
		"docs_unbound", "docs_agent_share",
	} {
		insertDocument(t, documentFixture{
			ID: id, UserID: "alice", FileType: "custom/document", Title: id,
			Metadata: map[string]any{"origin": "test"},
		})
	}
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'kb_1' WHERE id = 'docs_kb'`)
	execSQL(t, `UPDATE documents SET file_id = 'file_kb' WHERE id = 'docs_kb_file'`)
	execSQL(t, `UPDATE documents SET metadata = '{"agentShare":{"shareId":"s"}}'::jsonb
		WHERE id = 'docs_agent_share'`)

	now := time.Now().UTC()
	insertAgentDocument(t, "agent_1", "docs_live", "alice", now)
	insertAgentDocument(t, "agent_1", "docs_disabled", "alice", now)
	insertAgentDocument(t, "agent_1", "docs_deleted", "alice", now)
	insertAgentDocument(t, "agent_1", "docs_kb", "alice", now)
	insertAgentDocument(t, "agent_1", "docs_kb_file", "alice", now)
	insertAgentDocument(t, "agent_1", "docs_agent_share", "alice", now)
	execSQL(t, `UPDATE agent_documents SET access_self = 0
		WHERE document_id IN ('docs_disabled', 'docs_kb', 'docs_kb_file', 'docs_agent_share')`)
	execSQL(t, `UPDATE agent_documents SET deleted_at = now() WHERE document_id = 'docs_deleted'`)

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	bob := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"})

	got, err := alice.ListRevokedFromAllAgents(ctx, []string{
		"docs_live", "docs_disabled", "docs_deleted", "docs_kb", "docs_kb_file",
		"docs_unbound", "docs_agent_share", "missing", "11111111-1111-1111-1111-111111111111",
	})
	if err != nil {
		t.Fatalf("ListRevokedFromAllAgents: %v", err)
	}
	want := []string{"docs_deleted", "docs_disabled"}
	if len(got) != len(want) {
		t.Fatalf("revoked = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("revoked = %#v, want %#v", got, want)
		}
	}

	bobRows, err := bob.ListRevokedFromAllAgents(ctx, []string{"docs_disabled"})
	if err != nil {
		t.Fatalf("bob ListRevokedFromAllAgents: %v", err)
	}
	if len(bobRows) != 0 {
		t.Fatalf("bob revoked = %#v, want empty", bobRows)
	}
	empty, err := alice.ListRevokedFromAllAgents(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty input = (%#v, %v)", empty, err)
	}
	if _, err := (*store.DocumentStore)(nil).ListRevokedFromAllAgents(
		ctx, []string{"docs_live"},
	); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v", err)
	}
}
