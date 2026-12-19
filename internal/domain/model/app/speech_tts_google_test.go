package app_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func googlePCMSecond() []byte {
	data := make([]byte, 48000)
	for i := 0; i < 24000; i++ {
		sample := int16((i%200)*20 - 2000)
		binary.LittleEndian.PutUint16(data[i*2:i*2+2], uint16(sample))
	}
	return data
}

func googleWAVBytes(pcm []byte, sampleRate, channels, bits int) []byte {
	blockAlign := channels * (bits / 8)
	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+len(pcm)))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*blockAlign))
	binary.LittleEndian.PutUint16(header[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(header[34:36], uint16(bits))
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(len(pcm)))
	return append(header, pcm...)
}

func googleAudioResponseJSON(t *testing.T, data []byte, mimeType string, usage string) string {
	t.Helper()
	encoded := base64.StdEncoding.EncodeToString(data)
	usageField := ""
	if usage != "" {
		usageField = `,"usageMetadata":` + usage
	}
	return fmt.Sprintf(
		`{"candidates":[{"content":{"parts":[{"inlineData":{"data":%q,"mimeType":%q}}]},"finishReason":"STOP"}]%s}`,
		encoded,
		mimeType,
		usageField,
	)
}

func googleTTSPayload(baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider: "google", Model: "gemini-3.8-flash-tts", Input: "Hello there", Voice: "Kore",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestGoogleTTSOverrideSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, googleAudioResponseJSON(
			t,
			googlePCMSecond(),
			"audio/L16;codec=pcm;rate=24000",
			`{"candidatesTokenCount":25,"candidatesTokensDetails":[{"modality":"AUDIO","tokenCount":25}],"promptTokenCount":8,"totalTokenCount":33}`,
		))
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	result, err := runtime.TextToSpeech(context.Background(), googleTTSPayload(server.URL+"/v1beta/"))
	if err != nil {
		t.Fatalf("google tts: %v", err)
	}
	if captured.path != "/v1beta/models/gemini-3.8-flash-tts:generateContent" ||
		captured.headers.Get("x-goog-api-key") != testAPIKey ||
		captured.headers.Get("Content-Type") != "application/json" {
		t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	contents := body["contents"].([]any)
	parts := contents[0].(map[string]any)["parts"].([]any)
	part := parts[0].(map[string]any)
	if part["text"] != "Hello there" {
		t.Fatalf("part = %#v", part)
	}
	config := body["generationConfig"].(map[string]any)
	modalities := config["responseModalities"].([]any)
	speechConfig := config["speechConfig"].(map[string]any)
	voiceConfig := speechConfig["voiceConfig"].(map[string]any)
	prebuilt := voiceConfig["prebuiltVoiceConfig"].(map[string]any)
	if len(modalities) != 1 || modalities[0] != "AUDIO" || prebuilt["voiceName"] != "Kore" {
		t.Fatalf("config = %#v", config)
	}
	if result.Format != app.TTSFormatMP3 || result.MIME != "audio/mpeg" {
		t.Fatalf("format = %q mime = %q", result.Format, result.MIME)
	}
	if len(result.Audio) == 0 || (result.Audio[0] != 0xff && string(result.Audio[:3]) != "ID3") ||
		len(result.Audio) >= 48000/4 {
		t.Fatalf("mp3 audio len = %d prefix=%x", len(result.Audio), result.Audio[:min(4, len(result.Audio))])
	}
	usage := result.Usage
	if usage == nil || usage.InputCharacters == nil || *usage.InputCharacters != 11 ||
		usage.InputTextTokens == nil || *usage.InputTextTokens != 8 ||
		usage.OutputAudioTokens == nil || *usage.OutputAudioTokens != 25 ||
		usage.TotalInputTokens == nil || *usage.TotalInputTokens != 8 ||
		usage.TotalOutputTokens == nil || *usage.TotalOutputTokens != 25 ||
		usage.TotalTokens == nil || *usage.TotalTokens != 33 {
		t.Fatalf("usage = %+v", usage)
	}
}

