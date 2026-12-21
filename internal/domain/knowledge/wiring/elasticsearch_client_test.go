package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func esTestConfig(serverURL string) wiring.ElasticsearchFtsSearchConfig {
	return wiring.ElasticsearchFtsSearchConfig{
		APIKey:         "es-secret-key",
		IndexNamespace: "prod",
		URL:            serverURL,
	}
}

type capturedESSearch struct {
	Path          string
	Method        string
	Authorization string
	ContentType   string
	Body          map[string]any
}

func newFakeESServer(
	t *testing.T,
	handler func(request *http.Request, body map[string]any) (int, string),
) (*httptest.Server, func() []capturedESSearch, *int32) {
	t.Helper()
	var (
		mu       sync.Mutex
		captured []capturedESSearch
	)
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&calls, 1)
		raw, _ := io.ReadAll(request.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		captured = append(captured, capturedESSearch{
			Path:          request.URL.Path,
			Method:        request.Method,
			Authorization: request.Header.Get("Authorization"),
			ContentType:   request.Header.Get("Content-Type"),
			Body:          body,
		})
		mu.Unlock()
		status, responseBody := handler(request, body)
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, responseBody)
	}))
	t.Cleanup(server.Close)
	return server,
		func() []capturedESSearch {
			mu.Lock()
			defer mu.Unlock()
			return append([]capturedESSearch(nil), captured...)
		},
		&calls
}

func TestElasticsearchTransportAndConfigValidation(t *testing.T) {
	if _, err := wiring.ParseElasticsearchURL("not-a-url"); err == nil {
		t.Fatal("invalid URL should fail")
	}
	if _, err := wiring.ParseElasticsearchURL("https://user:pass@es.example.invalid:9200"); err == nil ||
		!strings.Contains(err.Error(), "embedded credentials") {
		t.Fatalf("embedded credentials error = %v", err)
	}
	if _, err := wiring.ParseElasticsearchURL("http://es.example.invalid:9200"); err == nil {
		t.Fatal("non-loopback plaintext HTTP without opt-in should fail")
	}
	if _, err := wiring.ParseElasticsearchURL("http://127.0.0.1:9200"); err != nil {
		t.Fatalf("loopback HTTP should be allowed: %v", err)
	}
	if _, err := wiring.ParseElasticsearchURL("http://es.internal:9200",
		wiring.ElasticsearchURLOptions{AllowInsecureHTTP: true}); err != nil {
		t.Fatalf("insecure opt-in should allow HTTP: %v", err)
	}

	// No API key requires explicit insecure opt-in.
	if _, err := wiring.ResolveElasticsearchTransport(wiring.ElasticsearchFtsSearchConfig{
		URL: "https://es.example.invalid:9200", IndexNamespace: "prod",
	}); err == nil {
		t.Fatal("missing API key without insecure opt-in should fail")
	}
	transport, err := wiring.ResolveElasticsearchTransport(wiring.ElasticsearchFtsSearchConfig{
		URL: "http://es.internal:9200", IndexNamespace: "prod", AllowInsecureHTTP: true,
	})
	if err != nil || transport.AuthorizationHeader != "" {
		t.Fatalf("insecure no-key transport = (%#v, %v)", transport, err)
	}
	// An API key must never cross plaintext HTTP to a non-loopback host.
	if _, err := wiring.ResolveElasticsearchTransport(wiring.ElasticsearchFtsSearchConfig{
		URL: "http://es.internal:9200", IndexNamespace: "prod", APIKey: "secret",
		AllowInsecureHTTP: true,
	}); err == nil || !strings.Contains(err.Error(), "plaintext HTTP") {
		t.Fatalf("plaintext API key error = %v", err)
	}
	transport, err = wiring.ResolveElasticsearchTransport(wiring.ElasticsearchFtsSearchConfig{
		URL: "https://es.example.invalid:9200", IndexNamespace: "prod", APIKey: "secret",
	})
	if err != nil || transport.AuthorizationHeader != "ApiKey secret" {
		t.Fatalf("authenticated transport = (%#v, %v)", transport, err)
	}
	// Loopback HTTP may carry an API key.
	if _, err := wiring.ResolveElasticsearchTransport(wiring.ElasticsearchFtsSearchConfig{
		URL: "http://127.0.0.1:9200", IndexNamespace: "prod", APIKey: "secret",
	}); err != nil {
		t.Fatalf("loopback authenticated transport: %v", err)
	}
	if _, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
		Config: wiring.ElasticsearchFtsSearchConfig{
			URL: "https://es.example.invalid:9200", APIKey: "secret",
		},
	}); err == nil || !strings.Contains(err.Error(), "namespace") {
		t.Fatalf("missing namespace error = %v", err)
	}

	// LoadElasticsearchFtsSearchConfig returns nil unless all conditions hold.
	config, err := wiring.LoadElasticsearchFtsSearchConfig(envLookup(map[string]string{
		"ES_URL": "http://es.internal:9200", "ES_INDEX_NAMESPACE": "dev",
	}))
	if err != nil || config != nil {
		t.Fatalf("missing API key config = (%#v, %v)", config, err)
	}
	config, err = wiring.LoadElasticsearchFtsSearchConfig(envLookup(map[string]string{
		"ES_URL":                 "http://es.internal:9200",
		"ES_INDEX_NAMESPACE":     "dev",
		"ES_ALLOW_INSECURE_HTTP": "true",
	}))
	if err != nil || config == nil || !config.AllowInsecureHTTP || config.IndexNamespace != "dev" {
		t.Fatalf("insecure config = (%#v, %v)", config, err)
	}
}

