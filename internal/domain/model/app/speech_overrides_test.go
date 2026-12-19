package app_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func newEmbeddedSpeechRuntime(t *testing.T, options app.SpeechOptions) *app.SpeechRuntime {
	t.Helper()
	if options.Registry == nil {
		registry, err := providers.Load()
		if err != nil {
			t.Fatalf("load embedded manifests: %v", err)
		}
		options.Registry = registry
	}
	return newSpeechRuntime(t, options)
}

func overrideTTSPayloads(baseURL string) []app.TextToSpeechPayload {
	credentials := model.Credential{APIKey: testAPIKey, BaseURL: baseURL}
	return []app.TextToSpeechPayload{
		{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "hi", Voice: "zh_male_m191_uranus_bigtts",
			Credentials: credentials,
		},
		{
			Provider: "elevenlabs", Model: "eleven_multilingual_v2", Input: "hi", Voice: "OZ0L6eISlOejga3XjDFt",
			Credentials: credentials,
		},
		{
			Provider: "fishaudio", Model: "s2.1-pro", Input: "hi", Voice: "default",
			Credentials: credentials,
		},
		{
			Provider: "google", Model: "gemini-3.8-flash-tts", Input: "hi", Voice: "Kore",
			Credentials: credentials,
		},
		{
			Provider: "minimax", Model: "speech-2.8-hd", Input: "hi", Voice: "female-shaonv",
			Credentials: credentials,
		},
		{
			Provider: "xiaomimimo", Model: "mimo-v2.5-tts", Input: "hi", Voice: "Mia",
			Credentials: credentials,
		},
	}
}

func overrideASRPayloads(baseURL string) []app.ASRPayload {
	credentials := model.Credential{APIKey: testAPIKey, BaseURL: baseURL}
	return []app.ASRPayload{
		{
			Provider: "google", Model: "gemini-2.5-flash", File: testMP3Bytes, FileName: "speech.mp3",
			Credentials: credentials,
		},
		{
			Provider: "xiaomimimo", Model: "mimo-v2.5-asr", File: testMP3Bytes, FileName: "speech.mp3",
			Credentials: credentials,
		},
		{
			Provider: "azure", Model: "gpt-4o-transcribe", File: testMP3Bytes, FileName: "speech.mp3",
			Credentials: credentials,
		},
	}
}

