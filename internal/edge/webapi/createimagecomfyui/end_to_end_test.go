package createimagecomfyui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func newDefaultStackHandler(t *testing.T, opts func(*Options)) *Handler {
	t.Helper()
	options := Options{
		Authenticator: &stubAuthenticator{fn: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return okAuthOutcome(t, "user-1"), nil
		}},
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "internal-secret-abcdef"},
		Timeout:          5 * time.Second,
		SSRFClient:       loopbackSSRF(t),
		RequestTimeout:   2 * time.Second,
		PollInterval:     2 * time.Millisecond,
		PollTimeout:      2 * time.Second,
	}
	if opts != nil {
		opts(&options)
	}
	handler, err := New(options)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func postCreateImage(t *testing.T, handler *Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	if headers == nil {
		headers = jsonHeaders()
	}
	return doRequest(handler, http.MethodPost, RoutePath, body, headers)
}

func TestEndToEndSuccessWithFakeComfyUI(t *testing.T) {
	fake := newFakeComfyUI(t)
	handler := newDefaultStackHandler(t, nil)

	body := fmt.Sprintf(`{
		"model": "flux-dev",
		"params": {
			"prompt": "a red fox in snow",
			"negativePrompt": "blurry",
			"width": 320,
			"height": 200,
			"steps": 12,
			"cfg": 3.5,
			"seed": 12345,
			"samplerName": "euler",
			"scheduler": "simple",
			"aspectRatio": "16:9",
			"unknownParam": "ignored"
		},
		"options": {
			"baseURL": %q,
			"authType": "bearer",
			"apiKey": "comfy-api-key-value"
		}
	}`, fake.URL())

	rec := postCreateImage(t, handler, body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}

	var response comfyui.CreateImageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode CreateImageResponse: %v", err)
	}
	if !strings.HasPrefix(response.ImageURL, fake.URL()+"/view?") {
		t.Fatalf("imageUrl = %q, want %s/view?...", response.ImageURL, fake.URL())
	}
	if !strings.Contains(response.ImageURL, "filename=out.png") {
		t.Fatalf("imageUrl = %q, want filename=out.png", response.ImageURL)
	}
	if response.Width != 64 || response.Height != 48 {
		t.Fatalf("decoded size = %dx%d, want 64x48", response.Width, response.Height)
	}

	requests, prompts := fake.snapshot()
	if len(prompts) != 1 {
		t.Fatalf("prompt requests = %d, want 1", len(prompts))
	}
	graph, ok := prompts[0]["prompt"].(map[string]any)
	if !ok {
		t.Fatalf("prompt body missing graph: %#v", prompts[0])
	}
	nodeInputs := func(nodeID string) map[string]any {
		node, _ := graph[nodeID].(map[string]any)
		inputs, _ := node["inputs"].(map[string]any)
		if inputs == nil {
			t.Fatalf("node %s inputs missing in graph", nodeID)
		}
		return inputs
	}
	latent := nodeInputs("7")
	if latent["width"] != float64(320) || latent["height"] != float64(200) {
		t.Fatalf("latent width/height = %v/%v", latent["width"], latent["height"])
	}
	scheduler := nodeInputs("9")
	if scheduler["steps"] != float64(12) || scheduler["scheduler"] != "simple" {
		t.Fatalf("scheduler inputs = %#v", scheduler)
	}
	guidance := nodeInputs("6")
	if guidance["guidance"] != 3.5 {
		t.Fatalf("guidance = %v, want 3.5", guidance["guidance"])
	}
	noise := nodeInputs("13")
	if noise["noise_seed"] != float64(12345) {
		t.Fatalf("noise_seed = %v, want 12345", noise["noise_seed"])
	}
	clip := nodeInputs("5")
	if !strings.Contains(fmt.Sprint(clip["clip_l"]), "a red fox in snow") ||
		!strings.Contains(fmt.Sprint(clip["t5xxl"]), "a red fox in snow") {
		t.Fatalf("clip prompt inputs = %#v", clip)
	}
	sampler := nodeInputs("8")
	if sampler["sampler_name"] != "euler" {
		t.Fatalf("sampler inputs = %#v", sampler)
	}

	// The options bearer token must reach every ComfyUI endpoint.
	for _, path := range []string{"/system_stats", "/prompt", "/history/prompt-1", "/view"} {
		headers := fake.authHeadersFor(path)
		if len(headers) == 0 {
			t.Fatalf("no request recorded for %s", path)
		}
		for _, got := range headers {
			if got != "Bearer comfy-api-key-value" {
				t.Fatalf("%s Authorization = %q, want Bearer comfy-api-key-value", path, got)
			}
		}
	}
	seenPaths := map[string]bool{}
	for _, request := range requests {
		seenPaths[request.path] = true
	}
	for _, path := range []string{"/system_stats", "/object_info/CheckpointLoaderSimple", "/object_info", "/prompt", "/history/prompt-1", "/view"} {
		if !seenPaths[path] {
			t.Fatalf("fake ComfyUI did not receive %s (paths=%v)", path, seenPaths)
		}
	}
}

