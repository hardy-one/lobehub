package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestQwenVideoCreate(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	create := func(t *testing.T, serverURL, modelID string, params app.RuntimeVideoGenParams) (*app.CreateVideoResponse, capturedVideoCall) {
		t.Helper()
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"output":{"task_id":"qwen-task-123","task_status":"PENDING"},"request_id":"req-456"}`,
		})
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "qwen",
			Model:       modelID,
			Params:      params,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + serverURL},
		})
		if err != nil {
			t.Fatalf("create qwen video: %v", err)
		}
		return result, nextVideoCall(t, requests)
	}

	t.Run("text-to-video task", func(t *testing.T) {
		result, captured := create(t, "", "wan2.2-t2v-plus", app.RuntimeVideoGenParams{
			Prompt: "A beautiful sunset",
		})
		if result.InferenceID != "qwen-task-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		if captured.Method != http.MethodPost || captured.Path != "/api/v1/services/aigc/video-generation/video-synthesis" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if captured.Headers.Get("Authorization") != "Bearer "+testAPIKey ||
			captured.Headers.Get("X-DashScope-Async") != "enable" ||
			captured.Headers.Get("Content-Type") != "application/json" {
			t.Fatalf("headers = %#v", captured.Headers)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "wan2.2-t2v-plus" {
			t.Fatalf("model = %#v", body["model"])
		}
		parameters, ok := body["parameters"].(map[string]any)
		if !ok || len(parameters) != 0 {
			t.Fatalf("parameters = %#v", body["parameters"])
		}
	})

	t.Run("i2v model requires image and maps img_url", func(t *testing.T) {
		ref := "http://127.0.0.1:9/image.jpg"
		_, captured := create(t, "", "wan2.2-i2v-plus", app.RuntimeVideoGenParams{
			ImageURL: stringPtr(ref),
			Prompt:   "Animate this image",
		})
		body := decodeVideoJSONMap(t, captured.Body)
		input := body["input"].(map[string]any)
		if input["img_url"] != ref || input["prompt"] != "Animate this image" {
			t.Fatalf("input = %#v", input)
		}

		server, _ := newVideoSequenceServer(t)
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "qwen",
			Model:       "wan2.2-i2v-plus",
			Params:      app.RuntimeVideoGenParams{Prompt: "Animate this"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "imageUrl is required") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("keyframe model uses image2video endpoint", func(t *testing.T) {
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		_, captured := create(t, "", "wan2.2-kf2v-flash", app.RuntimeVideoGenParams{
			EndImageURL: stringPtr(last),
			ImageURL:    stringPtr(first),
			Prompt:      "Transform between frames",
		})
		if captured.Path != "/api/v1/services/aigc/image2video/video-synthesis" {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		input := body["input"].(map[string]any)
		if input["first_frame_url"] != first || input["last_frame_url"] != last {
			t.Fatalf("input = %#v", input)
		}

		server, _ := newVideoSequenceServer(t)
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "qwen",
			Model:       "wan2.2-kf2v-flash",
			Params:      app.RuntimeVideoGenParams{Prompt: "Transform"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "keyframe-to-video") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("vidu model builds image media", func(t *testing.T) {
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		_, captured := create(t, "", "vidu/viduq3-turbo_start-end2video", app.RuntimeVideoGenParams{
			Duration:    float64Ptr(5),
			EndImageURL: stringPtr(last),
			ImageURL:    stringPtr(first),
			Prompt:      "A cat jumps from the windowsill to the sofa",
			Resolution:  stringPtr("720p"),
		})
		body := decodeVideoJSONMap(t, captured.Body)
		input := body["input"].(map[string]any)
		media := input["media"].([]any)
		if len(media) != 2 ||
			media[0].(map[string]any)["url"] != first ||
			media[1].(map[string]any)["url"] != last ||
			media[0].(map[string]any)["type"] != "image" {
			t.Fatalf("media = %#v", media)
		}
		parameters := body["parameters"].(map[string]any)
		if parameters["duration"] != float64(5) || parameters["resolution"] != "720p" {
			t.Fatalf("parameters = %#v", parameters)
		}
	})

	t.Run("kling model media and resolution mode", func(t *testing.T) {
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		ref := "http://127.0.0.1:9/ref.jpg"
		_, captured := create(t, "", "kling/kling-v2-master", app.RuntimeVideoGenParams{
			EndImageURL: stringPtr(last),
			ImageURL:    stringPtr(first),
			ImageURLs:   []string{ref},
			Prompt:      "p",
			Resolution:  stringPtr("1080p"),
		})
		body := decodeVideoJSONMap(t, captured.Body)
		input := body["input"].(map[string]any)
		media := input["media"].([]any)
		if len(media) != 3 ||
			media[0].(map[string]any)["type"] != "first_frame" ||
			media[1].(map[string]any)["type"] != "first_frame" ||
			media[2].(map[string]any)["type"] != "last_frame" {
			t.Fatalf("media = %#v", media)
		}
		parameters := body["parameters"].(map[string]any)
		if parameters["mode"] != "pro" {
			t.Fatalf("parameters = %#v", parameters)
		}
	})

	t.Run("pixverse model media variants", func(t *testing.T) {
		ref := "http://127.0.0.1:9/ref.jpg"
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		_, captured := create(t, "", "pixverse/v4", app.RuntimeVideoGenParams{
			EndImageURL: stringPtr(last),
			ImageURL:    stringPtr(first),
			ImageURLs:   []string{ref},
			Prompt:      "p",
		})
		body := decodeVideoJSONMap(t, captured.Body)
		media := body["input"].(map[string]any)["media"].([]any)
		if len(media) != 3 ||
			media[0].(map[string]any)["type"] != "image_url" ||
			media[1].(map[string]any)["type"] != "first_frame" ||
			media[2].(map[string]any)["type"] != "last_frame" {
			t.Fatalf("media = %#v", media)
		}

		_, captured = create(t, "", "pixverse/v4", app.RuntimeVideoGenParams{
			ImageURL: stringPtr(first),
			Prompt:   "p",
		})
		body = decodeVideoJSONMap(t, captured.Body)
		media = body["input"].(map[string]any)["media"].([]any)
		if len(media) != 1 || media[0].(map[string]any)["type"] != "image_url" {
			t.Fatalf("single image media = %#v", media)
		}
	})

	t.Run("wan2.7 and happyhorse media and ratio", func(t *testing.T) {
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		ref := "http://127.0.0.1:9/ref.jpg"
		_, captured := create(t, "", "wan2.7-t2v", app.RuntimeVideoGenParams{
			AspectRatio: stringPtr("16:9"),
			EndImageURL: stringPtr(last),
			ImageURL:    stringPtr(first),
			ImageURLs:   []string{ref},
			Prompt:      "p",
		})
		body := decodeVideoJSONMap(t, captured.Body)
		parameters := body["parameters"].(map[string]any)
		if parameters["ratio"] != "16:9" {
			t.Fatalf("parameters = %#v", parameters)
		}
		if _, exists := parameters["aspectRatio"]; exists {
			t.Fatalf("aspectRatio must not be set for wan2.7: %#v", parameters)
		}
		media := body["input"].(map[string]any)["media"].([]any)
		if len(media) != 3 ||
			media[0].(map[string]any)["type"] != "first_frame" ||
			media[1].(map[string]any)["type"] != "reference_image" ||
			media[2].(map[string]any)["type"] != "last_frame" {
			t.Fatalf("media = %#v", media)
		}
	})

	t.Run("reference2video model uses reference_urls", func(t *testing.T) {
		first := "http://127.0.0.1:9/first.jpg"
		refs := []string{"http://127.0.0.1:9/a.jpg", "http://127.0.0.1:9/b.jpg"}
		_, captured := create(t, "", "wanx2.0-r2v", app.RuntimeVideoGenParams{
			ImageURL:  stringPtr(first),
			ImageURLs: refs,
			Prompt:    "p",
		})
		body := decodeVideoJSONMap(t, captured.Body)
		input := body["input"].(map[string]any)
		urls := input["reference_urls"].([]any)
		if len(urls) != 2 || urls[0] != refs[0] || urls[1] != refs[1] {
			t.Fatalf("reference_urls = %#v", urls)
		}
	})

	t.Run("optional parameters and suffix removal", func(t *testing.T) {
		_, captured := create(t, "/compatible-mode/v1", "wan2.2-t2v-plus", app.RuntimeVideoGenParams{
			AspectRatio:   stringPtr("16:9"),
			Duration:      float64Ptr(10),
			GenerateAudio: boolPtr(true),
			Prompt:        "Test",
			PromptExtend:  "high",
			Size:          stringPtr("1920x1080"),
			Watermark:     boolPtr(true),
		})
		if captured.Path != "/api/v1/services/aigc/video-generation/video-synthesis" {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		parameters := body["parameters"].(map[string]any)
		if parameters["size"] != "1920*1080" ||
			parameters["duration"] != float64(10) ||
			parameters["audio"] != true ||
			parameters["prompt_extend"] != "high" ||
			parameters["aspectRatio"] != "16:9" ||
			parameters["watermark"] != true {
			t.Fatalf("parameters = %#v", parameters)
		}
	})

	t.Run("invalid response and HTTP error", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"output":{"task_status":"PENDING"}}`,
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "qwen",
			Model:       "wan2.2-t2v-plus",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		serverHTTP, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusBadRequest,
			Body:   `{"message":"Invalid parameter"}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "qwen",
			Model:       "wan2.2-t2v-plus",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverHTTP.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Invalid parameter") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func TestQwenVideoPollAndQuery(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("poll states", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"output":{"task_id":"task-123","task_status":"SUCCEEDED","video_url":"https://cdn.qwen.com/video.mp4"},"request_id":"req-555"}`},
			videoSequenceResponse{Body: `{"output":{"task_id":"task-123","task_status":"FAILED","error_message":"Content policy violation"},"request_id":"req-666"}`},
			videoSequenceResponse{Body: `{"output":{"task_id":"task-123","task_status":"RUNNING"},"request_id":"req-777"}`},
			videoSequenceResponse{Body: `{"output":{"task_id":"task-123","task_status":"SUCCEEDED"},"request_id":"req-888"}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "qwen",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/compatible-mode/v1"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.qwen.com/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Method != http.MethodGet || call.Path != "/api/v1/tasks/task-123" {
			t.Fatalf("query call = %s %s", call.Method, call.Path)
		}
		if call.Headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", call.Headers.Get("Authorization"))
		}

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "Content policy violation" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}
		nextVideoCall(t, requests)

		noURL, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || noURL.Status != app.VideoPollStatusFailed ||
			noURL.Error != "Task succeeded but no video URL found" {
			t.Fatalf("no url = %+v err=%v", noURL, err)
		}
	})

	t.Run("query status and HTTP errors", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"output":{"task_id":"task-123","task_status":"RUNNING"},"request_id":"req-999"}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "qwen",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil || status.Status != "RUNNING" || status.ID != "task-123" {
			t.Fatalf("status = %+v err=%v", status, err)
		}

		errorServer, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusNotFound,
			Body:   `{"message":"Task not found"}`,
		})
		_, err = runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "qwen",
			InferenceID: "invalid-task",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: errorServer.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusNotFound {
			t.Fatalf("unexpected error: %+v", typed)
		}
	})
}
