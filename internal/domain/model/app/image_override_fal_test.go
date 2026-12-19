package app_test

import (
	"context"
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
)

type falQueueMock struct {
	mu           sync.Mutex
	submits      []overrideHTTPCapture
	statuses     []overrideHTTPCapture
	results      []overrideHTTPCapture
	statusSeq    []string
	resultBody   string
	submitStatus int
	submitBody   string
	statusStatus int
	resultStatus int
}

func newFalQueueServer(t *testing.T, mock *falQueueMock) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mock.mu.Lock()
		defer mock.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		capture := captureOverrideHTTP(r)
		switch r.Method {
		case http.MethodPost:
			mock.submits = append(mock.submits, capture)
			if mock.submitStatus != 0 {
				w.WriteHeader(mock.submitStatus)
				body := mock.submitBody
				if body == "" {
					body = `{"detail":"submit failed"}`
				}
				_, _ = io.WriteString(w, body)
				return
			}
			_, _ = io.WriteString(w, `{"request_id":"req-1","status":"IN_QUEUE"}`)
		case http.MethodGet:
			if strings.HasSuffix(r.URL.Path, "/status") {
				mock.statuses = append(mock.statuses, capture)
				if mock.statusStatus != 0 {
					w.WriteHeader(mock.statusStatus)
					_, _ = io.WriteString(w, `{"detail":"status failed"}`)
					return
				}
				status := "COMPLETED"
				if len(mock.statusSeq) > 0 {
					status = mock.statusSeq[0]
					if len(mock.statusSeq) > 1 {
						mock.statusSeq = mock.statusSeq[1:]
					}
				}
				_, _ = io.WriteString(w, `{"status":"`+status+`"}`)
				return
			}
			mock.results = append(mock.results, capture)
			if mock.resultStatus != 0 {
				w.WriteHeader(mock.resultStatus)
				_, _ = io.WriteString(w, `{"detail":"result failed"}`)
				return
			}
			body := mock.resultBody
			if body == "" {
				body = `{"images":[{"url":"https://cdn.example.test/fal.png","width":1024,"height":768}]}`
			}
			_, _ = io.WriteString(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	return server
}

func TestFalImageQueueFlowRequestAndResponse(t *testing.T) {
	mock := &falQueueMock{statusSeq: []string{"IN_PROGRESS", "COMPLETED"}}
	server := newFalQueueServer(t, mock)
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
	req.Params = app.ImageParams{
		Prompt:    "A cat",
		Width:     intPtr(1024),
		Height:    intPtr(768),
		Steps:     intPtr(20),
		CFG:       float64Ptr(7.5),
		Seed:      int64PtrValue(123),
		ImageURL:  stringPtr("https://example.com/in.png"),
		ImageURLs: []string{"https://example.com/a.png", "https://example.com/b.png"},
		Quality:   stringPtr("high"),
	}
	result, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("fal create: %v", err)
	}
	if result.ImageURL != "https://cdn.example.test/fal.png" ||
		result.Width != 1024 || result.Height != 768 {
		t.Fatalf("result = %+v", result)
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if len(mock.submits) != 1 || len(mock.statuses) != 2 || len(mock.results) != 1 {
		t.Fatalf("requests: submit=%d status=%d result=%d",
			len(mock.submits), len(mock.statuses), len(mock.results))
	}
	submit := mock.submits[0]
	if submit.method != http.MethodPost || submit.path != "/fal-ai/flux/schnell" {
		t.Fatalf("submit = %s %s", submit.method, submit.path)
	}
	if submit.headers.Get("Authorization") != "Key "+testAPIKey ||
		submit.headers.Get("Content-Type") != "application/json" ||
		submit.headers.Get("Accept") != "application/json" ||
		submit.headers.Get("User-Agent") != "@fal-ai/client/1.11.0" {
		t.Fatalf("submit headers = %#v", submit.headers)
	}
	body := overrideJSONMap(t, submit.body)
	if body["enable_safety_checker"] != false ||
		overrideNumber(t, body["num_images"]) != 1 ||
		body["prompt"] != "A cat" ||
		body["num_inference_steps"] != float64(20) ||
		overrideNumber(t, body["guidance_scale"]) != 7.5 ||
		overrideNumber(t, body["seed"]) != 123 ||
		body["image_url"] != "https://example.com/in.png" ||
		body["quality"] != "high" {
		t.Fatalf("submit body = %#v", body)
	}
	imageSize := body["image_size"].(map[string]any)
	if overrideNumber(t, imageSize["width"]) != 1024 || overrideNumber(t, imageSize["height"]) != 768 {
		t.Fatalf("image_size = %#v", imageSize)
	}
	imageURLs := body["image_urls"].([]any)
	if len(imageURLs) != 2 || imageURLs[0] != "https://example.com/a.png" ||
		imageURLs[1] != "https://example.com/b.png" {
		t.Fatalf("image_urls = %#v", imageURLs)
	}
	for _, key := range []string{"width", "height", "imageUrl", "imageUrls", "size"} {
		if _, exists := body[key]; exists {
			t.Fatalf("%s should be mapped/deleted: %#v", key, body)
		}
	}
	status := mock.statuses[0]
	if status.path != "/fal-ai/flux/requests/req-1/status" ||
		status.rawQuery != "logs=0" ||
		status.headers.Get("Authorization") != "Key "+testAPIKey ||
		status.headers.Get("Accept") != "application/json" {
		t.Fatalf("status request = %+v", status)
	}
	resultReq := mock.results[0]
	if resultReq.path != "/fal-ai/flux/requests/req-1" ||
		resultReq.rawQuery != "" ||
		resultReq.headers.Get("Authorization") != "Key "+testAPIKey {
		t.Fatalf("result request = %+v", resultReq)
	}
}

func TestFalImageEndpointSelectionResolutionAndAcceleration(t *testing.T) {
	mock := &falQueueMock{}
	server := newFalQueueServer(t, mock)
	defer server.Close()

	run := func(t *testing.T, model string, params app.ImageParams, opts app.ImageOptions) {
		t.Helper()
		if opts.SSRFClient == nil {
			opts.SSRFClient = allowLoopbackSSRF(t)
		}
		generator := newEmbeddedImageGenerator(t, opts)
		req := baseImageRequest("fal", model, server.URL)
		req.Params = params
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal %s: %v", model, err)
		}
	}

	t.Run("seedream and hunyuan families route text-to-image or edit", func(t *testing.T) {
		cases := []struct {
			model    string
			urls     []string
			endpoint string
		}{
			{"bytedance/seedream/v4", nil, "/fal-ai/bytedance/seedream/v4/text-to-image"},
			{"bytedance/seedream/v4", []string{"data:image/png;base64,aQ=="}, "/fal-ai/bytedance/seedream/v4/edit"},
			{"fal-ai/bytedance/seedream/v4.5/edit", []string{"data:image/png;base64,aQ=="}, "/fal-ai/bytedance/seedream/v4.5/edit"},
			{"hunyuan-image/v3", nil, "/fal-ai/hunyuan-image/v3/text-to-image"},
			{"fal-ai/nano-banana", nil, "/fal-ai/nano-banana"},
			{"fal-ai/nano-banana", []string{"data:image/png;base64,aQ=="}, "/fal-ai/nano-banana/edit"},
		}
		for _, tc := range cases {
			run(t, tc.model, app.ImageParams{Prompt: "p", ImageURLs: tc.urls}, app.ImageOptions{})
			submit := mock.submits[len(mock.submits)-1]
			if submit.path != tc.endpoint {
				t.Fatalf("%s urls=%v path = %q, want %q", tc.model, tc.urls, submit.path, tc.endpoint)
			}
		}
	})

	t.Run("qwen image 3 resolution tier converts image size", func(t *testing.T) {
		run(t, "alibaba/qwen-image-3", app.ImageParams{
			Prompt: "poster", AspectRatio: stringPtr("16:9"), Resolution: stringPtr("1K"),
		}, app.ImageOptions{})
		first := mock.submits[len(mock.submits)-1]
		if first.path != "/alibaba/qwen-image-3/text-to-image" {
			t.Fatalf("path = %q", first.path)
		}
		body := overrideJSONMap(t, first.body)
		size := body["image_size"].(map[string]any)
		if overrideNumber(t, size["width"]) != 1360 || overrideNumber(t, size["height"]) != 768 {
			t.Fatalf("image_size = %#v", size)
		}
		if _, exists := body["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio should be removed: %#v", body)
		}
		if _, exists := body["resolution"]; exists {
			t.Fatalf("resolution should be removed: %#v", body)
		}

		run(t, "alibaba/qwen-image-3", app.ImageParams{
			Prompt: "snow", AspectRatio: stringPtr("1:1"), Resolution: stringPtr("2K"),
			ImageURLs: []string{"data:image/png;base64,aQ=="},
		}, app.ImageOptions{})
		second := mock.submits[len(mock.submits)-1]
		if second.path != "/alibaba/qwen-image-3/edit" {
			t.Fatalf("edit path = %q", second.path)
		}
		size = overrideJSONMap(t, second.body)["image_size"].(map[string]any)
		if overrideNumber(t, size["width"]) != 2048 || overrideNumber(t, size["height"]) != 2048 {
			t.Fatalf("2K image_size = %#v", size)
		}

		if width, height, ok := app.ResolveFalImageSize("16:9", "1K"); !ok || width != 1360 || height != 768 {
			t.Fatalf("ResolveFalImageSize(16:9,1K) = %d,%d,%v", width, height, ok)
		}
		if width, height, ok := app.ResolveFalImageSize("16:9", "2K"); !ok || width != 2048 || height != 1152 {
			t.Fatalf("ResolveFalImageSize(16:9,2K) = %d,%d,%v", width, height, ok)
		}
		if _, _, ok := app.ResolveFalImageSize("1:1", "4K"); ok {
			t.Fatalf("4K should not convert")
		}
		if _, _, ok := app.ResolveFalImageSize("not-a-ratio", "1K"); ok {
			t.Fatalf("invalid ratio should not convert")
		}
	})

	t.Run("flux krea accelerates by default and caller can override", func(t *testing.T) {
		run(t, "fal-ai/flux/krea", app.ImageParams{Prompt: "p"}, app.ImageOptions{})
		body := overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		if body["acceleration"] != "high" {
			t.Fatalf("acceleration = %#v", body["acceleration"])
		}
		run(t, "fal-ai/flux/krea", app.ImageParams{
			Prompt: "p", Extra: map[string]any{"acceleration": "normal"},
		}, app.ImageOptions{})
		body = overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		if body["acceleration"] != "normal" {
			t.Fatalf("override acceleration = %#v", body["acceleration"])
		}
	})
}

