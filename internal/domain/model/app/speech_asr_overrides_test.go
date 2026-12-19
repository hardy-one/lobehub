package app_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
)

func googleASRPayload(baseURL string) app.ASRPayload {
	return app.ASRPayload{
		Provider: "google", Model: "gemini-2.5-flash", File: []byte{1, 2, 3},
		FileName: "speech.m4a", ContentType: "audio/mp4",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestGoogleASRInlineSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		_, _ = io.WriteString(w, `{
			"candidates":[{"content":{"parts":[{"text":"  你好，我感觉很不开心。  "}]},"finishReason":"STOP"}],
			"usageMetadata":{
				"candidatesTokenCount":5,
				"promptTokenCount":160,
				"promptTokensDetails":[{"modality":"AUDIO","tokenCount":150},{"modality":"TEXT","tokenCount":10}],
				"totalTokenCount":165
			}
		}`)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := googleASRPayload(server.URL)
	payload.Language = "zh"
	result, err := runtime.Transcribe(context.Background(), payload)
	if err != nil {
		t.Fatalf("google asr: %v", err)
	}
	if captured.path != "/v1beta/models/gemini-2.5-flash:generateContent" ||
		captured.headers.Get("x-goog-api-key") != testAPIKey ||
		captured.headers.Get("Content-Type") != "application/json" {
		t.Fatalf("request = %s headers=%#v", captured.path, captured.headers)
	}
	body := overrideJSONMap(t, captured.body)
	parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	audioPart := parts[0].(map[string]any)
	inline := audioPart["inlineData"].(map[string]any)
	wantData := base64.StdEncoding.EncodeToString([]byte{1, 2, 3})
	if inline["mimeType"] != "audio/mp4" || inline["data"] != wantData {
		t.Fatalf("inlineData = %#v", inline)
	}
	instruction := parts[1].(map[string]any)["text"].(string)
	if !strings.Contains(instruction, "Transcribe the speech in this audio verbatim") ||
		!strings.Contains(instruction, `The spoken language is "zh".`) {
		t.Fatalf("instruction = %q", instruction)
	}
	if result.Text != "你好，我感觉很不开心。" {
		t.Fatalf("text = %q", result.Text)
	}
	usage := result.Usage
	if usage == nil || usage.InputAudioTokens == nil || *usage.InputAudioTokens != 150 ||
		usage.InputTextTokens == nil || *usage.InputTextTokens != 10 ||
		usage.TotalInputTokens == nil || *usage.TotalInputTokens != 160 ||
		usage.TotalOutputTokens == nil || *usage.TotalOutputTokens != 5 ||
		usage.TotalTokens == nil || *usage.TotalTokens != 165 {
		t.Fatalf("usage = %+v", usage)
	}
}

func TestGoogleASRResponseVariantsAndMimeInference(t *testing.T) {
	t.Run("audioTranscription parts and wav mime inference", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"audioTranscription":{"text":" 帮我把登录页的按钮颜色改成蓝色。 "}}]},"finishReason":"STOP"}]}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleASRPayload(server.URL)
		payload.ContentType = ""
		payload.FileName = "speech.wav"
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("google asr: %v", err)
		}
		parts := overrideJSONMap(t, captured.body)["contents"].([]any)[0].(map[string]any)["parts"].([]any)
		inline := parts[0].(map[string]any)["inlineData"].(map[string]any)
		if inline["mimeType"] != "audio/wav" {
			t.Fatalf("mimeType = %#v", inline["mimeType"])
		}
		if result.Text != "帮我把登录页的按钮颜色改成蓝色。" {
			t.Fatalf("text = %q", result.Text)
		}
	})

	t.Run("default prompt and custom prompt override", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`)
		}))
		defer server.Close()
		runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
		payload := googleASRPayload(server.URL)
		payload.Prompt = "Custom instruction"
		if _, err := runtime.Transcribe(context.Background(), payload); err != nil {
			t.Fatalf("google asr: %v", err)
		}
		parts := overrideJSONMap(t, captured.body)["contents"].([]any)[0].(map[string]any)["parts"].([]any)
		if parts[1].(map[string]any)["text"] != "Custom instruction" {
			t.Fatalf("instruction = %#v", parts[1])
		}
	})
}

func TestGoogleASRFilesAPIUploadAndPoll(t *testing.T) {
	big := make([]byte, 15*1024*1024)
	var mu sync.Mutex
	var paths []string
	var uploadStartBody map[string]any
	var uploadStartHeaders http.Header
	var uploadHeaders http.Header
	var uploadBytes int
	var generateBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			captured := captureOverrideHTTP(r)
			uploadStartHeaders = captured.headers
			uploadStartBody = overrideJSONMap(t, captured.body)
			w.Header().Set("x-goog-upload-url", "http://"+r.Host+"/upload/session/1")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/1":
			uploadHeaders = r.Header.Clone()
			u := captureOverrideHTTP(r)
			uploadBytes = len(u.body)
			w.Header().Set("x-goog-upload-status", "final")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"file":{"name":"files/xyz","mimeType":"audio/mp4","state":"PROCESSING"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/xyz":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"files/xyz","mimeType":"audio/mp4","state":"ACTIVE","uri":"http://`+r.Host+`/files/xyz"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/models/gemini-2.5-flash:generateContent":
			captured := captureOverrideHTTP(r)
			generateBody = overrideJSONMap(t, captured.body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"big transcript"}]}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	payload := googleASRPayload(server.URL)
	payload.File = big
	payload.ContentType = "audio/mp4"
	payload.FileName = "long.m4a"
	result, err := runtime.Transcribe(context.Background(), payload)
	if err != nil {
		t.Fatalf("google asr upload: %v", err)
	}
	if result.Text != "big transcript" {
		t.Fatalf("text = %q", result.Text)
	}
	if len(paths) != 4 || paths[0] != "POST /upload/v1beta/files" ||
		paths[1] != "POST /upload/session/1" ||
		paths[2] != "GET /v1beta/files/xyz" ||
		paths[3] != "POST /v1beta/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("paths = %#v", paths)
	}
	if uploadStartHeaders.Get("X-Goog-Upload-Protocol") != "resumable" ||
		uploadStartHeaders.Get("X-Goog-Upload-Command") != "start" ||
		uploadStartHeaders.Get("X-Goog-Upload-Header-Content-Length") != "15728640" ||
		uploadStartHeaders.Get("X-Goog-Upload-Header-Content-Type") != "audio/mp4" {
		t.Fatalf("start headers = %#v", uploadStartHeaders)
	}
	fileMeta := uploadStartBody["file"].(map[string]any)
	if fileMeta["sizeBytes"] != "15728640" || fileMeta["mimeType"] != "audio/mp4" {
		t.Fatalf("start body = %#v", uploadStartBody)
	}
	if uploadHeaders.Get("X-Goog-Upload-Command") != "upload, finalize" ||
		uploadHeaders.Get("X-Goog-Upload-Offset") != "0" ||
		uploadBytes != len(big) {
		t.Fatalf("upload headers=%#v bytes=%d", uploadHeaders, uploadBytes)
	}
	parts := generateBody["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	fileData := parts[0].(map[string]any)["fileData"].(map[string]any)
	if fileData["fileUri"] != server.URL+"/files/xyz" || fileData["mimeType"] != "audio/mp4" {
		t.Fatalf("fileData = %#v", fileData)
	}
	if _, exists := parts[0].(map[string]any)["inlineData"]; exists {
		t.Fatalf("unexpected inlineData: %#v", parts[0])
	}
}

func TestGoogleASRErrors(t *testing.T) {
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	t.Run("HTTP error mapping and redaction", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":400,"details":[{"reason":"API_KEY_INVALID"}],"message":"API key not valid `+testAPIKey+`","status":"INVALID_ARGUMENT"}}`)
		}))
		defer server.Close()
		payload := googleASRPayload(server.URL)
		_, err := runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.ErrorType != "invalid_api_key" || typed.StatusCode != 400 {
			t.Fatalf("error = %+v", typed)
		}
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "body", string(typed.Body))
	})

	t.Run("missing credentials and upload failure", func(t *testing.T) {
		payload := googleASRPayload("http://127.0.0.1:9")
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err := runtime.Transcribe(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)

		big := make([]byte, 15*1024*1024)
		badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/upload/v1beta/files" {
				w.Header().Set("x-goog-upload-url", "http://"+r.Host+"/upload/session")
				return
			}
			if r.URL.Path == "/upload/session" {
				w.Header().Set("x-goog-upload-status", "active")
				_, _ = io.WriteString(w, `{"file":{"name":"files/abc","state":"ACTIVE","uri":"x"}}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer badServer.Close()
		payload = googleASRPayload(badServer.URL)
		payload.File = big
		_, err = runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "Upload status is not finalized") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}

func azureASRPayload(baseURL string) app.ASRPayload {
	return app.ASRPayload{
		Provider: "azure", Model: "gpt-4o-transcribe", File: testMP3Bytes, FileName: "speech.mp3",
		Language: "en", Prompt: "context", ResponseFormat: "json",
		Temperature: float64Ptr(0.5),
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func TestAzureASRSuccessAndRequestShape(t *testing.T) {
	var captured overrideHTTPCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureOverrideHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"你好世界","usage":{"input_tokens":151,"output_tokens":12,"total_tokens":163,"type":"tokens"}}`)
	}))
	defer server.Close()
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	result, err := runtime.Transcribe(context.Background(), azureASRPayload(server.URL+"/"))
	if err != nil {
		t.Fatalf("azure asr: %v", err)
	}
	if captured.path != "/openai/deployments/gpt-4o-transcribe/audio/transcriptions" ||
		captured.rawQuery != "api-version=2025-03-01-preview" ||
		captured.headers.Get("api-key") != testAPIKey ||
		captured.headers.Get("Authorization") != "" {
		t.Fatalf("request = %s?%s headers=%#v", captured.path, captured.rawQuery, captured.headers)
	}
	fields, files := parseASRMultipart(t, captured.headers.Get("Content-Type"), captured.body)
	if fields["model"][0] != "gpt-4o-transcribe" || fields["language"][0] != "en" ||
		fields["prompt"][0] != "context" || fields["response_format"][0] != "json" ||
		fields["temperature"][0] != "0.5" {
		t.Fatalf("fields = %#v", fields)
	}
	if len(files) != 1 || files[0].fieldName != "file" || files[0].filename != "speech.mp3" ||
		files[0].contentType != "audio/mpeg" || string(files[0].data) != string(testMP3Bytes) {
		t.Fatalf("files = %#v", files)
	}
	usage := result.Usage
	if result.Text != "你好世界" || usage == nil ||
		usage.InputAudioTokens == nil || *usage.InputAudioTokens != 151 ||
		usage.InputTextTokens == nil || *usage.InputTextTokens != 0 ||
		usage.OutputTextTokens == nil || *usage.OutputTextTokens != 12 ||
		usage.TotalInputTokens == nil || *usage.TotalInputTokens != 151 ||
		usage.TotalOutputTokens == nil || *usage.TotalOutputTokens != 12 ||
		usage.TotalTokens == nil || *usage.TotalTokens != 163 {
		t.Fatalf("result = %+v usage=%+v", result, usage)
	}
}

