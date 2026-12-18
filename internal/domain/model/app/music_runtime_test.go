package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func newMusicRuntime(t *testing.T, options app.MusicOptions) *app.MusicRuntime {
	t.Helper()
	if options.SSRFClient == nil {
		options.SSRFClient = allowLoopbackSSRF(t)
	}
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	runtime, err := app.NewMusicRuntime(options)
	if err != nil {
		t.Fatalf("new music runtime: %v", err)
	}
	return runtime
}

func musicJSONResponse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func baseMusicRequest(modelID string) app.CreateMusicRequest {
	return app.CreateMusicRequest{
		Model:       modelID,
		Params:      app.MusicGenerationParams{Prompt: "pop"},
		Credentials: model.Credential{APIKey: testAPIKey},
	}
}

func basePollRequest(inferenceID string) app.QueryMusicStatusRequest {
	return app.QueryMusicStatusRequest{
		InferenceID: inferenceID,
		Credentials: model.Credential{APIKey: testAPIKey},
	}
}

func TestMusicCreateSubmitPending(t *testing.T) {
	type capturedRequest struct {
		path   string
		method string
		body   map[string]any
		header http.Header
	}
	var captured []capturedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(payload, &decoded)
		captured = append(captured, capturedRequest{
			path:   r.URL.Path,
			method: r.Method,
			body:   decoded,
			header: r.Header.Clone(),
		})
		musicJSONResponse(w, http.StatusOK, `{"request_id":"req-1","status":"IN_QUEUE"}`)
	}))
	defer server.Close()

	runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
	req := baseMusicRequest("fal-ai/ace-step-1.5")
	req.Params = app.MusicGenerationParams{
		Duration: 30,
		Lyrics:   "[verse]\nhi",
		Prompt:   "pop",
	}
	req.Options = app.CreateMusicOptions{CallbackURL: "https://example.test/webhook"}
	route := &app.MusicPollingRoute{ChannelID: "ch-1", Model: "fal-ai/ace-step-1.5", RouterID: "router-1"}
	req.Route = route

	result, err := runtime.CreateMusic(context.Background(), req)
	if err != nil {
		t.Fatalf("create music: %v", err)
	}
	if result.Status != app.MusicStatusPending || result.InferenceID != "fal-ai/ace-step-1.5/requests/req-1" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Route == nil || result.Route.ChannelID != "ch-1" || result.Route.RouterID != "router-1" {
		t.Fatalf("route not echoed: %+v", result.Route)
	}
	if len(captured) != 1 {
		t.Fatalf("requests = %d, want 1", len(captured))
	}
	first := captured[0]
	if first.method != http.MethodPost || first.path != "/fal-ai/ace-step-1.5" {
		t.Fatalf("unexpected request %s %s", first.method, first.path)
	}
	if first.header.Get("Authorization") != "Key "+testAPIKey {
		t.Fatalf("authorization = %q", first.header.Get("Authorization"))
	}
	if first.header.Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", first.header.Get("Content-Type"))
	}
	wantBody := map[string]any{
		"duration":    30.0,
		"lyrics":      "[verse]\nhi",
		"num_outputs": 1.0,
		"prompt":      "pop",
	}
	if !reflect.DeepEqual(first.body, wantBody) {
		t.Fatalf("body = %#v, want %#v", first.body, wantBody)
	}
	if _, exists := first.body["fal_webhook"]; exists {
		t.Fatalf("baseline fal music does not send fal_webhook: %#v", first.body)
	}
}

