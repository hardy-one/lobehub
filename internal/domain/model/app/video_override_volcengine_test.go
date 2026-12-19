package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestVolcengineVideoOverride(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("requires webhook callback and maps body", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"task-abc-123"}`,
		})
		base := app.CreateVideoRequest{
			Provider: "volcengine",
			Model:    "doubao-video-model",
			Params: app.RuntimeVideoGenParams{
				Prompt: "a beautiful sunset over the ocean",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/v3"},
		}
		_, err := runtime.CreateVideo(context.Background(), base)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "requires a webhook callback URL") {
			t.Fatalf("message = %q", typed.Message)
		}

		requireCallback := base
		requireCallback.CallbackURL = "https://example.com/webhook"
		result, err := runtime.CreateVideo(context.Background(), requireCallback)
		if err != nil {
			t.Fatalf("create volcengine video: %v", err)
		}
		if result.InferenceID != "task-abc-123" ||
			result.CompletionMode != app.VideoGenerationCompletionModeWebhook {
			t.Fatalf("result = %+v", result)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost ||
			captured.Path != "/api/v3/contents/generations/tasks" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.Headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", captured.Headers)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "doubao-video-model" ||
			body["watermark"] != false ||
			body["callback_url"] != "https://example.com/webhook" {
			t.Fatalf("unexpected body: %#v", body)
		}
		content := body["content"].([]any)
		if len(content) != 1 || content[0].(map[string]any)["text"] != "a beautiful sunset over the ocean" {
			t.Fatalf("content = %#v", content)
		}
	})

	t.Run("maps frames, images, and all optional parameters", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"task-full"}`,
		})
		ref := "http://127.0.0.1:9/start.jpg"
		last := "http://127.0.0.1:9/end.jpg"
		req := app.CreateVideoRequest{
			Provider:    "volcengine",
			Model:       "doubao-seedance-2-0-fast-260128",
			CallbackURL: "https://example.com/webhook",
			Params: app.RuntimeVideoGenParams{
				AspectRatio:   stringPtr("16:9"),
				CameraFixed:   boolPtr(true),
				Duration:      float64Ptr(7),
				EndImageURL:   stringPtr(last),
				GenerateAudio: boolPtr(false),
				ImageURL:      stringPtr(ref),
				Prompt:        "p",
				Resolution:    stringPtr("1080p"),
				Seed:          int64PtrValue(42),
				Watermark:     boolPtr(true),
				WebSearch:     boolPtr(true),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/v3"},
		}
		if _, err := runtime.CreateVideo(context.Background(), req); err != nil {
			t.Fatalf("create volcengine video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if body["ratio"] != "16:9" ||
			body["duration"] != float64(7) ||
			body["generate_audio"] != false ||
			body["seed"] != float64(42) ||
			body["resolution"] != "1080p" ||
			body["camera_fixed"] != true ||
			body["watermark"] != true ||
			body["callback_url"] != "https://example.com/webhook" {
			t.Fatalf("unexpected body: %#v", body)
		}
		tools := body["tools"].([]any)
		if len(tools) != 1 || tools[0].(map[string]any)["type"] != "web_search" {
			t.Fatalf("tools = %#v", tools)
		}
		content := body["content"].([]any)
		if len(content) != 3 {
			t.Fatalf("content = %#v", content)
		}
		if content[1].(map[string]any)["role"] != "first_frame" ||
			content[2].(map[string]any)["role"] != "last_frame" {
			t.Fatalf("content roles = %#v", content)
		}
	})

	t.Run("imageUrls single plus endImageUrl and multiple references", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"id":"task-1"}`},
			videoSequenceResponse{Body: `{"id":"task-2"}`},
		)
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		ref := "http://127.0.0.1:9/ref.jpg"
		base := app.CreateVideoRequest{
			Provider:    "volcengine",
			Model:       "doubao-video-model",
			CallbackURL: "https://example.com/webhook",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		}
		firstReq := base
		firstReq.Params = app.RuntimeVideoGenParams{
			EndImageURL: stringPtr(last),
			ImageURLs:   []string{first},
			Prompt:      "p",
		}
		if _, err := runtime.CreateVideo(context.Background(), firstReq); err != nil {
			t.Fatalf("create volcengine first frame: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		content := body["content"].([]any)
		if len(content) != 3 ||
			content[1].(map[string]any)["role"] != "first_frame" ||
			content[2].(map[string]any)["role"] != "last_frame" {
			t.Fatalf("content = %#v", content)
		}

		multiReq := base
		multiReq.Params = app.RuntimeVideoGenParams{
			ImageURLs: []string{ref, first},
			Prompt:    "p",
		}
		if _, err := runtime.CreateVideo(context.Background(), multiReq); err != nil {
			t.Fatalf("create volcengine references: %v", err)
		}
		body = decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		content = body["content"].([]any)
		if len(content) != 3 ||
			content[1].(map[string]any)["role"] != "reference_image" ||
			content[2].(map[string]any)["role"] != "reference_image" {
			t.Fatalf("content = %#v", content)
		}
	})

	t.Run("errors and unsupported polling", func(t *testing.T) {
		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "volcengine",
			Model:       "doubao-video-model",
			CallbackURL: "https://example.com/webhook",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusTooManyRequests,
			Body:   `{"error":{"message":"Rate limit exceeded"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "volcengine",
			Model:       "doubao-video-model",
			CallbackURL: "https://example.com/webhook",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)

		_, err = runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "volcengine",
			InferenceID: "task-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoUnsupported)
		_, err = runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "volcengine",
			InferenceID: "task-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoUnsupported)
	})
}
