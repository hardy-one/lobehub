package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestQwenImageRoutesMappingAndPolling(t *testing.T) {
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("legacy text2image strips compatible suffix and polls", func(t *testing.T) {
		var (
			mu       sync.Mutex
			posts    []overrideHTTPCapture
			gets     []overrideHTTPCapture
			pollCall int
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodPost {
				posts = append(posts, captureOverrideHTTP(r))
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-123"},"request_id":"req-1"}`)
				return
			}
			gets = append(gets, captureOverrideHTTP(r))
			pollCall++
			if pollCall == 1 {
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-123","task_status":"RUNNING"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"output":{"task_id":"task-123","task_status":"SUCCEEDED","results":[{"url":"https://cdn.example.test/qwen.png"}]}}`)
		}))
		defer server.Close()

		req := baseImageRequest("qwen", "wanx-v1", server.URL+"/compatible-mode/v1")
		req.Params = app.ImageParams{Prompt: "Test image", Seed: int64PtrValue(0)}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("qwen legacy: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/qwen.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(posts) != 1 || len(gets) != 2 {
			t.Fatalf("posts=%d gets=%d", len(posts), len(gets))
		}
		post := posts[0]
		if post.path != "/api/v1/services/aigc/text2image/image-synthesis" || post.method != http.MethodPost {
			t.Fatalf("post = %s %s", post.method, post.path)
		}
		if post.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			post.headers.Get("Content-Type") != "application/json" ||
			post.headers.Get("X-DashScope-Async") != "enable" {
			t.Fatalf("post headers = %#v", post.headers)
		}
		body := overrideJSONMap(t, post.body)
		input := body["input"].(map[string]any)
		params := body["parameters"].(map[string]any)
		if body["model"] != "wanx-v1" || input["prompt"] != "Test image" ||
			overrideNumber(t, params["n"]) != 1 ||
			overrideNumber(t, params["seed"]) != 0 ||
			params["size"] != "1024*1024" {
			t.Fatalf("post body = %#v", body)
		}
		get := gets[0]
		if get.path != "/api/v1/tasks/task-123" ||
			get.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			get.headers.Get("Content-Type") != "" {
			t.Fatalf("get = %+v", get)
		}
	})

	t.Run("legacy image2image maps images and size", func(t *testing.T) {
		var captured overrideHTTPCapture
		var gets int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-i2i"}}`)
				return
			}
			gets++
			_, _ = io.WriteString(w, `{"output":{"task_status":"SUCCEEDED","results":[{"url":"https://cdn.example.test/i2i.png"}]}}`)
		}))
		defer server.Close()
		req := baseImageRequest("qwen", "wan2.2-i2i-plus", server.URL)
		req.Params = app.ImageParams{
			Prompt: "edit", ImageURL: stringPtr("https://in/1.png"),
			Width: intPtr(1024), Height: intPtr(768),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("qwen i2i: %v", err)
		}
		if captured.path != "/api/v1/services/aigc/image2image/image-synthesis" {
			t.Fatalf("path = %q", captured.path)
		}
		body := overrideJSONMap(t, captured.body)
		input := body["input"].(map[string]any)
		images := input["images"].([]any)
		if len(images) != 1 || images[0] != "https://in/1.png" {
			t.Fatalf("images = %#v", input["images"])
		}
		params := body["parameters"].(map[string]any)
		if params["size"] != "1024*768" || gets != 1 {
			t.Fatalf("params = %#v gets=%d", params, gets)
		}
	})

	t.Run("async generation kling uses messages and choices result", func(t *testing.T) {
		var (
			mu    sync.Mutex
			posts []overrideHTTPCapture
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			mu.Lock()
			defer mu.Unlock()
			if r.Method == http.MethodPost {
				posts = append(posts, captureOverrideHTTP(r))
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-kling"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"output":{"task_status":"SUCCEEDED","choices":[{"message":{"content":[{"image":"https://cdn.example.test/kling.png","type":"image"}]}}]}}`)
		}))
		defer server.Close()
		req := baseImageRequest("qwen", "kling/kling-v3-omni-image-generation", server.URL+"/compatible-mode/v1")
		req.Params = app.ImageParams{
			Prompt: "番茄炒蛋", AspectRatio: stringPtr("1:1"), Resolution: stringPtr("1k"),
			ImageURLs: []string{"https://ref/1.png", "https://ref/2.png"},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("qwen async: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/kling.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mu.Lock()
		defer mu.Unlock()
		post := posts[0]
		if post.path != "/api/v1/services/aigc/image-generation/generation" ||
			post.headers.Get("X-DashScope-Async") != "enable" {
			t.Fatalf("post = %+v", post)
		}
		body := overrideJSONMap(t, post.body)
		input := body["input"].(map[string]any)
		messages := input["messages"].([]any)
		content := messages[0].(map[string]any)["content"].([]any)
		if len(content) != 3 ||
			content[0].(map[string]any)["text"] != "番茄炒蛋" ||
			content[1].(map[string]any)["image"] != "https://ref/1.png" ||
			content[2].(map[string]any)["image"] != "https://ref/2.png" {
			t.Fatalf("content = %#v", content)
		}
		params := body["parameters"].(map[string]any)
		if params["aspect_ratio"] != "1:1" || params["resolution"] != "1k" ||
			params["size"] != "1024*1024" {
			t.Fatalf("parameters = %#v", params)
		}
	})

	t.Run("sync multimodal qwen-image-edit and max", func(t *testing.T) {
		var captured overrideHTTPCapture
		var response = `{"output":{"choices":[{"message":{"content":[{"image":"https://cdn.example.test/edit.png"}]}}]}}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, response)
		}))
		defer server.Close()

		req := baseImageRequest("qwen", "qwen-image-edit", server.URL)
		req.Params = app.ImageParams{Prompt: "Edit this image", ImageURL: stringPtr("https://in/source.png")}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("qwen sync: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/edit.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.path != "/api/v1/services/aigc/multimodal-generation/generation" ||
			captured.headers.Get("X-DashScope-Async") != "" ||
			captured.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("request = %+v", captured)
		}
		body := overrideJSONMap(t, captured.body)
		content := body["input"].(map[string]any)["messages"].([]any)[0].(map[string]any)["content"].([]any)
		if len(content) != 2 ||
			content[0].(map[string]any)["image"] != "https://in/source.png" ||
			content[1].(map[string]any)["text"] != "Edit this image" {
			t.Fatalf("content = %#v", content)
		}
		params := body["parameters"].(map[string]any)
		if overrideNumber(t, params["n"]) != 1 || len(params) != 1 {
			t.Fatalf("parameters = %#v", params)
		}

		// qwen-image-max is sync and does not require an image.
		req = baseImageRequest("qwen", "qwen-image-max", server.URL)
		req.Params = app.ImageParams{Prompt: "A cinematic portrait", Seed: int64PtrValue(42)}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("qwen max: %v", err)
		}
		body = overrideJSONMap(t, captured.body)
		params = body["parameters"].(map[string]any)
		if overrideNumber(t, params["seed"]) != 42 || overrideNumber(t, params["n"]) != 1 {
			t.Fatalf("parameters = %#v", params)
		}
	})
}

func TestQwenImageValidationAndErrors(t *testing.T) {
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("missing required image is validation error before HTTP", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		defer server.Close()
		for _, model := range []string{"wan2.6-image-pro", "qwen-image-edit", "wan2.2-i2i-plus"} {
			req := baseImageRequest("qwen", model, server.URL)
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
			if typed.ErrorType != "provider_biz_error" ||
				(!strings.Contains(typed.Message, "imageUrl or imageUrls is required") &&
					!strings.Contains(typed.Message, "imageUrls or imageUrl is required")) {
				t.Fatalf("model %s error = %+v", model, typed)
			}
		}
		if hits.Load() != 0 {
			t.Fatalf("server reached: %d", hits.Load())
		}
	})

	t.Run("task creation HTTP error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"Invalid image format"}`)
		}))
		defer server.Close()
		req := baseImageRequest("qwen", "qwen-image-max", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || !strings.Contains(typed.Message, "Invalid image format") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("task failed and missing results", func(t *testing.T) {
		var statusBody atomic.Value
		statusBody.Store(`{"output":{"task_status":"FAILED","error_message":"bad prompt"}}`)
		var getCount atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-1"}}`)
				return
			}
			getCount.Add(1)
			_, _ = io.WriteString(w, statusBody.Load().(string))
		}))
		defer server.Close()
		req := baseImageRequest("qwen", "wanx-v1", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if !strings.Contains(typed.Message, "Image generation failed for model wanx-v1: bad prompt") {
			t.Fatalf("error = %+v", typed)
		}

		statusBody.Store(`{"output":{"task_status":"SUCCEEDED","results":[]}}`)
		_, err = generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)

		// Query errors retry three times then fail.
		statusBody.Store(`{"message":"temporary"}`)
		queryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				_, _ = io.WriteString(w, `{"output":{"task_id":"task-err"}}`)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"temporary"}`)
		}))
		defer queryServer.Close()
		req = baseImageRequest("qwen", "wanx-v1", queryServer.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(context.Background(), req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "after 3 consecutive attempts") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("missing task id and no image in sync content", func(t *testing.T) {
		var body = `{"output":{}}`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}))
		defer server.Close()
		req := baseImageRequest("qwen", "wanx-v1", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)

		body = `{"output":{"choices":[{"message":{"content":[{"text":"no image"}]}}]}}`
		syncReq := baseImageRequest("qwen", "qwen-image-max", server.URL)
		syncReq.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(context.Background(), syncReq)
		typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "No image found in response content") {
			t.Fatalf("error = %+v", typed)
		}
	})
}
