package bedrock_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock"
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

func collectEvents(t *testing.T, adapter *bedrock.Protocol, r io.Reader) []protocol.Event {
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

func encodeHeader(name, value string) []byte {
	var out bytes.Buffer
	out.WriteByte(byte(len(name)))
	out.WriteString(name)
	out.WriteByte(bedrock.HeaderTypeString)
	var length [2]byte
	binary.BigEndian.PutUint16(length[:], uint16(len(value)))
	out.Write(length[:])
	out.WriteString(value)
	return out.Bytes()
}

func buildRawFrame(headerBytes, payload []byte) []byte {
	total := uint32(12 + len(headerBytes) + len(payload) + 4)
	var prelude [12]byte
	binary.BigEndian.PutUint32(prelude[0:4], total)
	binary.BigEndian.PutUint32(prelude[4:8], uint32(len(headerBytes)))
	binary.BigEndian.PutUint32(prelude[8:12], crc32.ChecksumIEEE(prelude[0:8]))
	message := append(append([]byte{}, prelude[:]...), headerBytes...)
	message = append(message, payload...)
	var checksum [4]byte
	binary.BigEndian.PutUint32(checksum[:], crc32.ChecksumIEEE(message))
	return append(message, checksum[:]...)
}

func buildFrame(headers [][2]string, payload []byte) []byte {
	var headerBytes bytes.Buffer
	for _, header := range headers {
		headerBytes.Write(encodeHeader(header[0], header[1]))
	}
	return buildRawFrame(headerBytes.Bytes(), payload)
}

func buildPrelude(total, headers uint32) []byte {
	var prelude [12]byte
	binary.BigEndian.PutUint32(prelude[0:4], total)
	binary.BigEndian.PutUint32(prelude[4:8], headers)
	binary.BigEndian.PutUint32(prelude[8:12], crc32.ChecksumIEEE(prelude[0:8]))
	return prelude[:]
}

func TestEventStreamFrameDecoding(t *testing.T) {
	data, err := os.ReadFile("testdata/converse_stream.eventstream")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	for _, size := range []int{len(data), 1, 2, 3, 4, 5, 6, 7} {
		reader := bedrock.NewFrameReader(&chunkedReader{data: data, size: size, offset: 0})
		frames := 0
		for {
			frame, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("chunk size %d: frame %d: %v", size, frames, err)
			}
			frames++
			if frames == 1 {
				if got := frame.Header(":message-type"); got != "event" {
					t.Fatalf("message-type: got %q", got)
				}
				if got := frame.Header(":event-type"); got != "messageStart" {
					t.Fatalf("event-type: got %q", got)
				}
				if got := frame.Header(":content-type"); got != "application/json" {
					t.Fatalf("content-type: got %q", got)
				}
				if len(frame.Headers) == 0 || frame.Headers[0].Type != bedrock.HeaderTypeString {
					t.Fatalf("expected string headers, got %#v", frame.Headers)
				}
				var payload struct {
					Role string `json:"role"`
				}
				if err := json.Unmarshal(frame.Payload, &payload); err != nil {
					t.Fatalf("decode payload: %v", err)
				}
				if payload.Role != "assistant" {
					t.Fatalf("role: got %q", payload.Role)
				}
			}
		}
		if frames != 15 {
			t.Fatalf("chunk size %d: got %d frames, want 15", size, frames)
		}
	}
}

