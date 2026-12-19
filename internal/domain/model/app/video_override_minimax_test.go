package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestMiniMaxVideoCreate(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("legacy model create", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"minimax-task-123","base_resp":{"status_code":0,"status_msg":"success"}}`,
		})
		ref := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "video-01",
			Params: app.RuntimeVideoGenParams{
				Duration:    float64Ptr(10),
				EndImageURL: stringPtr(last),
				ImageURL:    stringPtr(ref),
				Prompt:      "A beautiful landscape",
				Resolution:  stringPtr("1080p"),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax video: %v", err)
		}
		if result.InferenceID != "minimax-task-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/v1/video_generation" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "video-01" ||
			body["prompt"] != "A beautiful landscape" ||
			body["aigc_watermark"] != false ||
			body["prompt_optimizer"] != false ||
			body["duration"] != float64(10) ||
			body["first_frame_image"] != ref ||
			body["last_frame_image"] != last ||
			body["resolution"] != "1080p" {
			t.Fatalf("unexpected body: %#v", body)
		}
	})

	t.Run("S2V-01 uses subject reference", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"task-s2v","base_resp":{"status_code":0,"status_msg":"success"}}`,
		})
		ref := "http://127.0.0.1:9/subject.jpg"
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "S2V-01",
			Params: app.RuntimeVideoGenParams{
				ImageURL: stringPtr(ref),
				Prompt:   "p",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax S2V: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		references := body["subject_reference"].([]any)
		entry := references[0].(map[string]any)
		if entry["type"] != "character" {
			t.Fatalf("subject_reference = %#v", references)
		}
		images := entry["image"].([]any)
		if len(images) != 1 || images[0] != ref {
			t.Fatalf("subject_reference image = %#v", images)
		}
	})

	t.Run("base_resp error and missing task id", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"task-error","base_resp":{"status_code":4001,"status_msg":"Invalid prompt"}}`,
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "minimax",
			Model:       "video-01",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.Message != "MiniMax video API error: Invalid prompt" ||
			typed.Code != "4001" {
			t.Fatalf("unexpected error: %+v", typed)
		}

		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"base_resp":{"status_code":0,"status_msg":"success"}}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "minimax",
			Model:       "video-01",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL + "/v1"},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
	})

	t.Run("H3 content API", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"h3-task-123"}`,
		})
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "MiniMax-H3",
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("9:16"),
				Duration:    float64Ptr(12),
				Prompt:      "A cinematic city at night",
				Resolution:  stringPtr("2K"),
				Watermark:   boolPtr(true),
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax h3: %v", err)
		}
		if result.InferenceID != "MiniMax-H3::h3-task-123" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v2/video_generation" {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["aigc_watermark"] != true ||
			body["model"] != "MiniMax-H3" ||
			body["ratio"] != "9:16" ||
			body["duration"] != float64(12) ||
			body["resolution"] != "2K" {
			t.Fatalf("unexpected body: %#v", body)
		}
		content := body["content"].([]any)
		if len(content) != 1 || content[0].(map[string]any)["text"] != "A cinematic city at night" {
			t.Fatalf("content = %#v", content)
		}
	})

	t.Run("H3 first and last frames use adaptive ratio", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"h3-frames-task"}`,
		})
		first := "http://127.0.0.1:9/first.jpg"
		last := "http://127.0.0.1:9/last.jpg"
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "MiniMax-H3",
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("16:9"),
				EndImageURL: stringPtr(last),
				ImageURL:    stringPtr(first),
				Prompt:      "Smoothly transition between these frames",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax h3 frames: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		if body["ratio"] != "adaptive" {
			t.Fatalf("ratio = %#v", body["ratio"])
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

	t.Run("H3 normalizes all visible inputs into reference images", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"h3-reference-task"}`,
		})
		first := "http://127.0.0.1:9/ignored-first.jpg"
		last := "http://127.0.0.1:9/ignored-last.jpg"
		ref1 := "http://127.0.0.1:9/reference-1.jpg"
		ref2 := "http://127.0.0.1:9/reference-2.jpg"
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "MiniMax-H3",
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("1:1"),
				EndImageURL: stringPtr(last),
				ImageURL:    stringPtr(first),
				ImageURLs:   []string{ref1, ref2},
				Prompt:      "Keep the referenced characters consistent",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax h3 refs: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		if body["ratio"] != "1:1" {
			t.Fatalf("ratio = %#v", body["ratio"])
		}
		content := body["content"].([]any)
		if len(content) != 5 {
			t.Fatalf("content = %#v", content)
		}
		for _, index := range []int{1, 2, 3, 4} {
			if content[index].(map[string]any)["role"] != "reference_image" {
				t.Fatalf("content[%d] = %#v", index, content[index])
			}
		}
	})

	t.Run("H3 keeps frames when reference entries are empty and rejects over nine", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"h3-frame-task"}`,
		})
		first := "http://127.0.0.1:9/first.jpg"
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "MiniMax-H3",
			Params: app.RuntimeVideoGenParams{
				ImageURL:  stringPtr(first),
				ImageURLs: []string{""},
				Prompt:    "Animate the frame",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create minimax h3 frame: %v", err)
		}
		body := decodeVideoJSONMap(t, nextVideoCall(t, requests).Body)
		content := body["content"].([]any)
		if len(content) != 2 || content[1].(map[string]any)["role"] != "first_frame" {
			t.Fatalf("content = %#v", content)
		}

		serverTooMany, requestsTooMany := newVideoSequenceServer(t)
		references := make([]string, 8)
		for index := range references {
			references[index] = "http://127.0.0.1:9/ref-" + string(rune('a'+index)) + ".jpg"
		}
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "minimax",
			Model:    "MiniMax-H3",
			Params: app.RuntimeVideoGenParams{
				EndImageURL: stringPtr("http://127.0.0.1:9/last.jpg"),
				ImageURL:    stringPtr(first),
				ImageURLs:   references,
				Prompt:      "Keep every visible reference",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverTooMany.URL + "/v1"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "up to 9 reference images") {
			t.Fatalf("message = %q", typed.Message)
		}
		select {
		case <-requestsTooMany:
			t.Fatal("no request should be made when references exceed the limit")
		default:
		}
	})

	t.Run("H3 custom v2 base URL and model mapping", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task_id":"h3-mapped"}`,
		})
		mappedRuntime := newOverrideVideoRuntime(t, app.VideoOptions{
			ModelIDMapping: map[string]string{"h3": "MiniMax-H3"},
		})
		_, err := mappedRuntime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "minimax",
			Model:       "h3",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/custom/v1/"},
		})
		if err != nil {
			t.Fatalf("create mapped minimax h3: %v", err)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/custom/v2/video_generation" {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "MiniMax-H3" {
			t.Fatalf("model = %#v", body["model"])
		}
	})
}

