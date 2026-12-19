package app

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/auth"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// ProtocolAdapter is the unified surface exposed by all six protocol engines.
type ProtocolAdapter interface {
	protocol.RequestBuilder
	protocol.ResponseDecoder
}

// InvokeInput is the complete input of one model invocation.
type InvokeInput struct {
	Provider string
	Model    string

	// Protocol explicitly selects a protocol engine. It takes precedence over
	// APIMode and model_overrides.api_mode.
	Protocol providers.Protocol
	// APIMode selects openai_chat or openai_responses by API mode
	// ("chat_completions" or "responses").
	APIMode string

	// Credentials are inline user overrides applied field-by-field on top of
	// any resolved credentials.
	Credentials model.Credential
	// EncryptedKeyVaults is an optional provider keyVaults blob decrypted with
	// platform/crypto when no CredentialResolver is injected.
	EncryptedKeyVaults *string

	// ExtraHeaders are applied last and may override provider, model override,
	// and auth headers.
	ExtraHeaders map[string]string

	Request protocol.Request

	UserID      string
	WorkspaceID string

	// Attempt optionally identifies the routed attempt producing this
	// invocation. When present it is copied into trace attributes and the
	// asynchronous UsageRecord.
	Attempt *model.UsageAttempt
}

// Resolution is the non-secret provider/model routing decision produced by
// Assembler.Resolve.
type Resolution struct {
	Manifest      providers.Provider
	Model         string
	Protocol      providers.Protocol
	ModelOverride *providers.ModelOverride
	AuthScheme    providers.AuthScheme

	auth *auth.Manager
}

// Assembler resolves provider manifests into protocol engines and client
// configuration. It performs no network I/O.
type Assembler struct {
	Registry *providers.Registry
	// Auth optionally supplies shared token caching, a fixed clock, and
	// injectable HTTP transport for provider authentication. Nil uses defaults.
	Auth *auth.Manager
}

// Resolve looks up the provider manifest, selects one of the six protocol
// engines, and rejects adapter-only manifests or unknown auth configurations.
func (a *Assembler) Resolve(input InvokeInput) (*Resolution, error) {
	if a == nil || a.Registry == nil {
		return nil, &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "provider registry is not configured",
		}
	}

	providerID := strings.TrimSpace(input.Provider)
	if providerID == "" {
		return nil, &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "provider is required",
		}
	}

	modelID := strings.TrimSpace(input.Model)
	if modelID == "" {
		modelID = strings.TrimSpace(input.Request.Model)
	}
	if modelID == "" {
		return nil, &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: providerID,
			Message:  "model is required",
		}
	}

	manifest, ok := a.Registry.Get(providerID)
	if !ok {
		return nil, &Error{
			Kind:     ErrorKindUnknownProvider,
			Provider: providerID,
			Model:    modelID,
			Message:  fmt.Sprintf("unknown provider %q", providerID),
		}
	}

	if manifest.Protocol == providers.ProtocolAdapter {
		return nil, &Error{
			Kind:     ErrorKindUnsupportedProtocol,
			Provider: manifest.ID,
			Model:    modelID,
			Message: fmt.Sprintf(
				"provider %q requires dedicated adapter %q, which is not implemented",
				manifest.ID,
				manifest.Adapter,
			),
		}
	}

	var override *providers.ModelOverride
	if value, exists := manifest.ModelOverrides[modelID]; exists {
		copied := value
		override = &copied
	}

	apiMode, err := normalizeAPIMode(input.APIMode)
	if err != nil {
		return nil, &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: manifest.ID,
			Model:    modelID,
			Message:  err.Error(),
		}
	}

	selected, err := selectProtocol(manifest, override, input.Protocol, apiMode)
	if err != nil {
		return nil, &Error{
			Kind:     ErrorKindUnsupportedProtocol,
			Provider: manifest.ID,
			Model:    modelID,
			Protocol: input.Protocol,
			Message:  err.Error(),
		}
	}

	switch manifest.AuthScheme {
	case providers.AuthBearer,
		providers.AuthHeader,
		providers.AuthAWSSigV4,
		providers.AuthGoogleVertex,
		providers.AuthGitHubToken,
		providers.AuthNone:
	default:
		return nil, &Error{
			Kind:       ErrorKindUnsupportedCredentials,
			Provider:   manifest.ID,
			Model:      modelID,
			Protocol:   selected,
			AuthScheme: manifest.AuthScheme,
			Message:    fmt.Sprintf("unsupported auth scheme %q", manifest.AuthScheme),
		}
	}

	return &Resolution{
		Manifest:      manifest,
		Model:         modelID,
		Protocol:      selected,
		ModelOverride: override,
		AuthScheme:    manifest.AuthScheme,
		auth:          a.Auth,
	}, nil
}

