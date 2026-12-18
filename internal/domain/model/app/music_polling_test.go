package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestWaitForMusicCompletionSuccessAndTiming(t *testing.T) {
	t.Run("success returns tracks immediately", func(t *testing.T) {
		calls := 0
		tracks, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				return &app.PollMusicStatusResult{
					Status: app.MusicStatusSuccess,
					Tracks: []app.MusicTrack{{AudioURL: "https://fal.media/a.mp3"}},
				}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 5, PollInterval: time.Millisecond, Timeout: time.Second},
		)
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		want := []app.MusicTrack{{AudioURL: "https://fal.media/a.mp3"}}
		if !reflect.DeepEqual(tracks, want) {
			t.Fatalf("tracks = %#v, want %#v", tracks, want)
		}
	})

	t.Run("polls pending until success with injected interval", func(t *testing.T) {
		calls := 0
		start := time.Now()
		tracks, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				if calls < 3 {
					return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
				}
				return &app.PollMusicStatusResult{
					Status: app.MusicStatusSuccess,
					Tracks: []app.MusicTrack{{AudioURL: "https://fal.media/b.mp3"}},
				}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 5, PollInterval: 15 * time.Millisecond, Timeout: time.Second},
		)
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
		if calls != 3 {
			t.Fatalf("calls = %d, want 3", calls)
		}
		if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
			t.Fatalf("interval not honored: elapsed %v", elapsed)
		}
		if len(tracks) != 1 || tracks[0].AudioURL != "https://fal.media/b.mp3" {
			t.Fatalf("tracks = %#v", tracks)
		}
	})
}

func TestWaitForMusicCompletionBudgets(t *testing.T) {
	t.Run("default max attempts applies when unset", func(t *testing.T) {
		calls := 0
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
			},
			app.MusicPollingOptions{PollInterval: time.Microsecond, Timeout: 5 * time.Second},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		if calls != app.DefaultMusicPollMaxAttempts {
			t.Fatalf("calls = %d, want %d", calls, app.DefaultMusicPollMaxAttempts)
		}
		if !strings.Contains(typed.Message, "/ 120 polls") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("custom max attempts bounds polls", func(t *testing.T) {
		calls := 0
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
			},
			app.MusicPollingOptions{
				MaxAttempts:  3,
				PollInterval: time.Millisecond,
				Timeout:      time.Second,
				Provider:     "fal",
				TaskID:       "fal-ai/ace-step-1.5/requests/req-9",
				Model:        "fal-ai/ace-step-1.5",
			},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if calls != 3 {
			t.Fatalf("calls = %d, want 3", calls)
		}
		if typed.ErrorType != providers.ErrorProviderNetwork ||
			typed.Provider != "fal" ||
			typed.Model != "fal-ai/ace-step-1.5" ||
			typed.TaskID != "fal-ai/ace-step-1.5/requests/req-9" ||
			!strings.Contains(typed.Message, "1000ms / 3 polls") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("default interval breaks before sleeping past deadline", func(t *testing.T) {
		calls := 0
		start := time.Now()
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 100, Timeout: 200 * time.Millisecond},
		)
		requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if calls != 1 {
			t.Fatalf("calls = %d, want 1 (default 5s interval exceeds 200ms deadline)", calls)
		}
		if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
			t.Fatalf("default interval slept unexpectedly: %v", elapsed)
		}
	})

	t.Run("overall timeout bounds pending task", func(t *testing.T) {
		start := time.Now()
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 100, PollInterval: 5 * time.Millisecond, Timeout: 30 * time.Millisecond},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("timeout took too long: %v", elapsed)
		}
		if !strings.Contains(typed.Message, "30ms") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("per-attempt deadline ends as timeout not cancellation", func(t *testing.T) {
		start := time.Now()
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(pollCtx context.Context) (*app.PollMusicStatusResult, error) {
				<-pollCtx.Done()
				return nil, pollCtx.Err()
			},
			app.MusicPollingOptions{MaxAttempts: 10, PollInterval: time.Millisecond, Timeout: 25 * time.Millisecond},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("poll deadline took too long: %v", elapsed)
		}
	})
}

