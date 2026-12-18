// Package openairesponses implements the OpenAI Responses API streaming
// protocol adapter.
package openairesponses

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
	// DefaultBaseURL is the default OpenAI API base URL.
	DefaultBaseURL = "https://api.openai.com/v1"

	responsesPath = "/responses"
)

// Protocol builds Responses API requests and decodes their streaming
// responses.
type Protocol struct {
	baseURL string
	apiKey  string
	headers http.Header
}

// New constructs a Responses API protocol adapter.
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

type responsesRequest struct {
	Model           string               `json:"model"`
	Input           []responsesInputItem `json:"input"`
	Tools           []responsesTool      `json:"tools,omitempty"`
	Stream          bool                 `json:"stream"`
	MaxOutputTokens *int                 `json:"max_output_tokens,omitempty"`
	Temperature     *float64             `json:"temperature,omitempty"`
	Store           bool                 `json:"store"`
}

type responsesInputItem struct {
	Type      string        `json:"type,omitempty"`
	Role      protocol.Role `json:"role,omitempty"`
	Content   *string       `json:"content,omitempty"`
	CallID    string        `json:"call_id,omitempty"`
	Name      string        `json:"name,omitempty"`
	Arguments string        `json:"arguments,omitempty"`
	Output    *string       `json:"output,omitempty"`
}

type responsesTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name,omitempty"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

// BuildRequest constructs a POST /responses request with stream and input
// mapped from the normalized request. Store is always false, matching the
// baseline runtime's stateless default.
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openairesponses: nil protocol",
		}
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openairesponses: model is required",
		}
	}

	body := responsesRequest{
		Model:           req.Model,
		Input:           convertInput(req.Messages),
		Tools:           convertTools(req.Tools),
		Stream:          req.Stream,
		MaxOutputTokens: req.MaxTokens,
		Temperature:     req.Temperature,
		Store:           false,
	}

	endpoint, err := protocol.JoinURL(p.baseURL, responsesPath)
	if err != nil {
		return nil, err
	}

	return protocol.NewJSONRequest(
		ctx,
		http.MethodPost,
		endpoint,
		body,
		p.apiKey,
		p.headers,
	)
}

func convertInput(messages []protocol.Message) []responsesInputItem {
	items := make([]responsesInputItem, 0, len(messages))
	for _, message := range messages {
		content := message.Content

		switch message.Role {
		case protocol.RoleTool:
			items = append(items, responsesInputItem{
				Type:   "function_call_output",
				CallID: message.ToolCallID,
				Output: &content,
			})
		case protocol.RoleAssistant:
			if len(message.ToolCalls) == 0 {
				items = append(items, responsesInputItem{
					Role:    protocol.RoleAssistant,
					Content: &content,
				})
				continue
			}
			if message.Content != "" {
				items = append(items, responsesInputItem{
					Role:    protocol.RoleAssistant,
					Content: &content,
				})
			}
			for _, call := range message.ToolCalls {
				items = append(items, responsesInputItem{
					Type:      "function_call",
					CallID:    call.ID,
					Name:      call.Function.Name,
					Arguments: call.Function.Arguments,
				})
			}
		default:
			role := message.Role
			if role == protocol.RoleSystem {
				role = protocol.RoleDeveloper
			}
			items = append(items, responsesInputItem{
				Role:    role,
				Content: &content,
			})
		}
	}
	return items
}

