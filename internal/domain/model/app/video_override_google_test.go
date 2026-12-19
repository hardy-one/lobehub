package app_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

const googleVideoDataURI = "data:image/png;base64,aGVsbG8="
const googleVideoDataURIAlt = "data:image/png;base64,d29ybGQ="

func googleCreateRequest(
	modelID string,
	baseURL string,
	params app.RuntimeVideoGenParams,
) app.CreateVideoRequest {
	return app.CreateVideoRequest{
		Provider:    "google",
		Model:       modelID,
		Params:      params,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func googleStatusRequest(
	baseURL string,
	inferenceID string,
) app.QueryVideoStatusRequest {
	return app.QueryVideoStatusRequest{
		Provider:    "google",
		InferenceID: inferenceID,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestGoogleVideoHelpers(t *testing.T) {
	if !app.IsGeminiOmniVideoModel("gemini-omni-1.1-flash") {
		t.Fatal("expected Gemini Omni model")
	}
	if app.IsGeminiOmniVideoModel("veo-2.0-generate-001") {
		t.Fatal("unexpected Gemini Omni match")
	}
}

func TestGoogleOmniCreateVideo(t *testing.T) {
	t.Run("creates background interaction with webhook", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/omni-123"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		callback := "https://callback.example/hook?token=secret"
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("9:16"),
				Prompt:      "A cat playing guitar",
			},
		)
		req.CallbackURL = callback
		req.PreferredCompletionMode = app.VideoGenerationCompletionModeWebhook
		result, err := runtime.CreateVideo(context.Background(), req)
		if err != nil {
			t.Fatalf("create omni video: %v", err)
		}
		if result.InferenceID != "interactions/omni-123" ||
			result.CompletionMode != app.VideoGenerationCompletionModeWebhook {
			t.Fatalf("unexpected result: %+v", result)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/v1beta/interactions" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("x-goog-api-key"); got != testAPIKey {
			t.Fatalf("api key header = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["background"] != true || body["store"] != true ||
			body["model"] != "gemini-omni-1.1-flash" ||
			body["input"] != "A cat playing guitar" {
			t.Fatalf("unexpected body: %#v", body)
		}
		if _, exists := body["api_version"]; exists {
			t.Fatalf("api_version must not be in the body: %#v", body)
		}
		generationConfig := body["generation_config"].(map[string]any)
		videoConfig := generationConfig["video_config"].(map[string]any)
		if videoConfig["task"] != "text_to_video" {
			t.Fatalf("generation_config = %#v", generationConfig)
		}
		responseFormat := body["response_format"].(map[string]any)
		if responseFormat["aspect_ratio"] != "9:16" ||
			responseFormat["delivery"] != "uri" ||
			responseFormat["type"] != "video" {
			t.Fatalf("response_format = %#v", responseFormat)
		}
		webhook := body["webhook_config"].(map[string]any)
		uris := webhook["uris"].([]any)
		if len(uris) != 1 || uris[0] != callback {
			t.Fatalf("webhook_config = %#v", webhook)
		}
	})

	t.Run("polling preference strips the callback", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/omni-poll"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{Prompt: "A cat playing guitar"},
		)
		req.CallbackURL = "https://callback.example/hook"
		result, err := runtime.CreateVideo(context.Background(), req)
		if err != nil {
			t.Fatalf("create omni video: %v", err)
		}
		if result.CompletionMode != app.VideoGenerationCompletionModePolling {
			t.Fatalf("completion mode = %q", result.CompletionMode)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if _, exists := body["webhook_config"]; exists {
			t.Fatalf("webhook_config must be stripped: %#v", body)
		}
	})

	t.Run("continuation sends only the new instruction", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/edit-456"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				ImageURL:  stringPtr("http://127.0.0.1:9/stale-start.jpg"),
				ImageURLs: []string{"http://127.0.0.1:9/stale-reference.jpg"},
				Prompt:    "Make the camera move more slowly",
			},
		)
		req.PreviousInteractionID = "interactions/source-123"
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create omni continuation: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if body["input"] != "Make the camera move more slowly" ||
			body["previous_interaction_id"] != "interactions/source-123" {
			t.Fatalf("unexpected continuation body: %#v", body)
		}
		if _, exists := body["generation_config"]; exists {
			t.Fatalf("generation_config must be omitted: %#v", body)
		}
	})

	t.Run("infers image-to-video from media even with stale task", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/image-456"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				ImageURLs: []string{googleVideoDataURI},
				Prompt:    "Animate this image",
				Task:      stringPtr("text_to_video"),
			},
		)
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create omni image video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		generationConfig := body["generation_config"].(map[string]any)
		videoConfig := generationConfig["video_config"].(map[string]any)
		if videoConfig["task"] != "image_to_video" {
			t.Fatalf("generation_config = %#v", generationConfig)
		}
		input := body["input"].([]any)
		if len(input) != 2 {
			t.Fatalf("input = %#v", input)
		}
		image := input[0].(map[string]any)
		if image["data"] != "aGVsbG8=" || image["mime_type"] != "image/png" ||
			image["type"] != "image" {
			t.Fatalf("image content = %#v", image)
		}
		text := input[1].(map[string]any)
		if text["text"] != "Animate this image" || text["type"] != "text" {
			t.Fatalf("text content = %#v", text)
		}
	})

	t.Run("reference mode folds all frame inputs", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/reference-789"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				EndImageURL: stringPtr(googleVideoDataURIAlt),
				ImageURL:    stringPtr(googleVideoDataURI),
				ImageURLs: []string{
					"data:image/png;base64,b25l",
					"data:image/png;base64,dHdv",
				},
				Prompt: "Put both characters in the same scene",
			},
		)
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create omni reference video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		generationConfig := body["generation_config"].(map[string]any)
		videoConfig := generationConfig["video_config"].(map[string]any)
		if videoConfig["task"] != "reference_to_video" {
			t.Fatalf("generation_config = %#v", generationConfig)
		}
		input := body["input"].([]any)
		if len(input) != 5 {
			t.Fatalf("input length = %d", len(input))
		}
	})

	t.Run("first and last frames let Gemini infer interpolation", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/frames-123"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				EndImageURL: stringPtr(googleVideoDataURIAlt),
				ImageURL:    stringPtr(googleVideoDataURI),
				Prompt:      "Transition from sunrise to night",
			},
		)
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create omni frame video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if _, exists := body["generation_config"]; exists {
			t.Fatalf("generation_config must be omitted: %#v", body)
		}
		if input := body["input"].([]any); len(input) != 3 {
			t.Fatalf("input length = %d", len(input))
		}
	})

	t.Run("resolution and missing interaction id", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/res-123"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		req := googleCreateRequest(
			"gemini-omni-1.1-flash",
			server.URL,
			app.RuntimeVideoGenParams{
				Prompt:     "A drone shot of mountains",
				Resolution: stringPtr("1080p"),
			},
		)
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create omni resolution video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		responseFormat := body["response_format"].(map[string]any)
		if responseFormat["resolution"] != "1080p" {
			t.Fatalf("response_format = %#v", responseFormat)
		}

		missingServer, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"gemini-omni-1.1-flash",
			missingServer.URL,
			app.RuntimeVideoGenParams{Prompt: "p"},
		))
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
	})
}

