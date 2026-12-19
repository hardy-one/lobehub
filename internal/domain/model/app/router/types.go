// Package router implements RouterRuntime routing, fallback, retry, and
// attempt attribution on top of the Layer 2B provider assembly and middleware
// chain exposed by internal/domain/model/app.
package router

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/auth"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// Method identifies a routable runtime operation. This layer implements chat;
// the remaining baseline methods are intentionally out of scope.
type Method string

const (
	// MethodChat is the normalized streaming chat operation.
	MethodChat Method = "chat"
)

// APIType mirrors the baseline router apiType classification (for example
// "openai" or "anthropic"). It selects a runtime family for capability
// filtering and is also recorded on attempts.
type APIType string

// RawAudioAPITypes mirrors the baseline RAW_AUDIO_API_TYPES set used to filter
// channels when a request carries raw audio input.
var RawAudioAPITypes = []APIType{"google", "openai", "vertexai", "xiaomimimo"}

// PinnedRoute restricts routing and cross-option fallback to one router and/or
// channel, mirroring the baseline video-polling pin contract.
type PinnedRoute struct {
	RouterID  string
	ChannelID string
}

// ModelParams holds default request parameters applied when the caller's
// normalized request leaves them unset.
type ModelParams struct {
	Temperature *float64
	MaxTokens   *int
	Stream      *bool
}

// Router is one routing group with an ordered list of channels (options).
type Router struct {
	ID      string
	Name    string
	Enabled *bool

	// APIType is the default runtime classification for channels in this
	// router (baseline RouterInstance.apiType). It defaults to Provider.
	APIType APIType
	// Provider is the default provider manifest ID assembled by app.Assembler.
	// An option may override it.
	Provider string
	// Protocol explicitly selects a protocol engine. Empty lets app.Assembler
	// resolve it from model overrides, APIMode, and the manifest.
	Protocol providers.Protocol
	// APIMode selects openai_chat or openai_responses when Protocol is empty.
	APIMode string
	// Protocols declares the protocol capabilities of this router. It is used
	// by ChatRequest.AllowedProtocols filtering.
	Protocols []providers.Protocol
	// SupportedAPITypes optionally narrows the API types this router can
	// serve. It is informational unless a capability filter is requested.
	SupportedAPITypes []APIType
	// Capabilities optionally enables capability filtering. Nil means no
	// capability restriction is applied.
	Capabilities *providers.Capabilities

	// BaseURLPattern matches the configured runtime BaseURL (highest routing
	// priority after a pinned route).
	BaseURLPattern *regexp.Regexp
	// Models is the static model list used for model matching.
	Models []string
	// ModelsFunc dynamically resolves the model list per request. When set it
	// replaces Models for model matching.
	ModelsFunc func(ctx context.Context, req ModelResolveContext) ([]string, error)

	// Provider defaults shared by channels in this router.
	APIKey         string
	BaseURL        string
	DefaultHeaders map[string]string
	ModelParams    ModelParams
	ProviderParams map[string]any

	// Options are the ordered channels tried during fallback.
	Options []Option
}

// Option is one channel within a router (baseline RouterOptionItem).
type Option struct {
	// ID is the baseline channelId. It is used by pinned routes, callbacks, and
	// attempt records. It may be empty for anonymous channels.
	ID      string
	Remark  string
	Enabled *bool

	// APIType overrides the router APIType (baseline option.apiType).
	APIType APIType
	// Provider overrides the router provider manifest ID.
	Provider string
	// Protocol overrides the router protocol engine.
	Protocol providers.Protocol
	// APIMode overrides the router API mode.
	APIMode string

	// Provider configuration overrides.
	APIKey         string
	BaseURL        string
	DefaultHeaders map[string]string
	ModelParams    ModelParams
	ProviderParams map[string]any

	// UnsupportedMethods lists methods this channel cannot serve. Matching
	// methods skip the channel before sorting and fallback.
	UnsupportedMethods []Method
	// Weight is the baseline channel weight (relative share of new user
	// bindings; zero keeps the channel as fallback only). It is reported to
	// OnRouteSuccess and does not reorder channels by itself.
	Weight *float64
}

