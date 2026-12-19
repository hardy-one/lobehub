package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestMiniMaxImageRequestResponseMapping(t *testing.T) {
	var captured overrideHTTPCapture
	response := `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/first.png","https://cdn.example.test/second.png"]},"id":"img-1","metadata":{"failed_count":"0","success_count":"2"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()

	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
	req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
	req.Params = app.ImageParams{
		Prompt:       "A beautiful sunset",
		AspectRatio:  stringPtr("16:9"),
		Seed:         int64PtrValue(0),
		Watermark:    boolPtr(true),
		PromptExtend: true,
		ImageURLs:    []string{"https://ref/1.png", "https://ref/2.png"},
	}
	result, err := generator.CreateImage(context.Background(), req)
	if err != nil {
		t.Fatalf("minimax create image: %v", err)
	}
	if result.ImageURL != "https://cdn.example.test/first.png" {
		t.Fatalf("imageUrl = %q", result.ImageURL)
	}
	if captured.method != http.MethodPost || captured.path != "/v1/image_generation" {
		t.Fatalf("request = %s %s", captured.method, captured.path)
	}
	if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
		captured.headers.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %#v", captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	if body["model"] != "image-01" || body["prompt"] != "A beautiful sunset" ||
		overrideNumber(t, body["n"]) != 1 || body["aspect_ratio"] != "16:9" ||
		overrideNumber(t, body["seed"]) != 0 || body["aigc_watermark"] != true ||
		body["prompt_optimizer"] != true {
		t.Fatalf("body = %#v", body)
	}
	refs, ok := body["subject_reference"].([]any)
	if !ok || len(refs) != 2 {
		t.Fatalf("subject_reference = %#v", body["subject_reference"])
	}
	first := refs[0].(map[string]any)
	if first["type"] != "character" || first["image_file"] != "https://ref/1.png" {
		t.Fatalf("first ref = %#v", first)
	}
}

func TestMiniMaxImageDefaultsAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	muStatus := http.StatusOK
	response := `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/out.png"]}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		if muStatus != http.StatusOK {
			w.WriteHeader(muStatus)
		}
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()

	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("defaults omit absent fields", func(t *testing.T) {
		req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "basic"}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("minimax: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if _, exists := body["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio should be omitted: %#v", body)
		}
		if _, exists := body["seed"]; exists {
			t.Fatalf("seed should be omitted: %#v", body)
		}
		if _, exists := body["subject_reference"]; exists {
			t.Fatalf("subject_reference should be omitted: %#v", body)
		}
		if body["aigc_watermark"] != false || body["prompt_optimizer"] != false ||
			overrideNumber(t, body["n"]) != 1 {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("HTTP error maps base_resp status", func(t *testing.T) {
		muStatus = http.StatusUnauthorized
		response = `{"base_resp":{"status_code":1004,"status_msg":"Invalid API key"}}`
		defer func() {
			muStatus = http.StatusOK
			response = `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/out.png"]}}`
		}()
		req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "provider_biz_error" ||
			typed.Code != "1004" || !strings.Contains(typed.Message, "Invalid API key") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("business error status code", func(t *testing.T) {
		response = `{"base_resp":{"status_code":1002,"status_msg":"Content policy violation"},"data":{"image_urls":[]}}`
		defer func() {
			response = `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/out.png"]}}`
		}()
		req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.ErrorType != "provider_biz_error" || typed.Code != "1002" ||
			!strings.Contains(typed.Message, "Content policy violation") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("empty images and empty url are invalid responses", func(t *testing.T) {
		for _, body := range []string{
			`{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":[]}}`,
			`{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":[""]}}`,
			`{"base_resp":{"status_code":0,"status_msg":"success"}}`,
		} {
			response = body
			req := baseImageRequest("minimax", "image-01", server.URL+"/v1")
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(context.Background(), req)
			requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		}
		response = `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"image_urls":["https://cdn.example.test/out.png"]}}`
	})

	t.Run("missing credentials", func(t *testing.T) {
		req := app.CreateImageRequest{
			Provider: "minimax", Model: "image-01",
			Credentials: model.Credential{BaseURL: server.URL + "/v1"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		if typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})
}
