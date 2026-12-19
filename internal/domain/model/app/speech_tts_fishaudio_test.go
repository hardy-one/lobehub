package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

const fishAudioTestVoice = "0123456789abcdef0123456789abcdef"

func fishAudioPayload(baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider: "fishaudio", Model: "s2.1-pro", Input: "Hi", Voice: fishAudioTestVoice,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestFishAudioTTSOverrideSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "audio/opus")
		_, _ = w.Write([]byte("opus-bytes"))
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := fishAudioPayload(server.URL + "/v1/")
	payload.Input = "你好"
	payload.Params = &app.TTSParams{
		Format:       stringPtr("opus"),
		Instructions: stringPtr("whisper softly"),
		SampleRate:   intPtr(48000),
		Speed:        float64Ptr(1.5),
	}
	payload.ExtraHeaders = map[string]string{"X-Trace": "t1"}
	result, err := runtime.TextToSpeech(context.Background(), payload)
	if err != nil {
		t.Fatalf("fish tts: %v", err)
	}
	if captured.path != "/v1/tts" || captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
		captured.headers.Get("model") != "s2.1-pro" ||
		captured.headers.Get("Content-Type") != "application/json" ||
		captured.headers.Get("X-Trace") != "t1" {
		t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	prosody := body["prosody"].(map[string]any)
	if body["format"] != "opus" || body["text"] != "[whisper softly] 你好" ||
		body["reference_id"] != fishAudioTestVoice ||
		overrideNumber(t, body["sample_rate"]) != 48000 ||
		overrideNumber(t, prosody["speed"]) != 1.5 {
		t.Fatalf("body = %#v", body)
	}
	if string(result.Audio) != "opus-bytes" || result.Format != app.TTSFormatOpus ||
		result.Usage == nil || *result.Usage.InputCharacters != 23 {
		t.Fatalf("result = %+v usage=%+v", result, result.Usage)
	}
}

func TestFishAudioTTSOverrideVoiceDefaultsAndRequestModel(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*app.TextToSpeechPayload)
		check  func(t *testing.T, captured overrideHTTPCapture, result *app.TextToSpeechResponse)
	}{
		{
			name:   "default voice omits reference_id",
			mutate: func(p *app.TextToSpeechPayload) { p.Voice = "default" },
			check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
				body := overrideJSONMap(t, captured.body)
				if _, exists := body["reference_id"]; exists {
					t.Fatalf("reference_id should be omitted: %#v", body)
				}
			},
		},
		{
			name: "service default replaced by fish default",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Voice = "alloy"
				p.VoiceIsDefault = true
			},
			check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
				body := overrideJSONMap(t, captured.body)
				if _, exists := body["reference_id"]; exists {
					t.Fatalf("reference_id should be omitted: %#v", body)
				}
			},
		},
		{
			name:   "card default reference id kept",
			mutate: func(p *app.TextToSpeechPayload) { p.VoiceIsDefault = true },
			check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
				body := overrideJSONMap(t, captured.body)
				if body["reference_id"] != fishAudioTestVoice {
					t.Fatalf("reference_id = %#v", body["reference_id"])
				}
			},
		},
		{
			name: "legacy speed and request model alias",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Model = "fish-pro"
				p.RequestModel = "s2.1-pro"
				p.Speed = float64Ptr(0.8)
			},
			check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
				if captured.headers.Get("model") != "s2.1-pro" {
					t.Fatalf("model header = %q", captured.headers.Get("model"))
				}
				body := overrideJSONMap(t, captured.body)
				prosody := body["prosody"].(map[string]any)
				if overrideNumber(t, prosody["speed"]) != 0.8 || body["format"] != "mp3" {
					t.Fatalf("body = %#v", body)
				}
			},
		},
		{
			name: "brackets in direction do not close it early",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Instructions: stringPtr(" [loud]  then ")}
			},
			check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
				body := overrideJSONMap(t, captured.body)
				if body["text"] != "[loud then] Hi" {
					t.Fatalf("text = %#v", body["text"])
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = w.Write([]byte("audio"))
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := fishAudioPayload(server.URL)
			tc.mutate(&payload)
			result, err := runtime.TextToSpeech(context.Background(), payload)
			if err != nil {
				t.Fatalf("tts: %v", err)
			}
			tc.check(t, captured, result)
		})
	}
}