// PricingContext mirrors the baseline ModelPricingContext passed to dynamic
// router resolution.
type PricingContext struct {
	Plan  string
	Scope string
}

// ResolveRoutersRequest is the context passed to a dynamic router resolver.
type ResolveRoutersRequest struct {
	Model          string
	Metadata       map[string]any
	PricingContext *PricingContext
	BaseURL        string
	UserID         string
	WorkspaceID    string
	ToolsCount     int
}

// ModelResolveContext is the context passed to a router's dynamic ModelsFunc.
type ModelResolveContext struct {
	Model          string
	Metadata       map[string]any
	PricingContext *PricingContext
	BaseURL        string
	ToolsCount     int
}

// ChatRequest is one routed chat invocation.
type ChatRequest struct {
	// Request is the normalized protocol request. Request.Model is used when
	// Model is empty.
	Request protocol.Request
	// Model optionally supplies the model when Request.Model is empty.
	Model string

	// Stream selects streaming mode. Nil defaults to true, matching the
	// baseline `payload.stream !== false` default. This field overrides
	// Request.Stream.
	Stream *bool

	Metadata       map[string]any
	UserID         string
	WorkspaceID    string
	PricingContext *PricingContext

	// PinnedRoute skips routing, sorting, filters, and cross-option fallback.
	PinnedRoute *PinnedRoute
	// AllowedAPITypes restricts channels to these apiTypes. When RawAudioInput
	// is true, the baseline raw-audio allowlist replaces this list.
	AllowedAPITypes []APIType
	// AllowedProtocols restricts channels whose declared protocols intersect
	// this set. Channels with no declared protocol are kept and validated by
	// app.Assembler.
	AllowedProtocols []providers.Protocol
	// RawAudioInput marks a request carrying raw audio input.
	RawAudioInput bool
	// HoldReasoning treats reasoning-only output as provisional (baseline
	// isImageOutputModel). Nil defers to Options.IsImageOutputModel.
	HoldReasoning *bool
	// Headers are per-request headers applied after router/channel defaults.
	Headers map[string]string
}

// AttemptOutcome is the terminal state of one routed attempt.
type AttemptOutcome string

const (
	OutcomeCompleted   AttemptOutcome = "completed"
	OutcomeEmpty       AttemptOutcome = "empty"
	OutcomeInterrupted AttemptOutcome = "interrupted"
	OutcomeCancelled   AttemptOutcome = "cancelled"
	OutcomeFailed      AttemptOutcome = "failed"
)

// AttemptRecord is the complete observable result of one route attempt. It
// carries the fields of the baseline RouteAttemptResult/RouteAttemptFinished
// pair plus the manifest provider and protocol selected by 631 assembly.
type AttemptRecord struct {
	RequestID   string
	AttemptID   string
	RuntimeID   string
	RouterID    string
	ChannelID   string
	OptionIndex int
	APIType     APIType
	Provider    string
	Protocol    providers.Protocol
	Model       string
	Remark      string
	UserID      string
	Streaming   bool
	Weight      *float64

	Outcome AttemptOutcome
	Success bool
	// Committed reports whether at least one normalized event was emitted to
	// the caller. Once true, same-option retry and fallback are forbidden.
	Committed   bool
	Error       error
	ErrorKind   string
	ErrorType   providers.ErrorType
	StatusCode  int
	Category    protocol.ErrorCategory
	Duration    time.Duration
	StartedAt   time.Time
	CompletedAt time.Time

	FinishReason string
	Usage        *model.TokenUsage
	Metadata     map[string]any

	// ProviderParams carries the effective non-secret provider parameters from
	// router and channel defaults for downstream observability.
	ProviderParams map[string]any

	NonRetryable       bool
	NonRetryableReason string
	Discarded          bool
	DiscardedReason    string
}

// Result is returned by Chat on both success and failure; Attempts always
// contains every attempt that was started.
type Result struct {
	RequestID    string
	RouterID     string
	Attempts     []AttemptRecord
	Serving      *AttemptRecord
	TotalUsage   model.TokenUsage
	ServingUsage *model.TokenUsage
	Duration     time.Duration
}

// RouteSelection is the read-only outcome of routing before attempts run. It
// exposes the selected router and its eligible, ordered channels.
type RouteSelection struct {
	Router         Router
	Options        []Option
	Pinned         bool
	FirstChannelID string
	Weighted       bool
}

