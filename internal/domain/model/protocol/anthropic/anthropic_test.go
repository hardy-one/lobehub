package anthropic_test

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
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic"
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
	decoder *anthropic.Protocol,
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
	params := json.RawMessage(
		`{"type":"object","properties":{"city":{"type":"string"},"tz":{"type":"string"}}}`,
	)
	maxTokens := 512
	temperature := 0.4
	adapter := anthropic.New(protocol.ClientConfig{
		BaseURL: "https://api.example.test/anthropic/v1/",
		APIKey:  "test-key",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-sonnet-4-5",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "You are concise."},
			{Role: protocol.RoleDeveloper, Content: "Use tools when needed."},
			{Role: protocol.RoleUser, Content: "weather in Paris and time?"},
			{
				Role:    protocol.RoleAssistant,
				Content: "Let me check.",
				ToolCalls: []protocol.ToolCall{
					{
						ID:   "call_weather",
						Type: "function",
						Function: protocol.FunctionCall{
							Name:      "get_weather",
							Arguments: `{"city":"Paris"}`,
						},
					},
					{
						ID:   "call_time",
						Type: "function",
						Function: protocol.FunctionCall{
							Name:      "get_time",
							Arguments: `{"tz":"UTC"}`,
						},
					},
				},
			},
			{
				Role:       protocol.RoleTool,
				ToolCallID: "call_weather",
				Content:    `{"temp":20}`,
			},
			{
				Role:       protocol.RoleTool,
				ToolCallID: "call_time",
				Content:    `{"time":"12:00"}`,
			},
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
		MaxTokens:   &maxTokens,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	if req.Method != http.MethodPost {
		t.Fatalf("method: got %s, want POST", req.Method)
	}
	if got, want := req.URL.String(), "https://api.example.test/anthropic/v1/messages"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "Accept", "text/event-stream")
	assertHeader(t, req.Header, "x-api-key", "test-key")
	assertHeader(t, req.Header, "anthropic-version", anthropic.DefaultVersion)
	assertHeader(t, req.Header, "X-Test", "yes")
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("Authorization must not be set for Anthropic api-key auth, got %q", got)
	}

	payload, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode raw request body: %v", err)
	}
	for _, forbidden := range []string{"stream_options", "input", "max_output_tokens"} {
		if _, ok := raw[forbidden]; ok {
			t.Fatalf("Messages request must not contain %q: %s", forbidden, payload)
		}
	}

	type bodyBlock struct {
		Type      string         `json:"type"`
		Text      string         `json:"text"`
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Input     map[string]any `json:"input"`
		ToolUseID string         `json:"tool_use_id"`
		Content   string         `json:"content"`
	}
	var body struct {
		Model       string  `json:"model"`
		MaxTokens   int     `json:"max_tokens"`
		Stream      bool    `json:"stream"`
		Temperature float64 `json:"temperature"`
		System      []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"system"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("decode typed request body: %v", err)
	}

	if body.Model != "claude-sonnet-4-5" {
		t.Fatalf("model: got %q", body.Model)
	}
	if body.MaxTokens != maxTokens {
		t.Fatalf("max_tokens: got %d, want %d", body.MaxTokens, maxTokens)
	}
	if !body.Stream {
		t.Fatal("expected stream=true")
	}
	if body.Temperature != temperature {
		t.Fatalf("temperature: got %v, want %v", body.Temperature, temperature)
	}
	if len(body.System) != 1 ||
		body.System[0].Type != "text" ||
		body.System[0].Text != "You are concise.\n\nUse tools when needed." {
		t.Fatalf("unexpected system: %#v", body.System)
	}

	if len(body.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d: %#v", len(body.Messages), body.Messages)
	}
	if body.Messages[0].Role != "user" {
		t.Fatalf("message 0 role: got %q", body.Messages[0].Role)
	}
	var firstContent string
	if err := json.Unmarshal(body.Messages[0].Content, &firstContent); err != nil {
		t.Fatalf("message 0 content must be a string: %v", err)
	}
	if firstContent != "weather in Paris and time?" {
		t.Fatalf("message 0 content: got %q", firstContent)
	}

	if body.Messages[1].Role != "assistant" {
		t.Fatalf("message 1 role: got %q", body.Messages[1].Role)
	}
	var assistantBlocks []bodyBlock
	if err := json.Unmarshal(body.Messages[1].Content, &assistantBlocks); err != nil {
		t.Fatalf("decode assistant blocks: %v", err)
	}
	if len(assistantBlocks) != 3 {
		t.Fatalf("expected text + 2 tool_use blocks, got %#v", assistantBlocks)
	}
	if assistantBlocks[0].Type != "text" || assistantBlocks[0].Text != "Let me check." {
		t.Fatalf("unexpected assistant text block: %#v", assistantBlocks[0])
	}
	if assistantBlocks[1].Type != "tool_use" ||
		assistantBlocks[1].ID != "call_weather" ||
		assistantBlocks[1].Name != "get_weather" ||
		assistantBlocks[1].Input["city"] != "Paris" {
		t.Fatalf("unexpected first tool_use block: %#v", assistantBlocks[1])
	}
	if assistantBlocks[2].Type != "tool_use" ||
		assistantBlocks[2].ID != "call_time" ||
		assistantBlocks[2].Name != "get_time" ||
		assistantBlocks[2].Input["tz"] != "UTC" {
		t.Fatalf("unexpected second tool_use block: %#v", assistantBlocks[2])
	}

	if body.Messages[2].Role != "user" {
		t.Fatalf("message 2 role: got %q", body.Messages[2].Role)
	}
	var toolBlocks []bodyBlock
	if err := json.Unmarshal(body.Messages[2].Content, &toolBlocks); err != nil {
		t.Fatalf("decode tool_result blocks: %v", err)
	}
	if len(toolBlocks) != 2 {
		t.Fatalf("expected merged parallel tool_result blocks, got %#v", toolBlocks)
	}
	if toolBlocks[0].Type != "tool_result" ||
		toolBlocks[0].ToolUseID != "call_weather" ||
		toolBlocks[0].Content != `{"temp":20}` {
		t.Fatalf("unexpected first tool_result: %#v", toolBlocks[0])
	}
	if toolBlocks[1].Type != "tool_result" ||
		toolBlocks[1].ToolUseID != "call_time" ||
		toolBlocks[1].Content != `{"time":"12:00"}` {
		t.Fatalf("unexpected second tool_result: %#v", toolBlocks[1])
	}

	if len(body.Tools) != 1 ||
		body.Tools[0].Name != "get_weather" ||
		body.Tools[0].Description != "Get the current weather" {
		t.Fatalf("unexpected tools: %#v", body.Tools)
	}
	var schema map[string]any
	if err := json.Unmarshal(body.Tools[0].InputSchema, &schema); err != nil {
		t.Fatalf("decode tool input_schema: %v", err)
	}
	if schema["type"] != "object" {
		t.Fatalf("unexpected input_schema: %#v", schema)
	}
}

