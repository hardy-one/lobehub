package tracing

import (
	"context"
	"time"
)

const (
	// PayloadVersion is the TracingPayload version written to the blob store.
	PayloadVersion = "1.0"
	// InputHintMaxLength is the maximum length of input_hint in characters.
	InputHintMaxLength = 200
	// DefaultListLimit mirrors LlmGenerationTracingModel.listRecent(limit = 50).
	DefaultListLimit = 50
	// DefaultTracingDir is the directory appended under the store base path.
	DefaultTracingDir = ".llm-generation-tracing"
)

// FeedbackSignal is the polarity of caller feedback on a generation.
type FeedbackSignal string

const (
	// FeedbackSignalPositive marks positive feedback.
	FeedbackSignalPositive FeedbackSignal = "positive"
	// FeedbackSignalNegative marks negative feedback.
	FeedbackSignalNegative FeedbackSignal = "negative"
	// FeedbackSignalNeutral marks neutral feedback.
	FeedbackSignalNeutral FeedbackSignal = "neutral"
)

// IsValid reports whether s is one of the three baseline signal values.
func (s FeedbackSignal) IsValid() bool {
	switch s {
	case FeedbackSignalPositive, FeedbackSignalNegative, FeedbackSignalNeutral:
		return true
	default:
		return false
	}
}

// ErrorPayload is the error object embedded in a TracingPayload. Fields are
// optional because the baseline service omits null/undefined errorCode and
// errorDetail while always emitting the enclosing error object on failure.
type ErrorPayload struct {
	Code    *string `json:"code,omitempty"`
	Message *string `json:"message,omitempty"`
	Stack   *string `json:"stack,omitempty"`
}

// ModelMetadata is the model_metadata object embedded in a TracingPayload.
// The baseline service always emits the object, even when both fields are
// unset (empty object).
type ModelMetadata struct {
	FinishReason *string `json:"finish_reason,omitempty"`
	Model        *string `json:"model,omitempty"`
	Provider     *string `json:"provider,omitempty"`
}

// TracingPayload is the full detail blob written to a TracingStore. JSON tags
// and optional-field semantics mirror packages/llm-generation-tracing/src/types.ts.
type TracingPayload struct {
	CreatedAt        int64          `json:"created_at"`
	Error            *ErrorPayload  `json:"error,omitempty"`
	Input            any            `json:"input,omitempty"`
	ModelMetadata    *ModelMetadata `json:"model_metadata,omitempty"`
	Output           any            `json:"output,omitempty"`
	PromptHash       string         `json:"prompt_hash"`
	PromptVersion    string         `json:"prompt_version"`
	RawOutput        *string        `json:"raw_output,omitempty"`
	Scenario         string         `json:"scenario"`
	Schema           any            `json:"schema,omitempty"`
	SystemPrompt     *string        `json:"system_prompt,omitempty"`
	TracingID        string         `json:"tracing_id"`
	ValidationFailed *bool          `json:"validation_failed,omitempty"`
	Version          string         `json:"version"`
}

// TracingSummary is the flat index row used for listing stored payloads.
type TracingSummary struct {
	CreatedAt        int64   `json:"created_at"`
	LatencyMs        *int32  `json:"latency_ms,omitempty"`
	Model            *string `json:"model,omitempty"`
	PromptVersion    string  `json:"prompt_version"`
	Scenario         string  `json:"scenario"`
	Success          bool    `json:"success"`
	TracingID        string  `json:"tracing_id"`
	ValidationFailed *bool   `json:"validation_failed,omitempty"`
}

// GenerationCallPayload is the detail bag attached to a recording call.
type GenerationCallPayload struct {
	Input        any
	Output       any
	RawOutput    *string
	Schema       any
	SystemPrompt *string
}

// RecordParams is the input of TracingService.Record. Pointer fields preserve
// the baseline distinction between "omitted" (nil) and an explicitly supplied
// empty value.
type RecordParams struct {
	AgentID          *string
	CostUSD          *string
	ErrorCode        *string
	ErrorDetail      *string
	InputHint        *string
	InputTokens      *int32
	LatencyMs        *int32
	Metadata         map[string]any
	Model            *string
	OutputTokens     *int32
	ParentTracingID  *string
	Payload          *GenerationCallPayload
	PromptHash       string
	PromptVersion    string
	Provider         *string
	Scenario         string
	SchemaName       *string
	SpanID           *string
	Success          bool
	TopicID          *string
	TraceID          *string
	TracingID        *string
	Trigger          *string
	UserID           string
	ValidationFailed *bool
	WorkspaceID      *string
}

