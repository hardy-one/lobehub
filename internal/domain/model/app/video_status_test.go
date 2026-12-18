package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestVideoQueryStatusHeadersAndRawMapping(t *testing.T) {
	responseBody := `{
		"id":"task-1",
		"object":"video",
		"model":"sora-2",
		"status":"in_progress",
		"progress":42.5,
		"created":100,
		"created_at":101,
		"completed_at":102,
		"expires_at":200,
		"duration":8,
		"seconds":"8",
		"size":"1280x720",
		"prompt":"a prompt",
		"width":1280,
		"height":720,
		"url":"https://cdn.example/video.mp4"
	}`

	t.Run("headers, path, raw fields, and absent usage", func(t *testing.T) {
		server, count, requests := newVideoStatusServer(t, http.StatusOK, responseBody)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		req := baseVideoStatusRequest("openai", "sora-2", server.URL+"/v1", "task-1")
		req.ExtraHeaders = map[string]string{"X-Caller": "caller-value"}

		result, err := runtime.QueryVideoStatus(context.Background(), req)
		if err != nil {
			t.Fatalf("query video status: %v", err)
		}
		if count.Load() != 1 {
			t.Fatalf("requests = %d, want 1", count.Load())
		}
		captured := nextVideoRequest(t, requests)
		if captured.Method != http.MethodGet || captured.Path != "/v1/videos/task-1" {
			t.Fatalf("request = %s %s", captured.Method, captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
		if got := captured.Headers.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content type = %q", got)
		}
		if got := captured.Headers.Get("X-Provider"); got != "provider-header" {
			t.Fatalf("provider header = %q", got)
		}
		if got := captured.Headers.Get("X-Caller"); got != "caller-value" {
			t.Fatalf("caller header = %q", got)
		}

		if result.ID != "task-1" || result.Object != "video" || result.Model != "sora-2" ||
			result.Status != "in_progress" || result.Progress == nil || *result.Progress != 42.5 ||
			result.Created == nil || *result.Created != 100 ||
			result.CreatedAt == nil || *result.CreatedAt != 101 ||
			result.CompletedAt == nil || *result.CompletedAt != 102 ||
			result.ExpiresAt == nil || *result.ExpiresAt != 200 ||
			result.Duration == nil || *result.Duration != 8 ||
			result.Seconds == nil || *result.Seconds != "8" ||
			result.Size != "1280x720" || result.Prompt != "a prompt" ||
			result.Width == nil || *result.Width != 1280 ||
			result.Height == nil || *result.Height != 720 ||
			result.URL != "https://cdn.example/video.mp4" {
			t.Fatalf("unexpected parsed status: %+v", result)
		}
		if len(result.Raw) == 0 {
			t.Fatal("raw JSON was not preserved")
		}
		if result.Usage != nil {
			t.Fatalf("usage = %+v, want nil when absent", result.Usage)
		}
	})

	t.Run("model is optional for provider assembly", func(t *testing.T) {
		server, _, requests := newVideoStatusServer(t, http.StatusOK, `{"status":"queued"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		req := baseVideoStatusRequest("openai", "", server.URL+"/v1", "task-no-model")
		if _, err := runtime.QueryVideoStatus(context.Background(), req); err != nil {
			t.Fatalf("query video status: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		if captured.Path != "/v1/videos/task-no-model" {
			t.Fatalf("path = %q", captured.Path)
		}
		if got := captured.Headers.Get("Authorization"); got != "Bearer "+testAPIKey {
			t.Fatalf("authorization = %q", got)
		}
	})

	t.Run("model override base URL and headers apply to status queries", func(t *testing.T) {
		server, _, requests := newVideoStatusServer(t, http.StatusOK, `{"status":"queued"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newCustomVideoRegistry(t, server.URL+"/override/v1"),
		})
		req := baseVideoStatusRequest(
			"custom",
			"video-logical",
			"https://unused.example/v1",
			"task-override",
		)
		if _, err := runtime.QueryVideoStatus(context.Background(), req); err != nil {
			t.Fatalf("query video status: %v", err)
		}
		captured := nextVideoRequest(t, requests)
		if captured.Path != "/override/v1/videos/task-override" {
			t.Fatalf("path = %q", captured.Path)
		}
		if got := captured.Headers.Get("X-Model"); got != "model-header" {
			t.Fatalf("model header = %q", got)
		}
	})
}

func TestVideoPollStatusMatrix(t *testing.T) {
	type usageExpectation struct {
		completion  int64
		total       int64
		inputVideo  *int64
		outputVideo *int64
	}
	cases := []struct {
		name          string
		inferenceID   string
		response      string
		wantStatus    app.VideoPollStatus
		wantVideoURL  string
		wantError     string
		wantErrorCode string
		wantUsage     *usageExpectation
		wantNoSecret  bool
	}{
		{
			name:        "queued pending",
			inferenceID: "queued",
			response:    `{"status":"queued"}`,
			wantStatus:  app.VideoPollStatusPending,
		},
		{
			name:        "in_progress pending",
			inferenceID: "in-progress",
			response:    `{"status":"in_progress","progress":50}`,
			wantStatus:  app.VideoPollStatusPending,
		},
		{
			name:        "completed with url and usage",
			inferenceID: "completed-url",
			response: `{
				"status":"completed",
				"url":"https://cdn.example/video.mp4",
				"usage":{
					"completion_tokens":12,
					"total_tokens":30,
					"model_usage":{
						"input_video_tokens":2,
						"output_video_tokens":5,
						"total_tokens":30
					}
				}
			}`,
			wantStatus:   app.VideoPollStatusSuccess,
			wantVideoURL: "https://cdn.example/video.mp4",
			wantUsage: &usageExpectation{
				completion:  12,
				total:       30,
				inputVideo:  int64PtrValue(2),
				outputVideo: int64PtrValue(5),
			},
		},
		{
			name:        "completed without url constructs content endpoint",
			inferenceID: "completed-no-url",
			response: `{
				"status":"completed",
				"usage":{
					"completionTokens":7,
					"totalTokens":7,
					"modelUsage":{"outputVideoTokens":7}
				}
			}`,
			wantStatus:   app.VideoPollStatusSuccess,
			wantVideoURL: "content-endpoint",
			wantUsage: &usageExpectation{
				completion:  7,
				total:       7,
				outputVideo: int64PtrValue(7),
			},
		},
		{
			name:          "failed with message and code",
			inferenceID:   "failed",
			response:      `{"status":"failed","error":{"message":"Content policy violation","code":"content_filter"}}`,
			wantStatus:    app.VideoPollStatusFailed,
			wantError:     "Content policy violation",
			wantErrorCode: "content_filter",
		},
		{
			name:        "failed without error object uses baseline default",
			inferenceID: "failed-default",
			response:    `{"status":"failed"}`,
			wantStatus:  app.VideoPollStatusFailed,
			wantError:   "Video generation failed",
		},
		{
			name:        "unknown status remains pending",
			inferenceID: "unknown",
			response:    `{"status":"awaiting_capacity"}`,
			wantStatus:  app.VideoPollStatusPending,
		},
		{
			name:         "case-insensitive completed variant",
			inferenceID:  "case-completed",
			response:     `{"status":"COMPLETED","url":"https://cdn.example/case.mp4"}`,
			wantStatus:   app.VideoPollStatusSuccess,
			wantVideoURL: "https://cdn.example/case.mp4",
		},
		{
			name:         "succeeded variant and video_url alias",
			inferenceID:  "succeeded",
			response:     `{"status":"succeeded","video_url":"https://cdn.example/alt.mp4"}`,
			wantStatus:   app.VideoPollStatusSuccess,
			wantVideoURL: "https://cdn.example/alt.mp4",
		},
		{
			name:         "error status variant redacts credential in string error",
			inferenceID:  "error-variant",
			response:     fmt.Sprintf(`{"status":"ERROR","error":"provider rejected %s"}`, testAPIKey),
			wantStatus:   app.VideoPollStatusFailed,
			wantError:    "provider rejected [REDACTED]",
			wantNoSecret: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, count, _ := newVideoStatusServer(t, http.StatusOK, tc.response)
			runtime := newVideoRuntime(t, app.VideoOptions{
				Registry: newVideoRegistryAt(t, server.URL),
			})
			result, err := runtime.PollVideoStatus(
				context.Background(),
				baseVideoStatusRequest(
					"custom",
					"video-model",
					server.URL+"/v1",
					tc.inferenceID,
				),
			)
			if err != nil {
				t.Fatalf("poll video status: %v", err)
			}
			if count.Load() != 1 {
				t.Fatalf("requests = %d, want exactly one", count.Load())
			}
			if result.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q", result.Status, tc.wantStatus)
			}
			if tc.wantVideoURL == "content-endpoint" {
				want := server.URL + "/v1/videos/" + tc.inferenceID + "/content"
				if result.VideoURL != want {
					t.Fatalf("video URL = %q, want %q", result.VideoURL, want)
				}
			} else if result.VideoURL != tc.wantVideoURL {
				t.Fatalf("video URL = %q, want %q", result.VideoURL, tc.wantVideoURL)
			}
			if result.Error != tc.wantError || result.ErrorCode != tc.wantErrorCode {
				t.Fatalf(
					"error = %q/%q, want %q/%q",
					result.Error,
					result.ErrorCode,
					tc.wantError,
					tc.wantErrorCode,
				)
			}
			if tc.wantStatus == app.VideoPollStatusSuccess {
				if got := result.Headers["Authorization"]; got != "Bearer "+testAPIKey {
					t.Fatalf("download authorization = %q", got)
				}
			}
			if tc.wantUsage == nil && result.Usage != nil {
				t.Fatalf("usage = %+v, want nil", result.Usage)
			}
			if tc.wantUsage != nil {
				if result.Usage == nil {
					t.Fatal("usage is nil")
				}
				if result.Usage.CompletionTokens != tc.wantUsage.completion ||
					result.Usage.TotalTokens != tc.wantUsage.total {
					t.Fatalf("usage = %+v", result.Usage)
				}
				if tc.wantUsage.inputVideo != nil &&
					(result.Usage.ModelUsage == nil ||
						result.Usage.ModelUsage.InputVideoTokens == nil ||
						*result.Usage.ModelUsage.InputVideoTokens != *tc.wantUsage.inputVideo) {
					t.Fatalf("input video tokens = %+v", result.Usage.ModelUsage)
				}
				if tc.wantUsage.outputVideo != nil &&
					(result.Usage.ModelUsage == nil ||
						result.Usage.ModelUsage.OutputVideoTokens == nil ||
						*result.Usage.ModelUsage.OutputVideoTokens != *tc.wantUsage.outputVideo) {
					t.Fatalf("output video tokens = %+v", result.Usage.ModelUsage)
				}
			}
			if tc.wantNoSecret {
				assertNoSecret(t, "poll error", result.Error)
				assertNoSecret(t, "poll error code", result.ErrorCode)
			}
		})
	}
}

