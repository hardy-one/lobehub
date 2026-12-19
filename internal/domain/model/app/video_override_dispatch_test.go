package app_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func TestVideoOverrideCapabilities(t *testing.T) {
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{
		ModelIDMapping: map[string]string{"omni": "gemini-omni-1.1-flash"},
	})

	cases := []struct {
		name     string
		provider string
		model    string
		want     []app.VideoGenerationCompletionMode
	}{
		{
			name:     "fal defaults to polling",
			provider: "fal",
			model:    "minimax/h3-max",
			want:     []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModePolling},
		},
		{
			name:     "google veo defaults to polling",
			provider: "google",
			model:    "veo-2.0-generate-001",
			want:     []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModePolling},
		},
		{
			name:     "google omni supports polling and webhook",
			provider: "google",
			model:    "gemini-omni-1.1-flash",
			want: []app.VideoGenerationCompletionMode{
				app.VideoGenerationCompletionModePolling,
				app.VideoGenerationCompletionModeWebhook,
			},
		},
		{
			name:     "google omni capabilities follow model mapping",
			provider: "google",
			model:    "omni",
			want: []app.VideoGenerationCompletionMode{
				app.VideoGenerationCompletionModePolling,
				app.VideoGenerationCompletionModeWebhook,
			},
		},
		{
			name:     "volcengine is webhook only",
			provider: "volcengine",
			model:    "doubao-video-model",
			want:     []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModeWebhook},
		},
		{
			name:     "xai defaults to polling",
			provider: "xai",
			model:    "grok-2.1-video",
			want:     []app.VideoGenerationCompletionMode{app.VideoGenerationCompletionModePolling},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runtime.CapabilitiesFor(tc.provider, tc.model)
			if len(got.CompletionModes) != len(tc.want) {
				t.Fatalf("completion modes = %#v, want %#v", got.CompletionModes, tc.want)
			}
			for index := range tc.want {
				if got.CompletionModes[index] != tc.want[index] {
					t.Fatalf("completion modes = %#v, want %#v", got.CompletionModes, tc.want)
				}
			}
		})
	}

	if got := runtime.Capabilities("gemini-omni-1.1-flash"); len(got.CompletionModes) != 1 ||
		got.CompletionModes[0] != app.VideoGenerationCompletionModePolling {
		t.Fatalf("provider-less Capabilities() = %#v", got)
	}
}

func TestVideoOverrideModelMappingDispatches(t *testing.T) {
	t.Run("google mapping routes to interactions", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"interactions/mapped"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{
			ModelIDMapping: map[string]string{"omni": "gemini-omni-1.1-flash"},
		})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "google",
			Model:       "omni",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("create mapped google video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v1beta/interactions" {
			t.Fatalf("path = %q", captured.Path)
		}
		body := decodeVideoJSONMap(t, captured.Body)
		if body["model"] != "gemini-omni-1.1-flash" {
			t.Fatalf("model = %#v", body["model"])
		}
	})

	t.Run("common openai path remains intact", func(t *testing.T) {
		server, requests := newVideoSequenceServer(t, videoSequenceResponse{
			Body: `{"id":"video-123"}`,
		})
		runtime := newOverrideVideoRuntime(t, app.VideoOptions{})
		_, err := runtime.CreateVideo(context.Background(), app.CreateVideoRequest{
			Provider:    "openai",
			Model:       "sora-2.0",
			Params:      app.RuntimeVideoGenParams{Prompt: "p"},
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		})
		if err != nil {
			t.Fatalf("create openai video: %v", err)
		}
		captured := nextVideoCall(t, requests)
		if captured.Path != "/v1/videos" {
			t.Fatalf("common path = %q", captured.Path)
		}
	})
}

func TestVideoOverrideSecurityAndCancellation(t *testing.T) {
	providers := []struct {
		provider    string
		model       string
		callbackURL string
	}{
		{provider: "fal", model: "minimax/h3-max"},
		{provider: "google", model: "veo-2.0-generate-001"},
		{provider: "hunyuan", model: "hy-video-1.5"},
		{provider: "minimax", model: "video-01"},
		{provider: "qwen", model: "wan2.2-i2v-plus"},
		{provider: "siliconcloud", model: "model"},
		{provider: "volcengine", model: "doubao-video-model", callbackURL: "https://callback.example/hook"},
		{provider: "wenxin", model: "cogvideox"},
		{provider: "xai", model: "grok-2.1-video"},
		{provider: "zhipu", model: "cogvideox"},
	}
	runtime := newOverrideVideoRuntime(t, app.VideoOptions{})

	t.Run("SSRF blocked reference never reaches upstream", func(t *testing.T) {
		for _, tc := range providers {
			t.Run(tc.provider, func(t *testing.T) {
				server, requests := newVideoSequenceServer(t, videoSequenceResponse{
					Body: `{"id":"should-not-be-called"}`,
				})
				blocked := "http://169.254.169.254/latest/meta-data/"
				req := app.CreateVideoRequest{
					Provider:    tc.provider,
					Model:       tc.model,
					CallbackURL: tc.callbackURL,
					Params: app.RuntimeVideoGenParams{
						ImageURL: stringPtr(blocked),
						Prompt:   "p",
					},
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				}
				_, err := runtime.CreateVideo(context.Background(), req)
				requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
				select {
				case <-requests:
					t.Fatal("upstream request reached server after SSRF rejection")
				default:
				}
			})
		}
	})

	t.Run("canceled context is propagated", func(t *testing.T) {
		for _, tc := range providers {
			t.Run(tc.provider, func(t *testing.T) {
				server, requests := newVideoSequenceServer(t, videoSequenceResponse{Body: `{}`})
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				ref := server.URL + "/ref.png"
				_, err := runtime.CreateVideo(ctx, app.CreateVideoRequest{
					Provider:    tc.provider,
					Model:       tc.model,
					CallbackURL: tc.callbackURL,
					Params: app.RuntimeVideoGenParams{
						ImageURL: stringPtr(ref),
						Prompt:   "p",
					},
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				})
				requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("error must unwrap context.Canceled: %v", err)
				}
				select {
				case <-requests:
					t.Fatal("upstream request reached server after cancellation")
				default:
				}
			})
		}
	})

	t.Run("deadline is propagated", func(t *testing.T) {
		blockingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(300 * time.Millisecond):
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(blockingServer.Close)

		for _, tc := range providers {
			t.Run(tc.provider, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
				defer cancel()
				ref := blockingServer.URL + "/ref.png"
				_, err := runtime.CreateVideo(ctx, app.CreateVideoRequest{
					Provider:    tc.provider,
					Model:       tc.model,
					CallbackURL: tc.callbackURL,
					Params: app.RuntimeVideoGenParams{
						ImageURL: stringPtr(ref),
						Prompt:   "p",
					},
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: blockingServer.URL},
				})
				requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("error must unwrap context.DeadlineExceeded: %v", err)
				}
			})
		}
	})
}
