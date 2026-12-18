package app_test

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func float64Ptr(value float64) *float64 { return &value }

func mustDefaultSSRFClient(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{})
	if err != nil {
		t.Fatalf("create default ssrf client: %v", err)
	}
	return client
}

func newSpeechRegistry(t *testing.T) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"openai": `id = "openai"
name = "OpenAI"
protocol = "openai_chat"
default_base_url = "https://api.openai.com/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
streaming = true
tts = true
stt = true
`,
		"custom": `id = "custom"
name = "Custom Speech"
protocol = "openai_chat"
default_base_url = "https://default.example.test/v1"
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[[error_mapping]]
http_status = 418
error_type = "provider_biz_error"

[capabilities]
chat = true
tts = true
stt = true
`,
		"header": `id = "header"
name = "Header Auth"
protocol = "openai_chat"
default_base_url = "https://header.example.test/v1"
auth_scheme = "header"
auth_header = "x-api-key"
auth_prefix = "Key "
extra_headers = { "X-Provider" = "header-provider" }

[capabilities]
chat = true
tts = true
stt = true
`,
		"ttsonly": `id = "ttsonly"
name = "TTS Only"
protocol = "openai_chat"
default_base_url = "https://ttsonly.example.test/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
tts = true
stt = false
`,
		"sttonly": `id = "sttonly"
name = "STT Only"
protocol = "openai_chat"
default_base_url = "https://sttonly.example.test/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
tts = false
stt = true
`,
		"novoice": `id = "novoice"
name = "No Speech"
protocol = "openai_chat"
default_base_url = "https://novoice.example.test/v1"
auth_scheme = "bearer"

[capabilities]
chat = true
tts = false
stt = false
`,
		"adapter": `id = "adapter"
name = "Dedicated Adapter"
protocol = "adapter"
adapter = "special"
default_base_url = "https://adapter.example.test"
auth_scheme = "none"

[capabilities]
tts = true
stt = true
`,
		"gem": `id = "gem"
name = "Gemini"
protocol = "gemini"
default_base_url = "https://gem.example.test"
auth_scheme = "bearer"

[capabilities]
tts = true
stt = true
`,
	})
}

func customSpeechRegistry(t *testing.T, overrideBaseURL string) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"custom": fmt.Sprintf(`id = "custom"
name = "Custom Speech"
protocol = "openai_chat"
default_base_url = "https://default.example.test/v1"
auth_scheme = "bearer"
extra_headers = { "X-Provider" = "provider-header" }

[[error_mapping]]
http_status = 418
error_type = "provider_biz_error"

[model_overrides]
"speech-override" = { base_url = %q, extra_headers = { "X-Model" = "model-header" } }

[capabilities]
chat = true
tts = true
stt = true
`, overrideBaseURL),
	})
}

func newSpeechRuntime(t *testing.T, options app.SpeechOptions) *app.SpeechRuntime {
	t.Helper()
	if options.Registry == nil {
		options.Registry = newSpeechRegistry(t)
	}
	if options.SSRFClient == nil {
		options.SSRFClient = allowLoopbackSSRF(t)
	}
	if options.Logger == nil {
		options.Logger = discardLogger()
	}
	runtime, err := app.NewSpeechRuntime(options)
	if err != nil {
		t.Fatalf("new speech runtime: %v", err)
	}
	return runtime
}

func baseTTSPayload(provider, modelID, baseURL string) app.TextToSpeechPayload {
	return app.TextToSpeechPayload{
		Provider:    provider,
		Model:       modelID,
		Input:       "hello",
		Voice:       "alloy",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

func baseASRPayload(provider, modelID, baseURL string, audio []byte) app.ASRPayload {
	return app.ASRPayload{
		Provider:    provider,
		Model:       modelID,
		File:        audio,
		FileName:    "speech.mp3",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: baseURL},
	}
}

// chunkedBody returns at most chunk bytes per Read to exercise arbitrary
// network chunking without buffering assumptions.
type chunkedBody struct {
	data   []byte
	chunk  int
	offset int
	closed atomic.Bool
}

func (b *chunkedBody) Read(p []byte) (int, error) {
	if b.offset >= len(b.data) {
		return 0, io.EOF
	}
	size := b.chunk
	if size <= 0 {
		size = 1
	}
	if size > len(p) {
		size = len(p)
	}
	if remaining := len(b.data) - b.offset; size > remaining {
		size = remaining
	}
	copy(p, b.data[b.offset:b.offset+size])
	b.offset += size
	return size, nil
}

func (b *chunkedBody) Close() error {
	b.closed.Store(true)
	return nil
}

var testMP3Bytes = []byte("ID3\x04\x00\x00\x00\x00\x00\x00test-mp3-audio")
var testWAVBytes = []byte("RIFF\x24\x00\x00\x00WAVEfmt test-wav-audio")
var testFLACBytes = []byte("fLaCtest-flac-audio")
var testOGGBytes = []byte("OggStest-ogg-audio")

func withContentType(contentType string) http.Header {
	header := make(http.Header)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return header
}

func speechBodyResponse(status int, contentType string, body []byte) *http.Response {
	header := withContentType(contentType)
	return &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(bytesReader(body)),
		Request:    &http.Request{},
	}
}

type byteSliceReader struct {
	data   []byte
	offset int
}

func bytesReader(data []byte) *byteSliceReader {
	return &byteSliceReader{data: data}
}

func (r *byteSliceReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.offset:])
	r.offset += n
	return n, nil
}

func (r *byteSliceReader) Close() error { return nil }
