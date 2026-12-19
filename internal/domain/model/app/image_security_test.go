package app_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestImageProviderCapabilitiesAndTypedErrors(t *testing.T) {
	generator := newImageGenerator(t, app.ImageOptions{})

	cases := []struct {
		name     string
		req      app.CreateImageRequest
		kind     app.ErrorKind
		contains string
	}{
		{
			name: "unknown provider",
			req: app.CreateImageRequest{
				Provider: "missing", Model: "gpt-image-1",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindUnknownProvider,
			contains: "unknown provider",
		},
		{
			name: "missing provider",
			req: app.CreateImageRequest{
				Model:  "gpt-image-1",
				Params: app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindInvalidInput,
			contains: "provider is required",
		},
		{
			name: "missing model",
			req: app.CreateImageRequest{
				Provider: "openai",
				Params:   app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindInvalidInput,
			contains: "model is required",
		},
		{
			name: "capability unsupported images",
			req: app.CreateImageRequest{
				Provider: "novision", Model: "m",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "does not support image generation",
		},
		{
			name: "capability unsupported chat",
			req: app.CreateImageRequest{
				Provider: "novision", Model: "m:image",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "does not support chat image generation",
		},
		{
			name: "chat-only provider rejects images mode",
			req: app.CreateImageRequest{
				Provider: "openrouter", Model: "m",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "does not support image generation",
		},
		{
			name: "dedicated override gap",
			req: app.CreateImageRequest{
				Provider: "fal", Model: "m",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "dedicated override",
		},
		{
			name: "adapter provider",
			req: app.CreateImageRequest{
				Provider: "adapter", Model: "m",
				Params: app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "requires dedicated adapter",
		},
		{
			name: "non-openai protocol",
			req: app.CreateImageRequest{
				Provider: "gem", Model: "m",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindImageUnsupported,
			contains: "not OpenAI-compatible",
		},
		{
			name: "missing credentials",
			req: app.CreateImageRequest{
				Provider: "openai", Model: "gpt-image-1",
				Params: app.ImageParams{Prompt: "p"},
			},
			kind:     app.ErrorKindCredentialsMissing,
			contains: "credential is missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := generator.CreateImage(context.Background(), tc.req)
			typed := requireErrorKind(t, err, tc.kind)
			if !strings.Contains(typed.Message, tc.contains) {
				t.Fatalf("message = %q, want substring %q", typed.Message, tc.contains)
			}
		})
	}
}

func TestImageOverrideGapWithEmbeddedRegistry(t *testing.T) {
	registry, err := providers.Load()
	if err != nil {
		t.Fatalf("load embedded manifests: %v", err)
	}
	generator := newImageGenerator(t, app.ImageOptions{Registry: registry})
	for _, providerID := range []string{"azure", "fal", "replicate", "vertexai", "comfyui"} {
		t.Run(providerID, func(t *testing.T) {
			_, err := generator.CreateImage(context.Background(), app.CreateImageRequest{
				Provider:    providerID,
				Model:       "image-model",
				Credentials: model.Credential{APIKey: testAPIKey},
				Params:      app.ImageParams{Prompt: "p"},
			})
			typed := requireErrorKind(t, err, app.ErrorKindImageUnsupported)
			if !strings.Contains(typed.Message, "not implemented") {
				t.Fatalf("message = %q", typed.Message)
			}
		})
	}
}

func TestImageAssemblyHeadersBaseURLAndErrorMapping(t *testing.T) {
	var (
		count  atomic.Int64
		gotReq atomic.Value
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		gotReq.Store(r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
	}))
	defer server.Close()
	registry := customImageRegistry(t, server.URL+"/override/v1")
	generator := newImageGenerator(t, app.ImageOptions{Registry: registry})
	req := app.CreateImageRequest{
		Provider:    "custom",
		Model:       "gpt-image-1",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/user/v1"},
		ExtraHeaders: map[string]string{
			"X-Caller": "caller-value",
		},
		Params: app.ImageParams{Prompt: "p"},
	}
	if _, err := generator.CreateImage(context.Background(), req); err != nil {
		t.Fatalf("create image: %v", err)
	}
	if count.Load() != 1 {
		t.Fatalf("requests = %d, want 1", count.Load())
	}
	header := gotReq.Load().(http.Header)
	if header.Get("Authorization") != "Bearer "+testAPIKey {
		t.Fatalf("auth = %q", header.Get("Authorization"))
	}
	if header.Get("X-Provider") != "provider-header" {
		t.Fatalf("provider header = %q", header.Get("X-Provider"))
	}
	if header.Get("X-Model") != "model-header" {
		t.Fatalf("model override header = %q", header.Get("X-Model"))
	}
	if header.Get("X-Caller") != "caller-value" {
		t.Fatalf("caller header = %q", header.Get("X-Caller"))
	}
	// Model override base_url wins over the user base URL; the request path
	// proves it because the server only serves the model endpoint path check
	// below via a dedicated handler test.
	t.Run("header auth scheme and extra header override", func(t *testing.T) {
		headerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/images/generations" {
				t.Errorf("path = %q", r.URL.Path)
			}
			if r.Header.Get("x-api-key") != "Key "+testAPIKey {
				t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
			}
			if r.Header.Get("X-Provider") != "caller-override" {
				t.Errorf("provider header = %q", r.Header.Get("X-Provider"))
			}
			if r.Header.Get("X-Override") != "1" {
				t.Errorf("override header = %q", r.Header.Get("X-Override"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
		}))
		defer headerServer.Close()
		gen := newImageGenerator(t, app.ImageOptions{})
		headerReq := app.CreateImageRequest{
			Provider:    "header",
			Model:       "m",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: headerServer.URL + "/v1"},
			ExtraHeaders: map[string]string{
				"X-Provider": "caller-override",
				"X-Override": "1",
			},
			Params: app.ImageParams{Prompt: "p"},
		}
		if _, err := gen.CreateImage(context.Background(), headerReq); err != nil {
			t.Fatalf("create image: %v", err)
		}
	})
}

func TestImageModelOverrideBaseURL(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
	}))
	defer server.Close()
	registry := customImageRegistry(t, server.URL+"/override/v1")
	generator := newImageGenerator(t, app.ImageOptions{Registry: registry})
	req := app.CreateImageRequest{
		Provider:    "custom",
		Model:       "gpt-image-1",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://unused.example.test/v1"},
		Params:      app.ImageParams{Prompt: "p"},
	}
	if _, err := generator.CreateImage(context.Background(), req); err != nil {
		t.Fatalf("create image: %v", err)
	}
	if gotPath != "/override/v1/images/generations" {
		t.Fatalf("path = %q, want model override base URL path", gotPath)
	}
}

func TestImageUpstreamErrorsRedactSecretsAndMapManifestRules(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-request-id", "req-123")
		switch r.URL.Path {
		case "/v1/images/generations":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(fmt.Sprintf(
				`{"error":{"message":"invalid key %s","type":"auth_%s","code":"code_%s"}}`,
				testAPIKey, testAPIKey, testAPIKey,
			)))
		case "/teapot/v1/images/generations":
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte(`{"error":{"message":"short and stout","type":"teapot"}}`))
		case "/server/v1/images/generations":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"boom","type":"server_error","code":"server_error"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	registry := customImageRegistry(t, server.URL+"/v1")
	generator := newImageGenerator(t, app.ImageOptions{Registry: registry})

	t.Run("401 echoes key and is redacted", func(t *testing.T) {
		req := app.CreateImageRequest{
			Provider:    "custom",
			Model:       "gpt-image-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized || typed.RequestID != "req-123" {
			t.Fatalf("unexpected error metadata: %+v", typed)
		}
		if typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		assertNoSecret(t, "error text", typed.Error())
		assertNoSecret(t, "error message", typed.Message)
		assertNoSecret(t, "error code", typed.Code)
		assertNoSecret(t, "upstream type", typed.UpstreamType)
		assertNoSecret(t, "response body", string(typed.Body))
	})

	t.Run("manifest error_mapping applies on 418", func(t *testing.T) {
		req := app.CreateImageRequest{
			Provider:    "custom",
			Model:       "model-without-base-override",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/teapot/v1"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusTeapot || typed.ErrorType != "provider_biz_error" {
			t.Fatalf("unexpected mapping: status=%d type=%q", typed.StatusCode, typed.ErrorType)
		}
		if typed.Message != "short and stout" {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("500 maps to provider biz error", func(t *testing.T) {
		req := app.CreateImageRequest{
			Provider:    "custom",
			Model:       "model-without-base-override",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/server/v1"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status = %d", typed.StatusCode)
		}
		if typed.ErrorType != "provider_biz_error" {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
	})
}

func TestImageCredentialsResolverErrorRedactsSecret(t *testing.T) {
	generator := newImageGenerator(t, app.ImageOptions{
		CredentialResolver: credentialResolverFunc(func(
			context.Context,
			model.CredentialRequest,
		) (model.Credential, error) {
			return model.Credential{}, fmt.Errorf("vault failed for %s", testAPIKey)
		}),
	})
	req := app.CreateImageRequest{
		Provider:    "openai",
		Model:       "gpt-image-1",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://api.openai.com/v1"},
		Params:      app.ImageParams{Prompt: "p"},
	}
	_, err := generator.CreateImage(context.Background(), req)
	typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
	assertNoSecret(t, "error text", typed.Error())
	assertNoSecret(t, "error message", typed.Message)
}

func TestImageSSRFGuardBlocksBaseURLAndReferences(t *testing.T) {
	t.Run("loopback base URL blocked by default policy before request", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
		}))
		defer server.Close()
		defaultClient, err := ssrf.New(ssrf.Config{})
		if err != nil {
			t.Fatalf("ssrf client: %v", err)
		}
		generator := newImageGenerator(t, app.ImageOptions{SSRFClient: defaultClient})
		req := app.CreateImageRequest{
			Provider:    "openai",
			Model:       "gpt-image-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err = generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if errors.Is(err, ssrf.ErrBlocked) != true {
			t.Fatalf("error should unwrap ssrf.ErrBlocked: %+v", typed)
		}
		if hits.Load() != 0 {
			t.Fatalf("server should not be reached, hits=%d", hits.Load())
		}
		assertNoSecret(t, "error text", typed.Error())
	})

	t.Run("metadata reference URL blocked before fetch", func(t *testing.T) {
		var apiHits atomic.Int64
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			apiHits.Add(1)
			return memoryResponse(http.StatusOK, "application/json", `{"data":[{"b64_json":"eA=="}]}`), nil
		})
		ssrfClient := publicHostSSRF(t)
		generator := newImageGenerator(t, app.ImageOptions{
			SSRFClient: ssrfClient,
			HTTPClient: client,
		})
		req := app.CreateImageRequest{
			Provider:    "openai",
			Model:       "gpt-image-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://api.example.test/v1"},
			Params: app.ImageParams{
				Prompt:    "p",
				ImageURLs: []string{"http://169.254.169.254/latest/meta-data/"},
			},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceBlocked)
		if apiHits.Load() != 0 {
			t.Fatalf("upstream API must not be called when reference blocked")
		}
		if strings.Contains(typed.Error(), "169.254.169.254") {
			t.Fatalf("error leaked internal URL: %q", typed.Error())
		}
	})

	t.Run("loopback reference URL blocked before fetch", func(t *testing.T) {
		var refHits atomic.Int64
		refServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			refHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(testPNGBytes)
		}))
		defer refServer.Close()
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusOK, "application/json", `{"data":[{"b64_json":"eA=="}]}`), nil
		})
		generator := newImageGenerator(t, app.ImageOptions{
			SSRFClient: publicHostSSRF(t),
			HTTPClient: client,
		})
		req := app.CreateImageRequest{
			Provider:    "openai",
			Model:       "gpt-image-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://api.example.test/v1"},
			Params: app.ImageParams{
				Prompt:   "p",
				ImageURL: stringPtr(refServer.URL + "/ref.png"),
			},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceBlocked)
		if refHits.Load() != 0 {
			t.Fatalf("reference server must not be reached")
		}
		if strings.Contains(typed.Error(), "127.0.0.1") {
			t.Fatalf("error leaked loopback URL: %q", typed.Error())
		}
	})
}