func TestAzureASRURLNormalizationAndRequestModel(t *testing.T) {
	cases := []struct {
		name    string
		baseURL func(string) string
		path    string
		model   string
		reqMod  string
	}{
		{
			name: "openai v1 base", baseURL: func(u string) string { return u + "/openai/v1/" },
			path:  "/openai/deployments/gpt-4o-mini-transcribe/audio/transcriptions",
			model: "gpt-4o-mini-transcribe",
		},
		{
			name: "cognitiveservices root", baseURL: func(u string) string { return u + "/" },
			path:  "/openai/deployments/prod-mini-transcribe/audio/transcriptions",
			model: "gpt-4o-mini-transcribe", reqMod: "prod-mini-transcribe",
		},
		{
			name: "custom path prefix", baseURL: func(u string) string { return u + "/custom" },
			path:  "/custom/openai/deployments/gpt-4o-mini-transcribe/audio/transcriptions",
			model: "gpt-4o-mini-transcribe",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured overrideHTTPCapture
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				captured = captureOverrideHTTP(r)
				_, _ = io.WriteString(w, `{"text":"ok"}`)
			}))
			defer server.Close()
			runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
			payload := azureASRPayload(tc.baseURL(server.URL))
			payload.Model = tc.model
			payload.RequestModel = tc.reqMod
			if _, err := runtime.Transcribe(context.Background(), payload); err != nil {
				t.Fatalf("azure asr: %v", err)
			}
			if captured.path != tc.path {
				t.Fatalf("path = %q want %q", captured.path, tc.path)
			}
		})
	}
}

