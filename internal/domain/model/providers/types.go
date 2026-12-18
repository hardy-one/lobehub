package providers

// Protocol identifies the wire protocol engine that serves a provider.
type Protocol string

const (
	// ProtocolOpenAIChat is the OpenAI Chat Completions engine.
	ProtocolOpenAIChat Protocol = "openai_chat"
	// ProtocolOpenAIResponses is the OpenAI Responses engine.
	ProtocolOpenAIResponses Protocol = "openai_responses"
	// ProtocolAnthropic is the Anthropic Messages engine.
	ProtocolAnthropic Protocol = "anthropic"
	// ProtocolGemini is the Google GenAI Gemini engine.
	ProtocolGemini Protocol = "gemini"
	// ProtocolBedrock is the AWS Bedrock EventStream engine.
	ProtocolBedrock Protocol = "bedrock"
	// ProtocolOllama is the Ollama NDJSON engine.
	ProtocolOllama Protocol = "ollama"
	// ProtocolAdapter reserves a manifest entry for a provider whose wire
	// contract needs a dedicated Go adapter instead of one of the six engines.
	ProtocolAdapter Protocol = "adapter"
)

var engineProtocols = map[Protocol]struct{}{
	ProtocolOpenAIChat:      {},
	ProtocolOpenAIResponses: {},
	ProtocolAnthropic:       {},
	ProtocolGemini:          {},
	ProtocolBedrock:         {},
	ProtocolOllama:          {},
}

// IsValid reports whether p is one of the six protocol engines or adapter.
func (p Protocol) IsValid() bool {
	if p == ProtocolAdapter {
		return true
	}
	_, ok := engineProtocols[p]
	return ok
}

// IsEngine reports whether p is one of the six protocol engines.
func (p Protocol) IsEngine() bool {
	_, ok := engineProtocols[p]
	return ok
}

// AuthScheme describes how a provider authenticates outbound requests.
type AuthScheme string

const (
	// AuthBearer sends "Authorization: Bearer <key>".
	AuthBearer AuthScheme = "bearer"
	// AuthHeader sends "<auth_header>: <auth_prefix><key>".
	AuthHeader AuthScheme = "header"
	// AuthAWSSigV4 signs requests with AWS Signature Version 4.
	AuthAWSSigV4 AuthScheme = "aws_sigv4"
	// AuthGoogleVertex authenticates with Google Vertex AI application
	// default credentials.
	AuthGoogleVertex AuthScheme = "google_vertex"
	// AuthGitHubToken exchanges a GitHub token for a GitHub Copilot token
	// before calling the provider.
	AuthGitHubToken AuthScheme = "github_token"
	// AuthNone sends no credentials.
	AuthNone AuthScheme = "none"
)

var validAuthSchemes = map[AuthScheme]struct{}{
	AuthBearer:       {},
	AuthHeader:       {},
	AuthAWSSigV4:     {},
	AuthGoogleVertex: {},
	AuthGitHubToken:  {},
	AuthNone:         {},
}

// IsValid reports whether s is a supported authentication scheme.
func (s AuthScheme) IsValid() bool {
	_, ok := validAuthSchemes[s]
	return ok
}

// ErrorType is the normalized runtime error type for an upstream failure.
type ErrorType string

const (
	ErrorInvalidAPIKey             ErrorType = "invalid_api_key"
	ErrorInvalidGitHubToken        ErrorType = "invalid_github_token"
	ErrorInvalidGitHubCopilotToken ErrorType = "invalid_github_copilot_token"
	ErrorInvalidBedrockCredentials ErrorType = "invalid_bedrock_credentials"
	ErrorInvalidVertexCredentials  ErrorType = "invalid_vertex_credentials"
	ErrorPermissionDenied          ErrorType = "permission_denied"
	ErrorLocationNotSupported      ErrorType = "location_not_supported"
	ErrorRateLimitExceeded         ErrorType = "rate_limit_exceeded"
	ErrorInsufficientQuota         ErrorType = "insufficient_quota"
	ErrorContextWindowExceeded     ErrorType = "context_window_exceeded"
	ErrorModelNotFound             ErrorType = "model_not_found"
	ErrorRequestBodyTooLarge       ErrorType = "request_body_too_large"
	ErrorInputFileTooLarge         ErrorType = "input_file_too_large"
	ErrorProviderBiz               ErrorType = "provider_biz_error"
	ErrorProviderNetwork           ErrorType = "provider_network_error"
	ErrorOllamaServiceUnavailable  ErrorType = "ollama_service_unavailable"
	ErrorOllamaBiz                 ErrorType = "ollama_biz_error"
	ErrorStreamChunk               ErrorType = "stream_chunk_error"
	ErrorInvalidOllamaArgs         ErrorType = "invalid_ollama_args"
)

var validErrorTypes = map[ErrorType]struct{}{
	ErrorInvalidAPIKey:             {},
	ErrorInvalidGitHubToken:        {},
	ErrorInvalidGitHubCopilotToken: {},
	ErrorInvalidBedrockCredentials: {},
	ErrorInvalidVertexCredentials:  {},
	ErrorPermissionDenied:          {},
	ErrorLocationNotSupported:      {},
	ErrorRateLimitExceeded:         {},
	ErrorInsufficientQuota:         {},
	ErrorContextWindowExceeded:     {},
	ErrorModelNotFound:             {},
	ErrorRequestBodyTooLarge:       {},
	ErrorInputFileTooLarge:         {},
	ErrorProviderBiz:               {},
	ErrorProviderNetwork:           {},
	ErrorOllamaServiceUnavailable:  {},
	ErrorOllamaBiz:                 {},
	ErrorStreamChunk:               {},
	ErrorInvalidOllamaArgs:         {},
}

