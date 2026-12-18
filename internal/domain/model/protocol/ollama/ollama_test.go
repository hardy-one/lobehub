package ollama_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama"
)

type chunkedReader struct {
	data   []byte
	offset int
	size   int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := r.size
	if n > len(p) {
		n = len(p)
	}
	if n > len(r.data)-r.offset {
		n = len(r.data) - r.offset
	}
	copy(p, r.data[r.offset:r.offset+n])
	r.offset += n
	return n, nil
}

func collectEvents(t *testing.T, adapter *ollama.Protocol, r io.Reader) []protocol.Event {
	t.Helper()
	var events []protocol.Event
	err := adapter.Decode(context.Background(), r, func(event protocol.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("decode stream: %v", err)
	}
	return events
}

func TestBuildRequest(t *testing.T) {
	params := json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`)
	temperature := 0.8
	adapter := ollama.New(protocol.ClientConfig{
		BaseURL: "http://ollama.example.test:11434/",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "llama3.1",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "You are helpful"},
			{Role: protocol.RoleUser, Content: "hello"},
			{
				Role: protocol.RoleAssistant,
				ToolCalls: []protocol.ToolCall{
					{
						ID:       "call_1",
						Type:     "function",
						Function: protocol.FunctionCall{Name: "get_weather", Arguments: `{"city":"Paris"}`},
					},
				},
			},
			{Role: protocol.RoleTool, Name: "get_weather", Content: `{"temp":20}`},
		},
		Tools: []protocol.Tool{
			{
				Type: "function",
				Function: protocol.FunctionDefinition{
					Name:        "get_weather",
					Description: "Get the current weather",
					Parameters:  params,
				},
			},
		},
		Stream:      true,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method: got %s, want POST", req.Method)
	}
	wantURL := "http://ollama.example.test:11434/api/chat"
	if got := req.URL.String(); got != wantURL {
		t.Fatalf("url: got %q, want %q", got, wantURL)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "X-Test", "yes")
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("unexpected Authorization header: %q", got)
	}

	var body struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolName  string `json:"tool_name"`
			ToolCalls []struct {
				Function struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				Parameters  map[string]any `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
		Options struct {
			Temperature float64 `json:"temperature"`
		} `json:"options"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}

	if body.Model != "llama3.1" {
		t.Fatalf("model: got %q", body.Model)
	}
	if !body.Stream {
		t.Fatal("expected stream=true")
	}
	if body.Options.Temperature != 0.4 {
		t.Fatalf("temperature: got %v, want 0.4 (baseline halves 0-2 range)", body.Options.Temperature)
	}
	if len(body.Messages) != 4 {
		t.Fatalf("messages: got %d, want 4", len(body.Messages))
	}
	if body.Messages[1].Role != "user" || body.Messages[1].Content != "hello" {
		t.Fatalf("unexpected user message: %#v", body.Messages[1])
	}
	assistant := body.Messages[2]
	if len(assistant.ToolCalls) != 1 ||
		assistant.ToolCalls[0].Function.Name != "get_weather" ||
		assistant.ToolCalls[0].Function.Arguments["city"] != "Paris" {
		t.Fatalf("unexpected assistant tool calls: %#v", assistant)
	}
	if body.Messages[3].Role != "tool" || body.Messages[3].ToolName != "get_weather" {
		t.Fatalf("unexpected tool message: %#v", body.Messages[3])
	}
	if len(body.Tools) != 1 ||
		body.Tools[0].Type != "function" ||
		body.Tools[0].Function.Name != "get_weather" ||
		body.Tools[0].Function.Description != "Get the current weather" ||
		body.Tools[0].Function.Parameters["type"] != "object" {
		t.Fatalf("unexpected tools: %#v", body.Tools)
	}
}

func TestBuildRequestDefaultsAndValidation(t *testing.T) {
	adapter := ollama.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{Model: "llama3"})
	if err != nil {
		t.Fatalf("build default request: %v", err)
	}
	wantURL := ollama.DefaultBaseURL + "/api/chat"
	if got := req.URL.String(); got != wantURL {
		t.Fatalf("url: got %q, want %q", got, wantURL)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if stream, ok := body["stream"].(bool); !ok || stream {
		t.Fatalf("expected explicit stream=false, got %#v", body["stream"])
	}
	if _, ok := body["tools"]; ok {
		t.Fatalf("expected tools to be omitted: %#v", body["tools"])
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing model, got %T: %v", err, err)
	}

	badArgs := protocol.Request{
		Model: "llama3",
		Messages: []protocol.Message{
			{
				Role: protocol.RoleAssistant,
				ToolCalls: []protocol.ToolCall{
					{ID: "call_1", Function: protocol.FunctionCall{Name: "bad", Arguments: "{"}},
				},
			},
		},
	}
	_, err = adapter.BuildRequest(context.Background(), badArgs)
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for invalid tool arguments, got %T: %v", err, err)
	}
}

func TestBuildPullRequest(t *testing.T) {
	adapter := ollama.New(protocol.ClientConfig{BaseURL: "http://ollama.example.test:11434/"})
	req, err := adapter.BuildPullRequest(context.Background(), ollama.PullRequest{
		Model:    "llama3:8b",
		Insecure: true,
		Stream:   true,
	})
	if err != nil {
		t.Fatalf("build pull request: %v", err)
	}
	if req.Method != http.MethodPost {
		t.Fatalf("method: got %s, want POST", req.Method)
	}
	if got, want := req.URL.String(), "http://ollama.example.test:11434/api/pull"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode pull body: %v", err)
	}
	if body["model"] != "llama3:8b" || body["insecure"] != true || body["stream"] != true {
		t.Fatalf("unexpected pull body: %#v", body)
	}

	_, err = adapter.BuildPullRequest(context.Background(), ollama.PullRequest{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing pull model, got %T: %v", err, err)
	}
}

func TestDecodeChatStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/chat_stream.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(data) == 0 || data[len(data)-1] == '\n' {
		t.Fatalf("fixture should end with an unterminated last line")
	}

	want := []protocol.Event{
		protocol.ReasoningDelta{Text: "Let me "},
		protocol.ReasoningDelta{Text: "think."},
		protocol.TextDelta{Text: "Hello"},
		protocol.TextDelta{Text: " world"},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "get_weather_0",
			Name:      "get_weather",
			Arguments: `{"city":"Paris"}`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "get_time_1",
			Name:      "get_time",
			Arguments: `{"tz":"UTC"}`,
			Type:      "function",
		},
		protocol.Done{FinishReason: "stop"},
		protocol.Usage{
			PromptTokens:     12,
			CompletionTokens: 8,
			TotalTokens:      20,
		},
	}

	adapter := ollama.New(protocol.ClientConfig{})
	if got := collectEvents(t, adapter, bytes.NewReader(data)); !reflect.DeepEqual(got, want) {
		t.Fatalf("whole stream:\n got: %#v\nwant: %#v", got, want)
	}

	for size := 1; size <= 7; size++ {
		got := collectEvents(t, adapter, &chunkedReader{data: data, size: size})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk size %d:\n got: %#v\nwant: %#v", size, got, want)
		}
	}
}

func TestDecodeChatStreamErrorStopsStream(t *testing.T) {
	data, err := os.ReadFile("testdata/chat_error.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	events := collectEvents(t, ollama.New(protocol.ClientConfig{}), bytes.NewReader(data))
	if len(events) != 1 {
		t.Fatalf("expected only the error event, got %d: %#v", len(events), events)
	}
	normalized, ok := events[0].(protocol.Error)
	if !ok {
		t.Fatalf("expected protocol.Error, got %T", events[0])
	}
	if normalized.Category != protocol.ErrorCategoryStream {
		t.Fatalf("category: got %q, want stream", normalized.Category)
	}
	if normalized.Message != "model 'missing' not found" {
		t.Fatalf("message: got %q", normalized.Message)
	}
}

func TestDecodeChatStreamObjectError(t *testing.T) {
	stream := strings.Join([]string{
		`{"error":{"message":"bad request","type":"invalid_request","code":"bad_input","param":"model"}}`,
		`{"message":{"role":"assistant","content":"must not be emitted"},"done":true}`,
	}, "\n")
	events := collectEvents(
		t,
		ollama.New(protocol.ClientConfig{}),
		strings.NewReader(stream),
	)
	if len(events) != 1 {
		t.Fatalf("expected only the error event, got %d: %#v", len(events), events)
	}
	normalized, ok := events[0].(protocol.Error)
	if !ok {
		t.Fatalf("expected protocol.Error, got %T", events[0])
	}
	if normalized.Category != protocol.ErrorCategoryStream ||
		normalized.Code != "bad_input" ||
		normalized.Type != "invalid_request" ||
		normalized.Message != "bad request" ||
		normalized.Param != "model" {
		t.Fatalf("unexpected error: %#v", normalized)
	}
}

func TestDecodeChatStreamCorruptInput(t *testing.T) {
	adapter := ollama.New(protocol.ClientConfig{})
	for _, input := range []string{
		`{"message":`,
		`not json`,
	} {
		err := adapter.Decode(
			context.Background(),
			strings.NewReader(input),
			func(protocol.Event) error {
				t.Fatal("event sink must not be called for malformed input")
				return nil
			},
		)
		if err == nil {
			t.Fatalf("input %q: expected decode error", input)
		}
		if !strings.Contains(err.Error(), "ollama: decode chat stream chunk") {
			t.Fatalf("input %q: unexpected error: %v", input, err)
		}
	}
}

func TestDecodeChatDoneReasonLength(t *testing.T) {
	stream := `{"message":{"role":"assistant","content":""},"done":true,"done_reason":"length","eval_count":5}`
	events := collectEvents(
		t,
		ollama.New(protocol.ClientConfig{}),
		strings.NewReader(stream),
	)
	want := []protocol.Event{
		protocol.Done{FinishReason: "length"},
		protocol.Usage{PromptTokens: 0, CompletionTokens: 5, TotalTokens: 5},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("got %#v, want %#v", events, want)
	}
}

func TestDecodeChatResponseMapsHTTPError(t *testing.T) {
	body, err := os.ReadFile("testdata/http_error.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	resp := &http.Response{
		StatusCode: http.StatusNotFound,
		Status:     http.StatusText(http.StatusNotFound),
		Header:     http.Header{"X-Request-ID": {"req-ollama-404"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	err = ollama.New(protocol.ClientConfig{}).DecodeResponse(
		context.Background(),
		resp,
		func(protocol.Event) error {
			t.Fatal("event sink must not be called for an HTTP error")
			return nil
		},
	)

	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error, got %T: %v", err, err)
	}
	if normalized.Category != protocol.ErrorCategoryNotFound {
		t.Fatalf("category: got %q, want not_found", normalized.Category)
	}
	if normalized.StatusCode != http.StatusNotFound {
		t.Fatalf("status: got %d", normalized.StatusCode)
	}
	if normalized.Message != "model 'missing' not found" {
		t.Fatalf("message: got %q", normalized.Message)
	}
	if normalized.RequestID != "req-ollama-404" {
		t.Fatalf("request id: got %q", normalized.RequestID)
	}
}

func collectPull(t *testing.T, decoder *ollama.PullDecoder, r io.Reader) []ollama.PullProgress {
	t.Helper()
	var progress []ollama.PullProgress
	err := decoder.Decode(context.Background(), r, func(item ollama.PullProgress) error {
		progress = append(progress, item)
		return nil
	})
	if err != nil {
		t.Fatalf("decode pull stream: %v", err)
	}
	return progress
}

func TestPullDecoderStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/pull_stream.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []ollama.PullProgress{
		{Status: "pulling manifest"},
		{Status: "pulling sha256:abc", Digest: "sha256:abc", Total: 1000, Completed: 250},
		{Status: "writing", Digest: "sha256:abc", Total: 1000, Completed: 1000},
		{Status: "success"},
	}

	decoder := ollama.NewPullDecoder()
	if got := collectPull(t, decoder, bytes.NewReader(data)); !reflect.DeepEqual(got, want) {
		t.Fatalf("whole stream:\n got: %#v\nwant: %#v", got, want)
	}
	for size := 1; size <= 7; size++ {
		got := collectPull(t, decoder, &chunkedReader{data: data, size: size})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk size %d:\n got: %#v\nwant: %#v", size, got, want)
		}
	}

	// The exported type is usable without the constructor as well.
	var zero ollama.PullDecoder
	got := collectPull(t, &zero, bytes.NewReader(data))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("zero-value decoder:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestPullDecoderErrorStopsStream(t *testing.T) {
	data, err := os.ReadFile("testdata/pull_error.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	progress := collectPull(t, ollama.NewPullDecoder(), bytes.NewReader(data))
	want := []ollama.PullProgress{
		{Status: "pulling sha256:abc", Digest: "sha256:abc", Total: 100, Completed: 10},
		{Error: "pull model manifest: file does not exist"},
	}
	if !reflect.DeepEqual(progress, want) {
		t.Fatalf("got %#v, want %#v", progress, want)
	}
}

func TestPullDecoderCorruptInput(t *testing.T) {
	err := ollama.NewPullDecoder().Decode(
		context.Background(),
		strings.NewReader(`{"status":`),
		func(ollama.PullProgress) error {
			t.Fatal("progress sink must not be called for malformed input")
			return nil
		},
	)
	if err == nil || !strings.Contains(err.Error(), "ollama: decode pull progress") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDecodePullResponse(t *testing.T) {
	adapter := ollama.New(protocol.ClientConfig{})

	errorResp := &http.Response{
		StatusCode: http.StatusInternalServerError,
		Status:     http.StatusText(http.StatusInternalServerError),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(`{"error":"boom"}`)),
	}
	err := adapter.DecodePullResponse(context.Background(), errorResp, func(ollama.PullProgress) error {
		t.Fatal("progress sink must not be called for an HTTP error")
		return nil
	})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error, got %T: %v", err, err)
	}
	if normalized.Category != protocol.ErrorCategoryServer || normalized.Message != "boom" {
		t.Fatalf("unexpected HTTP error: %#v", normalized)
	}

	data, err := os.ReadFile("testdata/pull_stream.ndjson")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	success := &http.Response{
		StatusCode: http.StatusOK,
		Status:     http.StatusText(http.StatusOK),
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(data)),
	}
	var progress []ollama.PullProgress
	err = adapter.DecodePullResponse(context.Background(), success, func(item ollama.PullProgress) error {
		progress = append(progress, item)
		return nil
	})
	if err != nil {
		t.Fatalf("decode pull success: %v", err)
	}
	if len(progress) != 4 {
		t.Fatalf("expected 4 pull progress lines, got %d", len(progress))
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
