package app_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

const doubaoTestVoice = "zh_male_m191_uranus_bigtts"

func doubaoFramesBody(frames ...string) string {
	return strings.Join(frames, "\n")
}

func doubaoSuccessResponse(t *testing.T, audio []byte, textWords int) string {
	t.Helper()
	encoded := base64.StdEncoding.EncodeToString(audio)
	if textWords >= 0 {
		return doubaoFramesBody(
			`{"code":0,"data":"`+encoded+`","message":""}`,
			fmt.Sprintf(`{"code":20000000,"data":null,"message":"ok","usage":{"text_words":%d}}`, textWords),
		)
	}
	return doubaoFramesBody(
		`{"code":0,"data":"`+encoded+`","message":""}`,
		`{"code":20000000,"data":null,"message":"ok"}`,
	)
}

func TestDoubaoTTSOverrideSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-tt-logid", "log-1")
		_, _ = io.WriteString(w, doubaoSuccessResponse(t, []byte{1, 2, 3}, 7))
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := app.TextToSpeechPayload{
		Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "你好", Voice: doubaoTestVoice,
		UserID:      "user_1",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
	}
	result, err := runtime.TextToSpeech(context.Background(), payload)
	if err != nil {
		t.Fatalf("doubao tts: %v", err)
	}
	if captured.method != http.MethodPost || captured.path != "/api/v3/tts/unidirectional" {
		t.Fatalf("request = %s %s", captured.method, captured.path)
	}
	if captured.headers.Get("X-Api-Key") != testAPIKey ||
		captured.headers.Get("X-Api-App-Id") != "" ||
		captured.headers.Get("X-Api-Resource-Id") != "seed-tts-2.0" ||
		captured.headers.Get("X-Control-Require-Usage-Tokens-Return") != "text_words" ||
		captured.headers.Get("X-Api-Request-Id") == "" {
		t.Fatalf("headers = %#v", captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	reqParams := body["req_params"].(map[string]any)
	audioParams := reqParams["audio_params"].(map[string]any)
	if audioParams["format"] != "mp3" || reqParams["speaker"] != doubaoTestVoice || reqParams["text"] != "你好" {
		t.Fatalf("body = %#v", body)
	}
	uid := body["user"].(map[string]any)["uid"].(string)
	if len(uid) != 32 || strings.Contains(uid, "user_1") {
		t.Fatalf("uid = %q", uid)
	}
	if string(result.Audio) != string([]byte{1, 2, 3}) || result.Format != app.TTSFormatMP3 ||
		result.MIME != "audio/mpeg" || result.Usage == nil || *result.Usage.InputCharacters != 7 {
		t.Fatalf("result = %+v usage=%+v", result, result.Usage)
	}
}

func TestDoubaoTTSOverrideLegacyCredentialsAndParams(t *testing.T) {
	t.Run("legacy app id and access token", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, doubaoSuccessResponse(t, []byte{9}, 2))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
			Credentials: model.Credential{AppID: "app-1", AccessToken: "token-1", BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("legacy tts: %v", err)
		}
		if captured.headers.Get("X-Api-Key") != "" ||
			captured.headers.Get("X-Api-App-Id") != "app-1" ||
			captured.headers.Get("X-Api-Access-Key") != "token-1" {
			t.Fatalf("auth headers = %#v", captured.headers)
		}
	})

	t.Run("mapped params, opus, voice default and clone resource", func(t *testing.T) {
		cases := []struct {
			name           string
			mutate         func(*app.TextToSpeechPayload)
			check          func(t *testing.T, captured overrideHTTPCapture, result *app.TextToSpeechResponse)
			wantResourceID string
		}{
			{
				name: "mapped params",
				mutate: func(p *app.TextToSpeechPayload) {
					p.Input = "Hi"
					p.Params = &app.TTSParams{
						Format:     stringPtr("wav"),
						Pitch:      float64Ptr(3),
						SampleRate: intPtr(16000),
						Speed:      float64Ptr(1.5),
						Volume:     float64Ptr(0.5),
					}
				},
				check: func(t *testing.T, captured overrideHTTPCapture, result *app.TextToSpeechResponse) {
					body := overrideJSONMap(t, captured.body)
					req := body["req_params"].(map[string]any)
					audio := req["audio_params"].(map[string]any)
					if audio["format"] != "wav" ||
						overrideNumber(t, audio["sample_rate"]) != 16000 ||
						overrideNumber(t, audio["speech_rate"]) != 50 ||
						overrideNumber(t, audio["loudness_rate"]) != -50 {
						t.Fatalf("audio_params = %#v", audio)
					}
					if req["additions"] != `{"post_process":{"pitch":3}}` {
						t.Fatalf("additions = %#v", req["additions"])
					}
					if result.Format != app.TTSFormatWAV {
						t.Fatalf("format = %q", result.Format)
					}
				},
			},
			{
				name: "opus at 48k",
				mutate: func(p *app.TextToSpeechPayload) {
					p.Params = &app.TTSParams{Format: stringPtr("opus")}
				},
				check: func(t *testing.T, captured overrideHTTPCapture, result *app.TextToSpeechResponse) {
					audio := overrideJSONMap(t, captured.body)["req_params"].(map[string]any)["audio_params"].(map[string]any)
					if audio["format"] != "ogg_opus" || overrideNumber(t, audio["sample_rate"]) != 48000 {
						t.Fatalf("audio_params = %#v", audio)
					}
					if result.Format != app.TTSFormatOpus {
						t.Fatalf("format = %q", result.Format)
					}
				},
			},
			{
				name: "voice default replaced",
				mutate: func(p *app.TextToSpeechPayload) {
					p.Voice = "alloy"
					p.VoiceIsDefault = true
				},
				check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
					req := overrideJSONMap(t, captured.body)["req_params"].(map[string]any)
					if req["speaker"] != "zh_female_vv_uranus_bigtts" {
						t.Fatalf("speaker = %#v", req["speaker"])
					}
				},
			},
			{
				name: "voice clone resource",
				mutate: func(p *app.TextToSpeechPayload) {
					p.Voice = "S_abc123"
				},
				wantResourceID: "seed-icl-2.0",
				check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
					if captured.headers.Get("X-Api-Resource-Id") != "seed-icl-2.0" {
						t.Fatalf("resource = %q", captured.headers.Get("X-Api-Resource-Id"))
					}
				},
			},
			{
				name: "pitch zero omitted",
				mutate: func(p *app.TextToSpeechPayload) {
					p.Params = &app.TTSParams{Pitch: float64Ptr(0)}
				},
				check: func(t *testing.T, captured overrideHTTPCapture, _ *app.TextToSpeechResponse) {
					req := overrideJSONMap(t, captured.body)["req_params"].(map[string]any)
					if _, exists := req["additions"]; exists {
						t.Fatalf("additions should be omitted: %#v", req)
					}
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var captured overrideHTTPCapture
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					captured = captureOverrideHTTP(r)
					_, _ = io.WriteString(w, doubaoSuccessResponse(t, []byte{7}, 5))
				}))
				defer server.Close()
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				payload := app.TextToSpeechPayload{
					Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				}
				if tc.mutate != nil {
					tc.mutate(&payload)
				}
				result, err := runtime.TextToSpeech(context.Background(), payload)
				if err != nil {
					t.Fatalf("tts: %v", err)
				}
				tc.check(t, captured, result)
			})
		}
	})

	t.Run("back-to-back frames and usage fallback", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w,
				`{"code":0,"data":"AQI="}`+`{"code":0,"data":"Aw=="}`+`{"code":20000000}`,
			)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		result, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "你好呀", Voice: doubaoTestVoice,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		if err != nil {
			t.Fatalf("tts: %v", err)
		}
		if string(result.Audio) != string([]byte{1, 2, 3}) {
			t.Fatalf("audio = %v", result.Audio)
		}
		if result.Usage == nil || *result.Usage.InputCharacters != 3 {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})
}

