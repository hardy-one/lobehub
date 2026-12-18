package app_test

import (
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

const testPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

var testPNGBytes = func() []byte {
	data, err := base64.StdEncoding.DecodeString(testPNGBase64)
	if err != nil {
		panic(err)
	}
	return data
}()

func testPNGDataURI() string { return "data:image/png;base64," + testPNGBase64 }

type multipartFile struct {
	fieldName   string
	filename    string
	contentType string
	data        []byte
}

type capturedMultipart struct {
	path   string
	fields map[string][]string
	files  []multipartFile
	header http.Header
}

func readMultipartRequest(t *testing.T, r *http.Request) capturedMultipart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type = %q, err = %v", r.Header.Get("Content-Type"), err)
	}
	reader := multipart.NewReader(r.Body, params["boundary"])
	captured := capturedMultipart{
		path:   r.URL.Path,
		fields: map[string][]string{},
		header: r.Header.Clone(),
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read multipart: %v", err)
		}
		payload, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		if part.FileName() != "" {
			captured.files = append(captured.files, multipartFile{
				fieldName:   part.FormName(),
				filename:    part.FileName(),
				contentType: part.Header.Get("Content-Type"),
				data:        payload,
			})
		} else {
			name := part.FormName()
			captured.fields[name] = append(captured.fields[name], string(payload))
		}
	}
	return captured
}

