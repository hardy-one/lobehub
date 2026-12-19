package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func imageTestRegistry(t *testing.T) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"openai": `id = "openai"
name = "OpenAI"
protocol = "openai_chat"
default_base_url = "https://api.openai.com/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
image_generation = true
image_output = true
`,
		"openrouter": `id = "openrouter"
name = "OpenRouter"
protocol = "openai_chat"
default_base_url = "https://openrouter.ai/api/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
image_output = true
image_generation = false
`,
		"novision": `id = "novision"
name = "No Image"
protocol = "openai_chat"
default_base_url = "https://novision.example.test/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
image_generation = false
image_output = false
`,
		"qwen": `id = "qwen"
name = "Qwen"
protocol = "openai_chat"
default_base_url = "https://qwen.example.test/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
image_generation = true
`,
		"adapter": `id = "adapter"
name = "Dedicated Adapter"
protocol = "adapter"
adapter = "special"
default_base_url = "https://adapter.example.test"
auth_scheme = "none"

[capabilities]
image_generation = true
`,
		"fal": `id = "fal"
name = "Fal"
protocol = "openai_chat"
default_base_url = "https://fal.example.test/v1"
auth_scheme = "bearer"

[capabilities]
image_generation = true
`,
		"gem": `id = "gem"
name = "Gemini"
protocol = "gemini"
default_base_url = "https://gem.example.test"
auth_scheme = "bearer"

[capabilities]
image_generation = true
image_output = true
`,
		"comfyui": `id = "comfyui"
name = "ComfyUI"
protocol = "adapter"
adapter = "comfyui"
default_base_url = "http://localhost:8188"
auth_scheme = "none"

[capabilities]
image_generation = true
`,
		"header": `id = "header"
name = "Header Auth"
protocol = "openai_chat"
default_base_url = "https://header.example.test/v1"
auth_scheme = "header"
auth_header = "x-api-key"
auth_prefix = "Key "
extra_headers = { "X-Provider" = "header-provider" }

[capabilities]
image_generation = true
`,
	})
}

func customImageRegistry(t *testing.T, baseURL string) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"custom": fmt.Sprintf(`id = "custom"
name = "Custom"
protocol = "openai_chat"
default_base_url = "https://default.example.test/v1"
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[[error_mapping]]
http_status = 418
error_type = "provider_biz_error"

[model_overrides]
"gpt-image-1" = { base_url = %q, extra_headers = { "X-Model" = "model-header" } }

[capabilities]
chat = true
image_generation = true
image_output = true
`, baseURL),
	})
}

func newImageGenerator(t *testing.T, options app.ImageOptions) *app.ImageGenerator {
	t.Helper()
	if options.Registry == nil {
		options.Registry = imageTestRegistry(t)
	}
	if options.SSRFClient == nil {
		options.SSRFClient = allowLoopbackSSRF(t)
	}
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	generator, err := app.NewImageGenerator(options)
	if err != nil {
		t.Fatalf("new image generator: %v", err)
	}
	return generator
}

func baseImageRequest(provider, modelID, baseURL string) app.CreateImageRequest {
	return app.CreateImageRequest{
		Provider:    provider,
		Model:       modelID,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func stringPtr(value string) *string { return &value }
func intPtr(value int) *int          { return &value }
func boolPtr(value bool) *bool       { return &value }

func decodeJSONMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode request JSON: %v (%s)", err, string(body))
	}
	return decoded
}