func TestEventStreamFrameErrors(t *testing.T) {
	valid := buildFrame(
		[][2]string{{":message-type", "event"}, {":event-type", "messageStart"}},
		[]byte(`{"role":"assistant"}`),
	)

	t.Run("truncated prelude", func(t *testing.T) {
		_, err := bedrock.NewFrameReader(bytes.NewReader(valid[:5])).Next()
		assertFrameError(t, err, bedrock.ErrTruncatedFrame)
	})

	t.Run("truncated body", func(t *testing.T) {
		_, err := bedrock.NewFrameReader(bytes.NewReader(valid[:len(valid)-2])).Next()
		assertFrameError(t, err, bedrock.ErrTruncatedFrame)
	})

	t.Run("prelude CRC mismatch", func(t *testing.T) {
		corrupt := append([]byte(nil), valid...)
		corrupt[8] ^= 0xff
		_, err := bedrock.NewFrameReader(bytes.NewReader(corrupt)).Next()
		assertFrameError(t, err, bedrock.ErrPreludeCRCMismatch)
	})

	t.Run("message CRC mismatch", func(t *testing.T) {
		corrupt := append([]byte(nil), valid...)
		corrupt[len(corrupt)-1] ^= 0xff
		_, err := bedrock.NewFrameReader(bytes.NewReader(corrupt)).Next()
		assertFrameError(t, err, bedrock.ErrMessageCRCMismatch)
	})

	t.Run("declared length too large", func(t *testing.T) {
		prelude := buildPrelude(bedrock.DefaultMaxFrameBytes+1, 0)
		_, err := bedrock.NewFrameReader(bytes.NewReader(prelude)).Next()
		assertFrameError(t, err, bedrock.ErrFrameTooLarge)
	})

	t.Run("declared length too small", func(t *testing.T) {
		prelude := buildPrelude(15, 0)
		_, err := bedrock.NewFrameReader(bytes.NewReader(prelude)).Next()
		assertFrameError(t, err, bedrock.ErrInvalidFrame)
	})

	t.Run("headers exceed frame", func(t *testing.T) {
		prelude := buildPrelude(16, 1)
		_, err := bedrock.NewFrameReader(bytes.NewReader(prelude)).Next()
		assertFrameError(t, err, bedrock.ErrInvalidFrame)
	})

	t.Run("invalid header value type", func(t *testing.T) {
		frame := buildRawFrame([]byte{1, 'x', 99}, []byte(`{}`))
		_, err := bedrock.NewFrameReader(bytes.NewReader(frame)).Next()
		assertFrameError(t, err, bedrock.ErrInvalidHeader)
	})

	t.Run("truncated header name", func(t *testing.T) {
		frame := buildRawFrame([]byte{5, 'a'}, []byte(`{}`))
		_, err := bedrock.NewFrameReader(bytes.NewReader(frame)).Next()
		assertFrameError(t, err, bedrock.ErrInvalidHeader)
	})
}

func assertFrameError(t *testing.T, err, target error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %v, got nil", target)
	}
	if !errors.Is(err, target) {
		t.Fatalf("expected error matching %v, got %v", target, err)
	}
}

func TestDecodeConverseStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/converse_stream.eventstream")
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
			Arguments: `{"tz":`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     0,
			ID:        "toolu_weather",
			Name:      "get_weather",
			Arguments: `"Paris"}`,
			Type:      "function",
		},
		protocol.ToolCallDelta{
			Index:     1,
			ID:        "toolu_time",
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
			CacheWriteTokens: 2,
		},
	}

	adapter := bedrock.New(protocol.ClientConfig{})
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

func TestDecodeConverseStreamErrorStopsStream(t *testing.T) {
	data, err := os.ReadFile("testdata/converse_error.eventstream")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	events := collectEvents(t, bedrock.New(protocol.ClientConfig{}), bytes.NewReader(data))
	if len(events) != 1 {
		t.Fatalf("expected only the error event, got %d: %#v", len(events), events)
	}

	normalized, ok := events[0].(protocol.Error)
	if !ok {
		t.Fatalf("expected protocol.Error, got %T", events[0])
	}
	if normalized.Category != protocol.ErrorCategoryRateLimit {
		t.Fatalf("category: got %q, want rate_limit", normalized.Category)
	}
	if normalized.Code != "throttlingException" {
		t.Fatalf("code: got %q", normalized.Code)
	}
	if normalized.Type != "exception" {
		t.Fatalf("type: got %q", normalized.Type)
	}
	if normalized.Message != "Too many requests" {
		t.Fatalf("message: got %q", normalized.Message)
	}
}

func TestDecodeConverseErrorFrame(t *testing.T) {
	frame := buildFrame(
		[][2]string{
			{":message-type", "error"},
			{":error-code", "validationException"},
			{":error-message", "bad input"},
		},
		[]byte(`{"message":"ignored"}`),
	)

	events := collectEvents(
		t,
		bedrock.New(protocol.ClientConfig{}),
		bytes.NewReader(frame),
	)
	if len(events) != 1 {
		t.Fatalf("expected only the error event, got %d: %#v", len(events), events)
	}
	normalized, ok := events[0].(protocol.Error)
	if !ok {
		t.Fatalf("expected protocol.Error, got %T", events[0])
	}
	if normalized.Category != protocol.ErrorCategoryInvalidRequest {
		t.Fatalf("category: got %q, want invalid_request", normalized.Category)
	}
	if normalized.Code != "validationException" || normalized.Type != "error" {
		t.Fatalf("code/type: got %q/%q", normalized.Code, normalized.Type)
	}
	if normalized.Message != "bad input" {
		t.Fatalf("message: got %q", normalized.Message)
	}
}