func convertTools(tools []protocol.Tool) []responsesTool {
	converted := make([]responsesTool, 0, len(tools))
	for _, tool := range tools {
		toolType := tool.Type
		if toolType == "" {
			toolType = "function"
		}
		converted = append(converted, responsesTool{
			Type:        toolType,
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			Parameters:  tool.Function.Parameters,
			Strict:      tool.Function.Strict,
		})
	}
	return converted
}

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful Responses API SSE stream.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// Decode reads a Responses API SSE stream and emits normalized events.
func (*Protocol) Decode(ctx context.Context, r io.Reader, emit protocol.EmitFunc) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openairesponses: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openairesponses: nil event sink",
		}
	}

	state := streamState{
		toolsByOutput: make(map[int]toolState),
		toolsByRef:    make(map[string]toolState),
	}
	sse := protocol.NewSSEReader(r)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		sseEvent, err := sse.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("openairesponses: read SSE stream: %w", err)
		}
		if sseEvent.Done {
			return nil
		}
		if strings.TrimSpace(sseEvent.Data) == "" {
			continue
		}

		stop, err := state.decodeEvent(ctx, []byte(sseEvent.Data), emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

type streamState struct {
	toolsByOutput map[int]toolState
	toolsByRef    map[string]toolState
	nextToolIndex int
}

type toolState struct {
	index int
	id    string
	name  string
	typ   string
}

type streamEvent struct {
	Type        string          `json:"type"`
	ItemID      string          `json:"item_id"`
	OutputIndex *int            `json:"output_index"`
	Delta       json.RawMessage `json:"delta"`
	Error       *responseError  `json:"error"`
	Code        json.RawMessage `json:"code"`
	Message     string          `json:"message"`
	Param       string          `json:"param"`
	Response    *responseObject `json:"response"`
	Item        *responseItem   `json:"item"`
}

type responseObject struct {
	ID                string                     `json:"id"`
	Status            string                     `json:"status"`
	Error             *responseError             `json:"error"`
	IncompleteDetails *responseIncompleteDetails `json:"incomplete_details"`
	Usage             *responseUsage             `json:"usage"`
}

type responseIncompleteDetails struct {
	Reason string `json:"reason"`
}

type responseItem struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type responseError struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

type responseUsage struct {
	InputTokens         int64                       `json:"input_tokens"`
	OutputTokens        int64                       `json:"output_tokens"`
	TotalTokens         int64                       `json:"total_tokens"`
	InputTokensDetails  *responseInputTokenDetails  `json:"input_tokens_details"`
	OutputTokensDetails *responseOutputTokenDetails `json:"output_tokens_details"`
}

type responseInputTokenDetails struct {
	CachedTokens *int64 `json:"cached_tokens"`
}

type responseOutputTokenDetails struct {
	ReasoningTokens *int64 `json:"reasoning_tokens"`
}

func (s *streamState) decodeEvent(
	ctx context.Context,
	data []byte,
	emit protocol.EmitFunc,
) (bool, error) {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return false, fmt.Errorf("openairesponses: decode stream event: %w", err)
	}

	switch event.Type {
	case "response.output_text.delta":
		delta, err := decodeDelta(event.Delta, event.Type)
		if err != nil {
			return false, err
		}
		if delta != "" {
			if err := emitEvent(ctx, emit, protocol.TextDelta{Text: delta}); err != nil {
				return false, err
			}
		}

	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		delta, err := decodeDelta(event.Delta, event.Type)
		if err != nil {
			return false, err
		}
		if delta != "" {
			if err := emitEvent(ctx, emit, protocol.ReasoningDelta{Text: delta}); err != nil {
				return false, err
			}
		}

	case "response.output_item.added":
		if err := s.decodeOutputItem(ctx, event, emit); err != nil {
			return false, err
		}

	case "response.function_call_arguments.delta":
		delta, err := decodeDelta(event.Delta, event.Type)
		if err != nil {
			return false, err
		}
		if delta == "" {
			break
		}
		meta, ok := s.resolveTool(event)
		if !ok {
			meta = toolState{
				index: outputIndex(event),
				id:    event.ItemID,
				typ:   "function",
			}
		}
		deltaEvent := protocol.ToolCallDelta{
			Index:     meta.index,
			ID:        meta.id,
			Name:      meta.name,
			Arguments: delta,
			Type:      meta.typ,
		}
		if err := emitEvent(ctx, emit, deltaEvent); err != nil {
			return false, err
		}

	case "response.completed":
		if event.Response != nil && event.Response.Usage != nil {
			if err := emitEvent(ctx, emit, convertUsage(event.Response.Usage)); err != nil {
				return false, err
			}
		}
		if err := emitEvent(ctx, emit, protocol.Done{FinishReason: "stop"}); err != nil {
			return false, err
		}

	case "response.incomplete":
		if event.Response != nil && event.Response.Usage != nil {
			if err := emitEvent(ctx, emit, convertUsage(event.Response.Usage)); err != nil {
				return false, err
			}
		}
		finishReason := incompleteFinishReason(event.Response)
		if err := emitEvent(ctx, emit, protocol.Done{FinishReason: finishReason}); err != nil {
			return false, err
		}

	case "response.failed":
		if event.Response != nil && event.Response.Usage != nil {
			if err := emitEvent(ctx, emit, convertUsage(event.Response.Usage)); err != nil {
				return false, err
			}
		}
		streamErr := responseFailureError(event)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil

	case "error":
		streamErr := topLevelError(event)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil
	}

	return false, nil
}

