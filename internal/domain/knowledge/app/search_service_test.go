package app_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestSemanticSearchForChatEmbedsWithResolvedWorkspaceModel(t *testing.T) {
	env := newSearchEnv("user-1", "workspace-1")
	env.userSettings.result = &app.UserSettings{
		SystemAgent: &app.UserSystemAgentSettings{
			FileEmbedding: &app.FilesConfigItem{Model: "ignored-personal", Provider: "ignored"},
		},
	}
	env.deployment.result = &app.FilesConfig{
		EmbeddingModel: &app.FilesConfigItem{Model: "text-embedding-3-large", Provider: "azure"},
	}

	service := env.service("user-1", "workspace-1")
	result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		FileIDs: []string{"f1"},
		Query:   "hello",
	})
	requireNoError(t, err)

	if len(env.userSettings.calls) != 0 {
		t.Fatalf("workspace search read user settings: %#v", env.userSettings.calls)
	}
	if len(env.embeddings.calls) != 1 {
		t.Fatalf("embedding calls = %d, want 1", len(env.embeddings.calls))
	}
	embed := env.embeddings.calls[0]
	if embed.Provider != "azure" || embed.Model != "text-embedding-3-large" {
		t.Fatalf("embedding model = %s/%s", embed.Provider, embed.Model)
	}
	if embed.UserID != "user-1" || embed.WorkspaceID != "workspace-1" {
		t.Fatalf("embedding scope = %s/%s", embed.UserID, embed.WorkspaceID)
	}
	if embed.Input != "hello" || embed.Dimensions != 1024 || embed.Trigger != "semantic_search" {
		t.Fatalf("embedding params = %#v", embed)
	}
	if len(env.chunks.calls) != 1 {
		t.Fatalf("chunk calls = %d, want 1", len(env.chunks.calls))
	}
	chunkCall := env.chunks.calls[0]
	if chunkCall.Scope != (app.SearchScope{UserID: "user-1", WorkspaceID: "workspace-1"}) {
		t.Fatalf("chunk scope = %#v", chunkCall.Scope)
	}
	if chunkCall.Params.Query != "hello" || chunkCall.Params.TopK != 20 {
		t.Fatalf("chunk params = %#v", chunkCall.Params)
	}
	if len(chunkCall.Params.FileIDs) != 1 || chunkCall.Params.FileIDs[0] != "f1" {
		t.Fatalf("chunk fileIds = %#v", chunkCall.Params.FileIDs)
	}
	if len(chunkCall.Params.Embedding) != 3 || chunkCall.Params.Embedding[0] != 0.1 {
		t.Fatalf("chunk embedding = %#v", chunkCall.Params.Embedding)
	}
	if len(env.kbFiles.calls) != 0 || len(env.fts.calls) != 0 {
		t.Fatalf("unexpected KB/FTS calls: %d/%d", len(env.kbFiles.calls), len(env.fts.calls))
	}
	if len(result.Chunks) != 0 || len(result.Documents) != 0 || len(result.FileResults) != 0 {
		t.Fatalf("empty search result = %#v", result)
	}
	if result.Errors != nil || result.Rejections != nil || result.TotalResults != 0 {
		t.Fatalf("empty search metadata = %#v", result)
	}
}

func TestSemanticSearchForChatResolvesPersonalPickAndPortOrder(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.userSettings.result = &app.UserSettings{
		SystemAgent: &app.UserSystemAgentSettings{
			FileEmbedding: &app.FilesConfigItem{Model: "picked-model", Provider: "picked-provider"},
		},
	}
	env.deployment.err = errors.New("should not be read")

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "q",
	})
	requireNoError(t, err)
	if result.Errors != nil {
		t.Fatalf("unexpected errors: %#v", *result.Errors)
	}
	if len(env.embeddings.calls) != 1 ||
		env.embeddings.calls[0].Provider != "picked-provider" ||
		env.embeddings.calls[0].Model != "picked-model" {
		t.Fatalf("embedding calls = %#v", env.embeddings.calls)
	}
	if env.deployment.calls != 0 {
		t.Fatalf("deployment calls = %d, want 0", env.deployment.calls)
	}
	want := []string{
		"UserSettings.GetUserSettings:user-1",
		"Embeddings.Embed",
		"Chunks.SemanticSearchForChat",
	}
	got := env.rec.snapshot()
	if len(got) != len(want) {
		t.Fatalf("calls = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("calls = %#v, want %#v", got, want)
		}
	}
}

