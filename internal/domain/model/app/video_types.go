package app

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	// DefaultVideoResponseBytes bounds one upstream video response body,
	// matching the 64 MiB response cap used by the image and speech runtimes.
	DefaultVideoResponseBytes int64 = 64 << 20

	// VideoGenerationCompletionModePolling is the completion mode implemented
	// by the OpenAI-compatible common path.
	VideoGenerationCompletionModePolling VideoGenerationCompletionMode = "polling"
	// VideoGenerationCompletionModeWebhook is reserved for provider-specific
	// webhook overrides and is not implemented by the common path.
	VideoGenerationCompletionModeWebhook VideoGenerationCompletionMode = "webhook"
)

// VideoGenerationCompletionMode mirrors the baseline completion mode union
// (packages/types/src/asyncTask.ts:227).
type VideoGenerationCompletionMode string

// VideoGenerationCapabilities mirrors VideoGenerationCapabilities
// (packages/model-runtime/src/types/video.ts:46-48).
type VideoGenerationCapabilities struct {
	CompletionModes []VideoGenerationCompletionMode `json:"completionModes"`
}

// RuntimeVideoGenParams mirrors RuntimeVideoGenParams
// (packages/model-bank/src/standard-parameters/video.ts:42-219).
//
// The OpenAI-compatible common path sends only Prompt, ImageURL, Size, and
// Duration. The remaining fields are carried for baseline type parity and are
// deliberately ignored because the frozen createVideo.ts common path
// destructures only those four fields; no unknown parameter is passed through.
type RuntimeVideoGenParams struct {
	Prompt string `json:"prompt"`

	ImageURL    *string  `json:"imageUrl,omitempty"`
	ImageURLs   []string `json:"imageUrls,omitempty"`
	EndImageURL *string  `json:"endImageUrl,omitempty"`

	AspectRatio *string  `json:"aspectRatio,omitempty"`
	Resolution  *string  `json:"resolution,omitempty"`
	Size        *string  `json:"size,omitempty"`
	Duration    *float64 `json:"duration,omitempty"`

	CameraFixed   *bool   `json:"cameraFixed,omitempty"`
	GenerateAudio *bool   `json:"generateAudio,omitempty"`
	PromptExtend  any     `json:"promptExtend,omitempty"`
	Watermark     *bool   `json:"watermark,omitempty"`
	WebSearch     *bool   `json:"webSearch,omitempty"`
	Seed          *int64  `json:"seed,omitempty"`
	Task          *string `json:"task,omitempty"`
}

// CreateVideoRequest is one OpenAI-compatible POST /videos request.
//
// Provider, Model, Credentials, EncryptedKeyVaults, ExtraHeaders, UserID,
// WorkspaceID, and Attempt reuse the Layer 2B chat assembly contract.
type CreateVideoRequest struct {
	Provider string
	// Model is the logical routing model. VideoOptions.ModelIDMapping is
	// applied before the upstream request model is written to the JSON body,
	// mirroring resolveMappedModelId in the baseline.
	Model  string
	Params RuntimeVideoGenParams

	// CallbackURL, PreviousInteractionID, and PreferredCompletionMode mirror
	// CreateVideoPayload/CreateVideoMethodOptions. The common OpenAI-compatible
	// path is polling-only and never writes callbackUrl or
	// previousInteractionId to the upstream request.
	CallbackURL             string
	PreviousInteractionID   string
	PreferredCompletionMode VideoGenerationCompletionMode

	// Credentials are inline user overrides applied field-by-field after the
	// credential resolver or EncryptedKeyVaults decryption.
	Credentials        model.Credential
	EncryptedKeyVaults *string
	// ExtraHeaders are applied last and may override provider/auth headers.
	ExtraHeaders map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt
}

// CreateVideoResult mirrors CreateVideoResult
// (packages/model-runtime/src/types/video.ts:37-40).
type CreateVideoResult struct {
	InferenceID string `json:"inferenceId"`
	VideoURL    string `json:"videoUrl,omitempty"`
}

// CreateVideoResponse mirrors CreateVideoResponse
// (packages/model-runtime/src/types/video.ts:42-44). The embedded result keeps
// InferenceID and VideoURL directly accessible on the response.
type CreateVideoResponse struct {
	CreateVideoResult
	CompletionMode VideoGenerationCompletionMode `json:"completionMode"`
}

// VideoStatusError mirrors the upstream error object in
// OpenAIVideoStatusResponse (createVideo.ts:19-22).
type VideoStatusError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// VideoGenerationUsage mirrors VideoGenerationUsage
// (packages/model-runtime/src/types/video.ts:50-59).
type VideoGenerationUsage struct {
	CompletionTokens int64       `json:"completionTokens"`
	ModelUsage       *ModelUsage `json:"modelUsage,omitempty"`
	TotalTokens      int64       `json:"totalTokens"`
}

