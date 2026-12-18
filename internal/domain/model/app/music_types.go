package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// Baseline fal music constants.
// Sources: packages/model-runtime/src/providers/fal/createMusic.ts:18,
// packages/model-runtime/src/utils/musicPolling.ts:10-12.
const (
	// FalQueueBaseURL is the fal queue API base: submit with POST /<endpoint>,
	// then poll /<owner>/<app>/requests/<id>[/status].
	FalQueueBaseURL = "https://queue.fal.run"
	// FalModelsAPIURL is the fal platform catalog API used to load an
	// endpoint's input schema for generic endpoints.
	FalModelsAPIURL = "https://api.fal.ai/v1/models"

	// AceStepInstrumentalLyrics is the lyrics sentinel ACE-Step treats as
	// "no vocals".
	AceStepInstrumentalLyrics = "[Instrumental]"

	// DefaultMusicPollInterval is the delay between two status queries
	// (baseline DEFAULT_MUSIC_POLL_INTERVAL_MS = 5000).
	DefaultMusicPollInterval = 5 * time.Second
	// DefaultMusicPollTimeout is the total wall-clock budget for a task
	// (baseline DEFAULT_MUSIC_POLL_TIMEOUT_MS = 10 * 60 * 1000).
	DefaultMusicPollTimeout = 10 * time.Minute
	// DefaultMusicPollMaxAttempts is the upper bound on status queries
	// (baseline DEFAULT_MUSIC_POLL_MAX_ATTEMPTS = 120).
	DefaultMusicPollMaxAttempts = 120

	// DefaultMusicResponseBytes bounds one fal music response body.
	DefaultMusicResponseBytes int64 = 64 << 20
	// DefaultMusicSchemaBytes bounds one fal catalog schema response.
	DefaultMusicSchemaBytes int64 = 8 << 20
	// DefaultMusicRequestTimeout bounds one fal HTTP request. The platform
	// SSRF client also defaults to a 30s whole-request timeout.
	DefaultMusicRequestTimeout = 30 * time.Second
)

// Normalized error types used by the fal music baseline that are not part of
// the shared providers.ErrorType constant set yet. They mirror
// AgentRuntimeErrorType.ContentModeration and ProviderServiceUnavailable
// (packages/types/src/agentRuntime.ts:288,295-297).
const (
	ErrorTypeContentModeration          providers.ErrorType = "content_moderation"
	ErrorTypeProviderServiceUnavailable providers.ErrorType = "provider_service_unavailable"
)

// MusicGenerationParams mirrors MusicGenerationParams
// (packages/model-runtime/src/types/music.ts:8-39). Each provider maps the
// fields it supports and ignores the rest; JSON decoding ignores unknown
// fields. The fal baseline maps a subset (see BuildFalMusicInput).
type MusicGenerationParams struct {
	// Bitrate is the output sample bitrate.
	Bitrate int `json:"bitrate,omitempty"`
	// Duration is the target song length in seconds.
	Duration float64 `json:"duration,omitempty"`
	// Format is the output container: mp3, pcm, or wav.
	Format string `json:"format,omitempty"`
	// Instrumental generates a track without vocals.
	Instrumental bool `json:"instrumental,omitempty"`
	// Lyrics are the song lyrics, optionally with structure tags such as
	// [Verse] / [Chorus].
	Lyrics string `json:"lyrics,omitempty"`
	// LyricsOptimizer lets the provider write lyrics from prompt when empty.
	LyricsOptimizer bool `json:"lyricsOptimizer,omitempty"`
	// NegativeStyle lists styles to avoid.
	NegativeStyle string `json:"negativeStyle,omitempty"`
	// OutputFormat selects a temporary URL or hex-encoded bytes.
	OutputFormat string `json:"outputFormat,omitempty"`
	// Prompt is a free-form description: mood, scene, genre.
	Prompt string `json:"prompt,omitempty"`
	// ReferenceAudioBase64 is base64-encoded reference audio.
	ReferenceAudioBase64 string `json:"referenceAudioBase64,omitempty"`
	// ReferenceAudioURL is a publicly reachable reference audio URL.
	ReferenceAudioURL string `json:"referenceAudioUrl,omitempty"`
	// SampleRate is the output sample rate.
	SampleRate int `json:"sampleRate,omitempty"`
	// Stream requests an SSE audio stream (not used by the fal music path).
	Stream bool `json:"stream,omitempty"`
	// Style contains style tags such as "lo-fi, female vocals, 90 bpm".
	Style string `json:"style,omitempty"`
	// Title is the song title.
	Title string `json:"title,omitempty"`
	// VocalGender is the preferred vocal gender: f or m.
	VocalGender string `json:"vocalGender,omitempty"`
	// Watermark adds the provider's AIGC watermark.
	Watermark bool `json:"watermark,omitempty"`
}

