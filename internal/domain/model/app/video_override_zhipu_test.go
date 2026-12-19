package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestZhipuVideoCreateAndPoll(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("create maps images and parameters", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"zhipu-task-123"}`,
		})
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		ref := "http://127.0.0.1:9/ref.jpg"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "zhipu",
			Model:    "cogvideox",
			Params: app.RuntimeVideoGenParams{
				AspectRatio:   stringPtr("16:9"),
				Duration:      float64Ptr(10),
				EndImageURL:   stringPtr(last),
				GenerateAudio: boolPtr(true),
				ImageURL:      stringPtr(first),
				ImageURLs:     []string{ref},
				Prompt:        "Full options test",
				Resolution:    stringPtr("1080p"),
				Size:          stringPtr("1080p"),
				Watermark:     boolPtr(true),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/paas/v4"},
		})
		if err != nil {
			t.Fatalf("create zhipu video: %v", err)
		}
		if result.InferenceID != "zhipu-task-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/api/paas/v4/videos/generations" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", captured.Headers.Get("Authorization"))
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "cogvideox" ||
			body["prompt"] != "Full options test" ||
			body["aspect_ratio"] != "16:9" ||
			body["duration"] != float64(10) ||
			body["with_audio"] != true ||
			body["size"] != "1080p" ||
			body["quality"] != "1080p" ||
			body["watermark_enabled"] != true {
			t.Fatalf("unexpected body: %#v", body)
		}
		images := body["image_url"].([]any)
		if len(images) != 3 ||
			images[0] != first || images[1] != ref || images[2] != last {
			t.Fatalf("image_url = %#v", images)
		}
	})

	t.Run("model mapping and minimal body", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"task-mapped"}`,
		})
		mappedRuntime := newOverrideVideoRuntime(t, app.VideoOptions{
			ModelIDMapping: map[string]string{"cog": "cogvideox-5b"},
		})
		_, err := mappedRuntime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "zhipu",
			Model:       "cog",
			Params:      app.RuntimeVideoGenParams{Prompt: "A robot dancing"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/paas/v4"},
		})
		if err != nil {
			t.Fatalf("create mapped zhipu video: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		if len(body) != 2 || body["model"] != "cogvideox-5b" ||
			body["prompt"] != "A robot dancing" {
			t.Fatalf("minimal body = %#v", body)
		}
	})

	t.Run("errors", func(t *testing.T) {
		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "zhipu",
			Model:       "cogvideox",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL + "/api/paas/v4"},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusPaymentRequired,
			Body:   `{"error":{"message":"Insufficient credits"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "zhipu",
			Model:       "cogvideox",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL + "/api/paas/v4"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Insufficient credits") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("poll states and query", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"task_status":"SUCCESS","video_result":[{"url":"https://cdn.zhipu.ai/video.mp4"}]}`},
			videoSequenceResponse{Body: `{"task_status":"FAIL","error":{"message":"Content moderation failed","code":"moderation"}}`},
			videoSequenceResponse{Body: `{"task_status":"RUNNING"}`},
			videoSequenceResponse{Body: `{"task_status":"SUCCESS","video_result":[]}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "zhipu",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/paas/v4"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.zhipu.ai/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodGet || call.Path != "/api/paas/v4/async-result/task-123" {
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

	t.Run("query status", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_status":"SUCCESS","id":"task-123","request_id":"req-456"}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "zhipu",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/api/paas/v4"},
		})
		if err != nil || status.Status != "SUCCESS" || status.ID != "task-123" {
			t.Fatalf("status = %+v err=%v", status, err)
		}
	})
}