func TestGoogleVeoCreateVideo(t *testing.T) {
	t.Run("minimal request and operation inference id", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"name":"operations/test-op-123"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{Prompt: "A cat playing guitar"},
		))
		if err != nil {
			t.Fatalf("create veo video: %v", err)
		}
		if result.InferenceID != "operations/test-op-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost ||
			captured.Path != "/v1beta/models/veo-2.0-generate-001:predictLongRunning" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("x-goog-api-key"); got != testAPIKey {
			t.Fatalf("api key header = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		instances := body["instances"].([]any)
		if len(instances) != 1 ||
			instances[0].(map[string]any)["prompt"] != "A cat playing guitar" {
			t.Fatalf("body = %#v", body)
		}
		if _, exists := body["parameters"]; exists {
			t.Fatalf("parameters must be omitted when empty: %#v", body)
		}
	})

	t.Run("optional parameters and media", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"name":"operations/full-params"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{
				AspectRatio:   stringPtr("16:9"),
				Duration:      float64Ptr(10),
				EndImageURL:   stringPtr(googleVideoDataURIAlt),
				GenerateAudio: boolPtr(true),
				ImageURL:      stringPtr(googleVideoDataURI),
				ImageURLs:     []string{googleVideoDataURI, googleVideoDataURIAlt},
				Prompt:        "Full featured video",
				Resolution:    stringPtr("4k"),
				Seed:          int64PtrValue(12345),
			},
		))
		if err != nil {
			t.Fatalf("create veo video: %v", err)
		}
		if result.InferenceID != "operations/full-params" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		parameters := body["parameters"].(map[string]any)
		if parameters["aspectRatio"] != "16:9" ||
			parameters["durationSeconds"] != float64(10) ||
			parameters["resolution"] != "4k" ||
			parameters["generateAudio"] != true ||
			parameters["seed"] != float64(12345) {
			t.Fatalf("parameters = %#v", parameters)
		}
		instance := body["instances"].([]any)[0].(map[string]any)
		image := instance["image"].(map[string]any)
		if image["bytesBase64Encoded"] != "aGVsbG8=" || image["mimeType"] != "image/png" {
			t.Fatalf("image = %#v", image)
		}
		lastFrame := instance["lastFrame"].(map[string]any)
		if lastFrame["bytesBase64Encoded"] != "d29ybGQ=" {
			t.Fatalf("lastFrame = %#v", lastFrame)
		}
		references := instance["referenceImages"].([]any)
		if len(references) != 2 {
			t.Fatalf("referenceImages = %#v", references)
		}
	})

	t.Run("single imageUrls entry overrides imageUrl", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"name":"operations/single-image"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{
				ImageURL:  stringPtr(googleVideoDataURI),
				ImageURLs: []string{googleVideoDataURIAlt},
				Prompt:    "Animate this",
			},
		))
		if err != nil {
			t.Fatalf("create veo video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		instance := body["instances"].([]any)[0].(map[string]any)
		image := instance["image"].(map[string]any)
		if image["bytesBase64Encoded"] != "d29ybGQ=" {
			t.Fatalf("image = %#v", image)
		}
	})

	t.Run("downloads remote image through protected fetch", func(t *testing.T) {
		pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01}
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{
				Body:    string(pngBytes),
				Headers: map[string]string{"Content-Type": "image/png"},
			},
			videoSequenceResponse{Body: `{"name":"operations/fetched"}`},
		)
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{
				ImageURL: stringPtr(server.URL + "/first.png"),
				Prompt:   "Animate this",
			},
		))
		if err != nil {
			t.Fatalf("create veo video with remote image: %v", err)
		}
		imageCall := nextVideoCall(t, requests)
		if imageCall.Method != http.MethodGet || imageCall.Path != "/first.png" {
			t.Fatalf("image call = %s %s", imageCall.Method, imageCall.Path)
		}
		createCall := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, createCall.Body)
		image := body["instances"].([]any)[0].(map[string]any)["image"].(map[string]any)
		if image["bytesBase64Encoded"] != base64.StdEncoding.EncodeToString(pngBytes) ||
			image["mimeType"] != "image/png" {
			t.Fatalf("image = %#v", image)
		}
	})

	t.Run("missing operation name yields empty inference id and errors map", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{Prompt: "Test"},
		))
		if err != nil {
			t.Fatalf("create veo video: %v", err)
		}
		if result.InferenceID != "" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}

		errorServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusBadRequest,
			Body:   `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			errorServer.URL,
			app.RuntimeVideoGenParams{Prompt: "Test"},
		))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "invalid_api_key" ||
			!strings.Contains(typed.Message, "API key not valid") {
			t.Fatalf("unexpected error: %+v", typed)
		}
	})

	t.Run("remote image download failure is typed", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusNotFound,
			Body:   `not found`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.CreateVideo(context.Background(), googleCreateRequest(
			"veo-2.0-generate-001",
			server.URL,
			app.RuntimeVideoGenParams{
				ImageURL: stringPtr(server.URL + "/missing.png"),
				Prompt:   "Animate this",
			},
		))
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "HTTP 404") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func TestGoogleOmniPollVideo(t *testing.T) {
	t.Run("inline video and usage conversion", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{
				"id":"v1_omni-inline",
				"output_video":{"data":"base64-video","mime_type":"video/mp4"},
				"status":"completed",
				"usage":{
					"input_tokens_by_modality":[
						{"modality":"video","tokens":58511},
						{"modality":"text","tokens":43}
					],
					"output_tokens_by_modality":[{"modality":"video","tokens":57920}],
					"total_input_tokens":58554,
					"total_output_tokens":58945,
					"total_thought_tokens":383,
					"total_tokens":117882
				}
			}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "v1_omni-inline",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("poll omni: %v", err)
		}
		if result.Status != app.VideoPollStatusSuccess ||
			result.VideoURL != "data:video/mp4;base64,base64-video" {
			t.Fatalf("unexpected result: %+v", result)
		}
		if result.Usage == nil || result.Usage.CompletionTokens != 58945 ||
			result.Usage.TotalTokens != 117882 {
			t.Fatalf("usage = %+v", result.Usage)
		}
		modelUsage := result.Usage.ModelUsage
		if modelUsage == nil ||
			*modelUsage.InputTextTokens != 43 ||
			*modelUsage.InputVideoTokens != 58511 ||
			*modelUsage.OutputReasoningTokens != 383 ||
			*modelUsage.OutputTextTokens != 1025 ||
			*modelUsage.OutputVideoTokens != 57920 ||
			*modelUsage.TotalInputTokens != 58554 ||
			*modelUsage.TotalOutputTokens != 59328 ||
			*modelUsage.TotalTokens != 117882 {
			t.Fatalf("model usage = %+v", modelUsage)
		}
		if modelUsage.InputImageTokens != nil {
			t.Fatalf("input image tokens must stay nil: %+v", modelUsage.InputImageTokens)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v1beta/interactions/v1_omni-inline" {
			t.Fatalf("path = %q", captured.Path)
		}
	})

	t.Run("waits for Gemini file then returns download uri", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{
				Body: `{"id":"interactions/omni-uri","status":"completed","output_video":{"type":"video","uri":"files/generated-video"}}`,
			},
			videoSequenceResponse{
				Body: `{"downloadUri":"https://generativelanguage.googleapis.com/download/video","state":"ACTIVE"}`,
			},
		)
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "interactions/omni-uri",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("poll omni file: %v", err)
		}
		if result.Status != app.VideoPollStatusSuccess ||
			result.VideoURL != "https://generativelanguage.googleapis.com/download/video" ||
			result.Headers["x-goog-api-key"] != testAPIKey {
			t.Fatalf("unexpected result: %+v", result)
		}
		interactionCall := nextVideoCall(t, requests)
		if interactionCall.EscapedPath != "/v1beta/interactions/interactions%2Fomni-uri" {
			t.Fatalf("escaped interaction path = %q", interactionCall.EscapedPath)
		}
		fileCall := nextVideoCall(t, requests)
		if fileCall.Path != "/v1beta/files/generated-video" {
			t.Fatalf("file path = %q", fileCall.Path)
		}
	})

	t.Run("file failed, pending, and fallback download uri", func(t *testing.T) {
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		request := app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "interactions/omni-uri",
		}
		failedServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"completed","output_video":{"uri":"files/bad"}}`},
			videoSequenceResponse{Body: `{"state":"FAILED","error":{"message":"processing failed"}}`},
		)
		request.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: failedServer.URL}
		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "processing failed" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}

		pendingServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"completed","output_video":{"uri":"files/pending"}}`},
			videoSequenceResponse{Body: `{"state":"PROCESSING"}`},
		)
		request.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: pendingServer.URL}
		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}

		activeServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"completed","output_video":{"uri":"files/active"}}`},
			videoSequenceResponse{Body: `{"state":"ACTIVE"}`},
		)
		request.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: activeServer.URL}
		active, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || active.Status != app.VideoPollStatusSuccess ||
			active.VideoURL != "https://generativelanguage.googleapis.com/v1beta/files/active:download?alt=media" {
			t.Fatalf("active = %+v err=%v", active, err)
		}
	})

	t.Run("pending, failed, missing output, and uri without file match", func(t *testing.T) {
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		base := app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "interactions/omni",
		}
		pendingServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"in_progress"}`,
		})
		base.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: pendingServer.URL}
		pending, err := runtime.PollVideoStatus(context.Background(), base)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}

		errorServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"failed","steps":[{"error":{"message":"safety policy"}}]}`,
		})
		base.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: errorServer.URL}
		failed, err := runtime.PollVideoStatus(context.Background(), base)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "safety policy" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}

		noVideoServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"completed"}`,
		})
		base.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: noVideoServer.URL}
		noVideo, err := runtime.PollVideoStatus(context.Background(), base)
		if err != nil || noVideo.Status != app.VideoPollStatusFailed ||
			noVideo.Error != "Gemini interaction completed without video output" {
			t.Fatalf("no video = %+v err=%v", noVideo, err)
		}

		uriServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"completed","output_video":{"uri":"https://cdn.example/video.mp4"}}`,
		})
		base.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: uriServer.URL}
		uriResult, err := runtime.PollVideoStatus(context.Background(), base)
		if err != nil || uriResult.Status != app.VideoPollStatusSuccess ||
			uriResult.VideoURL != "https://cdn.example/video.mp4" ||
			uriResult.Headers["x-goog-api-key"] != testAPIKey {
			t.Fatalf("uri result = %+v err=%v", uriResult, err)
		}
	})
}