// VideoStatusResponse mirrors OpenAIVideoStatusResponse
// (packages/model-runtime/src/openaiCompatible/createVideo.ts:14-35), with a
// normalized Usage extension and common provider URL aliases.
type VideoStatusResponse struct {
	CompletedAt *int64                `json:"completed_at,omitempty"`
	Created     *int64                `json:"created,omitempty"`
	CreatedAt   *int64                `json:"created_at,omitempty"`
	Duration    *float64              `json:"duration,omitempty"`
	Error       *VideoStatusError     `json:"error,omitempty"`
	ExpiresAt   *int64                `json:"expires_at,omitempty"`
	Height      *int                  `json:"height,omitempty"`
	ID          string                `json:"id,omitempty"`
	Model       string                `json:"model,omitempty"`
	Object      string                `json:"object,omitempty"`
	Progress    *float64              `json:"progress,omitempty"`
	Prompt      string                `json:"prompt,omitempty"`
	Seconds     *string               `json:"seconds,omitempty"`
	Size        string                `json:"size,omitempty"`
	Status      string                `json:"status"`
	URL         string                `json:"url,omitempty"`
	VideoURL    string                `json:"video_url,omitempty"`
	Usage       *VideoGenerationUsage `json:"usage,omitempty"`
	Width       *int                  `json:"width,omitempty"`

	// Raw preserves the complete upstream JSON object for provider-specific
	// fields not represented above.
	Raw json.RawMessage `json:"-"`
}

// QueryVideoStatusRequest is one GET /videos/{inferenceId} request. Model is
// optional; when supplied it is used to resolve model-level base URL and
// header overrides through the shared provider assembly.
type QueryVideoStatusRequest struct {
	Provider    string
	Model       string
	InferenceID string

	Credentials        model.Credential
	EncryptedKeyVaults *string
	ExtraHeaders       map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt
}

// PollVideoStatusRequest is the request type accepted by PollVideoStatus.
type PollVideoStatusRequest = QueryVideoStatusRequest

// VideoPollStatus is the normalized status returned by PollVideoStatus
// (packages/model-runtime/src/types/video.ts:61-74).
type VideoPollStatus string

const (
	// VideoPollStatusPending means the provider has not completed the task.
	VideoPollStatusPending VideoPollStatus = "pending"
	// VideoPollStatusSuccess means the task completed and a video URL is ready.
	VideoPollStatusSuccess VideoPollStatus = "success"
	// VideoPollStatusFailed means the provider reported task failure.
	VideoPollStatusFailed VideoPollStatus = "failed"
)

// PollVideoStatusResult normalizes one status query into the baseline union
// shape. ErrorCode is an additive field that preserves error.code from the
// upstream status payload (the TypeScript baseline only returns error.message).
type PollVideoStatusResult struct {
	Status    VideoPollStatus       `json:"status"`
	VideoURL  string                `json:"videoUrl,omitempty"`
	Headers   map[string]string     `json:"headers,omitempty"`
	Usage     *VideoGenerationUsage `json:"usage,omitempty"`
	Error     string                `json:"error,omitempty"`
	ErrorCode string                `json:"errorCode,omitempty"`
}

// VideoLimits overrides the video runtime guardrails. Zero values select the
// Default* constants.
type VideoLimits struct {
	// MaxResponseBytes caps one create/status response body (default 64 MiB).
	MaxResponseBytes int64
}

func (l VideoLimits) withDefaults() VideoLimits {
	if l.MaxResponseBytes <= 0 {
		l.MaxResponseBytes = DefaultVideoResponseBytes
	}
	return l
}

// VideoOptions wires the injectable dependencies of a VideoRuntime. It mirrors
// Options, ImageOptions, and SpeechOptions so video shares registry,
// credentials, SSRF, HTTP, tracing, and logging configuration.
type VideoOptions struct {
	Registry           *providers.Registry
	CredentialResolver model.CredentialResolver
	// ModelIDMapping mirrors the baseline channel-level modelIdMapping option
	// used by resolveMappedModelId (utils/modelIdMapping.ts:1-6).
	ModelIDMapping map[string]string
	Tracer         trace.Tracer
	HTTPClient     *http.Client
	SSRFClient     *ssrf.Client
	SSRFConfig     *ssrf.Config
	Logger         *slog.Logger
	Limits         VideoLimits
	// FalQueueBaseURL and FalModelsAPIURL override the fal queue and catalog
	// endpoints (defaults FalQueueBaseURL / FalModelsAPIURL).
	FalQueueBaseURL string
	FalModelsAPIURL string
	// LoadFalInputSchema overrides the fal catalog schema loader used by
	// generic fal video endpoints.
	LoadFalInputSchema FalInputSchemaLoader
	// ReferenceLimits overrides the reference image fetch guardrails used by
	// the Google override. Zero values select the ImageReferenceLimits
	// defaults.
	ReferenceLimits ImageReferenceLimits
}