func TestBuildRequestDefaultsAndValidation(t *testing.T) {
	adapter := anthropic.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-sonnet-4-5",
	})
	if err != nil {
		t.Fatalf("build default request: %v", err)
	}
	if got, want := req.URL.String(), anthropic.DefaultBaseURL+"/v1/messages"; got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "anthropic-version", anthropic.DefaultVersion)
	if got := req.Header.Get("x-api-key"); got != "" {
		t.Fatalf("x-api-key should be absent without an api key, got %q", got)
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if maxTokens, ok := body["max_tokens"].(float64); !ok || int(maxTokens) != 64000 {
		t.Fatalf("default max_tokens: got %#v, want 64000", body["max_tokens"])
	}
	if stream, ok := body["stream"].(bool); !ok || stream {
		t.Fatalf("expected explicit stream=false, got %#v", body["stream"])
	}
	for _, omitted := range []string{"system", "tools", "temperature"} {
		if _, ok := body[omitted]; ok {
			t.Fatalf("expected %q to be omitted: %#v", omitted, body)
		}
	}
	if messages, ok := body["messages"].([]any); !ok || len(messages) != 0 {
		t.Fatalf("expected empty messages array, got %#v", body["messages"])
	}

	smallContext, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-3-haiku-20240307",
	})
	if err != nil {
		t.Fatalf("build small-context request: %v", err)
	}
	var smallBody map[string]any
	if err := json.NewDecoder(smallContext.Body).Decode(&smallBody); err != nil {
		t.Fatalf("decode small-context body: %v", err)
	}
	if maxTokens, ok := smallBody["max_tokens"].(float64); !ok || int(maxTokens) != 4096 {
		t.Fatalf("small-context max_tokens: got %#v, want 4096", smallBody["max_tokens"])
	}

	for _, baseURL := range []string{
		"https://api.example.test",
		"https://api.example.test/",
		"https://api.example.test/v1",
		"https://api.example.test/v1/messages",
		"https://api.example.test/v1/messages/",
	} {
		normalized := anthropic.New(protocol.ClientConfig{BaseURL: baseURL})
		normalizedReq, err := normalized.BuildRequest(context.Background(), protocol.Request{
			Model: "claude-sonnet-4-5",
		})
		if err != nil {
			t.Fatalf("build request for %q: %v", baseURL, err)
		}
		if got, want := normalizedReq.URL.String(), "https://api.example.test/v1/messages"; got != want {
			t.Fatalf("base URL %q: got %q, want %q", baseURL, got, want)
		}
	}

	overridden := anthropic.New(protocol.ClientConfig{
		APIKey: "test-key",
		Headers: http.Header{
			"Anthropic-Version": {"2024-01-01"},
			"X-Api-Key":         {"override-key"},
		},
	})
	overriddenReq, err := overridden.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-sonnet-4-5",
	})
	if err != nil {
		t.Fatalf("build overridden request: %v", err)
	}
	assertHeader(t, overriddenReq.Header, "anthropic-version", "2024-01-01")
	assertHeader(t, overriddenReq.Header, "x-api-key", "override-key")

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing model, got %T: %v", err, err)
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-sonnet-4-5",
		Tools: []protocol.Tool{{
			Type: "function",
			Function: protocol.FunctionDefinition{
				Name:       "broken_tool",
				Parameters: json.RawMessage(`{"type":`),
			},
		}},
	})
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for invalid tool schema, got %T: %v", err, err)
	}
}

