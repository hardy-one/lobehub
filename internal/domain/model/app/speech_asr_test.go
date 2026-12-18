package app_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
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

type asrCapturedRequest struct {
	path     string
	headers  http.Header
	fields   map[string][]string
	files    []multipartFile
	rawBytes int
}

func parseASRMultipart(t *testing.T, contentType string, body []byte) (map[string][]string, []multipartFile) {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type = %q, err = %v", contentType, err)
	}
	reader := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
	fields := map[string][]string{}
	files := []multipartFile{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read multipart: %v", err)
		}
		payload, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		if part.FileName() != "" {
			files = append(files, multipartFile{
				fieldName:   part.FormName(),
				filename:    part.FileName(),
				contentType: part.Header.Get("Content-Type"),
				data:        payload,
			})
		} else {
			fields[part.FormName()] = append(fields[part.FormName()], string(payload))
		}
	}
	return fields, files
}

func newASRCaptureServer(t *testing.T, status int, responseContentType, responseBody string) (*httptest.Server, *[]asrCapturedRequest) {
	t.Helper()
	captured := make([]asrCapturedRequest, 0, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		fields, files := parseASRMultipart(t, r.Header.Get("Content-Type"), raw)
		captured = append(captured, asrCapturedRequest{
			path:     r.URL.Path,
			headers:  r.Header.Clone(),
			fields:   fields,
			files:    files,
			rawBytes: len(raw),
		})
		w.Header().Set("Content-Type", responseContentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, responseBody)
	}))
	t.Cleanup(server.Close)
	return server, &captured
}

func TestTranscribeMultipartRequestAndResponse(t *testing.T) {
	server, capturedPtr := newASRCaptureServer(
		t,
		http.StatusOK,
		"application/json",
		`{"text":"hello world","usage":{"input_token_details":{"audio_tokens":50,"text_tokens":9},"input_tokens":59,"output_tokens":21,"total_tokens":80}}`,
	)
	runtime := newSpeechRuntime(t, app.SpeechOptions{})
	payload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes)
	payload.RequestModel = "whisper-1-mapped"
	payload.Language = "en"
	payload.Prompt = "context"
	payload.ResponseFormat = "json"
	payload.Temperature = float64Ptr(0.5)
	result, err := runtime.Transcribe(context.Background(), payload)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if result.Text != "hello world" {
		t.Fatalf("text = %q", result.Text)
	}
	usage := result.Usage
	if usage == nil || usage.InputAudioTokens == nil || *usage.InputAudioTokens != 50 ||
		usage.InputTextTokens == nil || *usage.InputTextTokens != 9 ||
		usage.OutputTextTokens == nil || *usage.OutputTextTokens != 21 ||
		usage.TotalInputTokens == nil || *usage.TotalInputTokens != 59 ||
		usage.TotalOutputTokens == nil || *usage.TotalOutputTokens != 21 ||
		usage.TotalTokens == nil || *usage.TotalTokens != 80 {
		t.Fatalf("usage = %+v", usage)
	}
	if len(*capturedPtr) != 1 {
		t.Fatalf("requests = %d", len(*capturedPtr))
	}
	got := (*capturedPtr)[0]
	if got.path != "/v1/audio/transcriptions" {
		t.Fatalf("path = %q", got.path)
	}
	if got.headers.Get("Authorization") != "Bearer "+testAPIKey {
		t.Fatalf("auth = %q", got.headers.Get("Authorization"))
	}
	if got.headers.Get("Accept") != "application/json" {
		t.Fatalf("accept = %q", got.headers.Get("Accept"))
	}
	if got.fields["model"][0] != "whisper-1-mapped" || got.fields["language"][0] != "en" ||
		got.fields["prompt"][0] != "context" || got.fields["response_format"][0] != "json" ||
		got.fields["temperature"][0] != "0.5" {
		t.Fatalf("fields = %#v", got.fields)
	}
	if len(got.files) != 1 {
		t.Fatalf("files = %#v", got.files)
	}
	file := got.files[0]
	if file.fieldName != "file" || file.filename != "speech.mp3" ||
		file.contentType != "audio/mpeg" || string(file.data) != string(testMP3Bytes) {
		t.Fatalf("file = %+v", file)
	}
}

