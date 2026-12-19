package gemini_test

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
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini"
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
	decoder *gemini.Protocol,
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
		`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`,
	)
	maxTokens := 512
	temperature := 0.3
	adapter := gemini.New(protocol.ClientConfig{
		BaseURL: "https://api.example.test/",
		APIKey:  "test-key",
		Headers: http.Header{"X-Test": {"yes"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-2.5-flash",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "be brief"},
			{Role: protocol.RoleUser, Content: "weather?"},
			{
				Role:    protocol.RoleAssistant,
				Content: "checking",
				ToolCalls: []protocol.ToolCall{
					{
						ID:   "call_weather",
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
				ToolCallID: "call_weather",
				Content:    `{"temp":20}`,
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
			{
				Type: "function",
				Function: protocol.FunctionDefinition{
					Name:        "get_weather",
					Description: "Duplicate declaration must be dropped",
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
	wantURL := "https://api.example.test/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse"
	if got := req.URL.String(); got != wantURL {
		t.Fatalf("url: got %q, want %q", got, wantURL)
	}
	assertHeader(t, req.Header, "Content-Type", "application/json")
	assertHeader(t, req.Header, "Accept", "text/event-stream")
	assertHeader(t, req.Header, "x-goog-api-key", "test-key")
	assertHeader(t, req.Header, "X-Test", "yes")
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("Authorization must not be set for x-goog-api-key auth, got %q", got)
	}

	payload, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode raw request body: %v", err)
	}
	for _, forbidden := range []string{"stream", "messages", "max_tokens", "temperature"} {
		if _, ok := raw[forbidden]; ok {
			t.Fatalf("Gemini request must not contain %q: %s", forbidden, payload)
		}
	}

	type functionCallBody struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	}
	type functionResponseBody struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Response struct {
			Result string `json:"result"`
		} `json:"response"`
	}
	type partBody struct {
		Text             string                `json:"text"`
		ThoughtSignature string                `json:"thoughtSignature"`
		FunctionCall     *functionCallBody     `json:"functionCall"`
		FunctionResponse *functionResponseBody `json:"functionResponse"`
	}
	var body struct {
		SystemInstruction *struct {
			Role  string     `json:"role"`
			Parts []partBody `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string     `json:"role"`
			Parts []partBody `json:"parts"`
		} `json:"contents"`
		Tools []struct {
			FunctionDeclarations []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parametersJsonSchema"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
		GenerationConfig *struct {
			MaxOutputTokens int     `json:"maxOutputTokens"`
			Temperature     float64 `json:"temperature"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("decode typed request body: %v", err)
	}

	if body.SystemInstruction == nil ||
		body.SystemInstruction.Role != "user" ||
		len(body.SystemInstruction.Parts) != 1 ||
		body.SystemInstruction.Parts[0].Text != "be brief" ||
		body.SystemInstruction.Parts[0].ThoughtSignature != "" {
		t.Fatalf("unexpected systemInstruction: %#v", body.SystemInstruction)
	}
	if len(body.Contents) != 3 {
		t.Fatalf("expected 3 contents, got %d: %#v", len(body.Contents), body.Contents)
	}
	if body.Contents[0].Role != "user" ||
		len(body.Contents[0].Parts) != 1 ||
		body.Contents[0].Parts[0].Text != "weather?" ||
		body.Contents[0].Parts[0].ThoughtSignature != gemini.MagicThoughtSignature {
		t.Fatalf("unexpected user content: %#v", body.Contents[0])
	}
	if body.Contents[1].Role != "model" || len(body.Contents[1].Parts) != 2 {
		t.Fatalf("unexpected model content: %#v", body.Contents[1])
	}
	if body.Contents[1].Parts[0].Text != "checking" ||
		body.Contents[1].Parts[0].ThoughtSignature != gemini.MagicThoughtSignature {
		t.Fatalf("unexpected model text part: %#v", body.Contents[1].Parts[0])
	}
	if body.Contents[1].Parts[1].ThoughtSignature != gemini.MagicThoughtSignature {
		t.Fatalf("functionCall part must carry the baseline magic signature: %#v", body.Contents[1].Parts[1])
	}
	call := body.Contents[1].Parts[1].FunctionCall
	if call == nil ||
		call.Name != "get_weather" ||
		call.Args["city"] != "Paris" ||
		call.ID != "" {
		t.Fatalf("unexpected functionCall for gemini-2.5: %#v", call)
	}
	if body.Contents[2].Role != "user" || len(body.Contents[2].Parts) != 1 {
		t.Fatalf("unexpected tool result content: %#v", body.Contents[2])
	}
	response := body.Contents[2].Parts[0].FunctionResponse
	if response == nil ||
		response.Name != "get_weather" ||
		response.Response.Result != `{"temp":20}` ||
		response.ID != "" {
		t.Fatalf("unexpected functionResponse for gemini-2.5: %#v", response)
	}
	if body.Contents[2].Parts[0].ThoughtSignature != "" {
		t.Fatalf("functionResponse must not carry a thought signature: %#v", body.Contents[2].Parts[0])
	}

	if len(body.Tools) != 1 || len(body.Tools[0].FunctionDeclarations) != 1 {
		t.Fatalf("expected one deduplicated function declaration, got %#v", body.Tools)
	}
	declaration := body.Tools[0].FunctionDeclarations[0]
	if declaration.Name != "get_weather" ||
		declaration.Description != "Get the current weather" {
		t.Fatalf("unexpected function declaration: %#v", declaration)
	}
	var schema map[string]any
	if err := json.Unmarshal(declaration.Parameters, &schema); err != nil {
		t.Fatalf("decode parametersJsonSchema: %v", err)
	}
	if schema["type"] != "object" {
		t.Fatalf("unexpected parametersJsonSchema: %#v", schema)
	}

	if body.GenerationConfig == nil ||
		body.GenerationConfig.MaxOutputTokens != maxTokens ||
		body.GenerationConfig.Temperature != temperature {
		t.Fatalf("unexpected generationConfig: %#v", body.GenerationConfig)
	}
}

func TestBuildRequestVariantsAndValidation(t *testing.T) {
	adapter := gemini.New(protocol.ClientConfig{})
	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-3.5-flash",
		Messages: []protocol.Message{
			{Role: protocol.RoleSystem, Content: "first"},
			{Role: protocol.RoleDeveloper, Content: "second"},
			{Role: protocol.RoleUser, Content: "question"},
			{
				Role:    protocol.RoleAssistant,
				Content: "",
				ToolCalls: []protocol.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: protocol.FunctionCall{
						Name:      "lookup",
						Arguments: `{"q":"go"}`,
					},
				}},
			},
			{
				Role:       protocol.RoleTool,
				ToolCallID: "call_1",
				Content:    "result",
			},
		},
	})
	if err != nil {
		t.Fatalf("build gemini-3.5 request: %v", err)
	}
	wantURL := gemini.DefaultBaseURL +
		"/v1beta/models/gemini-3.5-flash:streamGenerateContent?alt=sse"
	if got := req.URL.String(); got != wantURL {
		t.Fatalf("url: got %q, want %q", got, wantURL)
	}

	var body struct {
		SystemInstruction *struct {
			Role  string `json:"role"`
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				ThoughtSignature string `json:"thoughtSignature"`
				FunctionCall     *struct {
					ID   string          `json:"id"`
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				} `json:"functionCall"`
				FunctionResponse *struct {
					ID       string `json:"id"`
					Name     string `json:"name"`
					Response struct {
						Result string `json:"result"`
					} `json:"response"`
				} `json:"functionResponse"`
			} `json:"parts"`
		} `json:"contents"`
		GenerationConfig json.RawMessage `json:"generationConfig"`
		Tools            json.RawMessage `json:"tools"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.SystemInstruction == nil ||
		body.SystemInstruction.Role != "user" ||
		len(body.SystemInstruction.Parts) != 1 ||
		body.SystemInstruction.Parts[0].Text != "first\n\nsecond" {
		t.Fatalf("unexpected systemInstruction: %#v", body.SystemInstruction)
	}
	if len(body.Contents) != 3 {
		t.Fatalf("expected user, model, tool-result contents, got %#v", body.Contents)
	}
	call := body.Contents[1].Parts[0].FunctionCall
	if call == nil || call.ID != "call_1" || call.Name != "lookup" {
		t.Fatalf("expected functionCall id for gemini-3.5, got %#v", call)
	}
	if body.Contents[1].Parts[0].ThoughtSignature != gemini.MagicThoughtSignature {
		t.Fatalf("expected magic signature on functionCall part: %#v", body.Contents[1].Parts[0])
	}
	if string(call.Args) != `{"q":"go"}` {
		t.Fatalf("args: got %s", call.Args)
	}
	response := body.Contents[2].Parts[0].FunctionResponse
	if response == nil || response.ID != "call_1" || response.Name != "lookup" {
		t.Fatalf("expected functionResponse id for gemini-3.5, got %#v", response)
	}
	if len(body.GenerationConfig) != 0 {
		t.Fatalf("generationConfig should be omitted when unset: %s", body.GenerationConfig)
	}
	if len(body.Tools) != 0 {
		t.Fatalf("tools should be omitted when unset: %s", body.Tools)
	}

	prefixReq, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "models/gemini-3.5-flash",
	})
	if err != nil {
		t.Fatalf("build prefixed model request: %v", err)
	}
	if got := prefixReq.URL.String(); got != wantURL {
		t.Fatalf("prefixed model url: got %q, want %q", got, wantURL)
	}

	versioned := gemini.New(protocol.ClientConfig{BaseURL: "https://api.example.test/v1beta/"})
	versionedReq, err := versioned.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("build versioned base URL request: %v", err)
	}
	wantVersioned := "https://api.example.test/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse"
	if got := versionedReq.URL.String(); got != wantVersioned {
		t.Fatalf("versioned base URL: got %q, want %q", got, wantVersioned)
	}

	gateway := gemini.New(protocol.ClientConfig{
		BaseURL: "https://gateway.example.test/google/?key=abc",
		APIKey:  "test-key",
		Headers: http.Header{"X-Goog-Api-Key": {"override-key"}},
	})
	gatewayReq, err := gateway.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-2.5-flash",
		Tools: []protocol.Tool{{
			Type: "function",
			Function: protocol.FunctionDefinition{
				Name: "no_parameters",
			},
		}},
	})
	if err != nil {
		t.Fatalf("build gateway request: %v", err)
	}
	if got, want := gatewayReq.URL.Path, "/google/v1beta/models/gemini-2.5-flash:streamGenerateContent"; got != want {
		t.Fatalf("gateway path: got %q, want %q", got, want)
	}
	query := gatewayReq.URL.Query()
	if query.Get("alt") != "sse" || query.Get("key") != "abc" {
		t.Fatalf("unexpected query: %v", query)
	}
	assertHeader(t, gatewayReq.Header, "x-goog-api-key", "override-key")

	var gatewayBody struct {
		Tools []struct {
			FunctionDeclarations []struct {
				Parameters json.RawMessage `json:"parametersJsonSchema"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(gatewayReq.Body).Decode(&gatewayBody); err != nil {
		t.Fatalf("decode gateway body: %v", err)
	}
	var dummySchema struct {
		Type       string `json:"type"`
		Properties struct {
			Dummy struct {
				Type string `json:"type"`
			} `json:"dummy"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(gatewayBody.Tools[0].FunctionDeclarations[0].Parameters, &dummySchema); err != nil {
		t.Fatalf("decode dummy schema: %v", err)
	}
	if dummySchema.Type != "object" || dummySchema.Properties.Dummy.Type != "string" {
		t.Fatalf("unexpected dummy schema: %#v", dummySchema)
	}

	for _, model := range []string{"", "gemini-2.5?x=1", "maps/../secret"} {
		_, err := adapter.BuildRequest(context.Background(), protocol.Request{Model: model})
		var normalized *protocol.Error
		if !errors.As(err, &normalized) {
			t.Fatalf("model %q: expected *protocol.Error, got %T: %v", model, err, err)
		}
	}

	_, err = adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-2.5-flash",
		Tools: []protocol.Tool{{
			Type: "function",
			Function: protocol.FunctionDefinition{
				Name:       "broken_tool",
				Parameters: json.RawMessage(`{"type":`),
			},
		}},
	})
	var normalized *protocol.Error
	if !errors.As(err, &normalized) {
		t.Fatalf("expected *protocol.Error for invalid tool schema, got %T: %v", err, err)
	}
}

func TestDecodeStreamAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/gemini_stream.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.Event{
		protocol.ReasoningDelta{Text: "I should think."},
		protocol.TextDelta{Text: "Hello "},
		protocol.TextDelta{Text: "world"},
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
		protocol.Usage{
			PromptTokens:     10,
			CompletionTokens: 9,
			TotalTokens:      19,
			CachedTokens:     3,
			ReasoningTokens:  4,
		},
		protocol.Done{FinishReason: "stop"},
	}

	adapter := gemini.New(protocol.ClientConfig{})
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

func TestDecodeBlockedAndErrorStreams(t *testing.T) {
	tests := []struct {
		name     string
		fixture  string
		expected []protocol.Event
	}{
		{
			name:    "candidate blocked",
			fixture: "testdata/gemini_blocked.sse",
			expected: []protocol.Event{
				protocol.Usage{
					PromptTokens:     5,
					CompletionTokens: 1,
					TotalTokens:      6,
				},
				protocol.Error{
					Category: protocol.ErrorCategoryContentFilter,
					Code:     "SAFETY",
					Message:  "The content was blocked for safety reasons. Please adjust it and try again.",
				},
			},
		},
		{
			name:    "prompt blocked",
			fixture: "testdata/gemini_prompt_blocked.sse",
			expected: []protocol.Event{
				protocol.Error{
					Category: protocol.ErrorCategoryContentFilter,
					Code:     "PROHIBITED_CONTENT",
					Message:  "The content may contain prohibited content. Please adjust it and try again.",
				},
			},
		},
		{
			name:    "in-stream error",
			fixture: "testdata/gemini_error.sse",
			expected: []protocol.Event{
				protocol.Error{
					Category:   protocol.ErrorCategoryRateLimit,
					StatusCode: http.StatusTooManyRequests,
					Code:       "429",
					Type:       "RESOURCE_EXHAUSTED",
					Message:    "Resource has been exhausted (e.g. check quota).",
				},
			},
		},
	}

	adapter := gemini.New(protocol.ClientConfig{})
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

func TestDecodeMultiLineSSEBoundary(t *testing.T) {
	data, err := os.ReadFile("testdata/gemini_multiline.sse")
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

	adapter := gemini.New(protocol.ClientConfig{})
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
		"STOP":                      "stop",
		"FINISH_REASON_UNSPECIFIED": "stop",
		"MAX_TOKENS":                "length",
		"MALFORMED_FUNCTION_CALL":   "malformed_function_call",
	}

	adapter := gemini.New(protocol.ClientConfig{})
	for raw, want := range tests {
		t.Run(raw, func(t *testing.T) {
			stream := "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"" +
				raw +
				"\",\"index\":0}],\"usageMetadata\":{\"promptTokenCount\":2,\"candidatesTokenCount\":3,\"totalTokenCount\":5}}\n\n"

			events := collectEvents(t, adapter, strings.NewReader(stream))
			wantEvents := []protocol.Event{
				protocol.TextDelta{Text: "ok"},
				protocol.Usage{
					PromptTokens:     2,
					CompletionTokens: 3,
					TotalTokens:      5,
				},
				protocol.Done{FinishReason: want},
			}
			if !reflect.DeepEqual(events, wantEvents) {
				t.Fatalf("events:\n got: %#v\nwant: %#v", events, wantEvents)
			}
		})
	}

	for _, reason := range []string{
		"SAFETY",
		"PROHIBITED_CONTENT",
		"RECITATION",
		"BLOCKLIST",
		"SPII",
		"LANGUAGE",
		"IMAGE_SAFETY",
		"IMAGE_PROHIBITED_CONTENT",
	} {
		t.Run("blocked_"+reason, func(t *testing.T) {
			stream := "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"ignored\"}]},\"finishReason\":\"" +
				reason +
				"\",\"index\":0}]}\n\n"
			events := collectEvents(t, adapter, strings.NewReader(stream))
			if len(events) != 1 {
				t.Fatalf("expected only an error event, got %#v", events)
			}
			normalized, ok := events[0].(protocol.Error)
			if !ok {
				t.Fatalf("expected protocol.Error, got %T", events[0])
			}
			if normalized.Category != protocol.ErrorCategoryContentFilter || normalized.Code != reason {
				t.Fatalf("unexpected blocked error: %#v", normalized)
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
		StatusCode: http.StatusTooManyRequests,
		Status:     http.StatusText(http.StatusTooManyRequests),
		Header:     http.Header{"X-Request-ID": {"req-gemini-429"}},
		Body:       io.NopCloser(strings.NewReader(string(body))),
	}
	err = gemini.New(protocol.ClientConfig{}).DecodeResponse(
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
	if normalized.Code != "429" {
		t.Fatalf("code: got %q", normalized.Code)
	}
	if normalized.Type != "RESOURCE_EXHAUSTED" {
		t.Fatalf("type: got %q", normalized.Type)
	}
	if normalized.Message != "Resource has been exhausted (e.g. check quota)." {
		t.Fatalf("message: got %q", normalized.Message)
	}
	if normalized.RequestID != "req-gemini-429" {
		t.Fatalf("request id: got %q", normalized.RequestID)
	}
}

func TestDecodeMalformedInputs(t *testing.T) {
	adapter := gemini.New(protocol.ClientConfig{})

	tests := []struct {
		name           string
		input          string
		wantErr        string
		wantStreamCode string
	}{
		{
			name:    "malformed JSON chunk",
			input:   "data: {\"candidates\":\n\n",
			wantErr: "decode stream chunk",
		},
		{
			name:    "truncated JSON chunk",
			input:   "data: {\"candidates\":[",
			wantErr: "decode stream chunk",
		},
		{
			name:           "truncated after text",
			input:          "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]},\"index\":0}]}\n\n",
			wantErr:        "finish reason",
			wantStreamCode: "truncated_stream",
		},
		{
			name:           "usage only then EOF",
			input:          "data: {\"candidates\":[],\"usageMetadata\":{\"promptTokenCount\":1,\"totalTokenCount\":1}}\n\n",
			wantErr:        "finish reason",
			wantStreamCode: "truncated_stream",
		},
		{
			name:           "text then done sentinel",
			input:          "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]},\"index\":0}]}\n\ndata: [DONE]\n\n",
			wantErr:        "finish reason",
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
			input:          ": keep-alive\n\n",
			wantErr:        "empty",
			wantStreamCode: "empty_stream",
		},
		{
			name:           "done sentinel only",
			input:          "data: [DONE]\n\n",
			wantErr:        "empty",
			wantStreamCode: "empty_stream",
		},
		{
			name:           "null JSON chunk",
			input:          "data: null\n\n",
			wantErr:        "finish reason",
			wantStreamCode: "truncated_stream",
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

func TestDecodeNullContentAndEmptyPartsDoNotPanic(t *testing.T) {
	stream := "data: {\"candidates\":[{\"content\":null,\"finishReason\":\"STOP\",\"index\":0}]}\n\n"
	events := collectEvents(t, gemini.New(protocol.ClientConfig{}), strings.NewReader(stream))
	want := []protocol.Event{protocol.Done{FinishReason: "stop"}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events: got %#v, want %#v", events, want)
	}
}

func TestDecodePropagatesEmitError(t *testing.T) {
	sentinel := errors.New("stop emitting")
	err := gemini.New(protocol.ClientConfig{}).Decode(
		context.Background(),
		strings.NewReader(
			"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hi\"}]},\"index\":0}]}\n\n",
		),
		func(protocol.Event) error {
			return sentinel
		},
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected emit error to propagate, got %v", err)
	}
}

func TestBuildVertexRequestPathPrefix(t *testing.T) {
	adapter := gemini.New(protocol.ClientConfig{
		BaseURL:         "https://gateway.example.test/vertex/v1beta1",
		APIVersion:      "v1beta1",
		ModelPathPrefix: "projects/project-1/locations/us/publishers/google",
		Headers:         http.Header{"Authorization": {"Bearer vertex-token"}},
	})

	req, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "gemini-2.5-flash",
	})
	if err != nil {
		t.Fatalf("build Vertex request: %v", err)
	}
	want := "https://gateway.example.test/vertex/v1beta1/projects/project-1/locations/us/" +
		"publishers/google/models/gemini-2.5-flash:streamGenerateContent?alt=sse"
	if got := req.URL.String(); got != want {
		t.Fatalf("Vertex URL = %q, want %q", got, want)
	}
	assertHeader(t, req.Header, "Authorization", "Bearer vertex-token")

	qualified, err := adapter.BuildRequest(context.Background(), protocol.Request{
		Model: "projects/project-2/locations/global/publishers/google/models/gemini-3-pro",
	})
	if err != nil {
		t.Fatalf("build qualified Vertex request: %v", err)
	}
	wantQualified := "https://gateway.example.test/vertex/v1beta1/projects/project-2/locations/global/" +
		"publishers/google/models/gemini-3-pro:streamGenerateContent?alt=sse"
	if got := qualified.URL.String(); got != wantQualified {
		t.Fatalf("qualified Vertex URL = %q, want %q", got, wantQualified)
	}
}

func assertHeader(t *testing.T, header http.Header, key, want string) {
	t.Helper()
	if got := header.Get(key); got != want {
		t.Fatalf("header %s: got %q, want %q", key, got, want)
	}
}