func TestSemanticSearchForChatForwardsVisibilityToBM25Backend(t *testing.T) {
	env := newSearchEnv("user-1", "workspace-1")
	service := env.serviceWith("user-1", "workspace-1", "public", "")

	result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        "hello",
	})
	requireNoError(t, err)
	if len(env.fts.calls) != 1 {
		t.Fatalf("FTS calls = %d, want 1", len(env.fts.calls))
	}
	call := env.fts.calls[0]
	if call.Scope != (app.SearchScope{
		UserID:                "user-1",
		WorkspaceID:           "workspace-1",
		CallerAgentVisibility: "public",
	}) {
		t.Fatalf("FTS scope = %#v", call.Scope)
	}
	if call.Params.Usage != "knowledge_base" ||
		call.Params.Query != "hello" ||
		call.Params.TopK != 20 ||
		len(call.Params.KnowledgeBaseIDs) != 1 ||
		call.Params.KnowledgeBaseIDs[0] != "kb_1" {
		t.Fatalf("FTS params = %#v", call.Params)
	}
	if len(env.chunks.calls) != 1 || env.chunks.calls[0].Params.TopK != 20 {
		t.Fatalf("chunk calls = %#v", env.chunks.calls)
	}
	if result.Errors != nil || result.Rejections != nil {
		t.Fatalf("unexpected search failure: %#v", result)
	}
}

func TestSemanticSearchForChatGroupsAndRanksFiles(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: strPtr("f1"), FileName: strPtr("a.pdf"), Similarity: 0.9, Text: strPtr("aaa")},
		{ID: "c2", FileID: strPtr("f1"), FileName: strPtr("a.pdf"), Similarity: 0.8, Text: strPtr("bbb")},
		{ID: "c3", FileID: strPtr("f2"), FileName: strPtr("b.pdf"), Similarity: 0.95, Text: strPtr("ccc")},
	}

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        "hello",
		TopK:         intPtr(5),
	})
	requireNoError(t, err)
	if len(result.FileResults) != 2 {
		t.Fatalf("file results = %#v", result.FileResults)
	}
	if result.FileResults[0].FileID != "f2" || result.FileResults[1].FileID != "f1" {
		t.Fatalf("file result order = %#v", result.FileResults)
	}
	if len(result.FileResults[1].TopChunks) != 2 ||
		result.FileResults[1].TopChunks[0].ID != "c1" ||
		result.FileResults[1].TopChunks[1].ID != "c2" {
		t.Fatalf("f1 topChunks = %#v", result.FileResults[1].TopChunks)
	}
	if result.FileResults[0].RelevanceScore != 0.95 {
		t.Fatalf("f2 relevance = %v", result.FileResults[0].RelevanceScore)
	}
	if math.Abs(result.FileResults[1].RelevanceScore-0.85) > 1e-9 {
		t.Fatalf("f1 relevance = %v", result.FileResults[1].RelevanceScore)
	}
	if len(result.Chunks) != 3 || result.TotalResults != 3 {
		t.Fatalf("chunks/total = %d/%d", len(result.Chunks), result.TotalResults)
	}
	if result.Errors != nil || result.Rejections != nil {
		t.Fatalf("unexpected failures: %#v", result)
	}
}

