package bedrock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

const (
	// DefaultBaseURL is the us-east-1 Bedrock Runtime endpoint, matching the
	// baseline provider's default region. Configure BaseURL for other regions,
	// custom endpoints, or SigV4 middleware.
	DefaultBaseURL = "https://bedrock-runtime.us-east-1.amazonaws.com"

	// AcceptEventStream is the Accept media type required by Converse Stream.
	AcceptEventStream = "application/vnd.amazon.eventstream"
)

// Protocol builds Bedrock Converse Stream requests and decodes their
// EventStream responses.
type Protocol struct {
	baseURL string
	apiKey  string
	headers http.Header
}

// New constructs a Bedrock Converse Stream protocol adapter.
func New(cfg protocol.ClientConfig) *Protocol {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	var headers http.Header
	if cfg.Headers != nil {
		headers = cfg.Headers.Clone()
	}

	return &Protocol{
		baseURL: baseURL,
		apiKey:  cfg.APIKey,
		headers: headers,
	}
}

var (
	_ protocol.Decoder         = (*Protocol)(nil)
	_ protocol.RequestBuilder  = (*Protocol)(nil)
	_ protocol.ResponseDecoder = (*Protocol)(nil)
)

type converseStreamRequest struct {
	Messages        []converseMessage        `json:"messages"`
	System          []converseSystemBlock    `json:"system,omitempty"`
	ToolConfig      *converseToolConfig      `json:"toolConfig,omitempty"`
	InferenceConfig *converseInferenceConfig `json:"inferenceConfig,omitempty"`
}

type converseMessage struct {
	Role    string                 `json:"role"`
	Content []converseContentBlock `json:"content"`
}

type converseContentBlock struct {
	Text       *string             `json:"text,omitempty"`
	ToolUse    *converseToolUse    `json:"toolUse,omitempty"`
	ToolResult *converseToolResult `json:"toolResult,omitempty"`
}

type converseToolUse struct {
	ToolUseID string          `json:"toolUseId"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
}

type converseToolResult struct {
	ToolUseID string                      `json:"toolUseId"`
	Content   []converseToolResultContent `json:"content"`
}

type converseToolResultContent struct {
	Text string `json:"text"`
}

type converseSystemBlock struct {
	Text string `json:"text"`
}

type converseToolConfig struct {
	Tools []converseToolSpecWrapper `json:"tools"`
}

type converseToolSpecWrapper struct {
	ToolSpec converseToolSpec `json:"toolSpec"`
}

type converseToolSpec struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	InputSchema converseInputSchema `json:"inputSchema"`
}

type converseInputSchema struct {
	JSON json.RawMessage `json:"json"`
}

type converseInferenceConfig struct {
	MaxTokens   *int     `json:"maxTokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
}

var defaultToolSchema = json.RawMessage(`{"type":"object","properties":{}}`)

// BuildRequest constructs a POST /model/{modelId}/converse-stream request.
// The Accept header defaults to application/vnd.amazon.eventstream and custom
// headers may override it.
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "bedrock: nil protocol",
		}
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "bedrock: model is required",
		}
	}

	messages, system, err := convertMessages(req.Messages)
	if err != nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryInvalidRequest,
			Message:  "bedrock: " + err.Error(),
		}
	}

	body := converseStreamRequest{
		Messages:   messages,
		System:     system,
		ToolConfig: convertTools(req.Tools),
	}
	if req.MaxTokens != nil || req.Temperature != nil {
		body.InferenceConfig = &converseInferenceConfig{
			MaxTokens:   req.MaxTokens,
			Temperature: req.Temperature,
		}
	}

	endpoint, err := protocol.JoinURL(p.baseURL, "/model/"+req.Model+"/converse-stream")
	if err != nil {
		return nil, err
	}

	headers := make(http.Header)
	if p.headers != nil {
		headers = p.headers.Clone()
	}
	if headers.Get("Accept") == "" {
		headers.Set("Accept", AcceptEventStream)
	}

	return protocol.NewJSONRequest(
		ctx,
		http.MethodPost,
		endpoint,
		body,
		p.apiKey,
		headers,
	)
}

