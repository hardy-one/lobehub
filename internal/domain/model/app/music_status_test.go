package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestMusicStatusPendingAndPaths(t *testing.T) {
	t.Run("queued or running task is pending and uses the shorter app status path", func(t *testing.T) {
		type reqInfo struct {
			method string
			path   string
			auth   string
		}
		var requests []reqInfo
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests = append(requests, reqInfo{
				method: r.Method,
				path:   r.URL.Path,
				auth:   r.Header.Get("Authorization"),
			})
			musicJSONResponse(w, http.StatusOK, `{"status":"IN_PROGRESS"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/minimax-music/v2.6/requests/req-2"),
		)
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		if result.Status != app.MusicStatusPending {
			t.Fatalf("status = %q", result.Status)
		}
		if len(requests) != 1 {
			t.Fatalf("requests = %d, want 1", len(requests))
		}
		if requests[0].method != http.MethodGet ||
			requests[0].path != "/fal-ai/minimax-music/requests/req-2/status" {
			t.Fatalf("unexpected request: %+v", requests[0])
		}
		if requests[0].auth != "Key "+testAPIKey {
			t.Fatalf("auth = %q", requests[0].auth)
		}
	})

	t.Run("poll alias uses app id and pending for IN_QUEUE", func(t *testing.T) {
		var gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			musicJSONResponse(w, http.StatusOK, `{"status":"IN_QUEUE"}`)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.PollMusicStatus(
			context.Background(),
			"minimax/music-3/requests/req-4",
			app.PollMusicStatusOptions{Credentials: model.Credential{APIKey: testAPIKey}},
		)
		if err != nil {
			t.Fatalf("poll status: %v", err)
		}
		if result.Status != app.MusicStatusPending {
			t.Fatalf("status = %q", result.Status)
		}
		if gotPath != "/minimax/music-3/requests/req-4/status" {
			t.Fatalf("path = %q", gotPath)
		}
	})
}

func TestMusicStatusSuccessMapping(t *testing.T) {
	t.Run("completed task fetches result and maps audio", func(t *testing.T) {
		var paths []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			if r.URL.Path == "/fal-ai/minimax-music/requests/req-3/status" {
				musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED"}`)
				return
			}
			if r.URL.Path == "/fal-ai/minimax-music/requests/req-3" {
				musicJSONResponse(w, http.StatusOK, `{
					"audio":{"url":"https://fal.media/song.mp3"},
					"duration":42
				}`)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/minimax-music/v2.6/requests/req-3"),
		)
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		if result.Status != app.MusicStatusSuccess {
			t.Fatalf("status = %q", result.Status)
		}
		want := []app.MusicTrack{{AudioURL: "https://fal.media/song.mp3", Duration: 42}}
		if !reflect.DeepEqual(result.Tracks, want) {
			t.Fatalf("tracks = %#v, want %#v", result.Tracks, want)
		}
		wantPaths := []string{
			"/fal-ai/minimax-music/requests/req-3/status",
			"/fal-ai/minimax-music/requests/req-3",
		}
		if !reflect.DeepEqual(paths, wantPaths) {
			t.Fatalf("paths = %#v, want %#v", paths, wantPaths)
		}
	})

	t.Run("multiple ACE-Step audios map every track with content type", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-m/status" {
				musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED"}`)
				return
			}
			if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-m" {
				musicJSONResponse(w, http.StatusOK, `{
					"audios":[
						{"audio":{"url":"https://fal.media/a1.wav","content_type":"audio/wav"},"seed":1},
						{"audio":{"url":"https://fal.media/a2.flac","content_type":"audio/flac"},"seed":2},
						{"audio":{"url":"https://fal.media/a3.mp3","content_type":"image/png"},"seed":3}
					],
					"duration":30
				}`)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/ace-step-1.5/requests/req-m"),
		)
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		want := []app.MusicTrack{
			{AudioURL: "https://fal.media/a1.wav", ContentType: "audio/wav", Duration: 30},
			{AudioURL: "https://fal.media/a2.flac", ContentType: "audio/flac", Duration: 30},
			{AudioURL: "https://fal.media/a3.mp3", Duration: 30},
		}
		if !reflect.DeepEqual(result.Tracks, want) {
			t.Fatalf("tracks = %#v, want %#v", result.Tracks, want)
		}
	})
}