func (s *streamState) decodeOutputItem(
	ctx context.Context,
	event streamEvent,
	emit protocol.EmitFunc,
) error {
	if event.Item == nil || event.Item.Type != "function_call" {
		return nil
	}

	id := event.Item.CallID
	if id == "" {
		id = event.Item.ID
	}
	arguments, err := decodeArguments(event.Item.Arguments)
	if err != nil {
		return err
	}

	meta := toolState{
		index: s.nextToolIndex,
		id:    id,
		name:  event.Item.Name,
		typ:   "function",
	}
	s.nextToolIndex++

	index := outputIndex(event)
	s.toolsByOutput[index] = meta
	if event.Item.ID != "" {
		s.toolsByRef[event.Item.ID] = meta
	}
	if event.Item.CallID != "" {
		s.toolsByRef[event.Item.CallID] = meta
	}

	return emitEvent(ctx, emit, protocol.ToolCallDelta{
		Index:     meta.index,
		ID:        meta.id,
		Name:      meta.name,
		Arguments: arguments,
		Type:      meta.typ,
	})
}

func (s *streamState) resolveTool(event streamEvent) (toolState, bool) {
	if event.OutputIndex != nil {
		if meta, ok := s.toolsByOutput[*event.OutputIndex]; ok {
			return meta, true
		}
	}
	if event.ItemID != "" {
		if meta, ok := s.toolsByRef[event.ItemID]; ok {
			return meta, true
		}
	}
	return toolState{}, false
}

func convertUsage(usage *responseUsage) protocol.Usage {
	normalized := protocol.Usage{
		PromptTokens:     usage.InputTokens,
		CompletionTokens: usage.OutputTokens,
		TotalTokens:      usage.TotalTokens,
	}
	if usage.InputTokensDetails != nil && usage.InputTokensDetails.CachedTokens != nil {
		normalized.CachedTokens = *usage.InputTokensDetails.CachedTokens
	}
	if usage.OutputTokensDetails != nil && usage.OutputTokensDetails.ReasoningTokens != nil {
		normalized.ReasoningTokens = *usage.OutputTokensDetails.ReasoningTokens
	}
	return normalized
}

func incompleteFinishReason(response *responseObject) string {
	if response == nil || response.IncompleteDetails == nil || response.IncompleteDetails.Reason == "" {
		return "incomplete"
	}
	if response.IncompleteDetails.Reason == "max_output_tokens" {
		return "length"
	}
	return response.IncompleteDetails.Reason
}

func responseFailureError(event streamEvent) *protocol.Error {
	var (
		message string
		typ     string
		code    string
		param   string
	)

	switch {
	case event.Response != nil && event.Response.Error != nil:
		message = event.Response.Error.Message
		typ = event.Response.Error.Type
		code = rawScalarString(event.Response.Error.Code)
		param = event.Response.Error.Param
	case event.Error != nil:
		message = event.Error.Message
		typ = event.Error.Type
		code = rawScalarString(event.Error.Code)
		param = event.Error.Param
	default:
		message = event.Message
		code = rawScalarString(event.Code)
		param = event.Param
	}

	if message == "" {
		message = "The provider reported the response as failed."
	}
	normalized := protocol.NewStreamError(code, typ, message)
	normalized.Param = param
	return normalized
}

func topLevelError(event streamEvent) *protocol.Error {
	var (
		message string
		typ     string
		code    string
		param   string
	)

	if event.Error != nil && (event.Error.Message != "" || len(bytes.TrimSpace(event.Error.Code)) > 0) {
		message = event.Error.Message
		typ = event.Error.Type
		code = rawScalarString(event.Error.Code)
		param = event.Error.Param
	} else {
		message = event.Message
		code = rawScalarString(event.Code)
		param = event.Param
	}

	normalized := protocol.NewStreamError(code, typ, message)
	normalized.Param = param
	return normalized
}

func decodeDelta(raw json.RawMessage, eventType string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", fmt.Errorf("openairesponses: %s delta is not a string", eventType)
	}
	return value, nil
}

func decodeArguments(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", fmt.Errorf("openairesponses: function_call arguments is not a string")
	}
	return value, nil
}

func rawScalarString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		return text
	}
	return string(trimmed)
}

func outputIndex(event streamEvent) int {
	if event.OutputIndex != nil && *event.OutputIndex >= 0 {
		return *event.OutputIndex
	}
	return 0
}

func emitEvent(ctx context.Context, emit protocol.EmitFunc, event protocol.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(event)
}
