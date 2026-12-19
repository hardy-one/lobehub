package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestVideoCreateRequestMatrix(t *testing.T) {
	t.Run("openai wraps input_reference and sends mapped fields", func(t *testing.T) {
		server, requests := newVideoCaptureServer(
			t,
			`{"id":"video-123","url":"https://cdn.example/video.mp4"}`,
		)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		ref := "http://127.0.0.1:9/reference.png"
		req := app.CreateVideoRequest{
			Provider: "openai",
			Model:    "sora-2.0",
			Params: app.RuntimeVideoGenParams{
				Prompt:   "A beautiful sunset over the ocean",
				Duration: float64Ptr(10),
				Size:     stringPtr("1280x720"),
				ImageURL: stringPtr(ref),
			},
			CallbackURL:             "https://callback.example/hook",
			PreviousInteractionID:   "previous-1",
			PreferredCompletionMode: app.VideoGenerationCompletionModeWebhook,
			Credentials:             model.Credential{APIKey: testAPIKey},
			ExtraHeaders:            map[string]string{"X-Caller": "caller-value"},
		}

		result, err := runtime.CreateVideo(context.Background(), req)
		if err != nil {
			t.Fatalf("create video: %v", err)
		}
		if result.InferenceID != "video-123" ||
			result.VideoURL != "https://cdn.example/video.mp4" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if result.CompletionMode != app.VideoGenerationCompletionModePolling {
			t.Fatalf("completion mode = %q, want polling", result.CompletionMode)
		}

		captured := nextVideoRequest(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/v1/videos" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		if got := captured.Headers.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content type = %q", got)
		}
		if got := captured.Headers.Get("X-Provider"); got != "provider-header" {
			t.Fatalf("provider header = %q", got)
		}
		if got := captured.Headers.Get("X-Caller"); got != "caller-value" {
			t.Fatalf("caller header = %q", got)
		}

		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "sora-2.0" || body["prompt"] != "A beautiful sunset over the ocean" {
			t.Fatalf("unexpected model/prompt body: %#v", body)
		}
		if body["seconds"] != "10" {
			t.Fatalf("seconds = %#v, want string 10", body["seconds"])
		}
		if body["size"] != "1280x720" {
			t.Fatalf("size = %#v", body["size"])
		}
		inputReference, ok := body["input_reference"].(map[string]any)
		if !ok || inputReference["image_url"] != ref {
			t.Fatalf("input_reference = %#v, want wrapped image_url", body["input_reference"])
		}
		if _, exists := body["callbackUrl"]; exists {
			t.Fatalf("callbackUrl must not be sent by the common path: %#v", body)
		}
		if _, exists := body["previousInteractionId"]; exists {
			t.Fatalf("previousInteractionId must not be sent: %#v", body)
		}
	})

	t.Run("non-openai keeps bare input_reference and credential base URL", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"video-456"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		zero := 0.0
		empty := ""
		ref := "http://127.0.0.1:9/reference.png"
		req := app.CreateVideoRequest{
			Provider:    "custom",
			Model:       "vllm-omni",
			Params:      app.RuntimeVideoGenParams{Prompt: "Continue this scene", Duration: &zero, Size: &empty, ImageURL: &ref},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/caller/v1"},
		}

		result, err := runtime.CreateVideo(context.Background(), req)
		if err != nil {
			t.Fatalf("create video: %v", err)
		}
		if result.InferenceID != "video-456" || result.VideoURL != "" {
			t.Fatalf("unexpected result: %+v", result)
		}

		captured := nextVideoRequest(t, requests)
		if captured.Path != "/caller/v1/videos" {
			t.Fatalf("path = %q, want credential base URL path", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["input_reference"] != ref {
			t.Fatalf("input_reference = %#v, want bare string", body["input_reference"])
		}
		if body["seconds"] != "0" {
			t.Fatalf("seconds = %#v, want string 0", body["seconds"])
		}
		if _, exists := body["size"]; exists {
			t.Fatalf("empty size must be omitted: %#v", body)
		}
	})

	t.Run("minimal request omits optional fields", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"video-min"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		req := baseVideoCreateRequest("custom", "video-model", server.URL+"/v1")
		req.Params.Prompt = "just a prompt"
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create video: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if len(body) != 2 || body["model"] != "video-model" || body["prompt"] != "just a prompt" {
			t.Fatalf("minimal body = %#v", body)
		}
	})

	t.Run("model ID mapping and model override base URL and headers", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"mapped-1"}`)
		registry := newCustomVideoRegistry(t, server.URL+"/override/v1")
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: registry,
			ModelIDMapping: map[string]string{
				"logical-video": "upstream-video",
			},
		})
		req := baseVideoCreateRequest("custom", "logical-video", "https://unused.example/v1")
		req.ExtraHeaders = map[string]string{"X-Caller": "caller-value"}

		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create video: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		if captured.Path != "/override/v1/videos" {
			t.Fatalf("path = %q, want model override base URL", captured.Path)
		}
		if got := captured.Headers.Get("X-Provider"); got != "provider-header" {
			t.Fatalf("provider header = %q", got)
		}
		if got := captured.Headers.Get("X-Model"); got != "model-header" {
			t.Fatalf("model header = %q", got)
		}
		if got := captured.Headers.Get("X-Caller"); got != "caller-value" {
			t.Fatalf("caller header = %q", got)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "upstream-video" {
			t.Fatalf("model = %#v, want mapped upstream model", body["model"])
		}
		if got := app.ResolveMappedModelID("logical-video", map[string]string{
			"logical-video": "upstream-video",
		}); got != "upstream-video" {
			t.Fatalf("direct mapped model = %q", got)
		}
		if got := app.ResolveMappedModelID("unmapped", map[string]string{
			"logical-video": "upstream-video",
		}); got != "unmapped" {
			t.Fatalf("unmapped model = %q", got)
		}
		capabilities := runtime.Capabilities("logical-video")
		if len(capabilities.CompletionModes) != 1 ||
			capabilities.CompletionModes[0] != app.VideoGenerationCompletionModePolling {
			t.Fatalf("capabilities = %+v", capabilities)
		}
	})

	t.Run("header auth scheme and caller override", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"header-1"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		req := app.CreateVideoRequest{
			Provider:    "header",
			Model:       "video-model",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey},
			ExtraHeaders: map[string]string{
				"X-Provider": "caller-override",
			},
		}
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create video: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		if got := captured.Headers.Get("x-api-key"); got != "Key "+testAPIKey {
			t.Fatalf("x-api-key = %q", got)
		}
		if got := captured.Headers.Get("X-Provider"); got != "caller-override" {
			t.Fatalf("X-Provider = %q", got)
		}
	})

	t.Run("openai responses family is accepted", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"responses-1"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		req := baseVideoCreateRequest("responses", "video-model", server.URL+"/v1")
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create video: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		if captured.Path != "/v1/videos" {
			t.Fatalf("path = %q", captured.Path)
		}
	})
}

func TestVideoCreateResponseAndValidationErrors(t *testing.T) {
	t.Run("successful alternative video_url field", func(t *testing.T) {
		server, _ := newVideoCaptureServer(t, `{"id":"video-alt","video_url":"https://cdn.example/alt.mp4"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		result, err := runtime.CreateVideo(
			context.Background(),
			baseVideoCreateRequest("custom", "video-model", server.URL+"/v1"),
		)
		if err != nil {
			t.Fatalf("create video: %v", err)
		}
		if result.VideoURL != "https://cdn.example/alt.mp4" {
			t.Fatalf("video URL = %q", result.VideoURL)
		}
	})

	t.Run("responses missing id, malformed JSON, and empty body are typed", func(t *testing.T) {
		cases := []struct {
			name     string
			response string
			contains string
		}{
			{name: "missing id", response: `{}`, contains: "missing id"},
			{name: "malformed JSON", response: `{"id":`, contains: "malformed JSON"},
			{name: "empty body", response: ``, contains: "empty body"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _ := newVideoCaptureServer(t, tc.response)
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry: newVideoRegistryAt(t, server.URL),
				})
				_, err := runtime.CreateVideo(
					context.Background(),
					baseVideoCreateRequest("custom", "video-model", server.URL+"/v1"),
				)
				typed := requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("upstream 401 maps classification and redacts credential fields", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-request-id", testAPIKey)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(fmt.Sprintf(
				`{"error":{"message":"invalid key %s","type":"auth_%s","code":"code_%s"}}`,
				testAPIKey,
				testAPIKey,
				testAPIKey,
			)))
		}))
		t.Cleanup(server.Close)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})

		_, err := runtime.CreateVideo(
			context.Background(),
			baseVideoCreateRequest("custom", "video-model", server.URL+"/v1"),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d", typed.StatusCode)
		}
		if typed.ErrorType != providers.ErrorInvalidAPIKey {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		for label, value := range map[string]string{
			"error text":    typed.Error(),
			"message":       typed.Message,
			"code":          typed.Code,
			"upstream type": typed.UpstreamType,
			"request id":    typed.RequestID,
			"response body": string(typed.Body),
		} {
			assertNoSecret(t, label, value)
		}
	})

	t.Run("manifest error mapping applies to create failures", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte(`{"error":{"message":"short and stout","type":"teapot"}}`))
		}))
		t.Cleanup(server.Close)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})

		_, err := runtime.CreateVideo(
			context.Background(),
			baseVideoCreateRequest("custom", "video-model", server.URL+"/v1"),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusTeapot ||
			typed.ErrorType != providers.ErrorProviderBiz ||
			typed.Message != "short and stout" {
			t.Fatalf("unexpected mapped error: %+v", typed)
		}
	})

	t.Run("provider, capability, and parameter validation", func(t *testing.T) {
		cases := []struct {
			name     string
			mutate   func(*app.CreateVideoRequest)
			kind     app.ErrorKind
			contains string
		}{
			{
				name:     "missing provider",
				mutate:   func(req *app.CreateVideoRequest) { req.Provider = "" },
				kind:     app.ErrorKindInvalidInput,
				contains: "provider is required",
			},
			{
				name:     "missing model",
				mutate:   func(req *app.CreateVideoRequest) { req.Model = "" },
				kind:     app.ErrorKindInvalidInput,
				contains: "model is required",
			},
			{
				name:     "missing prompt",
				mutate:   func(req *app.CreateVideoRequest) { req.Params.Prompt = " " },
				kind:     app.ErrorKindInvalidInput,
				contains: "prompt is required",
			},
			{
				name:     "non-finite duration",
				mutate:   func(req *app.CreateVideoRequest) { req.Params.Duration = float64Ptr(math.NaN()) },
				kind:     app.ErrorKindInvalidInput,
				contains: "duration must be a finite number",
			},
			{
				name:     "unknown provider",
				mutate:   func(req *app.CreateVideoRequest) { req.Provider = "missing" },
				kind:     app.ErrorKindUnknownProvider,
				contains: "unknown provider",
			},
			{
				name:     "missing credentials",
				mutate:   func(req *app.CreateVideoRequest) { req.Credentials.APIKey = "" },
				kind:     app.ErrorKindCredentialsMissing,
				contains: "credential is missing",
			},
			{
				name:     "provider without video capability",
				mutate:   func(req *app.CreateVideoRequest) { req.Provider = "novideo" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "does not support video generation",
			},
			{
				name:     "dedicated adapter",
				mutate:   func(req *app.CreateVideoRequest) { req.Provider = "adapter" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "requires dedicated adapter",
			},
			{
				name:     "non-openai protocol",
				mutate:   func(req *app.CreateVideoRequest) { req.Provider = "gem" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "not OpenAI-compatible",
			},
			{
				name: "invalid caller header",
				mutate: func(req *app.CreateVideoRequest) {
					req.ExtraHeaders = map[string]string{"X-Bad": "line\nbreak"}
				},
				kind:     app.ErrorKindInvalidInput,
				contains: "invalid extra header",
			},
		}
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, "https://unused.example.test"),
		})
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := baseVideoCreateRequest("openai", "video-model", "https://unused.example.test/v1")
				tc.mutate(&req)
				_, err := runtime.CreateVideo(context.Background(), req)
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("credential resolver failure redacts known key", func(t *testing.T) {
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, "https://unused.example.test"),
			CredentialResolver: credentialResolverFunc(func(
				context.Context,
				model.CredentialRequest,
			) (model.Credential, error) {
				return model.Credential{}, fmt.Errorf("vault failed for %s", testAPIKey)
			}),
		})
		req := baseVideoCreateRequest("openai", "video-model", "https://unused.example.test/v1")
		_, err := runtime.CreateVideo(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
		assertNoSecret(t, "resolver error", typed.Error())
		assertNoSecret(t, "resolver message", typed.Message)
	})
}