func TestMusicStatusFailedMapping(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		wantMsg   string
		wantType  providers.ErrorType
		statusErr string
	}{
		{
			name:     "detail array msg",
			status:   http.StatusUnprocessableEntity,
			body:     `{"detail":[{"msg":"Lyrics are required","type":"value_error"}]}`,
			wantMsg:  "Lyrics are required",
			wantType: providers.ErrorProviderBiz,
		},
		{
			name:     "detail string",
			status:   http.StatusInternalServerError,
			body:     `{"detail":"GPU crashed"}`,
			wantMsg:  "GPU crashed",
			wantType: app.ErrorTypeProviderServiceUnavailable,
		},
		{
			name:     "error string",
			status:   http.StatusBadRequest,
			body:     `{"error":"bad request shape"}`,
			wantMsg:  "bad request shape",
			wantType: providers.ErrorProviderBiz,
		},
		{
			name:      "plain text body",
			status:    http.StatusBadGateway,
			body:      `upstream gateway error`,
			wantMsg:   "upstream gateway error",
			wantType:  app.ErrorTypeProviderServiceUnavailable,
			statusErr: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-f/status" {
					musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED"}`)
					return
				}
				if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-f" {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
					return
				}
				http.NotFound(w, r)
			}))
			defer server.Close()

			runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
			result, err := runtime.QueryMusicStatus(
				context.Background(),
				basePollRequest("fal-ai/ace-step-1.5/requests/req-f"),
			)
			if err != nil {
				t.Fatalf("query status: %v", err)
			}
			if result.Status != app.MusicStatusFailed ||
				result.Error != tc.wantMsg ||
				result.ErrorType != tc.wantType ||
				result.StatusCode != tc.status {
				t.Fatalf("result = %+v, want msg=%q type=%q status=%d",
					result, tc.wantMsg, tc.wantType, tc.status)
			}
		})
	}

	t.Run("empty result body uses status.error fallback", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-e/status" {
				musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED","error":"provider task failed"}`)
				return
			}
			if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-e" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/ace-step-1.5/requests/req-e"),
		)
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		if result.Status != app.MusicStatusFailed || result.Error != "provider task failed" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("completed task without audio fails ProviderBiz", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/minimax/music-3/requests/req-5/status" {
				musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED"}`)
				return
			}
			if r.URL.Path == "/minimax/music-3/requests/req-5" {
				musicJSONResponse(w, http.StatusOK, `{"seed":1}`)
				return
			}
			http.NotFound(w, r)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		result, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("minimax/music-3/requests/req-5"),
		)
		if err != nil {
			t.Fatalf("query status: %v", err)
		}
		if result.Status != app.MusicStatusFailed ||
			result.Error != "fal returned no audio" ||
			result.ErrorType != providers.ErrorProviderBiz ||
			result.StatusCode != 0 {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestMusicStatusHTTPErrorMatrix(t *testing.T) {
	t.Run("401 and 403 balance become failed results", func(t *testing.T) {
		for _, tc := range []struct {
			status int
			body   string
			want   providers.ErrorType
			msg    string
		}{
			{http.StatusUnauthorized, `{"detail":"invalid key credentials"}`, providers.ErrorInvalidAPIKey, "invalid key credentials"},
			{http.StatusForbidden, `{"detail":"User is locked. Reason: Exhausted balance."}`, providers.ErrorInsufficientQuota, "User is locked. Reason: Exhausted balance."},
		} {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
			result, err := runtime.QueryMusicStatus(
				context.Background(),
				basePollRequest("fal-ai/ace-step-1.5/requests/req-6"),
			)
			server.Close()
			if err != nil {
				t.Fatalf("status %d: %v", tc.status, err)
			}
			if result.Status != app.MusicStatusFailed ||
				result.Error != tc.msg ||
				result.ErrorType != tc.want ||
				result.StatusCode != tc.status {
				t.Fatalf("status %d result = %+v", tc.status, result)
			}
			if calls.Load() != 1 {
				t.Fatalf("status %d made %d requests", tc.status, calls.Load())
			}
		}
	})

	t.Run("403 permission denied throws typed error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"detail":"Not allowed to access this app"}`))
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		_, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/ace-step-1.5/requests/req-6"),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != providers.ErrorPermissionDenied || typed.StatusCode != http.StatusForbidden {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("503 transient status failure throws upstream error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"detail":"upstream busy"}`))
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		_, err := runtime.QueryMusicStatus(
			context.Background(),
			basePollRequest("fal-ai/ace-step-1.5/requests/req-7"),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != app.ErrorTypeProviderServiceUnavailable ||
			typed.StatusCode != http.StatusServiceUnavailable ||
			typed.Message != "upstream busy" {
			t.Fatalf("error = %+v", typed)
		}
	})
}

func TestMusicStatusMalformedAndInvalid(t *testing.T) {
	t.Run("malformed status and result JSON", func(t *testing.T) {
		cases := []struct {
			name       string
			statusBody string
			resultBody string
			resultCode int
		}{
			{"malformed status JSON", `{"status":`, ``, http.StatusOK},
			{"empty status body", ``, ``, http.StatusOK},
			{"malformed result JSON", `{"status":"COMPLETED"}`, `{"audio":`, http.StatusOK},
			{"empty result body", `{"status":"COMPLETED"}`, ``, http.StatusOK},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-bad/status" {
						w.WriteHeader(http.StatusOK)
						_, _ = w.Write([]byte(tc.statusBody))
						return
					}
					if r.URL.Path == "/fal-ai/ace-step-1.5/requests/req-bad" {
						w.WriteHeader(tc.resultCode)
						_, _ = w.Write([]byte(tc.resultBody))
						return
					}
					http.NotFound(w, r)
				}))
				defer server.Close()
				runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
				_, err := runtime.QueryMusicStatus(
					context.Background(),
					basePollRequest("fal-ai/ace-step-1.5/requests/req-bad"),
				)
				requireErrorKind(t, err, app.ErrorKindMusicResponseInvalid)
			})
		}
	})

	t.Run("malformed or unsafe inference ids fail before I/O", func(t *testing.T) {
		var calls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			musicJSONResponse(w, http.StatusOK, `{"status":"IN_QUEUE"}`)
		}))
		defer server.Close()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		for _, inferenceID := range []string{
			"",
			"no-separator",
			"fal-ai/x/requests/",
			"fal-ai/x/requests/..",
			"https://evil.test/requests/req-1",
		} {
			_, err := runtime.QueryMusicStatus(
				context.Background(),
				basePollRequest(inferenceID),
			)
			requireErrorKind(t, err, app.ErrorKindInvalidInput)
		}
		if calls.Load() != 0 {
			t.Fatalf("invalid inference ids made %d requests", calls.Load())
		}
	})

	t.Run("poll requires credentials", func(t *testing.T) {
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "https://queue.invalid"})
		req := basePollRequest("fal-ai/ace-step-1.5/requests/req-1")
		req.Credentials = model.Credential{}
		_, err := runtime.QueryMusicStatus(context.Background(), req)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	})

	t.Run("status request canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: "http://127.0.0.1:9"})
		_, err := runtime.QueryMusicStatus(ctx, basePollRequest("fal-ai/ace-step-1.5/requests/req-1"))
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}
