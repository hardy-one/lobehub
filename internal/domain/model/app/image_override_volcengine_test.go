package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestVolcengineImageRequestMappingAndResponse(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"data":[{"url":"https://cdn.example.test/volc.png","size":"1024x768"}]}`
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

	t.Run("success maps params and extracts size", func(t *testing.T) {
		req := baseImageRequest("volcengine", "doubao-seedream", server.URL+"/api/v3")
		req.Params = app.ImageParams{
			Prompt:       "landscape",
			CFG:          float64Ptr(7.5),
			ImageURLs:    []string{"https://in/1.png", "https://in/2.png"},
			Size:         stringPtr("2048x2048"),
			Width:        intPtr(1024),
			Height:       intPtr(1024),
			Seed:         int64PtrValue(42),
			Watermark:    boolPtr(true),
			WebSearch:    boolPtr(true),
			PromptExtend: "fast",
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("volcengine: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/volc.png" ||
			result.Width != 1024 || result.Height != 768 {
			t.Fatalf("result = %+v", result)
		}
		if captured.method != http.MethodPost || captured.path != "/api/v3/images/generations" {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" ||
			captured.headers.Get("User-Agent") != "lobehub/2.3.9" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "doubao-seedream" || body["prompt"] != "landscape" ||
			overrideNumber(t, body["guidance_scale"]) != 7.5 ||
			body["watermark"] != true || overrideNumber(t, body["seed"]) != 42 ||
			body["size"] != "2048x2048" {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["width"]; exists {
			t.Fatalf("width should be stripped when size set: %#v", body)
		}
		if _, exists := body["height"]; exists {
			t.Fatalf("height should be stripped when size set: %#v", body)
		}
		if _, exists := body["promptExtend"]; exists {
			t.Fatalf("promptExtend should be removed: %#v", body)
		}
		if _, exists := body["webSearch"]; exists {
			t.Fatalf("webSearch should be removed: %#v", body)
		}
		tools, ok := body["tools"].([]any)
		if !ok || len(tools) != 1 || tools[0].(map[string]any)["type"] != "web_search" {
			t.Fatalf("tools = %#v", body["tools"])
		}
		optimize := body["optimize_prompt_options"].(map[string]any)
		if optimize["mode"] != "fast" {
			t.Fatalf("optimize = %#v", optimize)
		}
		images := body["image"].([]any)
		if len(images) != 2 || images[0] != "https://in/1.png" {
			t.Fatalf("image = %#v", body["image"])
		}
	})

	t.Run("width height conversion and single imageUrl", func(t *testing.T) {
		req := baseImageRequest("volcengine", "m", server.URL+"/api/v3")
		req.Params = app.ImageParams{
			Prompt:   "p",
			Width:    intPtr(1024),
			Height:   intPtr(768),
			ImageURL: stringPtr("https://in/single.png"),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("volcengine: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if body["size"] != "1024x768" || body["image"] != "https://in/single.png" ||
			body["watermark"] != false {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["width"]; exists {
			t.Fatalf("width should be converted: %#v", body)
		}
		if _, exists := body["optimize_prompt_options"]; exists {
			t.Fatalf("optimize should be omitted: %#v", body)
		}
		if _, exists := body["tools"]; exists {
			t.Fatalf("tools should be omitted: %#v", body)
		}
	})

	t.Run("only width is preserved and empty image array removed", func(t *testing.T) {
		req := baseImageRequest("volcengine", "m", server.URL+"/api/v3")
		req.Params = app.ImageParams{
			Prompt:       "p",
			Width:        intPtr(1024),
			ImageURLs:    []string{},
			PromptExtend: "off",
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("volcengine: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		if overrideNumber(t, body["width"]) != 1024 {
			t.Fatalf("width = %#v", body["width"])
		}
		if _, exists := body["size"]; exists {
			t.Fatalf("size should be omitted: %#v", body)
		}
		if _, exists := body["image"]; exists {
			t.Fatalf("empty image should be removed: %#v", body)
		}
		if _, exists := body["optimize_prompt_options"]; exists {
			t.Fatalf("promptExtend off should not optimize: %#v", body)
		}
	})

	t.Run("base64 response prefers b64_json and uses jpeg", func(t *testing.T) {
		response = `{"data":[{"b64_json":"aGk=","url":"https://ignored","size":"512x512"}]}`
		defer func() { response = `{"data":[{"url":"https://cdn.example.test/volc.png","size":"1024x768"}]}` }()
		req := baseImageRequest("volcengine", "m", server.URL+"/api/v3")
		req.Params = app.ImageParams{Prompt: "p"}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("volcengine: %v", err)
		}
		if result.ImageURL != "data:image/jpeg;base64,aGk=" || result.Width != 512 || result.Height != 512 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("malformed size and response errors", func(t *testing.T) {
		response = `{"data":[{"url":"https://cdn.example.test/volc.png","size":"bad"}]}`
		req := baseImageRequest("volcengine", "m", server.URL+"/api/v3")
		req.Params = app.ImageParams{Prompt: "p"}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil || result.Width != 0 || result.Height != 0 {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		for _, body := range []string{`{"data":[]}`, `{}`, `{"data":[null]}`, `{"data":[{"revised_prompt":"x"}]}`} {
			response = body
			_, err := generator.CreateImage(context.Background(), req)
			requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		}
		statusCode = http.StatusBadRequest
		response = `{"error":{"message":"bad request"}}`
		_, err = generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || typed.ErrorType != "provider_biz_error" {
			t.Fatalf("error = %+v", typed)
		}
		statusCode = http.StatusOK
		response = `{"data":[{"url":"https://cdn.example.test/volc.png"}]}`
	})
}