func TestVideoUsageMappingAndMalformedPayloads(t *testing.T) {
	t.Run("openai responses token details map into model usage", func(t *testing.T) {
		server, _, _ := newVideoStatusServer(
			t,
			http.StatusOK,
			`{
				"status":"completed",
				"url":"https://cdn.example/video.mp4",
				"usage":{
					"input_tokens":100,
					"output_tokens":50,
					"total_tokens":150,
					"input_tokens_details":{"text_tokens":80,"video_tokens":20},
					"output_tokens_details":{"video_tokens":30,"reasoning_tokens":5}
				}
			}`,
		)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		result, err := runtime.PollVideoStatus(
			context.Background(),
			baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "usage-details"),
		)
		if err != nil {
			t.Fatalf("poll video status: %v", err)
		}
		if result.Usage == nil ||
			result.Usage.CompletionTokens != 50 ||
			result.Usage.TotalTokens != 150 ||
			result.Usage.ModelUsage == nil {
			t.Fatalf("usage = %+v", result.Usage)
		}
		modelUsage := result.Usage.ModelUsage
		if modelUsage.InputTextTokens == nil || *modelUsage.InputTextTokens != 80 ||
			modelUsage.InputVideoTokens == nil || *modelUsage.InputVideoTokens != 20 ||
			modelUsage.OutputVideoTokens == nil || *modelUsage.OutputVideoTokens != 30 ||
			modelUsage.OutputReasoningTokens == nil || *modelUsage.OutputReasoningTokens != 5 ||
			modelUsage.TotalInputTokens == nil || *modelUsage.TotalInputTokens != 100 ||
			modelUsage.TotalOutputTokens == nil || *modelUsage.TotalOutputTokens != 50 {
			t.Fatalf("model usage = %+v", modelUsage)
		}
	})

	t.Run("empty usage remains absent and query exposes mapped usage", func(t *testing.T) {
		server, _, _ := newVideoStatusServer(t, http.StatusOK, `{"status":"completed","usage":{}}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		pollResult, err := runtime.PollVideoStatus(
			context.Background(),
			baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "empty-usage"),
		)
		if err != nil {
			t.Fatalf("poll video status: %v", err)
		}
		if pollResult.Usage != nil {
			t.Fatalf("empty usage = %+v, want nil", pollResult.Usage)
		}
		queryResult, err := runtime.QueryVideoStatus(
			context.Background(),
			baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "empty-usage"),
		)
		if err != nil {
			t.Fatalf("query video status: %v", err)
		}
		if queryResult.Usage != nil {
			t.Fatalf("query empty usage = %+v, want nil", queryResult.Usage)
		}
	})

	t.Run("malformed usage and malformed error fields are typed", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			contains string
		}{
			{
				name:     "usage not object",
				body:     `{"status":"completed","usage":"bad"}`,
				contains: "malformed usage",
			},
			{
				name:     "model usage not object",
				body:     `{"status":"completed","usage":{"completion_tokens":1,"model_usage":"bad"}}`,
				contains: "malformed usage",
			},
			{
				name:     "error not object or string",
				body:     `{"status":"failed","error":[]}`,
				contains: "malformed error",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _, _ := newVideoStatusServer(t, http.StatusOK, tc.body)
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry: newVideoRegistryAt(t, server.URL),
				})
				_, err := runtime.PollVideoStatus(
					context.Background(),
					baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "bad"),
				)
				typed := requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})
}

func TestVideoStatusErrorsAndSecurity(t *testing.T) {
	t.Run("missing status and malformed JSON are typed", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			contains string
		}{
			{name: "missing status", body: `{"id":"task"}`, contains: "missing status"},
			{name: "malformed JSON", body: `{"status":`, contains: "malformed JSON"},
			{name: "non-object JSON", body: `[]`, contains: "malformed JSON"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _, _ := newVideoStatusServer(t, http.StatusOK, tc.body)
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry: newVideoRegistryAt(t, server.URL),
				})
				_, err := runtime.QueryVideoStatus(
					context.Background(),
					baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "task"),
				)
				typed := requireErrorKind(t, err, app.ErrorKindVideoResponseInvalid)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("non-2xx and upstream redaction", func(t *testing.T) {
		t.Run("not found preserves status and message", func(t *testing.T) {
			server, _, _ := newVideoStatusServer(
				t,
				http.StatusNotFound,
				`{"error":{"message":"Task not found","code":"task_not_found"}}`,
			)
			runtime := newVideoRuntime(t, app.VideoOptions{
				Registry: newVideoRegistryAt(t, server.URL),
			})
			_, err := runtime.PollVideoStatus(
				context.Background(),
				baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "missing"),
			)
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			if typed.StatusCode != http.StatusNotFound ||
				typed.Code != "task_not_found" ||
				typed.Message != "Task not found" {
				t.Fatalf("unexpected error: %+v", typed)
			}
		})

		t.Run("401 echoes key in all fields and request id", func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("x-request-id", testAPIKey)
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(fmt.Sprintf(
					`{"error":{"message":"bad %s","type":"auth_%s","code":"code_%s"}}`,
					testAPIKey,
					testAPIKey,
					testAPIKey,
				)))
			}))
			t.Cleanup(server.Close)
			runtime := newVideoRuntime(t, app.VideoOptions{
				Registry: newVideoRegistryAt(t, server.URL),
			})
			_, err := runtime.QueryVideoStatus(
				context.Background(),
				baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "task"),
			)
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			for label, value := range map[string]string{
				"error text":    typed.Error(),
				"message":       typed.Message,
				"code":          typed.Code,
				"upstream type": typed.UpstreamType,
				"request id":    typed.RequestID,
				"response body": string(typed.Body),
			} {
				assertNoSecret(t, label, value)
			}
		})
	})

	t.Run("provider validation for status requests", func(t *testing.T) {
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, "https://unused.example.test"),
		})
		cases := []struct {
			name     string
			mutate   func(*app.QueryVideoStatusRequest)
			kind     app.ErrorKind
			contains string
		}{
			{
				name:     "missing provider",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.Provider = "" },
				kind:     app.ErrorKindInvalidInput,
				contains: "provider is required",
			},
			{
				name:     "missing inference id",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.InferenceID = " " },
				kind:     app.ErrorKindInvalidInput,
				contains: "inferenceId is required",
			},
			{
				name:     "unknown provider",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.Provider = "missing" },
				kind:     app.ErrorKindUnknownProvider,
				contains: "unknown provider",
			},
			{
				name:     "capability unsupported",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.Provider = "novideo" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "does not support video generation",
			},
			{
				name:     "adapter unsupported",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.Provider = "adapter" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "requires dedicated adapter",
			},
			{
				name:     "non-openai unsupported",
				mutate:   func(req *app.QueryVideoStatusRequest) { req.Provider = "gem" },
				kind:     app.ErrorKindVideoUnsupported,
				contains: "not OpenAI-compatible",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := baseVideoStatusRequest(
					"openai",
					"video-model",
					"https://unused.example.test/v1",
					"task",
				)
				tc.mutate(&req)
				_, err := runtime.QueryVideoStatus(context.Background(), req)
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("base URL SSRF is blocked before any request", func(t *testing.T) {
		server, count, requests := newVideoStatusServer(t, http.StatusOK, `{"status":"queued"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry:   newVideoRegistryAt(t, server.URL),
			SSRFClient: mustDefaultSSRFClient(t),
		})
		_, err := runtime.QueryVideoStatus(
			context.Background(),
			baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "task"),
		)
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if !errors.Is(err, ssrf.ErrBlocked) {
			t.Fatalf("expected errors.Is ssrf.ErrBlocked: %v", err)
		}
		if strings.Contains(typed.Error(), "127.0.0.1") ||
			strings.Contains(typed.Error(), server.URL) {
			t.Fatalf("error leaked internal URL: %q", typed.Error())
		}
		assertNoSecret(t, "ssrf error", typed.Error())
		if count.Load() != 0 {
			t.Fatalf("requests = %d, want 0", count.Load())
		}
		assertNoVideoRequest(t, requests)
	})

	t.Run("response body cap and close for queries", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			maxBytes int64
			wantKind app.ErrorKind
			wantErr  bool
		}{
			{
				name:     "oversized",
				body:     `{"status":"queued","padding":"0123456789"}`,
				maxBytes: 8,
				wantKind: app.ErrorKindVideoResponseInvalid,
				wantErr:  true,
			},
			{
				name:     "success",
				body:     `{"status":"queued"}`,
				maxBytes: app.DefaultVideoResponseBytes,
				wantErr:  false,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				body := &closeTrackingBody{reader: strings.NewReader(tc.body)}
				client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
					return newResponseWithBody(http.StatusOK, "application/json", body), nil
				})
				runtime := newVideoRuntime(t, app.VideoOptions{
					Registry:   newVideoRegistryAt(t, "http://127.0.0.1:1"),
					HTTPClient: client,
					Limits:     app.VideoLimits{MaxResponseBytes: tc.maxBytes},
				})
				_, err := runtime.QueryVideoStatus(
					context.Background(),
					baseVideoStatusRequest("custom", "video-model", "http://127.0.0.1:1/v1", "task"),
				)
				if tc.wantErr {
					requireErrorKind(t, err, tc.wantKind)
				} else if err != nil {
					t.Fatalf("query video status: %v", err)
				}
				if !body.closed.Load() {
					t.Fatal("response body was not closed")
				}
			})
		}
	})

	t.Run("pre-canceled and in-flight cancellation", func(t *testing.T) {
		server, count, requests := newVideoStatusServer(t, http.StatusOK, `{"status":"queued"}`)
		runtime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, server.URL),
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := runtime.QueryVideoStatus(
			ctx,
			baseVideoStatusRequest("custom", "video-model", server.URL+"/v1", "pre-canceled"),
		)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", err)
		}
		if count.Load() != 0 {
			t.Fatalf("requests = %d, want 0", count.Load())
		}
		assertNoVideoRequest(t, requests)

		waiting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		t.Cleanup(waiting.Close)
		waitingRuntime := newVideoRuntime(t, app.VideoOptions{
			Registry: newVideoRegistryAt(t, waiting.URL),
		})
		timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer timeoutCancel()
		_, err = waitingRuntime.PollVideoStatus(
			timeoutCtx,
			baseVideoStatusRequest("custom", "video-model", waiting.URL+"/v1", "timeout"),
		)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded: %v", err)
		}
	})
}

