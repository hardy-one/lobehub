package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	comfyUIErrorSecret = "oayjrk-hcka-ibzwo-632"
	comfyUICustomHdr   = "nrxkzb-hgrgn-qvsky-972"
)

func setComfyUITestState(h *comfyUITestHarness, update func(*comfyUITestState)) {
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	update(h.state)
}

func assertComfyUITextOmits(t *testing.T, label, text string, forbidden ...string) {
	t.Helper()
	for _, value := range forbidden {
		if value == "" {
			continue
		}
		if strings.Contains(text, value) {
			t.Fatalf("%s leaked %q: %q", label, value, text)
		}
	}
}

func assertComfyUISpanOmits(t *testing.T, span sdktrace.ReadOnlySpan, forbidden ...string) {
	t.Helper()
	assertComfyUITextOmits(t, "span name", span.Name(), forbidden...)
	assertComfyUITextOmits(t, "span status", span.Status().Description, forbidden...)
	for _, attr := range span.Attributes() {
		assertComfyUITextOmits(
			t,
			"span attribute "+string(attr.Key),
			fmt.Sprint(attr.Value.AsInterface()),
			forbidden...,
		)
	}
	for _, event := range span.Events() {
		assertComfyUITextOmits(t, "span event name", event.Name, forbidden...)
		for _, attr := range event.Attributes {
			assertComfyUITextOmits(
				t,
				"span event attribute "+string(attr.Key),
				fmt.Sprint(attr.Value.AsInterface()),
				forbidden...,
			)
		}
	}
}

