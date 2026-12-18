package providers

import (
	"fmt"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	idPattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	adapterPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_]*$`)
	headerNamePattern = regexp.MustCompile("^[!#$%&'*+\\-.^_`|~0-9A-Za-z]+$")
)

func validateFileName(file string, provider Provider) error {
	base := path.Base(file)
	if !strings.HasSuffix(base, ".toml") {
		return newFieldError(base, "", "manifest filename must end with .toml")
	}
	stem := strings.TrimSuffix(base, ".toml")
	if provider.ID != stem {
		return newFieldError(base, "id", "id %q must match filename stem %q", provider.ID, stem)
	}
	return nil
}

func validateProvider(file string, provider *Provider) error {
	if provider.ID == "" {
		return newFieldError(file, "id", "is required")
	}
	if provider.ID != strings.TrimSpace(provider.ID) {
		return newFieldError(file, "id", "must not have leading or trailing whitespace")
	}
	if !idPattern.MatchString(provider.ID) {
		return newFieldError(file, "id", "invalid provider id %q: must match %s", provider.ID, idPattern)
	}

	if provider.Name == "" {
		return newFieldError(file, "name", "is required")
	}
	if provider.Name != strings.TrimSpace(provider.Name) {
		return newFieldError(file, "name", "must not have leading or trailing whitespace")
	}
	if hasControl(provider.Name) {
		return newFieldError(file, "name", "must not contain control characters")
	}

	if !provider.Protocol.IsValid() {
		return newFieldError(
			file,
			"protocol",
			"invalid protocol %q: must be one of openai_chat, openai_responses, anthropic, gemini, bedrock, ollama, adapter",
			provider.Protocol,
		)
	}

	if err := validateAdapter(file, provider); err != nil {
		return err
	}
	if err := validateSupportedProtocols(file, provider); err != nil {
		return err
	}
	if err := validateBaseURLs(file, provider); err != nil {
		return err
	}
	if err := validateAuth(file, provider); err != nil {
		return err
	}
	if err := validateHeaderMap(file, "extra_headers", provider.ExtraHeaders); err != nil {
		return err
	}
	if err := validateModelOverrides(file, provider.ModelOverrides); err != nil {
		return err
	}
	if err := validateErrorMapping(file, provider.ErrorMapping); err != nil {
		return err
	}
	return validateCapabilities(file, provider.Capabilities)
}

func validateAdapter(file string, provider *Provider) error {
	if provider.Protocol == ProtocolAdapter {
		if provider.Adapter == "" {
			return newFieldError(file, "adapter", "is required when protocol is %q", ProtocolAdapter)
		}
		if !adapterPattern.MatchString(provider.Adapter) {
			return newFieldError(file, "adapter", "invalid adapter %q: must match %s", provider.Adapter, adapterPattern)
		}
		return nil
	}
	if provider.Adapter != "" {
		return newFieldError(file, "adapter", "is only allowed when protocol is %q", ProtocolAdapter)
	}
	return nil
}

func validateSupportedProtocols(file string, provider *Provider) error {
	if len(provider.SupportedProtocols) == 0 {
		return nil
	}

	seen := make(map[Protocol]struct{}, len(provider.SupportedProtocols))
	containsPrimary := false
	for i, protocol := range provider.SupportedProtocols {
		key := fmt.Sprintf("supported_protocols[%d]", i)
		if !protocol.IsValid() {
			return newFieldError(file, key, "invalid protocol %q", protocol)
		}
		if protocol == ProtocolAdapter {
			return newFieldError(file, key, "%q is only valid as the primary protocol", ProtocolAdapter)
		}
		if _, duplicate := seen[protocol]; duplicate {
			return newFieldError(file, key, "duplicate protocol %q", protocol)
		}
		seen[protocol] = struct{}{}
		if protocol == provider.Protocol {
			containsPrimary = true
		}
	}

	if provider.Protocol != ProtocolAdapter && !containsPrimary {
		return newFieldError(
			file,
			"supported_protocols",
			"must include primary protocol %q",
			provider.Protocol,
		)
	}
	return nil
}