func TestBuildRequestToolPairingFallbacks(t *testing.T) {
	adapter := anthropic.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "claude-sonnet-4-5",
		Messages: []protocol.Message{
			{
				Role:    protocol.RoleAssistant,
				Content: "plain assistant text",
				ToolCalls: []protocol.ToolCall{{
					ID:   "call_without_result",
					Type: "function",
					Function: protocol.FunctionCall{
						Name:      "get_weather",
						Arguments: `{"city":"Paris"}`,
					},
				}},
			},
			{
				Role:       protocol.RoleTool,
				ToolCallID: "orphan_call",
				Content:    "orphan tool output",
			},
			{
				Role: protocol.RoleAssistant,
				ToolCalls: []protocol.ToolCall{{
					ID:   "call_empty_result",
					Type: "function",
					Function: protocol.FunctionCall{
						Name:      "ping",
						Arguments: `{}`,
					},
				}},
			},
			{
				Role:       protocol.RoleTool,
				ToolCallID: "call_empty_result",
				Content:    "   ",
			},
		},
	})
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Messages) != 4 {
		t.Fatalf("expected 4 mapped messages, got %#v", body.Messages)
	}

	var plain string
	if err := json.Unmarshal(body.Messages[0].Content, &plain); err != nil {
		t.Fatalf("unpaired tool call must leave plain assistant text: %v", err)
	}
	if body.Messages[0].Role != "assistant" || plain != "plain assistant text" {
		t.Fatalf("unexpected assistant fallback: %#v", body.Messages[0])
	}

	var orphan string
	if err := json.Unmarshal(body.Messages[1].Content, &orphan); err != nil {
		t.Fatalf("orphan tool message must degrade to user text: %v", err)
	}
	if body.Messages[1].Role != "user" || orphan != "orphan tool output" {
		t.Fatalf("unexpected orphan tool fallback: %#v", body.Messages[1])
	}

	if body.Messages[2].Role != "assistant" {
		t.Fatalf("expected paired assistant turn, got %q", body.Messages[2].Role)
	}
	blocks := make([]struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Content string `json:"content"`
	}, 0)
	var resultBlocks []struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
		Content   string `json:"content"`
	}
	if err := json.Unmarshal(body.Messages[2].Content, &blocks); err != nil {
		t.Fatalf("decode paired assistant blocks: %v", err)
	}
	if len(blocks) != 1 || blocks[0].Type != "tool_use" || blocks[0].ID != "call_empty_result" {
		t.Fatalf("unexpected paired assistant blocks: %#v", blocks)
	}
	if err := json.Unmarshal(body.Messages[3].Content, &resultBlocks); err != nil {
		t.Fatalf("decode paired tool_result blocks: %v", err)
	}
	if len(resultBlocks) != 1 ||
		resultBlocks[0].Type != "tool_result" ||
		resultBlocks[0].ToolUseID != "call_empty_result" ||
		resultBlocks[0].Content != "<empty_content>" {
		t.Fatalf("unexpected paired tool_result blocks: %#v", resultBlocks)
	}
}

func TestDecodeStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/anthropic_stream.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.Event{
		protocol.ReasoningDelta{Text: "I should "},
		protocol.ReasoningDelta{Text: "think."},
		protocol.TextDelta{Text: "Hello "},
		protocol.TextDelta{Text: "world"},
		protocol.ToolCallDelta{
			Index: 0,
			ID:    "toolu_weather",
			Name:  "get_weather",
			Type:  "function",
		},
		protocol.ToolCallDelta{
			Index: 1,
			ID:    "toolu_time",
			Name:  "get_time",
			Type:  "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "toolu_time",
			Name:      "get_time",
			Arguments: `{"tz":`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "toolu_weather",
			Name:      "get_weather",
			Arguments: `{"city":`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "toolu_time",
			Name:      "get_time",
			Arguments: `"UTC"}`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "toolu_weather",
			Name:      "get_weather",
			Arguments: `"Paris"}`,
			Type:      "function",
		},
		protocol.Usage{
			PromptTokens:     35,
			CompletionTokens: 42,
			TotalTokens:      77,
			CachedTokens:     20,
			CacheWriteTokens: 5,
		},
		protocol.Done{FinishReason: "tool_calls"},
	}

	adapter := anthropic.New(protocol.ClientConfig{})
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
	data, err := os.ReadFile("testdata/anthropic_error.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	events := collectEvents(t, anthropic.New(protocol.ClientConfig{}), strings.NewReader(string(data)))
	want := []protocol.Event{
		protocol.Error{
			Category: protocol.ErrorCategoryServer,
			Type:     "overloaded_error",
			Message:  "Overloaded",
		},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events:\n got: %#v\nwant: %#v", events, want)
	}

	rateLimited := collectEvents(
		t,
		anthropic.New(protocol.ClientConfig{}),
		strings.NewReader(
			"event: error\ndata: {\"error\":{\"type\":\"rate_limit_error\",\"message\":\"Slow down\"}}\n\n",
		),
	)
	wantRateLimited := []protocol.Event{
		protocol.Error{
			Category: protocol.ErrorCategoryRateLimit,
			Type:     "rate_limit_error",
			Message:  "Slow down",
		},
	}
	if !reflect.DeepEqual(rateLimited, wantRateLimited) {
		t.Fatalf("rate-limit events:\n got: %#v\nwant: %#v", rateLimited, wantRateLimited)
	}
}