func TestComfyUIImageGeneratorErrorMapping(t *testing.T) {
	type errorCase struct {
		name           string
		options        app.ImageOptions
		setup          func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest
		kind           app.ErrorKind
		errorType      providers.ErrorType
		status         int
		providerReason string
		reasonCode     string
		messageSubstr  string
		noRequests     bool
	}

	errorJSON := func(body string) func(*comfyUITestState) {
		return func(state *comfyUITestState) {
			state.promptStatus = http.StatusBadRequest
			state.promptErrorBody = body
		}
	}

	cases := []errorCase{
		{
			name: "service unreachable",
			setup: func(t *testing.T, _ *comfyUITestHarness) app.CreateImageRequest {
				return comfyUITestBaseRequest("http://127.0.0.1:9", app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamNetwork,
			errorType:      providers.ErrorProviderNetwork,
			providerReason: "ComfyUIServiceUnavailable",
			messageSubstr:  "connection refused",
		},
		{
			name: "system stats 401 connection failure",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.systemStatsStatus = http.StatusUnauthorized
				})
				req := comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
				req.Credentials.AuthType = "bearer"
				req.Credentials.APIKey = comfyUIErrorSecret
				return req
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorInvalidAPIKey,
			status:         http.StatusUnauthorized,
			providerReason: "InvalidProviderAPIKey",
			messageSubstr:  "HTTP 401: Unauthorized",
		},
		{
			name: "system stats 403 maps to connection failure",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.systemStatsStatus = http.StatusForbidden
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorInvalidAPIKey,
			status:         http.StatusForbidden,
			providerReason: "InvalidProviderAPIKey",
			messageSubstr:  "HTTP 403: Forbidden",
		},
		{
			name: "system stats 500 maps to connection failure",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.systemStatsStatus = http.StatusInternalServerError
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorInvalidAPIKey,
			status:         http.StatusInternalServerError,
			providerReason: "InvalidProviderAPIKey",
			messageSubstr:  "HTTP 500: Internal Server Error",
		},
		{
			name: "system stats non-JSON 2xx invalid response",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.systemStatsStatus = http.StatusOK
					state.systemStatsBody = "not json"
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamBiz,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "ComfyUIBizError",
			reasonCode:     "INVALID_RESPONSE",
			messageSubstr:  "Invalid response from ComfyUI server",
		},
		{
			name: "prompt 403 permission denied",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, errorJSON(`{"error":{"message":"forbidden"}}`))
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.promptStatus = http.StatusForbidden
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorPermissionDenied,
			status:         http.StatusForbidden,
			providerReason: "PermissionDenied",
			messageSubstr:  "forbidden",
		},
		{
			name: "prompt 500 service unavailable",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, errorJSON(`{"error":{"message":"boom"}}`))
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.promptStatus = http.StatusInternalServerError
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorProviderBiz,
			status:         http.StatusInternalServerError,
			providerReason: "ComfyUIServiceUnavailable",
			messageSubstr:  "boom",
		},
		{
			name: "prompt validation node errors",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, errorJSON(
					`{"error":{"type":"prompt_outputs_failed_validation","message":"Prompt outputs failed validation"},"node_errors":{"6":{"class_type":"KSampler","errors":[{"type":"value_not_in_list","message":"Sampler not found","details":"sampler_name"}]}}}`,
				))
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorProviderBiz,
			status:         http.StatusBadRequest,
			providerReason: "ComfyUIWorkflowError",
			messageSubstr:  "validation",
		},
		{
			name: "prompt validation missing model",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, errorJSON(
					`{"error":{"type":"prompt_outputs_failed_validation","message":"Prompt outputs failed validation: Value not in list: checkpoint 'flux1-schnell.safetensors'"}}`,
				))
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamBiz,
			errorType:      providers.ErrorModelNotFound,
			status:         http.StatusBadRequest,
			providerReason: "ModelNotFound",
			messageSubstr:  "flux1-schnell.safetensors",
		},
		{
			name: "history execution error",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.executionError = "CUDA out of memory"
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamBiz,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "ComfyUIWorkflowError",
			messageSubstr:  "CUDA out of memory",
		},
		{
			name: "empty workflow result",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.outputs = map[string]any{}
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindImageResponseInvalid,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "ComfyUIBizError",
			reasonCode:     "EMPTY_RESULT",
			messageSubstr:  "Empty result from ComfyUI workflow",
		},
		{
			name: "model not found",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.checkpoints = []string{}
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamBiz,
			errorType:      providers.ErrorModelNotFound,
			providerReason: "ModelNotFound",
			reasonCode:     "MODEL_NOT_FOUND",
			messageSubstr:  "Model not found: flux1-schnell.safetensors",
		},
		{
			name: "view output 500",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.viewStatus = http.StatusInternalServerError
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindUpstreamHTTP,
			errorType:      providers.ErrorProviderBiz,
			status:         http.StatusInternalServerError,
			providerReason: "ComfyUIServiceUnavailable",
			messageSubstr:  "Internal Server Error",
		},
		{
			name: "invalid output image",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.outputImage = []byte("not an image")
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindImageResponseInvalid,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "ComfyUIBizError",
			reasonCode:     "INVALID_RESPONSE",
			messageSubstr:  "Unable to read output image dimensions",
		},
		{
			name: "empty prompt is rejected before connecting",
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: ""})
			},
			kind:           app.ErrorKindInvalidInput,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "InvalidComfyUIArgs",
			messageSubstr:  "Prompt is required",
			noRequests:     true,
		},
		{
			name:    "output response exceeds limit",
			options: app.ImageOptions{MaxResponseBytes: 2048},
			setup: func(t *testing.T, h *comfyUITestHarness) app.CreateImageRequest {
				setComfyUITestState(h, func(state *comfyUITestState) {
					state.outputImage = comfyUITestPNG(t, 128, 128)
				})
				return comfyUITestBaseRequest(h.url, app.ImageParams{Prompt: "p"})
			},
			kind:           app.ErrorKindImageResponseInvalid,
			errorType:      providers.ErrorProviderBiz,
			providerReason: "ComfyUIBizError",
			reasonCode:     "RESPONSE_TOO_LARGE",
			messageSubstr:  "exceeds the maximum size of 2048 bytes",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			harness := newComfyUITestHarness(t, nil)
			req := tc.setup(t, harness)
			generator := newEmbeddedImageGenerator(t, tc.options)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := generator.CreateImage(ctx, req)
			typed := requireErrorKind(t, err, tc.kind)
			if typed.ErrorType != tc.errorType {
				t.Fatalf("errorType = %q, want %q (%v)", typed.ErrorType, tc.errorType, typed)
			}
			if typed.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", typed.StatusCode, tc.status)
			}
			if tc.providerReason != "" && typed.ProviderReason != tc.providerReason {
				t.Fatalf("providerReason = %q, want %q", typed.ProviderReason, tc.providerReason)
			}
			if tc.reasonCode != "" && typed.ReasonCode != tc.reasonCode {
				t.Fatalf("reasonCode = %q, want %q", typed.ReasonCode, tc.reasonCode)
			}
			if tc.messageSubstr != "" &&
				!strings.Contains(typed.Message, tc.messageSubstr) {
				t.Fatalf("message = %q, want substring %q", typed.Message, tc.messageSubstr)
			}
			assertComfyUITextOmits(
				t,
				"error",
				typed.Error()+"\n"+comfyUIErrorCauseString(typed),
				harness.url,
				strings.TrimPrefix(harness.url, "http://"),
				comfyUIErrorSecret,
			)
			if tc.noRequests {
				harness.state.mu.Lock()
				defer harness.state.mu.Unlock()
				if harness.state.systemStatsCalls != 0 || harness.state.promptCalls != 0 {
					t.Fatalf("requests were made: system_stats=%d prompt=%d",
						harness.state.systemStatsCalls, harness.state.promptCalls)
				}
			}
		})
	}
}