func TestDecodeCorruptStreamReturnsError(t *testing.T) {
	data, err := os.ReadFile("testdata/converse_stream.eventstream")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	adapter := bedrock.New(protocol.ClientConfig{})

	err = adapter.Decode(
		context.Background(),
		bytes.NewReader(data[:len(data)-2]),
		func(protocol.Event) error { return nil },
	)
	if err == nil || !errors.Is(err, bedrock.ErrTruncatedFrame) {
		t.Fatalf("truncated stream error: got %v, want ErrTruncatedFrame", err)
	}

	corrupt := append([]byte(nil), data...)
	corrupt[len(corrupt)-1] ^= 0xff
	err = adapter.Decode(
		context.Background(),
		bytes.NewReader(corrupt),
		func(protocol.Event) error { return nil },
	)
	if err == nil || !errors.Is(err, bedrock.ErrMessageCRCMismatch) {
		t.Fatalf("corrupt stream error: got %v, want ErrMessageCRCMismatch", err)
	}
}

func TestBuildRequest(t *testing.T) {
	params := json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`)
	maxTokens := 256
	temperature := 0.25
	adapter := bedrock.New(protocol.ClientConfig{
		BaseURL: "https://bedrock-runtime.us-west-2.amazonaws.com/",
		APIKey:  "test-key",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "anthropic.claude-3-5-sonnet-20241022-v2:0",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "You are helpful"},
			{Role: protocol.RoleUser, Content: "weather in Paris?"},
			{
				Role:    protocol.RoleAssistant,
				Content: "checking",
				ToolCalls: []protocol.ToolCall{
					{
						ID:       "toolu_1",
						Type:     "function",
						Function: protocol.FunctionCall{Name: "get_weather", Arguments: `{"city":"Paris"}`},
					},
				},
			},
			{Role: protocol.RoleTool, ToolCallID: "toolu_1", Content: `{"temp":20}`},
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
	wantURL := "https://bedrock-runtime.us-west-2.amazonaws.com/model/anthropic.claude-3-5-sonnet-20241022-v2:0/converse-stream"
	if got := req.URL.String(); got != wantURL {
		t.Fatalf("url: got %q, want %q", got, wantURL)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "Accept", bedrock.AcceptEventStream)
	assertHeader(t, req.Header, "Authorization", "Bearer test-key")
	assertHeader(t, req.Header, "X-Test", "yes")

	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Text    *string `json:"text"`
				ToolUse *struct {
					ToolUseID string         `json:"toolUseId"`
					Name      string         `json:"name"`
					Input     map[string]any `json:"input"`
				} `json:"toolUse"`
				ToolResult *struct {
					ToolUseID string `json:"toolUseId"`
					Content   []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"toolResult"`
			} `json:"content"`
		} `json:"messages"`
		System []struct {
			Text string `json:"text"`
		} `json:"system"`
		ToolConfig *struct {
			Tools []struct {
				ToolSpec struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					InputSchema struct {
						JSON map[string]any `json:"json"`
					} `json:"inputSchema"`
				} `json:"toolSpec"`
			} `json:"tools"`
		} `json:"toolConfig"`
		InferenceConfig *struct {
			MaxTokens   int     `json:"maxTokens"`
			Temperature float64 `json:"temperature"`
		} `json:"inferenceConfig"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode request body: %v", err)
	}

	if len(body.System) != 1 || body.System[0].Text != "You are helpful" {
		t.Fatalf("unexpected system: %#v", body.System)
	}
	if len(body.Messages) != 3 {
		t.Fatalf("expected 3 messages (system folded out, tool grouped), got %d", len(body.Messages))
	}
	if body.Messages[0].Role != "user" ||
		len(body.Messages[0].Content) != 1 ||
		body.Messages[0].Content[0].Text == nil ||
		*body.Messages[0].Content[0].Text != "weather in Paris?" {
		t.Fatalf("unexpected user message: %#v", body.Messages[0])
	}
	assistant := body.Messages[1]
	if assistant.Role != "assistant" || len(assistant.Content) != 2 {
		t.Fatalf("unexpected assistant message: %#v", assistant)
	}
	if assistant.Content[0].Text == nil || *assistant.Content[0].Text != "checking" {
		t.Fatalf("unexpected assistant text: %#v", assistant.Content[0])
	}
	toolUse := assistant.Content[1].ToolUse
	if toolUse == nil || toolUse.ToolUseID != "toolu_1" || toolUse.Name != "get_weather" {
		t.Fatalf("unexpected toolUse: %#v", toolUse)
	}
	if toolUse.Input["city"] != "Paris" {
		t.Fatalf("unexpected toolUse input: %#v", toolUse.Input)
	}
	toolResult := body.Messages[2]
	if toolResult.Role != "user" || len(toolResult.Content) != 1 ||
		toolResult.Content[0].ToolResult == nil ||
		toolResult.Content[0].ToolResult.ToolUseID != "toolu_1" ||
		len(toolResult.Content[0].ToolResult.Content) != 1 ||
		toolResult.Content[0].ToolResult.Content[0].Text != `{"temp":20}` {
		t.Fatalf("unexpected tool result message: %#v", toolResult)
	}
	if body.ToolConfig == nil || len(body.ToolConfig.Tools) != 1 {
		t.Fatalf("unexpected toolConfig: %#v", body.ToolConfig)
	}
	spec := body.ToolConfig.Tools[0].ToolSpec
	if spec.Name != "get_weather" || spec.Description != "Get the current weather" {
		t.Fatalf("unexpected toolSpec: %#v", spec)
	}
	if spec.InputSchema.JSON["type"] != "object" {
		t.Fatalf("unexpected inputSchema: %#v", spec.InputSchema.JSON)
	}
	if body.InferenceConfig == nil ||
		body.InferenceConfig.MaxTokens != maxTokens ||
		body.InferenceConfig.Temperature != temperature {
		t.Fatalf("unexpected inferenceConfig: %#v", body.InferenceConfig)
	}
}

func TestBuildRequestDefaultsAndValidation(t *testing.T) {
	adapter := bedrock.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "amazon.nova-lite-v1:0",
	})
	if err != nil {
		t.Fatalf("build default request: %v", err)
	}
	want := bedrock.DefaultBaseURL + "/model/amazon.nova-lite-v1:0/converse-stream"
	if got := req.URL.String(); got != want {
		t.Fatalf("url: got %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "Accept", bedrock.AcceptEventStream)
	if req.Header.Get("Authorization") != "" {
		t.Fatalf("unexpected Authorization header: %q", req.Header.Get("Authorization"))
	}

	var body map[string]any
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	for _, key := range []string{"system", "toolConfig", "inferenceConfig"} {
		if _, ok := body[key]; ok {
			t.Fatalf("expected %s to be omitted, got %#v", key, body[key])
		}
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for missing model, got %T: %v", err, err)
	}

	badArgs := protocol.Request{
		Model: "amazon.nova-lite-v1:0",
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
	if normalized.Category != protocol.ErrorCategoryInvalidRequest {
		t.Fatalf("invalid arguments category: got %q", normalized.Category)
	}
}

func TestDecodeResponseMapsHTTPErrorAndDecodesSuccess(t *testing.T) {
	body, err := os.ReadFile("testdata/http_error.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	resp := &http.Response{
		StatusCode: http.StatusForbidden,
		Status:     http.StatusText(http.StatusForbidden),
		Header:     http.Header{"X-Request-ID": {"req-bedrock-403"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	adapter := bedrock.New(protocol.ClientConfig{})
	err = adapter.DecodeResponse(context.Background(), resp, func(protocol.Event) error {
		t.Fatal("event sink must not be called for an HTTP error")
		return nil
	})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error, got %T: %v", err, err)
	}
	if normalized.Category != protocol.ErrorCategoryPermission {
		t.Fatalf("category: got %q, want permission", normalized.Category)
	}
	if normalized.StatusCode != http.StatusForbidden {
		t.Fatalf("status: got %d", normalized.StatusCode)
	}
	if normalized.Message != "The security token included in the request is invalid." {
		t.Fatalf("message: got %q", normalized.Message)
	}

	streamData, err := os.ReadFile("testdata/converse_stream.eventstream")
	if err != nil {
		t.Fatalf("read stream fixture: %v", err)
	}
	success := &http.Response{
		StatusCode: http.StatusOK,
		Status:     http.StatusText(http.StatusOK),
		Header:     http.Header{"Content-Type": {bedrock.AcceptEventStream}},
		Body:       io.NopCloser(bytes.NewReader(streamData)),
	}
	var events []protocol.Event
	err = adapter.DecodeResponse(context.Background(), success, func(event protocol.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("decode successful response: %v", err)
	}
	if len(events) != 12 {
		t.Fatalf("expected 12 events, got %d", len(events))
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