// RetryContext is passed to ShouldRetryChatAttempt. It mirrors the baseline
// `{elapsedMs, retryCount}` context.
type RetryContext struct {
	Elapsed    time.Duration
	RetryCount int
}

// StopFallbackRequest is passed to ShouldStopFallback.
type StopFallbackRequest struct {
	Error       error
	Metadata    map[string]any
	Model       string
	OptionIndex int
}

// SortRouterOptionsRequest is passed to SortRouterOptions.
type SortRouterOptionsRequest struct {
	Metadata   map[string]any
	Method     Method
	Model      string
	Options    []Option
	RouterID   string
	UserID     string
	ToolsCount int
}

// RouteSuccess reports the channel that served a completed request.
type RouteSuccess struct {
	RequestID      string
	AttemptID      string
	RuntimeID      string
	RouterID       string
	ChannelID      string
	OptionIndex    int
	FirstChannelID string
	ChannelWeight  *float64
	Method         Method
	Model          string
	UserID         string
	Weighted       bool
	Attempts       int
	Metadata       map[string]any
}

// Invoker is the 631 middleware-chain entry point used by a router attempt.
// *app.Invoker implements it; tests may inject a fake.
type Invoker interface {
	Invoke(ctx context.Context, input app.InvokeInput, emit protocol.EmitFunc) error
}

// InvokeFunc adapts a function to Invoker.
type InvokeFunc func(ctx context.Context, input app.InvokeInput, emit protocol.EmitFunc) error

// Invoke implements Invoker.
func (f InvokeFunc) Invoke(ctx context.Context, input app.InvokeInput, emit protocol.EmitFunc) error {
	return f(ctx, input, emit)
}

// Options configures a RouterRuntime.
type Options struct {
	// ID is the router runtime identity reported as baseline providerId and
	// AttemptRecord.RuntimeID. It defaults to "model-router".
	ID string

	// Routers is the static router list. ResolveRouters, when set, takes
	// precedence and is called once per Chat request.
	Routers        []Router
	ResolveRouters func(ctx context.Context, req ResolveRoutersRequest) ([]Router, error)

	// Runtime defaults applied below router and channel configuration.
	BaseURL        string
	APIKey         string
	DefaultHeaders map[string]string
	ModelParams    ModelParams
	UserID         string
	WorkspaceID    string

	// Invoker optionally replaces the 631 invoker. When nil, New constructs an
	// app.Invoker from the 631 options below.
	Invoker            Invoker
	Registry           *providers.Registry
	QuotaChecker       model.QuotaChecker
	CredentialResolver model.CredentialResolver
	RateLimiter        model.RateLimiter
	UsageRecorder      model.UsageRecorder
	Tracer             trace.Tracer
	HTTPClient         *http.Client
	SSRFClient         *ssrf.Client
	SSRFConfig         *ssrf.Config
	Logger             *slog.Logger
	StageHook          func(app.Stage)
	UsageRecordTimeout time.Duration
	Now                func() time.Time
	Auth               *auth.Manager
	NewID              func() string

	// Routing and fallback policies. Their error behavior mirrors the baseline
	// callbacks: errors are logged and treated as false (or "continue
	// fallback" for ShouldStopFallback) so observability/policy failures never
	// break availability unexpectedly.
	IsImageOutputModel        func(ctx context.Context, model string) (bool, error)
	ShouldFallbackChatAttempt func(ctx context.Context, result AttemptRecord) (bool, error)
	ShouldRetryChatAttempt    func(ctx context.Context, result AttemptRecord, retry RetryContext) (bool, error)
	ShouldStopFallback        func(ctx context.Context, req StopFallbackRequest) (bool, error)
	SortRouterOptions         func(ctx context.Context, req SortRouterOptionsRequest) ([]Option, error)
	MaxSameOptionRetries      int

	// Observation callbacks. Callback failures are logged and never change the
	// invocation result.
	OnAttempt          func(ctx context.Context, result AttemptRecord) error
	OnAttemptDiscarded func(ctx context.Context, result AttemptRecord) error
	OnRouteSuccess     func(ctx context.Context, event RouteSuccess) error
}