func TestElasticsearchFtsSearchHTTPClientSuccessMapping(t *testing.T) {
	response := `{
		"took": 3,
		"hits": {
			"total": {"value": 4},
			"hits": [
				{
					"_id": "docs_a",
					"_score": 10.0,
					"highlight": {"content": ["<em>kubernetes</em> guide"]},
					"_source": {
						"title": "Kube Guide",
						"filename": "kube.md",
						"file_id": "file_a",
						"knowledge_base_id": "kb_a",
						"updated_at": "2026-01-02T03:04:05Z"
					}
				},
				{
					"_id": "docs_b",
					"_score": 5.0,
					"highlight": {"content": ["second snippet"]},
					"_source": {
						"title": "Second",
						"knowledge_base_ids": ["kb_b", "kb_a"],
						"updated_at": "2026-01-03T00:00:00Z"
					}
				},
				{"_id": "docs_a", "_score": 4.0, "highlight": {"content": ["dup"]}, "_source": {}},
				{"_id": "docs_c", "_score": 0, "highlight": {}, "_source": {"filename": "fallback.md"}}
			]
		}
	}`
	server, captured, calls := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
		return http.StatusOK, response
	})
	client, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
		Config: esTestConfig(server.URL),
	})
	if err != nil {
		t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
	}

	ctx := testContext(t)
	hits, err := client.SearchKnowledgeBaseDocuments(ctx, app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{
			Query:            "  kubernetes-guide ",
			KnowledgeBaseIDs: []string{"kb_a"},
			TopK:             2,
			Usage:            app.KnowledgeBaseFTSUsage,
		})
	if err != nil {
		t.Fatalf("SearchKnowledgeBaseDocuments: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2 (deduped and limited): %#v", len(hits), hits)
	}
	if hits[0].DocumentID != "docs_a" || hits[0].Relevance != 1 ||
		hits[0].Title != "Kube Guide" || hits[0].Snippet != "<em>kubernetes</em> guide" ||
		hits[0].KnowledgeBaseID != "kb_a" || hits[0].FileID == nil || *hits[0].FileID != "file_a" ||
		!hits[0].UpdatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("hit 0 = %#v", hits[0])
	}
	if hits[1].DocumentID != "docs_b" || hits[1].Relevance != 2 ||
		hits[1].Title != "Second" || hits[1].Snippet != "second snippet" ||
		hits[1].KnowledgeBaseID != "kb_a" || hits[1].FileID != nil ||
		!hits[1].UpdatedAt.Equal(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("hit 1 = %#v", hits[1])
	}

	requests := captured()
	if len(requests) != 1 || atomic.LoadInt32(calls) != 1 {
		t.Fatalf("captured requests = %d, calls = %d", len(requests), atomic.LoadInt32(calls))
	}
	request := requests[0]
	if request.Path != "/prod-documents/_search" || request.Method != http.MethodPost ||
		request.Authorization != "ApiKey es-secret-key" ||
		!strings.HasPrefix(request.ContentType, "application/json") {
		t.Fatalf("request metadata = %+v", request)
	}
	if source, ok := request.Body["_source"].(bool); !ok || source {
		t.Fatalf("_source = %#v, want false", request.Body["_source"])
	}
	if size, ok := request.Body["size"].(float64); !ok || size != 8 {
		t.Fatalf("size = %#v, want 8", request.Body["size"])
	}
	queryBool := request.Body["query"].(map[string]any)["bool"].(map[string]any)
	filter := queryBool["filter"].([]any)
	filterJSON, _ := json.Marshal(filter)
	if !strings.Contains(string(filterJSON), `"user_id":"alice"`) ||
		!strings.Contains(string(filterJSON), `"knowledge_base_ids":["kb_a"]`) {
		t.Fatalf("filter = %s", filterJSON)
	}
	mustNot := queryBool["must_not"].([]any)
	mustNotJSON, _ := json.Marshal(mustNot)
	if !strings.Contains(string(mustNotJSON), `"field":"workspace_id"`) ||
		!strings.Contains(string(mustNotJSON), `"fts_search_sync_deleted":true`) ||
		!strings.Contains(string(mustNotJSON), `"file_type":"custom/folder"`) {
		t.Fatalf("must_not = %s", mustNotJSON)
	}
	must := queryBool["must"].([]any)
	multiMatch := must[0].(map[string]any)["multi_match"].(map[string]any)
	if multiMatch["operator"] != "and" || multiMatch["type"] != "best_fields" ||
		multiMatch["query"] != "kubernetes guide" {
		t.Fatalf("multi_match = %#v", multiMatch)
	}
	fields := multiMatch["fields"].([]any)
	if len(fields) != 3 || fields[0] != "title^4" || fields[1] != "slug^3" || fields[2] != "content" {
		t.Fatalf("fields = %#v", fields)
	}
	sortClauses := request.Body["sort"].([]any)
	sortJSON, _ := json.Marshal(sortClauses)
	if !strings.Contains(string(sortJSON), `"_score":"desc"`) ||
		!strings.Contains(string(sortJSON), `"id":"asc"`) {
		t.Fatalf("sort = %s", sortJSON)
	}
	if highlight, ok := request.Body["highlight"].(map[string]any); !ok ||
		highlight["fields"] == nil {
		t.Fatalf("highlight = %#v", request.Body["highlight"])
	}

	// Workspace public-agent visibility clause: no user_id fallback in should.
	hits, err = client.SearchKnowledgeBaseDocuments(ctx, app.SearchScope{
		UserID: "alice", WorkspaceID: "ws_1", CallerAgentVisibility: "public",
	}, app.KnowledgeBaseDocumentSearchParams{
		Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 1,
	})
	if err != nil || len(hits) != 1 {
		t.Fatalf("workspace public search = (%d hits, %v)", len(hits), err)
	}
	requests = captured()
	workspaceBody := requests[len(requests)-1].Body
	workspaceBool := workspaceBody["query"].(map[string]any)["bool"].(map[string]any)
	workspaceFilterJSON, _ := json.Marshal(workspaceBool["filter"])
	if !strings.Contains(string(workspaceFilterJSON), `"workspace_id":"ws_1"`) ||
		!strings.Contains(string(workspaceFilterJSON), `"visibility":"public"`) ||
		strings.Contains(string(workspaceFilterJSON), `"user_id":"alice"`) {
		t.Fatalf("workspace public filter = %s", workspaceFilterJSON)
	}

	// Blank query / empty knowledge bases short-circuit without HTTP.
	before := atomic.LoadInt32(calls)
	if hits, err := client.SearchKnowledgeBaseDocuments(ctx, app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{Query: "  ", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 2}); err != nil || len(hits) != 0 {
		t.Fatalf("blank query = (%#v, %v)", hits, err)
	}
	if hits, err := client.SearchKnowledgeBaseDocuments(ctx, app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", TopK: 2}); err != nil || len(hits) != 0 {
		t.Fatalf("empty KBs = (%#v, %v)", hits, err)
	}
	if atomic.LoadInt32(calls) != before {
		t.Fatalf("short-circuit calls changed from %d to %d", before, atomic.LoadInt32(calls))
	}
}