func TestFalImageWidthHeightSizeAndFiltering(t *testing.T) {
	mock := &falQueueMock{}
	server := newFalQueueServer(t, mock)
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("size string maps to image_size", func(t *testing.T) {
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", Size: stringPtr("square_hd"), ImageURLs: []string{},
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal size: %v", err)
		}
		body := overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		if body["image_size"] != "square_hd" {
			t.Fatalf("image_size = %#v", body["image_size"])
		}
		if _, exists := body["image_urls"]; exists {
			t.Fatalf("empty imageUrls must be filtered: %#v", body)
		}
	})

	t.Run("width and height take precedence over size like baseline", func(t *testing.T) {
		// Baseline maps size -> image_size before the width/height branch, so
		// its `userInput.size` conflict test never fires and width/height win.
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", Size: stringPtr("square_hd"),
			Width: intPtr(640), Height: intPtr(480),
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal width/height+size: %v", err)
		}
		body := overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		size := body["image_size"].(map[string]any)
		if overrideNumber(t, size["width"]) != 640 || overrideNumber(t, size["height"]) != 480 {
			t.Fatalf("image_size = %#v", size)
		}
	})

	t.Run("empty string prompt is kept and nil extra values are dropped", func(t *testing.T) {
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{
			Prompt: "",
			Extra:  map[string]any{"custom": "x", "dropped": nil, "empty": []any{}},
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal filter: %v", err)
		}
		body := overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		if prompt, exists := body["prompt"]; !exists || prompt != "" {
			t.Fatalf("prompt = %#v", body["prompt"])
		}
		if body["custom"] != "x" {
			t.Fatalf("custom = %#v", body["custom"])
		}
		if _, exists := body["dropped"]; exists {
			t.Fatalf("nil extra should be dropped: %#v", body)
		}
		if _, exists := body["empty"]; exists {
			t.Fatalf("empty array extra should be dropped: %#v", body)
		}
	})
}