func publicHostSSRF(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{
		Lookup: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	})
	if err != nil {
		t.Fatalf("create public host ssrf client: %v", err)
	}
	return client
}

func TestImageReferenceGuardrails(t *testing.T) {
	var refContentType atomic.Value
	refContentType.Store("image/png")
	var refBody atomic.Value
	refBody.Store(testPNGBytes)
	var refStatus atomic.Int64
	refStatus.Store(http.StatusOK)
	refServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", refContentType.Load().(string))
		status := int(refStatus.Load())
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write(refBody.Load().([]byte))
	}))
	defer refServer.Close()

	var apiHits atomic.Int64
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
	}))
	defer apiServer.Close()
	baseURL := apiServer.URL + "/v1"

	dataURI := func(raw []byte, mimeType string) string {
		return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
	}

	t.Run("too many references", func(t *testing.T) {
		apiHits.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{
			ReferenceLimits: app.ImageReferenceLimits{MaxImages: 1},
		})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{testPNGDataURI(), testPNGDataURI()},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "too many reference images") {
			t.Fatalf("message = %q", typed.Message)
		}
		if apiHits.Load() != 0 {
			t.Fatalf("no API call expected")
		}
	})

	t.Run("per image byte limit", func(t *testing.T) {
		apiHits.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{
			ReferenceLimits: app.ImageReferenceLimits{MaxImageBytes: int64(len(testPNGBytes) - 1)},
		})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{testPNGDataURI()},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "exceeds") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("total byte limit across references", func(t *testing.T) {
		apiHits.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{
			ReferenceLimits: app.ImageReferenceLimits{
				MaxImageBytes: int64(len(testPNGBytes)),
				MaxTotalBytes: int64(len(testPNGBytes)) + 1,
			},
		})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{testPNGDataURI(), testPNGDataURI()},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "total limit") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("invalid reference content type", func(t *testing.T) {
		apiHits.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{dataURI([]byte("hello world"), "text/plain")},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "content type") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("remote reference non-2xx status fails", func(t *testing.T) {
		apiHits.Store(0)
		refStatus.Store(http.StatusNotFound)
		defer refStatus.Store(http.StatusOK)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{refServer.URL + "/missing.png"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "HTTP 404") {
			t.Fatalf("message = %q", typed.Message)
		}
		if strings.Contains(typed.Error(), refServer.URL) {
			t.Fatalf("error leaked reference URL: %q", typed.Error())
		}
	})

	t.Run("remote reference wrong content type fails", func(t *testing.T) {
		apiHits.Store(0)
		refContentType.Store("text/plain")
		refBody.Store([]byte("not an image"))
		defer func() {
			refContentType.Store("image/png")
			refBody.Store(testPNGBytes)
		}()
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{refServer.URL + "/wrong.png"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "content type") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func TestImageCancellationTimeoutAndBodyClose(t *testing.T) {
	t.Run("context canceled during upstream request", func(t *testing.T) {
		started := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Drain the request body so net/http starts its background read
			// (it only detects a client disconnect after the body is consumed),
			// which is what cancels r.Context() when the client cancels.
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		}))
		defer server.Close()
		generator := newImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-started
			cancel()
		}()
		req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled unwrap: %v", err)
		}
		_ = typed
	})

	t.Run("context deadline during upstream request", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
		}))
		defer server.Close()
		generator := newImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded unwrap: %v", err)
		}
	})

	t.Run("response body is closed on success and error", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status int
			body   string
		}{
			{"success", http.StatusOK, `{"data":[{"b64_json":"eA=="}]}`},
			{"error", http.StatusBadGateway, `{"error":{"message":"bad gateway","type":"server_error"}}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tracked := &closeTrackingBody{
					reader: strings.NewReader(tc.body),
				}
				client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
					return newResponseWithBody(
						tc.status,
						"application/json",
						tracked,
					), nil
				})
				generator := newImageGenerator(t, app.ImageOptions{HTTPClient: client})
				req := baseImageRequest("openai", "gpt-image-1", "http://127.0.0.1:9/v1")
				req.Params = app.ImageParams{Prompt: "p"}
				_, err := generator.CreateImage(context.Background(), req)
				if tc.status == http.StatusOK && err != nil {
					t.Fatalf("create image: %v", err)
				}
				if tc.status != http.StatusOK {
					requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
				}
				if !tracked.closed.Load() {
					t.Fatalf("response body was not closed")
				}
			})
		}
	})
}

func TestImageTracingSpanAndTraceparent(t *testing.T) {
	var gotTraceparent atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTraceparent.Store(r.Header.Get("traceparent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"eA=="}]}`))
	}))
	defer server.Close()
	exporter, tracer := newSpanRecorder(t)
	generator := newImageGenerator(t, app.ImageOptions{Tracer: tracer})
	req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
	req.Params = app.ImageParams{Prompt: "p"}
	if _, err := generator.CreateImage(context.Background(), req); err != nil {
		t.Fatalf("create image: %v", err)
	}
	if got, _ := gotTraceparent.Load().(string); got == "" {
		t.Fatalf("traceparent was not injected")
	}
	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	span := spans[0]
	if span.Name() != "model.image.generate" {
		t.Fatalf("span name = %q", span.Name())
	}
	attributes := map[attribute.Key]string{}
	for _, attr := range span.Attributes() {
		attributes[attr.Key] = attr.Value.AsString()
	}
	if attributes["provider"] != "openai" || attributes["model"] != "gpt-image-1" ||
		attributes["protocol"] != "openai_chat" {
		t.Fatalf("unexpected span attributes: %#v", attributes)
	}
}

func TestImageReferenceFetchTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
		return memoryResponse(http.StatusOK, "application/json", `{"data":[{"b64_json":"eA=="}]}`), nil
	})
	generator := newImageGenerator(t, app.ImageOptions{
		HTTPClient: client,
		ReferenceLimits: app.ImageReferenceLimits{
			FetchTimeout: 30 * time.Millisecond,
		},
	})
	req := baseImageRequest("openai", "gpt-image-1", "http://127.0.0.1:9/v1")
	req.Params = app.ImageParams{
		Prompt:    "p",
		ImageURLs: []string{server.URL + "/slow.png"},
	}
	_, err := generator.CreateImage(context.Background(), req)
	typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
	if !strings.Contains(typed.Message, "timed out") {
		t.Fatalf("message = %q", typed.Message)
	}
}