func convertMessages(
	messages []protocol.Message,
) ([]converseMessage, []converseSystemBlock, error) {
	converted := make([]converseMessage, 0, len(messages))
	var system []converseSystemBlock

	for _, message := range messages {
		switch message.Role {
		case protocol.RoleSystem, protocol.RoleDeveloper:
			system = append(system, converseSystemBlock{Text: message.Content})

		case protocol.RoleTool:
			block := converseContentBlock{
				ToolResult: &converseToolResult{
					ToolUseID: message.ToolCallID,
					Content: []converseToolResultContent{
						{Text: message.Content},
					},
				},
			}
			if count := len(converted); count > 0 &&
				converted[count-1].Role == string(protocol.RoleUser) &&
				len(converted[count-1].Content) > 0 &&
				converted[count-1].Content[0].ToolResult != nil {
				converted[count-1].Content = append(converted[count-1].Content, block)
				continue
			}
			converted = append(converted, converseMessage{
				Role:    string(protocol.RoleUser),
				Content: []converseContentBlock{block},
			})

		case protocol.RoleAssistant:
			blocks := make([]converseContentBlock, 0, len(message.ToolCalls)+1)
			if message.Content != "" || len(message.ToolCalls) == 0 {
				blocks = append(blocks, textContentBlock(message.Content))
			}
			for _, call := range message.ToolCalls {
				input, err := encodeToolInput(call.Function.Arguments)
				if err != nil {
					return nil, nil, fmt.Errorf("tool call %q: %w", call.ID, err)
				}
				blocks = append(blocks, converseContentBlock{
					ToolUse: &converseToolUse{
						ToolUseID: call.ID,
						Name:      call.Function.Name,
						Input:     input,
					},
				})
			}
			converted = append(converted, converseMessage{
				Role:    string(protocol.RoleAssistant),
				Content: blocks,
			})

		default:
			role := string(message.Role)
			if role == "" {
				role = string(protocol.RoleUser)
			}
			converted = append(converted, converseMessage{
				Role:    role,
				Content: []converseContentBlock{textContentBlock(message.Content)},
			})
		}
	}

	return converted, system, nil
}

func textContentBlock(text string) converseContentBlock {
	value := text
	return converseContentBlock{Text: &value}
}

func encodeToolInput(arguments string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" || trimmed == "null" {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid([]byte(trimmed)) {
		return nil, errors.New("arguments are not valid JSON")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(trimmed)); err != nil {
		return nil, fmt.Errorf("compact arguments: %w", err)
	}
	return json.RawMessage(compact.Bytes()), nil
}

func convertTools(tools []protocol.Tool) *converseToolConfig {
	if len(tools) == 0 {
		return nil
	}

	specs := make([]converseToolSpecWrapper, 0, len(tools))
	for _, tool := range tools {
		parameters := json.RawMessage(bytesTrimSpace(tool.Function.Parameters))
		if len(parameters) == 0 || string(parameters) == "null" {
			parameters = defaultToolSchema
		}
		specs = append(specs, converseToolSpecWrapper{
			ToolSpec: converseToolSpec{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				InputSchema: converseInputSchema{JSON: parameters},
			},
		})
	}
	return &converseToolConfig{Tools: specs}
}

