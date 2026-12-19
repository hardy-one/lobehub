package app_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestBFLImageRequestMappingAndPolling(t *testing.T) {
	var (
		postCapture overrideHTTPCapture
		getCapture  overrideHTTPCapture
		polls       atomic.Int64
		server      *httptest.Server
	)
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			postCapture = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"id":"task-123","polling_url":"`+server.URL+`/v1/get_result?id=task-123"}`)
		case http.MethodGet:
			getCapture = captureOverrideHTTP(r)
			if polls.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"id":"task-123","status":"Pending"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"task-123","status":"Ready","result":{"sample":"https://cdn.example.test/bfl.png"}}`)
		}
	}))
	defer server.Close()

	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	req := baseImageRequest("bfl", "flux-dev", server.URL)
	req.Params = app.ImageParams{
		Prompt:      "A beautiful landscape",
		AspectRatio: stringPtr("16:9"),
		CFG:         float64Ptr(7.5),
		Steps:       intPtr(20),
		Seed:        int64PtrValue(12345),
	}
	result, err := generator.CreateImage(context.Background(), req)
	if err != nil {
		t.Fatalf("bfl create image: %v", err)
	}
	if result.ImageURL != "https://cdn.example.test/bfl.png" {
		t.Fatalf("imageUrl = %q", result.ImageURL)
	}
	if postCapture.method != http.MethodPost || postCapture.path != "/v1/flux-dev" {
		t.Fatalf("submit request = %s %s", postCapture.method, postCapture.path)
	}
	if postCapture.headers.Get("Content-Type") != "application/json" ||
		postCapture.headers.Get("x-key") != testAPIKey {
		t.Fatalf("submit headers = %#v", postCapture.headers)
	}
	body := overrideJSONMap(t, postCapture.body)
	if body["output_format"] != "png" || overrideNumber(t, body["safety_tolerance"]) != 6 ||
		body["prompt"] != "A beautiful landscape" || body["aspect_ratio"] != "16:9" ||
		overrideNumber(t, body["guidance"]) != 7.5 || overrideNumber(t, body["steps"]) != 20 ||
		overrideNumber(t, body["seed"]) != 12345 {
		t.Fatalf("submit body = %#v", body)
	}
	if getCapture.method != http.MethodGet || getCapture.path != "/v1/get_result" ||
		getCapture.rawQuery != "id=task-123" ||
		getCapture.headers.Get("Accept") != "application/json" ||
		getCapture.headers.Get("x-key") != testAPIKey {
		t.Fatalf("poll request = %+v", getCapture)
	}
	if polls.Load() != 2 {
		t.Fatalf("polls = %d, want 2", polls.Load())
	}
}

func TestBFLUltraRawAndModelEndpoints(t *testing.T) {
	var lastPath atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"status":"Ready","result":{"sample":"https://cdn.example.test/x.png"}}`)
			return
		}
		lastPath.Store(r.URL.Path)
		_, _ = io.WriteString(w, `{"id":"task","polling_url":"http://`+r.Host+`/poll"}`)
	}))
	defer server.Close()

	models := map[string]string{
		"flux-dev":           "/v1/flux-dev",
		"flux-pro":           "/v1/flux-pro",
		"flux-pro-1.1":       "/v1/flux-pro-1.1",
		"flux-pro-1.1-ultra": "/v1/flux-pro-1.1-ultra",
		"flux-kontext-pro":   "/v1/flux-kontext-pro",
		"flux-kontext-max":   "/v1/flux-kontext-max",
	}
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	for model, endpoint := range models {
		req := baseImageRequest("bfl", model, server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("model %s: %v", model, err)
		}
		if got := lastPath.Load().(string); got != endpoint {
			t.Fatalf("model %s path = %q, want %q", model, got, endpoint)
		}
	}

	var captured overrideHTTPCapture
	ultraServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"status":"Ready","result":{"sample":"https://cdn.example.test/x.png"}}`)
			return
		}
		captured = captureOverrideHTTP(r)
		_, _ = io.WriteString(w, `{"id":"task","polling_url":"http://`+r.Host+`/poll"}`)
	}))
	defer ultraServer.Close()
	req := baseImageRequest("bfl", "flux-pro-1.1-ultra", ultraServer.URL)
	req.Params = app.ImageParams{Prompt: "Ultra quality image"}
	if _, err := generator.CreateImage(context.Background(), req); err != nil {
		t.Fatalf("ultra: %v", err)
	}
	body := overrideJSONMap(t, captured.body)
	if body["raw"] != true || body["prompt"] != "Ultra quality image" ||
		body["output_format"] != "png" || overrideNumber(t, body["safety_tolerance"]) != 6 {
		t.Fatalf("ultra body = %#v", body)
	}
}

