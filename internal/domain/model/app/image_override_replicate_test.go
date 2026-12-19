package app_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type replicateMock struct {
	mu           sync.Mutex
	predictions  []overrideHTTPCapture
	polls        []overrideHTTPCapture
	files        []capturedMultipart
	createStatus int
	createBody   string
	pollStatus   int
	pollBody     string
	pollSeq      []string
	pollCalls    atomic.Int64
	fileStatus   int
	fileBody     string
	fileURL      string
	output       string
}

func newReplicateServer(t *testing.T, mock *replicateMock) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mock.mu.Lock()
		defer mock.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/input.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(testPNGBytes)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/files" {
			mock.files = append(mock.files, readMultipartRequest(t, r))
			if mock.fileStatus != 0 {
				w.WriteHeader(mock.fileStatus)
				body := mock.fileBody
				if body == "" {
					body = `{"detail":"upload failed"}`
				}
				_, _ = io.WriteString(w, body)
				return
			}
			fileURL := mock.fileURL
			if fileURL == "" {
				fileURL = "https://files.example.test/f.png"
			}
			_, _ = io.WriteString(w, `{"urls":{"get":"`+fileURL+`"}}`)
			return
		}
		if r.Method == http.MethodPost {
			mock.predictions = append(mock.predictions, captureOverrideHTTP(r))
			if mock.createStatus != 0 {
				w.WriteHeader(mock.createStatus)
				_, _ = io.WriteString(w, mock.createBody)
				return
			}
			if mock.createBody != "" {
				_, _ = io.WriteString(w, mock.createBody)
				return
			}
			output := mock.output
			if output == "" {
				output = `["https://cdn.example.test/replicate.png"]`
			}
			_, _ = io.WriteString(w, `{"id":"pred-1","status":"succeeded","output":`+output+`}`)
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/predictions/") {
			mock.polls = append(mock.polls, captureOverrideHTTP(r))
			mock.pollCalls.Add(1)
			if mock.pollStatus != 0 {
				w.WriteHeader(mock.pollStatus)
				_, _ = io.WriteString(w, mock.pollBody)
				return
			}
			if len(mock.pollSeq) > 0 {
				status := mock.pollSeq[0]
				if len(mock.pollSeq) > 1 {
					mock.pollSeq = mock.pollSeq[1:]
				}
				if status == "succeeded" {
					output := mock.output
					if output == "" {
						output = `["https://cdn.example.test/polled.png"]`
					}
					_, _ = io.WriteString(w, `{"id":"pred-1","status":"succeeded","output":`+output+`}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"pred-1","status":"`+status+`"}`)
				return
			}
		}
		http.NotFound(w, r)
	}))
	return server
}

