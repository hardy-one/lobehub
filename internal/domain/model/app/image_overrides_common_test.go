package app_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

type overrideDispatchCase struct {
	provider   string
	model      string
	baseSuffix string
	path       string
	response   string
}

func overrideDispatchCases() []overrideDispatchCase {
	return []overrideDispatchCase{
		{
			provider: "bfl", model: "flux-dev", baseSuffix: "", path: "/v1/flux-dev",
			response: `{"id":"task-1","polling_url":"__SERVER__/v1/get_result"}`,
		},
		{
			provider: "google", model: "gemini-2.5-flash-image:image", baseSuffix: "/v1", path: "/v1/v1beta/models/gemini-2.5-flash-image:generateContent",
			response: `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"aGk=","mimeType":"image/png"}}]}}]}`,
		},
		{
			provider: "hunyuan", model: "HY-Image-Lite", baseSuffix: "/v1", path: "/v1/api/image/lite",
			response: `{"data":[{"url":"https://cdn.example.test/hunyuan.png"}]}`,
		},
		{
			provider: "minimax", model: "image-01", baseSuffix: "/v1", path: "/v1/image_generation",
			response: `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/minimax.png"]}}`,
		},
		{
			provider: "qwen", model: "qwen-image-max", baseSuffix: "/compatible-mode/v1", path: "/api/v1/services/aigc/multimodal-generation/generation",
			response: `{"output":{"choices":[{"message":{"content":[{"image":"https://cdn.example.test/qwen.png"}]}}]}}`,
		},
		{
			provider: "siliconcloud", model: "m", baseSuffix: "/v1", path: "/v1/images/generations",
			response: `{"images":[{"url":"https://cdn.example.test/siliconcloud.png"}]}`,
		},
		{
			provider: "stepfun", model: "m", baseSuffix: "/v1", path: "/v1/images/generations",
			response: `{"data":[{"url":"https://cdn.example.test/stepfun.png"}]}`,
		},
		{
			provider: "volcengine", model: "m", baseSuffix: "/v1", path: "/v1/images/generations",
			response: `{"data":[{"url":"https://cdn.example.test/volcengine.png"}]}`,
		},
		{
			provider: "wenxin", model: "m", baseSuffix: "/v2", path: "/v2/images/generations",
			response: `{"data":[{"url":"https://cdn.example.test/wenxin.png"}]}`,
		},
		{
			provider: "xai", model: "m", baseSuffix: "/v1", path: "/v1/images/generations",
			response: `{"data":[{"url":"https://cdn.example.test/xai.png"}]}`,
		},
		{
			provider: "zhipu", model: "cogview-4", baseSuffix: "/v1", path: "/v1/images/generations",
			response: `{"data":[{"url":"https://cdn.example.test/zhipu.png"}]}`,
		},
	}
}

func TestImageOverrideDispatchAllElevenProviders(t *testing.T) {
	for _, tc := range overrideDispatchCases() {
		t.Run(tc.provider, func(t *testing.T) {
			var (
				postPath atomic.Value
				server   *httptest.Server
			)
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if tc.provider == "bfl" && r.Method == http.MethodGet {
					_, _ = io.WriteString(w, `{"status":"Ready","result":{"sample":"https://cdn.example.test/bfl.png"}}`)
					return
				}
				postPath.Store(r.URL.Path)
				body := strings.ReplaceAll(tc.response, "__SERVER__", server.URL)
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()

			generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
			req := baseImageRequest(tc.provider, tc.model, server.URL+tc.baseSuffix)
			req.Params = app.ImageParams{Prompt: "a cat"}
			result, err := generator.CreateImage(context.Background(), req)
			if err != nil {
				t.Fatalf("override dispatch failed: %v", err)
			}
			if result.ImageURL == "" {
				t.Fatalf("empty image URL")
			}
			if got := postPath.Load().(string); got != tc.path {
				t.Fatalf("request path = %q, want %q", got, tc.path)
			}
		})
	}
}