// RecordResult reports the allocated tracing id and what persisted. Recorded
// is false when the DB insert failed (baseline swallowed the error), and
// StoreError is set when the blob store failed while the DB row was kept.
type RecordResult struct {
	TracingID  string
	Recorded   bool
	StoreKey   *string
	StoreError *string
}

// FeedbackParams describes the feedback patch applied by RecordFeedback.
// A nil Data map means the caller omitted feedback_data (the stored jsonb is
// left untouched, matching Drizzle ignoring undefined in update sets); a nil
// Score clears the score to SQL NULL.
type FeedbackParams struct {
	Data   map[string]any
	Score  *string
	Signal FeedbackSignal
	Source string
}

// Record is the full llm_generation_tracing row exposed by the repository.
type Record struct {
	ID                string         `json:"id"`
	Scenario          string         `json:"scenario"`
	PromptVersion     string         `json:"prompt_version"`
	PromptHash        string         `json:"prompt_hash"`
	SchemaName        *string        `json:"schema_name,omitempty"`
	UserID            string         `json:"user_id"`
	AgentID           *string        `json:"agent_id,omitempty"`
	TopicID           *string        `json:"topic_id,omitempty"`
	Trigger           *string        `json:"trigger,omitempty"`
	ParentTracingID   *string        `json:"parent_tracing_id,omitempty"`
	Provider          *string        `json:"provider,omitempty"`
	Model             *string        `json:"model,omitempty"`
	Success           bool           `json:"success"`
	ErrorCode         *string        `json:"error_code,omitempty"`
	ErrorDetail       *string        `json:"error_detail,omitempty"`
	ValidationFailed  bool           `json:"validation_failed"`
	InputHash         *string        `json:"input_hash,omitempty"`
	InputHint         *string        `json:"input_hint,omitempty"`
	LatencyMs         *int32         `json:"latency_ms,omitempty"`
	InputTokens       *int32         `json:"input_tokens,omitempty"`
	OutputTokens      *int32         `json:"output_tokens,omitempty"`
	CostUSD           *string        `json:"cost_usd,omitempty"`
	StorageKey        *string        `json:"storage_key,omitempty"`
	FeedbackSignal    *string        `json:"feedback_signal,omitempty"`
	FeedbackScore     *string        `json:"feedback_score,omitempty"`
	FeedbackSource    *string        `json:"feedback_source,omitempty"`
	FeedbackData      map[string]any `json:"feedback_data,omitempty"`
	FeedbackUpdatedAt *time.Time     `json:"feedback_updated_at,omitempty"`
	TraceID           *string        `json:"trace_id,omitempty"`
	SpanID            *string        `json:"span_id,omitempty"`
	Metadata          map[string]any `json:"metadata,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	WorkspaceID       *string        `json:"workspace_id,omitempty"`
}

// InsertedTracing is the identity assigned to a newly inserted row.
type InsertedTracing struct {
	ID        string
	CreatedAt time.Time
}

// Scope is the ownership scope applied to reads and writes. An empty or
// whitespace-only WorkspaceID means personal scope, matching
// normalizeWorkspaceId in the baseline.
type Scope struct {
	UserID      string
	WorkspaceID string
}

// StorageUpdate patches the storage reference and metadata of a tracing row.
type StorageUpdate struct {
	StorageKey *string
	Metadata   map[string]any
}

// FeedbackUpdate is the persistence shape of a feedback patch.
type FeedbackUpdate struct {
	Data      map[string]any
	Score     *string
	Signal    FeedbackSignal
	Source    string
	UpdatedAt time.Time
}

// Repository is the persistence port implemented by internal/domain/model/store.
type Repository interface {
	InsertTracing(ctx context.Context, record Record) (InsertedTracing, error)
	UpdateTracingStorage(ctx context.Context, id string, params StorageUpdate) (int64, error)
	UpdateTracingFeedback(ctx context.Context, scope Scope, id string, params FeedbackUpdate) (bool, error)
	FindTracingByID(ctx context.Context, scope Scope, id string) (*Record, error)
	ListRecentTracing(ctx context.Context, scope Scope, limit int) ([]Record, error)
}

// TracingStore is the payload blob store port. A nil key means the payload was
// stored in a non-addressable local location, so storage_key stays empty.
type TracingStore interface {
	Save(ctx context.Context, payload TracingPayload) (*string, error)
}
