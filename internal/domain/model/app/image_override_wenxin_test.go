package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestWenxinImageRequestRoutesAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"id":"as-1","created":1,"data":[{"url":"https://cdn.example.test/wenxin.png"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		if statusCode != http.StatusOK {
			w.WriteHeader(statusCode)
		}
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	cases := []struct {
		name     string
		model    string
		params   app.ImageParams
		wantPath string
		check    func(t *testing.T, body map[string]any)
	}{
		{
			name: "musesteamer route", model: "musesteamer-air-image",
			params:   app.ImageParams{Prompt: "画一个西瓜", Size: stringPtr("1280x720"), Seed: int64PtrValue(42949672)},
			wantPath: "/v2/musesteamer/images/generations",
			check: func(t *testing.T, body map[string]any) {
				if body["model"] != "musesteamer-air-image" || body["prompt"] != "画一个西瓜" ||
					body["size"] != "1280x720" || overrideNumber(t, body["seed"]) != 42949672 {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name: "ernie-image route", model: "ernie-image-1",
			params:   app.ImageParams{Prompt: "p"},
			wantPath: "/v2/ernie-image/images/generations",
			check: func(t *testing.T, body map[string]any) {
				if body["model"] != "ernie-image-1" {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name: "edit route with imageUrl and width height precedence", model: "qwen-image-edit",
			params: app.ImageParams{
				Prompt: "edit", ImageURL: stringPtr("https://in/1.png"),
				Width: intPtr(1024), Height: intPtr(768), Size: stringPtr("512x512"),
				Steps: intPtr(8), PromptExtend: true, Watermark: boolPtr(true),
			},
			wantPath: "/v2/images/edits",
			check: func(t *testing.T, body map[string]any) {
				if body["image"] != "https://in/1.png" || body["size"] != "1024x768" ||
					overrideNumber(t, body["steps"]) != 8 ||
					body["prompt_extend"] != true || body["watermark"] != true {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name: "generation route without image", model: "qwen-image",
			params:   app.ImageParams{Prompt: ""},
			wantPath: "/v2/images/generations",
			check: func(t *testing.T, body map[string]any) {
				if body["prompt"] != "" {
					t.Fatalf("prompt should be sent as empty string: %#v", body)
				}
				if _, exists := body["image"]; exists {
					t.Fatalf("image should be omitted: %#v", body)
				}
			},
		},
		{
			name: "ernie-irag-edit feature variation with imageUrls", model: "ernie-irag-edit",
			params: app.ImageParams{
				Prompt:    "",
				ImageURLs: []string{"https://in/1.png", "https://in/2.png"},
			},
			wantPath: "/v2/images/edits",
			check: func(t *testing.T, body map[string]any) {
				if body["feature"] != "variation" || body["prompt"] != "" {
					t.Fatalf("body = %#v", body)
				}
				images, ok := body["image"].([]any)
				if !ok || len(images) != 2 {
					t.Fatalf("image = %#v", body["image"])
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := baseImageRequest("wenxin", tc.model, server.URL+"/v2")
			req.Params = tc.params
			result, err := generator.CreateImage(context.Background(), req)
			if err != nil {
				t.Fatalf("wenxin: %v", err)
			}
			if result.ImageURL != "https://cdn.example.test/wenxin.png" {
				t.Fatalf("imageUrl = %q", result.ImageURL)
			}
			if captured.method != http.MethodPost || captured.path != tc.wantPath {
				t.Fatalf("request = %s %s, want %s", captured.method, captured.path, tc.wantPath)
			}
			if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
				captured.headers.Get("Content-Type") != "application/json" {
				t.Fatalf("headers = %#v", captured.headers)
			}
			tc.check(t, overrideJSONMap(t, captured.body))
		})
	}

	t.Run("errors", func(t *testing.T) {
		req := baseImageRequest("wenxin", "qwen-image", server.URL+"/v2")
		req.Params = app.ImageParams{Prompt: "p"}
		statusCode = http.StatusBadRequest
		response = `{"error":"Invalid prompt format"}`
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || !strings.Contains(typed.Message, "Invalid prompt format") {
			t.Fatalf("error = %+v", typed)
		}
		statusCode = http.StatusOK
		for _, body := range []string{`{"data":[]}`, `{}`, `{"data":[{"url":""}]}`} {
			response = body
			_, err := generator.CreateImage(context.Background(), req)
			requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		}
		response = `{"data":[{"url":"https://cdn.example.test/wenxin.png"}]}`
	})
}