func TestAzureASRErrorsAndPlainText(t *testing.T) {
	runtime := newEmbeddedSpeechRuntime(t, app.SpeechOptions{})
	t.Run("DeploymentNotFound mapping and redaction", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"DeploymentNotFound","message":"Deployment not found for `+testAPIKey+`"}}`)
		}))
		defer server.Close()
		payload := azureASRPayload(server.URL)
		payload.Model = "gpt-4o-transcribe"
		payload.RequestModel = "prod-transcribe"
		_, err := runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != 404 || typed.Code != "DeploymentNotFound" ||
			!strings.Contains(typed.Message, "Deployment not found") {
			t.Fatalf("error = %+v", typed)
		}
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "body", string(typed.Body))
	})

	t.Run("plain text transcript", func(t *testing.T) {
		var captured overrideHTTPCapture
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured = captureOverrideHTTP(r)
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "hello transcript")
		}))
		defer server.Close()
		payload := azureASRPayload(server.URL)
		payload.ResponseFormat = "text"
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("azure asr: %v", err)
		}
		if result.Text != "hello transcript" || captured.rawQuery != "api-version=2025-03-01-preview" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("missing credentials and base URL", func(t *testing.T) {
		payload := azureASRPayload("http://127.0.0.1:9")
		payload.Credentials = model.Credential{BaseURL: "http://127.0.0.1:9"}
		_, err := runtime.Transcribe(context.Background(), payload)
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)

		payload = azureASRPayload("")
		_, err = runtime.Transcribe(context.Background(), payload)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if !strings.Contains(typed.Message, "no base URL resolved") {
			t.Fatalf("message = %q", typed.Message)
		}
	})
}