func TestMusicCreateBuiltinEndpointMatrix(t *testing.T) {
	cases := []struct {
		name     string
		model    string
		params   app.MusicGenerationParams
		wantBody map[string]any
	}{
		{
			name:  "legacy minimax",
			model: "fal-ai/minimax-music",
			params: app.MusicGenerationParams{
				Lyrics:            "la la",
				Prompt:            "ignored",
				ReferenceAudioURL: "https://cdn/ref.mp3",
			},
			wantBody: map[string]any{
				"prompt":              "la la",
				"reference_audio_url": "https://cdn/ref.mp3",
			},
		},
		{
			name:  "minimax v2.6",
			model: "fal-ai/minimax-music/v2.6",
			params: app.MusicGenerationParams{
				Bitrate:    128000,
				Format:     "mp3",
				Lyrics:     "[verse]\nhi",
				Prompt:     "night drive",
				SampleRate: 44100,
				Style:      "city pop",
			},
			wantBody: map[string]any{
				"audio_setting": map[string]any{
					"bitrate":     128000.0,
					"format":      "mp3",
					"sample_rate": 44100.0,
				},
				"lyrics": "[verse]\nhi",
				"prompt": "night drive, city pop",
			},
		},
		{
			name:  "minimax music 3",
			model: "minimax/music-3",
			params: app.MusicGenerationParams{
				Duration: 30,
				Lyrics:   "la la",
				Prompt:   "pop",
			},
			wantBody: map[string]any{
				"duration": 30.0,
				"lyrics":   "la la",
				"prompt":   "pop",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]any
			var gotPath string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				payload, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(payload, &gotBody)
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-x"}`)
			}))
			defer server.Close()

			runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
			req := baseMusicRequest(tc.model)
			req.Params = tc.params
			result, err := runtime.CreateMusic(context.Background(), req)
			if err != nil {
				t.Fatalf("create music: %v", err)
			}
			if result.Status != app.MusicStatusPending {
				t.Fatalf("status = %q", result.Status)
			}
			if gotPath != "/"+tc.model {
				t.Fatalf("path = %q, want /%s", gotPath, tc.model)
			}
			if !reflect.DeepEqual(gotBody, tc.wantBody) {
				t.Fatalf("body = %#v, want %#v", gotBody, tc.wantBody)
			}
		})
	}
}

