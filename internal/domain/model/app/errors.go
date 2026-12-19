package app

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// ErrorKind is the stable classification of a runtime failure.
type ErrorKind string

const (
	// ErrorKindInvalidInput reports invalid caller input such as a missing
	// provider/model, bad API mode, or malformed extra header.
	ErrorKindInvalidInput ErrorKind = "invalid_input"
	// ErrorKindUnknownProvider reports a provider ID missing from the registry.
	ErrorKindUnknownProvider ErrorKind = "unknown_provider"
	// ErrorKindUnsupportedProtocol reports an invalid protocol, an adapter-only
	// manifest, or a protocol the manifest does not support.
	ErrorKindUnsupportedProtocol ErrorKind = "unsupported_protocol"
	// ErrorKindUnsupportedCredentials reports an auth scheme the runtime does
	// not implement yet (aws_sigv4, google_vertex, github_token).
	ErrorKindUnsupportedCredentials ErrorKind = "unsupported_credentials"
	// ErrorKindQuotaExceeded reports a QuotaChecker rejection.
	ErrorKindQuotaExceeded ErrorKind = "quota_exceeded"
	// ErrorKindCredentialsMissing reports that a credential-requiring auth
	// scheme resolved no API key.
	ErrorKindCredentialsMissing ErrorKind = "credentials_missing"
	// ErrorKindCredentialsInvalid reports a credential resolver or keyVaults
	// decryption failure.
	ErrorKindCredentialsInvalid ErrorKind = "credentials_invalid"
	// ErrorKindSSRFBlocked reports an SSRF policy rejection before any request
	// is sent.
	ErrorKindSSRFBlocked ErrorKind = "ssrf_blocked"
	// ErrorKindRateLimited reports a RateLimiter rejection before any request
	// is sent.
	ErrorKindRateLimited ErrorKind = "rate_limited"
	// ErrorKindUpstreamHTTP reports a non-2xx provider HTTP response. StatusCode,
	// Category, raw error fields, and normalized ErrorType are all preserved.
	ErrorKindUpstreamHTTP ErrorKind = "upstream_http"
	// ErrorKindUpstreamStream reports an in-stream provider error or a stream
	// decoding failure.
	ErrorKindUpstreamStream ErrorKind = "upstream_stream"
	// ErrorKindUpstreamNetwork reports a transport failure before a response was
	// received.
	ErrorKindUpstreamNetwork ErrorKind = "upstream_network"
	// ErrorKindCanceled reports context cancellation or deadline expiry.
	ErrorKindCanceled ErrorKind = "canceled"

	// ErrorKindImageUnsupported reports a provider or model that cannot serve
	// image generation through the generic OpenAI-compatible runtime: missing
	// manifest capability, a non-OpenAI-compatible protocol, or a provider
	// whose baseline image path is a dedicated override not implemented here.
	ErrorKindImageUnsupported ErrorKind = "image_unsupported"
	// ErrorKindImageReferenceBlocked reports a reference image URL rejected by
	// the SSRF policy before any download is attempted.
	ErrorKindImageReferenceBlocked ErrorKind = "image_reference_blocked"
	// ErrorKindImageReferenceFailed reports a reference image that could not
	// be parsed, downloaded, or validated (size, content type, HTTP status).
	ErrorKindImageReferenceFailed ErrorKind = "image_reference_failed"
	// ErrorKindImageResponseInvalid reports a 2xx image response with a
	// malformed or incomplete payload (missing data, no b64_json/url, bad JSON).
	ErrorKindImageResponseInvalid ErrorKind = "image_response_invalid"
	// ErrorKindUpstreamBiz reports a 2xx response carrying a provider business
	// error envelope instead of an image result.
	ErrorKindUpstreamBiz ErrorKind = "upstream_biz"
	// ErrorKindSpeechUnsupported reports a provider or model that cannot serve
	// speech (TTS or ASR) through the generic OpenAI-compatible runtime: missing
	// manifest capability, non-OpenAI protocol, adapter-only provider, or a
	// provider whose baseline speech path is a dedicated override not
	// implemented here.
	ErrorKindSpeechUnsupported ErrorKind = "speech_unsupported"
	// ErrorKindSpeechResponseInvalid reports a 2xx speech response with a
	// malformed, empty, or incomplete payload (empty audio body, malformed SSE
	// or JSON, missing audio/done/text/usage shape).
	ErrorKindSpeechResponseInvalid ErrorKind = "speech_response_invalid"
	// ErrorKindAudioReferenceBlocked reports an ASR audio source URL rejected
	// by the SSRF policy before any download is attempted.
	ErrorKindAudioReferenceBlocked ErrorKind = "audio_reference_blocked"
	// ErrorKindAudioReferenceFailed reports an ASR audio source that could not
	// be parsed, downloaded, or validated (size, content type, HTTP status).
	ErrorKindAudioReferenceFailed ErrorKind = "audio_reference_failed"
	// ErrorKindMusicUnsupported reports a provider or runtime path that cannot
	// serve music generation through the fal music runtime.
	ErrorKindMusicUnsupported ErrorKind = "music_unsupported"
	// ErrorKindMusicResponseInvalid reports a 2xx music response with a
	// malformed, incomplete, or missing payload (bad JSON, missing request id,
	// oversized body).
	ErrorKindMusicResponseInvalid ErrorKind = "music_response_invalid"
	// ErrorKindVideoUnsupported reports a provider or model that cannot serve
	// video generation through the generic OpenAI-compatible runtime: missing
	// manifest capability, non-OpenAI protocol, adapter-only provider, or a
	// provider whose baseline video path is a dedicated override not
	// implemented here.
	ErrorKindVideoUnsupported ErrorKind = "video_unsupported"
	// ErrorKindVideoResponseInvalid reports a 2xx video response with a
	// malformed or incomplete payload (malformed JSON, missing id/status,
	// invalid usage, or a response body beyond the configured limit).
	ErrorKindVideoResponseInvalid ErrorKind = "video_response_invalid"
)

