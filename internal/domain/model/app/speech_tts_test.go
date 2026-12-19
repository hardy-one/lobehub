package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

type ttsRequestCapture struct {
	path    string
	headers http.Header
	body    map[string]any
}

func TestTextToSpeechRequestConstruction(t *testing.T) {
	t.Run("defaults, legacy speed, and mapped params", func(t *testing.T) {
		var captured atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := io.ReadAll(r.Body)
			captured.Store(ttsRequestCapture{
				path:    r.URL.Path,
				headers: r.Header.Clone(),
				body:    decodeJSONMap(t, payload),
			})
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(testMP3Bytes)
		}))
		defer server.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseTTSPayload("openai", "tts-1", server.URL+"/v1")
		payload.Input = "hello"
		payload.Voice = "nova"
		payload.Speed = float64Ptr(0.5)
		payload.Params = &app.TTSParams{
			Emotion: stringPtr("happy"),
			Pitch:   float64Ptr(2),
		}
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		got := captured.Load().(ttsRequestCapture)
		if got.path != "/v1/audio/speech" {
			t.Fatalf("path = %q", got.path)
		}
		if got.headers.Get("Authorization") != "Bearer "+testAPIKey {
			t.Fatalf("auth = %q", got.headers.Get("Authorization"))
		}
		if got.headers.Get("Content-Type") != "application/json" {
			t.Fatalf("content type = %q", got.headers.Get("Content-Type"))
		}
		if got.headers.Get("Accept") != "application/json" {
			t.Fatalf("accept = %q", got.headers.Get("Accept"))
		}
		if got.body["input"] != "hello" || got.body["model"] != "tts-1" ||
			got.body["response_format"] != "mp3" || got.body["voice"] != "nova" {
			t.Fatalf("body = %#v", got.body)
		}
		if got.body["speed"] != 0.5 {
			t.Fatalf("speed = %#v", got.body["speed"])
		}
		if _, exists := got.body["stream_format"]; exists {
			t.Fatalf("unexpected stream_format: %#v", got.body)
		}
		if _, exists := got.body["instructions"]; exists {
			t.Fatalf("unexpected instructions: %#v", got.body)
		}
		if _, exists := got.body["emotion"]; exists {
			t.Fatalf("emotion must not be sent on /audio/speech: %#v", got.body)
		}
		if _, exists := got.body["pitch"]; exists {
			t.Fatalf("pitch must not be sent on /audio/speech: %#v", got.body)
		}
		if string(result.Audio) != string(testMP3Bytes) {
			t.Fatalf("audio = %q", result.Audio)
		}
		if result.Format != app.TTSFormatMP3 || result.MIME != "audio/mpeg" || result.Streamed {
			t.Fatalf("unexpected result metadata: %+v", result)
		}
		if result.Usage == nil || result.Usage.InputCharacters == nil ||
			*result.Usage.InputCharacters != 5 {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})

	t.Run("params speed wins, format and instructions map, request model override", func(t *testing.T) {
		var captured atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := io.ReadAll(r.Body)
			captured.Store(ttsRequestCapture{path: r.URL.Path, headers: r.Header.Clone(), body: decodeJSONMap(t, payload)})
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(testWAVBytes)
		}))
		defer server.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseTTSPayload("openai", "tts-1", server.URL+"/v1")
		payload.RequestModel = "openai/tts-1"
		payload.Speed = float64Ptr(0.5)
		payload.Params = &app.TTSParams{
			Format:       stringPtr("wav"),
			Instructions: stringPtr("speak slowly"),
			Speed:        float64Ptr(1.25),
		}
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		got := captured.Load().(ttsRequestCapture)
		if got.body["model"] != "openai/tts-1" || got.body["response_format"] != "wav" ||
			got.body["speed"] != 1.25 || got.body["instructions"] != "speak slowly" {
			t.Fatalf("body = %#v", got.body)
		}
		if result.Format != app.TTSFormatWAV || result.MIME != "audio/wav" {
			t.Fatalf("format=%q mime=%q", result.Format, result.MIME)
		}
		if string(result.Audio) != string(testWAVBytes) {
			t.Fatalf("audio mismatch")
		}
	})

	t.Run("token billed requests SSE stream_format", func(t *testing.T) {
		var captured atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := io.ReadAll(r.Body)
			captured.Store(ttsRequestCapture{path: r.URL.Path, body: decodeJSONMap(t, payload)})
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"type":"speech.audio.delta","audio":"AQI="}`+"\n\n"+
				`data: {"type":"speech.audio.done","usage":{"input_tokens":1000,"output_tokens":10000,"total_tokens":11000}}`+"\n\n")
		}))
		defer server.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseTTSPayload("openai", "gpt-4o-mini-tts", server.URL+"/v1")
		payload.TokenBilled = boolPtr(true)
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		got := captured.Load().(ttsRequestCapture)
		if got.body["stream_format"] != "sse" {
			t.Fatalf("body = %#v", got.body)
		}
		if !result.Streamed || string(result.Audio) != "\x01\x02" {
			t.Fatalf("unexpected SSE result: streamed=%v audio=%v", result.Streamed, result.Audio)
		}
		usage := result.Usage
		if usage == nil || usage.InputCharacters == nil || *usage.InputCharacters != 5 ||
			usage.InputTextTokens == nil || *usage.InputTextTokens != 1000 ||
			usage.OutputAudioTokens == nil || *usage.OutputAudioTokens != 10000 ||
			usage.TotalInputTokens == nil || *usage.TotalInputTokens != 1000 ||
			usage.TotalOutputTokens == nil || *usage.TotalOutputTokens != 10000 ||
			usage.TotalTokens == nil || *usage.TotalTokens != 11000 {
			t.Fatalf("usage = %+v", usage)
		}
	})
}

func TestTextToSpeechBinaryContentTypes(t *testing.T) {
	cases := []struct {
		name        string
		format      string
		contentType string
		wantFormat  app.TTSAudioFormat
		wantMIME    string
	}{
		{"mp3 with params", "mp3", "audio/mpeg; charset=binary", app.TTSFormatMP3, "audio/mpeg"},
		{"wav x-wav alias", "wav", "audio/x-wav", app.TTSFormatWAV, "audio/wav"},
		{"opus", "opus", "audio/opus", app.TTSFormatOpus, "audio/opus"},
		{"flac", "flac", "audio/flac", app.TTSFormatFLAC, "audio/flac"},
		{"aac", "aac", "audio/aac", app.TTSFormatAAC, "audio/aac"},
		{"pcm", "pcm", "audio/pcm", app.TTSFormatPCM, "audio/pcm"},
		{"missing content type falls back", "wav", "", app.TTSFormatWAV, "audio/wav"},
		{"unknown content type falls back", "wav", "application/octet-stream", app.TTSFormatWAV, "audio/wav"},
		{"upstream content type wins for MIME", "wav", "audio/mpeg", app.TTSFormatWAV, "audio/mpeg"},
		{"default format mp3", "", "audio/mpeg", app.TTSFormatMP3, "audio/mpeg"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
				return speechBodyResponse(http.StatusOK, tc.contentType, testMP3Bytes), nil
			})
			runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
			payload := baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1")
			if tc.format != "" {
				payload.Params = &app.TTSParams{Format: stringPtr(tc.format)}
			}
			result, err := runtime.TextToSpeech(context.Background(), payload)
			if err != nil {
				t.Fatalf("text to speech: %v", err)
			}
			if result.Format != tc.wantFormat || result.MIME != tc.wantMIME {
				t.Fatalf("format=%q mime=%q, want %q/%q", result.Format, result.MIME, tc.wantFormat, tc.wantMIME)
			}
			if string(result.Audio) != string(testMP3Bytes) {
				t.Fatalf("audio mismatch")
			}
		})
	}
}

func TestTextToSpeechEventStreamParsing(t *testing.T) {
	ssePayload := strings.Join([]string{
		"event: ignored",
		`data: {"type":"speech.audio.delta","audio":"AQID"}`,
		"",
		"data: {not json",
		`data: {"type":"unknown.event","ignored":true}`,
		`data: {"type":"speech.audio.delta","audio":"BAU="}`,
		"data: [DONE]",
		`data: {"type":"speech.audio.done","usage":{"input_tokens":3,"output_tokens":7}}`,
		"",
	}, "\n")
	for chunkSize := 1; chunkSize <= 7; chunkSize++ {
		t.Run(fmt.Sprintf("chunk_%d", chunkSize), func(t *testing.T) {
			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				resp := speechBodyResponse(http.StatusOK, "text/event-stream; charset=utf-8", nil)
				_ = resp.Body.Close()
				resp.Body = &chunkedBody{data: []byte(ssePayload), chunk: chunkSize}
				return resp, nil
			})
			runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: &http.Client{Transport: transport}})
			payload := baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1")
			result, err := runtime.TextToSpeech(context.Background(), payload)
			if err != nil {
				t.Fatalf("text to speech: %v", err)
			}
			if string(result.Audio) != string([]byte{1, 2, 3, 4, 5}) {
				t.Fatalf("audio = %v", result.Audio)
			}
			if !result.Streamed || result.Format != app.TTSFormatMP3 || result.MIME != "audio/mpeg" {
				t.Fatalf("metadata = %+v", result)
			}
			usage := result.Usage
			if usage == nil || usage.InputCharacters == nil || *usage.InputCharacters != 5 ||
				usage.InputTextTokens == nil || *usage.InputTextTokens != 3 ||
				usage.OutputAudioTokens == nil || *usage.OutputAudioTokens != 7 ||
				usage.TotalTokens == nil || *usage.TotalTokens != 10 {
				t.Fatalf("usage = %+v", usage)
			}
		})
	}

	t.Run("binary fallback when gateway ignores stream_format", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return speechBodyResponse(http.StatusOK, "audio/mpeg", testMP3Bytes), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		payload := baseTTSPayload("openai", "gpt-4o-mini-tts", "http://127.0.0.1:9/v1")
		payload.TokenBilled = boolPtr(true)
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		if result.Streamed || string(result.Audio) != string(testMP3Bytes) {
			t.Fatalf("result = %+v", result)
		}
		if result.Usage == nil || result.Usage.InputCharacters == nil ||
			*result.Usage.InputCharacters != 5 || result.Usage.InputTextTokens != nil {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})

	t.Run("partial token usage leaves only characters", func(t *testing.T) {
		body := `data: {"type":"speech.audio.delta","audio":"AQ=="}` + "\n\n" +
			`data: {"type":"speech.audio.done","usage":{"input_tokens":3}}` + "\n\n"
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return speechBodyResponse(http.StatusOK, "text/event-stream", []byte(body)), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		result, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "gpt-4o-mini-tts", "http://127.0.0.1:9/v1"))
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		if result.Usage == nil || *result.Usage.InputCharacters != 5 || result.Usage.InputTextTokens != nil {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})

	t.Run("stream failures are typed", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			kind     app.ErrorKind
			contains string
		}{
			{
				"ends without audio",
				`data: {"type":"speech.audio.done","usage":{"input_tokens":1,"output_tokens":1}}` + "\n\n",
				app.ErrorKindSpeechResponseInvalid,
				"without audio",
			},
			{
				"closes before done",
				`data: {"type":"speech.audio.delta","audio":"AQ=="}` + "\n\n",
				app.ErrorKindSpeechResponseInvalid,
				"before speech.audio.done",
			},
			{
				"empty stream",
				"",
				app.ErrorKindSpeechResponseInvalid,
				"without audio",
			},
			{
				"malformed base64 audio",
				`data: {"type":"speech.audio.delta","audio":"@@@"}` + "\n\n" +
					`data: {"type":"speech.audio.done","usage":{"input_tokens":1,"output_tokens":1}}` + "\n\n",
				app.ErrorKindSpeechResponseInvalid,
				"malformed audio data",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
					return speechBodyResponse(http.StatusOK, "text/event-stream", []byte(tc.body)), nil
				})
				runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
				_, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "gpt-4o-mini-tts", "http://127.0.0.1:9/v1"))
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("error event is typed, mapped and redacted", func(t *testing.T) {
		body := fmt.Sprintf(
			`data: {"type":"error","error":{"message":"bad key %s","type":"auth_error","code":"invalid_api_key"}}`+"\n\n",
			testAPIKey,
		)
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return speechBodyResponse(http.StatusOK, "text/event-stream", []byte(body)), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		_, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "gpt-4o-mini-tts", "http://127.0.0.1:9/v1"))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamStream)
		if !strings.Contains(typed.Message, "Speech stream returned an error event") {
			t.Fatalf("message = %q", typed.Message)
		}
		if typed.Code != "invalid_api_key" || typed.UpstreamType != "auth_error" {
			t.Fatalf("code=%q type=%q", typed.Code, typed.UpstreamType)
		}
		if typed.ErrorType != providers.ErrorStreamChunk {
			t.Fatalf("error type = %q", typed.ErrorType)
		}
		assertNoSecret(t, "error text", typed.Error())
		assertNoSecret(t, "error message", typed.Message)
		assertNoSecret(t, "error body", string(typed.Body))
	})

	t.Run("done followed by error event wins", func(t *testing.T) {
		// Baseline order checks done before error; a done event carrying an
		// error field is treated as completed, not as an error.
		body := `data: {"type":"speech.audio.delta","audio":"AQ=="}` + "\n\n" +
			`data: {"type":"speech.audio.done","error":{"message":"ignored"}}` + "\n\n"
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return speechBodyResponse(http.StatusOK, "text/event-stream", []byte(body)), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		if _, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1")); err != nil {
			t.Fatalf("expected done to settle stream: %v", err)
		}
	})
}

func TestTextToSpeechFishAudioGatewayRules(t *testing.T) {
	t.Run("gateway defaults, byte billing, and instructions", func(t *testing.T) {
		var captured atomic.Value
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := io.ReadAll(r.Body)
			captured.Store(decodeJSONMap(t, payload))
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(testMP3Bytes)
		}))
		defer server.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: customSpeechRegistry(t, "https://unused.example.test/v1")})
		payload := baseTTSPayload("custom", "fish-audio/s2.1-pro", server.URL+"/v1")
		payload.Input = "你好, hi"
		payload.Voice = "default"
		payload.Params = &app.TTSParams{Speed: float64Ptr(1.2)}
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		body := captured.Load().(map[string]any)
		if _, exists := body["voice"]; exists {
			t.Fatalf("default Fish voice must be omitted: %#v", body)
		}
		if body["model"] != "fish-audio/s2.1-pro" || body["response_format"] != "mp3" || body["speed"] != 1.2 {
			t.Fatalf("body = %#v", body)
		}
		// 2 Han x 3 bytes + ", hi" (4) = 10 bytes.
		if result.Usage == nil || *result.Usage.InputCharacters != 10 {
			t.Fatalf("usage = %+v", result.Usage)
		}

		payload.Input = "你好"
		payload.Voice = "0123456789abcdef0123456789abcdef"
		payload.Params = &app.TTSParams{Instructions: stringPtr("whisper")}
		result, err = runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech with instructions: %v", err)
		}
		body = captured.Load().(map[string]any)
		if body["voice"] != payload.Voice || body["instructions"] != "whisper" {
			t.Fatalf("body = %#v", body)
		}
		// "[whisper] " (10) + 2 Han x 3 = 16 billed bytes.
		if result.Usage == nil || *result.Usage.InputCharacters != 16 {
			t.Fatalf("usage = %+v", result.Usage)
		}

		payload.VoiceIsDefault = true
		payload.Voice = "alloy"
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("text to speech with default flag: %v", err)
		}
		body = captured.Load().(map[string]any)
		if _, exists := body["voice"]; exists {
			t.Fatalf("voiceIsDefault Fish voice must be omitted: %#v", body)
		}
	})

	t.Run("bare fish-like id on custom provider is not Fish", func(t *testing.T) {
		var hits atomic.Int64
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			hits.Add(1)
			body, _ := io.ReadAll(req.Body)
			var decoded map[string]any
			_ = json.Unmarshal(body, &decoded)
			if decoded["voice"] != "default" {
				t.Errorf("voice = %#v, want kept for non-Fish route", decoded["voice"])
			}
			return speechBodyResponse(http.StatusOK, "audio/mpeg", testMP3Bytes), nil
		})
		registry := newRegistry(t, map[string]string{
			"my-custom-tts": `id = "my-custom-tts"
name = "Custom"
protocol = "openai_chat"
default_base_url = "https://custom.example.test/v1"
auth_scheme = "bearer"
[capabilities]
tts = true
`,
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry, HTTPClient: client})
		payload := baseTTSPayload("my-custom-tts", "s1", "http://127.0.0.1:9/v1")
		payload.Input = strings.Repeat("a", 5000) + "你好"
		payload.Voice = "default"
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d", hits.Load())
		}
		if result.Usage == nil || *result.Usage.InputCharacters != 5002 {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})

	t.Run("input cap is checked before request", func(t *testing.T) {
		var hits atomic.Int64
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			hits.Add(1)
			return speechBodyResponse(http.StatusOK, "audio/mpeg", testMP3Bytes), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		cases := []struct {
			name    string
			input   string
			wantErr bool
		}{
			{"exactly cap", strings.Repeat("a", 4096), false},
			{"over cap", strings.Repeat("a", 4097), true},
			{"cjk codepoints at cap", strings.Repeat("你好", 2048), false},
			{"emoji codepoints at cap", strings.Repeat("😀", 4096), false},
			{"over cap by one emoji", strings.Repeat("😀", 4097), true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				hits.Store(0)
				payload := baseTTSPayload("custom", "fish-audio/s2.1-pro", "http://127.0.0.1:9/v1")
				payload.Input = tc.input
				payload.Voice = "default"
				_, err := runtime.TextToSpeech(context.Background(), payload)
				if tc.wantErr {
					typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
					if !strings.Contains(typed.Message, "the limit is 4096 per request") {
						t.Fatalf("message = %q", typed.Message)
					}
					if typed.ErrorType != providers.ErrorProviderBiz {
						t.Fatalf("error type = %q", typed.ErrorType)
					}
					if hits.Load() != 0 {
						t.Fatalf("no HTTP request expected")
					}
				} else if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})
		}
	})

	t.Run("gateway schema validation", func(t *testing.T) {
		var hits atomic.Int64
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			hits.Add(1)
			return speechBodyResponse(http.StatusOK, "audio/mpeg", testMP3Bytes), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		cases := []struct {
			name     string
			model    string
			params   app.TTSParams
			contains []string
		}{
			{
				"s1 refuses instructions",
				"fish-audio/s1",
				app.TTSParams{Instructions: stringPtr("whisper")},
				[]string{"Fish Audio s1:", "params.instructions not supported by this model"},
			},
			{
				"s2.1-pro instructions at max",
				"fish-audio/s2.1-pro",
				app.TTSParams{Instructions: stringPtr(strings.Repeat("x", 200))},
				nil,
			},
			{
				"s2.1-pro instructions too long",
				"fish-audio/s2.1-pro",
				app.TTSParams{Instructions: stringPtr(strings.Repeat("x", 201))},
				[]string{"params.instructions must be at most 200 characters"},
			},
			{
				"s2.1-pro speed min",
				"fish-audio/s2.1-pro",
				app.TTSParams{Speed: float64Ptr(0.5)},
				nil,
			},
			{
				"s2.1-pro speed below min",
				"fish-audio/s2.1-pro",
				app.TTSParams{Speed: float64Ptr(0.4)},
				[]string{"params.speed must be between 0.5 and 2"},
			},
			{
				"s2.1-pro speed max",
				"fish-audio/s2.1-pro",
				app.TTSParams{Speed: float64Ptr(2)},
				nil,
			},
			{
				"s2.1-pro speed above max",
				"fish-audio/s2.1-pro",
				app.TTSParams{Speed: float64Ptr(2.5)},
				[]string{"params.speed must be between 0.5 and 2"},
			},
			{
				"s2.1-pro format enum",
				"fish-audio/s2.1-pro",
				app.TTSParams{Format: stringPtr("aac")},
				[]string{"params.format must be one of mp3, opus, wav, pcm"},
			},
			{
				"s2.1-pro sampleRate refused by gateway",
				"fish-audio/s2.1-pro",
				app.TTSParams{SampleRate: intPtr(44100)},
				[]string{"params.sampleRate is not supported through an OpenAI-compatible gateway; omit it"},
			},
			{
				"s2.1-pro invalid sampleRate reports both",
				"fish-audio/s2.1-pro",
				app.TTSParams{SampleRate: intPtr(12345)},
				[]string{
					"params.sampleRate must be one of 8000, 16000, 24000, 32000, 44100, 48000",
					"is not supported through an OpenAI-compatible gateway",
				},
			},
			{
				"s2.1-pro unsupported pitch",
				"fish-audio/s2.1-pro",
				app.TTSParams{Pitch: float64Ptr(1)},
				[]string{"params.pitch not supported by this model"},
			},
			{
				"s2.1-pro-free follows directed schema",
				"fish-audio/s2.1-pro-free",
				app.TTSParams{Instructions: stringPtr(strings.Repeat("x", 201))},
				[]string{"Fish Audio s2.1-pro-free:", "params.instructions must be at most 200 characters"},
			},
			{
				"drama-3 accepts instructions",
				"fish-audio/drama-3",
				app.TTSParams{Instructions: stringPtr("calm")},
				nil,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				hits.Store(0)
				payload := baseTTSPayload("custom", tc.model, "http://127.0.0.1:9/v1")
				payload.Input = "Hi"
				payload.Voice = "default"
				payload.Params = &tc.params
				_, err := runtime.TextToSpeech(context.Background(), payload)
				if len(tc.contains) == 0 {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
				for _, want := range tc.contains {
					if !strings.Contains(typed.Message, want) {
						t.Fatalf("message = %q, want substring %q", typed.Message, want)
					}
				}
				if hits.Load() != 0 {
					t.Fatalf("no HTTP request expected")
				}
			})
		}
	})
}

func TestTextToSpeechMiniMaxAndTokenUsageRules(t *testing.T) {
	cases := []struct {
		name         string
		model        string
		requestModel string
		input        string
		tokenBilled  bool
		usageBody    string
		wantChars    int64
	}{
		{
			name:      "minimax catalog id",
			model:     "speech-2.8-hd",
			input:     "你好, hi",
			wantChars: 8,
		},
		{
			name:         "minimax gateway id via request model",
			model:        "custom-voice",
			requestModel: "minimax/speech-2.8-turbo",
			input:        "你好",
			wantChars:    4,
		},
		{
			name:      "non-minimax counts code points",
			model:     "tts-1",
			input:     "你好, hi",
			wantChars: 6,
		},
		{
			name:      "non-minimax emoji is one char",
			model:     "tts-1",
			input:     "hi 👋",
			wantChars: 4,
		},
		{
			name:        "token billed suppresses minimax character override",
			model:       "speech-2.8-hd",
			input:       "你好",
			tokenBilled: true,
			usageBody:   `{"input_tokens":10,"output_tokens":20,"total_tokens":30}`,
			wantChars:   2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
				if tc.tokenBilled {
					body := fmt.Sprintf(
						`data: {"type":"speech.audio.delta","audio":"AQ=="}`+"\n\n"+
							`data: {"type":"speech.audio.done","usage":%s}`+"\n\n",
						tc.usageBody,
					)
					return speechBodyResponse(http.StatusOK, "text/event-stream", []byte(body)), nil
				}
				return speechBodyResponse(http.StatusOK, "audio/mpeg", testMP3Bytes), nil
			})
			registry := newRegistry(t, map[string]string{
				"custom": `id = "custom"
name = "Custom"
protocol = "openai_chat"
default_base_url = "https://custom.example.test/v1"
auth_scheme = "bearer"
[capabilities]
tts = true
`,
			})
			runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry, HTTPClient: client})
			payload := baseTTSPayload("custom", tc.model, "http://127.0.0.1:9/v1")
			payload.Input = tc.input
			payload.RequestModel = tc.requestModel
			if tc.tokenBilled {
				payload.TokenBilled = boolPtr(true)
			}
			result, err := runtime.TextToSpeech(context.Background(), payload)
			if err != nil {
				t.Fatalf("text to speech: %v", err)
			}
			if result.Usage == nil || result.Usage.InputCharacters == nil ||
				*result.Usage.InputCharacters != tc.wantChars {
				t.Fatalf("usage = %+v, want chars=%d", result.Usage, tc.wantChars)
			}
			if tc.tokenBilled {
				if result.Usage.InputTextTokens == nil || *result.Usage.InputTextTokens != 10 ||
					result.Usage.OutputAudioTokens == nil || *result.Usage.OutputAudioTokens != 20 ||
					result.Usage.TotalTokens == nil || *result.Usage.TotalTokens != 30 {
					t.Fatalf("token usage = %+v", result.Usage)
				}
			}
		})
	}
}

func TestResolveTextToSpeechParams(t *testing.T) {
	payload := app.TextToSpeechPayload{
		Speed:  float64Ptr(0.75),
		Params: &app.TTSParams{Speed: float64Ptr(1.5), Format: stringPtr("wav")},
	}
	resolved := app.ResolveTextToSpeechParams(payload)
	if resolved.Speed == nil || *resolved.Speed != 1.5 {
		t.Fatalf("params speed should win: %+v", resolved.Speed)
	}
	if resolved.Format == nil || *resolved.Format != "wav" {
		t.Fatalf("format = %+v", resolved.Format)
	}

	payload.Params = &app.TTSParams{}
	resolved = app.ResolveTextToSpeechParams(payload)
	if resolved.Speed == nil || *resolved.Speed != 0.75 {
		t.Fatalf("legacy speed should be copied: %+v", resolved.Speed)
	}
	if resolved.Format != nil {
		t.Fatalf("resolver must not default format: %+v", resolved.Format)
	}
}

func TestTextToSpeechAssemblyHeadersModelOverrideAndTrace(t *testing.T) {
	var (
		gotHeader  atomic.Value
		gotPath    atomic.Value
		gotTrace   atomic.Value
		serverHits atomic.Int64
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverHits.Add(1)
		gotHeader.Store(r.Header.Clone())
		gotPath.Store(r.URL.Path)
		gotTrace.Store(r.Header.Get("traceparent"))
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(testMP3Bytes)
	}))
	defer server.Close()

	exporter, tracer := newSpanRecorder(t)
	registry := customSpeechRegistry(t, server.URL+"/override/v1")
	runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry, Tracer: tracer})
	payload := baseTTSPayload("custom", "speech-override", "https://unused.example.test/v1")
	payload.ExtraHeaders = map[string]string{
		"X-Provider": "caller-override",
		"X-Caller":   "caller-value",
	}
	if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
		t.Fatalf("text to speech: %v", err)
	}
	if serverHits.Load() != 1 {
		t.Fatalf("server hits = %d", serverHits.Load())
	}
	if gotPath.Load().(string) != "/override/v1/audio/speech" {
		t.Fatalf("path = %q", gotPath.Load())
	}
	header := gotHeader.Load().(http.Header)
	if header.Get("Authorization") != "Bearer "+testAPIKey {
		t.Fatalf("auth = %q", header.Get("Authorization"))
	}
	if header.Get("X-Provider") != "caller-override" || header.Get("X-Model") != "model-header" ||
		header.Get("X-Caller") != "caller-value" {
		t.Fatalf("headers = %#v", header)
	}
	if gotTrace.Load().(string) == "" {
		t.Fatalf("traceparent not injected")
	}
	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d", len(spans))
	}
	if spans[0].Name() != "model.speech.text_to_speech" {
		t.Fatalf("span name = %q", spans[0].Name())
	}
	attributes := map[attribute.Key]string{}
	for _, attr := range spans[0].Attributes() {
		attributes[attr.Key] = attr.Value.AsString()
	}
	if attributes["provider"] != "custom" || attributes["model"] != "speech-override" ||
		attributes["protocol"] != "openai_chat" {
		t.Fatalf("span attrs = %#v", attributes)
	}

	t.Run("header auth scheme", func(t *testing.T) {
		headerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("x-api-key") != "Key "+testAPIKey {
				t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
			}
			if r.Header.Get("X-Provider") != "header-provider" {
				t.Errorf("X-Provider = %q", r.Header.Get("X-Provider"))
			}
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(testMP3Bytes)
		}))
		defer headerServer.Close()
		rt := newSpeechRuntime(t, app.SpeechOptions{})
		if _, err := rt.TextToSpeech(
			context.Background(),
			baseTTSPayload("header", "tts-1", headerServer.URL+"/v1"),
		); err != nil {
			t.Fatalf("text to speech: %v", err)
		}
	})
}

func TestTextToSpeechErrorsAndLimits(t *testing.T) {
	t.Run("empty input is invalid", func(t *testing.T) {
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1")
		payload.Input = ""
		_, err := runtime.TextToSpeech(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindInvalidInput)
	})

	t.Run("empty binary response is typed invalid", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return speechBodyResponse(http.StatusOK, "audio/mpeg", nil), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		_, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1"))
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "empty response body") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("response body limit stops oversized streams", func(t *testing.T) {
		tracked := &closeTrackingBody{reader: strings.NewReader(strings.Repeat("a", 128))}
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return newResponseWithBody(http.StatusOK, "text/event-stream", tracked), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{
			HTTPClient: client,
			Limits:     app.SpeechLimits{MaxResponseBytes: 64},
		})
		payload := baseTTSPayload("openai", "gpt-4o-mini-tts", "http://127.0.0.1:9/v1")
		payload.TokenBilled = boolPtr(true)
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "exceeds limit") {
			t.Fatalf("message = %q", typed.Message)
		}
		if !tracked.closed.Load() {
			t.Fatalf("response body not closed")
		}
	})

	t.Run("upstream errors map and redact", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-request-id", "req-tts-1")
			switch r.URL.Path {
			case "/v1/audio/speech":
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(fmt.Sprintf(
					`{"error":{"message":"invalid key %s","type":"auth_%s","code":"code_%s"}}`,
					testAPIKey, testAPIKey, testAPIKey,
				)))
			case "/teapot/v1/audio/speech":
				w.WriteHeader(http.StatusTeapot)
				_, _ = w.Write([]byte(`{"error":{"message":"short and stout","type":"teapot"}}`))
			case "/server/v1/audio/speech":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"message":"boom","type":"server_error","code":"server_error"}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()
		registry := customSpeechRegistry(t, "https://unused.example.test/v1")
		runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry})

		_, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("custom", "tts-1", server.URL+"/v1"))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized || typed.RequestID != "req-tts-1" ||
			typed.ErrorType != providers.ErrorInvalidAPIKey {
			t.Fatalf("error metadata = %+v", typed)
		}
		assertNoSecret(t, "text", typed.Error())
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "body", string(typed.Body))

		_, err = runtime.TextToSpeech(context.Background(), baseTTSPayload("custom", "tts-1", server.URL+"/teapot/v1"))
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusTeapot || typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("mapping = status %d type %q", typed.StatusCode, typed.ErrorType)
		}

		_, err = runtime.TextToSpeech(context.Background(), baseTTSPayload("custom", "tts-1", server.URL+"/server/v1"))
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusInternalServerError ||
			typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("500 mapping = %+v", typed)
		}
	})

	t.Run("network, cancel, deadline, body close", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp refused")
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		_, err := runtime.TextToSpeech(context.Background(), baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1"))
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}

		started := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		}))
		defer server.Close()
		live := newSpeechRuntime(t, app.SpeechOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-started
			cancel()
		}()
		_, err = live.TextToSpeech(ctx, baseTTSPayload("openai", "tts-1", server.URL+"/v1"))
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", err)
		}

		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err = live.TextToSpeech(ctx, baseTTSPayload("openai", "tts-1", server.URL+"/v1"))
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded: %v", err)
		}

		tracked := &closeTrackingBody{reader: strings.NewReader(string(testMP3Bytes))}
		closeClient, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return newResponseWithBody(http.StatusOK, "audio/mpeg", tracked), nil
		})
		closeRuntime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: closeClient})
		if _, err := closeRuntime.TextToSpeech(
			context.Background(),
			baseTTSPayload("openai", "tts-1", "http://127.0.0.1:9/v1"),
		); err != nil {
			t.Fatalf("text to speech: %v", err)
		}
		if !tracked.closed.Load() {
			t.Fatalf("body not closed")
		}
	})
}

func TestTextToSpeechProviderCapabilitiesAndOverrideGaps(t *testing.T) {
	cases := []struct {
		name     string
		payload  app.TextToSpeechPayload
		kind     app.ErrorKind
		contains string
	}{
		{
			name: "missing provider",
			payload: app.TextToSpeechPayload{
				Model: "tts-1", Input: "hi", Credentials: model.Credential{APIKey: testAPIKey},
			},
			kind:     app.ErrorKindInvalidInput,
			contains: "provider is required",
		},
		{
			name: "missing model",
			payload: app.TextToSpeechPayload{
				Provider: "openai", Input: "hi", Credentials: model.Credential{APIKey: testAPIKey},
			},
			kind:     app.ErrorKindInvalidInput,
			contains: "model is required",
		},
		{
			name: "unknown provider",
			payload: app.TextToSpeechPayload{
				Provider: "missing", Model: "tts-1", Input: "hi",
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			kind:     app.ErrorKindUnknownProvider,
			contains: "unknown provider",
		},
		{
			name: "capability tts false",
			payload: app.TextToSpeechPayload{
				Provider: "sttonly", Model: "tts-1", Input: "hi",
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			kind:     app.ErrorKindSpeechUnsupported,
			contains: "does not support text-to-speech",
		},
		{
			name: "adapter provider",
			payload: app.TextToSpeechPayload{
				Provider: "adapter", Model: "tts-1", Input: "hi",
			},
			kind:     app.ErrorKindSpeechUnsupported,
			contains: "requires dedicated adapter",
		},
		{
			name: "non-openai protocol",
			payload: app.TextToSpeechPayload{
				Provider: "gem", Model: "tts-1", Input: "hi",
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			kind:     app.ErrorKindSpeechUnsupported,
			contains: "not OpenAI-compatible",
		},
		{
			name: "missing credentials",
			payload: app.TextToSpeechPayload{
				Provider: "openai", Model: "tts-1", Input: "hi",
			},
			kind:     app.ErrorKindCredentialsMissing,
			contains: "credential is missing",
		},
	}
	runtime := newSpeechRuntime(t, app.SpeechOptions{})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runtime.TextToSpeech(context.Background(), tc.payload)
			typed := requireErrorKind(t, err, tc.kind)
			if !strings.Contains(typed.Message, tc.contains) {
				t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
			}
		})
	}

	t.Run("embedded registry overrides dispatch without gap rejection", func(t *testing.T) {
		registry, err := providers.Load()
		if err != nil {
			t.Fatalf("load embedded manifests: %v", err)
		}
		rt := newSpeechRuntime(t, app.SpeechOptions{Registry: registry})
		for _, providerID := range []string{
			"doubaospeech", "elevenlabs", "fishaudio", "google", "minimax", "xiaomimimo",
		} {
			t.Run(providerID, func(t *testing.T) {
				_, err := rt.TextToSpeech(context.Background(), app.TextToSpeechPayload{
					Provider: providerID, Model: "tts-model", Input: "hi",
				})
				typed := requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
				if typed.Provider != providerID {
					t.Fatalf("provider = %q", typed.Provider)
				}
				if !strings.Contains(typed.Message, "missing") &&
					!strings.Contains(typed.Message, "needs an API Key") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
	})

	t.Run("credentials resolver error redacts secret", func(t *testing.T) {
		rt := newSpeechRuntime(t, app.SpeechOptions{
			CredentialResolver: credentialResolverFunc(func(
				context.Context, model.CredentialRequest,
			) (model.Credential, error) {
				return model.Credential{}, fmt.Errorf("vault failed for %s", testAPIKey)
			}),
		})
		_, err := rt.TextToSpeech(context.Background(), app.TextToSpeechPayload{
			Provider: "openai", Model: "tts-1", Input: "hi",
			Credentials: model.Credential{APIKey: testAPIKey},
		})
		typed := requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "text", typed.Error())
	})
}

func TestTextToSpeechSSRFBlocked(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(testMP3Bytes)
	}))
	defer server.Close()
	defaultClient := mustDefaultSSRFClient(t)
	runtime := newSpeechRuntime(t, app.SpeechOptions{SSRFClient: defaultClient})
	_, err := runtime.TextToSpeech(
		context.Background(),
		baseTTSPayload("openai", "tts-1", server.URL+"/v1"),
	)
	typed := requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
	if hits.Load() != 0 {
		t.Fatalf("server reached despite SSRF block")
	}
	assertNoSecret(t, "text", typed.Error())
}