func TestMusicGenericEndpointSchemaCoercion(t *testing.T) {
	t.Run("injected schema loader coerces input and drops unknown fields", func(t *testing.T) {
		var gotPath string
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			payload, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(payload, &gotBody)
			musicJSONResponse(w, http.StatusOK, `{"request_id":"req-g"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: server.URL,
			LoadInputSchema: func(_ context.Context, endpoint string) (*app.FalJSONSchema, error) {
				if endpoint != "acme/music-v2" {
					t.Fatalf("endpoint = %q", endpoint)
				}
				return &app.FalJSONSchema{
					Type: "object",
					Properties: map[string]app.FalJSONSchema{
						"prompt": {Type: "string"},
						"duration": {
							AnyOf: []app.FalJSONSchema{{
								Type: "string",
								Enum: []any{"5", "8s", "30"},
							}},
						},
					},
				}, nil
			},
		})
		req := baseMusicRequest("acme/music-v2")
		req.Params = app.MusicGenerationParams{
			Duration:          8,
			Instrumental:      true,
			Prompt:            "ambient",
			ReferenceAudioURL: "https://cdn/ref.wav",
		}
		if _, err := runtime.CreateMusic(context.Background(), req); err != nil {
			t.Fatalf("create music: %v", err)
		}
		if gotPath != "/acme/music-v2" {
			t.Fatalf("path = %q", gotPath)
		}
		want := map[string]any{"prompt": "ambient", "duration": "8s"}
		if !reflect.DeepEqual(gotBody, want) {
			t.Fatalf("coerced body = %#v, want %#v", gotBody, want)
		}
	})

	t.Run("default catalog loader fetches schema and falls back on failure", func(t *testing.T) {
		var submitBody map[string]any
		var catalogQueries []string
		var catalogAuth string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				catalogQueries = append(catalogQueries, r.URL.RawQuery)
				catalogAuth = r.Header.Get("Authorization")
				musicJSONResponse(w, http.StatusOK, `{"models":[{
					"endpoint_id":"acme/music-v2",
					"openapi":{
						"components":{"schemas":{"Duration":{"type":"string","enum":["5","8s","30"]}}},
						"paths":{"/acme/music-v2":{"post":{"requestBody":{"content":{"application/json":{"schema":{
							"type":"object","properties":{
								"prompt":{"type":"string"},
								"duration":{"$ref":"#/components/schemas/Duration"}
							}
						}}}}}}}
					}
				}]}`)
			case "/acme/music-v2":
				payload, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(payload, &submitBody)
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-catalog"}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: server.URL,
			ModelsAPIURL: server.URL + "/v1/models",
		})
		req := baseMusicRequest("acme/music-v2")
		req.Params = app.MusicGenerationParams{Duration: 8, Prompt: "ambient"}
		if _, err := runtime.CreateMusic(context.Background(), req); err != nil {
			t.Fatalf("create music: %v", err)
		}
		if len(catalogQueries) != 1 {
			t.Fatalf("catalog queries = %#v", catalogQueries)
		}
		if !strings.Contains(catalogQueries[0], "endpoint_id=acme%2Fmusic-v2") ||
			!strings.Contains(catalogQueries[0], "expand=openapi-3.0") {
			t.Fatalf("unexpected catalog query: %q", catalogQueries[0])
		}
		if catalogAuth != "Key "+testAPIKey {
			t.Fatalf("catalog auth = %q", catalogAuth)
		}
		want := map[string]any{"prompt": "ambient", "duration": "8s"}
		if !reflect.DeepEqual(submitBody, want) {
			t.Fatalf("submit body = %#v, want %#v", submitBody, want)
		}

		// A second call uses the cached schema (no extra catalog request).
		if _, err := runtime.CreateMusic(context.Background(), req); err != nil {
			t.Fatalf("second create music: %v", err)
		}
		if len(catalogQueries) != 1 {
			t.Fatalf("schema was not cached: %d catalog calls", len(catalogQueries))
		}
	})

	t.Run("catalog failure falls back to uncoerced input", func(t *testing.T) {
		var submitBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/models" {
				http.Error(w, "catalog unavailable", http.StatusInternalServerError)
				return
			}
			payload, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(payload, &submitBody)
			musicJSONResponse(w, http.StatusOK, `{"request_id":"req-fallback"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: server.URL,
			ModelsAPIURL: server.URL + "/v1/models",
		})
		req := baseMusicRequest("acme/music-v2")
		req.Params = app.MusicGenerationParams{Duration: 8, Prompt: "ambient"}
		if _, err := runtime.CreateMusic(context.Background(), req); err != nil {
			t.Fatalf("create music: %v", err)
		}
		want := map[string]any{"prompt": "ambient", "duration": 8.0}
		if !reflect.DeepEqual(submitBody, want) {
			t.Fatalf("submit body = %#v, want %#v", submitBody, want)
		}
	})
}

func TestMusicSubmitErrorMatrix(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantType providers.ErrorType
		wantMsg  string
	}{
		{
			name:     "401 invalid key",
			status:   http.StatusUnauthorized,
			body:     `{"detail":"invalid key credentials"}`,
			wantType: providers.ErrorInvalidAPIKey,
			wantMsg:  "invalid key credentials",
		},
		{
			name:     "403 exhausted balance",
			status:   http.StatusForbidden,
			body:     `{"detail":"User is locked. Reason: Exhausted balance."}`,
			wantType: providers.ErrorInsufficientQuota,
			wantMsg:  "User is locked. Reason: Exhausted balance.",
		},
		{
			name:     "403 permission denied",
			status:   http.StatusForbidden,
			body:     `{"detail":"Not allowed to access this app"}`,
			wantType: providers.ErrorPermissionDenied,
			wantMsg:  "Not allowed to access this app",
		},
		{
			name:     "404 model not found",
			status:   http.StatusNotFound,
			body:     `{"detail":"Not Found"}`,
			wantType: providers.ErrorModelNotFound,
			wantMsg:  "Not Found",
		},
		{
			name:     "422 content policy",
			status:   http.StatusUnprocessableEntity,
			body:     `{"detail":[{"msg":"flagged","type":"content_policy_violation"}]}`,
			wantType: app.ErrorTypeContentModeration,
			wantMsg:  "flagged",
		},
		{
			name:     "422 validation problem",
			status:   http.StatusUnprocessableEntity,
			body:     `{"detail":[{"msg":"field required","type":"missing"}]}`,
			wantType: providers.ErrorProviderBiz,
			wantMsg:  "field required",
		},
		{
			name:     "429 rate limit",
			status:   http.StatusTooManyRequests,
			body:     `{"detail":"slow down"}`,
			wantType: providers.ErrorRateLimitExceeded,
			wantMsg:  "slow down",
		},
		{
			name:     "503 unavailable",
			status:   http.StatusServiceUnavailable,
			body:     `upstream busy`,
			wantType: app.ErrorTypeProviderServiceUnavailable,
			wantMsg:  "upstream busy",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
			_, err := runtime.CreateMusic(context.Background(), baseMusicRequest("fal-ai/ace-step-1.5"))
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			if typed.StatusCode != tc.status || typed.ErrorType != tc.wantType || typed.Message != tc.wantMsg {
				t.Fatalf("error = %+v, want status=%d type=%q msg=%q", typed, tc.status, tc.wantType, tc.wantMsg)
			}
			if typed.Provider != "fal" {
				t.Fatalf("provider = %q", typed.Provider)
			}
		})
	}
}

