package wiring_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func searchWorkspacePtr(workspaceID string) *string {
	if strings.TrimSpace(workspaceID) == "" {
		return nil
	}
	value := strings.TrimSpace(workspaceID)
	return &value
}

func searchVector(values map[int]float32) []float32 {
	vector := make([]float32, app.EmbeddingDimensions)
	for index, value := range values {
		vector[index] = value
	}
	return vector
}

func insertSearchFile(
	t *testing.T,
	id, userID, workspaceID, name string,
	metadata map[string]any,
) {
	t.Helper()
	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, workspace_id, metadata)
		VALUES ($1, $2, 'application/pdf', $3, 1, $4, $5, $6)`,
		id,
		userID,
		name,
		"https://files.example.invalid/"+id,
		nullableStringArg(workspaceID),
		jsonArg(t, metadata),
	)
}

func insertSearchChunksAndEmbedding(
	t *testing.T,
	userID, workspaceID, fileID string,
	inputs []store.ChunkInput,
	vector []float32,
) []store.ChunkRecord {
	t.Helper()
	record, err := store.NewChunkStore(testDB, store.ChunkStoreOptions{
		UserID:      userID,
		WorkspaceID: searchWorkspacePtr(workspaceID),
	}).BulkCreate(testContext(t), inputs, fileID)
	if err != nil {
		t.Fatalf("BulkCreate chunks for %s: %v", fileID, err)
	}
	for _, chunk := range record {
		if _, err := store.NewEmbeddingStore(testDB, store.EmbeddingStoreOptions{
			UserID:      userID,
			WorkspaceID: searchWorkspacePtr(workspaceID),
		}).Create(testContext(t), store.EmbeddingInput{
			ChunkID:    ptr(chunk.ID),
			Embeddings: vector,
			Model:      ptr("fake-embedding-model"),
		}); err != nil {
			t.Fatalf("Create embedding for %s: %v", chunk.ID, err)
		}
	}
	return record
}

type fakeSearchEmbedder struct {
	mu       sync.Mutex
	calls    []app.EmbeddingParams
	response app.EmbeddingResponse
	err      error
	block    func(context.Context) error
}

func newFakeSearchEmbedder(vector []float32) *fakeSearchEmbedder {
	return &fakeSearchEmbedder{
		response: app.EmbeddingResponse{Embeddings: [][]float32{vector}},
	}
}

func (f *fakeSearchEmbedder) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, params)
	response := f.response
	callErr := f.err
	block := f.block
	f.mu.Unlock()
	if block != nil {
		if err := block(ctx); err != nil {
			return app.EmbeddingResponse{}, err
		}
	}
	if callErr != nil {
		return app.EmbeddingResponse{}, callErr
	}
	if response.Embeddings == nil {
		return response, nil
	}
	copied := make([][]float32, len(response.Embeddings))
	for i, vector := range response.Embeddings {
		copied[i] = append([]float32(nil), vector...)
	}
	return app.EmbeddingResponse{Embeddings: copied}, nil
}

func (f *fakeSearchEmbedder) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeSearchEmbedder) lastCall(t *testing.T) app.EmbeddingParams {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("embedding provider was not called")
	}
	return f.calls[len(f.calls)-1]
}

type fakeDeploymentConfig struct {
	mu     sync.Mutex
	config *app.FilesConfig
	err    error
	calls  int
}

func (f *fakeDeploymentConfig) GetServerDefaultFilesConfig(
	context.Context,
) (*app.FilesConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.config, nil
}

func (f *fakeDeploymentConfig) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestKnowledgeBaseSearchServicePersonalAndWorkspaceWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspaceMemberForTest(t, "ws_1", "alice", "owner", false)
	insertWorkspaceMemberForTest(t, "ws_1", "bob", "member", false)

	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_a", UserID: "alice", Name: "KB A",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_b", UserID: "alice", Name: "KB B",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_empty", UserID: "alice", Name: "KB Empty",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws", UserID: "alice", WorkspaceID: "ws_1", Name: "Workspace KB",
	})
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_ws_open", UserID: "alice", WorkspaceID: "ws_1", Name: "Workspace Open",
	})

	insertSearchFile(t, "file_a1", "alice", "", "alpha.pdf", nil)
	insertSearchFile(t, "file_a2", "alice", "", "beta.pdf", nil)
	insertSearchFile(t, "file_b1", "alice", "", "gamma.pdf", nil)
	insertSearchFile(t, "file_parse", "alice", "", "parse-me.pdf", nil)
	insertSearchFile(t, "file_unparsed", "alice", "", "unparsed.docx", nil)
	insertKnowledgeBaseFileFixture(t, "", "kb_a", "file_a1", "alice")
	insertKnowledgeBaseFileFixture(t, "", "kb_a", "file_a2", "alice")
	insertKnowledgeBaseFileFixture(t, "", "kb_b", "file_b1", "alice")

	queryVector := searchVector(map[int]float32{0: 1})
	chunkA := insertSearchChunksAndEmbedding(t, "alice", "", "file_a1", []store.ChunkInput{
		{Text: ptr("alpha chunk one"), Index: intPtrSearch(0)},
	}, queryVector)
	chunkB := insertSearchChunksAndEmbedding(t, "alice", "", "file_a2", []store.ChunkInput{
		{Text: ptr("beta chunk two"), Index: intPtrSearch(0)},
	}, searchVector(map[int]float32{0: 0.8, 1: 0.6}))
	chunkC := insertSearchChunksAndEmbedding(t, "alice", "", "file_b1", []store.ChunkInput{
		{Text: ptr("gamma chunk three"), Index: intPtrSearch(0)},
	}, searchVector(map[int]float32{1: 1}))

	insertDocument(t, documentFixture{
		ID: "docs_kb_a", UserID: "alice", KnowledgeBaseID: "kb_a",
		FileType: "custom/document", Title: "Alpha Guide", Filename: "alpha.md",
		Content: ptr("first doc"), SourceType: "api",
	})
	insertDocument(t, documentFixture{
		ID: "docs_kb_b", UserID: "alice", KnowledgeBaseID: "kb_b",
		FileType: "custom/document", Title: "Beta Guide", Filename: "beta.md",
		Content: ptr("second doc"), SourceType: "api",
	})
	insertDocument(t, documentFixture{
		ID: "docs_direct", UserID: "alice", FileType: "custom/document",
		Title: "Doc A", Filename: "doc-a.md", Content: ptr("hello\nworld"),
		Metadata: map[string]any{"originalCharCount": 99},
	})
	insertDocument(t, documentFixture{
		ID: "docs_parse_cache", UserID: "alice", FileID: "file_parse",
		FileType: "custom/document", Title: "Parsed", Filename: "parse-me.pdf",
		Content:    ptr("parsed line1\nline2\nline3"),
		SourceType: "file",
		Metadata:   map[string]any{"originalCharCount": 42, "language": "en"},
	})
	insertDocument(t, documentFixture{
		ID: "docs_placeholder", UserID: "alice", FileID: "file_parse",
		FileType: "text/plain", Title: "Uploaded File", Filename: "upload.txt",
		SourceType: "file",
	})
	insertDocument(t, documentFixture{
		ID: "docs_revoked", UserID: "alice", FileType: "custom/document",
		Title: "Revoked", Content: ptr("revoked secret"),
	})
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug)
		VALUES ('agent_1', 'alice', 'Agent One', 'agent-one')`)
	execSQL(t, `INSERT INTO agent_documents (user_id, agent_id, document_id, access_self)
		VALUES ('alice', 'agent_1', 'docs_revoked', 0)`)

	// Workspace-only chunks and documents.
	insertSearchFile(t, "file_ws", "alice", "ws_1", "workspace.pdf", nil)
	insertKnowledgeBaseFileFixture(t, "ws_1", "kb_ws", "file_ws", "alice")
	wsChunk := insertSearchChunksAndEmbedding(t, "alice", "ws_1", "file_ws", []store.ChunkInput{
		{Text: ptr("workspace chunk"), Index: intPtrSearch(0)},
	}, queryVector)
	insertDocument(t, documentFixture{
		ID: "docs_ws", UserID: "alice", WorkspaceID: "ws_1", KnowledgeBaseID: "kb_ws",
		FileType: "custom/document", Title: "Workspace Alpha", Filename: "ws-alpha.md",
		Content: ptr("workspace secret"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_private", UserID: "bob", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_ws_open", FileType: "custom/document",
		Title: "Bob Private", Filename: "bob-private.md",
		Content: ptr("bob private"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_public", UserID: "bob", WorkspaceID: "ws_1",
		KnowledgeBaseID: "kb_ws_open", FileType: "custom/document",
		Title: "Bob Public", Filename: "bob-public.md",
		Content: ptr("bob public"), Visibility: "public",
	})
	insertResourcePermissionFixture(
		t, "ws_1", "knowledgeBase", "kb_ws", "use", "", "alice",
	)

	ctx := testContext(t)
	deployment := &fakeDeploymentConfig{
		config: &app.FilesConfig{EmbeddingModel: &app.FilesConfigItem{
			Model: "deploy-model", Provider: "deploy-provider",
		}},
	}
	embedder := newFakeSearchEmbedder(queryVector)
	service := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
		UserID:                "alice",
		Embedding:             embedder,
		DeploymentFilesConfig: deployment,
	})

	t.Run("personal semantic search expands KB files and ranks results", func(t *testing.T) {
		topK := 10
		result, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "alpha",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("SemanticSearchForChat: %v", err)
		}
		if result.Errors != nil || result.Rejections != nil {
			t.Fatalf("unexpected errors/rejections: %#v / %#v", result.Errors, result.Rejections)
		}
		if len(result.Chunks) != 2 || len(result.Documents) != 1 {
			t.Fatalf("chunks/documents = %d/%d, want 2/1", len(result.Chunks), len(result.Documents))
		}
		if result.Chunks[0].ID != chunkA[0].ID ||
			math.Abs(result.Chunks[0].Similarity-1) > 1e-5 {
			t.Fatalf("first chunk = %#v", result.Chunks[0])
		}
		if result.Chunks[1].ID != chunkB[0].ID ||
			math.Abs(result.Chunks[1].Similarity-0.8) > 1e-5 {
			t.Fatalf("second chunk = %#v", result.Chunks[1])
		}
		if result.Chunks[0].FileID == nil || *result.Chunks[0].FileID != "file_a1" ||
			result.Chunks[0].FileName == nil || *result.Chunks[0].FileName != "alpha.pdf" ||
			result.Chunks[0].Text == nil || *result.Chunks[0].Text != "alpha chunk one" {
			t.Fatalf("first chunk mapping = %#v", result.Chunks[0])
		}
		if result.Documents[0].DocumentID != "docs_kb_a" ||
			result.Documents[0].Title != "Alpha Guide" ||
			result.Documents[0].KnowledgeBaseID != "kb_a" ||
			result.Documents[0].Snippet != "first doc" {
			t.Fatalf("document hit = %#v", result.Documents[0])
		}
		if len(result.FileResults) != 2 ||
			result.FileResults[0].FileID != "file_a1" ||
			result.FileResults[1].FileID != "file_a2" ||
			math.Abs(result.FileResults[0].RelevanceScore-1) > 1e-5 ||
			math.Abs(result.FileResults[1].RelevanceScore-0.8) > 1e-5 {
			t.Fatalf("file results = %#v", result.FileResults)
		}
		if result.TotalResults != 3 {
			t.Fatalf("TotalResults = %d, want 3", result.TotalResults)
		}
		params := embedder.lastCall(t)
		if params.UserID != "alice" || params.WorkspaceID != "" ||
			params.Provider != "deploy-provider" || params.Model != "deploy-model" ||
			params.Input != "alpha" || params.Dimensions != 1024 ||
			params.Trigger != app.RequestTriggerSemanticSearch {
			t.Fatalf("embedding params = %#v", params)
		}
		if deployment.callCount() != 1 {
			t.Fatalf("deployment config calls = %d, want 1", deployment.callCount())
		}
	})

	t.Run("multi KB filtering and empty results", func(t *testing.T) {
		topK := 10
		multi, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "Guide",
			KnowledgeIDs: []string{"kb_a", "kb_b"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("multi KB search: %v", err)
		}
		if len(multi.Chunks) != 3 || len(multi.Documents) != 2 {
			t.Fatalf("multi chunks/docs = %d/%d, want 3/2", len(multi.Chunks), len(multi.Documents))
		}
		foundC := false
		for _, chunk := range multi.Chunks {
			if chunk.ID == chunkC[0].ID {
				foundC = true
			}
		}
		if !foundC {
			t.Fatalf("kb_b chunk missing from multi KB result: %#v", multi.Chunks)
		}
		docIDs := []string{multi.Documents[0].DocumentID, multi.Documents[1].DocumentID}
		if !(docIDs[0] == "docs_kb_a" && docIDs[1] == "docs_kb_b") &&
			!(docIDs[0] == "docs_kb_b" && docIDs[1] == "docs_kb_a") {
			t.Fatalf("multi document ids = %#v", docIDs)
		}

		empty, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "nothing-matches",
			KnowledgeIDs: []string{"kb_empty"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("empty search: %v", err)
		}
		if empty.Errors != nil || len(empty.Chunks) != 0 || len(empty.Documents) != 0 ||
			len(empty.FileResults) != 0 || empty.TotalResults != 0 {
			t.Fatalf("empty result = %#v", empty)
		}
		if empty.Chunks == nil || empty.Documents == nil || empty.FileResults == nil {
			t.Fatalf("empty result slices should be non-nil: %#v", empty)
		}
	})

	t.Run("input file filter, limit and file grouping", func(t *testing.T) {
		topK := 10
		byFile, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:   "alpha",
			FileIDs: []string{"file_a1"},
			TopK:    &topK,
		})
		if err != nil {
			t.Fatalf("fileIds search: %v", err)
		}
		if len(byFile.Chunks) != 1 || byFile.Chunks[0].ID != chunkA[0].ID ||
			len(byFile.Documents) != 0 || byFile.TotalResults != 1 {
			t.Fatalf("fileIds result = %#v", byFile)
		}
		topOne := 1
		limited, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "alpha",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topOne,
		})
		if err != nil {
			t.Fatalf("limited search: %v", err)
		}
		if len(limited.Chunks) != 1 || len(limited.Documents) != 1 ||
			len(limited.FileResults) != 1 || limited.TotalResults != 2 {
			t.Fatalf("limited result = %#v", limited)
		}
	})

	t.Run("get file contents personal mapping and gaps", func(t *testing.T) {
		results, err := service.GetFileContents(ctx, []string{
			"docs_direct",
			"docs_placeholder",
			"file_parse",
			"docs_revoked",
			"docs_missing",
			"file_missing",
			"file_unparsed",
		})
		if err != nil {
			t.Fatalf("GetFileContents: %v", err)
		}
		if len(results) != 7 {
			t.Fatalf("len(results) = %d, want 7", len(results))
		}
		direct := results[0]
		if direct.FileID != "docs_direct" || direct.Filename != "Doc A" ||
			direct.Content != "hello\nworld" || direct.Preview != "hello\nworld" ||
			direct.TotalCharCount != 11 || direct.TotalLineCount != 2 ||
			direct.OriginalCharCount == nil || *direct.OriginalCharCount != 99 ||
			direct.Metadata["originalCharCount"] != float64(99) {
			t.Fatalf("docs_direct = %#v", direct)
		}
		placeholder := results[1]
		if placeholder.FileID != "docs_placeholder" || placeholder.Filename != "Uploaded File" ||
			placeholder.Content != "parsed line1\nline2\nline3" ||
			placeholder.TotalCharCount != 24 || placeholder.TotalLineCount != 3 ||
			placeholder.OriginalCharCount == nil || *placeholder.OriginalCharCount != 42 ||
			placeholder.Metadata["language"] != "en" {
			t.Fatalf("docs_placeholder = %#v", placeholder)
		}
		fileResult := results[2]
		if fileResult.FileID != "file_parse" || fileResult.Filename != "parse-me.pdf" ||
			fileResult.Content != "parsed line1\nline2\nline3" ||
			fileResult.OriginalCharCount == nil || *fileResult.OriginalCharCount != 42 {
			t.Fatalf("file_parse = %#v", fileResult)
		}
		for _, index := range []int{3, 4} {
			item := results[index]
			if item.Content != "" || item.Error != "Document not found" ||
				item.Filename != "Unknown document "+item.FileID {
				t.Fatalf("missing document result[%d] = %#v", index, item)
			}
		}
		missingFile := results[5]
		if missingFile.Content != "" || missingFile.Error != "File not found" ||
			missingFile.FileID != "file_missing" || missingFile.Filename != "Unknown file file_missing" {
			t.Fatalf("file_missing = %#v", missingFile)
		}
		unparsed := results[6]
		if unparsed.FileID != "file_unparsed" || unparsed.Filename != "unparsed.docx" ||
			!strings.HasPrefix(unparsed.Error, "Failed to parse file: ") ||
			!strings.Contains(unparsed.Error, "file parsing is not wired") {
			t.Fatalf("file_unparsed = %#v", unparsed)
		}
		empty, err := service.GetFileContents(ctx, nil)
		if err != nil || empty == nil || len(empty) != 0 {
			t.Fatalf("empty GetFileContents = (%#v, %v)", empty, err)
		}
	})

	t.Run("workspace search scopes chunks and documents", func(t *testing.T) {
		bobEmbedder := newFakeSearchEmbedder(queryVector)
		bobService := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "bob",
			WorkspaceID:           "ws_1",
			CallerAgentVisibility: "private",
			Embedding:             bobEmbedder,
			DeploymentFilesConfig: deployment,
		})
		topK := 10
		result, err := bobService.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "Workspace",
			KnowledgeIDs: []string{"kb_ws"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("workspace search: %v", err)
		}
		if len(result.Chunks) != 1 || result.Chunks[0].ID != wsChunk[0].ID ||
			result.Chunks[0].FileID == nil || *result.Chunks[0].FileID != "file_ws" {
			t.Fatalf("workspace chunks = %#v", result.Chunks)
		}
		if len(result.Documents) != 1 || result.Documents[0].DocumentID != "docs_ws" {
			t.Fatalf("workspace documents = %#v", result.Documents)
		}
		params := bobEmbedder.lastCall(t)
		if params.UserID != "bob" || params.WorkspaceID != "ws_1" ||
			params.Model != "deploy-model" || params.Provider != "deploy-provider" {
			t.Fatalf("workspace embedding params = %#v", params)
		}

		privateResult, err := bobService.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query: "Bob Private",
			TopK:  &topK,
		})
		if err != nil {
			t.Fatalf("bob private search: %v", err)
		}
		if len(privateResult.Documents) != 0 {
			t.Fatalf("bm25 without knowledgeIds should be empty: %#v", privateResult.Documents)
		}
		privateInKB, err := bobService.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "Bob",
			KnowledgeIDs: []string{"kb_ws", "kb_ws_open"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("bob KB search: %v", err)
		}
		foundPrivate := false
		for _, doc := range privateInKB.Documents {
			if doc.DocumentID == "docs_ws_private" {
				foundPrivate = true
			}
		}
		if !foundPrivate {
			t.Fatalf("bob should see own private document: %#v", privateInKB.Documents)
		}
		aliceKB, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "Bob",
			KnowledgeIDs: []string{"kb_ws_open"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("alice KB search: %v", err)
		}
		for _, doc := range aliceKB.Documents {
			if doc.DocumentID == "docs_ws_private" {
				t.Fatalf("alice saw bob private document: %#v", aliceKB.Documents)
			}
		}
	})

	t.Run("get file contents workspace access and visibility", func(t *testing.T) {
		bobService := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "bob",
			WorkspaceID:           "ws_1",
			CallerAgentVisibility: "private",
			Embedding:             newFakeSearchEmbedder(queryVector),
			DeploymentFilesConfig: deployment,
		})
		if _, err := bobService.GetFileContents(ctx, []string{"docs_ws"}); !app.IsForbidden(err) {
			t.Fatalf("restricted document err = %v, want forbidden", err)
		} else if appError, ok := app.AsError(err); !ok ||
			appError.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("restricted document error = %#v", err)
		}
		if _, err := bobService.GetFileContents(ctx, []string{"file_ws"}); !app.IsForbidden(err) {
			t.Fatalf("restricted file err = %v, want forbidden", err)
		} else if appError, ok := app.AsError(err); !ok ||
			appError.Message() != "Only knowledge base managers can view this file" {
			t.Fatalf("restricted file error = %#v", err)
		}

		var resolverRestricted []string
		allowed, err := bobService.GetFileContents(
			ctx,
			[]string{"docs_ws"},
			app.GetFileContentsOptions{
				ResolveUsableKnowledgeBaseIDs: func(
					_ context.Context,
					restrictedIDs []string,
				) ([]string, error) {
					resolverRestricted = append([]string(nil), restrictedIDs...)
					return []string{"kb_ws"}, nil
				},
			},
		)
		if err != nil {
			t.Fatalf("resolved usable GetFileContents: %v", err)
		}
		if len(allowed) != 1 || allowed[0].Content != "workspace secret" ||
			allowed[0].FileID != "docs_ws" {
			t.Fatalf("resolved content = %#v", allowed)
		}
		if len(resolverRestricted) != 1 || resolverRestricted[0] != "kb_ws" {
			t.Fatalf("resolver restricted IDs = %#v", resolverRestricted)
		}

		resolverErr := errors.New("resolver exploded")
		_, err = bobService.GetFileContents(
			ctx,
			[]string{"docs_ws"},
			app.GetFileContentsOptions{
				ResolveUsableKnowledgeBaseIDs: func(
					context.Context,
					[]string,
				) ([]string, error) {
					return nil, resolverErr
				},
			},
		)
		if !errors.Is(err, resolverErr) {
			t.Fatalf("resolver error = %v, want %v", err, resolverErr)
		}

		aliceService := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "alice",
			WorkspaceID:           "ws_1",
			CallerAgentVisibility: "private",
			Embedding:             newFakeSearchEmbedder(queryVector),
			DeploymentFilesConfig: deployment,
		})
		aliceAllowed, err := aliceService.GetFileContents(ctx, []string{"docs_ws"})
		if err != nil || len(aliceAllowed) != 1 ||
			aliceAllowed[0].Content != "workspace secret" {
			t.Fatalf("alice creator content = (%#v, %v)", aliceAllowed, err)
		}

		bobPrivate, err := bobService.GetFileContents(ctx, []string{"docs_ws_private"})
		if err != nil || len(bobPrivate) != 1 || bobPrivate[0].Content != "bob private" {
			t.Fatalf("bob private content = (%#v, %v)", bobPrivate, err)
		}
		alicePrivate, err := aliceService.GetFileContents(ctx, []string{"docs_ws_private"})
		if err != nil || len(alicePrivate) != 1 ||
			alicePrivate[0].Error != "Document not found" {
			t.Fatalf("alice private content = (%#v, %v)", alicePrivate, err)
		}
	})
}