func TestWaitForMusicCompletionCancelAndErrors(t *testing.T) {
	t.Run("cancellation during poll", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		calls := 0
		_, err := app.WaitForMusicCompletion(
			ctx,
			func(pollCtx context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				<-pollCtx.Done()
				return nil, pollCtx.Err()
			},
			app.MusicPollingOptions{MaxAttempts: 10, PollInterval: time.Millisecond, Timeout: 5 * time.Second},
		)
		typed := requireErrorKind(t, err, app.ErrorKindCanceled)
		_ = typed
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context deadline, got %v", err)
		}
	})

	t.Run("cancellation during sleep", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		calls := 0
		start := time.Now()
		_, err := app.WaitForMusicCompletion(
			ctx,
			func(context.Context) (*app.PollMusicStatusResult, error) {
				calls++
				return &app.PollMusicStatusResult{Status: app.MusicStatusPending}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 10, PollInterval: time.Second, Timeout: 5 * time.Second},
		)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("cancel wait too slow: %v", elapsed)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context deadline, got %v", err)
		}
	})

	t.Run("poll error propagates", func(t *testing.T) {
		sentinel := errors.New("status endpoint exploded")
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				return nil, sentinel
			},
			app.MusicPollingOptions{MaxAttempts: 3, PollInterval: time.Millisecond, Timeout: time.Second},
		)
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want sentinel", err)
		}
	})

	t.Run("failed status returns typed error", func(t *testing.T) {
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				return &app.PollMusicStatusResult{
					Status:     app.MusicStatusFailed,
					Error:      "flagged",
					ErrorType:  app.ErrorTypeContentModeration,
					StatusCode: http.StatusUnprocessableEntity,
				}, nil
			},
			app.MusicPollingOptions{
				MaxAttempts:  3,
				PollInterval: time.Millisecond,
				Timeout:      time.Second,
				Provider:     "fal",
				Model:        "fal-ai/ace-step-1.5",
				TaskID:       "fal-ai/ace-step-1.5/requests/req-10",
			},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != app.ErrorTypeContentModeration ||
			typed.StatusCode != http.StatusUnprocessableEntity ||
			typed.Message != "flagged" ||
			typed.Provider != "fal" ||
			typed.Model != "fal-ai/ace-step-1.5" ||
			typed.TaskID != "fal-ai/ace-step-1.5/requests/req-10" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("failed status without HTTP code is upstream_biz", func(t *testing.T) {
		_, err := app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) {
				return &app.PollMusicStatusResult{
					Status:    app.MusicStatusFailed,
					Error:     "fal returned no audio",
					ErrorType: providers.ErrorProviderBiz,
				}, nil
			},
			app.MusicPollingOptions{MaxAttempts: 1, Timeout: time.Second},
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
		if typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
	})

	t.Run("nil poll and nil result are typed errors", func(t *testing.T) {
		_, err := app.WaitForMusicCompletion(context.Background(), nil, app.MusicPollingOptions{})
		requireErrorKind(t, err, app.ErrorKindInvalidInput)

		_, err = app.WaitForMusicCompletion(
			context.Background(),
			func(context.Context) (*app.PollMusicStatusResult, error) { return nil, nil },
			app.MusicPollingOptions{MaxAttempts: 1, Timeout: time.Second},
		)
		requireErrorKind(t, err, app.ErrorKindMusicResponseInvalid)
	})
}

