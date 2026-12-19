package app_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestSiliconCloudImageRequestMappingAndResponse(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"images":[{"url":"https://cdn.example.test/silicon.png"}],"seed":1,"timings":{"inference":0.5}}`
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
	imageData := base64.StdEncoding.EncodeToString([]byte("image-data"))

	t.Run("maps parameters and image inputs", func(t *testing.T) {
		req := baseImageRequest("siliconcloud", "Qwen/Qwen-Image-Edit-2509", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt:         "edit",
			NegativePrompt: stringPtr("blurry"),
			Size:           stringPtr("1024x1024"),
			N:              intPtr(2),
			Steps:          intPtr(20),
			CFG:            float64Ptr(7.5),
			Seed:           int64PtrValue(42),
			ImageURLs: []string{
				"data:image/png;base64," + imageData,
				"data:image/jpeg;base64," + imageData,
				"data:image/png;base64," + imageData,
			},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("siliconcloud: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/silicon.png" {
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
		if body["model"] != "Qwen/Qwen-Image-Edit-2509" || body["prompt"] != "edit" ||
			body["negative_prompt"] != "blurry" || body["image_size"] != "1024x1024" ||
			overrideNumber(t, body["batch_size"]) != 2 ||
			overrideNumber(t, body["num_inference_steps"]) != 20 ||
			overrideNumber(t, body["cfg"]) != 7.5 ||
			overrideNumber(t, body["seed"]) != 42 {
			t.Fatalf("body = %#v", body)
		}
		if body["image"] != "data:image/png;base64,"+imageData ||
			body["image2"] != "data:image/jpeg;base64,"+imageData ||
			body["image3"] != "data:image/png;base64,"+imageData {
			t.Fatalf("image fields = %#v", body)
		}
	})

	t.Run("kolors maps cfg to guidance_scale and imageUrl to image", func(t *testing.T) {
		req := baseImageRequest("siliconcloud", "Kwai-Kolors/Kolors", server.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt:   "kolors",
			CFG:      float64Ptr(3.5),
			ImageURL: stringPtr("data:image/png;base64," + imageData),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("kolors: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if overrideNumber(t, body["guidance_scale"]) != 3.5 {
			t.Fatalf("guidance_scale = %#v", body["guidance_scale"])
		}
		if _, exists := body["cfg"]; exists {
			t.Fatalf("cfg should be renamed: %#v", body)
		}
		if body["image"] != "data:image/png;base64,"+imageData {
			t.Fatalf("image = %#v", body["image"])
		}
	})

	t.Run("invalid data uri reference fails", func(t *testing.T) {
		req := baseImageRequest("siliconcloud", "m", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p", ImageURL: stringPtr("data:image/png;base64,")}
		_, err := generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageReferenceFailed)
	})

	t.Run("HTTP errors map manifest error types", func(t *testing.T) {
		statusCode = http.StatusUnauthorized
		response = `{"message":"bad key"}`
		defer func() {
			statusCode = http.StatusOK
			response = `{"images":[{"url":"https://cdn.example.test/silicon.png"}]}`
		}()
		req := baseImageRequest("siliconcloud", "m", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("empty images is invalid response", func(t *testing.T) {
		response = `{"images":[]}`
		defer func() { response = `{"images":[{"url":"https://cdn.example.test/silicon.png"}]}` }()
		req := baseImageRequest("siliconcloud", "m", server.URL+"/v1")
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
	})
}