func TestEmptyPromptReturnsBadRequest(t *testing.T) {
	handler := newDefaultStackHandler(t, nil)
	rec := postCreateImage(t, handler, `{"model":"flux-dev","params":{"prompt":"   "}}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", rec.Code, rec.Body.String())
	}
	errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
	if errorType != "InvalidComfyUIArgs" || provider != "comfyui" {
		t.Fatalf("errorType=%q provider=%q", errorType, provider)
	}
	if message, _ := errorInfo["message"].(string); !strings.Contains(message, "Prompt is required") {
		t.Fatalf("message = %q, want Prompt is required", message)
	}
}

func TestEndToEndOptionsAuthHeaders(t *testing.T) {
	cases := []struct {
		name        string
		options     string
		wantHeaders map[string]string
		forbidAuth  bool
	}{
		{
			name:        "none",
			options:     `{}`,
			forbidAuth:  true,
			wantHeaders: map[string]string{},
		},
		{
			name:        "bearer",
			options:     `{"authType":"bearer","apiKey":"bearer-api-key"}`,
			wantHeaders: map[string]string{"Authorization": "Bearer bearer-api-key"},
		},
		{
			name:        "basic",
			options:     `{"authType":"basic","username":"lobe","password":"basic-password"}`,
			wantHeaders: map[string]string{"Authorization": comfyui.BasicAuthHeader("lobe", "basic-password")},
		},
		{
			name:        "custom",
			options:     `{"authType":"custom","customHeaders":{"X-Comfy-Token":"custom-header-value"}}`,
			wantHeaders: map[string]string{"X-Comfy-Token": "custom-header-value"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeComfyUI(t)
			handler := newDefaultStackHandler(t, nil)
			// Build the options object with baseURL injected.
			var options map[string]any
			rawOptions := strings.TrimSpace(tc.options)
			if err := json.Unmarshal([]byte(rawOptions), &options); err != nil {
				t.Fatalf("decode test options: %v", err)
			}
			options["baseURL"] = fake.URL()
			bodyBytes, err := json.Marshal(map[string]any{
				"model":   "flux-dev",
				"params":  map[string]any{"prompt": "auth headers"},
				"options": options,
			})
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			rec := postCreateImage(t, handler, string(bodyBytes), nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
			}
			for _, path := range []string{"/system_stats", "/prompt", "/view"} {
				recorded := fake.requestsFor(path)
				if len(recorded) == 0 {
					t.Fatalf("no request recorded for %s", path)
				}
				for _, request := range recorded {
					for name, want := range tc.wantHeaders {
						if got := request.header.Get(name); got != want {
							t.Fatalf("%s %s = %q, want %q", path, name, got, want)
						}
					}
					if tc.forbidAuth && request.header.Get("Authorization") != "" {
						t.Fatalf("%s unexpected Authorization = %q", path, request.header.Get("Authorization"))
					}
					if tc.name == "custom" && request.header.Get("Authorization") != "" {
						t.Fatalf("%s custom auth should not add Authorization", path)
					}
				}
			}
		})
	}
}

func (f *fakeComfyUI) requestsFor(path string) []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedRequest
	for _, request := range f.requests {
		if request.path == path {
			out = append(out, request)
		}
	}
	return out
}

func TestEndToEndReferenceImageUpload(t *testing.T) {
	referencePNG := testPNG(t, 64, 48)
	for _, field := range []string{"imageUrl", "imageUrls"} {
		t.Run(field, func(t *testing.T) {
			var referenceAuthHeaders []string
			referenceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				referenceAuthHeaders = append(referenceAuthHeaders, r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "image/png")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(referencePNG)
			}))
			t.Cleanup(referenceServer.Close)

			fake := newFakeComfyUI(t)
			handler := newDefaultStackHandler(t, nil)
			refURL := referenceServer.URL + "/ref.png"
			params := map[string]any{"prompt": "edit this image", "width": 320, "height": 200}
			if field == "imageUrl" {
				params["imageUrl"] = refURL
			} else {
				params["imageUrls"] = []string{refURL}
			}
			body, err := json.Marshal(map[string]any{
				"model":  "flux-dev",
				"params": params,
				"options": map[string]any{
					"baseURL":  fake.URL(),
					"authType": "bearer",
					"apiKey":   "upload-api-key",
				},
			})
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			rec := postCreateImage(t, handler, string(body), nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
			}
			fake.mu.Lock()
			uploads := append([][]byte(nil), fake.uploads...)
			fake.mu.Unlock()
			if len(uploads) != 1 {
				t.Fatalf("uploads = %d, want 1", len(uploads))
			}
			if len(uploads[0]) == 0 {
				t.Fatal("uploaded reference image is empty")
			}
			for _, header := range fake.authHeadersFor("/upload/image") {
				if header != "Bearer upload-api-key" {
					t.Fatalf("/upload/image Authorization = %q", header)
				}
			}
			for _, header := range referenceAuthHeaders {
				if header != "" {
					t.Fatalf("reference image download leaked Authorization = %q", header)
				}
			}
		})
	}
}

func TestEndToEndErrorMatrix(t *testing.T) {
	const apiKey = "matrix-api-key-secret"

	type testCase struct {
		name          string
		prepare       func(t *testing.T, fake *fakeComfyUI) string
		wantStatus    int
		wantErrorType string
	}

	cases := []testCase{
		{
			name: "service unavailable",
			prepare: func(t *testing.T, _ *fakeComfyUI) string {
				return closedLoopbackURL(t)
			},
			wantStatus:    http.StatusServiceUnavailable,
			wantErrorType: "ComfyUIServiceUnavailable",
		},
		{
			name: "system stats 401",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.systemStatsStatus = http.StatusUnauthorized
					f.systemStatsRaw = "unauthorized"
				})
				return fake.URL()
			},
			wantStatus:    http.StatusUnauthorized,
			wantErrorType: "InvalidProviderAPIKey",
		},
		{
			name: "model not found",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.checkpoints = []string{"someone-elses-model.safetensors"}
				})
				return fake.URL()
			},
			wantStatus:    http.StatusNotFound,
			wantErrorType: "ModelNotFound",
		},
		{
			name: "workflow validation failure",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.promptStatus = http.StatusBadRequest
					f.promptRaw = `{"error":{"type":"prompt_outputs_failed_validation","message":"Prompt outputs failed validation"},"node_errors":{"2":{"class_type":"CheckpointLoaderSimple","errors":[{"type":"value_not_in_list","message":"Value not in list","details":"ckpt_name"}]}}}`
				})
				return fake.URL()
			},
			wantStatus:    http.StatusInternalServerError,
			wantErrorType: "ComfyUIWorkflowError",
		},
		{
			name: "empty output",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.outputFile = ""
				})
				return fake.URL()
			},
			wantStatus:    http.StatusInternalServerError,
			wantErrorType: "ComfyUIBizError",
		},
		{
			name: "content policy",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.historyRaw = `{"prompt-1":{"status":{"completed":false,"status_str":"error","messages":[["execution_error",{"exception_message":"blocked by content policy","exception_type":"Exception","node_id":"10","node_type":"KSampler"}]]},"outputs":{}}}`
				})
				return fake.URL()
			},
			wantStatus:    http.StatusInternalServerError,
			wantErrorType: "ProviderContentPolicyViolation",
		},
		{
			name: "upstream 401",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.promptStatus = http.StatusUnauthorized
					f.promptRaw = `{"error":{"type":"authentication_error","message":"Unauthorized: invalid bearer token"}}`
				})
				return fake.URL()
			},
			wantStatus:    http.StatusUnauthorized,
			wantErrorType: "InvalidProviderAPIKey",
		},
		{
			name: "output is not an image",
			prepare: func(_ *testing.T, fake *fakeComfyUI) string {
				fake.set(func(f *fakeComfyUI) {
					f.viewPNG = []byte("not a png")
				})
				return fake.URL()
			},
			wantStatus:    http.StatusInternalServerError,
			wantErrorType: "ComfyUIBizError",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeComfyUI(t)
			baseURL := tc.prepare(t, fake)
			handler := newDefaultStackHandler(t, nil)
			body, err := json.Marshal(map[string]any{
				"model":  "flux-dev",
				"params": map[string]any{"prompt": "error matrix"},
				"options": map[string]any{
					"baseURL":  baseURL,
					"authType": "bearer",
					"apiKey":   apiKey,
				},
			})
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			rec := postCreateImage(t, handler, string(body), nil)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			payload := decodeMap(t, rec)
			errorType, provider, errorInfo := agentErrorFields(t, payload)
			if errorType != tc.wantErrorType {
				t.Fatalf("errorType = %q, want %q, body = %s", errorType, tc.wantErrorType, rec.Body.String())
			}
			if provider != "comfyui" {
				t.Fatalf("provider = %q, want comfyui", provider)
			}
			if message, _ := errorInfo["message"].(string); message == "" {
				t.Fatalf("error.message missing: %s", rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), apiKey) {
				t.Fatalf("response leaked apiKey: %s", rec.Body.String())
			}
			if host := hostOf(baseURL); host != "" && strings.Contains(rec.Body.String(), host) {
				t.Fatalf("response leaked baseURL host %q: %s", host, rec.Body.String())
			}
		})
	}
}

func closedLoopbackURL(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	return "http://" + addr
}

func hostOf(rawURL string) string {
	parsed, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err == nil && parsed.URL.Host != "" {
		return parsed.URL.Host
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(rawURL, "http://"), "https://")
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func TestTimeoutMapsToBadGateway(t *testing.T) {
	started := make(chan struct{}, 1)
	blockingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	t.Cleanup(blockingServer.Close)

	cases := []struct {
		name         string
		handlerLimit time.Duration
		requestLimit time.Duration
	}{
		{name: "handler timeout", handlerLimit: 80 * time.Millisecond},
		{name: "request context deadline", requestLimit: 80 * time.Millisecond},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newDefaultStackHandler(t, func(options *Options) {
				options.Timeout = tc.handlerLimit
				options.RequestTimeout = 2 * time.Second
			})
			body, _ := json.Marshal(map[string]any{
				"model":   "flux-dev",
				"params":  map[string]any{"prompt": "timeout"},
				"options": map[string]any{"baseURL": blockingServer.URL},
			})
			req := httptest.NewRequest(http.MethodPost, RoutePath, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tc.requestLimit > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), tc.requestLimit)
				defer cancel()
				req = req.WithContext(ctx)
			}
			rec := httptest.NewRecorder()
			start := time.Now()
			handler.ServeHTTP(rec, req)
			elapsed := time.Since(start)
			if elapsed > 2*time.Second {
				t.Fatalf("request took %s, want prompt timeout", elapsed)
			}
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502, body = %s", rec.Code, rec.Body.String())
			}
			errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
			if errorType != "ComfyUIServiceUnavailable" || provider != "comfyui" {
				t.Fatalf("errorType=%q provider=%q", errorType, provider)
			}
			if message, _ := errorInfo["message"].(string); !strings.Contains(strings.ToLower(message), "timed out") {
				t.Fatalf("message = %q, want timed out", message)
			}
		})
	}
}

func TestPollTimeoutMapsToBadGateway(t *testing.T) {
	fake := newFakeComfyUI(t)
	fake.set(func(f *fakeComfyUI) {
		// An empty history response means the workflow is still pending, so
		// the client keeps polling until PollTimeout elapses.
		f.historyRaw = `{}`
	})
	handler := newDefaultStackHandler(t, func(options *Options) {
		options.PollInterval = 5 * time.Millisecond
		options.PollTimeout = 80 * time.Millisecond
	})
	body, _ := json.Marshal(map[string]any{
		"model":   "flux-dev",
		"params":  map[string]any{"prompt": "poll timeout"},
		"options": map[string]any{"baseURL": fake.URL()},
	})
	start := time.Now()
	rec := postCreateImage(t, handler, string(body), nil)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("request took %s, want poll timeout", elapsed)
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502, body = %s", rec.Code, rec.Body.String())
	}
	errorType, _, _ := agentErrorFields(t, decodeMap(t, rec))
	if errorType != "ComfyUIServiceUnavailable" {
		t.Fatalf("errorType = %q, want ComfyUIServiceUnavailable", errorType)
	}
}

func TestCancellationAbortsWithoutPanic(t *testing.T) {
	started := make(chan struct{}, 1)
	blockingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	t.Cleanup(blockingServer.Close)

	handler := newDefaultStackHandler(t, func(options *Options) {
		options.Timeout = 0
		options.RequestTimeout = 5 * time.Second
	})
	body, _ := json.Marshal(map[string]any{
		"model":   "flux-dev",
		"params":  map[string]any{"prompt": "cancel"},
		"options": map[string]any{"baseURL": blockingServer.URL},
	})
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, RoutePath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()

	panics := make(chan any, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if recovered := recover(); recovered != nil {
				panics <- recovered
			}
		}()
		handler.ServeHTTP(rec, req)
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking ComfyUI server was never reached")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return after request cancellation")
	}
	select {
	case recovered := <-panics:
		t.Fatalf("handler panicked on cancellation: %v", recovered)
	default:
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("canceled request wrote body %q, want empty", rec.Body.String())
	}
}

func TestSSRFBlockedBaseURLAndReferenceImage(t *testing.T) {
	t.Run("base url", func(t *testing.T) {
		handler := newDefaultStackHandler(t, nil)
		body := `{"model":"flux-dev","params":{"prompt":"ssrf"},"options":{"baseURL":"http://169.254.169.254/base","authType":"bearer","apiKey":"ssrf-api-key"}}`
		rec := postCreateImage(t, handler, body, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500, body = %s", rec.Code, rec.Body.String())
		}
		errorType, provider, _ := agentErrorFields(t, decodeMap(t, rec))
		if errorType != "ComfyUIBizError" || provider != "comfyui" {
			t.Fatalf("errorType=%q provider=%q", errorType, provider)
		}
		if strings.Contains(rec.Body.String(), "169.254.169.254") {
			t.Fatalf("response leaked SSRF target: %s", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "ssrf-api-key") {
			t.Fatalf("response leaked API key: %s", rec.Body.String())
		}
	})

	t.Run("invalid base url", func(t *testing.T) {
		handler := newDefaultStackHandler(t, nil)
		body := `{"model":"flux-dev","params":{"prompt":"bad url"},"options":{"baseURL":"ftp://internal.example/secret"}}`
		rec := postCreateImage(t, handler, body, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body = %s", rec.Code, rec.Body.String())
		}
		errorType, _, _ := agentErrorFields(t, decodeMap(t, rec))
		if errorType != "InvalidComfyUIArgs" {
			t.Fatalf("errorType = %q, want InvalidComfyUIArgs", errorType)
		}
		if strings.Contains(rec.Body.String(), "internal.example") {
			t.Fatalf("response leaked base URL: %s", rec.Body.String())
		}
	})

	t.Run("reference image", func(t *testing.T) {
		fake := newFakeComfyUI(t)
		handler := newDefaultStackHandler(t, nil)
		body, _ := json.Marshal(map[string]any{
			"model":  "flux-dev",
			"params": map[string]any{"prompt": "ssrf ref", "imageUrl": "http://169.254.169.254/secret.png"},
			"options": map[string]any{
				"baseURL":  fake.URL(),
				"authType": "bearer",
				"apiKey":   "ssrf-ref-api-key",
			},
		})
		rec := postCreateImage(t, handler, string(body), nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500, body = %s", rec.Code, rec.Body.String())
		}
		errorType, _, _ := agentErrorFields(t, decodeMap(t, rec))
		if errorType != "ComfyUIBizError" {
			t.Fatalf("errorType = %q, want ComfyUIBizError", errorType)
		}
		if strings.Contains(rec.Body.String(), "169.254.169.254") {
			t.Fatalf("response leaked reference URL: %s", rec.Body.String())
		}
		fake.mu.Lock()
		uploads := len(fake.uploads)
		fake.mu.Unlock()
		if uploads != 0 {
			t.Fatalf("blocked reference image was uploaded %d times", uploads)
		}
	})
}

func TestSecretsRedactedFromErrorsAndLogs(t *testing.T) {
	const internalSecret = "internal-keyvault-secret-value-999"
	const apiKey = "comfy-api-key-secret-value-888"
	logs := &captureLogHandler{}

	fake := newFakeComfyUI(t)
	fake.set(func(f *fakeComfyUI) {
		f.promptHandler = func(w http.ResponseWriter, r *http.Request, _ []byte) {
			payload := map[string]any{
				"error": map[string]any{
					"type": "authentication_error",
					"message": "Invalid " + r.Header.Get("Authorization") +
						" for " + fake.URL() + "/prompt",
				},
			}
			writeJSONResponse(w, http.StatusUnauthorized, payload)
		}
	})

	handler := newDefaultStackHandler(t, func(options *Options) {
		options.KeyVaultsSecrets = &crypto.KeyVaultsSecrets{Active: internalSecret}
		options.Logger = slog.New(logs)
	})
	body, _ := json.Marshal(map[string]any{
		"model":  "flux-dev",
		"params": map[string]any{"prompt": "redaction"},
		"options": map[string]any{
			"baseURL":  fake.URL(),
			"authType": "bearer",
			"apiKey":   apiKey,
		},
	})
	headers := jsonHeaders()
	headers["Authorization"] = "Bearer " + internalSecret
	rec := postCreateImage(t, handler, string(body), headers)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401, body = %s", rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, secret := range []string{apiKey, internalSecret, hostOf(fake.URL())} {
		if strings.Contains(responseBody, secret) {
			t.Fatalf("response leaked %q: %s", secret, responseBody)
		}
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("logs leaked %q: %s", secret, logs.String())
		}
	}
	if !strings.Contains(responseBody, "[REDACTED]") {
		t.Fatalf("response did not mark redacted content: %s", responseBody)
	}
}

func TestCustomServiceFactoryErrorsAreRedacted(t *testing.T) {
	const secret = "factory-secret-value-777"
	const baseURL = "http://127.0.0.1:65530"
	logs := &captureLogHandler{}
	handler := newDefaultStackHandler(t, func(options *Options) {
		options.KeyVaultsSecrets = &crypto.KeyVaultsSecrets{Active: secret}
		options.ServiceFactory = func(context.Context, ServiceRequest) (ImageService, error) {
			return &stubImageService{fn: func(context.Context, comfyui.CreateImagePayload) (*comfyui.CreateImageResponse, error) {
				return nil, &comfyui.RuntimeError{
					ErrorType: comfyui.RuntimeErrorTypeComfyUIWorkflowError,
					Provider:  "other-provider",
					ErrorInfo: &comfyui.ComfyUIErrorInfo{
						Message: "boom " + secret + " at " + baseURL,
						Details: map[string]any{"baseURL": baseURL, "token": secret},
					},
				}
			}}, nil
		}
		options.Logger = slog.New(logs)
	})
	body, _ := json.Marshal(map[string]any{
		"model":   "flux-dev",
		"params":  map[string]any{"prompt": "factory error"},
		"options": map[string]any{"baseURL": baseURL},
	})
	rec := postCreateImage(t, handler, string(body), nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body = %s", rec.Code, rec.Body.String())
	}
	errorType, provider, errorInfo := agentErrorFields(t, decodeMap(t, rec))
	if errorType != "ComfyUIWorkflowError" || provider != "comfyui" {
		t.Fatalf("errorType=%q provider=%q", errorType, provider)
	}
	message, _ := errorInfo["message"].(string)
	if strings.Contains(message, secret) || strings.Contains(message, baseURL) {
		t.Fatalf("message leaked secret/url: %q", message)
	}
	if !strings.Contains(message, "[REDACTED]") {
		t.Fatalf("message = %q, want [REDACTED]", message)
	}
	if strings.Contains(rec.Body.String(), secret) || strings.Contains(logs.String(), secret) {
		t.Fatalf("secret leaked: body=%s logs=%s", rec.Body.String(), logs.String())
	}
}

type headerUserAuthenticator struct{}

func (headerUserAuthenticator) Authenticate(
	_ context.Context,
	_ authn.Transport,
	req authn.Request,
	_ authn.EdgeInfo,
) (*authn.AuthOutcome, error) {
	userID := strings.TrimSpace(req.HeaderValue("X-Test-User"))
	if userID == "" {
		return nil, nil
	}
	principal, err := kernel.NewBrowserSessionPrincipal(userID, "")
	if err != nil {
		return nil, err
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		return nil, err
	}
	return &authn.AuthOutcome{
		Actor:         actor,
		PrincipalType: kernel.PrincipalBrowserSession,
		Method:        "session",
	}, nil
}

func TestConcurrentRequestsIsolateIdentityAndParams(t *testing.T) {
	handler, err := New(Options{
		Authenticator:    headerUserAuthenticator{},
		KeyVaultsSecrets: &crypto.KeyVaultsSecrets{Active: "internal-secret-concurrent"},
		Timeout:          10 * time.Second,
		ServiceFactory: func(ctx context.Context, req ServiceRequest) (ImageService, error) {
			actor, _ := kernel.ActorContextFrom(ctx)
			userID := ""
			if actor != nil {
				userID = actor.UserID()
			}
			return &stubImageService{fn: func(_ context.Context, payload comfyui.CreateImagePayload) (*comfyui.CreateImageResponse, error) {
				time.Sleep(time.Duration(len(payload.Params.Prompt)%5) * time.Millisecond)
				return &comfyui.CreateImageResponse{
					ImageURL: "actor=" + userID + "|prompt=" + payload.Params.Prompt,
				}, nil
			}}, nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const requests = 32
	var wait sync.WaitGroup
	errs := make(chan error, requests)
	for i := 0; i < requests; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			prompt := fmt.Sprintf("prompt-%d", index)
			userID := fmt.Sprintf("user-%d", index)
			body, err := json.Marshal(map[string]any{
				"model":  "flux-dev",
				"params": map[string]any{"prompt": prompt},
				"options": map[string]any{
					"baseURL": fmt.Sprintf("http://127.0.0.1:%d", 9000+index),
					"apiKey":  fmt.Sprintf("key-%d", index),
				},
			})
			if err != nil {
				errs <- err
				return
			}
			headers := jsonHeaders()
			headers["X-Test-User"] = userID
			rec := doRequest(handler, http.MethodPost, RoutePath, string(body), headers)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("request %d status=%d body=%s", index, rec.Code, rec.Body.String())
				return
			}
			var response comfyui.CreateImageResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				errs <- fmt.Errorf("request %d decode: %w", index, err)
				return
			}
			want := "actor=" + userID + "|prompt=" + prompt
			if response.ImageURL != want {
				errs <- fmt.Errorf("request %d got %q, want %q", index, response.ImageURL, want)
			}
		}(i)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestConcurrentDefaultStackDoesNotCrossConfig(t *testing.T) {
	fakeA := newFakeComfyUI(t)
	fakeA.set(func(f *fakeComfyUI) { f.outputFile = "A.png" })
	fakeB := newFakeComfyUI(t)
	fakeB.set(func(f *fakeComfyUI) { f.outputFile = "B.png" })
	handler := newDefaultStackHandler(t, func(options *Options) {
		options.Authenticator = &stubAuthenticator{}
		options.KeyVaultsSecrets = &crypto.KeyVaultsSecrets{Active: "internal-secret-concurrent"}
	})

	const requests = 20
	var wait sync.WaitGroup
	errs := make(chan error, requests)
	for i := 0; i < requests; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			fake, apiKey, wantFile := fakeA, "api-key-A", "A.png"
			if index%2 == 1 {
				fake, apiKey, wantFile = fakeB, "api-key-B", "B.png"
			}
			body, err := json.Marshal(map[string]any{
				"model":  "flux-dev",
				"params": map[string]any{"prompt": fmt.Sprintf("concurrent-%d", index)},
				"options": map[string]any{
					"baseURL":  fake.URL(),
					"authType": "bearer",
					"apiKey":   apiKey,
				},
			})
			if err != nil {
				errs <- err
				return
			}
			headers := jsonHeaders()
			headers["Authorization"] = "Bearer internal-secret-concurrent"
			rec := doRequest(handler, http.MethodPost, RoutePath, string(body), headers)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("request %d status=%d body=%s", index, rec.Code, rec.Body.String())
				return
			}
			var response comfyui.CreateImageResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				errs <- fmt.Errorf("request %d decode: %w", index, err)
				return
			}
			if !strings.HasPrefix(response.ImageURL, fake.URL()+"/view?") ||
				!strings.Contains(response.ImageURL, "filename="+wantFile) {
				errs <- fmt.Errorf("request %d imageUrl=%q, want %s with %s", index, response.ImageURL, fake.URL(), wantFile)
			}
		}(i)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	for _, pair := range []struct {
		fake     *fakeComfyUI
		wantAuth string
	}{
		{fake: fakeA, wantAuth: "Bearer api-key-A"},
		{fake: fakeB, wantAuth: "Bearer api-key-B"},
	} {
		headers := pair.fake.authHeadersFor("/system_stats")
		if len(headers) != requests/2 {
			t.Fatalf("system_stats requests = %d, want %d", len(headers), requests/2)
		}
		for _, header := range headers {
			if header != pair.wantAuth {
				t.Fatalf("cross-request auth header %q, want %q", header, pair.wantAuth)
			}
		}
	}
}