func TestDecodeMultiLineSSEBoundary(t *testing.T) {
	data, err := os.ReadFile("testdata/anthropic_multiline.sse")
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

	adapter := anthropic.New(protocol.ClientConfig{})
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

func TestDecodeFinishReasonNormalization(t *testing.T) {
	tests := map[string]string{
		"end_turn":      "stop",
		"stop_sequence": "stop",
		"max_tokens":    "length",
		"tool_use":      "tool_calls",
		"refusal":       "content_filter",
		"pause_turn":    "pause_turn",
	}

	adapter := anthropic.New(protocol.ClientConfig{})
	for raw, want := range tests {
		t.Run(raw, func(t *testing.T) {
			stream := "event: message_start\n" +
				"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":2,\"output_tokens\":0}}}\n\n" +
				"event: message_delta\n" +
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"" + raw + "\"},\"usage\":{\"output_tokens\":4}}\n\n" +
				"event: message_stop\n" +
				"data: {\"type\":\"message_stop\"}\n\n"

			events := collectEvents(t, adapter, strings.NewReader(stream))
			wantEvents := []protocol.Event{
				protocol.Usage{
					PromptTokens:     2,
					CompletionTokens: 4,
					TotalTokens:      6,
				},
				protocol.Done{FinishReason: want},
			}
			if !reflect.DeepEqual(events, wantEvents) {
				t.Fatalf("events:\n got: %#v\nwant: %#v", events, wantEvents)
			}
		})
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
		Header:     http.Header{"X-Request-ID": {"req-anthropic-400"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	err = anthropic.New(protocol.ClientConfig{}).DecodeResponse(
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
	if normalized.Type != "invalid_request_error" {
		t.Fatalf("type: got %q", normalized.Type)
	}
	if normalized.Message != "prompt is too long: 213456 tokens > 200000 maximum" {
		t.Fatalf("message: got %q", normalized.Message)
	}
	if normalized.RequestID != "req-anthropic-400" {
		t.Fatalf("request id: got %q", normalized.RequestID)
	}
}

func TestDecodeMalformedInputs(t *testing.T) {
	adapter := anthropic.New(protocol.ClientConfig{})

	tests := []struct {
		name           string
		input          string
		wantErr        string
		wantStreamCode string
	}{
		{
			name:    "malformed JSON event",
			input:   "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\n\n",
			wantErr: "decode stream event",
		},
		{
			name:    "truncated JSON line",
			input:   "data: {\"type\":\"message_start\"",
			wantErr: "decode stream event",
		},
		{
			name:           "truncated before message_stop",
			input:          "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":1}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n",
			wantErr:        "message_stop",
			wantStreamCode: "truncated_stream",
		},
		{
			name:           "message_delta without message_stop",
			input:          "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"usage\":{\"input_tokens\":1}}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n",
			wantErr:        "message_stop",
			wantStreamCode: "truncated_stream",
		},
		{
			name:           "whitespace-only stream",
			input:          "\n  \n\t\n",
			wantErr:        "empty",
			wantStreamCode: "empty_stream",
		},
		{
			name:           "comment-only stream",
			input:          ": ping\n\n",
			wantErr:        "empty",
			wantStreamCode: "empty_stream",
		},
		{
			name:    "input_json_delta without block start",
			input:   "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\"}}\n\n",
			wantErr: "unknown content block",
		},
		{
			name:    "missing event type",
			input:   "data: {}\n\n",
			wantErr: "missing a type",
		},
		{
			name:    "content_block_start without index",
			input:   "data: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"text\"}}\n\n",
			wantErr: "missing an index",
		},
		{
			name:    "malformed usage",
			input:   "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":\"nope\"}}\n\n",
			wantErr: "decode usage",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var events []protocol.Event
			err := adapter.Decode(
				context.Background(),
				strings.NewReader(tt.input),
				func(event protocol.Event) error {
					events = append(events, event)
					return nil
				},
			)
			if err == nil {
				t.Fatalf("expected an error, events=%#v", events)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
			}
			if tt.wantStreamCode != "" {
				var normalized *protocol.Error
				if !errors.As(err, &normalized) {
					t.Fatalf("expected *protocol.Error, got %T: %v", err, err)
				}
				if normalized.Category != protocol.ErrorCategoryStream {
					t.Fatalf("category: got %q, want %q", normalized.Category, protocol.ErrorCategoryStream)
				}
				if normalized.Code != tt.wantStreamCode {
					t.Fatalf("code: got %q, want %q", normalized.Code, tt.wantStreamCode)
				}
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

func TestDecodePropagatesEmitError(t *testing.T) {
	sentinel := errors.New("stop emitting")
	err := anthropic.New(protocol.ClientConfig{}).Decode(
		context.Background(),
		strings.NewReader(
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n",
		),
		func(protocol.Event) error {
			return sentinel
		},
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected emit error to propagate, got %v", err)
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
