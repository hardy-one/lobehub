package openairesponses_test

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
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses"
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

func collectEvents(
	t *testing.T,
	decoder *openairesponses.Protocol,
	r io.Reader,
) []protocol.Event {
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
	maxTokens := 128
	temperature := 0.2
	adapter := openairesponses.New(protocol.ClientConfig{
		BaseURL: "https://api.example.test/v1/",
		APIKey:  "test-key",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gpt-5",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "be brief"},
			{Role: protocol.RoleUser, Content: "weather?"},
			{
				Role:    protocol.RoleAssistant,
				Content: "",
				ToolCalls: []protocol.ToolCall{
					{
						ID:   "call_1",
						Type: "function",
						Function: protocol.FunctionCall{
							Name:      "get_weather",
							Arguments: `{"city":"Paris"}`,
						},
					},
				},
			},
			{
				Role:       protocol.RoleTool,
				Content:    `{"temp":20}`,
				ToolCallID: "call_1",
			},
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
	if got, want := req.URL.String(), "https://api.example.test/v1/responses"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "Accept", "text/event-stream")
	assertHeader(t, req.Header, "Authorization", "Bearer test-key")
	assertHeader(t, req.Header, "X-Test", "yes")

	payload, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode raw request body: %v", err)
	}
	for _, forbidden := range []string{"max_tokens", "messages", "stream_options"} {
		if _, ok := raw[forbidden]; ok {
			t.Fatalf("Responses request must not contain %q: %s", forbidden, payload)
		}
	}

	var body struct {
		Model           string           `json:"model"`
		Input           []map[string]any `json:"input"`
		Tools           []map[string]any `json:"tools"`
		Stream          bool             `json:"stream"`
		Store           bool             `json:"store"`
		MaxOutputTokens int              `json:"max_output_tokens"`
		Temperature     float64          `json:"temperature"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("decode typed request body: %v", err)
	}

	if body.Model != "gpt-5" {
		t.Fatalf("model: got %q", body.Model)
	}
	if !body.Stream {
		t.Fatal("expected stream=true")
	}
	if body.Store {
		t.Fatal("expected store=false")
	}
	if body.MaxOutputTokens != maxTokens {
		t.Fatalf("max_output_tokens: got %d, want %d", body.MaxOutputTokens, maxTokens)
	}
	if body.Temperature != temperature {
		t.Fatalf("temperature: got %v, want %v", body.Temperature, temperature)
	}
	if len(body.Input) != 4 {
		t.Fatalf("expected 4 input items, got %d: %#v", len(body.Input), body.Input)
	}
	if body.Input[0]["role"] != "developer" || body.Input[0]["content"] != "be brief" {
		t.Fatalf("unexpected system input: %#v", body.Input[0])
	}
	if body.Input[1]["role"] != "user" || body.Input[1]["content"] != "weather?" {
		t.Fatalf("unexpected user input: %#v", body.Input[1])
	}
	if body.Input[2]["type"] != "function_call" ||
		body.Input[2]["call_id"] != "call_1" ||
		body.Input[2]["name"] != "get_weather" ||
		body.Input[2]["arguments"] != `{"city":"Paris"}` {
		t.Fatalf("unexpected function_call input: %#v", body.Input[2])
	}
	if _, ok := body.Input[2]["content"]; ok {
		t.Fatalf("empty assistant content should be omitted: %#v", body.Input[2])
	}
	if body.Input[3]["type"] != "function_call_output" ||
		body.Input[3]["call_id"] != "call_1" ||
		body.Input[3]["output"] != `{"temp":20}` {
		t.Fatalf("unexpected function_call_output input: %#v", body.Input[3])
	}

	if len(body.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(body.Tools))
	}
	if body.Tools[0]["type"] != "function" ||
		body.Tools[0]["name"] != "get_weather" ||
		body.Tools[0]["description"] != "Get the current weather" ||
		body.Tools[0]["strict"] != true {
		t.Fatalf("unexpected tool: %#v", body.Tools[0])
	}
	if _, ok := body.Tools[0]["function"]; ok {
		t.Fatalf("Responses tool must be flattened, got %#v", body.Tools[0])
	}
	if _, ok := body.Tools[0]["parameters"].(map[string]any); !ok {
		t.Fatalf("tool parameters should be an object: %#v", body.Tools[0]["parameters"])
	}
}

func TestBuildRequestDefaultsAndValidation(t *testing.T) {
	adapter := openairesponses.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gpt-5",
	})
	if err != nil {
		t.Fatalf("build default request: %v", err)
	}
	if got, want := req.URL.String(), openairesponses.DefaultBaseURL+"/responses"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if stream, ok := body["stream"].(bool); !ok || stream {
		t.Fatalf("expected explicit stream=false, got %#v", body["stream"])
	}
	if store, ok := body["store"].(bool); !ok || store {
		t.Fatalf("expected explicit store=false, got %#v", body["store"])
	}
	if input, ok := body["input"].([]any); !ok || len(input) != 0 {
		t.Fatalf("expected empty input array, got %#v", body["input"])
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing model, got %T: %v", err, err)
	}
}

func TestDecodeStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/responses_stream.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.Event{
		protocol.ReasoningDelta{Text: "I should call "},
		protocol.ReasoningDelta{Text: "tools."},
		protocol.TextDelta{Text: "Hello "},
		protocol.TextDelta{Text: "world"},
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
		protocol.Usage{
			PromptTokens:     10,
			CompletionTokens: 5,
			TotalTokens:      15,
			CachedTokens:     2,
			ReasoningTokens:  1,
		},
		protocol.Done{FinishReason: "stop"},
	}

	adapter := openairesponses.New(protocol.ClientConfig{})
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

func TestDecodeFailureAndIncompleteStreams(t *testing.T) {
	tests := []struct {
		name     string
		fixture  string
		expected []protocol.Event
	}{
		{
			name:    "response.failed",
			fixture: "testdata/responses_failed.sse",
			expected: []protocol.Event{
				protocol.Usage{
					PromptTokens:     2,
					CompletionTokens: 1,
					TotalTokens:      3,
				},
				protocol.Error{
					Category: protocol.ErrorCategoryServer,
					Code:     "server_error",
					Message:  "upstream failed",
				},
			},
		},
		{
			name:    "top-level error",
			fixture: "testdata/responses_error.sse",
			expected: []protocol.Event{
				protocol.Error{
					Category: protocol.ErrorCategoryRateLimit,
					Code:     "rate_limit_exceeded",
					Message:  "Rate limit reached",
				},
			},
		},
		{
			name:    "response.incomplete",
			fixture: "testdata/responses_incomplete.sse",
			expected: []protocol.Event{
				protocol.Usage{
					PromptTokens:     3,
					CompletionTokens: 4,
					TotalTokens:      7,
				},
				protocol.Done{FinishReason: "length"},
			},
		},
	}

	adapter := openairesponses.New(protocol.ClientConfig{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := os.ReadFile(tt.fixture)
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			got := collectEvents(t, adapter, strings.NewReader(string(data)))
			if !reflect.DeepEqual(got, tt.expected) {
				t.Fatalf("events:\n got: %#v\nwant: %#v", got, tt.expected)
			}
		})
	}
}

func TestDecodeStreamMultiLineSSEBoundary(t *testing.T) {
	data, err := os.ReadFile("testdata/responses_multiline.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.Event{
		protocol.TextDelta{Text: "multi-line"},
		protocol.Usage{
			PromptTokens:     4,
			CompletionTokens: 3,
			TotalTokens:      7,
		},
		protocol.Done{FinishReason: "stop"},
	}

	adapter := openairesponses.New(protocol.ClientConfig{})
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

func TestDecodeMalformedEventsAndNilGuards(t *testing.T) {
	adapter := openairesponses.New(protocol.ClientConfig{})

	for _, tt := range []struct {
		name  string
		input string
	}{
		{
			name:  "malformed JSON event",
			input: "data: {\"type\":\"response.output_text.delta\",\n\n",
		},
		{
			name:  "truncated JSON event",
			input: "data: {\"type\":\"response.completed\"",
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
			if err == nil || !strings.Contains(err.Error(), "openairesponses: decode stream event") {
				t.Fatalf("error: got %v, want decode stream event failure", err)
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
		StatusCode: http.StatusTooManyRequests,
		Status:     http.StatusText(http.StatusTooManyRequests),
		Header:     http.Header{"X-Request-ID": {"req-responses-429"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	err = openairesponses.New(protocol.ClientConfig{}).DecodeResponse(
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
	if normalized.Category != protocol.ErrorCategoryRateLimit {
		t.Fatalf("category: got %q, want %q", normalized.Category, protocol.ErrorCategoryRateLimit)
	}
	if normalized.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status: got %d", normalized.StatusCode)
	}
	if normalized.Code != "rate_limit_exceeded" {
		t.Fatalf("code: got %q", normalized.Code)
	}
	if normalized.Type != "rate_limit_error" {
		t.Fatalf("type: got %q", normalized.Type)
	}
	if normalized.Message != "Rate limit reached" {
		t.Fatalf("message: got %q", normalized.Message)
	}
	if normalized.RequestID != "req-responses-429" {
		t.Fatalf("request id: got %q", normalized.RequestID)
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
