package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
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

type capturedEmbeddingRequest struct {
	Authorization string
	ContentType   string
	Method        string
	Path          string
	UserAgent     string
	Body          map[string]any
}

func captureEmbeddingHandler(
	t *testing.T,
	status int,
	responseBody string,
	captured *capturedEmbeddingRequest,
	calls *atomic.Int64,
	mu *sync.Mutex,
) http.HandlerFunc {
	t.Helper()
	return func(writer http.ResponseWriter, request *http.Request) {
		if calls != nil {
			calls.Add(1)
		}
		var body map[string]any
		if decodeErr := json.NewDecoder(request.Body).Decode(&body); decodeErr != nil && decodeErr != io.EOF {
			t.Errorf("decode embedding request body: %v", decodeErr)
		}
		if captured != nil && mu != nil {
			mu.Lock()
			*captured = capturedEmbeddingRequest{
				Authorization: request.Header.Get("Authorization"),
				ContentType:   request.Header.Get("Content-Type"),
				Method:        request.Method,
				Path:          request.URL.Path,
				UserAgent:     request.Header.Get("User-Agent"),
				Body:          body,
			}
			mu.Unlock()
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, responseBody)
	}
}

func TestOpenAICompatibleEmbeddingProviderRequestAndResponse(t *testing.T) {
	var (
		captured capturedEmbeddingRequest
		mu       sync.Mutex
		calls    atomic.Int64
	)
	server := httptest.NewServer(captureEmbeddingHandler(
		t,
		http.StatusOK,
		`{"data":[{"embedding":[0.5,0.25,-1]}]}`,
		&captured,
		&calls,
		&mu,
	))
	defer server.Close()

	var observed []wiring.EmbeddingRequestMetadata
	provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
		BaseURL:    server.URL + "/v1",
		APIKey:     "sk-test-key",
		HTTPClient: server.Client(),
		OnRequest: func(_ context.Context, metadata wiring.EmbeddingRequestMetadata) {
			observed = append(observed, metadata)
		},
	})
	response, err := provider.Embed(context.Background(), app.EmbeddingParams{
		UserID:      "alice",
		WorkspaceID: "ws_1",
		Provider:    "openai",
		Model:       "text-embedding-3-small",
		Input:       "semantic query",
		Dimensions:  1024,
		Trigger:     app.RequestTriggerSemanticSearch,
	})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("HTTP calls = %d, want 1", calls.Load())
	}
	mu.Lock()
	gotCaptured := captured
	mu.Unlock()
	if gotCaptured.Method != http.MethodPost || gotCaptured.Path != "/v1/embeddings" {
		t.Fatalf("request = %s %s, want POST /v1/embeddings", gotCaptured.Method, gotCaptured.Path)
	}
	if gotCaptured.Authorization != "Bearer sk-test-key" {
		t.Fatalf("Authorization = %q", gotCaptured.Authorization)
	}
	if gotCaptured.ContentType != "application/json" ||
		gotCaptured.UserAgent != "lobehub/2.3.9" {
		t.Fatalf("headers content-type=%q user-agent=%q",
			gotCaptured.ContentType, gotCaptured.UserAgent)
	}
	if gotCaptured.Body["model"] != "text-embedding-3-small" ||
		gotCaptured.Body["input"] != "semantic query" ||
		gotCaptured.Body["encoding_format"] != "float" ||
		gotCaptured.Body["user"] != "alice" {
		t.Fatalf("request body = %#v", gotCaptured.Body)
	}
	dimensions, ok := gotCaptured.Body["dimensions"].(float64)
	if !ok || dimensions != 1024 {
		t.Fatalf("dimensions = %#v, want 1024", gotCaptured.Body["dimensions"])
	}
	if len(response.Embeddings) != 1 || len(response.Embeddings[0]) != 3 ||
		math.Abs(float64(response.Embeddings[0][0])-0.5) > 1e-6 ||
		math.Abs(float64(response.Embeddings[0][1])-0.25) > 1e-6 ||
		math.Abs(float64(response.Embeddings[0][2])+1) > 1e-6 {
		t.Fatalf("embeddings = %#v", response.Embeddings)
	}
	if len(observed) != 1 {
		t.Fatalf("observed metadata = %#v", observed)
	}
	metadata := observed[0]
	if metadata.Provider != "openai" || metadata.Model != "text-embedding-3-small" ||
		metadata.Dimensions != 1024 || metadata.Trigger != app.RequestTriggerSemanticSearch ||
		metadata.UserID != "alice" || metadata.WorkspaceID != "ws_1" {
		t.Fatalf("observed metadata = %#v", metadata)
	}
}