func TestImageDispatchKeepsGenericAndRemainingGaps(t *testing.T) {
	t.Run("non-gap provider still uses generic Images API path", func(t *testing.T) {
		var path atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"url":"https://cdn.example.test/generic.png"}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("generic image: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/generic.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if got := path.Load().(string); got != "/v1/images/generations" {
			t.Fatalf("generic path = %q", got)
		}
	})

	t.Run("remaining five gaps and unknown provider stay typed errors", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		for _, providerID := range []string{"azure", "fal", "replicate", "vertexai", "comfyui"} {
			t.Run(providerID, func(t *testing.T) {
				req := baseImageRequest(providerID, "image-model", "http://127.0.0.1:9/v1")
				req.Params = app.ImageParams{Prompt: "p"}
				_, err := generator.CreateImage(context.Background(), req)
				typed := requireErrorKind(t, err, app.ErrorKindImageUnsupported)
				if !strings.Contains(typed.Message, "dedicated override") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
		req := baseImageRequest("missing-provider", "m", "http://127.0.0.1:9/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindUnknownProvider)
	})
}

func overrideLifecyclePayloads(baseURL string) []app.CreateImageRequest {
	var out []app.CreateImageRequest
	for _, tc := range overrideDispatchCases() {
		req := baseImageRequest(tc.provider, tc.model, baseURL+tc.baseSuffix)
		req.Params = app.ImageParams{Prompt: "p"}
		out = append(out, req)
	}
	return out
}

func TestImageOverrideCanceledTimeoutSSRFAndResponseLimit(t *testing.T) {
	t.Run("canceled before request", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		for _, req := range overrideLifecyclePayloads("http://127.0.0.1:9") {
			req := req
			t.Run(req.Provider, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				_, err := generator.CreateImage(ctx, req)
				typed := requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(typed, context.Canceled) {
					t.Fatalf("expected context.Canceled: %v", typed)
				}
				assertNoSecret(t, "error", typed.Error())
			})
		}
	})

	t.Run("deadline while waiting for response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		for _, req := range overrideLifecyclePayloads(server.URL) {
			req := req
			t.Run(req.Provider, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
				defer cancel()
				_, err := generator.CreateImage(ctx, req)
				typed := requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(typed, context.DeadlineExceeded) {
					t.Fatalf("expected context.DeadlineExceeded: %v", typed)
				}
				assertNoSecret(t, "error", typed.Error())
			})
		}
	})

	t.Run("SSRF blocked before any request", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: mustDefaultSSRFClient(t)})
		for _, req := range overrideLifecyclePayloads(server.URL) {
			req := req
			t.Run(req.Provider, func(t *testing.T) {
				_, err := generator.CreateImage(context.Background(), req)
				typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
				assertNoSecret(t, "error", typed.Error())
			})
		}
		if hits.Load() != 0 {
			t.Fatalf("server reached despite SSRF block: %d", hits.Load())
		}
	})

	t.Run("response body limit applies to overrides", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Repeat("x", 128))
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{MaxResponseBytes: 8})
		for _, req := range overrideLifecyclePayloads(server.URL) {
			req := req
			t.Run(req.Provider, func(t *testing.T) {
				_, err := generator.CreateImage(context.Background(), req)
				typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
				if !strings.Contains(typed.Message, "exceeds limit") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
	})
}

func TestImageOverrideCredentialsMissing(t *testing.T) {
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	for _, tc := range overrideDispatchCases() {
		tc := tc
		t.Run(tc.provider, func(t *testing.T) {
			req := app.CreateImageRequest{
				Provider: tc.provider, Model: tc.model,
				Credentials: model.Credential{BaseURL: "http://127.0.0.1:9" + tc.baseSuffix},
				Params:      app.ImageParams{Prompt: "p"},
			}
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
			if typed.ErrorType != "invalid_api_key" {
				t.Fatalf("error = %+v", typed)
			}
		})
	}
}

func TestImageOverrideModelIDMapping(t *testing.T) {
	t.Run("minimax maps model id", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"base_resp":{"status_code":0,"status_msg":"ok"},"data":{"image_urls":["https://img/m"]}}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"image-01": "mapped-minimax-model"},
		})
		req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("minimax: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "mapped-minimax-model" {
			t.Fatalf("model = %#v", body["model"])
		}
	})

	t.Run("zhipu maps model id", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"data":[{"url":"https://img/z"}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"cogview-4": "mapped-zhipu-model"},
		})
		req := baseImageRequest("zhipu", "cogview-4", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("zhipu: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "mapped-zhipu-model" {
			t.Fatalf("model = %#v", body["model"])
		}
	})

	t.Run("google maps model id before generateContent", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"aGk=","mimeType":"image/png"}}]}}]}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"custom-image:image": "gemini-2.5-flash-image:image"},
		})
		req := baseImageRequest("google", "custom-image:image", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("google: %v", err)
		}
		if captured.path != "/v1beta/models/gemini-2.5-flash-image:generateContent" {
			t.Fatalf("path = %q", captured.path)
		}
	})

	t.Run("request model override wins over mapping", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"base_resp":{"status_code":0,"status_msg":"ok"},"data":{"image_urls":["https://img/m"]}}`)
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"image-01": "mapped-minimax-model"},
		})
		req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
		req.RequestModel = "request-model"
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("minimax: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "request-model" {
			t.Fatalf("model = %#v", body["model"])
		}
	})
}