func TestElasticsearchFtsSearchHTTPClientEmptyResponse(t *testing.T) {
	server, _, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
		return http.StatusOK, `{"took":1,"hits":{"total":0,"hits":[]}}`
	})
	client, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
		Config: esTestConfig(server.URL),
	})
	if err != nil {
		t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
	}
	hits, err := client.SearchKnowledgeBaseDocuments(testContext(t), app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{Query: "nothing", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
	if err != nil {
		t.Fatalf("empty search: %v", err)
	}
	if hits == nil || len(hits) != 0 {
		t.Fatalf("empty hits = %#v, want non-nil empty slice", hits)
	}
}

func TestElasticsearchFtsSearchHTTPClientErrorMappingAndRedaction(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantCode   wiring.ElasticsearchFtsSearchErrorCode
		wantStatus int
	}{
		{"authentication", 401, `{"error":{"type":"security_exception","reason":"bad secret-reason"}}`, wiring.ElasticsearchErrorAuthentication, 401},
		{"authorization", 403, `{"error":{"type":"security_exception","reason":"forbidden secret-reason"}}`, wiring.ElasticsearchErrorAuthorization, 403},
		{"index not found status", 404, `{"error":{"reason":"no index secret-reason"}}`, wiring.ElasticsearchErrorIndexNotFound, 404},
		{"index not found type", 400, `{"error":{"type":"index_not_found_exception","reason":"secret-reason"}}`, wiring.ElasticsearchErrorIndexNotFound, 400},
		{"request too large", 413, `{"error":{"reason":"secret-reason"}}`, wiring.ElasticsearchErrorRequestTooLarge, 413},
		{"rate limited", 429, `{"error":{"reason":"secret-reason"}}`, wiring.ElasticsearchErrorRateLimited, 429},
		{"server error", 503, `{"error":{"reason":"secret-reason"}}`, wiring.ElasticsearchErrorServerError, 503},
		{"invalid query", 400, `{"error":{"type":"parsing_exception","reason":"secret-reason"}}`, wiring.ElasticsearchErrorInvalidQuery, 400},
		{"too many clauses", 400, `{"error":{"type":"too_many_clauses","reason":"secret-reason"}}`, wiring.ElasticsearchErrorTooManyClauses, 400},
		{"too many nested clauses", 400, `{"error":{"type":"too_many_nested_clauses","reason":"secret-reason"}}`, wiring.ElasticsearchErrorTooManyClauses, 400},
		{"unknown", 418, `{"error":{"reason":"secret-reason"}}`, wiring.ElasticsearchErrorUnknownHTTP, 418},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server, _, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
				return testCase.status, testCase.body
			})
			client, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
				Config: esTestConfig(server.URL),
			})
			if err != nil {
				t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
			}
			_, err = client.SearchKnowledgeBaseDocuments(testContext(t), app.SearchScope{UserID: "alice"},
				app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
			if err == nil {
				t.Fatal("search succeeded, want error")
			}
			var requestErr *wiring.ElasticsearchFtsSearchError
			if !errors.As(err, &requestErr) {
				t.Fatalf("error type = %T (%v), want *ElasticsearchFtsSearchError", err, err)
			}
			if requestErr.Code != testCase.wantCode || requestErr.StatusCode != testCase.wantStatus {
				t.Fatalf("error = %+v, want code=%s status=%d", requestErr, testCase.wantCode, testCase.wantStatus)
			}
			message := err.Error()
			for _, secret := range []string{"es-secret-key", "secret-reason", server.URL} {
				if strings.Contains(message, secret) {
					t.Fatalf("error message leaked %q: %s", secret, message)
				}
			}
		})
	}

	for _, testCase := range []struct {
		name string
		body string
	}{
		{"invalid json", `not-json secret-reason`},
		{"missing hits", `{"took":1}`},
		{"invalid hits array", `{"hits":{"hits":"bad secret-reason"}}`},
		{"missing id", `{"hits":{"hits":[{"_score":1}]}}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server, _, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
				return http.StatusOK, testCase.body
			})
			client, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
				Config: esTestConfig(server.URL),
			})
			if err != nil {
				t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
			}
			_, err = client.SearchKnowledgeBaseDocuments(testContext(t), app.SearchScope{UserID: "alice"},
				app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
			var requestErr *wiring.ElasticsearchFtsSearchError
			if !errors.As(err, &requestErr) || requestErr.Code != wiring.ElasticsearchErrorResponseParse {
				t.Fatalf("parse error = %v, want response_parse_error", err)
			}
			if strings.Contains(err.Error(), "secret-reason") || strings.Contains(err.Error(), "es-secret-key") {
				t.Fatalf("parse error leaked response content: %s", err)
			}
		})
	}
}

func TestElasticsearchFtsSearchHTTPClientTimeoutAndCancel(t *testing.T) {
	started := make(chan struct{}, 1)
	server, _, calls := newFakeESServer(t, func(request *http.Request, _ map[string]any) (int, string) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-request.Context().Done()
		return http.StatusOK, `{"hits":{"hits":[]}}`
	})
	client, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
		Config:         esTestConfig(server.URL),
		RequestTimeout: 60 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
	}

	_, err = client.SearchKnowledgeBaseDocuments(context.Background(), app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
	var requestErr *wiring.ElasticsearchFtsSearchError
	if !errors.As(err, &requestErr) || requestErr.Code != wiring.ElasticsearchErrorTimeout {
		t.Fatalf("timeout error = %v, want timeout", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error should unwrap to context.DeadlineExceeded: %v", err)
	}

	// Pre-canceled context short-circuits without an HTTP call.
	before := atomic.LoadInt32(calls)
	preCanceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.SearchKnowledgeBaseDocuments(preCanceled, app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
	if !errors.As(err, &requestErr) || requestErr.Code != wiring.ElasticsearchErrorCanceled ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled error = %v, want canceled", err)
	}
	if atomic.LoadInt32(calls) != before {
		t.Fatalf("pre-canceled request reached server: %d -> %d", before, atomic.LoadInt32(calls))
	}

	// In-flight cancellation maps to canceled and cancels the HTTP request.
	longClient, err := wiring.NewElasticsearchFtsSearchHTTPClient(nil, wiring.ElasticsearchFtsSearchClientOptions{
		Config:         esTestConfig(server.URL),
		RequestTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewElasticsearchFtsSearchHTTPClient long: %v", err)
	}
	inflightCtx, inflightCancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, searchErr := longClient.SearchKnowledgeBaseDocuments(inflightCtx, app.SearchScope{UserID: "alice"},
			app.KnowledgeBaseDocumentSearchParams{Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_a"}, TopK: 5})
		done <- searchErr
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive request")
	}
	inflightCancel()
	select {
	case err = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight search did not stop after cancel")
	}
	if !errors.As(err, &requestErr) || requestErr.Code != wiring.ElasticsearchErrorCanceled ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight cancel error = %v, want canceled", err)
	}
}

func TestElasticsearchFtsProviderFactoryAndService(t *testing.T) {
	response := `{"took":1,"hits":{"hits":[
		{"_id":"docs_es","_score":7.5,"highlight":{"content":["<em>es</em> snippet"]},
		 "_source":{"title":"ES Doc","file_id":"file_es","knowledge_base_id":"kb_es","updated_at":"2026-02-01T00:00:00Z"}}
	]}}`
	server, captured, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
		return http.StatusOK, response
	})

	config := wiring.ElasticsearchFtsSearchConfig{
		APIKey: "es-secret-key", IndexNamespace: "prod", URL: server.URL,
	}
	searcher, err := wiring.NewFtsDocumentSearcherWithOptions(nil, wiring.FtsProviderElasticsearch,
		wiring.FtsDocumentSearcherOptions{Elasticsearch: &config})
	if err != nil {
		t.Fatalf("NewFtsDocumentSearcherWithOptions: %v", err)
	}
	if _, ok := searcher.(*wiring.ElasticsearchFtsSearchHTTPClient); !ok {
		t.Fatalf("elasticsearch searcher type = %T", searcher)
	}
	if _, err := wiring.NewFtsDocumentSearcher(nil, wiring.FtsProviderElasticsearch); err == nil ||
		!strings.Contains(err.Error(), "configuration") {
		t.Fatalf("elasticsearch without config error = %v", err)
	}

	// Environment-driven factory through the service assembly.
	t.Setenv("ES_URL", server.URL)
	t.Setenv("ES_API_KEY", "es-secret-key")
	t.Setenv("ES_INDEX_NAMESPACE", "prod")
	t.Setenv("FTS_SEARCH_PROVIDER", "elasticsearch")
	service := wiring.NewKnowledgeBaseSearchService(nil, wiring.KnowledgeSearchConfig{
		UserID: "alice",
		Embedding: wiring.EmbeddingProviderFunc(func(
			context.Context, app.EmbeddingParams,
		) (app.EmbeddingResponse, error) {
			return app.EmbeddingResponse{}, errors.New("vector unavailable")
		}),
	})
	result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "es", KnowledgeIDs: []string{"kb_es"},
	})
	if err != nil {
		t.Fatalf("SemanticSearchForChat: %v", err)
	}
	if len(result.Documents) != 1 || result.Documents[0].DocumentID != "docs_es" ||
		result.Documents[0].Title != "ES Doc" || result.Documents[0].Snippet != "<em>es</em> snippet" ||
		result.Documents[0].KnowledgeBaseID != "kb_es" || result.Documents[0].FileID == nil ||
		*result.Documents[0].FileID != "file_es" {
		t.Fatalf("documents = %#v", result.Documents)
	}
	if result.Errors == nil || result.Errors.BM25 != "" || result.Errors.Vector == "" {
		t.Fatalf("errors = %#v", result.Errors)
	}
	if len(captured()) != 1 || captured()[0].Path != "/prod-documents/_search" {
		t.Fatalf("captured = %#v", captured())
	}

	// Explicit FTSConfig overrides environment and uses the injected HTTP client.
	server2, captured2, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
		return http.StatusOK, response
	})
	explicit := wiring.FtsSearchConfig{
		Provider: wiring.FtsProviderElasticsearch,
		Elasticsearch: &wiring.ElasticsearchFtsSearchConfig{
			APIKey: "es-secret-key", IndexNamespace: "explicit", URL: server2.URL,
		},
	}
	service2 := wiring.NewKnowledgeBaseSearchService(nil, wiring.KnowledgeSearchConfig{
		UserID:      "alice",
		FTSProvider: wiring.FtsProviderElasticsearch,
		FTSConfig:   &explicit,
		FTSHTTPClient: &http.Client{
			Timeout: 2 * time.Second,
		},
		Embedding: wiring.EmbeddingProviderFunc(func(
			context.Context, app.EmbeddingParams,
		) (app.EmbeddingResponse, error) {
			return app.EmbeddingResponse{}, errors.New("vector unavailable")
		}),
	})
	result2, err := service2.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query: "es", KnowledgeIDs: []string{"kb_es"},
	})
	if err != nil || len(result2.Documents) != 1 {
		t.Fatalf("explicit service = (%#v, %v)", result2, err)
	}
	if len(captured2()) != 1 || captured2()[0].Path != "/explicit-documents/_search" {
		t.Fatalf("explicit captured = %#v", captured2())
	}
}

func TestElasticsearchFtsSearchHTTPClientHydratesWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertKnowledgeBase(t, knowledgeBaseFixture{ID: "kb_es_pg", Name: "ES PG", UserID: "alice"})
	insertSearchFile(t, "file_es_pg_a", "alice", "", "a.pdf", nil)
	insertSearchFile(t, "file_es_pg_b", "alice", "", "b.pdf", nil)
	insertDocument(t, documentFixture{
		ID: "docs_es_pg_a", UserID: "alice", KnowledgeBaseID: "kb_es_pg",
		FileID: "file_es_pg_a", Title: "Kube Guide", Filename: "kube.md",
		Content: ptr("kubernetes content"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_es_pg_file", UserID: "alice",
		FileID: "file_es_pg_b", Title: "File Backed", Filename: "b.md",
		Content: ptr("kubernetes from file"), Visibility: "public",
	})
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_es_pg', 'file_es_pg_b', 'alice', NULL)`)
	insertDocument(t, documentFixture{
		ID: "docs_es_pg_bob", UserID: "bob", KnowledgeBaseID: "kb_es_pg",
		Title: "Bob Secret", Content: ptr("kubernetes bob"), Visibility: "public",
	})
	execSQL(t, `UPDATE documents SET updated_at = '2026-01-02T03:04:05Z' WHERE id = 'docs_es_pg_a'`)

	response := `{"hits":{"hits":[
		{"_id":"docs_es_pg_a","_score":10.0,"highlight":{"content":["pg highlight a"]}},
		{"_id":"docs_es_pg_file","_score":5.0,"highlight":{"content":["pg highlight file"]}},
		{"_id":"docs_es_pg_bob","_score":9.0,"highlight":{"content":["bob highlight"]}},
		{"_id":"docs_es_pg_missing","_score":8.0,"highlight":{"content":["missing"]}}
	]}}`
	server, _, _ := newFakeESServer(t, func(_ *http.Request, _ map[string]any) (int, string) {
		return http.StatusOK, response
	})
	client, err := wiring.NewElasticsearchFtsSearchHTTPClient(testDB, wiring.ElasticsearchFtsSearchClientOptions{
		Config: esTestConfig(server.URL),
	})
	if err != nil {
		t.Fatalf("NewElasticsearchFtsSearchHTTPClient: %v", err)
	}
	hits, err := client.SearchKnowledgeBaseDocuments(testContext(t), app.SearchScope{UserID: "alice"},
		app.KnowledgeBaseDocumentSearchParams{
			Query: "kubernetes", KnowledgeBaseIDs: []string{"kb_es_pg"}, TopK: 5,
		})
	if err != nil {
		t.Fatalf("SearchKnowledgeBaseDocuments: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("hydrated hits = %d, want 2: %#v", len(hits), hits)
	}
	if hits[0].DocumentID != "docs_es_pg_a" || hits[0].Title != "Kube Guide" ||
		hits[0].KnowledgeBaseID != "kb_es_pg" || hits[0].Snippet != "pg highlight a" ||
		hits[0].FileID == nil || *hits[0].FileID != "file_es_pg_a" ||
		hits[0].Relevance != 1 ||
		!hits[0].UpdatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("hydrated hit 0 = %#v", hits[0])
	}
	if hits[1].DocumentID != "docs_es_pg_file" || hits[1].Title != "File Backed" ||
		hits[1].KnowledgeBaseID != "kb_es_pg" || hits[1].Snippet != "pg highlight file" ||
		hits[1].FileID == nil || *hits[1].FileID != "file_es_pg_b" ||
		hits[1].Relevance != 2 {
		t.Fatalf("hydrated hit 1 = %#v", hits[1])
	}
}