func TestKnowledgeBaseSearchServiceEmbeddingResolutionAndCancellationWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	execSQL(t, `INSERT INTO user_settings (id, system_agent)
		VALUES ('alice', '{"fileEmbedding":{"model":"personal-model","provider":"personal-provider"}}'::jsonb)`)

	ctx := testContext(t)
	deployment := &fakeDeploymentConfig{
		config: &app.FilesConfig{EmbeddingModel: &app.FilesConfigItem{
			Model: "deploy-model", Provider: "deploy-provider",
		}},
	}
	embedder := newFakeSearchEmbedder(searchVector(map[int]float32{0: 1}))
	personal := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
		UserID:                "alice",
		Embedding:             embedder,
		DeploymentFilesConfig: deployment,
	})
	if _, err := personal.SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "hello"}); err != nil {
		t.Fatalf("personal search: %v", err)
	}
	params := embedder.lastCall(t)
	if params.Provider != "personal-provider" || params.Model != "personal-model" {
		t.Fatalf("personal embedding params = %#v", params)
	}
	if deployment.callCount() != 0 {
		t.Fatalf("deployment config should not be read for a complete personal pick: %d", deployment.callCount())
	}

	workspaceEmbedder := newFakeSearchEmbedder(searchVector(map[int]float32{0: 1}))
	workspace := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
		UserID:                "alice",
		WorkspaceID:           "ws_1",
		Embedding:             workspaceEmbedder,
		DeploymentFilesConfig: deployment,
	})
	if _, err := workspace.SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "hello"}); err != nil {
		t.Fatalf("workspace search: %v", err)
	}
	params = workspaceEmbedder.lastCall(t)
	if params.Provider != "deploy-provider" || params.Model != "deploy-model" ||
		params.WorkspaceID != "ws_1" {
		t.Fatalf("workspace embedding params = %#v", params)
	}
	if deployment.callCount() != 1 {
		t.Fatalf("deployment config calls = %d, want 1", deployment.callCount())
	}

	t.Run("pre-cancelled context", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		before := embedder.callCount()
		if _, err := personal.SemanticSearchForChat(
			cancelled, app.SemanticSearchInput{Query: "x"},
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("search cancel err = %v", err)
		}
		if embedder.callCount() != before {
			t.Fatal("embedding provider called after cancellation")
		}
		if _, err := personal.GetFileContents(cancelled, []string{"docs_x"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("content cancel err = %v", err)
		}
	})

	t.Run("cancel during embedding", func(t *testing.T) {
		started := make(chan struct{})
		cancelledEmbedder := newFakeSearchEmbedder(searchVector(map[int]float32{0: 1}))
		cancelledEmbedder.block = func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		cancelService := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "alice",
			Embedding:             cancelledEmbedder,
			DeploymentFilesConfig: deployment,
		})
		cancelCtx, cancel := context.WithCancel(ctx)
		resultCh := make(chan error, 1)
		go func() {
			_, err := cancelService.SemanticSearchForChat(
				cancelCtx, app.SemanticSearchInput{Query: "hello"},
			)
			resultCh <- err
		}()
		<-started
		cancel()
		if err := <-resultCh; !errors.Is(err, context.Canceled) {
			t.Fatalf("in-flight cancel err = %v", err)
		}
	})

	t.Run("missing and empty embedding responses are path errors", func(t *testing.T) {
		unconfigured := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "alice",
			DeploymentFilesConfig: deployment,
		})
		result, err := unconfigured.SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "x"})
		if err != nil {
			t.Fatalf("unconfigured search err = %v", err)
		}
		if result.Errors == nil || result.Errors.Vector == "" ||
			len(result.Chunks) != 0 || len(result.Documents) != 0 {
			t.Fatalf("unconfigured result = %#v", result)
		}

		emptyEmbedder := &fakeSearchEmbedder{response: app.EmbeddingResponse{}}
		emptyService := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID:                "alice",
			Embedding:             emptyEmbedder,
			DeploymentFilesConfig: deployment,
		})
		emptyResult, err := emptyService.SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "x"})
		if err != nil {
			t.Fatalf("empty embedding search err = %v", err)
		}
		if emptyResult.Errors == nil || !strings.Contains(emptyResult.Errors.Vector, "embedding response is empty") {
			t.Fatalf("empty embedding result = %#v", emptyResult)
		}
	})

	t.Run("bm25 adapter limit error is isolated to path", func(t *testing.T) {
		insertKnowledgeBase(t, knowledgeBaseFixture{ID: "kb_zero", UserID: "alice", Name: "Zero"})
		topZero := 0
		result, err := personal.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "hello",
			KnowledgeIDs: []string{"kb_zero"},
			TopK:         &topZero,
		})
		if err != nil {
			t.Fatalf("zero topK err = %v", err)
		}
		if result.Errors == nil || result.Errors.BM25 == "" || len(result.Chunks) != 0 {
			t.Fatalf("zero topK result = %#v", result)
		}
	})
}

