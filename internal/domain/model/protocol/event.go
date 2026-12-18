package protocol

import (
	"encoding/json"
	"fmt"
)

// EventType identifies a normalized stream event.
type EventType string

const (
	// EventTypeTextDelta carries an incremental assistant text fragment.
	EventTypeTextDelta EventType = "text_delta"
	// EventTypeReasoningDelta carries an incremental reasoning fragment.
	EventTypeReasoningDelta EventType = "reasoning_delta"
	// EventTypeToolCallDelta carries an incremental tool-call fragment.
	EventTypeToolCallDelta EventType = "tool_call_delta"
	// EventTypeUsage carries final or interim token accounting.
	EventTypeUsage EventType = "usage"
	// EventTypeDone marks the end of a model turn and carries its finish reason.
	EventTypeDone EventType = "done"
	// EventTypeError reports a provider or protocol error.
	EventTypeError EventType = "error"
)

// Event is the sealed set of normalized stream events emitted by protocol
// decoders.
type Event interface {
	EventType() EventType
	protocolEvent()
}

// TextDelta is an incremental fragment of the assistant's visible response.
type TextDelta struct {
	Text string `json:"text"`
}

// EventType returns EventTypeTextDelta.
func (TextDelta) EventType() EventType { return EventTypeTextDelta }

func (TextDelta) protocolEvent() {}

// ReasoningDelta is an incremental fragment of the model's reasoning stream.
type ReasoningDelta struct {
	Text string `json:"text"`
}

// EventType returns EventTypeReasoningDelta.
func (ReasoningDelta) EventType() EventType { return EventTypeReasoningDelta }

func (ReasoningDelta) protocolEvent() {}

// ToolCallDelta is an incremental fragment of a tool call. Index identifies the
// call within a parallel tool-call batch. ID, Name, and Type are retained on
// subsequent argument deltas once the adapter has observed them, so consumers
// can correlate every fragment without keeping their own index-to-call map.
type ToolCallDelta struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Type      string `json:"type,omitempty"`
}

// EventType returns EventTypeToolCallDelta.
func (ToolCallDelta) EventType() EventType { return EventTypeToolCallDelta }

func (ToolCallDelta) protocolEvent() {}

// Usage is normalized token accounting. PromptTokens is the total input token
// count, including cached tokens and cache-write tokens.
// CompletionTokens is the total output token count, including reasoning tokens
// when the provider reports them separately. CachedTokens,
// CacheWriteTokens, and ReasoningTokens are detail counters within those
// totals.
type Usage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
	// CacheWriteTokens counts prompt tokens written to a provider prompt cache.
	// Anthropic reports this as cache_creation_input_tokens; Bedrock reports it
	// as cacheWriteInputTokens.
	CacheWriteTokens int64 `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  int64 `json:"reasoning_tokens,omitempty"`
}

// EventType returns EventTypeUsage.
func (Usage) EventType() EventType { return EventTypeUsage }

func (Usage) protocolEvent() {}

// Done marks the terminal state of a model turn.
type Done struct {
	FinishReason string `json:"finish_reason"`
}

// EventType returns EventTypeDone.
func (Done) EventType() EventType { return EventTypeDone }

func (Done) protocolEvent() {}

// ErrorCategory is a provider-independent error classification.
type ErrorCategory string

const (
	ErrorCategoryInvalidRequest  ErrorCategory = "invalid_request"
	ErrorCategoryAuthentication  ErrorCategory = "authentication"
	ErrorCategoryPermission      ErrorCategory = "permission"
	ErrorCategoryNotFound        ErrorCategory = "not_found"
	ErrorCategoryRequestTooLarge ErrorCategory = "request_too_large"
	ErrorCategoryRateLimit       ErrorCategory = "rate_limit"
	ErrorCategoryQuota           ErrorCategory = "quota"
	ErrorCategoryContextLength   ErrorCategory = "context_length"
	ErrorCategoryContentFilter   ErrorCategory = "content_filter"
	ErrorCategoryServer          ErrorCategory = "server"
	ErrorCategoryStream          ErrorCategory = "stream"
	ErrorCategoryProtocol        ErrorCategory = "protocol"
	ErrorCategoryUnknown         ErrorCategory = "unknown"
)

// Error is a normalized provider or protocol error. It implements both Event
// and error.
type Error struct {
	Category   ErrorCategory   `json:"category,omitempty"`
	StatusCode int             `json:"status_code,omitempty"`
	Code       string          `json:"code,omitempty"`
	Type       string          `json:"type,omitempty"`
	Message    string          `json:"message"`
	Param      string          `json:"param,omitempty"`
	RequestID  string          `json:"request_id,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
}

// EventType returns EventTypeError.
func (Error) EventType() EventType { return EventTypeError }

func (Error) protocolEvent() {}

// Error implements error.
func (e Error) Error() string {
	switch {
	case e.Code != "" && e.Message != "":
		return e.Code + ": " + e.Message
	case e.Message != "":
		return e.Message
	case e.Code != "":
		return e.Code
	case e.StatusCode != 0:
		return fmt.Sprintf("HTTP %d", e.StatusCode)
	default:
		return "protocol error"
	}
}
