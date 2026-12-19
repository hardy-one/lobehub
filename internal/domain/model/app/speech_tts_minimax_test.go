package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func miniMaxPayload(baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider: "minimax", Model: "speech-2.8-hd", Input: "你好", Voice: "female-shaonv",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func miniMaxOKResponse(extra string) string {
	return `{"base_resp":{"status_code":0,"status_msg":"success"},"data":{"audio":"49443303","status":2},"extra_info":{` + extra + `},"trace_id":"trace-1"}`
}

func TestMiniMaxTTSOverrideSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, miniMaxOKResponse(`"audio_length":1200,"usage_characters":12`))
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := miniMaxPayload(server.URL + "/v1")
	payload.Input = "你好，世界"
	payload.Params = &app.TTSParams{
		Emotion:    stringPtr("happy"),
		Format:     stringPtr("wav"),
		Pitch:      float64Ptr(-3),
		SampleRate: intPtr(24000),
		Speed:      float64Ptr(1.2),
		Volume:     float64Ptr(2),
	}
	payload.ExtraHeaders = map[string]string{"X-Trace": "1"}
	result, err := runtime.TextToSpeech(context.Background(), payload)
	if err != nil {
		t.Fatalf("minimax tts: %v", err)
	}
	if captured.path != "/v1/t2a_v2" ||
		captured.headers.Get("Authorization") != "Bearer "+testAPIKey ||
		captured.headers.Get("Content-Type") != "application/json" ||
		captured.headers.Get("X-Trace") != "1" {
		t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	audioSetting := body["audio_setting"].(map[string]any)
	voiceSetting := body["voice_setting"].(map[string]any)
	if body["model"] != "speech-2.8-hd" || body["output_format"] != "hex" || body["stream"] != false ||
		body["text"] != "你好，世界" ||
		audioSetting["channel"] != nil && overrideNumber(t, audioSetting["channel"]) != 1 ||
		audioSetting["format"] != "wav" ||
		overrideNumber(t, audioSetting["sample_rate"]) != 24000 ||
		voiceSetting["voice_id"] != "female-shaonv" ||
		voiceSetting["emotion"] != "happy" ||
		overrideNumber(t, voiceSetting["pitch"]) != -3 ||
		overrideNumber(t, voiceSetting["speed"]) != 1.2 ||
		overrideNumber(t, voiceSetting["vol"]) != 2 {
		t.Fatalf("body = %#v", body)
	}
	if string(result.Audio) != string([]byte{0x49, 0x44, 0x33, 0x03}) ||
		result.Format != app.TTSFormatWAV || result.Usage == nil ||
		*result.Usage.InputCharacters != 12 {
		t.Fatalf("result = %+v usage=%+v", result, result.Usage)
	}
}

func TestMiniMaxTTSOverrideBaseURLAndDefaults(t *testing.T) {
	baseCases := []struct {
		name    string
		baseURL func(string) string
	}{
		{"default v1", func(u string) string { return u + "/v1" }},
		{"global anthropic", func(u string) string { return u + "/anthropic" }},
		{"anthropic messages path", func(u string) string { return u + "/anthropic/v1/messages" }},
		{"trailing slash", func(u string) string { return u + "/v1/" }},
	}
	for _, tc := range baseCases {
		t.Run(tc.name, func(t *testing.T) {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, miniMaxOKResponse(`"usage_characters":5`))
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := miniMaxPayload(tc.baseURL(server.URL))
			if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
				t.Fatalf("tts: %v", err)
			}
			if captured.path != "/v1/t2a_v2" {
				t.Fatalf("path = %q", captured.path)
			}
		})
	}

	t.Run("unset params omitted and legacy speed", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, miniMaxOKResponse(`"usage_characters":5`))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := miniMaxPayload(server.URL + "/v1")
		payload.Input = "hi"
		payload.Model = "speech-2.8-turbo"
		payload.RequestModel = "speech-2.8-turbo-upstream"
		payload.Speed = float64Ptr(0.8)
		payload.Voice = "female-yujie"
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("tts: %v", err)
		}
		body := overrideJSONMap(t, captured.body)
		audioSetting := body["audio_setting"].(map[string]any)
		voiceSetting := body["voice_setting"].(map[string]any)
		if audioSetting["format"] != "mp3" || len(audioSetting) != 2 {
			t.Fatalf("audio_setting = %#v", audioSetting)
		}
		if voiceSetting["voice_id"] != "female-yujie" ||
			overrideNumber(t, voiceSetting["speed"]) != 0.8 || len(voiceSetting) != 2 {
			t.Fatalf("voice_setting = %#v", voiceSetting)
		}
		if body["model"] != "speech-2.8-turbo-upstream" {
			t.Fatalf("model = %#v", body["model"])
		}
	})

	t.Run("usage fallback counts Han twice", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, miniMaxOKResponse(`"audio_length":1`))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := miniMaxPayload(server.URL + "/v1")
		payload.Input = "你好, hi😀"
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("tts: %v", err)
		}
		if result.Usage == nil || *result.Usage.InputCharacters != 9 {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})
}

