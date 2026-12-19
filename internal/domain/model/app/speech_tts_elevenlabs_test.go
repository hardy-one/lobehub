package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

const elevenLabsTestVoice = "OZ0L6eISlOejga3XjDFt"

func elevenLabsPayload(baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider: "elevenlabs", Model: "eleven_multilingual_v2", Input: "Hello world",
		Voice:       elevenLabsTestVoice,
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestElevenLabsTTSOverrideSuccessAndRequestShape(t *testing.T) {
	app.ClearElevenLabsFallbackVoices()
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("request-id", "req-1")
		_, _ = w.Write(testMP3Bytes)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := elevenLabsPayload(server.URL + "/v1/")
	payload.Input = "你好，世界"
	payload.Voice = "custom/voice id"
	payload.Params = &app.TTSParams{Format: stringPtr("opus"), Speed: float64Ptr(1.05)}
	payload.ExtraHeaders = map[string]string{"X-Trace": "t1"}
	result, err := runtime.TextToSpeech(context.Background(), payload)
	if err != nil {
		t.Fatalf("elevenlabs tts: %v", err)
	}
	if captured.path != "/v1/text-to-speech/custom%2Fvoice%20id" &&
		captured.requestURI != "/v1/text-to-speech/custom%2Fvoice%20id?output_format=opus_48000_128" {
		t.Fatalf("request = %s", captured.requestURI)
	}
	if captured.rawQuery != "output_format=opus_48000_128" {
		t.Fatalf("query = %q", captured.rawQuery)
	}
	if captured.headers.Get("xi-api-key") != testAPIKey ||
		captured.headers.Get("Authorization") != "" ||
		captured.headers.Get("Content-Type") != "application/json" ||
		captured.headers.Get("Accept") != "audio/*" ||
		captured.headers.Get("X-Trace") != "t1" {
		t.Fatalf("headers = %#v", captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	settings := body["voice_settings"].(map[string]any)
	if body["model_id"] != "eleven_multilingual_v2" || body["text"] != "你好，世界" ||
		overrideNumber(t, settings["speed"]) != 1.05 {
		t.Fatalf("body = %#v", body)
	}
	if string(result.Audio) != string(testMP3Bytes) || result.Format != app.TTSFormatOpus ||
		result.Usage == nil || *result.Usage.InputCharacters != 5 {
		t.Fatalf("result = %+v usage=%+v", result, result.Usage)
	}
}

func TestElevenLabsTTSOverrideFormatMappingAndAliases(t *testing.T) {
	app.ClearElevenLabsFallbackVoices()
	cases := []struct {
		name       string
		format     string
		sampleRate int
		wantQuery  string
		wantFormat app.TTSAudioFormat
	}{
		{"mp3 default", "", 0, "output_format=mp3_44100_128", app.TTSFormatMP3},
		{"mp3 22050", "mp3", 22050, "output_format=mp3_22050_32", app.TTSFormatMP3},
		{"opus", "opus", 0, "output_format=opus_48000_128", app.TTSFormatOpus},
		{"pcm 16000", "pcm", 16000, "output_format=pcm_16000", app.TTSFormatPCM},
		{"wav unknown rate falls back", "wav", 12345, "output_format=wav_44100", app.TTSFormatWAV},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = w.Write(testMP3Bytes)
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := elevenLabsPayload(server.URL)
			if tc.format != "" {
				params := &app.TTSParams{Format: stringPtr(tc.format)}
				if tc.sampleRate != 0 {
					params.SampleRate = intPtr(tc.sampleRate)
				}
				payload.Params = params
			}
			result, err := runtime.TextToSpeech(context.Background(), payload)
			if err != nil {
				t.Fatalf("tts: %v", err)
			}
			if captured.rawQuery != tc.wantQuery || result.Format != tc.wantFormat {
				t.Fatalf("query=%q format=%q", captured.rawQuery, result.Format)
			}
		})
	}

	t.Run("routed alias replaces service-filled default voice", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = w.Write(testMP3Bytes)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := elevenLabsPayload(server.URL)
		payload.Model = "my-speech"
		payload.RequestModel = "eleven_flash_v2_5"
		payload.Voice = "alloy"
		payload.VoiceIsDefault = true
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("tts: %v", err)
		}
		if captured.path != "/v1/text-to-speech/CwhRBWXzGAHq8TQ4Fs17" {
			t.Fatalf("path = %q", captured.path)
		}
		if overrideJSONMap(t, captured.body)["model_id"] != "eleven_flash_v2_5" {
			t.Fatalf("body = %s", captured.body)
		}
	})

	t.Run("explicit non-catalog voice kept", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = w.Write(testMP3Bytes)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := elevenLabsPayload(server.URL)
		payload.Voice = "my-clone"
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("tts: %v", err)
		}
		if captured.path != "/v1/text-to-speech/my-clone" {
			t.Fatalf("path = %q", captured.path)
		}
	})

	t.Run("input cap and unsupported format reject before request", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := elevenLabsPayload(server.URL)
		payload.Input = strings.Repeat("字", 4097)
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "the limit is 4096") {
			t.Fatalf("message = %q", typed.Message)
		}
		payload = elevenLabsPayload(server.URL)
		payload.Params = &app.TTSParams{Format: stringPtr("aac")}
		_, err = runtime.TextToSpeech(context.Background(), payload)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, `does not support the "aac" format`) {
			t.Fatalf("message = %q", typed.Message)
		}
		if hits.Load() != 0 {
			t.Fatalf("server hit %d times", hits.Load())
		}
	})
}