func TestMusicSubmitMalformedAndValidation(t *testing.T) {
	cases := []struct {
		name      string
		model     string
		body      string
		status    int
		limits    app.MusicLimits
		wantKind  app.ErrorKind
		wantType  providers.ErrorType
		extraHead map[string]string
		key       string
	}{
		{
			name:     "malformed JSON",
			model:    "fal-ai/ace-step-1.5",
			body:     `{"request_id":`,
			status:   http.StatusOK,
			wantKind: app.ErrorKindMusicResponseInvalid,
		},
		{
			name:     "missing request id",
			model:    "fal-ai/ace-step-1.5",
			body:     `{"status":"IN_QUEUE"}`,
			status:   http.StatusOK,
			wantKind: app.ErrorKindMusicResponseInvalid,
			wantType: providers.ErrorProviderBiz,
		},
		{
			name:     "empty response body",
			model:    "fal-ai/ace-step-1.5",
			body:     ``,
			status:   http.StatusOK,
			wantKind: app.ErrorKindMusicResponseInvalid,
		},
		{
			name:     "response exceeds limit",
			model:    "fal-ai/ace-step-1.5",
			body:     `{"request_id":"` + strings.Repeat("a", 200) + `"}`,
			status:   http.StatusOK,
			limits:   app.MusicLimits{MaxResponseBytes: 32},
			wantKind: app.ErrorKindMusicResponseInvalid,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				musicJSONResponse(w, tc.status, tc.body)
			}))
			defer server.Close()

			runtime := newMusicRuntime(t, app.MusicOptions{
				QueueBaseURL: server.URL,
				Limits:       tc.limits,
			})
			req := baseMusicRequest(tc.model)
			if tc.key != "" {
				req.Credentials.APIKey = tc.key
			}
			if tc.extraHead != nil {
				req.ExtraHeaders = tc.extraHead
			}
			_, err := runtime.CreateMusic(context.Background(), req)
			typed := requireErrorKind(t, err, tc.wantKind)
			if tc.wantType != "" && typed.ErrorType != tc.wantType {
				t.Fatalf("error type = %q, want %q", typed.ErrorType, tc.wantType)
			}
		})
	}

	t.Run("empty model is invalid input", func(t *testing.T) {
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "https://queue.invalid"})
		req := baseMusicRequest("   ")
		_, err := runtime.CreateMusic(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindInvalidInput)
	})

	t.Run("invalid endpoint segments are rejected before I/O", func(t *testing.T) {
		var calls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			musicJSONResponse(w, http.StatusOK, `{"request_id":"x"}`)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		for _, modelID := range []string{"onlyone", "fal-ai/../evil", "https://evil.test/app", "fal-ai/app?x=1"} {
			req := baseMusicRequest(modelID)
			_, err := runtime.CreateMusic(context.Background(), req)
			requireErrorKind(t, err, app.ErrorKindInvalidInput)
		}
		if calls.Load() != 0 {
			t.Fatalf("invalid endpoints made %d requests", calls.Load())
		}
	})

	t.Run("invalid extra header is rejected before I/O", func(t *testing.T) {
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "https://queue.invalid"})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.ExtraHeaders = map[string]string{"Bad Header": "value"}
		_, err := runtime.CreateMusic(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindInvalidInput)
	})

	t.Run("missing credentials", func(t *testing.T) {
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "https://queue.invalid"})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.Credentials = model.Credential{}
		_, err := runtime.CreateMusic(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	})

	t.Run("unknown provider", func(t *testing.T) {
		runtime := newMusicRuntime(t, app.MusicOptions{})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.Provider = "missing"
		_, err := runtime.CreateMusic(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindUnknownProvider)
	})

	t.Run("provider without supported music path", func(t *testing.T) {
		registry := newRegistry(t, map[string]string{
			"other": `id = "other"
name = "Other Music"
protocol = "adapter"
adapter = "other"
default_base_url = "https://other.example.test"
auth_scheme = "header"
auth_header = "Authorization"
auth_prefix = "Key "

[capabilities]
music_generation = true
`,
		})
		runtime := newMusicRuntime(t, app.MusicOptions{Registry: registry})
		req := baseMusicRequest("acme/music")
		req.Provider = "other"
		_, err := runtime.CreateMusic(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindMusicUnsupported)
	})
}