func TestGoogleOperationPollVideo(t *testing.T) {
	t.Run("done operation and generated videos", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"done":true,"response":{"generatedVideos":[{"video":{"uri":"https://storage.googleapis.com/video.mp4"}}]}}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "operations/test-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("poll operation: %v", err)
		}
		if result.Status != app.VideoPollStatusSuccess ||
			result.VideoURL != "https://storage.googleapis.com/video.mp4" ||
			result.Headers["x-goog-api-key"] != testAPIKey {
			t.Fatalf("unexpected result: %+v", result)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v1beta/operations/test-123" {
			t.Fatalf("path = %q", captured.Path)
		}
	})

	t.Run("raw MLDev generatedSamples shape", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"done":true,"response":{"generateVideoResponse":{"generatedSamples":[{"video":{"uri":"https://storage.googleapis.com/mldev.mp4"}}]}}}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "operations/mldev",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil || result.VideoURL != "https://storage.googleapis.com/mldev.mp4" {
			t.Fatalf("result = %+v err=%v", result, err)
		}
	})

	t.Run("qualified operation and pending state", func(t *testing.T) {
		qualified := "projects/test/locations/us-central1/publishers/google/models/veo/operations/test-123"
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"done":false,"name":"` + qualified + `","metadata":{"progress":50}}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: qualified,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil || result.Status != app.VideoPollStatusPending {
			t.Fatalf("result = %+v err=%v", result, err)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v1beta/"+qualified {
			t.Fatalf("path = %q", captured.Path)
		}
	})

	t.Run("operation errors and missing outputs", func(t *testing.T) {
		cases := []struct {
			name    string
			body    string
			wantErr string
			want    app.VideoPollStatus
		}{
			{
				name:    "error object",
				body:    `{"done":true,"error":{"code":403,"message":"Quota exceeded"}}`,
				wantErr: "Quota exceeded",
				want:    app.VideoPollStatusFailed,
			},
			{
				name:    "error without message",
				body:    `{"done":true,"error":{}}`,
				wantErr: "Video generation failed",
				want:    app.VideoPollStatusFailed,
			},
			{
				name:    "no video",
				body:    `{"done":true,"response":{}}`,
				wantErr: "No video generated",
				want:    app.VideoPollStatusFailed,
			},
			{
				name:    "rai reasons",
				body:    `{"done":true,"response":{"raiMediaFilteredReasons":["Content policy violation","Unsafe content"]}}`,
				wantErr: "Content policy violation",
				want:    app.VideoPollStatusFailed,
			},
			{
				name:    "empty generated videos",
				body:    `{"done":true,"response":{"generatedVideos":[]}}`,
				wantErr: "No video generated",
				want:    app.VideoPollStatusFailed,
			},
			{
				name:    "missing uri",
				body:    `{"done":true,"response":{"generatedVideos":[{"video":{}}]}}`,
				wantErr: "Video URL is empty",
				want:    app.VideoPollStatusFailed,
			},
		}
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: tc.body})
				result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
					Provider:    "google",
					InferenceID: "operations/test-123",
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				})
				if err != nil {
					t.Fatalf("poll operation: %v", err)
				}
				if result.Status != tc.want || result.Error != tc.wantErr {
					t.Fatalf("result = %+v, want status=%q error=%q", result, tc.want, tc.wantErr)
				}
			})
		}
	})

	t.Run("query status for interaction and operation", func(t *testing.T) {
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		operationServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"done":true,"response":{"generatedVideos":[{"video":{"uri":"https://cdn/v.mp4"}}]}}`,
		})
		operation, err := runtime.QueryVideoStatus(context.Background(), googleStatusRequest(
			operationServer.URL,
			"operations/test-123",
		))
		if err != nil {
			t.Fatalf("query operation: %v", err)
		}
		if operation.Status != "completed" || operation.VideoURL != "https://cdn/v.mp4" {
			t.Fatalf("operation = %+v", operation)
		}

		interactionServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"omni-1","status":"completed","output_video":{"uri":"https://cdn/omni.mp4"}}`,
		})
		interaction, err := runtime.QueryVideoStatus(context.Background(), googleStatusRequest(
			interactionServer.URL,
			"omni-1",
		))
		if err != nil {
			t.Fatalf("query interaction: %v", err)
		}
		if interaction.Status != "completed" || interaction.VideoURL != "https://cdn/omni.mp4" {
			t.Fatalf("interaction = %+v", interaction)
		}
	})

	t.Run("poll upstream HTTP error is typed", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusInternalServerError,
			Body:   `{"error":{"message":"upstream unavailable"}}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "google",
			InferenceID: "operations/test-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
	})
}