func TestElevenLabsTTSOverrideDefaultVoiceFallback(t *testing.T) {
	defaultPayload := func(baseURL, key string) app.TextToSpeechPayload {
		return app.TextToSpeechPayload{
			Provider: "elevenlabs", Model: "eleven_flash_v2_5", Input: "Hello",
			Voice:          "CwhRBWXzGAHq8TQ4Fs17",
			VoiceIsDefault: true,
			Credentials:    model.Credential{APIKey: key, BaseURL: baseURL},
		}
	}
	t.Run("retries with account voice and caches it", func(t *testing.T) {
		app.ClearElevenLabsFallbackVoices()
		var requests []overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured := captureOverrideHTTP(r)
			requests = append(requests, captured)
			switch captured.path {
			case "/v1/text-to-speech/CwhRBWXzGAHq8TQ4Fs17":
				if len(requests) == 1 {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"detail":{"message":"Voice not found","status":"voice_not_found"}}`)
					return
				}
				_, _ = w.Write(testMP3Bytes)
			case "/v2/voices":
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"voices":[{"voice_id":"CwhRBWXzGAHq8TQ4Fs17","is_owner":true},{"voice_id":"pvc-1","is_owner":true}]}`)
			case "/v1/text-to-speech/pvc-1":
				_, _ = w.Write(testMP3Bytes)
			default:
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := defaultPayload(server.URL, testAPIKey)
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("fallback tts: %v", err)
		}
		if len(requests) != 3 || requests[1].path != "/v2/voices" ||
			requests[1].rawQuery != "voice_type=personal&page_size=2" ||
			requests[1].headers.Get("xi-api-key") != testAPIKey ||
			requests[2].path != "/v1/text-to-speech/pvc-1" {
			t.Fatalf("requests = %#v", requests)
		}
		requests = nil
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("cached tts: %v", err)
		}
		if len(requests) != 1 || requests[0].path != "/v1/text-to-speech/pvc-1" {
			t.Fatalf("cached requests = %#v", requests)
		}
	})

	t.Run("premade fallback after personal is empty", func(t *testing.T) {
		app.ClearElevenLabsFallbackVoices()
		var requests []overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured := captureOverrideHTTP(r)
			requests = append(requests, captured)
			switch captured.path {
			case "/v1/text-to-speech/CwhRBWXzGAHq8TQ4Fs17":
				if len(requests) == 1 {
					w.WriteHeader(http.StatusPaymentRequired)
					_, _ = io.WriteString(w, `{"detail":{"message":"Free users cannot use library voices via the API.","status":"payment_required"}}`)
					return
				}
				_, _ = w.Write(testMP3Bytes)
			case "/v2/voices":
				w.Header().Set("Content-Type", "application/json")
				if captured.rawQuery == "voice_type=personal&page_size=2" {
					_, _ = io.WriteString(w, `{"voices":[{"voice_id":"library-1","is_owner":false}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"voices":[{"voice_id":"premade-1"}]}`)
			case "/v1/text-to-speech/premade-1":
				_, _ = w.Write(testMP3Bytes)
			default:
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		if _, err := runtime.TextToSpeech(context.Background(), defaultPayload(server.URL, testAPIKey)); err != nil {
			t.Fatalf("fallback tts: %v", err)
		}
		if len(requests) != 4 ||
			requests[2].rawQuery != "category=premade&page_size=2" ||
			requests[3].path != "/v1/text-to-speech/premade-1" {
			t.Fatalf("requests = %#v", requests)
		}
	})

	t.Run("no account voice returns hint", func(t *testing.T) {
		app.ClearElevenLabsFallbackVoices()
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if r.URL.Path == "/v2/voices" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"detail":{"message":"missing voices_read","status":"missing_permissions"}}`)
				return
			}
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = io.WriteString(w, `{"detail":{"message":"Free users cannot use library voices via the API.","status":"payment_required"}}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), defaultPayload(server.URL, testAPIKey))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "insufficient_quota" ||
			!strings.Contains(typed.Message, "no usable voice was found in it") {
			t.Fatalf("error = %+v", typed)
		}
		if hits.Load() != 2 {
			t.Fatalf("hits = %d", hits.Load())
		}
	})

	t.Run("quota error does not fall back", func(t *testing.T) {
		app.ClearElevenLabsFallbackVoices()
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = io.WriteString(w, `{"detail":{"code":"insufficient_credits","message":"You have run out of credits.","status":"payment_required"}}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), defaultPayload(server.URL, testAPIKey))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "insufficient_quota" || hits.Load() != 1 ||
			typed.Message != "ElevenLabs API error (402): You have run out of credits." {
			t.Fatalf("error = %+v hits=%d", typed, hits.Load())
		}
	})

	t.Run("explicit default voice does not fall back", func(t *testing.T) {
		app.ClearElevenLabsFallbackVoices()
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = io.WriteString(w, `{"detail":{"message":"Free users cannot use library voices via the API.","status":"payment_required"}}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := defaultPayload(server.URL, testAPIKey)
		payload.VoiceIsDefault = false
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "insufficient_quota" || hits.Load() != 1 {
			t.Fatalf("error = %+v hits=%d", typed, hits.Load())
		}
	})
}