func TestMusicNetworkErrorAndSecretRedaction(t *testing.T) {
	t.Run("dropped connection maps to ProviderNetworkError without leaking url or key", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp 10.1.2.3:443: connection refused for https://queue.internal.test")
		})
		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: "http://127.0.0.1:9",
			HTTPClient:   client,
		})
		_, err := runtime.CreateMusic(context.Background(), baseMusicRequest("fal-ai/ace-step-1.5"))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		for _, secret := range []string{testAPIKey, "queue.internal.test", "10.1.2.3"} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaked %q: %v", secret, err)
			}
		}
	})

	t.Run("upstream body echoing key and base url is redacted", func(t *testing.T) {
		var redactServer *httptest.Server
		redactServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"detail":"bad key ` + testAPIKey + ` from ` + redactServer.URL + `"}`))
		}))
		defer redactServer.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: redactServer.URL})
		_, err := runtime.CreateMusic(context.Background(), baseMusicRequest("fal-ai/ace-step-1.5"))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		for _, secret := range []string{testAPIKey, redactServer.URL} {
			if strings.Contains(typed.Error(), secret) || strings.Contains(string(typed.Body), secret) {
				t.Fatalf("error leaked %q: text=%q body=%q", secret, typed.Error(), string(typed.Body))
			}
		}
		if !strings.Contains(typed.Message, "[REDACTED]") {
			t.Fatalf("expected redaction marker, message = %q", typed.Message)
		}
	})

	t.Run("SSRF blocked before request", func(t *testing.T) {
		var calls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			musicJSONResponse(w, http.StatusOK, `{"request_id":"x"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: server.URL,
			SSRFClient:   mustDefaultSSRFClient(t),
		})
		_, err := runtime.CreateMusic(context.Background(), baseMusicRequest("fal-ai/ace-step-1.5"))
		typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if !errors.Is(typed, ssrf.ErrBlocked) {
			t.Fatalf("expected errors.Is(ssrf.ErrBlocked), got %v", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("blocked request still reached server")
		}
	})
}

