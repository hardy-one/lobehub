package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const maxErrorBodyBytes = 1 << 20

type apiErrorEnvelope struct {
	Error   json.RawMessage `json:"error"`
	Message string          `json:"message"`
	Reason  string          `json:"reason"`
	Type    string          `json:"type"`
	Status  string          `json:"status"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

type apiErrorObject struct {
	Message string          `json:"message"`
	Reason  string          `json:"reason"`
	Type    string          `json:"type"`
	Status  string          `json:"status"`
	Code    json.RawMessage `json:"code"`
	Param   string          `json:"param"`
}

// DecodeHTTPError maps a non-2xx provider response to a normalized Error. The
// caller remains responsible for closing resp.Body.
func DecodeHTTPError(resp *http.Response) *Error {
	if resp == nil {
		return &Error{
			Category: ErrorCategoryProtocol,
			Message:  "nil HTTP response",
		}
	}

	var body []byte
	if resp.Body != nil {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	}

	message, typ, code, param := decodeErrorPayload(body)
	status := resp.StatusCode
	if message == "" {
		switch {
		case resp.Status != "":
			message = resp.Status
		case status != 0:
			message = http.StatusText(status)
		default:
			message = "provider returned an HTTP error"
		}
	}

	normalized := &Error{
		Category:   classifyError(status, code, typ, message),
		StatusCode: status,
		Code:       code,
		Type:       typ,
		Message:    message,
		Param:      param,
		RequestID:  headerValue(resp.Header, "x-request-id", "openai-request-id"),
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && json.Valid(trimmed) {
		normalized.Body = append(json.RawMessage(nil), trimmed...)
	}
	return normalized
}

// NewStreamError builds a normalized error reported inside an HTTP 200 stream.
// Known provider codes are classified; otherwise the category is
// ErrorCategoryStream.
func NewStreamError(code, typ, message string) *Error {
	if message == "" {
		message = "provider reported an error mid-stream"
	}
	category := classifyError(0, code, typ, message)
	if category == ErrorCategoryUnknown {
		category = ErrorCategoryStream
	}
	return &Error{
		Category: category,
		Code:     code,
		Type:     typ,
		Message:  message,
	}
}

// DecodeResponse maps non-2xx HTTP responses to Error and decodes successful
// bodies with decoder. The caller remains responsible for closing resp.Body.
func DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	decoder Decoder,
	emit EmitFunc,
) error {
	if resp == nil {
		return &Error{
			Category: ErrorCategoryProtocol,
			Message:  "nil HTTP response",
		}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return DecodeHTTPError(resp)
	}
	if resp.Body == nil {
		return &Error{
			Category: ErrorCategoryProtocol,
			Message:  "HTTP response has no body",
		}
	}
	return decoder.Decode(ctx, resp.Body, emit)
}

func decodeErrorPayload(body []byte) (message, typ, code, param string) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return "", "", "", ""
	}

	var envelope apiErrorEnvelope
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return rawBodyMessage(trimmed), "", "", ""
	}

	nested := bytes.TrimSpace(envelope.Error)
	if len(nested) > 0 && !bytes.Equal(nested, []byte("null")) {
		switch nested[0] {
		case '{':
			var object apiErrorObject
			if err := json.Unmarshal(nested, &object); err == nil {
				message = firstNonEmpty(object.Message, object.Reason)
				typ = firstNonEmpty(object.Type, object.Status)
				code = rawJSONString(object.Code)
				param = object.Param
			}
		case '"':
			var text string
			if err := json.Unmarshal(nested, &text); err == nil {
				message = text
			}
		default:
			message = string(nested)
		}
	}

	message = firstNonEmpty(message, envelope.Message, envelope.Reason)
	typ = firstNonEmpty(typ, envelope.Type, envelope.Status)
	code = firstNonEmpty(code, rawJSONString(envelope.Code))
	param = firstNonEmpty(param, envelope.Param)
	return message, typ, code, param
}

func rawBodyMessage(body []byte) string {
	const limit = 512
	text := string(bytes.TrimSpace(body))
	if len(text) > limit {
		return text[:limit]
	}
	return text
}

func rawJSONString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err == nil {
		return text
	}
	return string(trimmed)
}

func classifyError(status int, code, typ, message string) ErrorCategory {
	haystack := strings.ToLower(strings.Join([]string{code, typ, message}, " "))

	switch {
	case containsAny(
		haystack,
		"insufficient_quota",
		"insufficient balance",
		"quota exceeded",
		"exceeded your current quota",
		"credit balance",
		"insufficient_credit",
		"billing_error",
	):
		return ErrorCategoryQuota
	case status == http.StatusUnauthorized,
		containsAny(
			haystack,
			"invalid_api_key",
			"api_key_invalid",
			"incorrect api key",
			"api key not valid",
			"authentication",
			"unauthenticated",
		):
		return ErrorCategoryAuthentication
	case status == http.StatusForbidden,
		containsAny(haystack, "permission_denied", "permission_error"):
		return ErrorCategoryPermission
	case status == http.StatusNotFound,
		containsAny(haystack, "model_not_found", "not_found"):
		return ErrorCategoryNotFound
	case status == http.StatusRequestEntityTooLarge,
		containsAny(haystack, "request_too_large", "payload too large"):
		return ErrorCategoryRequestTooLarge
	case containsAny(haystack,
		"context_length_exceeded",
		"maximum context length",
		"context length exceeded",
		"string_above_max_length",
		"prompt is too long",
		"input is too long",
		"exceeds the context window",
		"context window exceeds",
	):
		return ErrorCategoryContextLength
	case containsAny(
		haystack,
		"content_filter",
		"content policy",
		"content_policy",
		"prohibited_content",
		"recitation",
		"blocklist",
		"spii",
	):
		return ErrorCategoryContentFilter
	case status == http.StatusTooManyRequests,
		containsAny(haystack, "rate_limit", "too many requests", "resource_exhausted"):
		return ErrorCategoryRateLimit
	case status >= http.StatusInternalServerError,
		containsAny(
			haystack,
			"server_error",
			"api_error",
			"internal",
			"bad gateway",
			"service unavailable",
			"unavailable",
			"deadline_exceeded",
			"overloaded",
		):
		return ErrorCategoryServer
	// HTTP 4xx errors are invalid requests. In-stream errors arrive with
	// status 0 via NewStreamError and must keep their ErrorCategoryStream
	// fallback unless a provider code above matched.
	case status >= http.StatusBadRequest:
		return ErrorCategoryInvalidRequest
	default:
		return ErrorCategoryUnknown
	}
}

func containsAny(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func headerValue(header http.Header, names ...string) string {
	for key, values := range header {
		for _, name := range names {
			if strings.EqualFold(key, name) && len(values) > 0 {
				return values[0]
			}
		}
	}
	return ""
}
