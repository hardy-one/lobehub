// Package openaichat implements the OpenAI Chat Completions streaming protocol
// adapter.
package openaichat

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

	chatCompletionsPath = "/chat/completions"
)

// Protocol builds Chat Completions requests and decodes their streaming
// responses.
type Protocol struct {
	baseURL string
	apiKey  string
	headers http.Header
}

// New constructs a Chat Completions protocol adapter.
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

type chatRequest struct {
	Model         string             `json:"model"`
	Messages      []protocol.Message `json:"messages"`
	Tools         []protocol.Tool    `json:"tools,omitempty"`
	Stream        bool               `json:"stream"`
	StreamOptions *chatStreamOptions `json:"stream_options,omitempty"`
	MaxTokens     *int               `json:"max_tokens,omitempty"`
	Temperature   *float64           `json:"temperature,omitempty"`
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// BuildRequest constructs a POST /chat/completions request. When Stream is
// true, stream_options.include_usage is enabled to match the baseline runtime.
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openaichat: nil protocol",
		}
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openaichat: model is required",
		}
	}

	messages := req.Messages
	if messages == nil {
		messages = []protocol.Message{}
	}

	body := chatRequest{
		Model:       req.Model,
		Messages:    messages,
		Tools:       req.Tools,
		Stream:      req.Stream,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	if req.Stream {
		body.StreamOptions = &chatStreamOptions{IncludeUsage: true}
	}

	endpoint, err := protocol.JoinURL(p.baseURL, chatCompletionsPath)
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

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful Chat Completions SSE stream.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// Decode reads a Chat Completions SSE stream and emits normalized events.
func (*Protocol) Decode(ctx context.Context, r io.Reader, emit protocol.EmitFunc) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openaichat: nil stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "openaichat: nil event sink",
		}
	}

	state := streamState{tools: make(map[int]toolState)}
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
			return fmt.Errorf("openaichat: read SSE stream: %w", err)
		}
		if sseEvent.Done {
			return nil
		}
		if strings.TrimSpace(sseEvent.Data) == "" {
			continue
		}

		stop, err := state.decodeChunk(ctx, []byte(sseEvent.Data), emit)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

type streamState struct {
	tools map[int]toolState
}

type toolState struct {
	id   string
	name string
	typ  string
}

type chatChunk struct {
	ID      string          `json:"id"`
	Error   json.RawMessage `json:"error"`
	Choices []chatChoice    `json:"choices"`
	Usage   *chatUsage      `json:"usage"`
}

type chatChoice struct {
	Index        int             `json:"index"`
	Delta        chatDelta       `json:"delta"`
	FinishReason json.RawMessage `json:"finish_reason"`
}

type chatDelta struct {
	Content          json.RawMessage `json:"content"`
	ReasoningContent json.RawMessage `json:"reasoning_content"`
	ReasoningText    json.RawMessage `json:"reasoning_text"`
	Reasoning        json.RawMessage `json:"reasoning"`
	ToolCalls        []chatToolCall  `json:"tool_calls"`
}

type chatToolCall struct {
	Index    *int          `json:"index"`
	ID       string        `json:"id"`
	Type     string        `json:"type"`
	Function *chatFunction `json:"function"`
}

type chatFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatUsage struct {
	PromptTokens            int64                      `json:"prompt_tokens"`
	CompletionTokens        int64                      `json:"completion_tokens"`
	TotalTokens             int64                      `json:"total_tokens"`
	PromptCacheHitTokens    *int64                     `json:"prompt_cache_hit_tokens"`
	PromptTokensDetails     *chatPromptTokensDetails   `json:"prompt_tokens_details"`
	CompletionTokensDetails *chatCompletionTokenDetail `json:"completion_tokens_details"`
}

type chatPromptTokensDetails struct {
	CachedTokens *int64 `json:"cached_tokens"`
}

type chatCompletionTokenDetail struct {
	ReasoningTokens *int64 `json:"reasoning_tokens"`
}