func bytesTrimSpace(raw json.RawMessage) []byte {
	return []byte(strings.TrimSpace(string(raw)))
}

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful Converse Stream EventStream body.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// Decode reads an AWS EventStream body and emits normalized Converse Stream
// events. A malformed frame is returned as an error; protocol exceptions and
// error frames are emitted as protocol.Error and stop decoding.
func (*Protocol) Decode(ctx context.Context, r io.Reader, emit protocol.EmitFunc) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "bedrock: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "bedrock: nil event sink",
		}
	}

	state := streamState{tools: make(map[int]toolState)}
	reader := NewFrameReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		frame, err := reader.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("bedrock: read eventstream frame: %w", err)
		}

		stop, err := state.decodeFrame(ctx, frame, emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

type streamState struct {
	tools         map[int]toolState
	nextToolIndex int
}

type toolState struct {
	index int
	id    string
	name  string
	typ   string
}

type contentBlockDeltaEvent struct {
	ContentBlockIndex int               `json:"contentBlockIndex"`
	Delta             contentBlockDelta `json:"delta"`
}

type contentBlockDelta struct {
	Text             string                 `json:"text"`
	ReasoningContent *reasoningContentDelta `json:"reasoningContent"`
	ToolUse          *toolUseInputDelta     `json:"toolUse"`
}

type reasoningContentDelta struct {
	Text string `json:"text"`
}

type toolUseInputDelta struct {
	Input string `json:"input"`
}

type contentBlockStartEvent struct {
	ContentBlockIndex int               `json:"contentBlockIndex"`
	Start             contentBlockStart `json:"start"`
}

type contentBlockStart struct {
	ToolUse *toolUseStart `json:"toolUse"`
}

type toolUseStart struct {
	ToolUseID string `json:"toolUseId"`
	Name      string `json:"name"`
}

type messageStopEvent struct {
	StopReason string `json:"stopReason"`
}

type metadataEvent struct {
	Usage *metadataUsage `json:"usage"`
}

type metadataUsage struct {
	InputTokens           *int64 `json:"inputTokens"`
	OutputTokens          *int64 `json:"outputTokens"`
	TotalTokens           *int64 `json:"totalTokens"`
	CacheReadInputTokens  *int64 `json:"cacheReadInputTokens"`
	CacheWriteInputTokens *int64 `json:"cacheWriteInputTokens"`
}

type ignoreEvent struct {
	ContentBlockIndex *int `json:"contentBlockIndex"`
}

func (s *streamState) decodeFrame(
	ctx context.Context,
	frame Frame,
	emit protocol.EmitFunc,
) (bool, error) {
	messageType := frameHeader(frame, ":message-type", "message-type")
	eventType := frameHeader(frame, ":event-type", "event-type")
	exceptionType := frameHeader(frame, ":exception-type", "exception-type")

	switch messageType {
	case "exception":
		streamErr := decodeExceptionError(exceptionType, frame.Payload)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil

	case "error":
		code := frameHeader(frame, ":error-code", "error-code")
		message := frameHeader(frame, ":error-message", "error-message")
		streamErr := decodeErrorFrame(code, message, frame.Payload)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil

	case "event", "":
		if eventType == "" {
			if exceptionType != "" {
				streamErr := decodeExceptionError(exceptionType, frame.Payload)
				if err := emitEvent(ctx, emit, *streamErr); err != nil {
					return false, err
				}
				return true, nil
			}
			return false, fmt.Errorf(
				"bedrock: eventstream frame missing event-type (message-type %q)",
				messageType,
			)
		}

	default:
		return false, fmt.Errorf(
			"bedrock: unsupported eventstream message-type %q",
			messageType,
		)
	}

	return s.decodeEvent(ctx, eventType, frame.Payload, emit)
}

func (s *streamState) decodeEvent(
	ctx context.Context,
	eventType string,
	payload []byte,
	emit protocol.EmitFunc,
) (bool, error) {
	switch eventType {
	case "messageStart":
		var event struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		return false, nil

	case "contentBlockDelta":
		var event contentBlockDeltaEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		if event.Delta.ReasoningContent != nil && event.Delta.ReasoningContent.Text != "" {
			if err := emitEvent(ctx, emit, protocol.ReasoningDelta{
				Text: event.Delta.ReasoningContent.Text,
			}); err != nil {
				return false, err
			}
		}
		if event.Delta.Text != "" {
			if err := emitEvent(ctx, emit, protocol.TextDelta{Text: event.Delta.Text}); err != nil {
				return false, err
			}
		}
		if event.Delta.ToolUse != nil && event.Delta.ToolUse.Input != "" {
			meta, ok := s.tools[event.ContentBlockIndex]
			if !ok {
				meta = toolState{
					index: s.nextToolIndex,
					typ:   "function",
				}
				s.nextToolIndex++
				s.tools[event.ContentBlockIndex] = meta
			}
			if err := emitEvent(ctx, emit, protocol.ToolCallDelta{
				Index:     meta.index,
				ID:        meta.id,
				Name:      meta.name,
				Arguments: event.Delta.ToolUse.Input,
				Type:      meta.typ,
			}); err != nil {
				return false, err
			}
		}
		return false, nil

	case "contentBlockStart":
		var event contentBlockStartEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		if event.Start.ToolUse == nil {
			return false, nil
		}
		meta := toolState{
			index: s.nextToolIndex,
			id:    event.Start.ToolUse.ToolUseID,
			name:  event.Start.ToolUse.Name,
			typ:   "function",
		}
		s.nextToolIndex++
		s.tools[event.ContentBlockIndex] = meta
		if err := emitEvent(ctx, emit, protocol.ToolCallDelta{
			Index: meta.index,
			ID:    meta.id,
			Name:  meta.name,
			Type:  meta.typ,
		}); err != nil {
			return false, err
		}
		return false, nil

	case "contentBlockStop":
		var event ignoreEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		return false, nil

	case "messageStop":
		var event messageStopEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		if err := emitEvent(ctx, emit, protocol.Done{
			FinishReason: mapStopReason(event.StopReason),
		}); err != nil {
			return false, err
		}
		return false, nil

	case "metadata":
		var event metadataEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return false, fmt.Errorf("bedrock: decode %s event: %w", eventType, err)
		}
		if event.Usage != nil {
			if err := emitEvent(ctx, emit, convertUsage(event.Usage)); err != nil {
				return false, err
			}
		}
		return false, nil

	default:
		return false, nil
	}
}

