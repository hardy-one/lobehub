package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestWenxinVideoCreateAndPoll(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("create strips v2 suffix and maps content", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"wenxin-task-123"}`,
		})
		ref := "http://127.0.0.1:9/image.jpg"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "wenxin",
			Model:    "cogvideox",
			Params: app.RuntimeVideoGenParams{
				AspectRatio:   stringPtr("16:9"),
				Duration:      float64Ptr(10),
				GenerateAudio: boolPtr(true),
				ImageURL:      stringPtr(ref),
				Prompt:        "Animate this",
				PromptExtend:  true,
				Watermark:     boolPtr(true),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v2"},
		})
		if err != nil {
			t.Fatalf("create wenxin video: %v", err)
		}
		if result.InferenceID != "wenxin-task-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/video/generations" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", captured.Headers.Get("Authorization"))
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "cogvideox" ||
			body["aspect_ratio"] != "16:9" ||
			body["duration"] != float64(10) ||
			body["generate_audio"] != true ||
			body["prompt_extend"] != true ||
			body["watermark"] != true {
			t.Fatalf("unexpected body: %#v", body)
		}
		content := body["content"].([]any)
		if len(content) != 2 ||
			content[0].(map[string]any)["text"] != "Animate this" ||
			content[1].(map[string]any)["type"] != "image_url" {
			t.Fatalf("content = %#v", content)
		}
		image := content[1].(map[string]any)["image_url"].(map[string]any)
		if image["url"] != ref {
			t.Fatalf("image content = %#v", image)
		}
	})

	t.Run("response and HTTP errors", func(t *testing.T) {
		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "wenxin",
			Model:       "cogvideox",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusBadRequest,
			Body:   `{"message":"Invalid parameters"}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "wenxin",
			Model:       "cogvideox",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Invalid parameters") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("poll states and query", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"succeeded","content":{"video_url":"https://cdn.wenxin.com/video.mp4"}}`},
			videoSequenceResponse{Body: `{"status":"failed"}`},
			videoSequenceResponse{Body: `{"status":"processing"}`},
			videoSequenceResponse{Body: `{"status":"succeeded","content":{}}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "wenxin",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v2"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.wenxin.com/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodGet ||
			call.Path != "/video/generations" ||
			call.RawQuery != "task_id=task-123" {
			t.Fatalf("poll call = %s %s?%s", call.Method, call.Path, call.RawQuery)
		}
		if call.Headers.Get("Authorization") != "Bearer "+testAPIKey ||
			call.Headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", call.Headers)
		}

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "Video generation failed" {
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

		queryServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"processing","task_id":"task-123","width":1920,"height":1080}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "wenxin",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: queryServer.URL},
		})
		if err != nil || status.Status != "processing" || status.ID != "task-123" {
			t.Fatalf("status = %+v err=%v", status, err)
		}
	})

	t.Run("status HTTP error", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusNotFound,
			Body:   `{"message":"Task not found"}`,
		})
		_, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "wenxin",
			InferenceID: "invalid-task",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
	})
}