func TestReplicateImageGenerationBodyAndDefaultBaseURL(t *testing.T) {
	t.Run("model endpoint body response and headers", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"logical/model": "mapped/other"},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("replicate", "black-forest-labs/flux-1.1-pro", server.URL)
		req.Params = app.ImageParams{
			Prompt: "A cat", Width: intPtr(1024), Height: intPtr(1024),
			CFG: float64Ptr(7.5), Steps: intPtr(20), Seed: int64PtrValue(42),
		}
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("replicate create: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/replicate.png" ||
			result.Width != 1024 || result.Height != 1024 {
			t.Fatalf("result = %+v", result)
		}
		mock.mu.Lock()
		if len(mock.predictions) != 1 || len(mock.polls) != 0 {
			t.Fatalf("requests predictions=%d polls=%d", len(mock.predictions), len(mock.polls))
		}
		captured := mock.predictions[0]
		mock.mu.Unlock()
		if captured.method != http.MethodPost ||
			captured.path != "/models/black-forest-labs/flux-1.1-pro/predictions" {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" ||
			captured.headers.Get("Prefer") != "wait" ||
			captured.headers.Get("User-Agent") != "lobehub/2.3.9" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		input := body["input"].(map[string]any)
		if input["prompt"] != "A cat" || input["aspect_ratio"] != "1:1" ||
			overrideNumber(t, input["guidance_scale"]) != 7.5 ||
			overrideNumber(t, input["num_inference_steps"]) != 20 ||
			overrideNumber(t, input["seed"]) != 42 {
			t.Fatalf("input = %#v", input)
		}
		for _, key := range []string{"width", "height"} {
			if _, exists := input[key]; exists {
				t.Fatalf("flux input should drop %s: %#v", key, input)
			}
		}

		// Replicate has no baseline modelIdMapping option.
		mappedReq := baseImageRequest("replicate", "logical/model", server.URL)
		mappedReq.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(ctx, mappedReq); err != nil {
			t.Fatalf("replicate mapped model: %v", err)
		}
		mock.mu.Lock()
		last := mock.predictions[len(mock.predictions)-1]
		mock.mu.Unlock()
		if last.path != "/models/logical/model/predictions" {
			t.Fatalf("mapping should not apply: path = %q", last.path)
		}
		mappedReq.RequestModel = "override/model"
		if _, err := generator.CreateImage(ctx, mappedReq); err != nil {
			t.Fatalf("replicate request model: %v", err)
		}
		mock.mu.Lock()
		last = mock.predictions[len(mock.predictions)-1]
		mock.mu.Unlock()
		if last.path != "/models/override/model/predictions" {
			t.Fatalf("request model path = %q", last.path)
		}
	})

	t.Run("versioned model posts to /predictions with version", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("replicate", "owner/model:abc123", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("replicate versioned: %v", err)
		}
		mock.mu.Lock()
		captured := mock.predictions[0]
		mock.mu.Unlock()
		if captured.path != "/predictions" {
			t.Fatalf("path = %q", captured.path)
		}
		body := overrideJSONMap(t, captured.body)
		if body["version"] != "abc123" {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["model"]; exists {
			t.Fatalf("model must not be in body: %#v", body)
		}
	})

	t.Run("default base URL normalized to /v1", func(t *testing.T) {
		var requestedURL atomic.Value
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			requestedURL.Store(req.URL.String())
			return memoryResponse(
				http.StatusOK,
				"application/json",
				`{"id":"pred-1","status":"succeeded","output":"https://cdn.example.test/default.png"}`,
			), nil
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			SSRFClient: publicHostSSRF(t),
			HTTPClient: client,
		})
		req := app.CreateImageRequest{
			Provider: "replicate", Model: "owner/model",
			Credentials: model.Credential{APIKey: testAPIKey},
			Params:      app.ImageParams{Prompt: "p"},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("replicate default base: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/default.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if got := requestedURL.Load().(string); got != "https://api.replicate.com/v1/models/owner/model/predictions" {
			t.Fatalf("url = %q", got)
		}
	})
}