// Assembly is the secret-bearing runtime configuration for one invocation.
// Callers must not log ClientConfig.
type Assembly struct {
	Resolution   *Resolution
	BaseURL      string
	ClientConfig protocol.ClientConfig
	Adapter      ProtocolAdapter
	Request      protocol.Request
}

// Build resolves the base URL, auth header, extra headers, adapter, and
// request parameters for a resolved provider/model.
func (r *Resolution) Build(input InvokeInput, credential model.Credential) (*Assembly, error) {
	if r == nil {
		return nil, &Error{
			Kind:    ErrorKindInvalidInput,
			Message: "resolution is nil",
		}
	}

	apiKey := strings.TrimSpace(credential.APIKey)
	needsCredential := r.AuthScheme == providers.AuthBearer || r.AuthScheme == providers.AuthHeader
	if needsCredential && apiKey == "" {
		return nil, &Error{
			Kind:       ErrorKindCredentialsMissing,
			Provider:   r.Manifest.ID,
			Model:      r.Model,
			Protocol:   r.Protocol,
			AuthScheme: r.AuthScheme,
			Message:    "provider credential is missing",
		}
	}
	if r.AuthScheme == providers.AuthNone {
		apiKey = ""
	}

	var authManager *auth.Manager
	switch r.AuthScheme {
	case providers.AuthAWSSigV4, providers.AuthGoogleVertex, providers.AuthGitHubToken:
		authManager = r.auth
		if authManager == nil {
			authManager = auth.NewManager(auth.Options{})
		}
	}

	var (
		awsConfig      auth.AWSConfig
		vertexConfig   auth.VertexConfig
		requestAuth    auth.Applier
		authDefaultURL string
	)
	switch r.AuthScheme {
	case providers.AuthAWSSigV4:
		config, authErr := authManager.AWS(credential)
		if authErr != nil {
			return nil, r.authFailureOrInternal(authErr, credential)
		}
		awsConfig = config
		requestAuth = config.Applier
		authDefaultURL = config.DefaultBaseURL
	case providers.AuthGoogleVertex:
		config, authErr := authManager.Vertex(credential)
		if authErr != nil {
			return nil, r.authFailureOrInternal(authErr, credential)
		}
		vertexConfig = config
		requestAuth = config.Applier
		authDefaultURL = config.DefaultBaseURL
	case providers.AuthGitHubToken:
		config, authErr := authManager.GitHub(credential)
		if authErr != nil {
			return nil, r.authFailureOrInternal(authErr, credential)
		}
		requestAuth = config.Applier
	}

	baseURL := resolveBaseURL(r, strings.TrimSpace(credential.BaseURL), authDefaultURL)
	if baseURL == "" {
		return nil, &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: r.Manifest.ID,
			Model:    r.Model,
			Protocol: r.Protocol,
			Message:  "no base URL resolved for the selected protocol",
		}
	}
	if err := validateBaseURL(baseURL); err != nil {
		return nil, &Error{
			Kind:     ErrorKindInvalidInput,
			Provider: r.Manifest.ID,
			Model:    r.Model,
			Protocol: r.Protocol,
			Message:  "resolved base URL is not a valid http(s) URL",
		}
	}

	headers := make(http.Header)
	applyHeaderMap(headers, r.Manifest.ExtraHeaders)
	if r.ModelOverride != nil {
		applyHeaderMap(headers, r.ModelOverride.ExtraHeaders)
	}

	config := protocol.ClientConfig{BaseURL: baseURL}
	if r.AuthScheme == providers.AuthGoogleVertex && r.Protocol == providers.ProtocolGemini {
		config.APIVersion = vertexConfig.APIVersion
		config.ModelPathPrefix = vertexConfig.ModelPathPrefix
	}
	if apiKey != "" {
		useManifestAuth := r.Protocol == r.Manifest.Protocol ||
			sameOpenAIFamily(r.Protocol, r.Manifest.Protocol)
		switch r.AuthScheme {
		case providers.AuthBearer:
			if useManifestAuth {
				headers.Set("Authorization", "Bearer "+apiKey)
			} else {
				// Secondary protocols follow their engine's native auth
				// (Bearer for OpenAI-family/Bedrock/Ollama, x-api-key for
				// Anthropic, x-goog-api-key for Gemini).
				config.APIKey = apiKey
			}
		case providers.AuthHeader:
			headers.Set(r.Manifest.AuthHeader, r.Manifest.AuthPrefix+apiKey)
		case providers.AuthAWSSigV4:
			if awsConfig.BearerToken != "" {
				if useManifestAuth {
					headers.Set("Authorization", "Bearer "+awsConfig.BearerToken)
				} else {
					config.APIKey = awsConfig.BearerToken
				}
			}
		}
	}

	extraHeaders := make(map[string]string, len(input.ExtraHeaders))
	for _, name := range sortedKeys(input.ExtraHeaders) {
		value := input.ExtraHeaders[name]
		if err := validateHeader(name, value); err != nil {
			return nil, &Error{
				Kind:     ErrorKindInvalidInput,
				Provider: r.Manifest.ID,
				Model:    r.Model,
				Protocol: r.Protocol,
				Message:  fmt.Sprintf("invalid extra header %q", name),
			}
		}
		headers.Set(name, value)
		extraHeaders[name] = value
	}
	config.Headers = headers

	adapter, err := newAdapter(r.Protocol, config)
	if err != nil {
		return nil, &Error{
			Kind:     ErrorKindUnsupportedProtocol,
			Provider: r.Manifest.ID,
			Model:    r.Model,
			Protocol: r.Protocol,
			Message:  err.Error(),
		}
	}
	if requestAuth != nil {
		adapter = &authenticatedAdapter{
			inner:        adapter,
			auth:         requestAuth,
			extraHeaders: extraHeaders,
		}
	}

	request := input.Request
	request.Model = r.Model
	if r.ModelOverride != nil {
		applyDropParams(&request, r.ModelOverride.DropParams)
		if r.ModelOverride.Stream != nil {
			request.Stream = *r.ModelOverride.Stream
		}
	}

	return &Assembly{
		Resolution:   r,
		BaseURL:      baseURL,
		ClientConfig: config,
		Adapter:      adapter,
		Request:      request,
	}, nil
}