func TestSemanticSearchForChatGroupRankingEdgeCases(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: nil, FileName: nil, Similarity: 0.4, Text: nil},
		{ID: "c2", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.9},
		{ID: "c3", FileID: strPtr("f1"), FileName: nil, Similarity: 0.7},
		{ID: "c4", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.8},
		{ID: "c5", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.6},
		{ID: "c6", FileID: strPtr("f2"), FileName: strPtr("other.pdf"), Similarity: 0.9},
	}

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "q",
		TopK:  intPtr(1),
	})
	requireNoError(t, err)
	if len(result.FileResults) != 1 {
		t.Fatalf("topK=1 file results = %#v", result.FileResults)
	}
	if result.FileResults[0].FileID != "f2" {
		t.Fatalf("tie ranking should preserve first-seen order f2/f1/f1 -> f2, got %#v", result.FileResults)
	}
	if len(result.Chunks) != 6 {
		t.Fatalf("chunks must not be sliced by topK: %d", len(result.Chunks))
	}

	// Check top-3 truncation and averaging, fallback ids/names/text, and tie
	// stability without topK cutting the file list.
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: nil, FileName: nil, Similarity: 0.4, Text: nil},
		{ID: "c2", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.9},
		{ID: "c3", FileID: strPtr("f1"), FileName: nil, Similarity: 0.7},
		{ID: "c4", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.8},
		{ID: "c5", FileID: strPtr("f1"), FileName: strPtr("doc.pdf"), Similarity: 0.6},
		{ID: "c6", FileID: strPtr("f2"), FileName: strPtr("other.pdf"), Similarity: 0.9},
	}
	result, err = env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "q",
		TopK:  intPtr(10),
	})
	requireNoError(t, err)
	if len(result.FileResults) != 3 {
		t.Fatalf("file results = %#v", result.FileResults)
	}
	if result.FileResults[0].FileID != "f2" || result.FileResults[1].FileID != "f1" || result.FileResults[2].FileID != "unknown" {
		t.Fatalf("file ranking = %#v", result.FileResults)
	}
	f1 := result.FileResults[1]
	if len(f1.TopChunks) != 3 ||
		f1.TopChunks[0].Similarity != 0.9 ||
		f1.TopChunks[1].Similarity != 0.8 ||
		f1.TopChunks[2].Similarity != 0.7 {
		t.Fatalf("f1 top3 = %#v", f1.TopChunks)
	}
	if math.Abs(f1.RelevanceScore-0.8) > 1e-9 {
		t.Fatalf("f1 relevance = %v", f1.RelevanceScore)
	}
	unknown := result.FileResults[2]
	if unknown.FileName != "File unknown" || len(unknown.TopChunks) != 1 || unknown.TopChunks[0].Text != "" {
		t.Fatalf("unknown fallback = %#v", unknown)
	}
}

func TestSemanticSearchForChatSkipsBM25WithoutKnowledgeIDs(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.fts.err = errors.New("must not be called")

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "hi",
	})
	requireNoError(t, err)
	if len(env.fts.calls) != 0 {
		t.Fatalf("FTS calls = %d, want 0", len(env.fts.calls))
	}
	if len(env.chunks.calls) != 1 {
		t.Fatalf("vector path chunk calls = %d, want 1", len(env.chunks.calls))
	}
	if result.Documents == nil || len(result.Documents) != 0 {
		t.Fatalf("documents = %#v, want empty non-nil", result.Documents)
	}
	if result.Errors != nil || result.Rejections != nil {
		t.Fatalf("unexpected failures: %#v", result)
	}
}