// comfyUIErrorCauseString returns the unwrapped cause text for redaction
// assertions without changing the public app.Error surface.
func comfyUIErrorCauseString(e *app.Error) string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func TestComfyUIImageGeneratorSSRF(t *testing.T) {
	t.Run("private baseURL is blocked before any request", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			SSRFClient: mustDefaultSSRFClient(t),
		})
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if typed.Message != "request target blocked by SSRF policy" {
			t.Fatalf("message = %q", typed.Message)
		}
		assertComfyUITextOmits(
			t,
			"error",
			typed.Error(),
			harness.url,
			strings.TrimPrefix(harness.url, "http://"),
		)
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.systemStatsCalls != 0 {
			t.Fatalf("blocked baseURL reached the server %d times", harness.state.systemStatsCalls)
		}
	})

	t.Run("private reference image URL is blocked before connecting", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{
			Prompt:   "edit",
			ImageURL: stringPtr("http://169.254.169.254/latest/meta-data"),
		})
		req.Model = "flux-kontext-dev"
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceBlocked)
		if typed.Message != "reference image destination blocked by SSRF policy" {
			t.Fatalf("message = %q", typed.Message)
		}
		assertComfyUITextOmits(t, "error", typed.Error(), "169.254.169.254")
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.systemStatsCalls != 0 {
			t.Fatalf("blocked reference still connected to ComfyUI")
		}
	})

	t.Run("non-http reference scheme is rejected", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{
			Prompt:   "edit",
			ImageURL: stringPtr("file:///etc/passwd"),
		})
		req.Model = "flux-kontext-dev"
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
		if !strings.Contains(typed.Message, "unsupported reference image URL") {
			t.Fatalf("message = %q", typed.Message)
		}
		harness.state.mu.Lock()
		defer harness.state.mu.Unlock()
		if harness.state.systemStatsCalls != 0 {
			t.Fatalf("unsupported reference still connected to ComfyUI")
		}
	})

	t.Run("redirect hop to metadata address is blocked", func(t *testing.T) {
		var calls atomic.Int64
		redirectServer := httptest.NewServer(http.HandlerFunc(func(
			writer http.ResponseWriter,
			request *http.Request,
		) {
			calls.Add(1)
			http.Redirect(
				writer,
				request,
				"http://169.254.169.254/latest/meta-data",
				http.StatusFound,
			)
		}))
		t.Cleanup(redirectServer.Close)

		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := comfyUITestBaseRequest(redirectServer.URL, app.ImageParams{Prompt: "p"})
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if typed.Message != "request target blocked by SSRF policy" {
			t.Fatalf("message = %q", typed.Message)
		}
		assertComfyUITextOmits(t, "error", typed.Error(), "169.254.169.254", "169.254")
		if calls.Load() != 1 {
			t.Fatalf("redirect server calls = %d, want 1", calls.Load())
		}
	})
}

func TestComfyUIImageGeneratorCancellationAndTimeout(t *testing.T) {
	t.Run("canceled before request", func(t *testing.T) {
		harness := newComfyUITestHarness(t, nil)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled unwrap: %v", err)
		}
	})

	t.Run("cancel during system_stats", func(t *testing.T) {
		started := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(
			writer http.ResponseWriter,
			request *http.Request,
		) {
			select {
			case started <- struct{}{}:
			default:
			}
			<-request.Context().Done()
		}))
		t.Cleanup(server.Close)

		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			<-started
			cancel()
		}()
		req := comfyUITestBaseRequest(server.URL, app.ImageParams{Prompt: "p"})
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled unwrap: %v", err)
		}
	})

	t.Run("deadline during history polling", func(t *testing.T) {
		harness := newComfyUITestHarness(t, func(state *comfyUITestState) {
			state.pendingPolls = 1_000_000
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded unwrap: %v", err)
		}
	})
}

func TestComfyUIImageGeneratorRedactionAndSpan(t *testing.T) {
	harness := newComfyUITestHarness(t, nil)
	host := strings.TrimPrefix(harness.url, "http://")
	setComfyUITestState(harness, func(state *comfyUITestState) {
		state.promptStatus = http.StatusUnauthorized
		state.promptErrorBody = fmt.Sprintf(
			`{"code":"bad_key_401","error":{"type":"auth_error","message":"key %s header %s base %s host %s"}}`,
			comfyUIErrorSecret,
			comfyUICustomHdr,
			harness.url,
			host,
		)
	})

	exporter, tracer := newSpanRecorder(t)
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{Tracer: tracer})
	req := comfyUITestBaseRequest(harness.url, app.ImageParams{Prompt: "p"})
	req.Credentials.AuthType = "custom"
	req.Credentials.APIKey = comfyUIErrorSecret
	req.Credentials.CustomHeaders = map[string]string{
		"X-Comfy-Custom": comfyUICustomHdr,
	}
	_, err := generator.CreateImage(context.Background(), req)
	typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)

	forbidden := []string{comfyUIErrorSecret, comfyUICustomHdr, harness.url, host}
	assertComfyUITextOmits(t, "error message", typed.Message, forbidden...)
	assertComfyUITextOmits(t, "error string", typed.Error(), forbidden...)
	assertComfyUITextOmits(t, "error cause", comfyUIErrorCauseString(typed), forbidden...)

	if typed.StatusCode != http.StatusUnauthorized ||
		typed.ErrorType != providers.ErrorInvalidAPIKey ||
		typed.ProviderReason != "InvalidProviderAPIKey" ||
		typed.Code != "bad_key_401" {
		t.Fatalf("unexpected typed error: %+v", typed)
	}

	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	assertComfyUISpanOmits(t, spans[0], forbidden...)
}
