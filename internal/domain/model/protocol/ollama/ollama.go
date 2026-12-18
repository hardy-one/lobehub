package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

const (
	// DefaultBaseURL is the default local Ollama endpoint.
	DefaultBaseURL = "http://localhost:11434"

	chatPath = "/api/chat"
	pullPath = "/api/pull"
)

// Protocol builds Ollama chat and pull requests and decodes their streaming
// responses.
type Protocol struct {
	baseURL string
	apiKey  string
	headers http.Header
}

// New constructs an Ollama protocol adapter.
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
	Model    string                      `json:"model"`
	Messages []chatRequestMessage        `json:"messages"`
	Tools    []chatRequestToolDefinition `json:"tools,omitempty"`
	Options  chatOptions                 `json:"options"`
	Stream   bool                        `json:"stream"`
}

type chatRequestMessage struct {
	Role      string                `json:"role"`
	Content   string                `json:"content"`
	ToolName  string                `json:"tool_name,omitempty"`
	ToolCalls []chatRequestToolCall `json:"tool_calls,omitempty"`
}

type chatRequestToolCall struct {
	Function chatRequestToolFunction `json:"function"`
}

type chatRequestToolFunction struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type chatRequestToolDefinition struct {
	Type     string                     `json:"type"`
	Function chatRequestToolDefFunction `json:"function"`
}

type chatRequestToolDefFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatOptions struct {
	Temperature *float64 `json:"temperature,omitempty"`
}

// PullRequest is the body of a POST /api/pull request.
type PullRequest struct {
	Model    string `json:"model"`
	Insecure bool   `json:"insecure,omitempty"`
	Stream   bool   `json:"stream"`
}

// BuildRequest constructs a POST /api/chat request. Temperature follows the
// baseline provider mapping (LobeHub's 0-2 range is halved for Ollama's 0-1
// range).
func (p *Protocol) BuildRequest(ctx context.Context, req protocol.Request) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil protocol",
		}
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: model is required",
		}
	}

	messages, err := convertMessages(req.Messages)
	if err != nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryInvalidRequest,
			Message:  "ollama: " + err.Error(),
		}
	}

	body := chatRequest{
		Model:    req.Model,
		Messages: messages,
		Tools:    convertTools(req.Tools),
		Stream:   req.Stream,
	}
	if req.Temperature != nil {
		half := *req.Temperature / 2
		body.Options.Temperature = &half
	}

	endpoint, err := protocol.JoinURL(p.baseURL, chatPath)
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

// BuildPullRequest constructs a POST /api/pull request.
func (p *Protocol) BuildPullRequest(ctx context.Context, req PullRequest) (*http.Request, error) {
	if p == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil protocol",
		}
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: pull model is required",
		}
	}

	endpoint, err := protocol.JoinURL(p.baseURL, pullPath)
	if err != nil {
		return nil, err
	}

	return protocol.NewJSONRequest(
		ctx,
		http.MethodPost,
		endpoint,
		req,
		p.apiKey,
		p.headers,
	)
}

func convertMessages(messages []protocol.Message) ([]chatRequestMessage, error) {
	converted := make([]chatRequestMessage, 0, len(messages))
	for _, message := range messages {
		item := chatRequestMessage{
			Role:    string(message.Role),
			Content: message.Content,
		}
		if message.Role == protocol.RoleTool && message.Name != "" {
			item.ToolName = message.Name
		}
		for _, call := range message.ToolCalls {
			arguments, err := encodeJSONArguments(call.Function.Arguments)
			if err != nil {
				return nil, fmt.Errorf("tool call %q: %w", call.ID, err)
			}
			item.ToolCalls = append(item.ToolCalls, chatRequestToolCall{
				Function: chatRequestToolFunction{
					Name:      call.Function.Name,
					Arguments: arguments,
				},
			})
		}
		converted = append(converted, item)
	}
	return converted, nil
}

func convertTools(tools []protocol.Tool) []chatRequestToolDefinition {
	converted := make([]chatRequestToolDefinition, 0, len(tools))
	for _, tool := range tools {
		toolType := tool.Type
		if toolType == "" {
			toolType = "function"
		}
		parameters := json.RawMessage(bytes.TrimSpace(tool.Function.Parameters))
		if len(parameters) == 0 {
			parameters = nil
		}
		converted = append(converted, chatRequestToolDefinition{
			Type: toolType,
			Function: chatRequestToolDefFunction{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				Parameters:  parameters,
			},
		})
	}
	return converted
}

func encodeJSONArguments(arguments string) (json.RawMessage, error) {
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

// DecodeResponse maps non-2xx responses to protocol.Error and decodes a
// successful /api/chat NDJSON stream.
func (p *Protocol) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return protocol.DecodeResponse(ctx, resp, p, emit)
}

// DecodePullResponse maps non-2xx responses to protocol.Error and decodes a
// successful /api/pull progress stream.
func (p *Protocol) DecodePullResponse(
	ctx context.Context,
	resp *http.Response,
	emit PullEmitFunc,
) error {
	if resp == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "nil HTTP response",
		}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return protocol.DecodeHTTPError(resp)
	}
	if resp.Body == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: HTTP response has no body",
		}
	}
	return (PullDecoder{}).Decode(ctx, resp.Body, emit)
}

func hasJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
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

func emitEvent(ctx context.Context, emit protocol.EmitFunc, event protocol.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(event)
}
