package app_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func xiaomiTTSPayload(baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider: "xiaomimimo", Model: "mimo-v2.5-tts", Input: "你好", Voice: "Chloe",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func xiaomiTTSResponse(audio []byte) string {
	return `{"choices":[{"message":{"role":"assistant","audio":{"data":"` +
		base64.StdEncoding.EncodeToString(audio) + `"}}}]}`
}

func xiaomiASRPayload(baseURL string, audio []byte) app.ASRPayload {
	return app.ASRPayload{
		Provider: "xiaomimimo", Model: "mimo-v2.5-asr", File: audio, FileName: "speech.wav",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestXiaomiMiMoTTSSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, xiaomiTTSResponse([]byte("wav-bytes")))
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := xiaomiTTSPayload(server.URL + "/v1/")
	payload.ExtraHeaders = map[string]string{"X-Test": "1"}
	result, err := runtime.TextToSpeech(context.Background(), payload)
	if err != nil {
		t.Fatalf("xiaomi tts: %v", err)
	}
	if captured.path != "/v1/chat/completions" ||
		captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
		captured.headers.Get("Content-Type") != "application/json" ||
		captured.headers.Get("X-Test") != "1" {
		t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	audio := body["audio"].(map[string]any)
	messages := body["messages"].([]any)
	if body["model"] != "mimo-v2.5-tts" || body["stream"] != false ||
		audio["format"] != "wav" || audio["voice"] != "Chloe" ||
		len(messages) != 1 ||
		messages[0].(map[string]any)["role"] != "assistant" ||
		messages[0].(map[string]any)["content"] != "你好" {
		t.Fatalf("body = %#v", body)
	}
	if string(result.Audio) != "wav-bytes" || result.Format != app.TTSFormatWAV ||
		result.MIME != "audio/wav" || result.Usage != nil {
		t.Fatalf("result = %+v", result)
	}
}

func TestXiaomiMiMoTTSSpecialBranches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*app.TextToSpeechPayload)
		check  func(t *testing.T, captured overrideHTTPCapture)
	}{
		{
			name: "style instruction adds user message and trims",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Params = &app.TTSParams{Instructions: stringPtr("  语速稍快  ")}
				p.Voice = "Mia"
			},
			check: func(t *testing.T, captured overrideHTTPCapture) {
				body := overrideJSONMap(t, captured.body)
				messages := body["messages"].([]any)
				if len(messages) != 2 ||
					messages[0].(map[string]any)["role"] != "user" ||
					messages[0].(map[string]any)["content"] != "语速稍快" ||
					messages[1].(map[string]any)["role"] != "assistant" {
					t.Fatalf("messages = %#v", messages)
				}
				audio := body["audio"].(map[string]any)
				if audio["voice"] != "Mia" {
					t.Fatalf("audio = %#v", audio)
				}
			},
		},
		{
			name:   "default voice fallback",
			mutate: func(p *app.TextToSpeechPayload) { p.Voice = "" },
			check: func(t *testing.T, captured overrideHTTPCapture) {
				audio := overrideJSONMap(t, captured.body)["audio"].(map[string]any)
				if audio["voice"] != "mimo_default" {
					t.Fatalf("audio = %#v", audio)
				}
			},
		},
		{
			name: "voice design uses style as user message and omits voice",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Model = "mimo-v2.5-tts-voicedesign"
				p.Input = "晚安"
				p.Voice = "alloy"
				p.Params = &app.TTSParams{Instructions: stringPtr("温柔治愈的年轻女声")}
			},
			check: func(t *testing.T, captured overrideHTTPCapture) {
				body := overrideJSONMap(t, captured.body)
				audio := body["audio"].(map[string]any)
				if _, exists := audio["voice"]; exists {
					t.Fatalf("voice should be omitted: %#v", audio)
				}
				messages := body["messages"].([]any)
				if len(messages) != 2 ||
					messages[0].(map[string]any)["content"] != "温柔治愈的年轻女声" ||
					messages[1].(map[string]any)["content"] != "晚安" {
					t.Fatalf("messages = %#v", messages)
				}
			},
		},
		{
			name: "voice clone passes data url",
			mutate: func(p *app.TextToSpeechPayload) {
				p.Model = "mimo-v2.5-tts-voiceclone"
				p.Voice = "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString([]byte("sample"))
			},
			check: func(t *testing.T, captured overrideHTTPCapture) {
				body := overrideJSONMap(t, captured.body)
				audio := body["audio"].(map[string]any)
				if !strings.HasPrefix(audio["voice"].(string), "data:audio/mpeg;base64,") {
					t.Fatalf("audio = %#v", audio)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, xiaomiTTSResponse([]byte("wav")))
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := xiaomiTTSPayload(server.URL)
			tc.mutate(&payload)
			if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
				t.Fatalf("tts: %v", err)
			}
			tc.check(t, captured)
		})
	}

	t.Run("voice design without description rejects", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := xiaomiTTSPayload(server.URL)
		payload.Model = "mimo-v2.5-tts-voicedesign"
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "derives its voice from a text description") {
			t.Fatalf("message = %q", typed.Message)
		}
		if hits.Load() != 0 {
			t.Fatalf("server hit %d", hits.Load())
		}
	})

	t.Run("voice clone validates data url and sample size", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = io.WriteString(w, xiaomiTTSResponse([]byte("wav")))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := xiaomiTTSPayload(server.URL)
		payload.Model = "mimo-v2.5-tts-voiceclone"
		payload.Voice = "alloy"
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "needs a wav or mp3 sample as the voice") {
			t.Fatalf("message = %q", typed.Message)
		}
		// Exact limit accepted.
		const maxBase64 = 10 * 1024 * 1024
		payload.Voice = "data:audio/wav;base64," + strings.Repeat("A", maxBase64)
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("exact sample size rejected: %v", err)
		}
		// Four bytes past the base64 limit rejected before the API.
		payload.Voice = "data:audio/wav;base64," + strings.Repeat("A", maxBase64+4)
		_, err = runtime.TextToSpeech(context.Background(), payload)
		typed = requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "at most 10 MB of base64 audio per voice-clone sample") {
			t.Fatalf("message = %q", typed.Message)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d", hits.Load())
		}
	})
}