func TestElevenLabsTTSOverrideErrorMapping(t *testing.T) {
	app.ClearElevenLabsFallbackVoices()
	cases := []struct {
		name      string
		status    int
		body      string
		errorType string
		contains  string
	}{
		{
			name: "401 invalid key", status: 401,
			body:      `{"detail":{"message":"Invalid API key","status":"invalid_api_key"}}`,
			errorType: "invalid_api_key", contains: "ElevenLabs API error (401): Invalid API key",
		},
		{
			name: "401 quota code", status: 401,
			body:      `{"detail":{"message":"This request exceeds your quota of 10000.","status":"quota_exceeded"}}`,
			errorType: "insufficient_quota", contains: "exceeds your quota",
		},
		{
			name: "422 validation array", status: 422,
			body:      `{"detail":[{"loc":["body","text"],"msg":"field required"}]}`,
			errorType: "provider_biz_error", contains: "body.text: field required",
		},
		{
			name: "429 rate limit", status: 429,
			body:      `{"detail":{"message":"Too many requests","status":"rate_limit_exceeded"}}`,
			errorType: "rate_limit_exceeded", contains: "Too many requests",
		},
		{
			name: "403 permission", status: 403,
			body:      `{"detail":{"message":"missing permission","status":"missing_permissions"}}`,
			errorType: "permission_denied", contains: "missing permission",
		},
		{
			name: "402 generic quota", status: 402,
			body:      `{"detail":{"message":"Payment required"}}`,
			errorType: "insufficient_quota", contains: "Payment required",
		},
		{
			name: "402 paid voice hint", status: 402,
			body:      `{"detail":{"message":"Free users cannot use library voices via the API.","status":"payment_required"}}`,
			errorType: "insufficient_quota", contains: "Free-tier ElevenLabs keys cannot use Voice Library voices",
		},
		{
			name: "plain text 503", status: 503,
			body:      "upstream down",
			errorType: "provider_biz_error", contains: "ElevenLabs API error (503): upstream down",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("request-id", "req-1")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			_, err := runtime.TextToSpeech(context.Background(), elevenLabsPayload(server.URL))
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			if string(typed.ErrorType) != tc.errorType || typed.StatusCode != tc.status ||
				!strings.Contains(typed.Message, tc.contains) {
				t.Fatalf("error = %+v", typed)
			}
		})
	}

	t.Run("empty 200 audio", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), elevenLabsPayload(server.URL))
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "ElevenLabs returned empty audio") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("missing credentials and missing voice", func(t *testing.T) {
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := elevenLabsPayload("http://127.0.0.1:9")
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err := runtime.TextToSpeech(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		payload = elevenLabsPayload("http://127.0.0.1:9")
		payload.Voice = ""
		_, err = runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "requires a voice id") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}