func TestFalImageResponseShapeAndModelMapping(t *testing.T) {
	mock := &falQueueMock{resultBody: `{"image":{"url":"https://cdn.example.test/single.png","width":512}}`}
	server := newFalQueueServer(t, mock)
	defer server.Close()

	generator := newEmbeddedImageGenerator(t, app.ImageOptions{
		ModelIDMapping: map[string]string{"logical-image": "fal-ai/flux/schnell"},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := baseImageRequest("fal", "logical-image", server.URL)
	req.Params = app.ImageParams{Prompt: "p"}
	result, err := generator.CreateImage(ctx, req)
	if err != nil {
		t.Fatalf("fal mapped: %v", err)
	}
	if result.ImageURL != "https://cdn.example.test/single.png" ||
		result.Width != 512 || result.Height != 0 {
		t.Fatalf("result = %+v", result)
	}
	if submit := mock.submits[len(mock.submits)-1]; submit.path != "/fal-ai/flux/schnell" {
		t.Fatalf("mapped path = %q", submit.path)
	}

	req.RequestModel = "fal-ai/flux/krea"
	req.Params = app.ImageParams{Prompt: "p"}
	if _, err := generator.CreateImage(ctx, req); err != nil {
		t.Fatalf("fal request model: %v", err)
	}
	if submit := mock.submits[len(mock.submits)-1]; submit.path != "/fal-ai/flux/krea" {
		t.Fatalf("request model path = %q", submit.path)
	}
}

func TestFalImageSchemaCoercionAndCatalog(t *testing.T) {
	t.Run("injected loader coerces generic endpoint", func(t *testing.T) {
		mock := &falQueueMock{}
		server := newFalQueueServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			LoadFalInputSchema: func(_ context.Context, endpoint string) (*app.FalJSONSchema, error) {
				if endpoint != "acme/custom" {
					t.Fatalf("endpoint = %q", endpoint)
				}
				return &app.FalJSONSchema{
					Properties: map[string]app.FalJSONSchema{
						"prompt":              {Type: "string"},
						"seed":                {AnyOf: []app.FalJSONSchema{{Type: "integer"}, {Type: "null"}}},
						"num_inference_steps": {Type: "string", Enum: []any{"10", "20"}},
					},
				}, nil
			},
		})
		req := baseImageRequest("fal", "acme/custom", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", Steps: intPtr(20), Seed: int64PtrValue(3),
			Size: stringPtr("square_hd"),
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal schema injected: %v", err)
		}
		body := overrideJSONMap(t, mock.submits[0].body)
		if body["prompt"] != "p" || overrideNumber(t, body["seed"]) != 3 ||
			body["num_inference_steps"] != "20" {
			t.Fatalf("coerced body = %#v", body)
		}
		for _, key := range []string{"enable_safety_checker", "num_images", "image_size"} {
			if _, exists := body[key]; exists {
				t.Fatalf("undeclared %s should be dropped: %#v", key, body)
			}
		}
	})

	t.Run("catalog fetch uses auth, query, cache and falls back on error", func(t *testing.T) {
		mock := &falQueueMock{}
		queueServer := newFalQueueServer(t, mock)
		defer queueServer.Close()
		var catalogHits atomic.Int64
		var catalogAuth atomic.Value
		var catalogQuery atomic.Value
		var catalogStatus atomic.Int64
		catalogStatus.Store(http.StatusOK)
		catalogServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			catalogHits.Add(1)
			catalogAuth.Store(r.Header.Get("Authorization"))
			catalogQuery.Store(r.URL.RawQuery)
			w.Header().Set("Content-Type", "application/json")
			if catalogStatus.Load() != http.StatusOK {
				w.WriteHeader(int(catalogStatus.Load()))
				_, _ = io.WriteString(w, `{"detail":"unavailable"}`)
				return
			}
			_, _ = io.WriteString(w, `{"models":[{"endpoint_id":"acme/custom","openapi":{"paths":{"/acme/custom":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"prompt":{"type":"string"},"seed":{"type":"integer"}}}}}}}}}}}]}`)
		}))
		defer catalogServer.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{
			FalModelsAPIURL: catalogServer.URL + "/models",
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("fal", "acme/custom", queueServer.URL)
		req.Params = app.ImageParams{Prompt: "p", Seed: int64PtrValue(9)}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal catalog: %v", err)
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("fal catalog second: %v", err)
		}
		if catalogHits.Load() != 1 {
			t.Fatalf("catalog hits = %d, want 1 cached", catalogHits.Load())
		}
		if catalogAuth.Load().(string) != "Key "+testAPIKey {
			t.Fatalf("catalog auth = %q", catalogAuth.Load())
		}
		query := catalogQuery.Load().(string)
		if !strings.Contains(query, "endpoint_id=acme%2Fcustom") ||
			!strings.Contains(query, "expand=openapi-3.0") {
			t.Fatalf("catalog query = %q", query)
		}
		first := overrideJSONMap(t, mock.submits[0].body)
		if len(first) != 2 || first["prompt"] != "p" || overrideNumber(t, first["seed"]) != 9 {
			t.Fatalf("coerced body = %#v", first)
		}

		// A failing catalog falls back to the uncoerced input and caches nothing.
		catalogStatus.Store(http.StatusInternalServerError)
		req2 := baseImageRequest("fal", "acme/unavailable", queueServer.URL)
		req2.Params = app.ImageParams{Prompt: "p", Steps: intPtr(5)}
		if _, err := generator.CreateImage(ctx, req2); err != nil {
			t.Fatalf("fal catalog fallback: %v", err)
		}
		body := overrideJSONMap(t, mock.submits[len(mock.submits)-1].body)
		if body["prompt"] != "p" || overrideNumber(t, body["num_inference_steps"]) != 5 {
			t.Fatalf("uncoerced body = %#v", body)
		}
	})
}