func TestImagesGenerationsParameterMappingAndResponse(t *testing.T) {
	type capturedRequest struct {
		path   string
		body   map[string]any
		header http.Header
	}
	var (
		captured []capturedRequest
		response atomic.Value
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			http.NotFound(w, r)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		captured = append(captured, capturedRequest{
			path:   r.URL.Path,
			body:   decodeJSONMap(t, payload),
			header: r.Header.Clone(),
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response.Load().([]byte))
	}))
	defer server.Close()
	baseURL := server.URL + "/v1"

	t.Run("basic generation maps params and fills usage and size", func(t *testing.T) {
		response.Store([]byte(`{
			"data":[{"b64_json":"aW1hZ2U="}],
			"usage":{"total_tokens":1000,"input_tokens":100,"output_tokens":900,
				"input_tokens_details":{"text_tokens":50,"image_tokens":50}}
		}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:  "a cat",
			Width:   intPtr(1024),
			Height:  intPtr(768),
			Size:    stringPtr("1024x1024"),
			Seed:    int64PtrValue(42),
			Quality: stringPtr("high"),
			Extra:   map[string]any{"custom_flag": true, "empty": ""},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,aW1hZ2U=" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if result.Width != 1024 || result.Height != 768 {
			t.Fatalf("width/height = %d/%d, want 1024/768", result.Width, result.Height)
		}
		if result.ModelUsage == nil || *result.ModelUsage.InputTextTokens != 50 ||
			*result.ModelUsage.InputImageTokens != 50 ||
			*result.ModelUsage.OutputImageTokens != 900 ||
			*result.ModelUsage.TotalTokens != 1000 {
			t.Fatalf("unexpected usage: %+v", result.ModelUsage)
		}
		last := captured[len(captured)-1]
		if last.body["model"] != "gpt-image-1" || last.body["prompt"] != "a cat" {
			t.Fatalf("unexpected body: %#v", last.body)
		}
		if last.body["size"] != "1024x1024" || last.body["quality"] != "high" {
			t.Fatalf("expected mapped params, got %#v", last.body)
		}
		if _, exists := last.body["custom_flag"]; !exists {
			t.Fatalf("expected Extra passthrough in %#v", last.body)
		}
		if _, exists := last.body["empty"]; exists {
			t.Fatalf("empty string should be cleaned: %#v", last.body)
		}
		if last.header.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("auth header = %q", last.header.Get("Authorization"))
		}
		if last.header.Get("Content-Type") != "application/json" {
			t.Fatalf("content type = %q", last.header.Get("Content-Type"))
		}
	})

	t.Run("size auto is removed and dall-e defaults response_format b64_json", func(t *testing.T) {
		response.Store([]byte(`{"data":[{"url":"https://cdn.example.test/image.png"}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "dall-e-3", baseURL)
		req.Params = app.ImageParams{Prompt: "a dog", Size: stringPtr("auto")}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/image.png" {
			t.Fatalf("url not passed through: %q", result.ImageURL)
		}
		if result.ModelUsage != nil {
			t.Fatalf("usage should be nil when absent: %+v", result.ModelUsage)
		}
		last := captured[len(captured)-1]
		if _, exists := last.body["size"]; exists {
			t.Fatalf("size auto should be removed: %#v", last.body)
		}
		if last.body["response_format"] != "b64_json" {
			t.Fatalf("dall-e response_format = %#v", last.body["response_format"])
		}
	})

	t.Run("response_format override wins over dall-e default", func(t *testing.T) {
		response.Store([]byte(`{"data":[{"url":"https://cdn.example.test/image.png"}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "dall-e-3", baseURL)
		req.Params = app.ImageParams{
			Prompt:         "a dog",
			ResponseFormat: stringPtr("url"),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		last := captured[len(captured)-1]
		if last.body["response_format"] != "url" {
			t.Fatalf("response_format = %#v", last.body["response_format"])
		}
	})

	t.Run("rejects imageUrl and imageUrls together without request", func(t *testing.T) {
		before := len(captured)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "merge",
			ImageURL:  stringPtr("https://example.com/a.png"),
			ImageURLs: []string{"https://example.com/b.png"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "either imageUrl or imageUrls") {
			t.Fatalf("message = %q", typed.Message)
		}
		if len(captured) != before {
			t.Fatalf("no upstream request should be made")
		}
	})

	t.Run("empty and whitespace imageUrl use generations path", func(t *testing.T) {
		response.Store([]byte(`{"data":[{"b64_json":"Z2Vu"}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		for _, raw := range []string{"", "   "} {
			req := baseImageRequest("openai", "gpt-image-1", baseURL)
			req.Params = app.ImageParams{Prompt: "p", ImageURL: stringPtr(raw)}
			if _, err := generator.CreateImage(context.Background(), req); err != nil {
				t.Fatalf("create image with imageUrl %q: %v", raw, err)
			}
			last := captured[len(captured)-1]
			if _, exists := last.body["image"]; exists {
				t.Fatalf("image should not be sent on generations: %#v", last.body)
			}
		}
	})

	t.Run("prompt is required", func(t *testing.T) {
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{Prompt: "  "}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "prompt is required") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func TestImagesGIFOutputParams(t *testing.T) {
	var (
		count    atomic.Int64
		lastBody map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		payload, _ := io.ReadAll(r.Body)
		lastBody = decodeJSONMap(t, payload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"b64_json":"R0lGODlh"}],"output_format":"gif"}`))
	}))
	defer server.Close()
	baseURL := server.URL + "/v1"

	t.Run("gif sends snake_case and returns gif data URI", func(t *testing.T) {
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-2.6-flare", baseURL)
		req.Params = app.ImageParams{
			Prompt:          "a cat",
			FrameCount:      intPtr(12),
			FrameDurationMs: intPtr(120),
			OutputFormat:    stringPtr("gif"),
			Size:            stringPtr("1024x1024"),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if lastBody["frame_count"] != float64(12) ||
			lastBody["frame_duration_ms"] != float64(120) ||
			lastBody["output_format"] != "gif" {
			t.Fatalf("unexpected gif fields: %#v", lastBody)
		}
		for _, key := range []string{"frameCount", "frameDurationMs", "outputFormat", "size"} {
			if _, exists := lastBody[key]; exists {
				t.Fatalf("%s should not be sent: %#v", key, lastBody)
			}
		}
		if result.ImageURL != "data:image/gif;base64,R0lGODlh" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
	})

	t.Run("static output drops frame fields and uses requested MIME fallback", func(t *testing.T) {
		serverStatic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := io.ReadAll(r.Body)
			lastBody = decodeJSONMap(t, payload)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"anBlZw=="}]}`))
		}))
		defer serverStatic.Close()
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-2.6-flare", serverStatic.URL+"/v1")
		req.Params = app.ImageParams{
			Prompt:          "a cat",
			FrameCount:      intPtr(9),
			FrameDurationMs: intPtr(200),
			OutputFormat:    stringPtr("jpeg"),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if lastBody["output_format"] != "jpeg" {
			t.Fatalf("output_format = %#v", lastBody)
		}
		if _, exists := lastBody["frame_count"]; exists {
			t.Fatalf("frame_count should be dropped: %#v", lastBody)
		}
		if _, exists := lastBody["frame_duration_ms"]; exists {
			t.Fatalf("frame_duration_ms should be dropped: %#v", lastBody)
		}
		if result.ImageURL != "data:image/jpeg;base64,anBlZw==" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
	})

	t.Run("gif with reference images fails before download and request", func(t *testing.T) {
		before := count.Load()
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-2.6-flare", baseURL)
		req.Params = app.ImageParams{
			Prompt:       "p",
			ImageURLs:    []string{"https://example.com/a.png"},
			OutputFormat: stringPtr("gif"),
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Animated GIF output does not support reference images") {
			t.Fatalf("message = %q", typed.Message)
		}
		if count.Load() != before {
			t.Fatalf("no upstream request should be made for GIF edit")
		}
	})
}