func TestOpenAICompatibleEmbeddingProviderBatchInput(t *testing.T) {
	var (
		captured capturedEmbeddingRequest
		mu       sync.Mutex
	)
	server := httptest.NewServer(captureEmbeddingHandler(
		t,
		http.StatusOK,
		`{"data":[{"embedding":[0.5,0.25]},{"embedding":[-1,2]}]}`,
		&captured,
		nil,
		&mu,
	))
	defer server.Close()

	provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
		BaseURL:    server.URL + "/v1",
		APIKey:     "sk-test-key",
		HTTPClient: server.Client(),
	})
	response, err := provider.Embed(context.Background(), app.EmbeddingParams{
		UserID:     "alice",
		Provider:   "openai",
		Model:      "text-embedding-3-small",
		Input:      "first",
		Inputs:     []string{"first", "second"},
		Dimensions: 2,
		Trigger:    app.RequestTriggerFileEmbedding,
	})
	if err != nil {
		t.Fatalf("Embed batch: %v", err)
	}
	mu.Lock()
	gotCaptured := captured
	mu.Unlock()
	inputs, ok := gotCaptured.Body["input"].([]any)
	if !ok || len(inputs) != 2 ||
		inputs[0] != "first" || inputs[1] != "second" {
		t.Fatalf("batch input = %#v, want [first second]", gotCaptured.Body["input"])
	}
	if len(response.Embeddings) != 2 ||
		len(response.Embeddings[0]) != 2 || len(response.Embeddings[1]) != 2 ||
		response.Embeddings[0][0] != 0.5 || response.Embeddings[1][1] != 2 {
		t.Fatalf("batch embeddings = %#v", response.Embeddings)
	}
}

func TestOpenAICompatibleEmbeddingProviderEnvAndCustomKeyVaults(t *testing.T) {
	var (
		captured capturedEmbeddingRequest
		mu       sync.Mutex
	)
	server := httptest.NewServer(captureEmbeddingHandler(
		t, http.StatusOK, `{"data":[{"embedding":[1]}]}`, &captured, nil, &mu,
	))
	defer server.Close()

	t.Run("builtin provider reads deployment env proxy and key", func(t *testing.T) {
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			HTTPClient: server.Client(),
			Getenv: func(key string) string {
				switch key {
				case "OPENAI_API_KEY":
					return "env-secret"
				case "OPENAI_PROXY_URL":
					return server.URL + "/v1"
				default:
					return ""
				}
			},
		})
		if _, err := provider.Embed(context.Background(), app.EmbeddingParams{
			UserID: "alice", Provider: "openai", Model: "text-embedding-3-small",
			Input: "x", Dimensions: 1024, Trigger: app.RequestTriggerSemanticSearch,
		}); err != nil {
			t.Fatalf("Embed: %v", err)
		}
		mu.Lock()
		got := captured
		mu.Unlock()
		if got.Authorization != "Bearer env-secret" || got.Path != "/v1/embeddings" {
			t.Fatalf("request = %#v", got)
		}
	})

	t.Run("custom provider uses sdkType openai and injected KeyVaults", func(t *testing.T) {
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			HTTPClient: server.Client(),
			ProviderConfigs: fakeEmbeddingProviderConfigReader{
				record: &wiring.EmbeddingProviderRecord{
					KeyVaults: "encrypted-vaults",
					Settings:  map[string]any{"sdkType": "openai"},
				},
			},
			KeyVaultsDecryptor: func(encrypted, userID string) (map[string]any, error) {
				if encrypted != "encrypted-vaults" || userID != "alice" {
					return nil, errors.New("unexpected decrypt args")
				}
				return map[string]any{
					"apiKey":  "vault-secret",
					"baseURL": server.URL + "/custom/v1",
				}, nil
			},
		})
		if _, err := provider.Embed(context.Background(), app.EmbeddingParams{
			UserID: "alice", Provider: "my-custom", Model: "custom-embedding",
			Input: "hello", Dimensions: 1024, Trigger: app.RequestTriggerSemanticSearch,
		}); err != nil {
			t.Fatalf("Embed: %v", err)
		}
		mu.Lock()
		got := captured
		mu.Unlock()
		if got.Authorization != "Bearer vault-secret" || got.Path != "/custom/v1/embeddings" ||
			got.Body["model"] != "custom-embedding" {
			t.Fatalf("request = %#v", got)
		}
	})
}

type fakeEmbeddingProviderConfigReader struct {
	record *wiring.EmbeddingProviderRecord
	err    error
}

func (f fakeEmbeddingProviderConfigReader) GetEmbeddingProvider(
	context.Context, string, string, string,
) (*wiring.EmbeddingProviderRecord, error) {
	return f.record, f.err
}