func TestEnvDeploymentFilesConfigReader(t *testing.T) {
	ctx := testContext(t)
	read := func(env string) (*app.FilesConfig, error) {
		reader := wiring.NewEnvDeploymentFilesConfigReader(func(string) string { return env })
		return reader.GetServerDefaultFilesConfig(ctx)
	}

	cfg, err := read("")
	if err != nil || cfg == nil || cfg.EmbeddingModel == nil ||
		*cfg.EmbeddingModel != app.DefaultFileEmbeddingModelItem {
		t.Fatalf("empty env config = (%#v, %v)", cfg, err)
	}
	cfg, err = read("embedding_model=azure/text-embedding-3-large,query_mode=full_text")
	if err != nil || cfg == nil || cfg.EmbeddingModel == nil ||
		cfg.EmbeddingModel.Provider != "azure" ||
		cfg.EmbeddingModel.Model != "text-embedding-3-large" {
		t.Fatalf("embedding_model config = (%#v, %v)", cfg, err)
	}
	cfg, err = read("query_mode=full_text")
	if err != nil || cfg == nil || cfg.EmbeddingModel != nil {
		t.Fatalf("query_mode only config = (%#v, %v)", cfg, err)
	}
	cfg, err = read("embedding_model=ollama/bge-m3，reranker_model=cohere/r")
	if err != nil || cfg == nil || cfg.EmbeddingModel == nil ||
		cfg.EmbeddingModel.Provider != "ollama" || cfg.EmbeddingModel.Model != "bge-m3" {
		t.Fatalf("full-width comma config = (%#v, %v)", cfg, err)
	}
	if _, err := read("embedding_model=openai"); err == nil ||
		!strings.Contains(err.Error(), "expected of the form embedding_model=provider/model") {
		t.Fatalf("invalid embedding_model err = %v", err)
	}
	if _, err := read("embedding_model=openai/"); err == nil {
		t.Fatal("missing model should error")
	}
	if _, err := read("query_mode"); !okInvalidEnvErr(err) {
		t.Fatalf("missing value err = %v", err)
	}
}

func okInvalidEnvErr(err error) bool {
	return err != nil && err.Error() == "Invalid environment variable format."
}

func intPtrSearch(value int) *int {
	copied := value
	return &copied
}