func TestVideoRuntimeSpansAndHeaderAuthDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"span-task"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"completed","url":"https://cdn.example/video.mp4"}`))
		}
	}))
	t.Cleanup(server.Close)
	exporter, tracer := newSpanRecorder(t)
	runtime := newVideoRuntime(t, app.VideoOptions{
		Registry: newVideoRegistryAt(t, server.URL),
		Tracer:   tracer,
	})

	if _, err := runtime.CreateVideo(
		context.Background(),
		baseVideoCreateRequest("openai", "video-model", server.URL+"/v1"),
	); err != nil {
		t.Fatalf("create video: %v", err)
	}
	if _, err := runtime.QueryVideoStatus(
		context.Background(),
		baseVideoStatusRequest("openai", "video-model", server.URL+"/v1", "span-task"),
	); err != nil {
		t.Fatalf("query video status: %v", err)
	}
	if _, err := runtime.PollVideoStatus(
		context.Background(),
		baseVideoStatusRequest("openai", "video-model", server.URL+"/v1", "span-task"),
	); err != nil {
		t.Fatalf("poll video status: %v", err)
	}

	names := make(map[string]bool)
	for _, span := range exporter.snapshot() {
		names[span.Name()] = true
		assertSpanHasNoSecret(t, span)
	}
	for _, name := range []string{"model.video.create", "model.video.query", "model.video.poll"} {
		if !names[name] {
			t.Fatalf("missing span %q in %#v", name, names)
		}
	}

	headerServer, _, requests := newVideoStatusServer(
		t,
		http.StatusOK,
		`{"status":"completed","url":"https://cdn.example/video.mp4"}`,
	)
	headerRuntime := newVideoRuntime(t, app.VideoOptions{
		Registry: newVideoRegistryAt(t, headerServer.URL),
	})
	result, err := headerRuntime.PollVideoStatus(
		context.Background(),
		baseVideoStatusRequest("header", "video-model", headerServer.URL+"/v1", "header-task"),
	)
	if err != nil {
		t.Fatalf("poll header status: %v", err)
	}
	if got := result.Headers["x-api-key"]; got != "Key "+testAPIKey {
		t.Fatalf("download auth header = %q", got)
	}
	captured := nextVideoRequest(t, requests)
	if got := captured.Headers.Get("x-api-key"); got != "Key "+testAPIKey {
		t.Fatalf("query auth header = %q", got)
	}
}

func newVideoStatusServer(
	t *testing.T,
	status int,
	responseBody string,
) (*httptest.Server, *atomic.Int64, <-chan capturedVideoRequest) {
	t.Helper()
	var count atomic.Int64
	requests := make(chan capturedVideoRequest, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		body, _ := io.ReadAll(r.Body)
		requests <- capturedVideoRequest{
			Method:  r.Method,
			Path:    r.URL.Path,
			Headers: r.Header.Clone(),
			Body:    body,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(server.Close)
	return server, &count, requests
}