func TestMusicResponseBodyClosedAndCanceled(t *testing.T) {
	t.Run("response bodies are closed", func(t *testing.T) {
		statusBody := &closeTrackingBody{reader: strings.NewReader(`{"status":"COMPLETED"}`)}
		resultBody := &closeTrackingBody{reader: strings.NewReader(`{"audio":{"url":"https://fal.media/a.mp3"}}`)}
		var calls atomic.Int64
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			index := calls.Add(1)
			if strings.HasSuffix(req.URL.Path, "/status") {
				return newResponseWithBody(http.StatusOK, "application/json", statusBody), nil
			}
			if strings.HasSuffix(req.URL.Path, "/requests/req-1") {
				if index == 2 {
					return newResponseWithBody(http.StatusOK, "application/json", resultBody), nil
				}
			}
			return nil, errors.New("unexpected request path " + req.URL.Path)
		})
		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: "http://127.0.0.1:9",
			HTTPClient:   client,
		})
		result, err := runtime.QueryMusicStatus(context.Background(), basePollRequest("fal-ai/ace-step-1.5/requests/req-1"))
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		if result.Status != app.MusicStatusSuccess {
			t.Fatalf("status = %q", result.Status)
		}
		if !statusBody.closed.Load() || !resultBody.closed.Load() {
			t.Fatalf("bodies not closed: status=%v result=%v", statusBody.closed.Load(), resultBody.closed.Load())
		}
	})

	t.Run("canceled context returns typed canceled error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "http://127.0.0.1:9"})
		_, err := runtime.CreateMusic(ctx, baseMusicRequest("fal-ai/ace-step-1.5"))
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		_ = typed
	})

	t.Run("request timeout returns typed canceled error", func(t *testing.T) {
		block := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-block:
			}
		}))
		defer server.Close()
		defer close(block)
		runtime := newMusicRuntime(t, app.MusicOptions{
			QueueBaseURL: server.URL,
			Limits:       app.MusicLimits{RequestTimeout: 20 * time.Millisecond},
		})
		start := time.Now()
		_, err := runtime.CreateMusic(context.Background(), baseMusicRequest("fal-ai/ace-step-1.5"))
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		_ = typed
		if time.Since(start) > time.Second {
			t.Fatalf("request timeout took too long: %v", time.Since(start))
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded cause, got %v", err)
		}
	})
}

func TestMusicCheckCredentials(t *testing.T) {
	t.Run("accepts a key the platform API accepts", func(t *testing.T) {
		var gotPath, gotQuery, gotAuth string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotQuery = r.URL.RawQuery
			gotAuth = r.Header.Get("Authorization")
			musicJSONResponse(w, http.StatusOK, `{"models":[]}`)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{ModelsAPIURL: server.URL + "/v1/models"})
		err := runtime.CheckCredentials(context.Background(), app.CheckCredentialsRequest{
			Credentials: model.Credential{APIKey: testAPIKey},
		})
		if err != nil {
			t.Fatalf("check credentials: %v", err)
		}
		if gotPath != "/v1/models" || gotQuery != "limit=1" || gotAuth != "Key "+testAPIKey {
			t.Fatalf("request path=%q query=%q auth=%q", gotPath, gotQuery, gotAuth)
		}
	})

	t.Run("rejects an invalid key", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"invalid key credentials"}`))
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{ModelsAPIURL: server.URL + "/v1/models"})
		err := runtime.CheckCredentials(context.Background(), app.CheckCredentialsRequest{
			Credentials: model.Credential{APIKey: testAPIKey},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != providers.ErrorInvalidAPIKey || typed.Message != "invalid key credentials" {
			t.Fatalf("error = %+v", typed)
		}
	})
}

func TestMusicTrackJSONShape(t *testing.T) {
	track := app.MusicTrack{
		Audio:          []byte("abc"),
		AudioURL:       "https://fal.media/a.mp3",
		ContentType:    "audio/mpeg",
		Duration:       12.5,
		ID:             "track-1",
		ImageURL:       "https://fal.media/cover.png",
		StreamAudioURL: "https://fal.media/stream.mp3",
		Tags:           "pop",
		Title:          "Song",
	}
	payload, err := json.Marshal(track)
	if err != nil {
		t.Fatalf("marshal track: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal track: %v", err)
	}
	for _, key := range []string{
		"audio", "audioUrl", "contentType", "duration", "id",
		"imageUrl", "streamAudioUrl", "tags", "title",
	} {
		if _, exists := decoded[key]; !exists {
			t.Fatalf("missing track field %q in %s", key, string(payload))
		}
	}
}