func TestFishAudioTTSOverrideValidationErrors(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	cases := []struct {
		name     string
		mutate   func(*app.TextToSpeechPayload)
		contains string
	}{
		{
			name: "unknown model", mutate: func(p *app.TextToSpeechPayload) { p.Model = "s3-ultra" },
			contains: "Unknown Fish Audio model",
		},
		{
			name: "unsupported format", mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Format: stringPtr("aac")}
			},
			contains: "params.format must be one of",
		},
		{
			name: "instructions on s1", mutate: func(p *app.TextToSpeechPayload) {
				p.Model = "s1"
				p.Params = &app.TTSParams{Instructions: stringPtr("x")}
			},
			contains: "params.instructions not supported by this model",
		},
		{
			name: "empty input", mutate: func(p *app.TextToSpeechPayload) { p.Input = "   " },
			contains: "input is empty",
		},
		{
			name: "invalid voice id", mutate: func(p *app.TextToSpeechPayload) { p.Voice = "not_a_real_voice_xyz" },
			contains: "is not a Fish Audio voice id",
		},
		{
			name: "opus wrong sample rate", mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Format: stringPtr("opus"), SampleRate: intPtr(44100)}
			},
			contains: "does not support a 44100 Hz sample rate",
		},
		{
			name: "mp3 wrong sample rate", mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Format: stringPtr("mp3"), SampleRate: intPtr(16000)}
			},
			contains: "does not support a 16000 Hz sample rate",
		},
		{
			name: "input too long", mutate: func(p *app.TextToSpeechPayload) {
				p.Input = strings.Repeat("a", 4097)
			},
			contains: "the limit is 4096",
		},
		{
			name: "mapped alias schema validation", mutate: func(p *app.TextToSpeechPayload) {
				p.Model = "free"
				p.RequestModel = "s2.1-pro-free"
				p.Params = &app.TTSParams{Speed: float64Ptr(3)}
			},
			contains: "params.speed",
		},
		{
			name: "missing credentials", mutate: func(p *app.TextToSpeechPayload) {
				p.Credentials = model.Credential{BaseURL: server.URL}
			},
			contains: "API key is missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := fishAudioPayload(server.URL)
			tc.mutate(&payload)
			kind := app.ErrorKindInvalidInput
			if tc.name == "missing credentials" {
				kind = app.ErrorKindCredentialsMissing
			}
			_, err := runtime.TextToSpeech(context.Background(), payload)
			typed := requireErrorKind(t, err, kind)
			if !strings.Contains(typed.Message, tc.contains) {
				t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("server hit %d times", hits.Load())
	}
}

func TestFishAudioTTSOverrideErrorMapping(t *testing.T) {
	t.Run("HTTP status mapping", func(t *testing.T) {
		cases := []struct {
			status    int
			errorType string
		}{
			{401, "invalid_api_key"},
			{402, "insufficient_quota"},
			{403, "permission_denied"},
			{429, "rate_limit_exceeded"},
			{500, "provider_biz_error"},
		}
		for _, tc := range cases {
			t.Run(http.StatusText(tc.status), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, `{"message":"nope","status":`+itoa(tc.status)+`}`)
				}))
				defer server.Close()
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				_, err := runtime.TextToSpeech(context.Background(), fishAudioPayload(server.URL))
				typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
				if string(typed.ErrorType) != tc.errorType || typed.StatusCode != tc.status ||
					typed.Message != "Fish Audio API error ("+itoa(tc.status)+"): nope" {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
	})

	t.Run("rejected voice hint only when reference id sent", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"Reference not found"}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), fishAudioPayload(server.URL))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if !strings.Contains(typed.Message, "Check the voice id") {
			t.Fatalf("message = %q", typed.Message)
		}
		payload := fishAudioPayload(server.URL)
		payload.Voice = "default"
		_, err = runtime.TextToSpeech(context.Background(), payload)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if strings.Contains(typed.Message, "Check the voice id") {
			t.Fatalf("unexpected hint: %q", typed.Message)
		}
	})

	t.Run("plain text edge error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "upstream overloaded")
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), fishAudioPayload(server.URL))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.Message != "Fish Audio API error (503): upstream overloaded" {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("empty 200 and JSON 200", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), fishAudioPayload(server.URL))
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "Fish Audio returned empty audio") {
			t.Fatalf("message = %q", typed.Message)
		}

		jsonServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"message":"queue full"}`)
		}))
		defer jsonServer.Close()
		_, err = runtime.TextToSpeech(context.Background(), fishAudioPayload(jsonServer.URL))
		typed = requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if typed.Message != "Fish Audio returned no audio: queue full" {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func itoa(value int) string {
	return strconv.Itoa(value)
}