func TestSpeechOverrideCanceledTimeoutAndSSRF(t *testing.T) {
	t.Run("canceled before request", func(t *testing.T) {
		for _, payload := range overrideTTSPayloads("http://127.0.0.1:9") {
			t.Run(payload.Provider, func(t *testing.T) {
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				_, err := runtime.TextToSpeech(ctx, payload)
				typed := requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(typed, context.Canceled) {
					t.Fatalf("expected context.Canceled: %v", typed)
				}
			})
		}
		for _, payload := range overrideASRPayloads("http://127.0.0.1:9") {
			t.Run("asr-"+payload.Provider, func(t *testing.T) {
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				_, err := runtime.Transcribe(ctx, payload)
				typed := requireErrorKind(t, err, app.ErrorKindCanceled)
				if !errors.Is(typed, context.Canceled) {
					t.Fatalf("expected context.Canceled: %v", typed)
				}
			})
		}
	})

	t.Run("deadline while waiting for response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(200 * time.Millisecond):
			}
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		check := func(t *testing.T, call func(context.Context) error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			err := call(ctx)
			typed := requireErrorKind(t, err, app.ErrorKindCanceled)
			if !errors.Is(typed, context.DeadlineExceeded) {
				t.Fatalf("expected context.DeadlineExceeded: %v", typed)
			}
		}
		for _, payload := range overrideTTSPayloads(server.URL) {
			payload := payload
			t.Run(payload.Provider, func(t *testing.T) {
				check(t, func(ctx context.Context) error {
					_, err := runtime.TextToSpeech(ctx, payload)
					return err
				})
			})
		}
		for _, payload := range overrideASRPayloads(server.URL) {
			payload := payload
			t.Run("asr-"+payload.Provider, func(t *testing.T) {
				check(t, func(ctx context.Context) error {
					_, err := runtime.Transcribe(ctx, payload)
					return err
				})
			})
		}
	})

	t.Run("SSRF blocked before any request", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{SSRFClient: mustDefaultSSRFClient(t)})
		for _, payload := range overrideTTSPayloads(server.URL) {
			payload := payload
			t.Run(payload.Provider, func(t *testing.T) {
				_, err := runtime.TextToSpeech(context.Background(), payload)
				typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
				assertNoSecret(t, "text", typed.Error())
			})
		}
		for _, payload := range overrideASRPayloads(server.URL) {
			payload := payload
			t.Run("asr-"+payload.Provider, func(t *testing.T) {
				_, err := runtime.Transcribe(context.Background(), payload)
				typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
				assertNoSecret(t, "text", typed.Error())
			})
		}
		if hits.Load() != 0 {
			t.Fatalf("server reached despite SSRF block: %d", hits.Load())
		}
	})

	t.Run("response body limit applies to overrides", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, strings.Repeat("x", 128))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{
			Limits: app.SpeechLimits{MaxResponseBytes: 8},
		})
		for _, payload := range overrideTTSPayloads(server.URL) {
			payload := payload
			t.Run(payload.Provider, func(t *testing.T) {
				_, err := runtime.TextToSpeech(context.Background(), payload)
				typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
				if !strings.Contains(typed.Message, "exceeds limit") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
		for _, payload := range overrideASRPayloads(server.URL) {
			payload := payload
			t.Run("asr-"+payload.Provider, func(t *testing.T) {
				_, err := runtime.Transcribe(context.Background(), payload)
				typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
				if !strings.Contains(typed.Message, "exceeds limit") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
	})
}

func TestSpeechOverrideDispatchKeepsGenericAndTypedErrors(t *testing.T) {
	t.Run("non-gap providers still use the generic OpenAI-compatible path", func(t *testing.T) {
		var path atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(testMP3Bytes)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := baseTTSPayload("openai", "gpt-4o-mini-tts", server.URL+"/v1")
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("generic tts: %v", err)
		}
		if got := path.Load().(string); got != "/v1/audio/speech" {
			t.Fatalf("generic path = %q", got)
		}
		genericASRServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path.Store(r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"text":"ok"}`)
		}))
		defer genericASRServer.Close()
		asrPayload := baseASRPayload("openai", "whisper-1", genericASRServer.URL+"/v1", testMP3Bytes)
		if _, err := runtime.Transcribe(context.Background(), asrPayload); err != nil {
			t.Fatalf("generic asr: %v", err)
		}
		if got := path.Load().(string); got != "/v1/audio/transcriptions" {
			t.Fatalf("generic asr path = %q", got)
		}
	})

	t.Run("unknown provider and unsupported model remain typed errors", func(t *testing.T) {
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "missing", Model: "tts-1", Input: "hi",
			Credentials: model.Credential{APIKey: testAPIKey},
		})
		requireErrorKind(t, err, app.ErrorKindUnknownProvider)

		_, err = runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-9.9", Input: "hi",
			Voice:       "zh_male_m191_uranus_bigtts",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9"},
		})
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "Unknown Doubao Speech model") {
			t.Fatalf("message = %q", typed.Message)
		}

		_, err = runtime.Transcribe(context.Background(), app.ASRPayload{
			Provider: "missing", Model: "whisper-1", File: testMP3Bytes,
			Credentials: model.Credential{APIKey: testAPIKey},
		})
		requireErrorKind(t, err, app.ErrorKindUnknownProvider)

		_, err = runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "azure", Model: "gpt-4o-mini-tts", Input: "hi",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9"},
		})
		requireErrorKind(t, err, app.ErrorKindSpeechUnsupported)
	})
}