func TestMiniMaxTTSOverrideValidationAndErrors(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := miniMaxPayload(server.URL + "/v1")
	payload.Params = &app.TTSParams{Format: stringPtr("aac")}
	_, err := runtime.TextToSpeech(context.Background(), payload)
	typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
	if typed.Message != `MiniMax speech does not support the "aac" format` {
		t.Fatalf("message = %q", typed.Message)
	}
	payload = miniMaxPayload(server.URL + "/v1")
	payload.Credentials = model.Credential{BaseURL: server.URL + "/v1"}
	_, err = runtime.TextToSpeech(context.Background(), payload)
	requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	if hits.Load() != 0 {
		t.Fatalf("server hit %d times", hits.Load())
	}

	t.Run("HTTP status mapping", func(t *testing.T) {
		errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"base_resp":{"status_code":1004,"status_msg":"bad key"}}`)
		}))
		defer errServer.Close()
		payload := miniMaxPayload(errServer.URL + "/v1")
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 401 || typed.ErrorType != "invalid_api_key" ||
			typed.Message != "MiniMax API error (401): bad key" {
			t.Fatalf("error = %+v", typed)
		}
	})

	t.Run("base_resp status code mapping", func(t *testing.T) {
		cases := []struct {
			code      int
			errorType string
		}{
			{1004, "invalid_api_key"},
			{2049, "invalid_api_key"},
			{1002, "rate_limit_exceeded"},
			{1045, "rate_limit_exceeded"},
			{2045, "rate_limit_exceeded"},
			{2062, "rate_limit_exceeded"},
			{1008, "insufficient_quota"},
			{2053, "insufficient_quota"},
			{2056, "insufficient_quota"},
			{2067, "insufficient_quota"},
			{1039, "provider_biz_error"},
			{2013, "provider_biz_error"},
			{1000, "provider_biz_error"},
		}
		for _, tc := range cases {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"base_resp":{"status_code":`+itoa(tc.code)+`,"status_msg":"boom"},"data":null,"trace_id":"trace-1"}`)
			}))
			payload := miniMaxPayload(srv.URL + "/v1")
			_, err := runtime.TextToSpeech(context.Background(), payload)
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamBiz)
			if string(typed.ErrorType) != tc.errorType ||
				typed.Message != "MiniMax API error: boom" || typed.RequestID != "trace-1" {
				srv.Close()
				t.Fatalf("code %d error = %+v", tc.code, typed)
			}
			srv.Close()
		}
	})

	t.Run("invalid hex audio", func(t *testing.T) {
		for _, audio := range []string{`null`, `""`, `"abc"`, `"zz11"`} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if audio == "null" {
					_, _ = io.WriteString(w, `{"base_resp":{"status_code":0},"data":null,"extra_info":{"usage_characters":1}}`)
					return
				}
				_, _ = io.WriteString(w, `{"base_resp":{"status_code":0},"data":{"audio":`+audio+`},"extra_info":{"usage_characters":1}}`)
			}))
			payload := miniMaxPayload(srv.URL + "/v1")
			_, err := runtime.TextToSpeech(context.Background(), payload)
			typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
			if typed.Message != "MiniMax returned no valid hex audio" {
				srv.Close()
				t.Fatalf("audio %s message = %q", audio, typed.Message)
			}
			srv.Close()
		}
	})
}