func TestImagesResponseMalformedAndUsageNormalization(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantText string
	}{
		{"empty body", "", "empty response body"},
		{"malformed json", "{not-json", "malformed JSON"},
		{"missing data", `{"usage":{"total_tokens":1}}`, "missing or empty data array"},
		{"data null", `{"data":null}`, "missing or empty data array"},
		{"data not array", `{"data":"not an array"}`, "missing or empty data array"},
		{"data empty array", `{"data":[]}`, "missing or empty data array"},
		{"first item null", `{"data":[null]}`, "first data item is null or undefined"},
		{"missing b64 and url", `{"data":[{"revised_prompt":"x"}]}`, "missing both b64_json and url"},
		{"malformed usage", `{"data":[{"b64_json":"x"}],"usage":"bad"}`, "malformed usage"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			generator := newImageGenerator(t, app.ImageOptions{})
			req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
			req.Params = app.ImageParams{Prompt: "p"}
			_, err := generator.CreateImage(context.Background(), req)
			typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
			if !strings.Contains(typed.Message, tc.wantText) {
				t.Fatalf("message = %q, want substring %q", typed.Message, tc.wantText)
			}
		})
	}
}

func TestImageUsageMissingBreakdownAndZeroTotalFallback(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	generator := newImageGenerator(t, app.ImageOptions{})

	body = `{"data":[{"b64_json":"eA=="}],"usage":{"input_tokens":7,"output_tokens":3,"total_tokens":0}}`
	req := baseImageRequest("openai", "gpt-image-1", server.URL+"/v1")
	req.Params = app.ImageParams{Prompt: "p"}
	result, err := generator.CreateImage(context.Background(), req)
	if err != nil {
		t.Fatalf("create image: %v", err)
	}
	usage := result.ModelUsage
	if usage == nil {
		t.Fatal("expected usage")
	}
	if *usage.InputTextTokens != 7 || *usage.InputImageTokens != 0 ||
		*usage.OutputImageTokens != 3 || *usage.TotalTokens != 10 {
		t.Fatalf("unexpected usage: text=%d image=%d out=%d total=%d",
			*usage.InputTextTokens, *usage.InputImageTokens,
			*usage.OutputImageTokens, *usage.TotalTokens)
	}
}

func int64PtrValue(value int64) *int64 { return &value }

func intPtrValue(value int) *int { return &value }

var _ = boolPtr
