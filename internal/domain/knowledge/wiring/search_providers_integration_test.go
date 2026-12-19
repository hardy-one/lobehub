package wiring_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func encryptEmbeddingKeyVaults(t *testing.T, payload map[string]any) string {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	t.Setenv(crypto.EnvKeyVaultsSecret, secret)
	t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal key vaults: %v", err)
	}
	encrypted, err := gateKeeper.Encrypt(string(encoded))
	if err != nil {
		t.Fatalf("encrypt key vaults: %v", err)
	}
	return encrypted
}

type embeddingHTTPCapture struct {
	Authorization string
	Path          string
	Body          map[string]any
}

func newEmbeddingHTTPServer(
	t *testing.T,
	responseBody string,
	status int,
) (*httptest.Server, func() embeddingHTTPCapture, func() int) {
	t.Helper()
	var (
		mu       sync.Mutex
		captured []embeddingHTTPCapture
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(request.Body).Decode(&body)
		mu.Lock()
		captured = append(captured, embeddingHTTPCapture{
			Authorization: request.Header.Get("Authorization"),
			Path:          request.URL.Path,
			Body:          body,
		})
		mu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, responseBody)
	}))
	return server,
		func() embeddingHTTPCapture {
			mu.Lock()
			defer mu.Unlock()
			if len(captured) == 0 {
				return embeddingHTTPCapture{}
			}
			return captured[len(captured)-1]
		},
		func() int {
			mu.Lock()
			defer mu.Unlock()
			return len(captured)
		}
}