func TestFalImageErrorsAndLifecycle(t *testing.T) {
	t.Run("submit 401, 422 content policy and 500", func(t *testing.T) {
		mock := &falQueueMock{}
		server := newFalQueueServer(t, mock)
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}

		mock.mu.Lock()
		mock.submitStatus = http.StatusUnauthorized
		mock.submitBody = `{"detail":"invalid key ` + testAPIKey + `"}`
		mock.mu.Unlock()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("401 error = %+v", typed)
		}
		assertNoSecret(t, "error text", typed.Error())
		assertNoSecret(t, "body", string(typed.Body))

		mock.mu.Lock()
		mock.submitStatus = http.StatusUnprocessableEntity
		mock.submitBody = `{"detail":[{"type":"content_policy_violation","msg":"bad prompt"}]}`
		mock.mu.Unlock()
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnprocessableEntity ||
			typed.ErrorType != "provider_biz_error" ||
			typed.Message != "The request content violates content policy. Please modify your prompt and try again." {
			t.Fatalf("422 error = %+v", typed)
		}

		mock.mu.Lock()
		mock.submitStatus = http.StatusInternalServerError
		mock.submitBody = `{"detail":"upstream busy"}`
		mock.mu.Unlock()
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusInternalServerError || typed.ErrorType != "provider_biz_error" {
			t.Fatalf("500 error = %+v", typed)
		}
	})

	t.Run("malformed queue, missing request id and result image errors", func(t *testing.T) {
		var submitBody atomic.Value
		var resultBody atomic.Value
		serveErr := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, submitBody.Load().(string))
				return
			}
			if strings.HasSuffix(r.URL.Path, "/status") {
				_, _ = io.WriteString(w, `{"status":"COMPLETED"}`)
				return
			}
			if serveErr {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, `{"detail":[{"type":"content_policy_violation"}]}`)
				return
			}
			_, _ = io.WriteString(w, resultBody.Load().(string))
		}))
		defer server.Close()
		submitBody.Store(`not-json`)
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("fal", "fal-ai/flux/schnell", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_biz_error" || !strings.Contains(typed.Message, "malformed JSON") {
			t.Fatalf("malformed submit = %+v", typed)
		}

		submitBody.Store(`{"status":"IN_QUEUE"}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "request id") {
			t.Fatalf("missing id = %+v", typed)
		}

		submitBody.Store(`{"request_id":"req-1"}`)
		resultBody.Store(`{"images":[]}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_biz_error" ||
			!strings.Contains(typed.Message, "fal returned no image") {
			t.Fatalf("no image = %+v", typed)
		}
		resultBody.Store(`not-json`)
		_, err = generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)

		serveErr = true
		resultBody.Store(`{}`)
		_, err = generator.CreateImage(ctx, req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnprocessableEntity || typed.ErrorType != "provider_biz_error" {
			t.Fatalf("result error = %+v", typed)
		}
	})

	t.Run("missing credentials, ssrf, cancellation, timeout and response limit", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		missing := app.CreateImageRequest{
			Provider: "fal", Model: "fal-ai/flux/schnell",
			Credentials: model.Credential{BaseURL: "http://127.0.0.1:9"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), missing)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)

		req := baseImageRequest("fal", "fal-ai/flux/schnell", "http://127.0.0.1:9")
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", typed)
		}

		ssrfGen := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: mustDefaultSSRFClient(t)})
		ssrfReq := baseImageRequest("fal", "fal-ai/flux/schnell", "http://127.0.0.1:9")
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
		timeoutReq := baseImageRequest("fal", "fal-ai/flux/schnell", blocking.URL)
		timeoutReq.Params = app.ImageParams{Prompt: "p"}
		timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer timeoutCancel()
		_, err = generator.CreateImage(timeoutCtx, timeoutReq)
		typed = requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded: %v", typed)
		}

		largeMock := &falQueueMock{}
		largeServer := newFalQueueServer(t, largeMock)
		defer largeServer.Close()
		largeMock.resultBody = `{"images":[{"url":"` + strings.Repeat("x", 128) + `"}]}`
		limitGen := newEmbeddedImageGenerator(t, app.ImageOptions{MaxResponseBytes: 16})
		limitReq := baseImageRequest("fal", "fal-ai/flux/schnell", largeServer.URL)
		limitReq.Params = app.ImageParams{Prompt: "p"}
		_, err = limitGen.CreateImage(context.Background(), limitReq)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "exceeds limit") {
			t.Fatalf("limit error = %+v", typed)
		}
	})
}