func TestSemanticSearchForChatExpandsKnowledgeBaseFiles(t *testing.T) {
	env := newSearchEnv("user-1", "workspace-1")
	env.kbFiles.result = []string{"file_1", "file_2"}
	env.chunks.result = []app.ChatSemanticSearchChunk{}

	_, err := env.service("user-1", "workspace-1").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		FileIDs:      []string{"file_extra"},
		KnowledgeIDs: []string{"kb_x"},
		Query:        "hi",
	})
	requireNoError(t, err)
	if len(env.kbFiles.calls) != 1 {
		t.Fatalf("KB file calls = %d, want 1", len(env.kbFiles.calls))
	}
	kbCall := env.kbFiles.calls[0]
	if kbCall.Actor != (app.Actor{UserID: "user-1", WorkspaceID: "workspace-1"}) {
		t.Fatalf("KB file actor = %#v", kbCall.Actor)
	}
	if len(kbCall.KnowledgeBaseIDs) != 1 || kbCall.KnowledgeBaseIDs[0] != "kb_x" {
		t.Fatalf("KB ids = %#v", kbCall.KnowledgeBaseIDs)
	}
	if len(env.chunks.calls) != 1 {
		t.Fatalf("chunk calls = %d, want 1", len(env.chunks.calls))
	}
	wantFiles := []string{"file_1", "file_2", "file_extra"}
	gotFiles := env.chunks.calls[0].Params.FileIDs
	if len(gotFiles) != len(wantFiles) {
		t.Fatalf("chunk fileIds = %#v, want %#v", gotFiles, wantFiles)
	}
	for i := range wantFiles {
		if gotFiles[i] != wantFiles[i] {
			t.Fatalf("chunk fileIds = %#v, want %#v", gotFiles, wantFiles)
		}
	}

	// The knowledge-base lookup runs after embeds and before chunk search.
	wantOrder := []string{
		"DeploymentConfig.GetServerDefaultFilesConfig",
		"Embeddings.Embed",
		"KBFiles.FindFileIDsByKnowledgeBaseIDs",
		"Chunks.SemanticSearchForChat",
	}
	gotOrder := env.rec.snapshot()
	index := 0
	for _, call := range gotOrder {
		if index < len(wantOrder) && call == wantOrder[index] {
			index++
		}
	}
	if index != len(wantOrder) {
		t.Fatalf("call order = %#v, want subsequence %#v", gotOrder, wantOrder)
	}
}

func TestSemanticSearchForChatPreservesBM25DocumentsWhenVectorFails(t *testing.T) {
	env := newSearchEnv("user-1", "")
	vectorErr := &searchTestError{message: "bad api key", errorType: "InvalidProviderAPIKey"}
	env.chunks.err = vectorErr
	env.fts.result = []app.FtsSearchKnowledgeBaseDocumentHit{
		{
			DocumentID:      "docs_1",
			KnowledgeBaseID: "kb_1",
			Relevance:       1.5,
			Snippet:         "snip",
			Title:           "t",
			UpdatedAt:       fixedTime,
		},
	}

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        "hi",
	})
	requireNoError(t, err)
	if len(result.Chunks) != 0 || len(result.Documents) != 1 || result.TotalResults != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Errors == nil || result.Errors.Vector != "bad api key" || result.Errors.BM25 != "" {
		t.Fatalf("errors = %#v", result.Errors)
	}
	if result.Rejections == nil || result.Rejections.Vector != vectorErr {
		t.Fatalf("rejections = %#v", result.Rejections)
	}
	if len(result.FileResults) != 0 {
		t.Fatalf("file results = %#v", result.FileResults)
	}
}

func TestSemanticSearchForChatPreservesChunksWhenBM25Fails(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: strPtr("f1"), FileName: strPtr("a.pdf"), Similarity: 0.9, Text: strPtr("aaa")},
	}
	bm25Err := errors.New("bm25 down")
	env.fts.err = bm25Err

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        "hi",
	})
	requireNoError(t, err)
	if len(result.Chunks) != 1 || len(result.Documents) != 0 || result.TotalResults != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Errors == nil || result.Errors.BM25 != "bm25 down" || result.Errors.Vector != "" {
		t.Fatalf("errors = %#v", result.Errors)
	}
	if result.Rejections == nil || result.Rejections.BM25 != bm25Err {
		t.Fatalf("rejections = %#v", result.Rejections)
	}
	if len(result.FileResults) != 1 || len(result.FileResults[0].TopChunks) != 1 {
		t.Fatalf("file results = %#v", result.FileResults)
	}
}