func TestMusicCreateWaitForCompletion(t *testing.T) {
	t.Run("polls until completion and returns success result", func(t *testing.T) {
		var (
			order    []string
			statuses = []string{`{"status":"IN_QUEUE"}`, `{"status":"IN_PROGRESS"}`, `{"status":"COMPLETED"}`}
			statusN  int
		)
		var requestCount atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestCount.Add(1)
			order = append(order, r.Method+" "+r.URL.Path)
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/minimax/music-3":
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-8"}`)
			case r.URL.Path == "/minimax/music-3/requests/req-8/status":
				body := statuses[statusN]
				if statusN < len(statuses)-1 {
					statusN++
				}
				musicJSONResponse(w, http.StatusOK, body)
			case r.URL.Path == "/minimax/music-3/requests/req-8":
				musicJSONResponse(w, http.StatusOK, `{
					"audio":{"content_type":"audio/wav","url":"https://fal.media/o.wav"},
					"duration":42
				}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		req := baseMusicRequest("minimax/music-3")
		req.Params = app.MusicGenerationParams{Lyrics: "la", Prompt: "pop"}
		req.Options = app.CreateMusicOptions{
			WaitForCompletion: true,
			MusicPollingOptions: app.MusicPollingOptions{
				MaxAttempts:  10,
				PollInterval: time.Millisecond,
				Timeout:      time.Second,
			},
		}
		result, err := runtime.CreateMusic(context.Background(), req)
		if err != nil {
			t.Fatalf("create music: %v", err)
		}
		if result.Status != app.MusicStatusSuccess ||
			result.InferenceID != "minimax/music-3/requests/req-8" {
			t.Fatalf("result = %+v", result)
		}
		wantTracks := []app.MusicTrack{{
			AudioURL:    "https://fal.media/o.wav",
			ContentType: "audio/wav",
			Duration:    42,
		}}
		if !reflect.DeepEqual(result.Tracks, wantTracks) {
			t.Fatalf("tracks = %#v, want %#v", result.Tracks, wantTracks)
		}
		if requestCount.Load() != 5 {
			t.Fatalf("request count = %d, want 5 (submit + 3 status + result)", requestCount.Load())
		}
	})

	t.Run("times out after maxAttempts", func(t *testing.T) {
		var requestCount atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestCount.Add(1)
			if r.Method == http.MethodPost {
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-9"}`)
				return
			}
			musicJSONResponse(w, http.StatusOK, `{"status":"IN_PROGRESS"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.Options = app.CreateMusicOptions{
			WaitForCompletion: true,
			MusicPollingOptions: app.MusicPollingOptions{
				MaxAttempts:  3,
				PollInterval: time.Millisecond,
				Timeout:      time.Second,
			},
		}
		_, err := runtime.CreateMusic(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork ||
			typed.TaskID != "fal-ai/ace-step-1.5/requests/req-9" ||
			!strings.Contains(typed.Message, "/ 3 polls") {
			t.Fatalf("error = %+v", typed)
		}
		if requestCount.Load() != 4 {
			t.Fatalf("request count = %d, want 4 (submit + 3 status)", requestCount.Load())
		}
	})

	t.Run("fails wait when task result is a provider error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost:
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-10"}`)
			case strings.HasSuffix(r.URL.Path, "/status"):
				musicJSONResponse(w, http.StatusOK, `{"status":"COMPLETED"}`)
			default:
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"detail":"GPU crashed"}`))
			}
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.Options = app.CreateMusicOptions{
			WaitForCompletion: true,
			MusicPollingOptions: app.MusicPollingOptions{
				PollInterval: time.Millisecond,
				Timeout:      time.Second,
			},
		}
		_, err := runtime.CreateMusic(context.Background(), req)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != app.ErrorTypeProviderServiceUnavailable ||
			typed.Message != "GPU crashed" ||
			typed.TaskID != "fal-ai/ace-step-1.5/requests/req-10" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("canceled wait returns typed canceled error", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				musicJSONResponse(w, http.StatusOK, `{"request_id":"req-11"}`)
				return
			}
			musicJSONResponse(w, http.StatusOK, `{"status":"IN_PROGRESS"}`)
		}))
		defer server.Close()

		runtime := newMusicRuntime(t, app.MusicOptions{QueueBaseURL: server.URL})
		req := baseMusicRequest("fal-ai/ace-step-1.5")
		req.Options = app.CreateMusicOptions{
			WaitForCompletion: true,
			MusicPollingOptions: app.MusicPollingOptions{
				MaxAttempts:  100,
				PollInterval: 5 * time.Millisecond,
				Timeout:      time.Second,
			},
		}
		_, err := runtime.CreateMusic(ctx, req)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context deadline, got %v", err)
		}
	})
}