// Error is the typed error returned by the model runtime. Secret values are
// redacted before they enter Message, Body, or Err.
type Error struct {
	Kind     ErrorKind
	Message  string
	Provider string
	Model    string
	Protocol providers.Protocol

	AuthScheme providers.AuthScheme

	StatusCode   int
	Category     protocol.ErrorCategory
	Code         string
	UpstreamType string
	ErrorType    providers.ErrorType
	RequestID    string
	// TaskID carries the asynchronous provider task id for music polling
	// failures (baseline error payload `taskId`).
	TaskID string
	// ProviderReason and ReasonCode carry the Google image diagnostic context
	// from the baseline ProviderContentPolicyViolation / ProviderNoImageGenerated
	// error payloads.
	ProviderReason string
	ReasonCode     string
	Body           []byte

	Err error
}

// Error implements error without echoing unwrapped causes.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}

	var b strings.Builder
	b.WriteString("model runtime: ")
	b.WriteString(string(e.Kind))
	if e.Provider != "" {
		b.WriteString(" provider=")
		b.WriteString(e.Provider)
	}
	if e.Model != "" {
		b.WriteString(" model=")
		b.WriteString(e.Model)
	}
	if e.Protocol != "" {
		b.WriteString(" protocol=")
		b.WriteString(string(e.Protocol))
	}
	if e.AuthScheme != "" {
		b.WriteString(" auth_scheme=")
		b.WriteString(string(e.AuthScheme))
	}
	if e.StatusCode != 0 {
		fmt.Fprintf(&b, " status=%d", e.StatusCode)
	}
	if e.ErrorType != "" {
		b.WriteString(" error_type=")
		b.WriteString(string(e.ErrorType))
	}
	if e.Code != "" {
		b.WriteString(" code=")
		b.WriteString(e.Code)
	}
	if e.TaskID != "" {
		b.WriteString(" task_id=")
		b.WriteString(e.TaskID)
	}
	if e.UpstreamType != "" {
		b.WriteString(" upstream_type=")
		b.WriteString(e.UpstreamType)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	return b.String()
}

// Unwrap returns the sanitized underlying cause when one was retained.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// AsError extracts a typed runtime error from err.
func AsError(err error) (*Error, bool) {
	var typed *Error
	if errors.As(err, &typed) {
		return typed, true
	}
	return nil, false
}

// IsKind reports whether err is a typed runtime error of kind.
func IsKind(err error, kind ErrorKind) bool {
	typed, ok := AsError(err)
	return ok && typed.Kind == kind
}

type sanitizedError struct {
	msg string
}

func (e *sanitizedError) Error() string { return e.msg }

func redactText(text string, secrets ...string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	filtered := make([]string, 0, len(secrets))
	seen := make(map[string]struct{}, len(secrets))
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if _, ok := seen[secret]; ok {
			continue
		}
		seen[secret] = struct{}{}
		filtered = append(filtered, secret)
	}
	if len(filtered) == 0 {
		return text
	}
	sort.Slice(filtered, func(i, j int) bool {
		return len(filtered[i]) > len(filtered[j])
	})
	for _, secret := range filtered {
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
	}
	return text
}

func redactBytes(data []byte, secrets ...string) []byte {
	if len(data) == 0 || len(secrets) == 0 {
		return append([]byte(nil), data...)
	}
	text := redactText(string(data), secrets...)
	return []byte(text)
}

func sanitizedCause(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	redacted := redactText(text, secrets...)
	if redacted == text {
		return err
	}
	return &sanitizedError{msg: redacted}
}

func redactProtocolError(err *protocol.Error, secrets ...string) *protocol.Error {
	if err == nil {
		return nil
	}
	out := *err
	out.Message = redactText(out.Message, secrets...)
	out.Code = redactText(out.Code, secrets...)
	out.Type = redactText(out.Type, secrets...)
	out.Param = redactText(out.Param, secrets...)
	if len(out.Body) > 0 {
		out.Body = redactBytes(out.Body, secrets...)
	}
	return &out
}