func TestDoubaoTTSOverrideValidationErrors(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	base := func() app.TextToSpeechPayload {
		return app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		}
	}
	cases := []struct {
		name     string
		mutate   func(*app.TextToSpeechPayload)
		kind     app.ErrorKind
		contains string
	}{
		{
			name: "opus at wrong rate",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Format: stringPtr("opus"), SampleRate: intPtr(24000)}
			},
			kind: app.ErrorKindInvalidInput, contains: "only produced at 48000 Hz",
		},
		{
			name: "unsupported format", mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Format: stringPtr("aac")}
			},
			kind: app.ErrorKindInvalidInput, contains: "params.format must be one of",
		},
		{
			name: "empty voice", mutate: func(p *app.TextToSpeechPayload) { p.Voice = " " },
			kind: app.ErrorKindInvalidInput, contains: "requires a voice id",
		},
		{
			name: "empty input", mutate: func(p *app.TextToSpeechPayload) { p.Input = "  " },
			kind: app.ErrorKindInvalidInput, contains: "input is empty",
		},
		{
			name: "input too long", mutate: func(p *app.TextToSpeechPayload) {
				p.Input = strings.Repeat("a", 4097)
			},
			kind: app.ErrorKindInvalidInput, contains: "the limit is 4096",
		},
		{
			name: "unknown model", mutate: func(p *app.TextToSpeechPayload) { p.Model = "seed-tts-9.9" },
			kind: app.ErrorKindInvalidInput, contains: "Unknown Doubao Speech model",
		},
		{
			name: "card validation", mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Speed: float64Ptr(100)}
			},
			kind: app.ErrorKindInvalidInput, contains: "params.speed",
		},
		{
			name: "missing credentials", mutate: func(p *app.TextToSpeechPayload) {
				p.Credentials = model.Credential{BaseURL: server.URL}
			},
			kind: app.ErrorKindCredentialsMissing, contains: "Doubao Speech needs an API Key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := base()
			tc.mutate(&payload)
			_, err := runtime.TextToSpeech(context.Background(), payload)
			typed := requireErrorKind(t, err, tc.kind)
			if !strings.Contains(typed.Message, tc.contains) {
				t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("server hit %d times", hits.Load())
	}
}

