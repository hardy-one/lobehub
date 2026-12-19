package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestXAIVideoCreateAndPoll(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("create body mapping", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"request_id":"xai-request-123"}`,
		})
		ref := "http://127.0.0.1:9/image.jpg"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "xai",
			Model:    "grok-2.1-video",
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("21:9"),
				Duration:    float64Ptr(6),
				ImageURL:    stringPtr(ref),
				Prompt:      "A cyberpunk city at night",
				Resolution:  stringPtr("4k"),
				Size:        stringPtr("1920x1080"),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create xai video: %v", err)
		}
		if result.InferenceID != "xai-request-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/v1/videos/generations" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", captured.Headers.Get("Authorization"))
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "grok-2.1-video" ||
			body["prompt"] != "A cyberpunk city at night" ||
			body["aspect_ratio"] != "21:9" ||
			body["duration"] != float64(6) ||
			body["resolution"] != "4k" ||
			body["size"] != "1920x1080" {
			t.Fatalf("unexpected body: %#v", body)
		}
		image := body["image"].(map[string]any)
		if image["url"] != ref {
			t.Fatalf("image = %#v", image)
		}
	})

	t.Run("errors", func(t *testing.T) {
		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "xai",
			Model:       "grok-2.1-video",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL + "/v1"},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusForbidden,
			Body:   `{"error":{"message":"Content policy violation"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "xai",
			Model:       "grok-2.1-video",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL + "/v1"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Content policy violation") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("poll states and query", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"done","video":{"url":"https://cdn.x.ai/video.mp4"}}`},
			videoSequenceResponse{Body: `{"status":"failed","error":{"message":"Content moderation failed","code":"moderation"}}`},
			videoSequenceResponse{Body: `{"status":"processing"}`},
			videoSequenceResponse{Body: `{"status":"done","video":{}}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "xai",
			InferenceID: "request-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.x.ai/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodGet || call.Path != "/v1/videos/request-123" {
			t.Fatalf("query call = %s %s", call.Method, call.Path)
		}
		if call.Headers.Get("Authorization") != "Bearer "+testAPIKey ||
			call.Headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", call.Headers)
		}

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Error != "Content moderation failed" ||
			failed.ErrorCode != "moderation" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}
		nextVideoCall(t, requests)

		noURL, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || noURL.Error != "Task succeeded but no video URL found" {
			t.Fatalf("no url = %+v err=%v", noURL, err)
		}
	})

	t.Run("query status and HTTP errors", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"processing","model":"grok-2.1-video","video":{"duration":6}}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "xai",
			InferenceID: "request-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil || status.Status != "processing" || status.Model != "grok-2.1-video" {
			t.Fatalf("status = %+v err=%v", status, err)
		}

		errorServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusNotFound,
			Body:   `{"error":{"message":"Request not found"}}`,
		})
		_, err = runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "xai",
			InferenceID: "invalid-request",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: errorServer.URL + "/v1"},
		})
		requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
	})
}