func TestReplicateImageSpecialModelMapping(t *testing.T) {
	mock := &replicateMock{}
	server := newReplicateServer(t, mock)
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lastInput := func(t *testing.T) map[string]any {
		t.Helper()
		mock.mu.Lock()
		defer mock.mu.Unlock()
		captured := mock.predictions[len(mock.predictions)-1]
		return overrideJSONMap(t, captured.body)["input"].(map[string]any)
	}

	cases := []struct {
		model     string
		params    app.ImageParams
		imageKey  string
		stepsKey  string
		wantFlux  bool
		hasPrompt bool
	}{
		{
			model: "owner/redux-model",
			params: app.ImageParams{
				Prompt: "ignored", ImageURL: stringPtr("https://example.com/in.png"),
				Steps: intPtr(12),
			},
			imageKey: "redux_image", stepsKey: "num_inference_steps", hasPrompt: false,
		},
		{
			model: "owner/canny-model",
			params: app.ImageParams{
				Prompt: "p", ImageURL: stringPtr("https://example.com/in.png"),
				Steps: intPtr(12),
			},
			imageKey: "control_image", stepsKey: "steps", hasPrompt: true,
		},
		{
			model: "owner/depth-model",
			params: app.ImageParams{
				Prompt: "p", ImageURL: stringPtr("https://example.com/in.png"),
				Steps: intPtr(12),
			},
			imageKey: "control_image", stepsKey: "steps", hasPrompt: true,
		},
		{
			model: "owner/fill-model",
			params: app.ImageParams{
				Prompt: "p", ImageURL: stringPtr("https://example.com/in.png"),
				Steps: intPtr(12), Width: intPtr(512), Height: intPtr(512),
			},
			imageKey: "image", stepsKey: "steps", hasPrompt: true,
		},
		{
			model: "owner/generic-model",
			params: app.ImageParams{
				Prompt: "p", ImageURL: stringPtr("https://example.com/in.png"),
				Steps: intPtr(12), ImageURLs: []string{"https://ignored.example.com/x.png"},
				Extra: map[string]any{"ignored": true},
			},
			imageKey: "image", stepsKey: "num_inference_steps", hasPrompt: true,
		},
	}
	for _, tc := range cases {
		mock.createBody = ""
		req := baseImageRequest("replicate", tc.model, server.URL)
		req.Params = tc.params
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("%s: %v", tc.model, err)
		}
		input := lastInput(t)
		if input[tc.imageKey] != "https://example.com/in.png" {
			t.Fatalf("%s image key %s: %#v", tc.model, tc.imageKey, input)
		}
		if overrideNumber(t, input[tc.stepsKey]) != 12 {
			t.Fatalf("%s steps key %s: %#v", tc.model, tc.stepsKey, input)
		}
		_, hasPrompt := input["prompt"]
		if hasPrompt != tc.hasPrompt {
			t.Fatalf("%s prompt presence = %v: %#v", tc.model, hasPrompt, input)
		}
		if tc.hasPrompt && input["prompt"] != "p" {
			t.Fatalf("%s prompt = %#v", tc.model, input["prompt"])
		}
		if _, exists := input["ignored"]; exists {
			t.Fatalf("%s extra should be ignored", tc.model)
		}
		if tc.model == "owner/generic-model" {
			if _, exists := input["imageUrls"]; exists {
				t.Fatalf("imageUrls should be ignored")
			}
		}
	}

	t.Run("flux aspect ratio derivation and fill dimensions", func(t *testing.T) {
		cases := []struct {
			model      string
			aspect     *string
			width      *int
			height     *int
			wantAspect string
			wantWidth  bool
			wantHeight bool
		}{
			{"black-forest-labs/flux-pro", stringPtr("21:9"), intPtr(1024), intPtr(1024), "21:9", false, false},
			{"black-forest-labs/flux-pro", nil, intPtr(1280), intPtr(720), "16:9", false, false},
			{"black-forest-labs/flux-pro", nil, intPtr(720), intPtr(1280), "9:16", false, false},
			{"black-forest-labs/flux-pro", nil, intPtr(800), intPtr(600), "16:9", false, false},
			{"black-forest-labs/flux-pro", nil, intPtr(600), intPtr(800), "9:16", false, false},
			{"black-forest-labs/flux-pro", nil, intPtr(900), intPtr(900), "1:1", false, false},
			{"black-forest-labs/flux-fill", nil, intPtr(1024), intPtr(768), "16:9", true, true},
		}
		for _, tc := range cases {
			mock.createBody = ""
			req := baseImageRequest("replicate", tc.model, server.URL)
			req.Params = app.ImageParams{
				Prompt: "p", AspectRatio: tc.aspect, Width: tc.width, Height: tc.height,
			}
			if _, err := generator.CreateImage(ctx, req); err != nil {
				t.Fatalf("flux %s: %v", tc.model, err)
			}
			input := lastInput(t)
			if input["aspect_ratio"] != tc.wantAspect {
				t.Fatalf("%s aspect = %#v, want %q", tc.model, input["aspect_ratio"], tc.wantAspect)
			}
			_, hasWidth := input["width"]
			_, hasHeight := input["height"]
			if hasWidth != tc.wantWidth || hasHeight != tc.wantHeight {
				t.Fatalf("%s width/height presence = %v/%v: %#v", tc.model, hasWidth, hasHeight, input)
			}
		}
	})
}

