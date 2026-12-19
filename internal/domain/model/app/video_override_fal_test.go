package app_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestFalVideoHelpers(t *testing.T) {
	t.Run("task-routed text-to-video", func(t *testing.T) {
		endpoint, input, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			AspectRatio:  stringPtr("9:16"),
			Duration:     float64Ptr(10),
			Prompt:       "a cat",
			PromptExtend: "quality",
			Resolution:   stringPtr("1080P"),
			Seed:         int64PtrValue(7),
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "minimax/h3-max/text-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		if input["aspect_ratio"] != "9:16" ||
			input["duration"] != float64(10) ||
			input["enable_safety_checker"] != false ||
			input["prompt"] != "a cat" ||
			input["prompt_expansion_mode"] != "quality" ||
			input["resolution"] != "1080P" ||
			input["seed"] != int64(7) {
			t.Fatalf("unexpected input: %#v", input)
		}
	})

	t.Run("first and last frames route to image-to-video without aspect ratio", func(t *testing.T) {
		endpoint, input, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			AspectRatio: stringPtr("16:9"),
			EndImageURL: stringPtr("https://img/last.png"),
			ImageURL:    stringPtr("https://img/first.png"),
			Prompt:      "morph",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "minimax/h3-max/image-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		if input["image_url"] != "https://img/first.png" ||
			input["end_image_url"] != "https://img/last.png" ||
			input["prompt_expansion_mode"] != "balanced" {
			t.Fatalf("unexpected input: %#v", input)
		}
		if _, exists := input["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio must be omitted: %#v", input)
		}
	})

	t.Run("last frame alone routes to image-to-video", func(t *testing.T) {
		endpoint, _, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			EndImageURL: stringPtr("https://img/last.png"),
			Prompt:      "p",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "minimax/h3-max/image-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
	})

	t.Run("reference images fold first and last frames into the pool", func(t *testing.T) {
		endpoint, input, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			AspectRatio: stringPtr("1:1"),
			EndImageURL: stringPtr("https://img/last.png"),
			ImageURL:    stringPtr("https://img/first.png"),
			ImageURLs:   []string{"https://img/a.png", "https://img/b.png"},
			Prompt:      "Image 1 walks with Image 2",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "minimax/h3-max/reference-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		references, ok := input["reference_image_urls"].([]string)
		if !ok || len(references) != 4 ||
			references[0] != "https://img/first.png" ||
			references[1] != "https://img/a.png" ||
			references[2] != "https://img/b.png" ||
			references[3] != "https://img/last.png" {
			t.Fatalf("reference_image_urls = %#v", input["reference_image_urls"])
		}
		if input["aspect_ratio"] != "1:1" {
			t.Fatalf("aspect_ratio = %#v", input["aspect_ratio"])
		}
		if _, exists := input["image_url"]; exists {
			t.Fatalf("image_url must be omitted: %#v", input)
		}
	})

	t.Run("reference-only request keeps the last frame as a reference", func(t *testing.T) {
		_, input, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			EndImageURL: stringPtr("https://img/last.png"),
			ImageURLs:   []string{"https://img/a.png"},
			Prompt:      "p",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		references := input["reference_image_urls"].([]string)
		if len(references) != 2 || references[0] != "https://img/a.png" ||
			references[1] != "https://img/last.png" {
			t.Fatalf("reference_image_urls = %#v", references)
		}
	})

	t.Run("seedance sends audio and string duration without H3 fields", func(t *testing.T) {
		endpoint, input, err := app.BuildFalVideoRequest("bytedance/seedance-2.5", app.RuntimeVideoGenParams{
			AspectRatio:   stringPtr("21:9"),
			Duration:      float64Ptr(12),
			GenerateAudio: boolPtr(false),
			Prompt:        "a kite",
			Resolution:    stringPtr("480p"),
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "bytedance/seedance-2.5/text-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		if input["duration"] != "12" || input["generate_audio"] != false ||
			input["aspect_ratio"] != "21:9" || input["prompt"] != "a kite" ||
			input["resolution"] != "480p" {
			t.Fatalf("unexpected input: %#v", input)
		}
		if _, exists := input["enable_safety_checker"]; exists {
			t.Fatalf("unexpected H3 field: %#v", input)
		}
	})

	t.Run("seedance reference images use image_urls", func(t *testing.T) {
		endpoint, input, err := app.BuildFalVideoRequest("bytedance/seedance-2.5", app.RuntimeVideoGenParams{
			AspectRatio: stringPtr("16:9"),
			ImageURLs:   []string{"https://img/a.png"},
			Prompt:      "@Image1 on a beach",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if endpoint != "bytedance/seedance-2.5/reference-to-video" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		if urls, ok := input["image_urls"].([]string); !ok || len(urls) != 1 ||
			urls[0] != "https://img/a.png" {
			t.Fatalf("image_urls = %#v", input["image_urls"])
		}
		if _, exists := input["reference_image_urls"]; exists {
			t.Fatalf("unexpected reference_image_urls: %#v", input)
		}
	})

	t.Run("unknown model and nil seed handling", func(t *testing.T) {
		if _, _, err := app.BuildFalVideoRequest("unknown/model", app.RuntimeVideoGenParams{
			Prompt: "p",
		}); err == nil || !strings.Contains(err.Error(), "Unsupported fal video model") {
			t.Fatalf("err = %v", err)
		}
		_, input, err := app.BuildFalVideoRequest("minimax/h3-max", app.RuntimeVideoGenParams{
			Prompt: "p",
		})
		if err != nil {
			t.Fatalf("build fal request: %v", err)
		}
		if _, exists := input["seed"]; exists {
			t.Fatalf("seed must be omitted: %#v", input)
		}
	})

	t.Run("inference id round trip", func(t *testing.T) {
		id := app.ToFalVideoInferenceID("minimax/h3-max", "req-1")
		if id != "minimax/h3-max/requests/req-1" {
			t.Fatalf("id = %q", id)
		}
		appID, requestID, err := app.ParseFalVideoInferenceID(id)
		if err != nil || appID != "minimax/h3-max" || requestID != "req-1" {
			t.Fatalf("parse = %q %q %v", appID, requestID, err)
		}
		if _, _, err := app.ParseFalVideoInferenceID("invalid"); err == nil {
			t.Fatal("expected invalid inference id error")
		}
		endpoints := app.GetFalTaskRoutedVideoEndpoints("minimax/h3-max")
		if len(endpoints) != 3 || endpoints[0] != "minimax/h3-max/text-to-video" {
			t.Fatalf("endpoints = %#v", endpoints)
		}
	})
}

func TestFalVideoCreateAndPoll(t *testing.T) {
	t.Run("submits to task endpoint and returns request path inference id", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"request_id":"req-1"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		ref := server.URL + "/first.png"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "fal",
			Model:    "minimax/h3-max",
			Params: app.RuntimeVideoGenParams{
				ImageURL: stringPtr(ref),
				Prompt:   "p",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create fal video: %v", err)
		}
		if result.InferenceID != "minimax/h3-max/requests/req-1" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		if result.CompletionMode != app.VideoGenerationCompletionModePolling {
			t.Fatalf("completion mode = %q", result.CompletionMode)
		}
		captured := nextVideoCall(t, requests)
		if captured.Method != http.MethodPost || captured.Path != "/minimax/h3-max/image-to-video" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Key "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		if got := captured.Headers.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content type = %q", got)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["prompt"] != "p" || body["image_url"] != ref ||
			body["enable_safety_checker"] != false ||
			body["prompt_expansion_mode"] != "balanced" {
			t.Fatalf("unexpected body: %#v", body)
		}
		if _, wrapped := body["input"]; wrapped {
			t.Fatalf("fal body must not wrap input: %#v", body)
		}
	})

	t.Run("model mapping is applied before routing", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"request_id":"req-2"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{
			ModelIDMapping: map[string]string{"h3-max": "minimax/h3-max"},
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "fal",
			Model:       "h3-max",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create fal video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/minimax/h3-max/text-to-video" {
			t.Fatalf("path = %q", captured.Path)
		}
	})

	t.Run("generic endpoint coerces input from schema", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"request_id":"req-3"}`,
		})
		const endpoint = "fal-ai/kling-video/v2.1/standard/image-to-video"
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{
			LoadFalInputSchema: func(_ context.Context, requested string) (*app.FalJSONSchema, error) {
				if requested != endpoint {
					t.Fatalf("schema endpoint = %q", requested)
				}
				return &app.FalJSONSchema{
					Type: "object",
					Properties: map[string]app.FalJSONSchema{
						"duration":  {Type: "string", Enum: []any{"5", "10"}},
						"image_url": {Type: "string"},
						"prompt":    {Type: "string"},
					},
				}, nil
			},
		})
		ref := server.URL + "/first.png"
		result, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "fal",
			Model:    endpoint,
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("16:9"),
				Duration:    float64Ptr(10),
				ImageURL:    stringPtr(ref),
				Prompt:      "p",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create fal video: %v", err)
		}
		if result.InferenceID != endpoint+"/requests/req-3" {
			t.Fatalf("inference id = %q", result.InferenceID)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/"+endpoint {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["duration"] != "10" || body["image_url"] != ref || body["prompt"] != "p" {
			t.Fatalf("unexpected coerced body: %#v", body)
		}
		if _, exists := body["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio must be dropped: %#v", body)
		}
	})

	t.Run("generic endpoint without schema sends request as built", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"request_id":"req-5"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{
			LoadFalInputSchema: func(context.Context, string) (*app.FalJSONSchema, error) {
				return nil, errors.New("network down")
			},
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider: "fal",
			Model:    "someone/custom-video",
			Params: app.RuntimeVideoGenParams{
				Duration: float64Ptr(5),
				Prompt:   "p",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create fal video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, captured.Body)
		if body["duration"] != float64(5) || body["prompt"] != "p" {
			t.Fatalf("unexpected body: %#v", body)
		}
	})

	t.Run("generic endpoint loads and caches the fal catalog schema", func(t *testing.T) {
		const endpoint = "someone/custom-video"
		catalog := `{"models":[{"endpoint_id":"someone/custom-video","openapi":{"paths":{"/someone/custom-video":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"duration":{"type":"string","enum":["5","10"]},"prompt":{"type":"string"}}}}}}}}}}}]}`
		server, requests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: catalog},
			videoSequenceResponse{Body: `{"request_id":"req-6"}`},
			videoSequenceResponse{Body: `{"request_id":"req-7"}`},
		)
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{
			FalModelsAPIURL: server.URL + "/v1/models",
		})
		request := app.CreateVideoRequest{
			Provider: "fal",
			Model:    endpoint,
			Params: app.RuntimeVideoGenParams{
				AspectRatio: stringPtr("16:9"),
				Duration:    float64Ptr(10),
				Prompt:      "p",
			},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		}
		if _, err := runtime.CreateVideo(context.Background(), request); err != nil {
			t.Fatalf("create fal video with catalog schema: %v", err)
		}
		catalogCall := nextVideoCall(t, requests)
		if catalogCall.Method != http.MethodGet || catalogCall.Path != "/v1/models" {
			t.Fatalf("catalog call = %s %s", catalogCall.Method, catalogCall.Path)
		}
		if !strings.Contains(catalogCall.RawQuery, "endpoint_id=someone%2Fcustom-video") ||
			!strings.Contains(catalogCall.RawQuery, "expand=openapi-3.0") {
			t.Fatalf("catalog query = %q", catalogCall.RawQuery)
		}
		if catalogCall.Headers.Get("Authorization") != "Key "+testAPIKey {
			t.Fatalf("catalog authorization = %q", catalogCall.Headers.Get("Authorization"))
		}
		submitCall := nextVideoCall(t, requests)
		body := decodeVideoJSONMap(t, submitCall.Body)
		if body["duration"] != "10" || body["prompt"] != "p" {
			t.Fatalf("coerced body = %#v", body)
		}
		if _, exists := body["aspect_ratio"]; exists {
			t.Fatalf("aspect_ratio must be dropped by schema: %#v", body)
		}

		if _, err := runtime.CreateVideo(context.Background(), request); err != nil {
			t.Fatalf("second create with cached schema: %v", err)
		}
		secondCall := nextVideoCall(t, requests)
		if secondCall.Method != http.MethodPost || secondCall.Path != "/"+endpoint {
			t.Fatalf("second call = %s %s", secondCall.Method, secondCall.Path)
		}
	})

	t.Run("error details and invalid responses", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusUnprocessableEntity,
			Body:   `{"detail":[{"msg":"Image aspect ratio is out of range"}]}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "fal",
			Model:       "minimax/h3-max",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnprocessableEntity ||
			!strings.Contains(typed.Message, "Image aspect ratio is out of range") {
			t.Fatalf("unexpected error: %+v", typed)
		}

		serverMissing, _ := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "fal",
			Model:       "minimax/h3-max",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: serverMissing.URL},
		})
		requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)

		server401, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Status: http.StatusUnauthorized,
			Body:   `{"detail":"Unauthorized"}`,
		})
		_, err = runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "fal",
			Model:       "minimax/h3-max",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server401.URL},
		})
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
	})

	t.Run("poll pending success and failed result", func(t *testing.T) {
		inferenceID := "minimax/h3-max/requests/req-1"
		pendingServer, pendingRequests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"IN_PROGRESS"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		pending, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "fal",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: pendingServer.URL},
		})
		if err != nil {
			t.Fatalf("poll pending: %v", err)
		}
		if pending.Status != app.VideoPollStatusPending {
			t.Fatalf("status = %q", pending.Status)
		}
		pendingCall := nextVideoCall(t, pendingRequests)
		if pendingCall.Path != "/minimax/h3-max/requests/req-1/status" ||
			pendingCall.RawQuery != "logs=0" {
			t.Fatalf("status call = %s?%s", pendingCall.Path, pendingCall.RawQuery)
		}
		if got := pendingCall.Headers.Get("Content-Type"); got != "application/json" {
			t.Fatalf("status content type = %q", got)
		}

		successServer, successRequests := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"COMPLETED"}`},
			videoSequenceResponse{Body: `{"video":{"url":"https://v.fal.media/out.mp4"}}`},
		)
		success, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "fal",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: successServer.URL},
		})
		if err != nil {
			t.Fatalf("poll success: %v", err)
		}
		if success.Status != app.VideoPollStatusSuccess ||
			success.VideoURL != "https://v.fal.media/out.mp4" {
			t.Fatalf("unexpected success: %+v", success)
		}
		nextVideoCall(t, successRequests)
		resultCall := nextVideoCall(t, successRequests)
		if resultCall.Path != "/minimax/h3-max/requests/req-1" {
			t.Fatalf("result path = %q", resultCall.Path)
		}

		videosServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"COMPLETED"}`},
			videoSequenceResponse{Body: `{"videos":[{"url":"https://v/1.mp4"}]}`},
		)
		videos, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "fal",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: videosServer.URL},
		})
		if err != nil || videos.VideoURL != "https://v/1.mp4" {
			t.Fatalf("videos result = %+v err=%v", videos, err)
		}

		emptyServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"COMPLETED"}`},
			videoSequenceResponse{Body: `{}`},
		)
		empty, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "fal",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: emptyServer.URL},
		})
		if err != nil || empty.Status != app.VideoPollStatusFailed {
			t.Fatalf("empty result = %+v err=%v", empty, err)
		}

		errorServer, _ := newVideoSequenceServer(t,
			videoSequenceResponse{Body: `{"status":"COMPLETED"}`},
			videoSequenceResponse{
				Status: http.StatusUnprocessableEntity,
				Body:   `{"detail":[{"msg":"Image aspect ratio is out of range"}]}`,
			},
		)
		failed, err := runtime.PollVideoStatus(context.Background(), app.PollVideoStatusRequest{
			Provider:    "fal",
			InferenceID: inferenceID,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: errorServer.URL},
		})
		if err != nil || failed.Status != app.VideoPollStatusFailed ||
			failed.Error != "Image aspect ratio is out of range" {
			t.Fatalf("failed result = %+v err=%v", failed, err)
		}
	})

	t.Run("query status returns raw status", func(t *testing.T) {
		server, _ := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"status":"IN_PROGRESS"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		status, err := runtime.QueryVideoStatus(context.Background(), app.QueryVideoStatusRequest{
			Provider:    "fal",
			InferenceID: "minimax/h3-max/requests/req-1",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("query fal status: %v", err)
		}
		if status.Status != "IN_PROGRESS" || status.ID != "req-1" {
			t.Fatalf("unexpected status: %+v", status)
		}
		if len(status.Raw) == 0 {
			t.Fatal("raw payload must be preserved")
		}
	})
}