func validateBaseURLs(file string, provider *Provider) error {
	if provider.DefaultBaseURL != "" {
		if err := validateURL(file, "default_base_url", provider.DefaultBaseURL); err != nil {
			return err
		}
	}
	if len(provider.ProtocolBaseURLs) == 0 {
		return nil
	}

	allowed := make(map[Protocol]struct{}, len(provider.SupportedProtocols)+1)
	allowed[provider.Protocol] = struct{}{}
	for _, protocol := range provider.SupportedProtocols {
		allowed[protocol] = struct{}{}
	}

	for _, protocol := range slices.Sorted(maps.Keys(provider.ProtocolBaseURLs)) {
		key := fmt.Sprintf("protocol_base_urls.%s", protocol)
		if !protocol.IsValid() || protocol == ProtocolAdapter {
			return newFieldError(file, key, "invalid protocol key %q", protocol)
		}
		if _, ok := allowed[protocol]; !ok {
			return newFieldError(file, key, "protocol %q is not declared in protocol or supported_protocols", protocol)
		}
		raw := provider.ProtocolBaseURLs[protocol]
		if err := validateURL(file, key, raw); err != nil {
			return err
		}
		if protocol == provider.Protocol && provider.DefaultBaseURL != "" && raw != provider.DefaultBaseURL {
			return newFieldError(
				file,
				key,
				"must match default_base_url %q for the primary protocol",
				provider.DefaultBaseURL,
			)
		}
	}
	return nil
}

func validateAuth(file string, provider *Provider) error {
	if !provider.AuthScheme.IsValid() {
		return newFieldError(
			file,
			"auth_scheme",
			"invalid auth scheme %q: must be one of bearer, header, aws_sigv4, google_vertex, github_token, none",
			provider.AuthScheme,
		)
	}

	switch provider.AuthScheme {
	case AuthHeader:
		if provider.AuthHeader == "" {
			return newFieldError(file, "auth_header", "is required when auth_scheme is %q", AuthHeader)
		}
		if err := validateHeaderName(file, "auth_header", provider.AuthHeader); err != nil {
			return err
		}
		if err := validateHeaderValue(file, "auth_prefix", provider.AuthPrefix); err != nil {
			return err
		}
	default:
		if provider.AuthHeader != "" {
			return newFieldError(file, "auth_header", "is only allowed when auth_scheme is %q", AuthHeader)
		}
		if provider.AuthPrefix != "" {
			return newFieldError(file, "auth_prefix", "is only allowed when auth_scheme is %q", AuthHeader)
		}
	}
	return nil
}

func validateHeaderMap(file, keyPrefix string, headers map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		key := keyPrefix + "." + name
		if err := validateHeaderName(file, key, name); err != nil {
			return err
		}
		if err := validateHeaderValue(file, key, headers[name]); err != nil {
			return err
		}
	}
	return nil
}

func validateHeaderName(file, key, name string) error {
	if !headerNamePattern.MatchString(name) {
		return newFieldError(file, key, "invalid header name %q", name)
	}
	return nil
}

func validateHeaderValue(file, key, value string) error {
	if hasControl(value) {
		return newFieldError(file, key, "header value must not contain control characters")
	}
	return nil
}

