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

func TestGoogleImagenImageRequestResponseAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"predictions":[{"bytesBase64Encoded":"aW1hZ2U=","mimeType":"image/png"}]}`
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

	t.Run("imagen predict request and response", func(t *testing.T) {
		req := baseImageRequest("google", "imagen-4.0-generate-preview-06-06", server.URL)
		req.Params = app.ImageParams{Prompt: "A landscape", AspectRatio: stringPtr("16:9")}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("google imagen: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,aW1hZ2U=" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.method != http.MethodPost ||
			captured.path != "/v1beta/models/imagen-4.0-generate-preview-06-06:predict" {
			t.Fatalf("request = %s %s", captured.method, captured.path)
		}
		if captured.headers.Get("x-goog-api-key") != testAPIKey ||
			captured.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		instances := body["instances"].([]any)
		parameters := body["parameters"].(map[string]any)
		if instances[0].(map[string]any)["prompt"] != "A landscape" ||
			overrideNumber(t, parameters["sampleCount"]) != 1 ||
			parameters["aspectRatio"] != "16:9" {
			t.Fatalf("body = %#v", body)
		}
	})

	t.Run("imagen generatedImages fallback and no image error", func(t *testing.T) {
		response = `{"generatedImages":[{"image":{"imageBytes":"ZmFsbGJhY2s="}}]}`
		req := baseImageRequest("google", "imagen-4.0", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil || result.ImageURL != "data:image/png;base64,ZmFsbGJhY2s=" {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		response = `{"predictions":[]}`
		_, err = generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
		if typed.ErrorType != "provider_no_image_generated" || typed.Message != "No image generated" {
			t.Fatalf("error = %+v", typed)
		}
		response = `{"predictions":[{"bytesBase64Encoded":"aW1hZ2U="}]}`
	})

	t.Run("imagen HTTP 400 maps invalid api key", func(t *testing.T) {
		statusCode = http.StatusBadRequest
		response = `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`
		defer func() {
			statusCode = http.StatusOK
			response = `{"predictions":[{"bytesBase64Encoded":"aW1hZ2U="}]}`
		}()
		req := baseImageRequest("google", "imagen-4.0", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})
}

func TestGoogleChatImageRequestResponseAndErrors(t *testing.T) {
	var captured overrideHTTPCapture
	var statusCode = http.StatusOK
	var response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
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

	t.Run("generateContent prompt config usage and final image", func(t *testing.T) {
		response = `{
			"candidates":[{"content":{"parts":[{"text":"Here is the generated image."},{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}],
			"usageMetadata":{
				"candidatesTokenCount":1500,
				"candidatesTokensDetails":[{"modality":"TEXT","tokenCount":20},{"modality":"IMAGE","tokenCount":1480}],
				"promptTokenCount":100,
				"promptTokensDetails":[{"modality":"TEXT","tokenCount":100}],
				"totalTokenCount":1600
			}
		}`
		req := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		req.Params = app.ImageParams{
			Prompt: "Create <cat & dog>", AspectRatio: stringPtr("auto"),
			Resolution: stringPtr("4K"), ThinkingLevel: stringPtr("high"),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("google chat: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,ZmluYWw=" {
			t.Fatalf("imageUrl = %q", result.ImageURL)
		}
		if captured.path != "/v1beta/models/gemini-2.5-flash-image:generateContent" {
			t.Fatalf("path = %q", captured.path)
		}
		if captured.headers.Get("x-goog-api-key") != testAPIKey {
			t.Fatalf("headers = %#v", captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		system := body["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(system, "<image_generation_contract>") ||
			!strings.Contains(system, "Return an image whenever possible") {
			t.Fatalf("system prompt = %q", system)
		}
		contents := body["contents"].([]any)
		message := contents[0].(map[string]any)
		if message["role"] != "user" {
			t.Fatalf("role = %#v", message["role"])
		}
		promptText := message["parts"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(promptText, "<image_generation_request>") ||
			!strings.Contains(promptText, "Create &lt;cat &amp; dog&gt;") ||
			!strings.Contains(promptText, "</user_request>") {
			t.Fatalf("user prompt = %q", promptText)
		}
		config := body["generationConfig"].(map[string]any)
		modalities := config["responseModalities"].([]any)
		if len(modalities) != 2 || modalities[0] != "TEXT" || modalities[1] != "IMAGE" {
			t.Fatalf("modalities = %#v", modalities)
		}
		imageConfig := config["imageConfig"].(map[string]any)
		if imageConfig["imageSize"] != "4K" {
			t.Fatalf("imageConfig = %#v", imageConfig)
		}
		if _, exists := imageConfig["aspectRatio"]; exists {
			t.Fatalf("auto aspect ratio should be omitted: %#v", imageConfig)
		}
		thinking := config["thinkingConfig"].(map[string]any)
		if thinking["thinkingLevel"] != "high" {
			t.Fatalf("thinking = %#v", thinking)
		}
		usage := result.ModelUsage
		if usage == nil || *usage.InputTextTokens != 100 || *usage.OutputImageTokens != 1480 ||
			*usage.OutputTextTokens != 20 || *usage.TotalInputTokens != 100 ||
			*usage.TotalOutputTokens != 1500 || *usage.TotalTokens != 1600 {
			t.Fatalf("usage = %+v", usage)
		}
		response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
	})

	t.Run("pro model ignores thinking level and aspect ratio plus resolution reach config", func(t *testing.T) {
		req := baseImageRequest("google", "gemini-3-pro-image-preview:image", server.URL)
		req.Params = app.ImageParams{
			Prompt: "p", AspectRatio: stringPtr("16:9"), Resolution: stringPtr("2K"),
			ThinkingLevel: stringPtr("low"),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("google pro: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		config := body["generationConfig"].(map[string]any)
		imageConfig := config["imageConfig"].(map[string]any)
		if imageConfig["aspectRatio"] != "16:9" || imageConfig["imageSize"] != "2K" {
			t.Fatalf("imageConfig = %#v", imageConfig)
		}
		if _, exists := config["thinkingConfig"]; exists {
			t.Fatalf("thinkingConfig should be omitted for pro: %#v", config)
		}
	})

	t.Run("edit inline data and validation errors", func(t *testing.T) {
		req := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		req.Params = app.ImageParams{
			Prompt:   "Add a red rose",
			ImageURL: stringPtr("data:image/png;base64,aW5wdXQ="),
		}
		if _, err := generator.CreateImage(context.Background(), req); err != nil {
			t.Fatalf("google edit: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
		inline := parts[1].(map[string]any)["inlineData"].(map[string]any)
		if inline["data"] != "aW5wdXQ=" || inline["mimeType"] != "image/png" {
			t.Fatalf("inline = %#v", inline)
		}

		conflict := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		conflict.Params = app.ImageParams{
			Prompt: "p", ImageURL: stringPtr("data:image/png;base64,aQ=="),
			ImageURLs: []string{"data:image/png;base64,aQ=="},
		}
		_, err := generator.CreateImage(context.Background(), conflict)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Cannot provide both imageUrl and imageUrls") {
			t.Fatalf("error = %+v", typed)
		}

		tooMany := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		tooMany.Params = app.ImageParams{Prompt: "p", ImageURLs: make([]string, 11)}
		for index := range tooMany.Params.ImageURLs {
			tooMany.Params.ImageURLs[index] = "data:image/png;base64,aQ=="
		}
		_, err = generator.CreateImage(context.Background(), tooMany)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Maximum 10 images allowed") {
			t.Fatalf("error = %+v", typed)
		}

		layersWithoutRef := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		layersWithoutRef.Params = app.ImageParams{Prompt: "p", ImageTask: stringPtr("layers")}
		_, err = generator.CreateImage(context.Background(), layersWithoutRef)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Layer decomposition requires a reference image") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("layers decomposition request and response", func(t *testing.T) {
		response = `{"candidates":[{"content":{"parts":[
			{"inlineData":{"data":"YmFja2dyb3VuZA==","mimeType":"image/png"}},
			{"inlineData":{"data":"ZHJhZnQ=","mimeType":"image/png"},"thought":true},
			{"inlineData":{"data":"Zm9yZWdyb3VuZA==","mimeType":"image/png"}}
		]}}]}`
		req := baseImageRequest("google", "gemini-3-pro-image-preview:image", server.URL)
		req.Params = app.ImageParams{
			Prompt: "split layers", ImageTask: stringPtr("layers"),
			LayerCount: intPtr(3), ImageURL: stringPtr("data:image/png;base64,aW5wdXQ="),
		}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil {
			t.Fatalf("google layers: %v", err)
		}
		if result.ImageURL != "data:image/png;base64,YmFja2dyb3VuZA==" || len(result.Layers) != 2 {
			t.Fatalf("result = %+v", result)
		}
		if result.Layers[1].ImageURL != "data:image/png;base64,Zm9yZWdyb3VuZA==" {
			t.Fatalf("layers = %+v", result.Layers)
		}
		body := overrideJSONMap(t, captured.body)
		system := body["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(system, "<layer_decomposition_contract>") {
			t.Fatalf("system = %q", system)
		}
		promptText := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(promptText, "<layer_count>3</layer_count>") {
			t.Fatalf("prompt = %q", promptText)
		}
		response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
	})

	t.Run("thought image fallback", func(t *testing.T) {
		response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZHJhZnQ=","mimeType":"image/png"},"thought":true}]}}]}`
		req := baseImageRequest("google", "gemini-nano-banana-2.1:image", server.URL)
		req.Params = app.ImageParams{Prompt: "A red apple"}
		result, err := generator.CreateImage(context.Background(), req)
		if err != nil || result.ImageURL != "data:image/png;base64,ZHJhZnQ=" {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
	})

	t.Run("no image policy and moderation errors", func(t *testing.T) {
		req := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		cases := []struct {
			name        string
			response    string
			errorType   string
			message     string
			reasonCode  string
			providerWhy string
		}{
			{
				name:       "text only",
				response:   `{"candidates":[{"content":{"parts":[{"text":"I cannot generate an image."}]}}]}`,
				errorType:  "provider_no_image_generated",
				message:    "I cannot generate an image.",
				reasonCode: "google_image_text_only_response",
			},
			{
				name:        "policy text signal",
				response:    `{"candidates":[{"content":{"parts":[{"text":"1"}]}}]}`,
				errorType:   "provider_content_policy_violation",
				message:     "Google image generation was blocked by text policy refusal.",
				reasonCode:  "google_image_content_policy_violation",
				providerWhy: "TEXT_POLICY_REFUSAL",
			},
			{
				name:        "safety finish reason",
				response:    `{"candidates":[{"content":{},"finishReason":"IMAGE_PROHIBITED_CONTENT"}]}`,
				errorType:   "provider_content_policy_violation",
				message:     "Google image generation was blocked by content policy.",
				reasonCode:  "google_image_content_policy_violation",
				providerWhy: "IMAGE_PROHIBITED_CONTENT",
			},
			{
				name:      "no image finish reason",
				response:  `{"candidates":[{"finishReason":"NO_IMAGE"}]}`,
				errorType: "provider_no_image_generated",
				message:   "No image generated",
			},
			{
				name:      "empty candidates",
				response:  `{"candidates":[]}`,
				errorType: "provider_no_image_generated",
				message:   "No image generated",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				response = tc.response
				_, err := generator.CreateImage(context.Background(), req)
				typed := requireErrorKind(t, err, app.ErrorKindImageResponseInvalid)
				if string(typed.ErrorType) != tc.errorType || typed.Message != tc.message ||
					typed.ReasonCode != tc.reasonCode || typed.ProviderReason != tc.providerWhy {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
		response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
	})

	t.Run("chat HTTP error maps provider error", func(t *testing.T) {
		statusCode = http.StatusBadRequest
		response = `{"error":{"code":400,"message":"API key not valid","status":"INVALID_ARGUMENT"}}`
		defer func() {
			statusCode = http.StatusOK
			response = `{"candidates":[{"content":{"parts":[{"inlineData":{"data":"ZmluYWw=","mimeType":"image/png"}}]}}]}`
		}()
		req := baseImageRequest("google", "gemini-2.5-flash-image:image", server.URL)
		req.Params = app.ImageParams{Prompt: "p"}
		_, err := generator.CreateImage(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 400 || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})
}