func TestBFLImageInputsAndErrors(t *testing.T) {
	var (
		captured overrideHTTPCapture
		mu       sync.Mutex
		respBody string
		respCode = http.StatusOK
		pollStat = "Ready"
	)
	imageBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x01}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/input.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(imageBytes)
			return
		}
		if r.Method == http.MethodGet {
			mu.Lock()
			status := pollStat
			mu.Unlock()
			switch status {
			case "Ready":
				_, _ = io.WriteString(w, `{"status":"Ready","result":{"sample":"https://cdn.example.test/out.png"}}`)
			case "Error":
				_, _ = io.WriteString(w, `{"status":"Error","details":{"error":"blocked"}}`)
			case "ReadyNoResult":
				_, _ = io.WriteString(w, `{"status":"Ready","result":null}`)
			case "TaskNotFound":
				_, _ = io.WriteString(w, `{"status":"Task not found"}`)
			}
			return
		}
		captured = captureOverrideHTTP(r)
		mu.Lock()
		body, code := respBody, respCode
		mu.Unlock()
		if code != http.StatusOK {
			w.WriteHeader(code)
		}
		if body != "" {
			_, _ = io.WriteString(w, body)
			return
		}
		_, _ = io.WriteString(w, `{"id":"task","polling_url":"`+server.URL+`/poll"}`)
	}))
	defer server.Close()

	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("data uri single imageUrl maps to image_prompt", func(t *testing.T) {
		req := baseImageRequest("bfl", "flux-pro-1.1", server.URL)
		encoded := base64.StdEncoding.EncodeToString([]byte("image"))
		req.Params = app.ImageParams{
			Prompt:   "Transform this image",
			ImageURL: stringPtr("data:image/jpeg;base64," + encoded),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("bfl: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if body["image_prompt"] != encoded {
			t.Fatalf("image_prompt = %#v", body["image_prompt"])
		}
		if _, exists := body["imageUrl"]; exists {
			t.Fatalf("imageUrl should be removed: %#v", body)
		}
	})

	t.Run("remote imageUrls are fetched and capped at four", func(t *testing.T) {
		urls := make([]string, 5)
		for index := range urls {
			urls[index] = server.URL + "/input.png"
		}
		req := baseImageRequest("bfl", "flux-kontext-max", server.URL)
		req.Params = app.ImageParams{Prompt: "variations", ImageURLs: urls}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("bfl: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		expected := base64.StdEncoding.EncodeToString(imageBytes)
		if body["input_image"] != expected || body["input_image_2"] != expected ||
			body["input_image_3"] != expected || body["input_image_4"] != expected {
			t.Fatalf("input images = %#v", body)
		}
		if _, exists := body["input_image_5"]; exists {
			t.Fatalf("fifth image should be ignored: %#v", body)
		}
		if _, exists := body["imageUrls"]; exists {
			t.Fatalf("imageUrls should be removed: %#v", body)
		}
	})

	t.Run("unsupported model", func(t *testing.T) {
		req := baseImageRequest("bfl", "unsupported-model", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if typed.ErrorType != "model_not_found" || !strings.Contains(typed.Message, "Unsupported BFL model") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("HTTP error maps status and manifest error type", func(t *testing.T) {
		mu.Lock()
		respBody, respCode = `{"detail":[{"msg":"Invalid prompt"}]}`, http.StatusBadRequest
		mu.Unlock()
		req := baseImageRequest("bfl", "flux-dev", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		mu.Lock()
		respBody, respCode = "", http.StatusOK
		mu.Unlock()
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusBadRequest || !strings.Contains(typed.Message, "Invalid prompt") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("HTTP 401 maps invalid api key", func(t *testing.T) {
		mu.Lock()
		respBody, respCode = `{"detail":[{"msg":"Invalid key"}]}`, http.StatusUnauthorized
		mu.Unlock()
		req := baseImageRequest("bfl", "flux-dev", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		mu.Lock()
		respBody, respCode = "", http.StatusOK
		mu.Unlock()
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "invalid_api_key" ||
			!strings.Contains(typed.Message, "Invalid key") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("task failure statuses", func(t *testing.T) {
		for _, status := range []string{"Error", "ReadyNoResult", "TaskNotFound"} {
			mu.Lock()
			pollStat = status
			mu.Unlock()
			req := baseImageRequest("bfl", "flux-dev", server.URL)
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
			if typed.ErrorType != "provider_biz_error" {
				t.Fatalf("status %s error = %+v", status, typed)
			}
		}
		mu.Lock()
		pollStat = "Ready"
		mu.Unlock()
	})
}