func TestGoogleTTSOverrideFormatsAndInstructions(t *testing.T) {
	t.Run("wav wraps PCM with parsed sample rate", func(t *testing.T) {
		pcm := googlePCMSecond()[:640]
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, googleAudioResponseJSON(t, pcm, "audio/L16;codec=pcm;rate=16000", ""))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleTTSPayload(server.URL)
		payload.Params = &app.TTSParams{Format: stringPtr("wav")}
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("wav tts: %v", err)
		}
		if result.Format != app.TTSFormatWAV || string(result.Audio[:4]) != "RIFF" ||
			binary.LittleEndian.Uint32(result.Audio[24:28]) != 16000 ||
			string(result.Audio[44:]) != string(pcm) {
			t.Fatalf("wav result invalid: len=%d", len(result.Audio))
		}
	})

	t.Run("pcm unwraps WAV response", func(t *testing.T) {
		pcm := googlePCMSecond()[:640]
		wav := googleWAVBytes(pcm, 24000, 1, 16)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, googleAudioResponseJSON(t, wav, "audio/wav", ""))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleTTSPayload(server.URL)
		payload.Params = &app.TTSParams{Format: stringPtr("pcm")}
		result, err := runtime.TextToSpeech(context.Background(), payload)
		if err != nil {
			t.Fatalf("pcm tts: %v", err)
		}
		if result.Format != app.TTSFormatPCM || string(result.Audio) != string(pcm) {
			t.Fatalf("pcm mismatch: len=%d", len(result.Audio))
		}
	})

	t.Run("style instructions current model speechMetadata", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, googleAudioResponseJSON(t, googlePCMSecond()[:640], "audio/L16;rate=24000", ""))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleTTSPayload(server.URL)
		payload.Params = &app.TTSParams{Instructions: stringPtr("  speak slowly and warmly ")}
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("tts: %v", err)
		}
		part := overrideJSONMap(t, captured.body)["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)
		metadata, ok := part["speechMetadata"].(map[string]any)
		if !ok || metadata["style"] != "speak slowly and warmly" || part["text"] != "Hello there" {
			t.Fatalf("part = %#v", part)
		}
	})

	t.Run("legacy models prefix style into prompt", func(t *testing.T) {
		for _, modelID := range []string{"gemini-2.5-flash-preview-tts", "gemini-3.1-flash-tts-preview"} {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, googleAudioResponseJSON(t, googlePCMSecond()[:640], "audio/L16;rate=24000", ""))
			}))
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := googleTTSPayload(server.URL)
			payload.Model = modelID
			payload.Params = &app.TTSParams{Instructions: stringPtr("Say cheerfully")}
			if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
				server.Close()
				t.Fatalf("tts %s: %v", modelID, err)
			}
			part := overrideJSONMap(t, captured.body)["contents"].([]any)[0].(map[string]any)["parts"].([]any)[0].(map[string]any)
			if part["text"] != "Say cheerfully: Hello there" {
				server.Close()
				t.Fatalf("model %s part = %#v", modelID, part)
			}
			if _, exists := part["speechMetadata"]; exists {
				server.Close()
				t.Fatalf("model %s unexpected speechMetadata", modelID)
			}
			server.Close()
		}
	})

	t.Run("request model alias used in endpoint", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, googleAudioResponseJSON(t, googlePCMSecond()[:640], "audio/L16;rate=24000", ""))
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleTTSPayload(server.URL)
		payload.Model = "my-tts"
		payload.RequestModel = "gemini-3.8-flash-tts-001"
		if _, err := runtime.TextToSpeech(context.Background(), payload); err != nil {
			t.Fatalf("tts: %v", err)
		}
		if captured.path != "/v1beta/models/gemini-3.8-flash-tts-001:generateContent" {
			t.Fatalf("path = %q", captured.path)
		}
	})

	t.Run("token usage fallback and missing counts", func(t *testing.T) {
		server1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, googleAudioResponseJSON(
				t, googlePCMSecond()[:640], "audio/L16;rate=24000",
				`{"candidatesTokenCount":5,"promptTokenCount":2}`,
			))
		}))
		defer server1.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		result, err := runtime.TextToSpeech(context.Background(), googleTTSPayload(server1.URL))
		if err != nil {
			t.Fatalf("tts: %v", err)
		}
		if result.Usage == nil || result.Usage.OutputAudioTokens == nil ||
			*result.Usage.OutputAudioTokens != 5 || *result.Usage.TotalTokens != 7 {
			t.Fatalf("usage = %+v", result.Usage)
		}
		server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, googleAudioResponseJSON(
				t, googlePCMSecond()[:640], "audio/L16;rate=24000", `{"promptTokenCount":2}`,
			))
		}))
		defer server2.Close()
		result, err = runtime.TextToSpeech(context.Background(), googleTTSPayload(server2.URL))
		if err != nil {
			t.Fatalf("tts: %v", err)
		}
		if result.Usage == nil || result.Usage.InputCharacters == nil ||
			*result.Usage.InputCharacters != 11 || result.Usage.InputTextTokens != nil {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})
}