func normalizeAPIMode(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", nil
	case providers.APIModeChatCompletions:
		return providers.APIModeChatCompletions, nil
	case providers.APIModeResponses:
		return providers.APIModeResponses, nil
	default:
		return "", fmt.Errorf(
			"invalid api_mode %q: must be %q or %q",
			raw,
			providers.APIModeChatCompletions,
			providers.APIModeResponses,
		)
	}
}

func selectProtocol(
	manifest providers.Provider,
	override *providers.ModelOverride,
	explicit providers.Protocol,
	apiMode string,
) (providers.Protocol, error) {
	allowed := make(map[providers.Protocol]struct{}, len(manifest.SupportedProtocols)+1)
	allowed[manifest.Protocol] = struct{}{}
	for _, supported := range manifest.SupportedProtocols {
		allowed[supported] = struct{}{}
	}

	selected := manifest.Protocol
	switch {
	case explicit != "":
		selected = explicit
	case override != nil && override.APIMode != "":
		selected = protocolForAPIMode(override.APIMode)
	case apiMode != "":
		selected = protocolForAPIMode(apiMode)
	}

	if selected == providers.ProtocolAdapter {
		return "", fmt.Errorf("protocol %q is an adapter marker, not a protocol engine", selected)
	}
	if !selected.IsEngine() {
		return "", fmt.Errorf("unsupported protocol %q", selected)
	}
	if _, ok := allowed[selected]; !ok {
		return "", fmt.Errorf(
			"protocol %q is not supported by provider %q",
			selected,
			manifest.ID,
		)
	}
	return selected, nil
}