func (s *streamState) decodeChunk(
	ctx context.Context,
	data []byte,
	emit protocol.EmitFunc,
) (bool, error) {
	var chunk chatChunk
	if err := json.Unmarshal(data, &chunk); err != nil {
		return false, fmt.Errorf("openaichat: decode stream chunk: %w", err)
	}

	if hasJSONValue(chunk.Error) {
		streamErr := decodeStreamError(chunk.Error)
		if err := emitEvent(ctx, emit, *streamErr); err != nil {
			return false, err
		}
		return true, nil
	}

	if len(chunk.Choices) > 0 {
		choice := chunk.Choices[0]

		if reasoning := firstNonEmptyString(
			choice.Delta.ReasoningContent,
			choice.Delta.ReasoningText,
			choice.Delta.Reasoning,
		); reasoning != "" {
			if err := emitEvent(ctx, emit, protocol.ReasoningDelta{Text: reasoning}); err != nil {
				return false, err
			}
		}

		if content, ok := optionalString(choice.Delta.Content); ok && content != "" {
			if err := emitEvent(ctx, emit, protocol.TextDelta{Text: content}); err != nil {
				return false, err
			}
		}

		if err := s.decodeToolCalls(ctx, choice.Delta.ToolCalls, emit); err != nil {
			return false, err
		}

		if finishReason, ok := optionalString(choice.FinishReason); ok && finishReason != "" {
			if err := emitEvent(ctx, emit, protocol.Done{FinishReason: finishReason}); err != nil {
				return false, err
			}
		}
	}

	if chunk.Usage != nil {
		if err := emitEvent(ctx, emit, convertUsage(chunk.Usage)); err != nil {
			return false, err
		}
	}

	return false, nil
}

func (s *streamState) decodeToolCalls(
	ctx context.Context,
	calls []chatToolCall,
	emit protocol.EmitFunc,
) error {
	for position, call := range calls {
		index := position
		if call.Index != nil && *call.Index >= 0 {
			index = *call.Index
		}

		current := s.tools[index]
		if call.ID != "" && call.ID != current.id {
			current = toolState{id: call.ID}
		}
		if call.ID != "" {
			current.id = call.ID
		}
		if call.Type != "" {
			current.typ = call.Type
		}

		var (
			name      string
			arguments string
		)
		if call.Function != nil {
			name = call.Function.Name
			arguments = call.Function.Arguments
			if name != "" {
				current.name = name
			}
		}
		if current.typ == "" {
			current.typ = "function"
		}
		s.tools[index] = current

		hasPayload := call.ID != "" || call.Type != "" || name != "" || arguments != ""
		if !hasPayload {
			continue
		}

		event := protocol.ToolCallDelta{
			Index:     index,
			ID:        current.id,
			Name:      current.name,
			Arguments: arguments,
			Type:      current.typ,
		}
		if err := emitEvent(ctx, emit, event); err != nil {
			return err
		}
	}
	return nil
}

func convertUsage(usage *chatUsage) protocol.Usage {
	normalized := protocol.Usage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
	}

	switch {
	case usage.PromptCacheHitTokens != nil:
		normalized.CachedTokens = *usage.PromptCacheHitTokens
	case usage.PromptTokensDetails != nil && usage.PromptTokensDetails.CachedTokens != nil:
		normalized.CachedTokens = *usage.PromptTokensDetails.CachedTokens
	}

	if usage.CompletionTokensDetails != nil && usage.CompletionTokensDetails.ReasoningTokens != nil {
		normalized.ReasoningTokens = *usage.CompletionTokensDetails.ReasoningTokens
	}

	return normalized
}

type chatErrorPayload struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

func decodeStreamError(raw json.RawMessage) *protocol.Error {
	trimmed := bytes.TrimSpace(raw)
	var (
		message string
		typ     string
		code    string
		param   string
	)

	if len(trimmed) > 0 {
		switch trimmed[0] {
		case '{':
			var payload chatErrorPayload
			if err := json.Unmarshal(trimmed, &payload); err == nil {
				message = payload.Message
				typ = payload.Type
				code = rawScalarString(payload.Code)
				param = payload.Param
			}
		case '"':
			var text string
			if err := json.Unmarshal(trimmed, &text); err == nil {
				message = text
			}
		}
	}

	normalized := protocol.NewStreamError(code, typ, message)
	normalized.Param = param
	return normalized
}

func optionalString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", false
	}
	return value, true
}

func firstNonEmptyString(values ...json.RawMessage) string {
	for _, raw := range values {
		if value, ok := optionalString(raw); ok && value != "" {
			return value
		}
	}
	return ""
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

func hasJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func emitEvent(ctx context.Context, emit protocol.EmitFunc, event protocol.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(event)
}