func TestReplicateImageLocalUploadFallbackAndSSRF(t *testing.T) {
	t.Run("local image fetched, uploaded and prediction uses uploaded URL", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", ImageURL: stringPtr(server.URL + "/input.png"),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("replicate local upload: %v", err)
		}
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if len(mock.files) != 1 || len(mock.predictions) != 1 {
			t.Fatalf("files=%d predictions=%d", len(mock.files), len(mock.predictions))
		}
		upload := mock.files[0]
		if upload.path != "/files" || upload.header.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("upload meta = %+v", upload)
		}
		if len(upload.files) != 2 ||
			upload.files[0].fieldName != "content" ||
			string(upload.files[0].data) != string(testPNGBytes) ||
			upload.files[1].fieldName != "metadata" ||
			upload.files[1].contentType != "application/json" ||
			string(upload.files[1].data) != "{}" {
			t.Fatalf("upload files = %#v", upload.files)
		}
		body := overrideJSONMap(t, mock.predictions[0].body)
		input := body["input"].(map[string]any)
		if input["image"] != "https://files.example.test/f.png" {
			t.Fatalf("input = %#v", input)
		}
	})

	t.Run("upload 5xx falls back to data URI", func(t *testing.T) {
		mock := &replicateMock{fileStatus: http.StatusInternalServerError}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", ImageURL: stringPtr(server.URL + "/input.png"),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("replicate fallback: %v", err)
		}
		mock.mu.Lock()
		defer mock.mu.Unlock()
		body := overrideJSONMap(t, mock.predictions[0].body)
		input := body["input"].(map[string]any)
		expected := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(testPNGBytes)
		if input["image"] != expected {
			t.Fatalf("input image = %q", input["image"])
		}
	})

	t.Run("upload 4xx aborts with mapped auth error", func(t *testing.T) {
		mock := &replicateMock{
			fileStatus: http.StatusUnauthorized,
			fileBody:   `{"detail":"authentication failed for ` + testAPIKey + `"}`,
		}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", ImageURL: stringPtr(server.URL + "/input.png"),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
		assertNoSecret(t, "message", typed.Message)
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if len(mock.predictions) != 0 {
			t.Fatalf("prediction must not be created after upload 4xx")
		}
	})

	t.Run("local reference blocked by SSRF guard", func(t *testing.T) {
		var calls atomic.Int64
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return memoryResponse(http.StatusOK, "application/json", `{"id":"p","status":"succeeded","output":"https://cdn/x.png"}`), nil
		})
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			SSRFClient: publicHostSSRF(t),
			HTTPClient: client,
		})
		req := app.CreateImageRequest{
			Provider: "replicate", Model: "owner/model",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://api.replicate.com"},
			Params: app.ImageParams{
				Prompt: "p", ImageURL: stringPtr("http://127.0.0.1:9/secret.png"),
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindImageReferenceBlocked)
		if calls.Load() != 0 {
			t.Fatalf("no upstream calls expected, got %d", calls.Load())
		}
	})
}