func TestOpenAICompatibleEmbeddingProviderErrorsAndEmptyResponse(t *testing.T) {
	t.Run("HTTP error is sanitized and no secret leaks", func(t *testing.T) {
		server := httptest.NewServer(captureEmbeddingHandler(
			t,
			http.StatusUnauthorized,
			`{"error":{"message":"Incorrect API key provided: sk-secret"}}`,
			nil, nil, nil,
		))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "sk-secret",
			HTTPClient: server.Client(),
		})
		_, err := provider.Embed(context.Background(), app.EmbeddingParams{
			Provider: "openai", Model: "text-embedding-3-small", Input: "x", Dimensions: 1024,
		})
		var providerErr *wiring.EmbeddingProviderError
		if !errors.As(err, &providerErr) {
			t.Fatalf("err = %v, want *EmbeddingProviderError", err)
		}
		if providerErr.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d", providerErr.StatusCode)
		}
		if strings.Contains(err.Error(), "sk-secret") ||
			!strings.Contains(err.Error(), "[redacted]") ||
			!strings.Contains(err.Error(), "status 401") {
			t.Fatalf("sanitized error = %q", err.Error())
		}
	})

	t.Run("empty embeddings response returns empty slice without error", func(t *testing.T) {
		server := httptest.NewServer(captureEmbeddingHandler(
			t, http.StatusOK, `{"data":[]}`, nil, nil, nil,
		))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "key",
			HTTPClient: server.Client(),
		})
		response, err := provider.Embed(context.Background(), app.EmbeddingParams{
			Provider: "openai", Model: "m", Input: "x", Dimensions: 1024,
		})
		if err != nil {
			t.Fatalf("empty response err = %v", err)
		}
		if len(response.Embeddings) != 0 {
			t.Fatalf("empty response = %#v", response)
		}
	})

	t.Run("malformed response JSON returns error", func(t *testing.T) {
		server := httptest.NewServer(captureEmbeddingHandler(
			t, http.StatusOK, `{"data":`, nil, nil, nil,
		))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "key",
			HTTPClient: server.Client(),
		})
		if _, err := provider.Embed(context.Background(), app.EmbeddingParams{
			Provider: "openai", Model: "m", Input: "x", Dimensions: 1024,
		}); err == nil || !strings.Contains(err.Error(), "decode embedding response") {
			t.Fatalf("malformed response err = %v", err)
		}
	})

	t.Run("unsupported protocol is explicit and makes no network call", func(t *testing.T) {
		var calls atomic.Int64
		server := httptest.NewServer(captureEmbeddingHandler(
			t, http.StatusOK, `{"data":[]}`, nil, &calls, nil,
		))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "key",
			HTTPClient: server.Client(),
		})
		_, err := provider.Embed(context.Background(), app.EmbeddingParams{
			Provider: "anthropic", Model: "claude", Input: "x", Dimensions: 1024,
		})
		if !errors.Is(err, wiring.ErrEmbeddingProviderUnsupported) {
			t.Fatalf("err = %v, want ErrEmbeddingProviderUnsupported", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("network calls = %d, want 0", calls.Load())
		}
	})

	t.Run("missing credentials returns config error", func(t *testing.T) {
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Getenv: func(string) string { return "" },
		})
		_, err := provider.Embed(context.Background(), app.EmbeddingParams{
			Provider: "openai", Model: "m", Input: "x", Dimensions: 1024,
		})
		if !errors.Is(err, wiring.ErrEmbeddingProviderConfigRequired) {
			t.Fatalf("err = %v, want ErrEmbeddingProviderConfigRequired", err)
		}
	})
}

func TestOpenAICompatibleEmbeddingProviderCancellation(t *testing.T) {
	t.Run("pre-cancelled context makes no request", func(t *testing.T) {
		var calls atomic.Int64
		server := httptest.NewServer(captureEmbeddingHandler(
			t, http.StatusOK, `{"data":[]}`, nil, &calls, nil,
		))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "key",
			HTTPClient: server.Client(),
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := provider.Embed(ctx, app.EmbeddingParams{
			Provider: "openai", Model: "m", Input: "x", Dimensions: 1024,
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("calls = %d, want 0", calls.Load())
		}
	})

	t.Run("in-flight request is cancelled", func(t *testing.T) {
		started := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_ = json.NewDecoder(request.Body).Decode(&map[string]any{})
			close(started)
			<-request.Context().Done()
		}))
		defer server.Close()
		provider := wiring.NewOpenAICompatibleEmbeddingProvider(nil, wiring.EmbeddingProviderConfig{
			Endpoint:   server.URL + "/v1/embeddings",
			APIKey:     "key",
			HTTPClient: server.Client(),
		})
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, err := provider.Embed(ctx, app.EmbeddingParams{
				Provider: "openai", Model: "m", Input: "x", Dimensions: 1024,
			})
			errCh <- err
		}()
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("server did not receive embedding request")
		}
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("embedding call did not return after cancel")
		}
	})
}