func TestVideoCreateSecurityLimitsAndCancellation(t *testing.T) {
	t.Run("base URL and reference URL are SSRF guarded without requests", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"must-not-exist"}`)
		req := baseVideoCreateRequest("openai", "video-model", server.URL+"/v1")

		blockedRuntime := newVideoRuntime(t, app.VideoOptions{
			Registry:   newVideoRegistryAt(t, server.URL),
			SSRFClient: mustDefaultSSRFClient(t),
		})
		_, err := blockedRuntime.CreateVideo(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if !errors.Is(err, ssrf.ErrBlocked) {
			t.Fatalf("expected errors.Is ssrf.ErrBlocked: %v", err)
		}
		if strings.Contains(typed.Error(), "127.0.0.1") ||
			strings.Contains(typed.Error(), server.URL) {
			t.Fatalf("error leaked internal URL: %q", typed.Error())
		}
		assertNoSecret(t, "ssrf error", typed.Error())
		assertNoVideoRequest(t, requests)

		referenceRuntime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		referenceReq := baseVideoCreateRequest("openai", "video-model", server.URL+"/v1")
		referenceReq.Params.ImageURL = stringPtr("http://169.254.169.254/latest/meta-data")
		_, err = referenceRuntime.CreateVideo(context.Background(), referenceReq)
		typed = requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if !strings.Contains(typed.Message, "reference URL") {
			t.Fatalf("message = %q", typed.Message)
		}
		if strings.Contains(typed.Error(), "169.254.169.254") {
			t.Fatalf("error leaked reference URL: %q", typed.Error())
		}
		assertNoVideoRequest(t, requests)
	})

	t.Run("response body cap and unconditional close", func(t *testing.T) {
		cases := []struct {
			name       string
			status     int
			body       string
			maxBytes   int64
			wantKind   app.ErrorKind
			wantError  bool
			wantResult bool
		}{
			{
				name:       "oversized body",
				status:     http.StatusOK,
				body:       `{"id":"12345678901234567890"}`,
				maxBytes:   16,
				wantKind:   app.ErrorKindVideoResponseInvalid,
				wantError:  true,
				wantResult: false,
			},
			{
				name:       "success body",
				status:     http.StatusOK,
				body:       `{"id":"ok"}`,
				maxBytes:   app.DefaultVideoResponseBytes,
				wantResult: true,
			},
			{
				name:       "upstream error body",
				status:     http.StatusInternalServerError,
				body:       `{"error":{"message":"boom"}}`,
				maxBytes:   app.DefaultVideoResponseBytes,
				wantKind:   app.ErrorKindUpstreamHTTP,
				wantError:  true,
				wantResult: false,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				body := &closeTrackingBody{reader: strings.NewReader(tc.body)}
				client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
					return newResponseWithBody(tc.status, "application/json", body), nil
				})
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry:   newVideoRegistryAt(t, "http://127.0.0.1:1"),
					HTTPClient: client,
					Limits:     app.VideoLimits{MaxResponseBytes: tc.maxBytes},
				})
				result, err := runtime.CreateVideo(
					context.Background(),
					baseVideoCreateRequest("openai", "video-model", "http://127.0.0.1:1/v1"),
				)
				if tc.wantError {
					requireErrorKind(t, err, tc.wantKind)
				} else if err != nil {
					t.Fatalf("create video: %v", err)
				}
				if tc.wantResult && (result == nil || result.InferenceID != "ok") {
					t.Fatalf("result = %+v", result)
				}
				if !body.closed.Load() {
					t.Fatal("response body was not closed")
				}
			})
		}
	})

	t.Run("pre-canceled context makes no request", func(t *testing.T) {
		server, requests := newVideoCaptureServer(t, `{"id":"never"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := runtime.CreateVideo(
			ctx,
			baseVideoCreateRequest("openai", "video-model", server.URL+"/v1"),
		)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", err)
		}
		assertNoVideoRequest(t, requests)
	})

	t.Run("in-flight cancellation and deadline close the request", func(t *testing.T) {
		for _, mode := range []string{"cancel", "timeout"} {
			t.Run(mode, func(t *testing.T) {
				started := make(chan struct{})
				release := make(chan struct{})
				var (
					startOnce   sync.Once
					releaseOnce sync.Once
				)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					startOnce.Do(func() {
						close(started)
					})
					<-release
				}))
				t.Cleanup(func() {
					releaseOnce.Do(func() { close(release) })
					server.Close()
				})
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry: newVideoRegistryAt(t, server.URL),
				})
				req := baseVideoCreateRequest("openai", "video-model", server.URL+"/v1")

				var (
					ctx    context.Context
					cancel context.CancelFunc
				)
				if mode == "cancel" {
					ctx, cancel = context.WithCancel(context.Background())
				} else {
					ctx, cancel = context.WithTimeout(context.Background(), 60*time.Millisecond)
				}
				defer cancel()
				done := make(chan error, 1)
				go func() {
					_, err := runtime.CreateVideo(ctx, req)
					done <- err
				}()
				select {
				case <-started:
				case <-time.After(2 * time.Second):
					t.Fatal("request did not reach server")
				}
				if mode == "cancel" {
					cancel()
				}
				var err error
				select {
				case err = <-done:
				case <-time.After(2 * time.Second):
					t.Fatal("create did not return after cancellation")
				}
				releaseOnce.Do(func() { close(release) })
				requireErrorKind(t, err, app.ErrorKindCanceled)
				if mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatalf("expected context.Canceled: %v", err)
				}
				if mode == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected context.DeadlineExceeded: %v", err)
				}
			})
		}
	})
}

