package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Role is a chat message role.
type Role string

const (
	RoleSystem    Role = "system"
	RoleDeveloper Role = "developer"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is the minimal normalized chat-history message used by request
// builders. Content is text; multimodal parts are intentionally outside this
// first layer.
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolCall is a completed tool call in assistant history.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type,omitempty"`
	Function FunctionCall `json:"function"`
}

// FunctionCall is a tool-call name and its JSON argument string.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool declares a function tool available to the model.
type Tool struct {
	Type     string             `json:"type"`
	Function FunctionDefinition `json:"function"`
}

// FunctionDefinition describes a function tool.
type FunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

// Request is the minimal normalized model invocation request. Individual
// protocol builders may map fields to provider-specific names (for example,
// MaxTokens becomes max_output_tokens for the Responses API).
type Request struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Tools       []Tool    `json:"tools,omitempty"`
	Stream      bool      `json:"stream"`
	MaxTokens   *int      `json:"max_tokens,omitempty"`
	Temperature *float64  `json:"temperature,omitempty"`
}

// EmitFunc receives normalized events in stream order. Returning a non-nil
// error stops decoding and is returned to the caller.
type EmitFunc func(Event) error

// Decoder converts a provider response stream into normalized events.
type Decoder interface {
	Decode(ctx context.Context, r io.Reader, emit EmitFunc) error
}

// RequestBuilder constructs a provider-specific HTTP request.
type RequestBuilder interface {
	BuildRequest(ctx context.Context, req Request) (*http.Request, error)
}

// ResponseDecoder maps HTTP status errors and decodes successful response
// bodies.
type ResponseDecoder interface {
	DecodeResponse(ctx context.Context, resp *http.Response, emit EmitFunc) error
}

// ClientConfig configures request construction.
type ClientConfig struct {
	BaseURL string
	APIKey  string
	Headers http.Header
	// APIVersion overrides the protocol engine's default API version. It is
	// empty for the engine's default; Vertex AI uses "v1beta1".
	APIVersion string
	// ModelPathPrefix places a provider-specific resource prefix before a bare
	// model ID when the protocol engine supports it. Vertex AI uses
	// "projects/{project}/locations/{location}/publishers/google".
	ModelPathPrefix string
}

// JoinURL appends path to the base URL while preserving the base path prefix.
func JoinURL(baseURL, path string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", errors.New("protocol: base URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("protocol: parse base URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("protocol: unsupported base URL scheme %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return "", errors.New("protocol: base URL host is required")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/" + strings.TrimLeft(path, "/")
	parsed.RawPath = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

// NewJSONRequest encodes body as JSON and applies the common model protocol
// headers. Custom headers are applied last and may override defaults.
func NewJSONRequest(
	ctx context.Context,
	method string,
	requestURL string,
	body any,
	apiKey string,
	headers http.Header,
) (*http.Request, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("protocol: encode request body: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("protocol: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	for key, values := range headers {
		req.Header.Del(key)
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	return req, nil
}
