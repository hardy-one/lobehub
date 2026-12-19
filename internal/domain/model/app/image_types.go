package app

import (
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

// Default reference image guardrails, aligned with the TypeScript baseline:
// the referenceImageCache keeps at most 20 MiB per entry and 64 MiB total
// (packages/model-runtime/src/utils/referenceImageCache.ts:120-124), and the
// OpenAI images edit endpoint accepts up to 16 input images.
const (
	// DefaultMaxReferenceImages is the maximum number of reference images in
	// one image request. The baseline edit API accepts at most 16.
	DefaultMaxReferenceImages = 16
	// DefaultMaxReferenceImageBytes is the per-image download/decode limit.
	// The baseline reference image cache caps one entry at 20 MiB.
	DefaultMaxReferenceImageBytes int64 = 20 << 20
	// DefaultMaxReferenceTotalBytes is the total reference payload limit for
	// one request, matching the baseline reference cache total budget.
	DefaultMaxReferenceTotalBytes int64 = 64 << 20
	// DefaultReferenceFetchTimeout bounds one remote reference image download.
	DefaultReferenceFetchTimeout = 30 * time.Second

	// maxImageResponseBytes bounds one upstream image response body.
	maxImageResponseBytes int64 = 64 << 20
)

// ImageReferenceLimits overrides the reference image guardrails. Zero values
// select the Default* constants above.
type ImageReferenceLimits struct {
	MaxImages     int
	MaxImageBytes int64
	MaxTotalBytes int64
	FetchTimeout  time.Duration
}

func (l ImageReferenceLimits) withDefaults() ImageReferenceLimits {
	if l.MaxImages <= 0 {
		l.MaxImages = DefaultMaxReferenceImages
	}
	if l.MaxImageBytes <= 0 {
		l.MaxImageBytes = DefaultMaxReferenceImageBytes
	}
	if l.MaxTotalBytes <= 0 {
		l.MaxTotalBytes = DefaultMaxReferenceTotalBytes
	}
	if l.FetchTimeout <= 0 {
		l.FetchTimeout = DefaultReferenceFetchTimeout
	}
	return l
}

// CreateImageRequest is one image generation or editing request. Provider,
// Model, Credentials, EncryptedKeyVaults, ExtraHeaders, UserID, WorkspaceID,
// and Attempt reuse the Layer 2B chat assembly contract so manifests, model
// overrides, auth headers, SSRF policy, and tracing behave identically.
type CreateImageRequest struct {
	Provider string
	// Model is the routing model ID (for example "gpt-image-1" or
	// "google/gemini-2.5-flash-image:image"). A ":image" suffix selects the
	// chat completions image path, matching the baseline routing rule.
	Model string
	// RequestModel optionally overrides the upstream model ID while Model
	// stays the routing model (baseline requestModel vs routingModel).
	RequestModel string

	Params ImageParams

	// Credentials are inline user overrides applied field-by-field after the
	// credential resolver or EncryptedKeyVaults decryption.
	Credentials model.Credential
	// EncryptedKeyVaults is an optional provider keyVaults blob.
	EncryptedKeyVaults *string
	// ExtraHeaders are applied last and may override provider/auth headers.
	ExtraHeaders map[string]string

	UserID      string
	WorkspaceID string
	Attempt     *model.UsageAttempt
}

// ImageParams mirrors the baseline RuntimeImageGenParams image fields
// (packages/model-bank/src/standard-parameters/index.ts:135-387). Pointer
// fields distinguish "absent" from an explicit zero/empty value; Extra is a
// raw pass-through map for additional snake_case/custom gateway parameters.
type ImageParams struct {
	Prompt string `json:"prompt"`

	ImageURL  *string  `json:"imageUrl,omitempty"`
	ImageURLs []string `json:"imageUrls,omitempty"`

	// NegativePrompt is a baseline defensive parameter (siliconcloud maps it
	// to negative_prompt). It is not in the frozen RuntimeImageGenParams
	// schema but is carried so providers that accept it can forward it.
	NegativePrompt *string `json:"negativePrompt,omitempty"`

	Width       *int     `json:"width,omitempty"`
	Height      *int     `json:"height,omitempty"`
	Size        *string  `json:"size,omitempty"`
	AspectRatio *string  `json:"aspectRatio,omitempty"`
	Resolution  *string  `json:"resolution,omitempty"`
	CFG         *float64 `json:"cfg,omitempty"`
	Strength    *float64 `json:"strength,omitempty"`
	Steps       *int     `json:"steps,omitempty"`
	Quality     *string  `json:"quality,omitempty"`

	OutputFormat    *string `json:"outputFormat,omitempty"`
	ImageTask       *string `json:"imageTask,omitempty"`
	LayerCount      *int    `json:"layerCount,omitempty"`
	FrameCount      *int    `json:"frameCount,omitempty"`
	FrameDurationMs *int    `json:"frameDurationMs,omitempty"`
	PromptExtend    any     `json:"promptExtend,omitempty"`
	Watermark       *bool   `json:"watermark,omitempty"`
	ThinkingLevel   *string `json:"thinkingLevel,omitempty"`
	WebSearch       *bool   `json:"webSearch,omitempty"`
	Seed            *int64  `json:"seed,omitempty"`
	SamplerName     *string `json:"samplerName,omitempty"`
	Scheduler       *string `json:"scheduler,omitempty"`

	// ResponseFormat maps directly to the Images API response_format field
	// (extension: the baseline type omits it from RuntimeImageGenParams, but
	// the DALL·E default is response_format=b64_json).
	ResponseFormat *string `json:"responseFormat,omitempty"`
	// N maps directly to the Images API n field.
	N *int `json:"n,omitempty"`
	// InputFidelity maps directly to input_fidelity.
	InputFidelity *string `json:"inputFidelity,omitempty"`

	// Extra is written as-is into the Images API request after field
	// mapping. Chat mode ignores Extra, matching the baseline.
	Extra map[string]any `json:"-"`
}

// ImageLayer is one full-canvas layer ordered bottom to top. The baseline
// CreateImageResponse.ImageUrl is the first layer in a layer decomposition.
type ImageLayer struct {
	ImageURL string `json:"imageUrl"`
}

// ModelUsage mirrors the token usage shape of @lobechat/types ModelUsage for
// image generation. Fields are pointers so an explicit zero reported by a
// gateway stays distinguishable from an omitted value.
type ModelUsage struct {
	InputCharacters       *int64   `json:"inputCharacters,omitempty"`
	InputTextTokens       *int64   `json:"inputTextTokens,omitempty"`
	InputImageTokens      *int64   `json:"inputImageTokens,omitempty"`
	InputCachedTokens     *int64   `json:"inputCachedTokens,omitempty"`
	InputAudioTokens      *int64   `json:"inputAudioTokens,omitempty"`
	InputVideoTokens      *int64   `json:"inputVideoTokens,omitempty"`
	OutputTextTokens      *int64   `json:"outputTextTokens,omitempty"`
	OutputImageTokens     *int64   `json:"outputImageTokens,omitempty"`
	OutputAudioTokens     *int64   `json:"outputAudioTokens,omitempty"`
	OutputVideoTokens     *int64   `json:"outputVideoTokens,omitempty"`
	OutputReasoningTokens *int64   `json:"outputReasoningTokens,omitempty"`
	TotalInputTokens      *int64   `json:"totalInputTokens,omitempty"`
	TotalOutputTokens     *int64   `json:"totalOutputTokens,omitempty"`
	TotalTokens           *int64   `json:"totalTokens,omitempty"`
	Cost                  *float64 `json:"cost,omitempty"`
}

// CreateImageResponse mirrors the baseline CreateImageResponse
// (packages/model-runtime/src/types/image.ts:25-47): imageUrl plus optional
// width/height, modelUsage, and layers.
type CreateImageResponse struct {
	ImageURL   string       `json:"imageUrl"`
	Width      int          `json:"width,omitempty"`
	Height     int          `json:"height,omitempty"`
	ModelUsage *ModelUsage  `json:"modelUsage,omitempty"`
	Layers     []ImageLayer `json:"layers,omitempty"`
}

// ImagePollingOptions bounds the provider-override async task polling loops
// (bfl, hunyuan, qwen, zhipu). Zero values select the baseline defaults from
// packages/model-runtime/src/utils/asyncifyPolling.ts.
type ImagePollingOptions struct {
	// InitialInterval is the delay before the first poll retry (default 500ms).
	InitialInterval time.Duration
	// MaxInterval caps the backoff interval (default 5s).
	MaxInterval time.Duration
	// BackoffMultiplier grows the interval after each pending poll (default 1.5).
	BackoffMultiplier float64
	// MaxConsecutiveFailures stops polling after this many consecutive query
	// errors (default 3).
	MaxConsecutiveFailures int
	// MaxRetries caps total poll attempts; 0 keeps the baseline unlimited
	// behavior (the caller context bounds the loop).
	MaxRetries int
}

func (o ImagePollingOptions) withDefaults() ImagePollingOptions {
	if o.InitialInterval <= 0 {
		o.InitialInterval = 500 * time.Millisecond
	}
	if o.MaxInterval <= 0 {
		o.MaxInterval = 5 * time.Second
	}
	if o.BackoffMultiplier <= 0 {
		o.BackoffMultiplier = 1.5
	}
	if o.MaxConsecutiveFailures <= 0 {
		o.MaxConsecutiveFailures = 3
	}
	return o
}

// ImageOptions wires the injectable dependencies of an ImageGenerator. It
// mirrors Options from the chat runtime so both surfaces share registry,
// credential, SSRF, HTTP, tracing, and logging configuration.
type ImageOptions struct {
	Registry           *providers.Registry
	CredentialResolver model.CredentialResolver
	// ModelIDMapping mirrors the baseline channel-level modelIdMapping option
	// used by resolveMappedModelId (utils/modelIdMapping.ts:1-6).
	ModelIDMapping  map[string]string
	Tracer          trace.Tracer
	HTTPClient      *http.Client
	SSRFClient      *ssrf.Client
	SSRFConfig      *ssrf.Config
	Logger          *slog.Logger
	ReferenceLimits ImageReferenceLimits
	Polling         ImagePollingOptions
	// MaxResponseBytes caps one upstream image response body (default 64 MiB).
	MaxResponseBytes int64
	// FalQueueBaseURL overrides the fal queue API base (default FalQueueBaseURL).
	FalQueueBaseURL string
	// FalModelsAPIURL overrides the fal catalog URL used to load generic
	// endpoint input schemas (default FalModelsAPIURL).
	FalModelsAPIURL string
	// LoadFalInputSchema overrides the default fal catalog schema loader.
	LoadFalInputSchema FalInputSchemaLoader
	// VertexTokenURL overrides the Google OAuth token endpoint used by
	// Vertex AI service-account credentials (default vertexAITokenURL).
	VertexTokenURL string
}
