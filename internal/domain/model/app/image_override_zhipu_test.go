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

func TestZhipuImageAsyncSyncAndPolling(t *testing.T) {
	var (
		mu           sync.Mutex
		posts        []overrideHTTPCapture
		gets         []overrideHTTPCapture
		submitBody   = `{"id":"zhipu-task-1"}`
		statusBodies = []string{
			`{"task_status":"RUNNING"}`,
			`{"task_status":"SUCCESS","image_result":[{"url":"https://cdn.example.test/zhipu.png"}]}`,
		}
	)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodGet {
			gets = append(gets, captureOverrideHTTP(r))
			index := len(gets) - 1
			if index >= len(statusBodies) {
				index = len(statusBodies) - 1
			}
			_, _ = io.WriteString(w, statusBodies[index])
			return
		}
		posts = append(posts, captureOverrideHTTP(r))
		_, _ = io.WriteString(w, submitBody)
	}))
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("async flow posts then polls async-result", func(t *testing.T) {
		req := baseImageRequest("zhipu", "glm-image", server.URL+"/api/paas/v4")
		req.Params = app.ImageParams{
			Prompt: "A cute cat", Resolution: stringPtr("standard"),
			Size: stringPtr("1280x1280"), Width: intPtr(512), Height: intPtr(512),
			Watermark: boolPtr(true),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("zhipu: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/zhipu.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(posts) != 1 || len(gets) != 2 {
			t.Fatalf("posts=%d gets=%d", len(posts), len(gets))
		}
		post := posts[0]
		if post.path != "/api/paas/v4/async/images/generations" || post.method != http.MethodPost {
			t.Fatalf("post = %s %s", post.method, post.path)
		}
		if post.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			post.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("post headers = %#v", post.headers)
		}
		body := overrideJSONMap(t, post.body)
		if body["model"] != "glm-image" || body["prompt"] != "A cute cat" ||
			body["quality"] != "standard" || body["size"] != "1280x1280" ||
			body["watermark_enabled"] != true {
			t.Fatalf("post body = %#v", body)
		}
		for _, get := range gets {
			if get.method != http.MethodGet || get.path != "/api/paas/v4/async-result/zhipu-task-1" ||
				get.headers.Get("Authorization") != "Bearer "+testAPIKey ||
				get.headers.Get("Content-Type") != "application/json" {
				t.Fatalf("get = %+v", get)
			}
		}
		posts = nil
		gets = nil
	})

	t.Run("sync cogview and width height size conversion", func(t *testing.T) {
		mu.Lock()
		submitBody = `{"created":1,"data":[{"url":"https://cdn.example.test/cogview.png"}]}`
		posts = nil
		gets = nil
		mu.Unlock()
		req := baseImageRequest("zhipu", "cogview-4", server.URL+"/api/paas/v4")
		req.Params = app.ImageParams{Prompt: "Landscape", Width: intPtr(1024), Height: intPtr(768)}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("cogview: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/cogview.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(posts) != 1 || len(gets) != 0 || posts[0].path != "/api/paas/v4/images/generations" {
			t.Fatalf("posts=%d gets=%d path=%s", len(posts), len(gets), posts[0].path)
		}
		body := overrideJSONMap(t, posts[0].body)
		if body["size"] != "1024x768" || body["watermark_enabled"] != false {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("errors", func(t *testing.T) {
		var localStatus = http.StatusOK
		var localBody = `{"id":"task"}`
		var failPolls atomic.Int64
		errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				if failPolls.Load() > 0 {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = io.WriteString(w, `{"error":"bad gateway"}`)
					return
				}
				_, _ = io.WriteString(w, `{"task_status":"FAIL","error":{"code":"400","message":"Content moderation failed"}}`)
				return
			}
			if localStatus != http.StatusOK {
				w.WriteHeader(localStatus)
			}
			_, _ = io.WriteString(w, localBody)
		}))
		defer errServer.Close()

		req := baseImageRequest("zhipu", "glm-image", errServer.URL+"/v4")
		req.Params = app.ImageParams{Prompt: "p"}
		localStatus = http.StatusPaymentRequired
		localBody = `Insufficient credits`
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 402 || !strings.Contains(typed.Message, "Insufficient credits") {
			t.Fatalf("error = %+v", typed)
		}

		localStatus = http.StatusOK
		localBody = `{}`
		_, err = generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)

		localBody = `{"id":"task-fail"}`
		_, err = generator.CreateImage(context.Background(), req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if !strings.Contains(typed.Message, "Content moderation failed") {
			t.Fatalf("error = %+v", typed)
		}

		failPolls.Store(1)
		_, err = generator.CreateImage(context.Background(), req)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusBadGateway || failPolls.Load() != 1 {
			t.Fatalf("error = %+v", typed)
		}
		failPolls.Store(0)

		syncReq := baseImageRequest("zhipu", "cogview-4", errServer.URL+"/v4")
		syncReq.Params = app.ImageParams{Prompt: "p"}
		localBody = `{"data":[]}`
		_, err = generator.CreateImage(context.Background(), syncReq)
		typed = requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if !strings.Contains(typed.Message, "Invalid sync response") {
			t.Fatalf("error = %+v", typed)
		}
	})
}