func TestTranscribeMultipartDefaultsAndContentTypes(t *testing.T) {
	cases := []struct {
		name        string
		payload     app.ASRPayload
		wantType    string
		wantName    string
		wantBytes   []byte
		absentField string
	}{
		{
			name: "minimal file with sniffed wav bytes",
			payload: app.ASRPayload{
				File: testWAVBytes,
			},
			wantType:    "audio/wav",
			wantName:    "audio",
			wantBytes:   testWAVBytes,
			absentField: "response_format",
		},
		{
			name: "filename extension fallback",
			payload: app.ASRPayload{
				File:     []byte("not really audio"),
				FileName: "clip.flac",
			},
			wantType:  "audio/flac",
			wantName:  "clip.flac",
			wantBytes: []byte("not really audio"),
		},
		{
			name: "declared content type fallback",
			payload: app.ASRPayload{
				File:        []byte("raw pcm"),
				FileName:    "clip.raw",
				ContentType: "audio/pcm",
			},
			wantType:  "audio/pcm",
			wantName:  "clip.raw",
			wantBytes: []byte("raw pcm"),
		},
		{
			name: "oggs bytes sniffed",
			payload: app.ASRPayload{
				File:     testOGGBytes,
				FileName: "clip.ogg",
			},
			wantType:  "audio/ogg",
			wantName:  "clip.ogg",
			wantBytes: testOGGBytes,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, capturedPtr := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"ok"}`)
			runtime := newSpeechRuntime(t, app.SpeechOptions{})
			payload := tc.payload
			payload.Provider = "openai"
			payload.Model = "whisper-1"
			payload.Credentials = model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"}
			result, err := runtime.Transcribe(context.Background(), payload)
			if err != nil {
				t.Fatalf("transcribe: %v", err)
			}
			if result.Text != "ok" {
				t.Fatalf("text = %q", result.Text)
			}
			got := (*capturedPtr)[0]
			if got.fields["model"][0] != "whisper-1" {
				t.Fatalf("model field = %#v", got.fields["model"])
			}
			if tc.absentField != "" {
				if _, exists := got.fields[tc.absentField]; exists {
					t.Fatalf("expected %q to be omitted: %#v", tc.absentField, got.fields)
				}
			}
			file := got.files[0]
			if file.contentType != tc.wantType || file.filename != tc.wantName ||
				string(file.data) != string(tc.wantBytes) {
				t.Fatalf("file = %+v, want type=%s name=%s", file, tc.wantType, tc.wantName)
			}
		})
	}
}

func TestTranscribeResponseFormatsAndUsage(t *testing.T) {
	t.Run("verbose_json exposes segments, language, duration and task", func(t *testing.T) {
		body := `{
			"text":"你好 world",
			"task":"transcribe",
			"language":"zh",
			"duration":2.5,
			"segments":[
				{"id":0,"seek":0,"start":0.0,"end":1.2,"text":"你好","tokens":[1,2],"temperature":0.0,"avg_logprob":-0.1,"compression_ratio":1.2,"no_speech_prob":0.01},
				{"id":1,"seek":0,"start":1.2,"end":2.5,"text":" world"}
			],
			"usage":{"input_tokens":151,"output_tokens":0,"total_tokens":151}
		}`
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", body)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseASRPayload("openai", "gpt-4o-transcribe", server.URL+"/v1", testMP3Bytes)
		payload.ResponseFormat = "verbose_json"
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if result.Text != "你好 world" || result.Task != "transcribe" ||
			result.Language != "zh" || result.Duration == nil || *result.Duration != 2.5 {
			t.Fatalf("result = %+v", result)
		}
		if len(result.Segments) != 2 || result.Segments[0].Text != "你好" ||
			result.Segments[0].Start != 0 || result.Segments[0].End != 1.2 ||
			result.Segments[0].AvgLogprob == nil || *result.Segments[0].AvgLogprob != -0.1 ||
			result.Segments[1].ID != 1 || result.Segments[1].Text != " world" {
			t.Fatalf("segments = %+v", result.Segments)
		}
		// Unsplit input is billed as audio; missing output defaults to zero.
		usage := result.Usage
		if usage == nil || usage.InputAudioTokens == nil || *usage.InputAudioTokens != 151 ||
			usage.InputTextTokens == nil || *usage.InputTextTokens != 0 ||
			usage.OutputTextTokens == nil || *usage.OutputTextTokens != 0 ||
			usage.TotalTokens == nil || *usage.TotalTokens != 151 {
			t.Fatalf("usage = %+v", usage)
		}
	})

	t.Run("plain text formats return raw body", func(t *testing.T) {
		cases := []struct {
			format string
			body   string
		}{
			{"text", "hello plain text"},
			{"srt", "1\n00:00:00,000 --> 00:00:01,000\nhello\n"},
			{"vtt", "WEBVTT\n\n00:00.000 --> 00:01.000\nhello\n"},
		}
		for _, tc := range cases {
			t.Run(tc.format, func(t *testing.T) {
				server, _ := newASRCaptureServer(t, http.StatusOK, "text/plain; charset=utf-8", tc.body)
				runtime := newSpeechRuntime(t, app.SpeechOptions{})
				payload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes)
				payload.ResponseFormat = tc.format
				result, err := runtime.Transcribe(context.Background(), payload)
				if err != nil {
					t.Fatalf("transcribe: %v", err)
				}
				if result.Text != tc.body {
					t.Fatalf("text = %q, want %q", result.Text, tc.body)
				}
			})
		}
	})

	t.Run("json string response and empty transcript", func(t *testing.T) {
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", `"just text"`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		result, err := runtime.Transcribe(context.Background(), baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes))
		if err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if result.Text != "just text" {
			t.Fatalf("text = %q", result.Text)
		}
	})

	t.Run("explicit empty text is valid", func(t *testing.T) {
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":""}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		result, err := runtime.Transcribe(context.Background(), baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes))
		if err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if result.Text != "" || result.Usage != nil {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("usage conversion variants", func(t *testing.T) {
		cases := []struct {
			name      string
			usage     string
			wantNil   bool
			wantAudio int64
			wantText  int64
			wantOut   int64
			wantTotal int64
		}{
			{
				name:      "modality split",
				usage:     `{"input_token_details":{"audio_tokens":50,"text_tokens":9},"input_tokens":59,"output_tokens":21,"total_tokens":80}`,
				wantAudio: 50, wantText: 9, wantOut: 21, wantTotal: 80,
			},
			{
				name:      "unsplit gateway input billed as audio",
				usage:     `{"input_tokens":151,"output_tokens":0,"total_tokens":151}`,
				wantAudio: 151, wantText: 0, wantOut: 0, wantTotal: 151,
			},
			{
				name:      "explicit zero audio tokens preserved and total derived",
				usage:     `{"input_token_details":{"audio_tokens":0,"text_tokens":10},"input_tokens":10,"output_tokens":5}`,
				wantAudio: 0, wantText: 10, wantOut: 5, wantTotal: 15,
			},
			{
				name:    "duration billed yields no usage",
				usage:   `{"type":"duration","seconds":6}`,
				wantNil: true,
			},
			{
				name:    "malformed usage yields no usage",
				usage:   `{"type":"tokens","input_tokens":"many"}`,
				wantNil: true,
			},
			{
				name:    "null usage yields no usage",
				usage:   `null`,
				wantNil: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _ := newASRCaptureServer(
					t,
					http.StatusOK,
					"application/json",
					fmt.Sprintf(`{"text":"hi","usage":%s}`, tc.usage),
				)
				runtime := newSpeechRuntime(t, app.SpeechOptions{})
				result, err := runtime.Transcribe(context.Background(), baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes))
				if err != nil {
					t.Fatalf("transcribe: %v", err)
				}
				if tc.wantNil {
					if result.Usage != nil {
						t.Fatalf("usage should be nil: %+v", result.Usage)
					}
					return
				}
				usage := result.Usage
				if usage == nil || usage.InputAudioTokens == nil ||
					*usage.InputAudioTokens != tc.wantAudio ||
					usage.InputTextTokens == nil || *usage.InputTextTokens != tc.wantText ||
					usage.OutputTextTokens == nil || *usage.OutputTextTokens != tc.wantOut ||
					usage.TotalTokens == nil || *usage.TotalTokens != tc.wantTotal {
					t.Fatalf("usage = %+v", usage)
				}
			})
		}
	})

	t.Run("malformed json, empty body, missing text, and business error", func(t *testing.T) {
		cases := []struct {
			name        string
			contentType string
			status      int
			body        string
			kind        app.ErrorKind
			contains    string
		}{
			{
				"malformed json",
				"application/json",
				http.StatusOK,
				`{"text":`,
				app.ErrorKindSpeechResponseInvalid,
				"malformed JSON",
			},
			{
				"empty body",
				"application/json",
				http.StatusOK,
				``,
				app.ErrorKindSpeechResponseInvalid,
				"empty response body",
			},
			{
				"missing text field",
				"application/json",
				http.StatusOK,
				`{"language":"en"}`,
				app.ErrorKindSpeechResponseInvalid,
				"missing text field",
			},
			{
				"business error envelope on 2xx",
				"application/json",
				http.StatusOK,
				`{"error":{"message":"quota exceeded","type":"quota_error","code":"insufficient_quota"}}`,
				app.ErrorKindUpstreamBiz,
				"quota exceeded",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				server, _ := newASRCaptureServer(t, tc.status, tc.contentType, tc.body)
				runtime := newSpeechRuntime(t, app.SpeechOptions{})
				_, err := runtime.Transcribe(
					context.Background(),
					baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes),
				)
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})
}

func TestTranscribeAudioSources(t *testing.T) {
	t.Run("data URI source", func(t *testing.T) {
		server, capturedPtr := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"from data"}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := app.ASRPayload{
			Provider:    "openai",
			Model:       "whisper-1",
			FileURL:     "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(testWAVBytes),
			FileName:    "clip.wav",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL + "/v1"},
		}
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if result.Text != "from data" {
			t.Fatalf("text = %q", result.Text)
		}
		file := (*capturedPtr)[0].files[0]
		if file.contentType != "audio/wav" || file.filename != "clip.wav" ||
			string(file.data) != string(testWAVBytes) {
			t.Fatalf("file = %+v", file)
		}
	})

	t.Run("remote URL source is fetched once through SSRF guard", func(t *testing.T) {
		var audioHits atomic.Int64
		audioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			audioHits.Add(1)
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(testMP3Bytes)
		}))
		defer audioServer.Close()
		apiServer, capturedPtr := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"from url"}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := app.ASRPayload{
			Provider:    "openai",
			Model:       "whisper-1",
			FileURL:     audioServer.URL + "/clips/speech.wav",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: apiServer.URL + "/v1"},
		}
		result, err := runtime.Transcribe(context.Background(), payload)
		if err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if result.Text != "from url" || audioHits.Load() != 1 {
			t.Fatalf("text=%q hits=%d", result.Text, audioHits.Load())
		}
		file := (*capturedPtr)[0].files[0]
		if file.filename != "speech.wav" || file.contentType != "audio/mpeg" ||
			string(file.data) != string(testMP3Bytes) {
			t.Fatalf("file = %+v", file)
		}
	})
}

func TestTranscribeAudioSourceGuardrails(t *testing.T) {
	t.Run("SSRF blocks metadata and loopback before fetch", func(t *testing.T) {
		var apiHits, audioHits atomic.Int64
		audioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			audioHits.Add(1)
			_, _ = w.Write(testMP3Bytes)
		}))
		defer audioServer.Close()
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			apiHits.Add(1)
			return speechBodyResponse(http.StatusOK, "application/json", []byte(`{"text":"should not"}`)), nil
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{
			SSRFClient: publicHostSSRF(t),
			HTTPClient: client,
		})
		for _, rawURL := range []string{
			"http://169.254.169.254/latest/meta-data/audio.mp3",
			audioServer.URL + "/speech.mp3",
		} {
			payload := baseASRPayload("openai", "whisper-1", "https://api.example.test/v1", nil)
			payload.File = nil
			payload.FileName = ""
			payload.FileURL = rawURL
			_, err := runtime.Transcribe(context.Background(), payload)
			typed := requireErrorKind(t, err, app.ErrorKindAudioReferenceBlocked)
			if strings.Contains(typed.Error(), "169.254.169.254") ||
				strings.Contains(typed.Error(), "127.0.0.1") {
				t.Fatalf("leaked internal URL: %q", typed.Error())
			}
		}
		if audioHits.Load() != 0 || apiHits.Load() != 0 {
			t.Fatalf("audio hits=%d api hits=%d, want 0/0", audioHits.Load(), apiHits.Load())
		}
	})

	t.Run("invalid sources are typed", func(t *testing.T) {
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		base := baseASRPayload("openai", "whisper-1", "http://127.0.0.1:9/v1", nil)
		base.File = nil
		base.FileName = ""
		cases := []struct {
			name     string
			mutate   func(*app.ASRPayload)
			kind     app.ErrorKind
			contains string
		}{
			{
				"neither source",
				func(p *app.ASRPayload) {},
				app.ErrorKindInvalidInput,
				"audio file is required",
			},
			{
				"both sources",
				func(p *app.ASRPayload) {
					p.File = testMP3Bytes
					p.FileURL = "https://example.test/a.mp3"
				},
				app.ErrorKindInvalidInput,
				"either file bytes or fileUrl",
			},
			{
				"unsupported scheme",
				func(p *app.ASRPayload) { p.FileURL = "ftp://example.test/a.mp3" },
				app.ErrorKindAudioReferenceFailed,
				"unsupported audio URL",
			},
			{
				"data URI without base64",
				func(p *app.ASRPayload) { p.FileURL = "data:audio/mpeg,raw" },
				app.ErrorKindAudioReferenceFailed,
				"doesn't contain base64 data",
			},
			{
				"data URI malformed base64",
				func(p *app.ASRPayload) { p.FileURL = "data:audio/mpeg;base64,@@@" },
				app.ErrorKindAudioReferenceFailed,
				"doesn't contain base64 data",
			},
			{
				"unsupported content type",
				func(p *app.ASRPayload) {
					p.File = []byte("plain text")
					p.FileName = "notes.txt"
					p.ContentType = "text/plain"
				},
				app.ErrorKindAudioReferenceFailed,
				"content type",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				payload := base
				tc.mutate(&payload)
				_, err := runtime.Transcribe(context.Background(), payload)
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("size limits for bytes, data URI and remote fetch", func(t *testing.T) {
		audioBytes := make([]byte, 100)
		copy(audioBytes, []byte("ID3"))
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"ok"}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{
			Limits: app.SpeechLimits{MaxAudioBytes: 50},
		})

		bytesPayload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", audioBytes)
		_, err := runtime.Transcribe(context.Background(), bytesPayload)
		typed := requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "exceeds the 50-byte limit") {
			t.Fatalf("message = %q", typed.Message)
		}

		dataPayload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", nil)
		dataPayload.File = nil
		dataPayload.FileName = ""
		dataPayload.FileURL = "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString(audioBytes)
		_, err = runtime.Transcribe(context.Background(), dataPayload)
		typed = requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "exceeds the 50-byte limit") {
			t.Fatalf("message = %q", typed.Message)
		}

		bigAudio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(audioBytes)
		}))
		defer bigAudio.Close()
		urlPayload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", nil)
		urlPayload.File = nil
		urlPayload.FileName = ""
		urlPayload.FileURL = bigAudio.URL + "/a.mp3"
		_, err = runtime.Transcribe(context.Background(), urlPayload)
		typed = requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "exceeds the 50-byte limit") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("remote fetch failures are typed and redacted", func(t *testing.T) {
		var mode atomic.Value
		mode.Store("404")
		audioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch mode.Load().(string) {
			case "404":
				w.WriteHeader(http.StatusNotFound)
			case "wrong-type":
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte("not audio"))
			case "slow":
				<-r.Context().Done()
			}
		}))
		defer audioServer.Close()
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"ok"}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{
			Limits: app.SpeechLimits{FetchTimeout: 30 * time.Millisecond},
		})
		call := func() error {
			payload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", nil)
			payload.File = nil
			payload.FileName = ""
			payload.FileURL = audioServer.URL + "/missing.mp3"
			_, err := runtime.Transcribe(context.Background(), payload)
			return err
		}
		err := call()
		typed := requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "HTTP 404") || strings.Contains(typed.Error(), audioServer.URL) {
			t.Fatalf("message = %q", typed.Message)
		}

		mode.Store("wrong-type")
		err = call()
		typed = requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "content type") {
			t.Fatalf("message = %q", typed.Message)
		}

		mode.Store("slow")
		err = call()
		typed = requireErrorKind(t, err, app.ErrorKindAudioReferenceFailed)
		if !strings.Contains(typed.Message, "timed out") {
			t.Fatalf("message = %q", typed.Message)
		}
	})

	t.Run("cancellation during audio fetch returns canceled", func(t *testing.T) {
		started := make(chan struct{}, 1)
		audioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		}))
		defer audioServer.Close()
		server, _ := newASRCaptureServer(t, http.StatusOK, "application/json", `{"text":"ok"}`)
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		payload := baseASRPayload("openai", "whisper-1", server.URL+"/v1", nil)
		payload.File = nil
		payload.FileName = ""
		payload.FileURL = audioServer.URL + "/slow.mp3"
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-started
			cancel()
		}()
		_, err := runtime.Transcribe(ctx, payload)
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", err)
		}
	})
}

func TestTranscribeAssemblyOverrideAndTrace(t *testing.T) {
	var (
		gotHeader atomic.Value
		gotPath   atomic.Value
		gotTrace  atomic.Value
		hits      atomic.Int64
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotHeader.Store(r.Header.Clone())
		gotPath.Store(r.URL.Path)
		gotTrace.Store(r.Header.Get("traceparent"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"mapped"}`)
	}))
	defer server.Close()
	exporter, tracer := newSpanRecorder(t)
	registry := customSpeechRegistry(t, server.URL+"/override/v1")
	runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry, Tracer: tracer})
	payload := baseASRPayload("custom", "speech-override", "https://unused.example.test/v1", testMP3Bytes)
	payload.ExtraHeaders = map[string]string{
		"X-Provider": "caller-override",
		"X-Caller":   "caller-value",
	}
	result, err := runtime.Transcribe(context.Background(), payload)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if result.Text != "mapped" || hits.Load() != 1 {
		t.Fatalf("text=%q hits=%d", result.Text, hits.Load())
	}
	if gotPath.Load().(string) != "/override/v1/audio/transcriptions" {
		t.Fatalf("path = %q", gotPath.Load())
	}
	header := gotHeader.Load().(http.Header)
	if header.Get("Authorization") != "Bearer "+testAPIKey ||
		header.Get("X-Provider") != "caller-override" ||
		header.Get("X-Model") != "model-header" ||
		header.Get("X-Caller") != "caller-value" {
		t.Fatalf("headers = %#v", header)
	}
	if gotTrace.Load().(string) == "" {
		t.Fatalf("traceparent not injected")
	}
	spans := exporter.snapshot()
	if len(spans) != 1 || spans[0].Name() != "model.speech.transcribe" {
		t.Fatalf("spans = %#v", spans)
	}
	attributes := map[attribute.Key]string{}
	for _, attr := range spans[0].Attributes() {
		attributes[attr.Key] = attr.Value.AsString()
	}
	if attributes["provider"] != "custom" || attributes["model"] != "speech-override" ||
		attributes["protocol"] != "openai_chat" {
		t.Fatalf("span attrs = %#v", attributes)
	}
}