func TestKnowledgeBaseSearchServiceConfiguredEmbeddingAndFTSWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBase(t, knowledgeBaseFixture{
		ID: "kb_a", UserID: "alice", Name: "KB A",
	})
	insertSearchFile(t, "file_a", "alice", "", "alpha.pdf", nil)
	insertKnowledgeBaseFileFixture(t, "", "kb_a", "file_a", "alice")
	queryVector := searchVector(map[int]float32{0: 1})
	insertSearchChunksAndEmbedding(t, "alice", "", "file_a", []store.ChunkInput{
		{Text: ptr("alpha chunk"), Index: intPtrSearch(0)},
	}, queryVector)
	insertDocument(t, documentFixture{
		ID: "docs_kb_a", UserID: "alice", KnowledgeBaseID: "kb_a",
		FileType: "custom/document", Title: "Kubernetes Guide", Filename: "kube.md",
		Content: ptr("kubernetes content"), SourceType: "api",
	})

	queryVectorJSON, err := json.Marshal(queryVector)
	if err != nil {
		t.Fatalf("marshal query vector: %v", err)
	}
	embeddingServer, lastEmbeddingRequest, embeddingCalls := newEmbeddingHTTPServer(
		t, `{"data":[{"embedding":`+string(queryVectorJSON)+`}]}`, http.StatusOK,
	)
	defer embeddingServer.Close()

	encryptedKeyVaults := encryptEmbeddingKeyVaults(t, map[string]any{
		"apiKey":  "vault-embedding-secret",
		"baseURL": embeddingServer.URL + "/v1",
	})
	execSQL(t, `INSERT INTO ai_providers (id, user_id, key_vaults, settings)
		VALUES ('openai', 'alice', $1, '{}'::jsonb)`, encryptedKeyVaults)

	ctx := testContext(t)
	var (
		observedMu   sync.Mutex
		observedMeta wiring.EmbeddingRequestMetadata
	)
	deployment := wiring.NewEnvDeploymentFilesConfigReader(func(string) string { return "" })
	newService := func(endpointOverride string) *app.KnowledgeBaseSearchService {
		config := wiring.KnowledgeSearchConfig{
			UserID:                "alice",
			EmbeddingConfig:       &wiring.EmbeddingProviderConfig{HTTPClient: embeddingServer.Client()},
			DeploymentFilesConfig: deployment,
		}
		config.EmbeddingConfig.OnRequest = func(_ context.Context, metadata wiring.EmbeddingRequestMetadata) {
			observedMu.Lock()
			observedMeta = metadata
			observedMu.Unlock()
		}
		if endpointOverride != "" {
			config.EmbeddingConfig.Endpoint = endpointOverride
		}
		return wiring.NewKnowledgeBaseSearchService(testDB, config)
	}

	t.Run("env pg_like provider with KeyVaults credentials and configured HTTP endpoint", func(t *testing.T) {
		t.Setenv("FTS_SEARCH_PROVIDER", "pg_like")
		service := newService("")
		topK := 10
		result, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "kubernetes",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("SemanticSearchForChat: %v", err)
		}
		if result.Errors != nil || result.Rejections != nil {
			t.Fatalf("unexpected errors/rejections: %#v / %#v", result.Errors, result.Rejections)
		}
		if len(result.Chunks) != 1 || len(result.Documents) != 1 || result.TotalResults != 2 {
			t.Fatalf("result = %#v", result)
		}
		if result.Chunks[0].Text == nil || *result.Chunks[0].Text != "alpha chunk" ||
			result.Chunks[0].Similarity < 0.999 {
			t.Fatalf("chunk = %#v", result.Chunks[0])
		}
		if result.Documents[0].DocumentID != "docs_kb_a" ||
			result.Documents[0].Title != "Kubernetes Guide" ||
			result.Documents[0].Snippet != "kubernetes content" ||
			result.Documents[0].KnowledgeBaseID != "kb_a" {
			t.Fatalf("document = %#v", result.Documents[0])
		}
		if embeddingCalls() == 0 {
			t.Fatal("embedding HTTP server was not called")
		}
		request := lastEmbeddingRequest()
		if request.Authorization != "Bearer vault-embedding-secret" ||
			request.Path != "/v1/embeddings" {
			t.Fatalf("embedding request = %#v", request)
		}
		if request.Body["model"] != app.DefaultFileEmbeddingModel ||
			request.Body["input"] != "kubernetes" ||
			request.Body["dimensions"] != float64(app.EmbeddingDimensions) ||
			request.Body["user"] != "alice" ||
			request.Body["encoding_format"] != "float" {
			t.Fatalf("embedding body = %#v", request.Body)
		}
		observedMu.Lock()
		metadata := observedMeta
		observedMu.Unlock()
		if metadata.Trigger != app.RequestTriggerSemanticSearch ||
			metadata.Dimensions != app.EmbeddingDimensions ||
			metadata.Provider != app.DefaultFileEmbeddingProvider ||
			metadata.Model != app.DefaultFileEmbeddingModel {
			t.Fatalf("observed embedding metadata = %#v", metadata)
		}
	})

	t.Run("env pg_search provider runs ParadeDB BM25 through the search service", func(t *testing.T) {
		var pgSearchInstalled bool
		if queryErr := testDB.QueryRowContext(
			ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search')`,
		).Scan(&pgSearchInstalled); queryErr != nil {
			t.Fatalf("check pg_search extension: %v", queryErr)
		}
		if !pgSearchInstalled {
			t.Skip("pg_search extension is not installed in the temporary database; " +
				"store SQL/sanitizer unit tests cover the dialect and the pg_like service path ran above")
		}
		t.Setenv("FTS_SEARCH_PROVIDER", "pg_search")
		service := newService("")
		topK := 10
		result, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "kubernetes",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("SemanticSearchForChat pg_search: %v", err)
		}
		if result.Errors != nil || result.Rejections != nil {
			t.Fatalf("unexpected errors/rejections: %#v / %#v", result.Errors, result.Rejections)
		}
		if len(result.Chunks) != 1 || len(result.Documents) != 1 {
			t.Fatalf("pg_search result = %#v", result)
		}
		if result.Documents[0].DocumentID != "docs_kb_a" ||
			result.Documents[0].Title != "Kubernetes Guide" ||
			result.Documents[0].Relevance <= 0 || result.Documents[0].Relevance > 3 {
			t.Fatalf("pg_search document = %#v", result.Documents[0])
		}
	})

	t.Run("embedding HTTP failure is isolated to the vector path error", func(t *testing.T) {
		t.Setenv("FTS_SEARCH_PROVIDER", "pg_like")
		failingServer, _, _ := newEmbeddingHTTPServer(
			t, `{"error":{"message":"upstream failed with vault-embedding-secret"}}`,
			http.StatusInternalServerError,
		)
		defer failingServer.Close()
		service := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID: "alice",
			EmbeddingConfig: &wiring.EmbeddingProviderConfig{
				Endpoint:   failingServer.URL + "/v1/embeddings",
				HTTPClient: failingServer.Client(),
			},
			DeploymentFilesConfig: deployment,
			FTSProvider:           wiring.FtsProviderPgLike,
		})
		topK := 10
		result, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "kubernetes",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("SemanticSearchForChat failing embedding: %v", err)
		}
		if result.Errors == nil || !strings.Contains(result.Errors.Vector, "status 500") ||
			strings.Contains(result.Errors.Vector, "vault-embedding-secret") ||
			!strings.Contains(result.Errors.Vector, "[redacted]") {
			t.Fatalf("vector error = %#v", result.Errors)
		}
		if result.Rejections == nil || result.Rejections.Vector == nil {
			t.Fatalf("rejections = %#v", result.Rejections)
		}
		if len(result.Chunks) != 0 || len(result.Documents) != 1 ||
			result.Documents[0].DocumentID != "docs_kb_a" {
			t.Fatalf("failure result = %#v", result)
		}
	})

	t.Run("empty embedding HTTP response maps to app ErrEmptyEmbeddingResponse", func(t *testing.T) {
		emptyServer, _, _ := newEmbeddingHTTPServer(t, `{"data":[]}`, http.StatusOK)
		defer emptyServer.Close()
		service := wiring.NewKnowledgeBaseSearchService(testDB, wiring.KnowledgeSearchConfig{
			UserID: "alice",
			EmbeddingConfig: &wiring.EmbeddingProviderConfig{
				Endpoint:   emptyServer.URL + "/v1/embeddings",
				HTTPClient: emptyServer.Client(),
			},
			DeploymentFilesConfig: deployment,
			FTSProvider:           wiring.FtsProviderPgLike,
		})
		topK := 10
		result, err := service.SemanticSearchForChat(ctx, app.SemanticSearchInput{
			Query:        "kubernetes",
			KnowledgeIDs: []string{"kb_a"},
			TopK:         &topK,
		})
		if err != nil {
			t.Fatalf("SemanticSearchForChat empty embedding: %v", err)
		}
		if result.Errors == nil ||
			!strings.Contains(result.Errors.Vector, "embedding response is empty") {
			t.Fatalf("empty embedding errors = %#v", result.Errors)
		}
		if len(result.Chunks) != 0 || len(result.Documents) != 1 {
			t.Fatalf("empty embedding result = %#v", result)
		}
	})
}
