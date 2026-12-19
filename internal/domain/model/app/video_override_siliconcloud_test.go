package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestSiliconCloudVideoCreateAndPoll(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("create body mapping", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"requestId":"sc-request-123"}`,
		})
		ref := "http://127.0.0.1:9/image.jpg"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "siliconcloud",
			Model:    "stabilityai/stable-video-diffusion",
			Params: app.RuntimeVideoGenParams{
				ImageURL: stringPtr(ref),
				Prompt:   "A futuristic city",
				Seed:     int64PtrValue(42),
				Size:     stringPtr("1920x1080"),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create siliconcloud video: %v", err)
		}
		if result.InferenceID != "sc-request-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/v1/video/submit" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", captured.Headers.Get("Authorization"))
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "stabilityai/stable-video-diffusion" ||
			body["prompt"] != "A futuristic city" ||
			body["image_size"] != "1920x1080" ||
			body["seed"] != float64(42) ||
			body["image"] != ref {
			t.Fatalf("unexpected body: %#v", body)
		}
	})

	t.Run("omits nil seed and maps errors", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"requestId":"sc-request-2"}`,
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "siliconcloud",
			Model:       "model",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create siliconcloud video: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		if _, exists := body["seed"]; exists {
			t.Fatalf("seed must be omitted: %#v", body)
		}

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusPaymentRequired,
			Body:   `{"message":"Insufficient balance"}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "siliconcloud",
			Model:       "model",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Insufficient balance") {
			t.Fatalf("error = %+v", typed)
		}

		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "siliconcloud",
			Model:       "model",
			Params:      app.RuntimeVideoGenParams{Prompt: "Test"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
	})

	t.Run("poll and query use POST status endpoint", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"Succeed","results":{"videos":[{"url":"https://cdn.siliconcloud.cn/video.mp4"}]}}`},
			videoSequenceResponse{Body: `{"status":"Failed","reason":"Content moderation failed"}`},
			videoSequenceResponse{Body: `{"status":"Failed","error":{"message":"Provider error","code":"bad"}}`},
			videoSequenceResponse{Body: `{"status":"Processing"}`},
			videoSequenceResponse{Body: `{"status":"Succeed","results":{"videos":[]}}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "siliconcloud",
			InferenceID: "request-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.siliconcloud.cn/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodPost || call.Path != "/v1/video/status" {
			t.Fatalf("status call = %s %s", call.Method, call.Path)
		}
		if call.Headers.Get("Authorization") != "Bearer "+testAPIKey ||
			call.Headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", call.Headers)
		}
		body := decodeVideoJSONMap(t, call.Body)
		if body["requestId"] != "request-123" {
			t.Fatalf("status body = %#v", body)
		}

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Error != "Content moderation failed" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		codeFailure, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || codeFailure.Error != "Provider error" || codeFailure.ErrorCode != "bad" {
			t.Fatalf("code failure = %+v err=%v", codeFailure, err)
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

	t.Run("query status response", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"Processing","requestId":"request-123"}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "siliconcloud",
			InferenceID: "request-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil || status.Status != "Processing" || status.ID != "request-123" {
			t.Fatalf("status = %+v err=%v", status, err)
		}
	})
}