// MusicPollingOptions controls WaitForMusicCompletion. Zero values select the
// DefaultMusicPoll* constants, matching the baseline defaults.
type MusicPollingOptions struct {
	// MaxAttempts is the upper bound on status queries.
	MaxAttempts int
	// PollInterval is the delay between two status queries.
	PollInterval time.Duration
	// Timeout is the total wall-clock budget for the task.
	Timeout time.Duration
	// Provider labels the typed error. Defaults to "fal".
	Provider string
	// Model labels the typed error with the model id.
	Model string
	// TaskID labels the typed error with the provider task id.
	TaskID string
}

// CreateMusicOptions mirrors CreateMusicOptions
// (packages/model-runtime/src/types/music.ts:56-76).
type CreateMusicOptions struct {
	// CallbackURL is accepted for API parity with the baseline types. The
	// baseline fal FalMusicClient ignores it and does not send fal_webhook.
	CallbackURL string
	// Metadata is request metadata (e.g. trigger) recorded by the router.
	// Accepted for parity; the provider-level runtime does not send it.
	Metadata map[string]any
	// WaitForCompletion polls until the task finishes and returns tracks
	// instead of a pending inferenceId.
	WaitForCompletion bool
	MusicPollingOptions
}

// MusicPollingRoute mirrors MusicPollingRoute
// (packages/model-runtime/src/types/music.ts:99-108). Target: a pending
// result returned by a router carries the channel that accepted the task so
// polling reaches the same channel.
type MusicPollingRoute struct {
	ChannelID    string `json:"channelId,omitempty"`
	ChannelIndex *int   `json:"channelIndex,omitempty"`
	Model        string `json:"model,omitempty"`
	RouterID     string `json:"routerId,omitempty"`
}

// MusicTaskStatus is the status of an asynchronous music task.
type MusicTaskStatus string

const (
	MusicStatusFailed  MusicTaskStatus = "failed"
	MusicStatusPending MusicTaskStatus = "pending"
	MusicStatusSuccess MusicTaskStatus = "success"
)

// PollMusicStatusResult mirrors PollMusicStatusResult
// (packages/model-runtime/src/types/music.ts:113-116).
type PollMusicStatusResult struct {
	Status MusicTaskStatus `json:"status"`
	// Tracks is set when Status is success.
	Tracks []MusicTrack `json:"tracks,omitempty"`
	// Error and ErrorType are set when Status is failed.
	Error     string              `json:"error,omitempty"`
	ErrorType providers.ErrorType `json:"errorType,omitempty"`
	// StatusCode is the HTTP status that produced a failed result, when known.
	// It lets WaitForMusicCompletion classify the thrown typed error.
	StatusCode int `json:"-"`
}

// CreateMusicResult mirrors CreateMusicResult
// (packages/model-runtime/src/types/music.ts:122-123) as a single struct.
type CreateMusicResult struct {
	Status      MusicTaskStatus    `json:"status"`
	InferenceID string             `json:"inferenceId,omitempty"`
	Tracks      []MusicTrack       `json:"tracks,omitempty"`
	Route       *MusicPollingRoute `json:"route,omitempty"`
}

// MusicTrack mirrors MusicTrack (packages/model-runtime/src/types/music.ts:78-93).
type MusicTrack struct {
	// Audio holds raw inline audio bytes when a provider returns them.
	Audio []byte `json:"audio,omitempty"`
	// AudioURL is a playable audio URL hosted by the provider.
	AudioURL string `json:"audioUrl,omitempty"`
	// ContentType is the MIME type of Audio/AudioURL, e.g. audio/mpeg.
	ContentType string `json:"contentType,omitempty"`
	// Duration is the track length in seconds.
	Duration float64 `json:"duration,omitempty"`
	ID       string  `json:"id,omitempty"`
	// ImageURL is the cover art URL.
	ImageURL string `json:"imageUrl,omitempty"`
	// StreamAudioURL is a progressive playback URL.
	StreamAudioURL string `json:"streamAudioUrl,omitempty"`
	Tags           string `json:"tags,omitempty"`
	Title          string `json:"title,omitempty"`
}