func TestXiaomiMiMoTTSErrors(t *testing.T) {
	t.Run("missing audio and upstream error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"no audio"}}]}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.TextToSpeech(context.Background(), xiaomiTTSPayload(server.URL))
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if typed.Message != "MiMo returned no audio for this synthesis request." {
			t.Fatalf("message = %q", typed.Message)
		}

		errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid API Key","type":"invalid_key","code":"invalid_key"}}`)
		}))
		defer errServer.Close()
		_, err = runtime.TextToSpeech(context.Background(), xiaomiTTSPayload(errServer.URL))
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "invalid_api_key" ||
			!strings.Contains(typed.Message, "Invalid API Key") {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := xiaomiTTSPayload("http://127.0.0.1:9")
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err := runtime.TextToSpeech(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	})
}

func TestXiaomiMiMoASRSuccessAndSpecialBranches(t *testing.T) {
	audio := []byte("RIFF\x24\x00\x00\x00WAVEfmt test-wav-audio")
	t.Run("wav data URL and language pin", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"  你好世界  "}}]}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := xiaomiASRPayload(server.URL+"/v1", audio)
		payload.Language = "zh-CN"
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("xiaomi asr: %v", err)
		}
		if captured.path != "/v1/chat/completions" ||
			captured.headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
		}
		body := overrideJSONMap(t, captured.body)
		asrOptions := body["asr_options"].(map[string]any)
		messages := body["messages"].([]any)
		content := messages[0].(map[string]any)["content"].([]any)
		part := content[0].(map[string]any)
		inputAudio := part["input_audio"].(map[string]any)
		wantData := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(audio)
		if body["model"] != "mimo-v2.5-asr" || body["stream"] != false ||
			asrOptions["language"] != "zh" ||
			part["type"] != "input_audio" ||
			inputAudio["data"] != wantData {
			t.Fatalf("body = %#v", body)
		}
		if result.Text != "你好世界" {
			t.Fatalf("text = %q", result.Text)
		}
	})

	t.Run("language fallback and multipart content", func(t *testing.T) {
		for _, tc := range []struct {
			language string
			want     string
		}{{"", "auto"}, {"fr", "auto"}, {"en-US", "en"}, {"auto", "auto"}} {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, `{"choices":[{"message":{"content":[{"text":"你好"},{"text":"，世界"}]}}]}`)
			}))
			payload := xiaomiASRPayload(server.URL, audio)
			payload.Language = tc.language
			result, err := newEmbeddedSpeechRuntime(t, app.SpeechOptions{}).Transcribe(context.Background(), payload)
			server.Close()
			if err != nil {
				t.Fatalf("language %q: %v", tc.language, err)
			}
			body := overrideJSONMap(t, captured.body)
			if body["asr_options"].(map[string]any)["language"] != tc.want || result.Text != "你好，世界" {
				t.Fatalf("language %q body=%#v text=%q", tc.language, body, result.Text)
			}
		}
	})
}

func TestXiaomiMiMoASRErrorsAndLimits(t *testing.T) {
	t.Run("unsupported audio type rejects before request", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := xiaomiASRPayload(server.URL, []byte("audio-bytes"))
		payload.FileName = "speech.m4a"
		payload.ContentType = "audio/m4a"
		_, err := runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "accepts wav and mp3 audio only") {
			t.Fatalf("message = %q", typed.Message)
		}
		if hits.Load() != 0 {
			t.Fatalf("server hit %d", hits.Load())
		}
	})

	t.Run("empty transcript", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":""}}]}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.Transcribe(context.Background(), xiaomiASRPayload(server.URL, []byte("RIFF$\x00\x00\x00WAVEfmt")))
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if typed.Message != "MiMo returned an empty transcript for this audio." {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("base64 input size limit", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		raw := make([]byte, 7864321)
		copy(raw, []byte("RIFF\x24\x00\x00\x00WAVEfmt"))
		payload := xiaomiASRPayload(server.URL, raw)
		_, err := runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "at most 10 MB of base64 audio per recognition input") {
			t.Fatalf("message = %q", typed.Message)
		}
		if hits.Load() != 0 {
			t.Fatalf("server hit %d", hits.Load())
		}
	})

	t.Run("upstream error and missing credentials", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid API Key","type":"invalid_key","code":"invalid_key"}}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.Transcribe(context.Background(), xiaomiASRPayload(server.URL, []byte("RIFF$\x00\x00\x00WAVEfmt")))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "invalid_api_key" {
			t.Fatalf("error = %+v", typed)
		}
		payload := xiaomiASRPayload("http://127.0.0.1:9", []byte("RIFF$\x00\x00\x00WAVEfmt"))
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err = runtime.Transcribe(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	})
}