func protocolForAPIMode(apiMode string) providers.Protocol {
	if apiMode == providers.APIModeResponses {
		return providers.ProtocolOpenAIResponses
	}
	return providers.ProtocolOpenAIChat
}

func resolveBaseURL(r *Resolution, credentialBaseURL, authDefaultURL string) string {
	if r.ModelOverride != nil && r.ModelOverride.BaseURL != "" {
		return r.ModelOverride.BaseURL
	}
	if credentialBaseURL != "" {
		return credentialBaseURL
	}
	if mapped := r.Manifest.ProtocolBaseURLs[r.Protocol]; mapped != "" {
		return mapped
	}
	if r.Protocol == r.Manifest.Protocol || sameOpenAIFamily(r.Protocol, r.Manifest.Protocol) {
		if r.Manifest.DefaultBaseURL != "" {
			return r.Manifest.DefaultBaseURL
		}
	}
	if authDefaultURL != "" {
		return authDefaultURL
	}
	return engineDefaultBaseURL(r.Protocol)
}

func sameOpenAIFamily(a, b providers.Protocol) bool {
	return isOpenAIFamily(a) && isOpenAIFamily(b)
}

func isOpenAIFamily(p providers.Protocol) bool {
	return p == providers.ProtocolOpenAIChat || p == providers.ProtocolOpenAIResponses
}

func engineDefaultBaseURL(p providers.Protocol) string {
	switch p {
	case providers.ProtocolOpenAIChat:
		return openaichat.DefaultBaseURL
	case providers.ProtocolOpenAIResponses:
		return openairesponses.DefaultBaseURL
	case providers.ProtocolAnthropic:
		return anthropic.DefaultBaseURL
	case providers.ProtocolGemini:
		return gemini.DefaultBaseURL
	case providers.ProtocolBedrock:
		return bedrock.DefaultBaseURL
	case providers.ProtocolOllama:
		return ollama.DefaultBaseURL
	default:
		return ""
	}
}

func newAdapter(p providers.Protocol, config protocol.ClientConfig) (ProtocolAdapter, error) {
	switch p {
	case providers.ProtocolOpenAIChat:
		return openaichat.New(config), nil
	case providers.ProtocolOpenAIResponses:
		return openairesponses.New(config), nil
	case providers.ProtocolAnthropic:
		return anthropic.New(config), nil
	case providers.ProtocolGemini:
		return gemini.New(config), nil
	case providers.ProtocolBedrock:
		return bedrock.New(config), nil
	case providers.ProtocolOllama:
		return ollama.New(config), nil
	default:
		return nil, fmt.Errorf("unsupported protocol engine %q", p)
	}
}

func validateBaseURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("base URL is empty")
	}
	if raw != strings.TrimSpace(raw) {
		return fmt.Errorf("base URL has surrounding whitespace")
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("base URL contains whitespace or control characters")
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("base URL scheme must be http or https")
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return fmt.Errorf("base URL host is required")
	}
	if parsed.User != nil {
		return fmt.Errorf("base URL must not contain userinfo")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return fmt.Errorf("base URL must not contain query or fragment")
	}
	return nil
}

func validateHeader(name, value string) error {
	if !isHeaderToken(name) {
		return fmt.Errorf("invalid header name")
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid header value")
		}
	}
	return nil
}

func isHeaderToken(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

func applyHeaderMap(headers http.Header, source map[string]string) {
	for _, name := range sortedKeys(source) {
		headers.Set(name, source[name])
	}
}

func sortedKeys(values map[string]string) []string {
	if len(values) == 0 {
		return nil
	}
	if len(values) == 1 {
		for key := range values {
			return []string{key}
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func applyDropParams(request *protocol.Request, params []string) {
	for _, param := range params {
		switch strings.ToLower(strings.TrimSpace(param)) {
		case "max_tokens", "max_completion_tokens", "max_output_tokens":
			request.MaxTokens = nil
		case "temperature":
			request.Temperature = nil
		case "tools":
			request.Tools = nil
		case "stream":
			request.Stream = false
		}
	}
}