func TestSemanticSearchForChatBothPathsFail(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.chunks.err = errors.New("vec dead")
	env.fts.err = errors.New("bm25 dead")

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        "hi",
	})
	requireNoError(t, err)
	if len(result.Chunks) != 0 || len(result.Documents) != 0 || len(result.FileResults) != 0 || result.TotalResults != 0 {
		t.Fatalf("result = %#v", result)
	}
	if result.Errors == nil || result.Errors.BM25 != "bm25 dead" || result.Errors.Vector != "vec dead" {
		t.Fatalf("errors = %#v", result.Errors)
	}
	if result.Rejections == nil || result.Rejections.Vector == nil || result.Rejections.BM25 == nil {
		t.Fatalf("rejections = %#v", result.Rejections)
	}
}

func TestSemanticSearchForChatErrorFallbacks(t *testing.T) {
	t.Run("vector falls back to errorType then generic", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.chunks.err = &searchTestError{message: "", errorType: "InvalidProviderAPIKey"}
		env.fts.err = &searchTestError{message: ""}
		result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "hi",
		})
		requireNoError(t, err)
		if result.Errors == nil || result.Errors.Vector != "InvalidProviderAPIKey" || result.Errors.BM25 != "BM25 search failed" {
			t.Fatalf("errors = %#v", result.Errors)
		}
	})

	t.Run("empty embedding response fails vector path only", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.embeddings.response = app.EmbeddingResponse{}
		env.fts.result = []app.FtsSearchKnowledgeBaseDocumentHit{{DocumentID: "docs_1"}}
		result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "hi",
		})
		requireNoError(t, err)
		if len(result.Documents) != 1 || len(env.chunks.calls) != 0 {
			t.Fatalf("result=%#v chunkCalls=%d", result, len(env.chunks.calls))
		}
		if result.Errors == nil || result.Errors.Vector == "" {
			t.Fatalf("errors = %#v", result.Errors)
		}
		if result.Rejections == nil {
			t.Fatalf("rejections nil")
		}
		rejection, ok := result.Rejections.Vector.(error)
		if !ok || !errors.Is(rejection, app.ErrEmptyEmbeddingResponse) {
			t.Fatalf("vector rejection = %#v", result.Rejections.Vector)
		}
	})

	t.Run("embedding model resolution error is captured with BM25 result", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		configErr := errors.New("Invalid environment variable format.")
		env.deployment.err = configErr
		env.fts.result = []app.FtsSearchKnowledgeBaseDocumentHit{{DocumentID: "docs_1"}}
		result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "hi",
		})
		requireNoError(t, err)
		if result.Errors == nil || result.Errors.Vector != configErr.Error() {
			t.Fatalf("errors = %#v", result.Errors)
		}
		if len(env.embeddings.calls) != 0 || len(env.chunks.calls) != 0 {
			t.Fatalf("ports after model error: embeddings=%d chunks=%d", len(env.embeddings.calls), len(env.chunks.calls))
		}
		if len(result.Documents) != 1 {
			t.Fatalf("documents = %#v", result.Documents)
		}
	})

	t.Run("knowledge base file lookup error is captured", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.kbFiles.err = errors.New("kb files down")
		env.fts.result = []app.FtsSearchKnowledgeBaseDocumentHit{{DocumentID: "docs_1"}}
		result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "hi",
		})
		requireNoError(t, err)
		if result.Errors == nil || result.Errors.Vector != "kb files down" {
			t.Fatalf("errors = %#v", result.Errors)
		}
		if len(env.embeddings.calls) != 1 || len(env.chunks.calls) != 0 {
			t.Fatalf("embedding/chunk calls = %d/%d", len(env.embeddings.calls), len(env.chunks.calls))
		}
		if len(result.Documents) != 1 {
			t.Fatalf("documents = %#v", result.Documents)
		}
	})
}