func TestReplicateImagePollingOutputAndErrors(t *testing.T) {
	t.Run("starting prediction polls until terminal", func(t *testing.T) {
		mock := &replicateMock{
			createBody: `{"id":"pred-1","status":"starting"}`,
			pollSeq:    []string{"processing", "succeeded"},
		}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("replicate poll: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/polled.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if len(mock.polls) != 2 {
			t.Fatalf("poll count = %d", len(mock.polls))
		}
		if mock.polls[0].path != "/predictions/pred-1" ||
			mock.polls[0].headers.Get("Authorization") != "Bearer "+testAPIKey ||
			mock.polls[0].headers.Get("Prefer") != "" {
			t.Fatalf("poll request = %+v", mock.polls[0])
		}
	})

	t.Run("poll failure maps prediction failed", func(t *testing.T) {
		mock := &replicateMock{
			createBody: `{"id":"pred-1","status":"starting"}`,
			pollSeq:    []string{"succeeded"},
			output:     `[]`,
		}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_biz_error" ||
			typed.Message != "Replicate returned empty array" {
			t.Fatalf("error = %+v", typed)
		}

		failedMock := &replicateMock{createBody: `{"id":"p","status":"failed","error":"boom"}`}
		failedServer := newReplicateServer(t, failedMock)
		defer failedServer.Close()
		failedReq := baseImageRequest("replicate", "owner/model", failedServer.URL)
		failedReq.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(ctx, failedReq)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.ErrorType != "provider_biz_error" ||
			typed.Message != "Prediction failed: boom" {
			t.Fatalf("failed error = %+v", typed)
		}
	})

	t.Run("poll canceled by context deadline", func(t *testing.T) {
		mock := &replicateMock{
			createBody: `{"id":"pred-1","status":"starting"}`,
			pollSeq:    []string{"starting", "starting", "starting"},
		}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded: %v", typed)
		}
	})

	t.Run("output shape errors", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cases := []struct {
			output  string
			message string
		}{
			{`[]`, "Replicate returned empty array"},
			{`[42]`, "Expected URL string, got number: 42"},
			{`{"x":1}`, "Unexpected output format from Replicate: object"},
			{`null`, "Unexpected output format from Replicate: object"},
			{`42`, "Unexpected output format from Replicate: number"},
		}
		for _, tc := range cases {
			mock.mu.Lock()
			mock.createBody = ""
			mock.output = tc.output
			mock.mu.Unlock()
			req := baseImageRequest("replicate", "owner/model", server.URL)
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(ctx, req)
			typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
			if typed.ErrorType != "provider_biz_error" || typed.Message != tc.message {
				t.Fatalf("output %s error = %+v", tc.output, typed)
			}
		}
		mock.mu.Lock()
		mock.output = `"https://cdn.example.test/string.png"`
		mock.mu.Unlock()
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		result, err := generator.CreateImage(ctx, req)
		if err != nil || result.ImageURL != "https://cdn.example.test/string.png" {
			t.Fatalf("string output result=%+v err=%v", result, err)
		}
	})

	t.Run("upstream HTTP errors map, redact and malformed responses", func(t *testing.T) {
		mock := &replicateMock{}
		server := newReplicateServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("replicate", "owner/model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}

		cases := []struct {
			status   int
			body     string
			wantType string
		}{
			{http.StatusNotFound, `{"detail":"model not found"}`, "model_not_found"},
			{http.StatusUnauthorized, `{"detail":"authentication failed for ` + testAPIKey + `"}`, "invalid_api_key"},
			{http.StatusInternalServerError, `{"detail":"boom"}`, "provider_biz_error"},
		}
		for _, tc := range cases {
			mock.mu.Lock()
			mock.createStatus = tc.status
			mock.createBody = tc.body
			mock.mu.Unlock()
			_, err := generator.CreateImage(ctx, req)
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			if typed.StatusCode != tc.status || typed.ErrorType != providersErrorType(tc.wantType) {
				t.Fatalf("status %d error = %+v", tc.status, typed)
			}
			assertNoSecret(t, "message", typed.Message)
			assertNoSecret(t, "body", string(typed.Body))
		}

		mock.mu.Lock()
		mock.createStatus = http.StatusOK
		mock.createBody = `not-json`
		mock.mu.Unlock()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_biz_error" {
			t.Fatalf("malformed error = %+v", typed)
		}

		invalidRef := baseImageRequest("replicate", "not-a-model-ref", server.URL)
		invalidRef.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(ctx, invalidRef)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if typed.ErrorType != "provider_biz_error" ||
			!strings.Contains(typed.Message, "Invalid reference to model version") {
			t.Fatalf("invalid ref error = %+v", typed)
		}
	})

	t.Run("missing credentials, cancellation, timeout, SSRF and response limit", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		missing := app.CreateImageRequest{
			Provider: "replicate", Model: "owner/model",
			Credentials: model.Credential{BaseURL: "http://127.0.0.1:9"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), missing)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)

		req := baseImageRequest("replicate", "owner/model", "http://127.0.0.1:9")
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", typed)
		}

		ssrfGen := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: mustDefaultSSRFClient(t)})
		ssrfReq := baseImageRequest("replicate", "owner/model", "http://127.0.0.1:9")
		ssrfReq.Params = app.ImageParams{Prompt: "p"}
		_, err = ssrfGen.CreateImage(context.Background(), ssrfReq)
		requireErrorKind(t, err, app.ErrorKindSSRFBlocked)

		blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		}))
		defer blocking.Close()
		timeoutReq := baseImageRequest("replicate", "owner/model", blocking.URL)
		timeoutReq.Params = app.ImageParams{Prompt: "p"}
		timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer timeoutCancel()
		_, err = generator.CreateImage(timeoutCtx, timeoutReq)
		typed = requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.DeadlineExceeded) {
			t.Fatalf("expected deadline: %v", typed)
		}

		largeMock := &replicateMock{output: `"` + strings.Repeat("x", 128) + `"`}
		largeServer := newReplicateServer(t, largeMock)
		defer largeServer.Close()
		limitGen := newEmbeddedImageGenerator(t, app.ImageOptions{MaxResponseBytes: 16})
		limitReq := baseImageRequest("replicate", "owner/model", largeServer.URL)
		limitReq.Params = app.ImageParams{Prompt: "p"}
		_, err = limitGen.CreateImage(context.Background(), limitReq)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "exceeds limit") {
			t.Fatalf("limit error = %+v", typed)
		}
	})
}

func providersErrorType(value string) providers.ErrorType {
	return providers.ErrorType(value)
}
