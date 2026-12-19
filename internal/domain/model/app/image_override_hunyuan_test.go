package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestHunyuanImageLiteSubmitQueryAndErrors(t *testing.T) {
	var (
		mu       sync.Mutex
		posts    []overrideHTTPCapture
		paths    []string
		bodies   []string
		response = `{"data":[{"url":"https://cdn.example.test/hunyuan.png"}]}`
		status   = http.StatusOK
		queryN   int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		captured := captureOverrideHTTP(r)
		mu.Lock()
		posts = append(posts, captured)
		paths = append(paths, r.URL.Path)
		bodies = append(bodies, string(captured.body))
		body := response
		code := status
		path := r.URL.Path
		mu.Unlock()
		if code != http.StatusOK {
			w.WriteHeader(code)
		}
		if path == "/v1/api/image/query" {
			mu.Lock()
			queryN++
			n := queryN
			mu.Unlock()
			if n == 1 {
				_, _ = io.WriteString(w, `{"status":"running"}`)
				return
			}
		}
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	reset := func() {
		mu.Lock()
		posts = nil
		paths = nil
		bodies = nil
		queryN = 0
		mu.Unlock()
	}

	t.Run("lite model sends single request with url response type", func(t *testing.T) {
		reset()
		mu.Lock()
		response = `{"created":1,"request_id":"r","data":[{"url":"https://cdn.example.test/lite.png"}]}`
		status = http.StatusOK
		mu.Unlock()
		req := baseImageRequest("hunyuan", "HY-Image-Lite", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt: "雨中竹林", Size: stringPtr("1024x768"),
			ImageURLs: []string{"https://in/1.png"}, Seed: int64PtrValue(0),
			PromptExtend: true, Watermark: boolPtr(true),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("hunyuan lite: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/lite.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(posts) != 1 || paths[0] != "/v1/api/image/lite" {
			t.Fatalf("paths = %#v", paths)
		}
		if posts[0].headers.Get("Authorization") != "Bearer "+testAPIKey ||
			posts[0].headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", posts[0].headers)
		}
		body := overrideJSONMap(t, posts[0].body)
		if body["model"] != "HY-Image-Lite" || body["prompt"] != "雨中竹林" ||
			body["resolution"] != "1024:768" || body["rsp_img_type"] != "url" ||
			overrideNumber(t, body["seed"]) != 0 ||
			overrideNumber(t, body["revise"]) != 1 ||
			overrideNumber(t, body["logo_add"]) != 1 {
			t.Fatalf("body = %#v", body)
		}
		images := body["images"].([]any)
		if len(images) != 1 || images[0] != "https://in/1.png" {
			t.Fatalf("images = %#v", body["images"])
		}
	})

	t.Run("submit then query with width height resolution and imageUrl", func(t *testing.T) {
		reset()
		mu.Lock()
		response = `{"id":"job-1"}`
		status = http.StatusOK
		mu.Unlock()
		req := baseImageRequest("hunyuan", "HY-Image-V3.0", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt: "p", Width: intPtr(1024), Height: intPtr(768),
			ImageURL: stringPtr("https://in/1.png"),
		}
		// First response must be submit; query returns completed after one pending.
		queryCompleted := `{"status":"completed","data":[{"url":"https://cdn.example.test/hunyuan.png"}]}`
		mu.Lock()
		// Handler returns response for all non-query paths; switch response before second call via custom server below.
		mu.Unlock()
		_ = queryCompleted

		var phase int
		var submitCaptured, queryCaptured overrideHTTPCapture
		server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/v1/api/image/submit" {
				submitCaptured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, `{"job_id":"job-1","request_id":"r"}`)
				return
			}
			if r.URL.Path == "/v1/api/image/query" {
				queryCaptured = captureOverrideHTTP(r)
				phase++
				if phase == 1 {
					_, _ = io.WriteString(w, `{"status":"running"}`)
					return
				}
				_, _ = io.WriteString(w, `{"status":"completed","data":[{"url":"https://cdn.example.test/hunyuan.png"}]}`)
				return
			}
			http.NotFound(w, r)
		}))
		defer server2.Close()
		req.Credentials.BaseURL = server2.URL + "/v1"
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("hunyuan: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/hunyuan.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if submitCaptured.path != "/v1/api/image/submit" || queryCaptured.path != "/v1/api/image/query" {
			t.Fatalf("paths = %q %q", submitCaptured.path, queryCaptured.path)
		}
		submitBody := overrideJSONMap(t, submitCaptured.body)
		if submitBody["resolution"] != "1024:768" || submitBody["model"] != "HY-Image-V3.0" {
			t.Fatalf("submit body = %#v", submitBody)
		}
		if images, ok := submitBody["images"].([]any); !ok || len(images) != 1 || images[0] != "https://in/1.png" {
			t.Fatalf("submit images = %#v", submitBody["images"])
		}
		queryBody := overrideJSONMap(t, queryCaptured.body)
		if queryBody["model"] != "HY-Image-V3.0" || queryBody["id"] != "job-1" {
			t.Fatalf("query body = %#v", queryBody)
		}
		if phase != 2 {
			t.Fatalf("query phase = %d", phase)
		}
	})

	t.Run("errors", func(t *testing.T) {
		req := baseImageRequest("hunyuan", "HY-Image-Lite", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		mu.Lock()
		status = http.StatusUnauthorized
		response = `{"error":{"message":"Incorrect API key provided"}}`
		mu.Unlock()
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || !strings.Contains(typed.Message, "Incorrect API key provided") {
			t.Fatalf("error = %+v", typed)
		}
		mu.Lock()
		status = http.StatusOK
		response = `{"error":{"message":"图片下载错误。","code":"FailedOperation"}}`
		mu.Unlock()
		_, err = generator.CreateImage(context.Background(), req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.Code != "FailedOperation" || !strings.Contains(typed.Message, "图片下载错误") {
			t.Fatalf("error = %+v", typed)
		}

		// Non-lite submit missing job id.
		nonLite := baseImageRequest("hunyuan", "HY-Image-V3.0", server.URL+"/v1")
		nonLite.Params = app.ImageParams{Prompt: "p"}
		mu.Lock()
		response = `{"request_id":"r"}`
		mu.Unlock()
		_, err = generator.CreateImage(context.Background(), nonLite)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)

		// Query failures: missing status, failed status, empty completed data.
		for _, queryBody := range []string{
			`{}`,
			`{"status":"failed"}`,
			`{"status":"completed","data":[]}`,
			`{"status":"completed","data":[{"url":""}]}`,
		} {
			var submitSeen bool
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/v1/api/image/submit" {
					submitSeen = true
					_, _ = io.WriteString(w, `{"id":"job"}`)
					return
				}
				_, _ = io.WriteString(w, queryBody)
			}))
			req := baseImageRequest("hunyuan", "HY-Image-V3.0", s.URL+"/v1")
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(context.Background(), req)
			if !submitSeen {
				s.Close()
				t.Fatal("submit not called")
			}
			kind := app.ErrorKindImageResponseInvalid
			if strings.Contains(queryBody, `"failed"`) {
				kind = app.ErrorKindUpstreamBiz
			}
			requireErrorKind(t, err, kind)
			s.Close()
		}
	})
}