func frameHeader(frame Frame, names ...string) string {
	for _, name := range names {
		if value := frame.Header(name); value != "" {
			return value
		}
	}
	return ""
}

func mapStopReason(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return "stop"
	case "tool_use":
		return "tool_calls"
	case "max_tokens", "model_context_window_exceeded":
		return "length"
	case "guardrail_intervened", "content_filtered":
		return "content_filter"
	case "":
		return "stop"
	default:
		return reason
	}
}

func convertUsage(usage *metadataUsage) protocol.Usage {
	input := int64Value(usage.InputTokens)
	output := int64Value(usage.OutputTokens)
	total := input + output
	if usage.TotalTokens != nil {
		total = *usage.TotalTokens
	}
	return protocol.Usage{
		PromptTokens:     input,
		CompletionTokens: output,
		TotalTokens:      total,
		CachedTokens:     int64Value(usage.CacheReadInputTokens),
		CacheWriteTokens: int64Value(usage.CacheWriteInputTokens),
	}
}

func int64Value(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func decodeExceptionError(exceptionType string, payload []byte) *protocol.Error {
	message := payloadMessage(payload)
	code := exceptionType
	if code == "" {
		code = "exception"
	}
	normalized := protocol.NewStreamError(code, "exception", message)
	applyBedrockCategory(normalized, code)
	return normalized
}

func decodeErrorFrame(code, headerMessage string, payload []byte) *protocol.Error {
	message := firstNonEmpty(headerMessage, payloadMessage(payload))
	normalized := protocol.NewStreamError(code, "error", message)
	applyBedrockCategory(normalized, code)
	return normalized
}

func payloadMessage(payload []byte) string {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" {
		return ""
	}

	var object struct {
		Message string `json:"message"`
		Upper   string `json:"Message"`
	}
	if err := json.Unmarshal([]byte(trimmed), &object); err == nil {
		if message := firstNonEmpty(object.Message, object.Upper); message != "" {
			return message
		}
	}

	var text string
	if err := json.Unmarshal([]byte(trimmed), &text); err == nil {
		return text
	}
	return trimmed
}

func applyBedrockCategory(normalized *protocol.Error, code string) {
	lower := strings.ToLower(strings.TrimSpace(code))
	if lower == "" {
		return
	}
	switch {
	case strings.Contains(lower, "throttl"),
		strings.Contains(lower, "toomanyrequests"):
		normalized.Category = protocol.ErrorCategoryRateLimit
	case strings.Contains(lower, "servicequotaexceeded"),
		strings.Contains(lower, "quota"):
		normalized.Category = protocol.ErrorCategoryQuota
	case strings.Contains(lower, "validationexception"),
		strings.Contains(lower, "invalidrequest"):
		normalized.Category = protocol.ErrorCategoryInvalidRequest
	case strings.Contains(lower, "accessdenied"),
		strings.Contains(lower, "permission"):
		normalized.Category = protocol.ErrorCategoryPermission
	case strings.Contains(lower, "unrecognizedclient"),
		strings.Contains(lower, "expiredtoken"),
		strings.Contains(lower, "unauthorized"):
		normalized.Category = protocol.ErrorCategoryAuthentication
	case strings.Contains(lower, "resourcenotfound"),
		strings.Contains(lower, "modelnotfound"):
		normalized.Category = protocol.ErrorCategoryNotFound
	case strings.Contains(lower, "internalserver"),
		strings.Contains(lower, "serviceunavailable"),
		strings.Contains(lower, "modelnotready"),
		strings.Contains(lower, "modeltimeout"),
		strings.Contains(lower, "modelstreamerror"):
		normalized.Category = protocol.ErrorCategoryServer
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func emitEvent(ctx context.Context, emit protocol.EmitFunc, event protocol.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(event)
}
