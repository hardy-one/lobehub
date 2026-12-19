package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestXAIImageRequestMappingAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"data":[{"url":"https://cdn.example.test/xai.png","revised_prompt":"r"}]}`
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

	t.Run("generation maps aspect ratio resolution quality", func(t *testing.T) {
		req := baseImageRequest("xai", "grok-imagine-image-2.0", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt: "p", AspectRatio: stringPtr("auto"),
			Resolution: stringPtr("1.5k"), Quality: stringPtr("low"),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("xai: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/xai.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.method != http.MethodPost || captured.path != "/v1/images/generations" {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "grok-imagine-image-2.0" || body["prompt"] != "p" ||
			body["aspect_ratio"] != "auto" || body["resolution"] != "1.5k" ||
			body["quality"] != "low" {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("edit with imageUrl omits aspect ratio", func(t *testing.T) {
		req := baseImageRequest("xai", "grok-imagine-image", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt: "edit", ImageURL: stringPtr("https://in/1.png"),
			AspectRatio: stringPtr("16:9"),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("xai: %v", err)
		}
		if captured.path != "/v1/images/edits" {
			t.Fatalf("path = %q", captured.path)
		}
		body := overrideJSONMap(t, captured.body)
		if _, exists := body["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio should be omitted in edit mode: %#v", body)
		}
		image := body["image"].(map[string]any)
		if image["type"] != "image_url" || image["url"] != "https://in/1.png" {
			t.Fatalf("image = %#v", image)
		}
	})

	t.Run("edit with imageUrls sends images array", func(t *testing.T) {
		req := baseImageRequest("xai", "grok-imagine-image", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt:    "edit",
			ImageURLs: []string{"https://in/1.png", "https://in/2.png"},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("xai: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		images := body["images"].([]any)
		if len(images) != 2 ||
			images[0].(map[string]any)["url"] != "https://in/1.png" ||
			images[1].(map[string]any)["url"] != "https://in/2.png" {
			t.Fatalf("images = %#v", images)
		}
	})

	t.Run("errors", func(t *testing.T) {
		req := baseImageRequest("xai", "grok-imagine-image", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		statusCode = http.StatusUnauthorized
		response = `{"error":{"message":"Invalid API key"}}`
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.Message != "XAI API error (401): Invalid API key" {
			t.Fatalf("error = %+v", typed)
		}
		statusCode = http.StatusOK
		for _, body := range []string{`{"data":[]}`, `{}`, `{"data":[{"url":""}]}`} {
			response = body
			_, err := generator.CreateImage(context.Background(), req)
			requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		}
		response = `{"data":[{"url":"https://cdn.example.test/xai.png"}]}`
	})
}