func TestVideoProviderCoverageAndCompletionModes(t *testing.T) {
	registry, err := providers.Load()
	if err != nil {
		t.Fatalf("load embedded manifests: %v", err)
	}
	runtime := newVideoRuntime(t, app.VideoOptions{
		Registry:   registry,
		SSRFClient: mustDefaultSSRFClient(t),
	})

	for _, providerID := range []string{"openai", "magpie"} {
		t.Run("generic provider "+providerID, func(t *testing.T) {
			_, callErr := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
				Provider: providerID,
				Model:    "video-model",
				Params:   app.RuntimeVideoGenParams{Prompt: "p"},
				Credentials: model.Credential{
					APIKey:  testAPIKey,
					BaseURL: "http://127.0.0.1:1/v1",
				},
			})
			requireErrorKind(t, callErr, app.ErrorKindSSRFBlocked)
		})
	}

	for _, providerID := range []string{"anthropic", "vertexai"} {
		t.Run("unsupported provider "+providerID, func(t *testing.T) {
			_, callErr := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
				Provider: providerID,
				Model:    "video-model",
				Params:   app.RuntimeVideoGenParams{Prompt: "p"},
				Credentials: model.Credential{
					APIKey:  testAPIKey,
					BaseURL: "https://example.test/v1",
				},
			})
			requireErrorKind(t, callErr, app.ErrorKindVideoUnsupported)
		})
	}
	t.Run("unknown provider", func(t *testing.T) {
		_, callErr := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "does-not-exist",
			Model:    "video-model",
			Params:   app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{
				APIKey:  testAPIKey,
				BaseURL: "https://example.test/v1",
			},
		})
		requireErrorKind(t, callErr, app.ErrorKindUnknownProvider)
	})

	cases := []struct {
		name         string
		capabilities app.VideoGenerationCapabilities
		preferred    app.VideoGenerationCompletionMode
		callbackURL  string
		want         app.VideoGenerationCompletionMode
		wantErr      string
	}{
		{
			name: "preferred webhook falls back to polling capability",
			capabilities: app.VideoGenerationCapabilities{
				CompletionModes: []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModePolling},
			},
			preferred:   app.VideoGenerationCompletionModeWebhook,
			callbackURL: "https://callback.example/hook",
			want:        app.VideoGenerationCompletionModePolling,
		},
		{
			name: "webhook selected when supported and callback present",
			capabilities: app.VideoGenerationCapabilities{
				CompletionModes: []app.VideoGenerationCompletionMode{
					app.VideoGenerationCompletionModePolling,
					app.VideoGenerationCompletionModeWebhook,
				},
			},
			preferred:   app.VideoGenerationCompletionModeWebhook,
			callbackURL: "https://callback.example/hook",
			want:        app.VideoGenerationCompletionModeWebhook,
		},
		{
			name: "webhook-only capability requires callback URL",
			capabilities: app.VideoGenerationCapabilities{
				CompletionModes: []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModeWebhook},
			},
			preferred: app.VideoGenerationCompletionModePolling,
			wantErr:   "requires a webhook callback URL",
		},
		{
			name:         "empty capabilities fail",
			capabilities: app.VideoGenerationCapabilities{},
			wantErr:      "does not declare a supported completion mode",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := app.ResolveVideoCompletionMode(tc.capabilities, tc.preferred, tc.callbackURL)
			if tc.wantErr != "" {
				typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
				if !strings.Contains(typed.Message, tc.wantErr) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolve completion mode: %v", err)
			}
			if got != tc.want {
				t.Fatalf("completion mode = %q, want %q", got, tc.want)
			}
		})
	}
}

func assertNoVideoRequest(t *testing.T, requests <-chan capturedVideoRequest) {
	t.Helper()
	select {
	case request := <-requests:
		t.Fatalf("unexpected request reached handler: %s %s", request.Method, request.Path)
	default:
	}
}