func TestSemanticSearchForChatTopKAndQueryTruncation(t *testing.T) {
	env := newSearchEnv("user-1", "")
	longQuery := strings.Repeat("a", 8001)
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: strPtr("f1"), FileName: strPtr("a.pdf"), Similarity: 0.9},
	}

	result, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		KnowledgeIDs: []string{"kb_1"},
		Query:        longQuery,
		TopK:         intPtr(0),
	})
	requireNoError(t, err)
	if len(env.embeddings.calls) != 1 {
		t.Fatalf("embedding calls = %d", len(env.embeddings.calls))
	}
	embedInput := env.embeddings.calls[0].Input
	if len(embedInput) != 8000 || embedInput != longQuery[:8000] {
		t.Fatalf("embedding input length = %d, want 8000 prefix", len(embedInput))
	}
	if len(env.chunks.calls) != 1 || env.chunks.calls[0].Params.Query != longQuery {
		t.Fatalf("chunk query was truncated or missing")
	}
	if len(env.chunks.calls[0].Params.FileIDs) != 0 || env.chunks.calls[0].Params.FileIDs == nil {
		t.Fatalf("chunk fileIds = %#v, want empty slice", env.chunks.calls[0].Params.FileIDs)
	}
	if len(env.fts.calls) != 1 {
		t.Fatalf("FTS calls = %d", len(env.fts.calls))
	}
	if env.fts.calls[0].Params.Query != longQuery || env.fts.calls[0].Params.TopK != 0 {
		t.Fatalf("FTS params = %#v", env.fts.calls[0].Params)
	}
	if env.chunks.calls[0].Params.TopK != 0 {
		t.Fatalf("chunk topK = %d, want 0", env.chunks.calls[0].Params.TopK)
	}
	if len(result.FileResults) != 0 {
		t.Fatalf("topK=0 file results = %#v", result.FileResults)
	}
	if len(result.Chunks) != 1 {
		t.Fatalf("chunks = %#v", result.Chunks)
	}

	// Emoji are 2 UTF-16 code units each; 4001 emoji are 8002 units, cut at 8000.
	env.embeddings.calls = nil
	emojiQuery := strings.Repeat("😀", 4001)
	_, err = env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: emojiQuery,
	})
	requireNoError(t, err)
	if got := env.embeddings.calls[0].Input; got != strings.Repeat("😀", 4000) {
		t.Fatalf("UTF-16 truncated input length = %d runes, want 4000 emoji", len([]rune(got)))
	}
}

func TestSemanticSearchForChatCancellationAndContext(t *testing.T) {
	t.Run("pre-canceled context", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := env.service("user-1", "").SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "q"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.embeddings.calls) != 0 || len(env.chunks.calls) != 0 || len(env.fts.calls) != 0 {
			t.Fatalf("canceled search touched ports")
		}
	})

	t.Run("cancellation during embedding propagates", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		env.embeddings.onCall = func(context.Context) { cancel() }
		_, err := env.service("user-1", "").SemanticSearchForChat(ctx, app.SemanticSearchInput{Query: "q"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.chunks.calls) != 0 {
			t.Fatalf("chunk search called after cancel")
		}
	})

	t.Run("nil context uses background", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		result, err := env.service("user-1", "").SemanticSearchForChat(nil, app.SemanticSearchInput{Query: "q"})
		//nolint:staticcheck // nil context is explicitly supported by the app layer.
		requireNoError(t, err)
		if len(env.chunks.calls) != 1 || len(result.Chunks) != 0 {
			t.Fatalf("chunk calls = %d result = %#v", len(env.chunks.calls), result)
		}
	})
}