func TestTranscribeErrorsAndCapabilities(t *testing.T) {

	t.Run("validation and capabilities", func(t *testing.T) {
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		cases := []struct {
			name     string
			payload  app.ASRPayload
			kind     app.ErrorKind
			contains string
		}{
			{
				name: "missing provider",
				payload: app.ASRPayload{
					Model: "whisper-1", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindInvalidInput,
				contains: "provider is required",
			},
			{
				name: "missing model",
				payload: app.ASRPayload{
					Provider: "openai", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindInvalidInput,
				contains: "model is required",
			},
			{
				name: "unknown provider",
				payload: app.ASRPayload{
					Provider: "missing", Model: "whisper-1", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindUnknownProvider,
				contains: "unknown provider",
			},
			{
				name: "capability stt false",
				payload: app.ASRPayload{
					Provider: "ttsonly", Model: "whisper-1", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindSpeechUnsupported,
				contains: "does not support speech transcription",
			},
			{
				name: "adapter provider",
				payload: app.ASRPayload{
					Provider: "adapter", Model: "whisper-1", File: testMP3Bytes,
				},
				kind:     app.ErrorKindSpeechUnsupported,
				contains: "requires dedicated adapter",
			},
			{
				name: "non-openai protocol",
				payload: app.ASRPayload{
					Provider: "gem", Model: "whisper-1", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindSpeechUnsupported,
				contains: "not OpenAI-compatible",
			},
			{
				name: "invalid responseFormat",
				payload: app.ASRPayload{
					Provider: "openai", Model: "whisper-1", File: testMP3Bytes,
					ResponseFormat: "yaml",
					Credentials:    model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindInvalidInput,
				contains: "invalid responseFormat",
			},
			{
				name: "invalid temperature",
				payload: app.ASRPayload{
					Provider: "openai", Model: "whisper-1", File: testMP3Bytes,
					Temperature: float64Ptr(1.5),
					Credentials: model.Credential{APIKey: testAPIKey},
				},
				kind:     app.ErrorKindInvalidInput,
				contains: "temperature must be between 0 and 1",
			},
			{
				name: "missing credentials",
				payload: app.ASRPayload{
					Provider: "openai", Model: "whisper-1", File: testMP3Bytes,
				},
				kind:     app.ErrorKindCredentialsMissing,
				contains: "credential is missing",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := runtime.Transcribe(context.Background(), tc.payload)
				typed := requireErrorKind(t, err, tc.kind)
				if !strings.Contains(typed.Message, tc.contains) {
					t.Fatalf("message = %q, want %q", typed.Message, tc.contains)
				}
			})
		}
	})

	t.Run("embedded registry ASR override gaps", func(t *testing.T) {
		registry, err := providers.Load()
		if err != nil {
			t.Fatalf("load embedded manifests: %v", err)
		}
		runtime := newSpeechRuntime(t, app.SpeechOptions{Registry: registry})
		for _, providerID := range []string{"google", "xiaomimimo", "azure"} {
			t.Run(providerID, func(t *testing.T) {
				_, err := runtime.Transcribe(context.Background(), app.ASRPayload{
					Provider: providerID, Model: "asr-model", File: testMP3Bytes,
					Credentials: model.Credential{APIKey: testAPIKey},
				})
				typed := requireErrorKind(t, err, app.ErrorKindSpeechUnsupported)
				if !strings.Contains(typed.Message, "dedicated override") ||
					!strings.Contains(typed.Message, "not implemented") {
					t.Fatalf("message = %q", typed.Message)
				}
			})
		}
	})

	t.Run("upstream errors map and redact", func(t *testing.T) {
		errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-request-id", "req-asr-1")
			switch r.URL.Path {
			case "/v1/audio/transcriptions":
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(fmt.Sprintf(
					`{"error":{"message":"invalid key %s","type":"auth_%s","code":"code_%s"}}`,
					testAPIKey, testAPIKey, testAPIKey,
				)))
			case "/teapot/v1/audio/transcriptions":
				w.WriteHeader(http.StatusTeapot)
				_, _ = w.Write([]byte(`{"error":{"message":"short and stout","type":"teapot"}}`))
			default:
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"message":"boom","type":"server_error"}}`))
			}
		}))
		defer errorServer.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{})
		_, err := runtime.Transcribe(
			context.Background(),
			baseASRPayload("openai", "whisper-1", errorServer.URL+"/v1", testMP3Bytes),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusUnauthorized || typed.RequestID != "req-asr-1" ||
			typed.ErrorType != providers.ErrorInvalidAPIKey {
			t.Fatalf("metadata = %+v", typed)
		}
		assertNoSecret(t, "text", typed.Error())
		assertNoSecret(t, "message", typed.Message)
		assertNoSecret(t, "body", string(typed.Body))

		customRegistry := customSpeechRegistry(t, "https://unused.example.test/v1")
		customRuntime := newSpeechRuntime(t, app.SpeechOptions{Registry: customRegistry})
		_, err = customRuntime.Transcribe(
			context.Background(),
			baseASRPayload("custom", "whisper-1", errorServer.URL+"/teapot/v1", testMP3Bytes),
		)
		typed = requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusTeapot || typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("mapping = %+v", typed)
		}
	})

	t.Run("network, cancel, deadline, body close, response limit", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp refused")
		})
		runtime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: client})
		_, err := runtime.Transcribe(
			context.Background(),
			baseASRPayload("openai", "whisper-1", "http://127.0.0.1:9/v1", testMP3Bytes),
		)
		typed := requireErrorKind(t, err, app.ErrorKindUpstreamNetwork)
		if typed.ErrorType != providers.ErrorProviderNetwork {
			t.Fatalf("error type = %q", typed.ErrorType)
		}

		started := make(chan struct{}, 1)
		slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		}))
		defer slow.Close()
		live := newSpeechRuntime(t, app.SpeechOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-started
			cancel()
		}()
		_, err = live.Transcribe(ctx, baseASRPayload("openai", "whisper-1", slow.URL+"/v1", testMP3Bytes))
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled: %v", err)
		}

		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err = live.Transcribe(ctx, baseASRPayload("openai", "whisper-1", slow.URL+"/v1", testMP3Bytes))
		requireErrorKind(t, err, app.ErrorKindCanceled)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded: %v", err)
		}

		tracked := &closeTrackingBody{reader: strings.NewReader(`{"text":"ok"}`)}
		closeClient, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return newResponseWithBody(http.StatusOK, "application/json", tracked), nil
		})
		closeRuntime := newSpeechRuntime(t, app.SpeechOptions{HTTPClient: closeClient})
		if _, err := closeRuntime.Transcribe(
			context.Background(),
			baseASRPayload("openai", "whisper-1", "http://127.0.0.1:9/v1", testMP3Bytes),
		); err != nil {
			t.Fatalf("transcribe: %v", err)
		}
		if !tracked.closed.Load() {
			t.Fatalf("body not closed")
		}

		big := &closeTrackingBody{reader: strings.NewReader(strings.Repeat("x", 128))}
		limitClient, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return newResponseWithBody(http.StatusOK, "application/json", big), nil
		})
		limitRuntime := newSpeechRuntime(t, app.SpeechOptions{
			HTTPClient: limitClient,
			Limits:     app.SpeechLimits{MaxResponseBytes: 64},
		})
		_, err = limitRuntime.Transcribe(
			context.Background(),
			baseASRPayload("openai", "whisper-1", "http://127.0.0.1:9/v1", testMP3Bytes),
		)
		typed = requireErrorKind(t, err, app.ErrorKindSpeechResponseInvalid)
		if !strings.Contains(typed.Message, "exceeds limit") || !big.closed.Load() {
			t.Fatalf("message = %q closed=%v", typed.Message, big.closed.Load())
		}
	})

	t.Run("base URL SSRF blocked", func(t *testing.T) {
		var hits atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = io.WriteString(w, `{"text":"ok"}`)
		}))
		defer server.Close()
		runtime := newSpeechRuntime(t, app.SpeechOptions{SSRFClient: mustDefaultSSRFClient(t)})
		_, err := runtime.Transcribe(
			context.Background(),
			baseASRPayload("openai", "whisper-1", server.URL+"/v1", testMP3Bytes),
		)
		requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if hits.Load() != 0 {
			t.Fatalf("server reached despite SSRF block")
		}
	})
}
