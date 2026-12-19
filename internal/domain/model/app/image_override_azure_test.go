package app_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestAzureImageGenerationRequestAndResponse(t *testing.T) {
	var captured overrideHTTPCapture
	var responseBody atomic.Value
	responseBody.Store(`{"data":[{"b64_json":"aW1hZ2U="}],"output_format":"jpeg"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseBody.Load().(string))
	}))
	defer server.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("generation body mapping, base URL normalization and data URI", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1", server.URL+"/openai/deployments/ignored/")
		req.Params = app.ImageParams{
			Prompt:       "A cat",
			Size:         stringPtr("auto"),
			OutputFormat: stringPtr("jpeg"),
			Quality:      stringPtr("high"),
			Seed:         int64PtrValue(7),
		}
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("azure generate: %v", err)
		}
		if result.ImageURL != "data:image/jpeg;base64,aW1hZ2U=" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.method != http.MethodPost || captured.path != "/openai/v1/images/generations" {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" ||
			captured.headers.Get("User-Agent") != "lobehub/2.3.9" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		if body["model"] != "gpt-image-1" || body["prompt"] != "A cat" ||
			overrideNumber(t, body["n"]) != 1 || body["output_format"] != "jpeg" ||
			body["quality"] != "high" || overrideNumber(t, body["seed"]) != 7 {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["size"]; exists {
			t.Fatalf("size auto should be removed: %#v", body)
		}
		for _, key := range []string{"image", "imageUrl", "imageUrls", "input_fidelity"} {
			if _, exists := body[key]; exists {
				t.Fatalf("%s should not be sent for generation: %#v", key, body)
			}
		}
	})

	t.Run("url response and model mapping request override", func(t *testing.T) {
		responseBody.Store(`{"data":[{"url":"https://cdn.example.test/azure.png"}]}`)
		defer responseBody.Store(`{"data":[{"b64_json":"aW1hZ2U="}],"output_format":"jpeg"}`)
		mapped := newEmbeddedImageGenerator(t, app.ImageOptions{
			ModelIDMapping: map[string]string{"gpt-image-1": "azure-deployment"},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1", server.URL)
		req.Params = app.ImageParams{Prompt: "mapped"}
		result, err := mapped.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("azure mapped: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/azure.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if body := overrideJSONMap(t, captured.body); body["model"] != "azure-deployment" {
			t.Fatalf("mapped model = %#v", body["model"])
		}

		req.RequestModel = "request-deployment"
		if _, err := mapped.CreateImage(ctx, req); err != nil {
			t.Fatalf("azure request model: %v", err)
		}
		if body := overrideJSONMap(t, captured.body); body["model"] != "request-deployment" {
			t.Fatalf("request model = %#v", body["model"])
		}
	})

	t.Run("GIF generation keeps frame fields and drops size", func(t *testing.T) {
		responseBody.Store(`{"data":[{"b64_json":"R0lGODlh"}]}`)
		defer responseBody.Store(`{"data":[{"b64_json":"aW1hZ2U="}],"output_format":"jpeg"}`)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-2.6-flare", server.URL)
		req.Params = app.ImageParams{
			Prompt:          "gif",
			OutputFormat:    stringPtr("gif"),
			FrameCount:      intPtr(4),
			FrameDurationMs: intPtr(300),
			Size:            stringPtr("1024x1024"),
		}
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("azure gif: %v", err)
		}
		if result.ImageURL != "data:image/gif;base64,R0lGODlh" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		body := overrideJSONMap(t, captured.body)
		if overrideNumber(t, body["frame_count"]) != 4 ||
			overrideNumber(t, body["frame_duration_ms"]) != 300 ||
			body["output_format"] != "gif" {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["size"]; exists {
			t.Fatalf("GIF should drop size: %#v", body)
		}
	})
}

func TestAzureImageEditMultipartInputFidelityAndReferences(t *testing.T) {
	var (
		captured    atomic.Value
		refHits     atomic.Int64
		apiResponse atomic.Value
	)
	apiResponse.Store(`{"data":[{"url":"https://cdn.example.test/edited.png"}]}`)
	refServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNGBytes)
	}))
	defer refServer.Close()
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.Store(readMultipartRequest(t, r))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, apiResponse.Load().(string))
	}))
	defer apiServer.Close()
	generator := newEmbeddedImageGenerator(t, app.ImageOptions{})

	t.Run("single imageUrl data URI maps multipart and input_fidelity", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1", apiServer.URL)
		req.Params = app.ImageParams{
			Prompt:   "edit this",
			ImageURL: stringPtr(testPNGDataURI()),
			Size:     stringPtr("auto"),
		}
		result, err := generator.CreateImage(ctx, req)
		if err != nil {
			t.Fatalf("azure edit: %v", err)
		}
		if result.ImageURL != "https://cdn.example.test/edited.png" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		part := captured.Load().(capturedMultipart)
		if part.path != "/openai/v1/images/edits" {
			t.Fatalf("path = %q", part.path)
		}
		if part.header.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("auth = %q", part.header.Get("Authorization"))
		}
		if got := part.fields["input_fidelity"]; len(got) != 1 || got[0] != "high" {
			t.Fatalf("input_fidelity = %#v", got)
		}
		if got := part.fields["model"]; len(got) != 1 || got[0] != "gpt-image-1" {
			t.Fatalf("model = %#v", got)
		}
		if got := part.fields["n"]; len(got) != 1 || got[0] != "1" {
			t.Fatalf("n = %#v", got)
		}
		if _, exists := part.fields["size"]; exists {
			t.Fatalf("size auto should be removed")
		}
		if _, exists := part.fields["imageUrl"]; exists {
			t.Fatalf("imageUrl should not be a form field")
		}
		if len(part.files) != 1 || part.files[0].fieldName != "image" ||
			part.files[0].contentType != "image/png" || string(part.files[0].data) != string(testPNGBytes) {
			t.Fatalf("files = %#v", part.files)
		}
	})

	t.Run("multiple imageUrls use image[] and remote fetch is SSRF guarded", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-2", apiServer.URL)
		req.Params = app.ImageParams{
			Prompt:    "edit both",
			ImageURLs: []string{refServer.URL + "/a.png", testPNGDataURI()},
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("azure multi edit: %v", err)
		}
		if refHits.Load() != 1 {
			t.Fatalf("reference fetches = %d, want 1", refHits.Load())
		}
		part := captured.Load().(capturedMultipart)
		if len(part.files) != 2 ||
			part.files[0].fieldName != "image[]" ||
			part.files[1].fieldName != "image[]" {
			t.Fatalf("files = %#v", part.files)
		}
		if _, exists := part.fields["input_fidelity"]; exists {
			t.Fatalf("gpt-image-2 must not send input_fidelity: %#v", part.fields)
		}
	})

	t.Run("explicit input_fidelity overrides default and gpt-image-1-mini keeps baseline regex", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1-mini", apiServer.URL)
		req.Params = app.ImageParams{
			Prompt:        "edit",
			ImageURL:      stringPtr(testPNGDataURI()),
			InputFidelity: stringPtr("low"),
		}
		if _, err := generator.CreateImage(ctx, req); err != nil {
			t.Fatalf("azure mini edit: %v", err)
		}
		part := captured.Load().(capturedMultipart)
		if got := part.fields["input_fidelity"]; len(got) != 1 || got[0] != "low" {
			t.Fatalf("input_fidelity = %#v", got)
		}
	})

	t.Run("GIF edit fails after reference conversion", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-2.6-flare", apiServer.URL)
		req.Params = app.ImageParams{
			Prompt:       "gif",
			OutputFormat: stringPtr("gif"),
			ImageURL:     stringPtr(testPNGDataURI()),
		}
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Animated GIF output does not support reference images") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func TestAzureImageErrorsLimitsAndLifecycle(t *testing.T) {
	t.Run("upstream errors map and redact", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-request-id", "req-azure")
			switch r.URL.Path {
			case "/openai/v1/images/generations":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"API key not valid for `+testAPIKey+`","type":"invalid_request_error","code":"InvalidApiKey"}}`)
			default:
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"code":"DeploymentNotFound","message":"Deployment not found"}}`)
			}
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusBadRequest || typed.ErrorType != "invalid_api_key" ||
			typed.Code != "InvalidApiKey" || typed.RequestID != "req-azure" {
			t.Fatalf("error = %+v", typed)
		}
		assertNoSecret(t, "error text", typed.Error())
		assertNoSecret(t, "message", typed.Message)

		hunyuanLike := baseImageRequest("azure", "gpt-image-1", server.URL+"/missing")
		hunyuanLike.Params = app.ImageParams{Prompt: "p"}
		_, err = generator.CreateImage(ctx, hunyuanLike)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusNotFound || typed.ErrorType != "model_not_found" ||
			typed.Code != "DeploymentNotFound" {
			t.Fatalf("404 error = %+v", typed)
		}
	})

	t.Run("invalid 2xx response payloads", func(t *testing.T) {
		var body atomic.Value
		body.Store(`{"data":[]}`)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body.Load().(string))
		}))
		defer server.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req := baseImageRequest("azure", "gpt-image-1", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		cases := []struct {
			body    string
			message string
		}{
			{`{"data":[]}`, "missing or empty data array"},
			{`{"data":[null]}`, "first data item is null or undefined"},
			{`{"data":[{}]}`, "missing both b64_json and url fields"},
			{`not-json`, "malformed JSON"},
		}
		for _, tc := range cases {
			body.Store(tc.body)
			_, err := generator.CreateImage(ctx, req)
			typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
			if !strings.Contains(typed.Message, tc.message) {
				t.Fatalf("body %s message = %q", tc.body, typed.Message)
			}
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := app.CreateImageRequest{
			Provider: "azure", Model: "gpt-image-1",
			Credentials: model.Credential{BaseURL: "http://127.0.0.1:9"},
			Params:      app.ImageParams{Prompt: "p"},
		}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		if typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("canceled, timeout, ssrf and response limit", func(t *testing.T) {
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{})
		req := baseImageRequest("azure", "gpt-image-1", "http://127.0.0.1:9")
		req.Params = app.ImageParams{Prompt: "p"}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := generator.CreateImage(ctx, req)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", typed)
		}

		blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-r.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		}))
		defer blocking.Close()
		timeoutReq := baseImageRequest("azure", "gpt-image-1", blocking.URL)
		timeoutReq.Params = app.ImageParams{Prompt: "p"}
		timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer timeoutCancel()
		_, err = generator.CreateImage(timeoutCtx, timeoutReq)
		typed = requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(typed, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded: %v", typed)
		}

		ssrfGen := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: mustDefaultSSRFClient(t)})
		ssrfReq := baseImageRequest("azure", "gpt-image-1", blocking.URL)
		ssrfReq.Params = app.ImageParams{Prompt: "p"}
		_, err = ssrfGen.CreateImage(context.Background(), ssrfReq)
		requireErrorKind(t, err, app.ErrorKindSSRFBlocked)

		large := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Repeat("x", 128))
		}))
		defer large.Close()
		limitGen := newEmbeddedImageGenerator(t, app.ImageOptions{MaxResponseBytes: 8})
		limitReq := baseImageRequest("azure", "gpt-image-1", large.URL)
		limitReq.Params = app.ImageParams{Prompt: "p"}
		_, err = limitGen.CreateImage(context.Background(), limitReq)
		requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
	})

	t.Run("reference SSRF blocked before upstream", func(t *testing.T) {
		var apiHits atomic.Int64
		apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer apiServer.Close()
		generator := newEmbeddedImageGenerator(t, app.ImageOptions{SSRFClient: publicHostSSRF(t)})
		req := app.CreateImageRequest{
			Provider: "azure", Model: "gpt-image-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://api.example.test"},
			Params: app.ImageParams{
				Prompt:   "p",
				ImageURL: stringPtr("http://169.254.169.254/latest/meta-data/"),
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := generator.CreateImage(ctx, req)
		requireErrorKind(t, err, app.ErrorKindImageReferenceBlocked)
		if apiHits.Load() != 0 {
			t.Fatalf("upstream should not be called")
		}
	})
}