// IsValid reports whether e is a supported normalized error type.
func (e ErrorType) IsValid() bool {
	_, ok := validErrorTypes[e]
	return ok
}

const (
	// APIModeChatCompletions selects the Chat Completions request shape.
	APIModeChatCompletions = "chat_completions"
	// APIModeResponses selects the Responses request shape.
	APIModeResponses = "responses"
)

// Capabilities is the provider-level capability matrix. Chat-oriented flags
// describe the aggregate of the provider's default model cards plus explicit
// runtime behavior; generation, embedding, and decision flags describe model
// types or runtime methods that the provider exposes.
type Capabilities struct {
	Chat             bool `toml:"chat"`
	Streaming        bool `toml:"streaming"`
	Tools            bool `toml:"tools"`
	StructuredOutput bool `toml:"structured_output"`
	Reasoning        bool `toml:"reasoning"`
	Vision           bool `toml:"vision"`
	AudioInput       bool `toml:"audio_input"`
	VideoInput       bool `toml:"video_input"`
	ImageOutput      bool `toml:"image_output"`
	Search           bool `toml:"search"`
	Embeddings       bool `toml:"embeddings"`
	ImageGeneration  bool `toml:"image_generation"`
	VideoGeneration  bool `toml:"video_generation"`
	MusicGeneration  bool `toml:"music_generation"`
	TTS              bool `toml:"tts"`
	STT              bool `toml:"stt"`
	Realtime         bool `toml:"realtime"`
	Decisions        bool `toml:"decisions"`
}

// ModelOverride is a provider-specific override for one exact model ID.
type ModelOverride struct {
	// BaseURL replaces the provider's default base URL for this model.
	BaseURL string `toml:"base_url,omitempty"`
	// APIMode selects chat_completions or responses for this model.
	APIMode string `toml:"api_mode,omitempty"`
	// Stream forces streaming on or off for this model.
	Stream *bool `toml:"stream,omitempty"`
	// DropParams lists request parameters to remove for this model.
	DropParams []string `toml:"drop_params,omitempty"`
	// ExtraHeaders adds static headers for requests to this model.
	ExtraHeaders map[string]string `toml:"extra_headers,omitempty"`
}

func (o ModelOverride) isZero() bool {
	return o.BaseURL == "" && o.APIMode == "" && o.Stream == nil &&
		len(o.DropParams) == 0 && len(o.ExtraHeaders) == 0
}

func (o ModelOverride) clone() ModelOverride {
	out := o
	if o.Stream != nil {
		value := *o.Stream
		out.Stream = &value
	}
	out.DropParams = append([]string(nil), o.DropParams...)
	out.ExtraHeaders = cloneStringMap(o.ExtraHeaders)
	return out
}

// ErrorMappingRule maps an upstream failure selector to a normalized error.
// At least one selector must be set; when several selectors are set they all
// must match.
type ErrorMappingRule struct {
	HTTPStatus      int       `toml:"http_status,omitempty"`
	Code            string    `toml:"code,omitempty"`
	MessageContains string    `toml:"message_contains,omitempty"`
	ErrorType       ErrorType `toml:"error_type"`
}

// Provider is one declarative provider manifest.
type Provider struct {
	ID                 string                   `toml:"id"`
	Name               string                   `toml:"name"`
	Protocol           Protocol                 `toml:"protocol"`
	SupportedProtocols []Protocol               `toml:"supported_protocols,omitempty"`
	Adapter            string                   `toml:"adapter,omitempty"`
	DefaultBaseURL     string                   `toml:"default_base_url,omitempty"`
	ProtocolBaseURLs   map[Protocol]string      `toml:"protocol_base_urls,omitempty"`
	AuthScheme         AuthScheme               `toml:"auth_scheme"`
	AuthHeader         string                   `toml:"auth_header,omitempty"`
	AuthPrefix         string                   `toml:"auth_prefix,omitempty"`
	ExtraHeaders       map[string]string        `toml:"extra_headers,omitempty"`
	ModelOverrides     map[string]ModelOverride `toml:"model_overrides,omitempty"`
	ErrorMapping       []ErrorMappingRule       `toml:"error_mapping,omitempty"`
	Capabilities       Capabilities             `toml:"capabilities"`
}

func (p Provider) clone() Provider {
	out := p
	out.SupportedProtocols = append([]Protocol(nil), p.SupportedProtocols...)
	out.ProtocolBaseURLs = cloneProtocolMap(p.ProtocolBaseURLs)
	out.ExtraHeaders = cloneStringMap(p.ExtraHeaders)
	if p.ModelOverrides != nil {
		out.ModelOverrides = make(map[string]ModelOverride, len(p.ModelOverrides))
		for key, value := range p.ModelOverrides {
			out.ModelOverrides[key] = value.clone()
		}
	}
	out.ErrorMapping = append([]ErrorMappingRule(nil), p.ErrorMapping...)
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneProtocolMap(in map[Protocol]string) map[Protocol]string {
	if in == nil {
		return nil
	}
	out := make(map[Protocol]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
