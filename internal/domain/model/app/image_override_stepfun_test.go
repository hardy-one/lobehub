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

func TestStepfunImageRequestModesAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"created":1,"data":[{"url":"https://cdn.example.test/stepfun.png"}]}`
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

	t.Run("generation maps params", func(t *testing.T) {
		req := baseImageRequest("stepfun", "step-2", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt: "p", CFG: float64Ptr(7), Seed: int64PtrValue(0),
			Size: stringPtr("1024x1024"), Steps: intPtr(12),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("stepfun: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/stepfun.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.path != "/v1/images/generations" || captured.method != http.MethodPost {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "step-2" || overrideNumber(t, body["n"]) != 1 ||
			body["prompt"] != "p" || body["response_format"] != "url" ||
			overrideNumber(t, body["cfg_scale"]) != 7 ||
			overrideNumber(t, body["seed"]) != 0 ||
			body["size"] != "1024x1024" || overrideNumber(t, body["steps"]) != 12 {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("edit model sends text_mode and image", func(t *testing.T) {
		req := baseImageRequest("stepfun", "step-image-edit-2", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "edit", ImageURL: stringPtr("https://example.com/in.png")}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("edit: %v", err)
		}
		if captured.path != "/v1/images/edits" {
			t.Fatalf("path = %q", captured.path)
		}
		body := overrideJSONMap(t, captured.body)
		if body["text_mode"] != true || body["image"] != "https://example.com/in.png" {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("step-1x-medium uses image2image source_url", func(t *testing.T) {
		req := baseImageRequest("stepfun", "step-1x-medium", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "edit", ImageURL: stringPtr("https://example.com/in.png")}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("i2i: %v", err)
		}
		if captured.path != "/v1/images/image2image" {
			t.Fatalf("path = %q", captured.path)
		}
		body := overrideJSONMap(t, captured.body)
		if body["source_url"] != "https://example.com/in.png" ||
			overrideNumber(t, body["source_weight"]) != 0.5 {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["image"]; exists {
			t.Fatalf("image should not be set for image2image: %#v", body)
		}
	})

	t.Run("HTTP and malformed responses map errors", func(t *testing.T) {
		statusCode = http.StatusBadRequest
		response = `{"error":{"message":"bad prompt"}}`
		req := baseImageRequest("stepfun", "step-2", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || !strings.Contains(typed.Message, "Stepfun image API error") {
			t.Fatalf("error = %+v", typed)
		}
		statusCode = http.StatusOK
		response = `{"data":[]}`
		_, err = generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		response = `{"data":[{"b64_json":"aGk="}]}`
		_, err = generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		response = `{"data":[{"url":"https://cdn.example.test/stepfun.png"}]}`
	})
}
