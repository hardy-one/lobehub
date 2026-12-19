package openaichat_test

import (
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
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat"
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

func collectEvents(t *testing.T, decoder *openaichat.Protocol, r io.Reader) []protocol.Event {
	t.Helper()
	var events []protocol.Event
	err := decoder.Decode(context.Background(), r, func(event protocol.Event) error {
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
	strict := true
	maxTokens := 256
	temperature := 0.25
	adapter := openaichat.New(protocol.ClientConfig{
		BaseURL: "https://api.example.test/v1/",
		APIKey:  "test-key",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gpt-4.1-mini",
		Messages: []protocol.Message{
			{Role: protocol.RoleUser, Content: "weather in Paris?"},
		},
		Tools: []protocol.Tool{
			{
				Type: "function",
				Function: protocol.FunctionDefinition{
					Name:        "get_weather",
					Description: "Get the current weather",
					Parameters:  params,
					Strict:      &strict,
				},
			},
		},
		Stream:      true,
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method: got %s, want POST", req.Method)
	}
	if got, want := req.URL.String(), "https://api.example.test/v1/chat/completions"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "Accept", "text/event-stream")
	assertHeader(t, req.Header, "Authorization", "Bearer test-key")
	assertHeader(t, req.Header, "X-Test", "yes")

	var body struct {
		Model         string             `json:"model"`
		Messages      []protocol.Message `json:"messages"`
		Tools         []protocol.Tool    `json:"tools"`
		Stream        bool               `json:"stream"`
		StreamOptions *chatStreamOptions `json:"stream_options"`
		MaxTokens     int                `json:"max_tokens"`
		Temperature   float64            `json:"temperature"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}

	if body.Model != "gpt-4.1-mini" {
		t.Fatalf("model: got %q", body.Model)
	}
	if !body.Stream {
		t.Fatal("expected stream=true")
	}
	if body.StreamOptions == nil || !body.StreamOptions.IncludeUsage {
		t.Fatalf("expected stream_options.include_usage=true, got %#v", body.StreamOptions)
	}
	if body.MaxTokens != maxTokens {
		t.Fatalf("max_tokens: got %d, want %d", body.MaxTokens, maxTokens)
	}
	if body.Temperature != temperature {
		t.Fatalf("temperature: got %v, want %v", body.Temperature, temperature)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != protocol.RoleUser {
		t.Fatalf("unexpected messages: %#v", body.Messages)
	}
	if len(body.Tools) != 1 || body.Tools[0].Function.Name != "get_weather" {
		t.Fatalf("unexpected tools: %#v", body.Tools)
	}
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

func TestBuildRequestDefaultsAndValidation(t *testing.T) {
	adapter := openaichat.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gpt-4.1-mini",
	})
	if err != nil {
		t.Fatalf("build default request: %v", err)
	}
	if got, want := req.URL.String(), openaichat.DefaultBaseURL+"/chat/completions"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if _, ok := body["stream_options"]; ok {
		t.Fatalf("non-stream request must omit stream_options: %#v", body)
	}
	if stream, ok := body["stream"].(bool); !ok || stream {
		t.Fatalf("expected explicit stream=false, got %#v", body["stream"])
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing model, got %T: %v", err, err)
	}
}

func TestDecodeStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/chat_stream.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.Event{
		protocol.ReasoningDelta{Text: "I should "},
		protocol.ReasoningDelta{Text: "check the weather."},
		protocol.TextDelta{Text: "Hello"},
		protocol.TextDelta{Text: " world"},
		protocol.ToolCallDelta{
			Index: 0,
			ID:    "call_weather",
			Name:  "get_weather",
			Type:  "function",
		},
		protocol.ToolCallDelta{
			Index: 1,
			ID:    "call_time",
			Name:  "get_time",
			Type:  "function",
		},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "call_weather",
			Name:      "get_weather",
			Arguments: `{"city":`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "call_time",
			Name:      "get_time",
			Arguments: `{"tz":`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "call_weather",
			Name:      "get_weather",
			Arguments: `"Paris"}`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "call_time",
			Name:      "get_time",
			Arguments: `"UTC"}`,
			Type:      "function",
		},
		protocol.Done{FinishReason: "tool_calls"},
		protocol.Usage{
			PromptTokens:     12,
			CompletionTokens: 8,
			TotalTokens:      20,
			CachedTokens:     4,
			ReasoningTokens:  2,
		},
	}

	adapter := openaichat.New(protocol.ClientConfig{})
	if got := collectEvents(t, adapter, strings.NewReader(string(data))); !reflect.DeepEqual(got, want) {
		t.Fatalf("whole stream:\n got: %#v\nwant: %#v", got, want)
	}

	for chunkSize := 1; chunkSize <= 7; chunkSize++ {
		got := collectEvents(t, adapter, &chunkedReader{data: data, size: chunkSize})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk size %d:\n got: %#v\nwant: %#v", chunkSize, got, want)
		}
	}
}

func TestDecodeStreamErrorStopsStream(t *testing.T) {
	data, err := os.ReadFile("testdata/chat_error.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	events := collectEvents(t, openaichat.New(protocol.ClientConfig{}), strings.NewReader(string(data)))
	want := []protocol.Event{
		protocol.Error{
			Category: protocol.ErrorCategoryRateLimit,
			Code:     "rate_limit_exceeded",
			Type:     "rate_limit_error",
			Message:  "Rate limit exceeded",
		},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events:\n got: %#v\nwant: %#v", events, want)
	}
}

func TestDecodeMalformedChunksAndNilGuards(t *testing.T) {
	adapter := openaichat.New(protocol.ClientConfig{})

	for _, tt := range []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "malformed JSON chunk",
			input: "data: {\"choices\":[\n\n",
			want:  "openaichat: decode stream chunk",
		},
		{
			name:  "truncated JSON chunk at EOF",
			input: "data: {\"choices\":[",
			want:  "openaichat: decode stream chunk",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := adapter.Decode(
				context.Background(),
				strings.NewReader(tt.input),
				func(protocol.Event) error {
					t.Fatal("event sink must not be called for malformed input")
					return nil
				},
			)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error: got %v, want substring %q", err, tt.want)
			}
		})
	}

	var normalized *protocol.Error
	if err := adapter.Decode(context.Background(), nil, func(protocol.Event) error { return nil }); !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for nil stream, got %T: %v", err, err)
	}
	normalized = nil
	if err := adapter.Decode(context.Background(), strings.NewReader(""), nil); !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for nil sink, got %T: %v", err, err)
	}
}

func TestDecodeResponseMapsHTTPError(t *testing.T) {
	body, err := os.ReadFile("testdata/http_error.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Status:     http.StatusText(http.StatusBadRequest),
		Header:     http.Header{"X-Request-ID": {"req-chat-400"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	err = openaichat.New(protocol.ClientConfig{}).DecodeResponse(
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
	if normalized.Category != protocol.ErrorCategoryContextLength {
		t.Fatalf("category: got %q, want %q", normalized.Category, protocol.ErrorCategoryContextLength)
	}
	if normalized.StatusCode != http.StatusBadRequest {
		t.Fatalf("status: got %d", normalized.StatusCode)
	}
	if normalized.Code != "context_length_exceeded" {
		t.Fatalf("code: got %q", normalized.Code)
	}
	if normalized.Param != "messages" {
		t.Fatalf("param: got %q", normalized.Param)
	}
	if normalized.RequestID != "req-chat-400" {
		t.Fatalf("request id: got %q", normalized.RequestID)
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
