package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestHunyuanVideoCreateAndPoll(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("creates task and parses model qualified inference id", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"video-task-1","request_id":"req-1"}`,
		})
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "hunyuan",
			Model:    "hy-video-1.5",
			Params: app.RuntimeVideoGenParams{
				Prompt: "一只小狗",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create hunyuan video: %v", err)
		}
		if result.InferenceID != "hy-video-1.5::video-task-1" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/api/video/submit" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		if got := captured.Headers.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content type = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if len(body) != 2 || body["model"] != "hy-video-1.5" || body["prompt"] != "一只小狗" {
			t.Fatalf("unexpected body: %#v", body)
		}
	})

	t.Run("image resolution and watermark mapping", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"video-task-2"}`,
		})
		ref := "http://127.0.0.1:9/image.png"
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "hunyuan",
			Model:    "hy-video-1.5",
			Params: app.RuntimeVideoGenParams{
				ImageURL:   stringPtr(ref),
				Prompt:     "p",
				Resolution: stringPtr("720p"),
				Watermark:  boolPtr(true),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create hunyuan video: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		image := body["image"].(map[string]any)
		if image["url"] != ref || body["resolution"] != "720p" ||
			body["logo_add"] != float64(1) {
			t.Fatalf("unexpected body: %#v", body)
		}

		serverFalse, requestsFalse := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"video-task-3"}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "hunyuan",
			Model:    "hy-video-1.5",
			Params: app.RuntimeVideoGenParams{
				Prompt:    "p",
				Watermark: boolPtr(false),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverFalse.URL},
		})
		if err != nil {
			t.Fatalf("create hunyuan video: %v", err)
		}
		body = decodeVideoJSONMap(t, nextVideoCall(t, requestsFalse).Body)
		if _, exists := body["logo_add"]; exists {
			t.Fatalf("logo_add must be omitted when false: %#v", body)
		}
	})

	t.Run("business and HTTP errors", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"error":{"message":"content rejected","code":"bad_prompt"}}`,
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "hunyuan",
			Model:       "hy-video-1.5",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.Message != "Hunyuan API error: content rejected" || typed.Code != "bad_prompt" {
			t.Fatalf("unexpected error: %+v", typed)
		}

		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "hunyuan",
			Model:       "hy-video-1.5",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusBadRequest,
			Body:   `{"error":{"message":"bad request"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "hunyuan",
			Model:       "hy-video-1.5",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "bad request") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("query and poll states", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"request_id":"req-2","object":"video","status":"queued"}`},
			videoSequenceResponse{Body: `{"request_id":"req-3","status":"completed","data":{"url":"https://example.com/video.mp4"}}`},
			videoSequenceResponse{Body: `{"request_id":"req-4","status":"completed","url":"https://example.com/top.mp4"}`},
			videoSequenceResponse{Body: `{"request_id":"req-5","status":"completed"}`},
			videoSequenceResponse{Body: `{"request_id":"req-6","status":"failed"}`},
			videoSequenceResponse{Body: `{"error":{"message":"task exploded","code":"task_failed"}}`},
		)
		inferenceID := "hy-video-1.5::video-task-4"
		request := app.PollVideoStatusRequest{
			Provider:    "hunyuan",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		}
		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodPost || call.Path != "/api/video/query" {
			t.Fatalf("query call = %s %s", call.Method, call.Path)
		}
		body := decodeVideoJSONMap(t, call.Body)
		if body["model"] != "hy-video-1.5" || body["id"] != "video-task-4" {
			t.Fatalf("query body = %#v", body)
		}

		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://example.com/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		nextVideoCall(t, requests)

		topLevel, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || topLevel.VideoURL != "https://example.com/top.mp4" {
			t.Fatalf("top level = %+v err=%v", topLevel, err)
		}
		nextVideoCall(t, requests)

		missingURL, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || missingURL.Status != app.VideoPollStatusFailed ||
			missingURL.Error != "Video task completed but no URL was returned" {
			t.Fatalf("missing url = %+v err=%v", missingURL, err)
		}
		nextVideoCall(t, requests)

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "Video generation failed" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		errorResult, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || errorResult.Status != app.VideoPollStatusFailed ||
			errorResult.Error != "task exploded" || errorResult.ErrorCode != "task_failed" {
			t.Fatalf("error result = %+v err=%v", errorResult, err)
		}
	})

	t.Run("query status and inference id without model", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"completed","data":{"url":"https://example.com/v.mp4"}}`},
			videoSequenceResponse{Body: `{"status":"queued"}`},
		)
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "hunyuan",
			InferenceID: "hy-video-1.5::video-task-5",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("query hunyuan: %v", err)
		}
		if status.Status != "completed" || status.VideoURL != "https://example.com/v.mp4" {
			t.Fatalf("status = %+v", status)
		}
		nextVideoCall(t, requests)

		_, err = runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "hunyuan",
			InferenceID: "bare-task-id",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("query hunyuan bare id: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		if _, exists := body["model"]; exists || body["id"] != "bare-task-id" {
			t.Fatalf("bare id body = %#v", body)
		}
	})
}