func validateModelOverrides(file string, overrides map[string]ModelOverride) error {
	for _, modelID := range slices.Sorted(maps.Keys(overrides)) {
		prefix := fmt.Sprintf("model_overrides[%q]", modelID)
		if modelID == "" || modelID != strings.TrimSpace(modelID) || hasControl(modelID) {
			return newFieldError(file, prefix, "model key must be a non-empty model id without control characters")
		}

		override := overrides[modelID]
		if override.isZero() {
			return newFieldError(file, prefix, "must set at least one override field")
		}
		if override.BaseURL != "" {
			if err := validateURL(file, prefix+".base_url", override.BaseURL); err != nil {
				return err
			}
		}
		if override.APIMode != "" &&
			override.APIMode != APIModeChatCompletions &&
			override.APIMode != APIModeResponses {
			return newFieldError(
				file,
				prefix+".api_mode",
				"invalid api_mode %q: must be %q or %q",
				override.APIMode,
				APIModeChatCompletions,
				APIModeResponses,
			)
		}

		seenParams := make(map[string]struct{}, len(override.DropParams))
		for i, param := range override.DropParams {
			key := fmt.Sprintf("%s.drop_params[%d]", prefix, i)
			if param == "" || param != strings.TrimSpace(param) || hasControl(param) {
				return newFieldError(file, key, "parameter name must be non-empty without control characters")
			}
			if _, duplicate := seenParams[param]; duplicate {
				return newFieldError(file, key, "duplicate parameter %q", param)
			}
			seenParams[param] = struct{}{}
		}
		if err := validateHeaderMap(file, prefix+".extra_headers", override.ExtraHeaders); err != nil {
			return err
		}
	}
	return nil
}

func validateErrorMapping(file string, rules []ErrorMappingRule) error {
	for i, rule := range rules {
		prefix := fmt.Sprintf("error_mapping[%d]", i)
		if !rule.ErrorType.IsValid() {
			return newFieldError(file, prefix+".error_type", "invalid error_type %q", rule.ErrorType)
		}
		if rule.HTTPStatus != 0 && (rule.HTTPStatus < 100 || rule.HTTPStatus > 599) {
			return newFieldError(
				file,
				prefix+".http_status",
				"invalid HTTP status %d: must be between 100 and 599",
				rule.HTTPStatus,
			)
		}
		if rule.Code != "" && (rule.Code != strings.TrimSpace(rule.Code) || hasControl(rule.Code)) {
			return newFieldError(file, prefix+".code", "must be non-empty without control characters")
		}
		if hasControl(rule.MessageContains) {
			return newFieldError(file, prefix+".message_contains", "must not contain control characters")
		}
		if rule.HTTPStatus == 0 && rule.Code == "" && rule.MessageContains == "" {
			return newFieldError(
				file,
				prefix,
				"must set at least one of http_status, code, or message_contains",
			)
		}
	}
	return nil
}

func validateCapabilities(file string, capabilities Capabilities) error {
	values := []bool{
		capabilities.Chat,
		capabilities.Streaming,
		capabilities.Tools,
		capabilities.StructuredOutput,
		capabilities.Reasoning,
		capabilities.Vision,
		capabilities.AudioInput,
		capabilities.VideoInput,
		capabilities.ImageOutput,
		capabilities.Search,
		capabilities.Embeddings,
		capabilities.ImageGeneration,
		capabilities.VideoGeneration,
		capabilities.MusicGeneration,
		capabilities.TTS,
		capabilities.STT,
		capabilities.Realtime,
		capabilities.Decisions,
	}
	anyEnabled := false
	for _, enabled := range values {
		if enabled {
			anyEnabled = true
			break
		}
	}
	if !anyEnabled {
		return newFieldError(file, "capabilities", "at least one capability must be true")
	}
	if capabilities.Streaming && !capabilities.Chat {
		return newFieldError(file, "capabilities.streaming", "requires capabilities.chat to be true")
	}
	return nil
}

func validateURL(file, key, raw string) error {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return newFieldError(file, key, "must be a non-empty absolute URL without surrounding whitespace")
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return newFieldError(file, key, "URL must not contain whitespace or control characters")
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return newFieldError(file, key, "invalid URL %q: %v", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return newFieldError(file, key, "invalid URL %q: scheme must be http or https", raw)
	}
	if parsed.Host == "" || parsed.Hostname() == "" {
		return newFieldError(file, key, "invalid URL %q: host is required", raw)
	}
	if parsed.User != nil {
		return newFieldError(file, key, "invalid URL %q: userinfo is not allowed", raw)
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.Contains(raw, "#") {
		return newFieldError(file, key, "invalid URL %q: query and fragment are not allowed", raw)
	}
	return nil
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