func TestDoubaoTTSOverrideErrorMapping(t *testing.T) {
	t.Run("HTTP status frames", func(t *testing.T) {
		cases := []struct {
			name      string
			status    int
			frame     string
			errorType string
			contains  string
		}{
			{"invalid key", 401, `{"code":45000010,"message":"invalid api key"}`, "invalid_api_key", "invalid api key"},
			{"grant not found", 403, `{"code":45000000,"message":"requested grant not found"}`, "invalid_api_key", "grant not found"},
			{"speaker permission", 403, `{"code":45000000,"message":"speaker permission denied: access denied"}`, "permission_denied", "permission denied"},
			{"rate concurrency", 429, `{"code":45000000,"message":"quota exceeded for types: concurrency"}`, "rate_limit_exceeded", "concurrency"},
			{"quota", 403, `{"code":45000000,"message":"quota exceeded for types: tts_lifetime"}`, "insufficient_quota", "quota exceeded"},
			{"biz", 500, `{"code":55000000,"message":"internal error"}`, "provider_biz_error", "internal error"},
			{"speaker mismatch", 400, `{"code":55000000,"message":"resource ID is mismatched with speaker"}`, "provider_biz_error", "does not belong to this model version"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("x-tt-logid", "log-1")
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.frame)
				}))
				defer server.Close()
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
					Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				})
				typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
				if string(typed.ErrorType) != tc.errorType || typed.StatusCode != tc.status ||
					typed.RequestID != "log-1" || !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
	})

	t.Run("non-JSON HTTP error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "Unauthorized")
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.Message != "Doubao Speech API error (401): Unauthorized" ||
			typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("200 stream errors", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			kind     app.ErrorKind
			contains string
		}{
			{
				name: "error frame",
				body: doubaoFramesBody(
					`{"code":0,"data":"AQ=="}`,
					`{"code":45002001,"message":"no valid text"}`,
				),
				kind: app.ErrorKindUpstreamBiz, contains: "no valid text",
			},
			{
				name: "cut before final", body: `{"code":0,"data":"AQ=="}`,
				kind: app.ErrorKindSpeechResponseInvalid, contains: "ended before the synthesis finished",
			},
			{
				name: "done without audio", body: `{"code":20000000,"message":"ok"}`,
				kind: app.ErrorKindSpeechResponseInvalid, contains: "returned empty audio",
			},
			{
				name: "unreadable frame", body: "not json",
				kind: app.ErrorKindSpeechResponseInvalid, contains: "unreadable response frame",
			},
			{
				name: "braces inside error message",
				body: `{"code":0,"data":"AQ=="}{"code":45000001,"message":"bad req_params}{\"x\":1}"}`,
				kind: app.ErrorKindUpstreamBiz, contains: `bad req_params}{"x":1}`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.WriteString(w, tc.body)
				}))
				defer server.Close()
				runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
				_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
					Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
					Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
				})
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("secret redaction in upstream error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"code":45000010,"message":"invalid key `+testAPIKey+`"}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "doubaospeech", Model: "seed-tts-2.0", Input: "Hi", Voice: doubaoTestVoice,
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		})
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "body", string(typed.Body))
	})
}
