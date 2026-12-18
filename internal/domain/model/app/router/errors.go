package router

import (
	"context"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// ErrorKind is the stable classification of a RouterRuntime failure.
type ErrorKind string

const (
	ErrorKindInvalidConfiguration   ErrorKind = "invalid_configuration"
	ErrorKindInvalidRequest         ErrorKind = "invalid_request"
	ErrorKindNoAvailableProvider    ErrorKind = "no_available_provider"
	ErrorKindRouteUnavailable       ErrorKind = "route_unavailable"
	ErrorKindRouteResolution        ErrorKind = "route_resolution"
	ErrorKindModelResolution        ErrorKind = "model_resolution"
	ErrorKindNoEligibleOption       ErrorKind = "no_eligible_option"
	ErrorKindCapabilityNotSupported ErrorKind = "capability_not_supported"
	ErrorKindEmptyCompletion        ErrorKind = "empty_completion"
	ErrorKindModelRefusal           ErrorKind = "model_refusal"
	ErrorKindStreamInterrupted      ErrorKind = "stream_interrupted"
	ErrorKindAllAttemptsFailed      ErrorKind = "all_attempts_failed"
	ErrorKindCanceled               ErrorKind = "canceled"
)

// Error is the typed error returned by RouterRuntime. Attempts contains every
// attempt started for the request so callers can audit routing decisions even
// when all attempts failed.
type Error struct {
	Kind      ErrorKind
	Message   string
	Model     string
	RouterID  string
	ChannelID string
	Attempts  []AttemptRecord
	Err       error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	b.WriteString("model router: ")
	b.WriteString(string(e.Kind))
	if e.Model != "" {
		b.WriteString(" model=")
		b.WriteString(e.Model)
	}
	if e.RouterID != "" {
		b.WriteString(" router=")
		b.WriteString(e.RouterID)
	}
	if e.ChannelID != "" {
		b.WriteString(" channel=")
		b.WriteString(e.ChannelID)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if e.Err != nil {
		b.WriteString(": ")
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

// Unwrap returns the retained cause, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AsError extracts a router error from err.
func AsError(err error) (*Error, bool) {
	var typed *Error
	if errors.As(err, &typed) {
		return typed, true
	}
	return nil, false
}

// IsKind reports whether err is a router error of kind.
func IsKind(err error, kind ErrorKind) bool {
	typed, ok := AsError(err)
	return ok && typed.Kind == kind
}

// IsNonRetryable reports whether err should stop fallback immediately and,
// when applicable, returns the baseline nonRetryableReason ("imageDecode").
func IsNonRetryable(err error) (bool, string) {
	return classifyAttemptError(err)
}

var fallbackStatusCodes = map[int]struct{}{
	401: {},
	403: {},
	404: {},
	408: {},
	409: {},
	423: {},
	425: {},
	429: {},
}

var fallbackErrorCodes = map[string]struct{}{
	"accountdeactivated":    {},
	"deploymentnotfound":    {},
	"invalid_api_key":       {},
	"invalidapikey":         {},
	"invalidproviderapikey": {},
	"insufficient_quota":    {},
	"model_not_found":       {},
	"quota_exceeded":        {},
	"rate_limit_exceeded":   {},
}

var terminalErrorCodes = map[string]struct{}{
	"context_length_exceeded":      {},
	"invalid_request_error":        {},
	"invalid_schema":               {},
	"invalid_type":                 {},
	"invalid_value":                {},
	"json_schema_validation_error": {},
	"string_above_max_length":      {},
}

var fallbackMessagePatterns = []string{
	"api key",
	"billing",
	"capacity",
	"deploymentnotfound",
	"forbidden",
	"insufficient quota",
	"invalid api key",
	"invalidapikey",
	"invalidproviderapikey",
	"model not found",
	"overloaded",
	"permission denied",
	"quota",
	"rate limit",
	"temporarily unavailable",
	"timeout",
	"timed out",
	"too many requests",
	"unauthorized",
}

var imageDecodingMessagePatterns = []string{
	"failed to decode image data",
	"unable to process input image",
}

var terminalMessagePatterns = []string{
	"assistant message prefill",
	"conversation must end with a user message",
	"context length exceeded",
	"context_length_exceeded",
	"does not support parameter",
	"expected a string",
	"failed to decode image data",
	"unable to process input image",
	"input is too long",
	"input tokens exceed",
	"invalid input",
	"invalid request",
	"invalid schema",
	"invalid schema for response_format",
	"invalid type for",
	"maximum allowed number of input tokens",
	"maximum context length",
	"maximum input length",
	"messages with role",
	"missing required parameter",
	"prompt is too long",
	"request body too large",
	"request too large for model",
	"response_format",
	"schema validation error",
	"string_above_max_length",
	"tool_choice",
	"tool_calls",
	"too many input tokens",
	"unsupported parameter",
	"unrecognized request argument",
}

// classifyAttemptError ports the baseline routeFallback.ts decision order:
// explicit error type, content filter, fallback HTTP status, fallback error
// code, terminal error code, fallback message pattern, terminal message
// pattern, then fallback allowed by default.
func classifyAttemptError(err error) (bool, string) {
	if err == nil {
		return false, ""
	}

	var appErr *app.Error
	hasAppErr := errors.As(err, &appErr)
	if hasAppErr {
		if stop, reason, decided := classifyAppError(appErr); decided {
			return stop, reason
		}
	}

	stringsToCheck := collectErrorStrings(err, appErr)
	normalized := make([]string, 0, len(stringsToCheck))
	for _, value := range stringsToCheck {
		trimmed := strings.ToLower(strings.TrimSpace(value))
		if trimmed != "" {
			normalized = append(normalized, trimmed)
		}
	}

	if hasAppErr && appErr.StatusCode != 0 {
		if _, ok := fallbackStatusCodes[appErr.StatusCode]; ok {
			return false, ""
		}
	}

	for _, value := range normalized {
		if _, ok := fallbackErrorCodes[value]; ok {
			return false, ""
		}
	}
	for _, value := range normalized {
		if _, ok := terminalErrorCodes[value]; ok {
			return true, ""
		}
	}

	combined := strings.Join(normalized, "\n")
	for _, pattern := range fallbackMessagePatterns {
		if strings.Contains(combined, pattern) {
			return false, ""
		}
	}
	for _, pattern := range terminalMessagePatterns {
		if strings.Contains(combined, pattern) {
			reason := ""
			for _, imagePattern := range imageDecodingMessagePatterns {
				if strings.Contains(combined, imagePattern) {
					reason = "imageDecode"
					break
				}
			}
			return true, reason
		}
	}
	return false, ""
}

func classifyAppError(appErr *app.Error) (stop bool, reason string, decided bool) {
	if appErr == nil {
		return false, "", false
	}
	switch appErr.Kind {
	case app.ErrorKindCanceled,
		app.ErrorKindInvalidInput,
		app.ErrorKindUnknownProvider,
		app.ErrorKindUnsupportedProtocol,
		app.ErrorKindUnsupportedCredentials,
		app.ErrorKindSSRFBlocked:
		return true, "", true
	}

	switch appErr.ErrorType {
	case providers.ErrorContextWindowExceeded,
		providers.ErrorRequestBodyTooLarge,
		providers.ErrorInputFileTooLarge,
		providers.ErrorInvalidOllamaArgs:
		return true, "", true
	case providers.ErrorInvalidAPIKey,
		providers.ErrorInvalidGitHubToken,
		providers.ErrorInvalidGitHubCopilotToken,
		providers.ErrorInvalidBedrockCredentials,
		providers.ErrorInvalidVertexCredentials,
		providers.ErrorPermissionDenied,
		providers.ErrorLocationNotSupported,
		providers.ErrorRateLimitExceeded,
		providers.ErrorInsufficientQuota,
		providers.ErrorModelNotFound,
		providers.ErrorProviderNetwork,
		providers.ErrorOllamaServiceUnavailable,
		providers.ErrorStreamChunk:
		return false, "", true
	}

	switch strings.ToLower(strings.TrimSpace(appErr.Code)) {
	case "content_filter", "content_policy_violation":
		return true, "", true
	}
	switch strings.ToLower(strings.TrimSpace(appErr.UpstreamType)) {
	case "content_filter", "content_policy_violation":
		return true, "", true
	}
	if appErr.Category == protocol.ErrorCategoryContentFilter {
		return true, "", true
	}
	return false, "", false
}

func collectErrorStrings(err error, appErr *app.Error) []string {
	values := []string{err.Error()}
	if appErr == nil {
		var protocolErr *protocol.Error
		if errors.As(err, &protocolErr) && protocolErr != nil {
			values = append(values,
				string(protocolErr.Category),
				protocolErr.Code,
				protocolErr.Type,
				protocolErr.Message,
				string(protocolErr.Body),
			)
		}
		return values
	}
	values = append(values,
		string(appErr.Kind),
		appErr.Message,
		appErr.Code,
		appErr.UpstreamType,
		string(appErr.ErrorType),
		string(appErr.Category),
		string(appErr.Body),
	)
	return values
}

func newConfigError(message string, err error) *Error {
	return &Error{Kind: ErrorKindInvalidConfiguration, Message: message, Err: err}
}

func newRequestError(message string, modelID string) *Error {
	return &Error{Kind: ErrorKindInvalidRequest, Message: message, Model: modelID}
}

func newCanceledError(cause error, modelID string, attempts []AttemptRecord) *Error {
	message := "request canceled"
	if errors.Is(cause, context.DeadlineExceeded) {
		message = "request deadline exceeded"
	}
	return &Error{
		Kind:     ErrorKindCanceled,
		Message:  message,
		Model:    modelID,
		Attempts: cloneAttempts(attempts),
		Err:      cause,
	}
}