func TestSemanticSearchForChatConfigAndInputIsolation(t *testing.T) {
	t.Run("nil service", func(t *testing.T) {
		var service *app.KnowledgeBaseSearchService
		_, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{Query: "q"})
		assertSearchErrorsIs(t, err, app.ErrSearchServiceRequired)
		requireErrorKind(t, err, app.ErrorKindInternal)
	})

	t.Run("missing ports are captured per path", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		config := env.config("user-1", "")
		config.Chunks = nil
		config.FTSDocuments = nil
		service := app.NewKnowledgeBaseSearchService(config)

		result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "q",
		})
		requireNoError(t, err)
		if result.Errors == nil || result.Errors.Vector == "" || result.Errors.BM25 == "" {
			t.Fatalf("errors = %#v", result.Errors)
		}
		rejection, ok := result.Rejections.Vector.(error)
		if !ok || !errors.Is(rejection, app.ErrSemanticChunkSearcherRequired) {
			t.Fatalf("vector rejection = %#v", result.Rejections.Vector)
		}
		bm25Rejection, ok := result.Rejections.BM25.(error)
		if !ok || !errors.Is(bm25Rejection, app.ErrKnowledgeBaseDocumentSearcherRequired) {
			t.Fatalf("bm25 rejection = %#v", result.Rejections.BM25)
		}
		if len(env.embeddings.calls) != 0 {
			t.Fatalf("embedding called with missing chunk searcher")
		}
	})

	t.Run("missing knowledge base file store only fails when expanding", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		config := env.config("user-1", "")
		config.KnowledgeBaseFiles = nil
		service := app.NewKnowledgeBaseSearchService(config)

		okResult, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{Query: "q"})
		requireNoError(t, err)
		if okResult.Errors != nil {
			t.Fatalf("no-KB search errors = %#v", okResult.Errors)
		}

		result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			KnowledgeIDs: []string{"kb_1"},
			Query:        "q",
		})
		requireNoError(t, err)
		rejection, ok := result.Rejections.Vector.(error)
		if !ok || !errors.Is(rejection, app.ErrKnowledgeBaseFileStoreRequired) {
			t.Fatalf("vector rejection = %#v", result.Rejections.Vector)
		}
	})

	t.Run("input slices are not mutated or aliased", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.kbFiles.result = []string{"f1"}
		fileIDs := []string{"f2"}
		knowledgeIDs := []string{"kb_1"}
		_, err := env.service("user-1", "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			FileIDs:      fileIDs,
			KnowledgeIDs: knowledgeIDs,
			Query:        "q",
		})
		requireNoError(t, err)
		if fileIDs[0] != "f2" || knowledgeIDs[0] != "kb_1" {
			t.Fatalf("inputs mutated: %#v %#v", fileIDs, knowledgeIDs)
		}
		// Mutating the caller slice afterwards must not change what was passed
		// (clone before goroutine).
		fileIDs[0] = "changed"
		if env.chunks.calls[0].Params.FileIDs[1] != "f2" {
			t.Fatalf("chunk fileIds = %#v", env.chunks.calls[0].Params.FileIDs)
		}
	})
}

func TestSemanticSearchForChatConcurrentScopesAreIsolated(t *testing.T) {
	env := newSearchEnv("user-a", "")
	env.chunks.result = []app.ChatSemanticSearchChunk{
		{ID: "c1", FileID: strPtr("f1"), FileName: strPtr("a.pdf"), Similarity: 0.9, Text: strPtr("aaa")},
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	start := make(chan struct{})
	run := func(userID, query string) {
		defer wg.Done()
		<-start
		result, err := env.service(userID, "").SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
			Query: query,
			TopK:  intPtr(1),
		})
		if err != nil {
			errs <- err
			return
		}
		if len(result.Chunks) != 1 || result.TotalResults != 1 {
			errs <- errors.New("unexpected result")
		}
	}
	wg.Add(2)
	go run("user-a", "a")
	go run("user-b", "b")
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if len(env.chunks.calls) != 2 {
		t.Fatalf("chunk calls = %d, want 2", len(env.chunks.calls))
	}
}