// CreateMusicRequest is the input of MusicRuntime.CreateMusic. Provider,
// Model, Credentials, EncryptedKeyVaults, ExtraHeaders, UserID, WorkspaceID,
// and Attempt follow the Layer 2B runtime contract. Model is the fal endpoint
// id (for example "fal-ai/ace-step-1.5" or "minimax/music-3").
type CreateMusicRequest struct {
	Provider string                `json:"provider,omitempty"`
	Model    string                `json:"model"`
	Params   MusicGenerationParams `json:"params"`

	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt

	Options CreateMusicOptions
	// Route optionally pins the pending result's polling route. The baseline
	// router attaches this; the provider runtime only echoes it.
	Route *MusicPollingRoute
}

// QueryMusicStatusRequest is one single status query for an asynchronous fal
// music task.
type QueryMusicStatusRequest struct {
	InferenceID string
	Provider    string
	Model       string

	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt
}

// PollMusicStatusOptions is the option set of PollMusicStatus.
type PollMusicStatusOptions struct {
	Provider           string
	Model              string
	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string
	UserID             string
	WorkspaceID        string
	Attempt            *model.UsageAttempt
}

// CheckCredentialsRequest asks the runtime to verify a provider API key
// against fal's platform API without running or billing a model.
type CheckCredentialsRequest struct {
	Provider           string
	Credentials        model.Credential
	EncryptedKeyVaults *string
	UserID             string
}

// MusicLimits overrides the music runtime guardrails. Zero values select the
// Default* constants above.
type MusicLimits struct {
	// MaxResponseBytes caps one fal queue/catalog response body.
	MaxResponseBytes int64
	// MaxSchemaBytes caps one fal catalog schema response body.
	MaxSchemaBytes int64
	// RequestTimeout bounds one fal HTTP request (submit, status, result).
	RequestTimeout time.Duration
}

func (l MusicLimits) withDefaults() MusicLimits {
	if l.MaxResponseBytes <= 0 {
		l.MaxResponseBytes = DefaultMusicResponseBytes
	}
	if l.MaxSchemaBytes <= 0 {
		l.MaxSchemaBytes = DefaultMusicSchemaBytes
	}
	if l.RequestTimeout <= 0 {
		l.RequestTimeout = DefaultMusicRequestTimeout
	}
	return l
}

// FalJSONSchema is the subset of an OpenAPI 3.0 schema object fal publishes
// for endpoint inputs. Baseline: packages/model-runtime/src/providers/fal/schema.ts:6-19.
type FalJSONSchema struct {
	Ref         string                   `json:"$ref,omitempty"`
	AllOf       []FalJSONSchema          `json:"allOf,omitempty"`
	AnyOf       []FalJSONSchema          `json:"anyOf,omitempty"`
	Default     any                      `json:"default,omitempty"`
	Description string                   `json:"description,omitempty"`
	Enum        []any                    `json:"enum,omitempty"`
	Items       *FalJSONSchema           `json:"items,omitempty"`
	Maximum     *float64                 `json:"maximum,omitempty"`
	MaxItems    *int                     `json:"maxItems,omitempty"`
	Minimum     *float64                 `json:"minimum,omitempty"`
	OneOf       []FalJSONSchema          `json:"oneOf,omitempty"`
	Properties  map[string]FalJSONSchema `json:"properties,omitempty"`
	Required    []string                 `json:"required,omitempty"`
	Type        string                   `json:"type,omitempty"`
}

// FalInputSchemaLoader loads the input schema of one fal endpoint for generic
// endpoints (baseline FalMusicClient loadInputSchema callback). Returning a
// nil schema means "send the input as built".
type FalInputSchemaLoader func(ctx context.Context, endpoint string) (*FalJSONSchema, error)

// MusicOptions wires the injectable dependencies of MusicRuntime.
type MusicOptions struct {
	Registry           *providers.Registry
	CredentialResolver model.CredentialResolver
	Tracer             trace.Tracer
	HTTPClient         *http.Client
	SSRFClient         *ssrf.Client
	SSRFConfig         *ssrf.Config
	Logger             *slog.Logger
	Limits             MusicLimits
	// QueueBaseURL overrides FalQueueBaseURL (tests / dedicated gateways).
	QueueBaseURL string
	// ModelsAPIURL overrides FalModelsAPIURL for schema loading.
	ModelsAPIURL string
	// LoadInputSchema overrides the default fal catalog schema loader.
	LoadInputSchema FalInputSchemaLoader
}