func TestMiniMaxVideoPollAndQuery(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("legacy success retrieves file and fail states", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"Success","file_id":"file-123","task_id":"task-123","base_resp":{"status_code":0,"status_msg":"success"}}`},
			videoSequenceResponse{Body: `{"file":{"download_url":"https://cdn.minimax.com/video.mp4"},"base_resp":{"status_code":0,"status_msg":"success"}}`},
			videoSequenceResponse{Body: `{"status":"Fail","base_resp":{"status_code":500,"status_msg":"Processing error"}}`},
			videoSequenceResponse{Body: `{"status":"Processing","base_resp":{"status_code":0,"status_msg":"success"}}`},
			videoSequenceResponse{Body: `{"status":"Success","task_id":"task-123","base_resp":{"status_code":0,"status_msg":"success"}}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://cdn.minimax.com/video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		first := nextVideoCall(t, requests)
		if first.Path != "/v1/query/video_generation" ||
			first.RawQuery != "task_id=task-123" {
			t.Fatalf("query call = %s?%s", first.Path, first.RawQuery)
		}
		second := nextVideoCall(t, requests)
		if second.Path != "/v1/files/retrieve" || second.RawQuery != "file_id=file-123" {
			t.Fatalf("file call = %s?%s", second.Path, second.RawQuery)
		}

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "Processing error" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}
		nextVideoCall(t, requests)

		noFile, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || noFile.Status != app.VideoPollStatusFailed ||
			noFile.Error != "Task succeeded but no file_id found" {
			t.Fatalf("no file = %+v err=%v", noFile, err)
		}
	})

	t.Run("legacy file retrieval errors become failed results", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"Success","file_id":"file-123"}`},
			videoSequenceResponse{Body: `{"base_resp":{"status_code":404,"status_msg":"File not found"}}`},
		)
		result, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil || result.Status != app.VideoPollStatusFailed ||
			result.Error != "Failed to retrieve video file: MiniMax file retrieve error: File not found" {
			t.Fatalf("result = %+v err=%v", result, err)
		}

		serverMissing, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"Success","file_id":"file-123"}`},
			videoSequenceResponse{Body: `{"file":{},"base_resp":{"status_code":0,"status_msg":"success"}}`},
		)
		missing, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL + "/v1"},
		})
		if err != nil || missing.Status != app.VideoPollStatusFailed ||
			missing.Error != "Failed to retrieve video file: Missing download_url in MiniMax file retrieve response" {
			t.Fatalf("missing = %+v err=%v", missing, err)
		}
	})

	t.Run("H3 poll states and encoded query path", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"task":{"id":"h3-task-123","model":"MiniMax-H3","status":"succeeded","content":{"url":"https://cdn.minimax.com/h3-video.mp4"}}}`},
			videoSequenceResponse{Body: `{"task":{"id":"h3-task-123","model":"MiniMax-H3","status":"queued"}}`},
			videoSequenceResponse{Body: `{"task":{"id":"h3-task-123","model":"MiniMax-H3","status":"failed","error":{"message":"Generation failed"}}}`},
			videoSequenceResponse{Body: `{"task":{"id":"h3-task-123","model":"MiniMax-H3","status":"expired"}}`},
			videoSequenceResponse{Body: `{}`},
		)
		request := app.PollVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "MiniMax-H3::h3-task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		}
		success, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || success.VideoURL != "https://cdn.minimax.com/h3-video.mp4" {
			t.Fatalf("success = %+v err=%v", success, err)
		}
		call := nextVideoCall(t, requests)
		if call.Path != "/v2/query/video_generation/h3-task-123" {
			t.Fatalf("path = %q", call.Path)
		}

		pending, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || pending.Status != app.VideoPollStatusPending {
			t.Fatalf("pending = %+v err=%v", pending, err)
		}
		nextVideoCall(t, requests)

		failed, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || failed.Error != "Generation failed" {
			t.Fatalf("failed = %+v err=%v", failed, err)
		}
		nextVideoCall(t, requests)

		expired, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || expired.Error != "Video generation expired" {
			t.Fatalf("expired = %+v err=%v", expired, err)
		}

		missing, err := runtime.PollVideoStatus(context.Background(), request)
		if err != nil || missing.Error != "Missing task in MiniMax H3 status response" {
			t.Fatalf("missing = %+v err=%v", missing, err)
		}
	})

	t.Run("H3 query encodes slash in task id", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"task":{"id":"h3/task","model":"MiniMax-H3","status":"running"}}`,
		})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "MiniMax-H3::h3/task",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil || status.Status != "running" {
			t.Fatalf("status = %+v err=%v", status, err)
		}
		call := nextVideoCall(t, requests)
		if call.EscapedPath != "/v2/query/video_generation/h3%2Ftask" {
			t.Fatalf("escaped path = %q", call.EscapedPath)
		}
	})

	t.Run("status HTTP error uses base_resp message", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusTooManyRequests,
			Body:   `{"base_resp":{"status_code":1006,"status_msg":"Rate limit exceeded"}}`,
		})
		_, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "minimax",
			InferenceID: "task-123",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.Message != "Rate limit exceeded" || typed.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("unexpected error: %+v", typed)
		}
	})
}