func TestGoogleTTSOverrideErrors(t *testing.T) {
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	t.Run("validation and credentials", func(t *testing.T) {
		payload := googleTTSPayload("http://127.0.0.1:9")
		payload.Params = &app.TTSParams{Format: stringPtr("opus")}
		_, err := runtime.TextToSpeech(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, `does not support the "opus" format`) {
			t.Fatalf("message = %q", typed.Message)
		}
		payload = googleTTSPayload("http://127.0.0.1:9")
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err = runtime.TextToSpeech(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
	})

	t.Run("safety block and missing audio", func(t *testing.T) {
		cases := []struct {
			name      string
			body      string
			errorType string
			contains  string
		}{
			{
				name:      "prompt blocked",
				body:      `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`,
				errorType: "content_moderation", contains: "Gemini blocked the speech request (PROHIBITED_CONTENT)",
			},
			{
				name:      "safety finish",
				body:      `{"candidates":[{"content":{"parts":[]},"finishReason":"SAFETY"}]}`,
				errorType: "content_moderation", contains: "finishReason: SAFETY",
			},
			{
				name:      "text only answer",
				body:      `{"candidates":[{"content":{"parts":[{"text":"I cannot"}]},"finishReason":"STOP"}]}`,
				errorType: "provider_biz_error", contains: "Gemini returned no audio (finishReason: STOP)",
			},
			{
				name:      "empty wav audio",
				body:      googleAudioResponseJSON(t, googleWAVBytes(nil, 24000, 1, 16), "audio/wav", ""),
				errorType: "provider_biz_error", contains: "Gemini returned empty audio",
			},
			{
				name: "mismatched part encodings",
				body: `{"candidates":[{"content":{"parts":[` +
					`{"inlineData":{"data":"` + base64.StdEncoding.EncodeToString(googlePCMSecond()[:640]) + `","mimeType":"audio/L16;rate=24000"}},` +
					`{"inlineData":{"data":"` + base64.StdEncoding.EncodeToString(googlePCMSecond()[:640]) + `","mimeType":"audio/L16;rate=16000"}}` +
					`]}}]}`,
				errorType: "provider_biz_error", contains: "different encodings",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.WriteString(w, tc.body)
				}))
				defer server.Close()
				_, err := runtime.TextToSpeech(context.Background(), googleTTSPayload(server.URL))
				typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
				if string(typed.ErrorType) != tc.errorType || !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
	})

	t.Run("HTTP error mapping", func(t *testing.T) {
		cases := []struct {
			name      string
			status    int
			body      string
			errorType string
			contains  string
		}{
			{
				name: "API key invalid", status: 400,
				body:      `{"error":{"code":400,"details":[{"reason":"API_KEY_INVALID"}],"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`,
				errorType: "invalid_api_key", contains: "Gemini API error (INVALID_ARGUMENT): API key not valid. Please pass a valid API key.",
			},
			{
				name: "quota exceeded", status: 429,
				body:      `{"error":{"code":429,"message":"You exceeded your current quota.","status":"RESOURCE_EXHAUSTED"}}`,
				errorType: "rate_limit_exceeded", contains: "Gemini API error (RESOURCE_EXHAUSTED): You exceeded your current quota.",
			},
			{
				name: "context window", status: 400,
				body:      `{"error":{"code":400,"message":"The input token count (9000) exceeds the maximum number of tokens allowed (8192).","status":"INVALID_ARGUMENT"}}`,
				errorType: "context_window_exceeded", contains: "exceeds the maximum number of tokens",
			},
			{
				name: "permission", status: 403,
				body:      `{"error":{"code":403,"message":"Forbidden","status":"PERMISSION_DENIED"}}`,
				errorType: "permission_denied", contains: "Forbidden",
			},
			{
				name: "not found", status: 404,
				body:      `{"error":{"code":404,"message":"Model not found","status":"NOT_FOUND"}}`,
				errorType: "model_not_found", contains: "Model not found",
			},
			{
				name: "unavailable", status: 503,
				body:      `{"error":{"code":503,"message":"Overloaded","status":"UNAVAILABLE"}}`,
				errorType: "provider_service_unavailable", contains: "Overloaded",
			},
			{
				name: "location", status: 400,
				body:      `{"error":{"code":400,"message":"User location is not supported for the API use.","status":"FAILED_PRECONDITION"}}`,
				errorType: "location_not_supported", contains: "location is not supported",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				}))
				defer server.Close()
				_, err := runtime.TextToSpeech(context.Background(), googleTTSPayload(server.URL))
				typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
				if string(typed.ErrorType) != tc.errorType || typed.StatusCode != tc.status ||
					!strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("error = %+v", typed)
				}
			})
		}
	})
}