func TestImagesEditsMultipartAndReferences(t *testing.T) {
	var (
		captured      atomic.Value // capturedMultipart
		apiCount      atomic.Int64
		refCount      atomic.Int64
		responseBody  atomic.Value
		refServerBody = testPNGBytes
	)
	refServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refCount.Add(1)
		if r.URL.Path != "/ref.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(refServerBody)
	}))
	defer refServer.Close()

	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCount.Add(1)
		captured.Store(readMultipartRequest(t, r))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(responseBody.Load().([]byte))
	}))
	defer apiServer.Close()
	baseURL := apiServer.URL + "/v1"
	responseBody.Store([]byte(`{"data":[{"b64_json":"ZWRpdA=="}]}`))

	t.Run("single imageUrl data URI sends multipart image field", func(t *testing.T) {
		refCount.Store(0)
		apiCount.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:   "edit this",
			ImageURL: stringPtr(testPNGDataURI()),
			Size:     stringPtr("1024x1024"),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,ZWRpdA==" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		got := captured.Load().(capturedMultipart)
		if got.path != "/v1/images/edits" {
			t.Fatalf("path = %q", got.path)
		}
		if values := got.fields["model"]; len(values) != 1 || values[0] != "gpt-image-1" {
			t.Fatalf("model field = %#v", got.fields)
		}
		if values := got.fields["prompt"]; len(values) != 1 || values[0] != "edit this" {
			t.Fatalf("prompt field = %#v", got.fields)
		}
		if values := got.fields["size"]; len(values) != 1 || values[0] != "1024x1024" {
			t.Fatalf("size field = %#v", got.fields)
		}
		if values := got.fields["input_fidelity"]; len(values) != 1 || values[0] != "high" {
			t.Fatalf("input_fidelity field = %#v", got.fields)
		}
		if len(got.files) != 1 {
			t.Fatalf("files = %d, want 1", len(got.files))
		}
		file := got.files[0]
		if file.fieldName != "image" || file.filename != "image.png" ||
			file.contentType != "image/png" || string(file.data) != string(testPNGBytes) {
			t.Fatalf("unexpected file: %+v", file)
		}
		if refCount.Load() != 0 {
			t.Fatalf("data URI must not fetch remote references")
		}
	})

	t.Run("multiple references use image[] and preserve order from data URI and URL", func(t *testing.T) {
		refCount.Store(0)
		apiCount.Store(0)
		responseBody.Store([]byte(`{"data":[{"b64_json":"bXVsdGk="}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1-2025-04-15", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "merge",
			ImageURLs: []string{testPNGDataURI(), refServer.URL + "/ref.png"},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		if refCount.Load() != 1 {
			t.Fatalf("ref fetch count = %d, want 1", refCount.Load())
		}
		got := captured.Load().(capturedMultipart)
		if got.path != "/v1/images/edits" {
			t.Fatalf("path = %q", got.path)
		}
		if len(got.files) != 2 {
			t.Fatalf("files = %d, want 2", len(got.files))
		}
		for i, file := range got.files {
			if file.fieldName != "image[]" || file.filename != "image.png" ||
				file.contentType != "image/png" ||
				string(file.data) != string(testPNGBytes) {
				t.Fatalf("file %d unexpected: %+v", i, file)
			}
		}
		if values := got.fields["input_fidelity"]; len(values) != 1 || values[0] != "high" {
			t.Fatalf("input_fidelity = %#v", got.fields["input_fidelity"])
		}
	})

	t.Run("mini model does not send input_fidelity", func(t *testing.T) {
		apiCount.Store(0)
		responseBody.Store([]byte(`{"data":[{"b64_json":"bWluaQ=="}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1-mini", baseURL)
		req.Params = app.ImageParams{Prompt: "p", ImageURLs: []string{testPNGDataURI()}}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		got := captured.Load().(capturedMultipart)
		if _, exists := got.fields["input_fidelity"]; exists {
			t.Fatalf("mini should not send input_fidelity: %#v", got.fields)
		}
	})

	t.Run("gif edit fails before fetching reference or calling api", func(t *testing.T) {
		refCount.Store(0)
		apiCount.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-2.6-flare", baseURL)
		req.Params = app.ImageParams{
			Prompt:       "p",
			ImageURLs:    []string{refServer.URL + "/ref.png"},
			OutputFormat: stringPtr("gif"),
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Animated GIF output does not support reference images") {
			t.Fatalf("message = %q", typed.Message)
		}
		if refCount.Load() != 0 || apiCount.Load() != 0 {
			t.Fatalf("no fetch/request expected, got ref=%d api=%d",
				refCount.Load(), apiCount.Load())
		}
	})

	t.Run("sniffs MIME from bytes and ignores declared wrong image type", func(t *testing.T) {
		refCount.Store(0)
		apiCount.Store(0)
		responseBody.Store([]byte(`{"data":[{"b64_json":"c25pZmY="}]}`))
		refServerBody = testPNGBytes
		generator := newImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("openai", "gpt-image-1", baseURL)
		req.Params = app.ImageParams{
			Prompt:    "p",
			ImageURLs: []string{refServer.URL + "/ref.png"},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		got := captured.Load().(capturedMultipart)
		if len(got.files) != 1 || got.files[0].contentType != "image/png" {
			t.Fatalf("file content type should be sniffed png: %+v", got.files)
		}
	})
}

func TestChatImageMode(t *testing.T) {
	type chatCapture struct {
		path   string
		body   map[string]any
		header http.Header
	}
	var (
		captured atomic.Value
		count    atomic.Int64
		response atomic.Value
		refCount atomic.Int64
	)
	refServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refCount.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNGBytes)
	}))
	defer refServer.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		payload, _ := io.ReadAll(r.Body)
		captured.Store(chatCapture{
			path:   r.URL.Path,
			body:   decodeJSONMap(t, payload),
			header: r.Header.Clone(),
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response.Load().([]byte))
	}))
	defer server.Close()
	baseURL := server.URL + "/v1"

	t.Run("chat request shape and response", func(t *testing.T) {
		count.Store(0)
		response.Store([]byte(`{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,Y2hhdA=="}}]}}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:    "openrouter",
			Model:       "google/gemini-2.5-flash-image:image",
			Credentials: modelCredential(baseURL),
			Params:      app.ImageParams{Prompt: "Generate a cat image"},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,Y2hhdA==" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if result.Layers != nil {
			t.Fatalf("single image should not populate layers: %+v", result.Layers)
		}
		got := captured.Load().(chatCapture)
		if got.path != "/v1/chat/completions" {
			t.Fatalf("path = %q", got.path)
		}
		if got.body["model"] != "google/gemini-2.5-flash-image" || got.body["stream"] != false {
			t.Fatalf("unexpected body: %#v", got.body)
		}
		messages, ok := got.body["messages"].([]any)
		if !ok || len(messages) != 1 {
			t.Fatalf("messages = %#v", got.body["messages"])
		}
		message := messages[0].(map[string]any)
		if message["role"] != "user" {
			t.Fatalf("role = %#v", message["role"])
		}
		content := message["content"].([]any)
		if len(content) != 1 {
			t.Fatalf("content = %#v", content)
		}
		first := content[0].(map[string]any)
		if first["type"] != "text" || first["text"] != "Generate a cat image" {
			t.Fatalf("text part = %#v", first)
		}
	})

	t.Run("references sent in order as data URIs and URL is fetched through guard", func(t *testing.T) {
		count.Store(0)
		refCount.Store(0)
		response.Store([]byte(`{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,b3V0"}}]}}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		first := testPNGDataURI()
		req := app.CreateImageRequest{
			Provider:    "openrouter",
			Model:       "google/gemini-2.5-flash-image:image",
			Credentials: modelCredential(baseURL),
			Params: app.ImageParams{
				Prompt:    "merge",
				ImageURLs: []string{first, refServer.URL + "/ref.png"},
			},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		if refCount.Load() != 1 {
			t.Fatalf("ref fetch count = %d", refCount.Load())
		}
		got := captured.Load().(chatCapture)
		content := got.body["messages"].([]any)[0].(map[string]any)["content"].([]any)
		if len(content) != 3 {
			t.Fatalf("content parts = %d, want 3", len(content))
		}
		second := content[1].(map[string]any)
		third := content[2].(map[string]any)
		if second["type"] != "image_url" ||
			second["image_url"].(map[string]any)["url"] != first {
			t.Fatalf("first ref part = %#v", second)
		}
		wantURL := "data:image/png;base64," + testPNGBase64
		if third["image_url"].(map[string]any)["url"] != wantURL {
			t.Fatalf("second ref part = %#v", third)
		}
	})

	t.Run("rejects imageUrl for chat image models without request", func(t *testing.T) {
		count.Store(0)
		generator := newImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:    "openrouter",
			Model:       "google/gemini-2.5-flash-image:image",
			Credentials: modelCredential(baseURL),
			Params: app.ImageParams{
				Prompt:   "edit",
				ImageURL: stringPtr(testPNGDataURI()),
			},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "reference images in imageUrls, not imageUrl") {
			t.Fatalf("message = %q", typed.Message)
		}
		if count.Load() != 0 {
			t.Fatalf("no request expected")
		}
	})

	t.Run("RequestModel maps upstream model and strips :image", func(t *testing.T) {
		response.Store([]byte(`{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,bWFwcGVk"}}]}}]}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:     "openrouter",
			Model:        "logical-model:image",
			RequestModel: "upstream-model:image",
			Credentials:  modelCredential(baseURL),
			Params:       app.ImageParams{Prompt: "p"},
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("create image: %v", err)
		}
		got := captured.Load().(chatCapture)
		if got.body["model"] != "upstream-model" {
			t.Fatalf("model = %#v", got.body["model"])
		}
	})

	t.Run("multiple images populate layers and usage", func(t *testing.T) {
		response.Store([]byte(`{
			"choices":[{"message":{"images":[
				{"image_url":{"url":"data:image/png;base64,bGF5ZXIx"}},
				{"image_url":{"url":"data:image/png;base64,bGF5ZXIy"}}
			]}}],
			"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30,
				"prompt_tokens_details":{"cached_tokens":4},
				"completion_tokens_details":{"reasoning_tokens":2}}
		}`))
		generator := newImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider:    "openrouter",
			Model:       "m:image",
			Credentials: modelCredential(baseURL),
			Params:      app.ImageParams{Prompt: "p"},
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("create image: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,bGF5ZXIx" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if len(result.Layers) != 2 ||
			result.Layers[0].ImageURL != "data:image/png;base64,bGF5ZXIx" ||
			result.Layers[1].ImageURL != "data:image/png;base64,bGF5ZXIy" {
			t.Fatalf("layers = %+v", result.Layers)
		}
		usage := result.ModelUsage
		if usage == nil || *usage.InputTextTokens != 10 || *usage.OutputTextTokens != 18 ||
			*usage.OutputReasoningTokens != 2 || *usage.InputCachedTokens != 4 ||
			*usage.TotalTokens != 30 {
			t.Fatalf("unexpected usage: %+v", usage)
		}
	})
}

func TestChatImageMalformedResponses(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantText string
	}{
		{"missing choices", `{"choices":[]}`, "No message in chat completion response"},
		{"missing message", `{"choices":[{}]}`, "No message in chat completion response"},
		{"missing images", `{"choices":[{"message":{"content":"text"}}]}`, "No image generated in chat completion response"},
		{"empty images", `{"choices":[{"message":{"images":[]}}]}`, "No image generated in chat completion response"},
		{"missing image_url", `{"choices":[{"message":{"images":[{"other":1}]}}]}`, "No image generated in chat completion response"},
		{"missing url", `{"choices":[{"message":{"images":[{"image_url":{"detail":"high"}}]}}]}`, "No image generated in chat completion response"},
		{"malformed json", `{`, "malformed JSON"},
		{"business error", `{"error":{"message":"biz failed","type":"provider_error","code":"biz_code"}}`, "biz failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			generator := newImageGenerator(t, app.ImageOptions{})
			req := app.CreateImageRequest{
				Provider:    "openrouter",
				Model:       "m:image",
				Credentials: modelCredential(server.URL + "/v1"),
				Params:      app.ImageParams{Prompt: "p"},
			}
			_, err := generator.CreateImage(context.Background(), req)
			if tc.name == "business error" {
				typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
				if !strings.Contains(typed.Message, "biz failed") || typed.Code != "biz_code" {
					t.Fatalf("unexpected business error: %+v", typed)
				}
				return
			}
			typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
			if !strings.Contains(typed.Message, tc.wantText) {
				t.Fatalf("message = %q, want substring %q", typed.Message, tc.wantText)
			}
		})
	}
}

func modelCredential(baseURL string) model.Credential {
	return model.Credential{APIKey: testAPIKey, BaseURL: baseURL}
}
