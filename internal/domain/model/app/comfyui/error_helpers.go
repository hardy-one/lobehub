package comfyui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func isSDKErrorObject(object map[string]any, name, typ, message string) bool {
	sdkNames := map[string]struct{}{
		"CallWrapperError":          {},
		"WentMissingError":          {},
		"FailedCacheError":          {},
		"EnqueueFailedError":        {},
		"DisconnectedError":         {},
		"ExecutionFailedError":      {},
		"CustomEventError":          {},
		"ExecutionInterruptedError": {},
		"MissingNodeError":          {},
	}
	for _, candidate := range []string{name, typ, asStringOrEmpty(object["name"]), asStringOrEmpty(object["type"])} {
		if _, ok := sdkNames[candidate]; ok {
			return true
		}
	}
	lower := strings.ToLower(message)
	for _, pattern := range []string{
		"sdk error:",
		"call wrapper",
		"execution interrupted",
		"missing node type",
		"invalid model configuration",
		"workflow validation failed",
		"sdk timeout",
		"sdk configuration error",
	} {
		if strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

func isNetworkError(lowerMessage, code string, cause error) bool {
	if cause != nil {
		if errors.Is(cause, context.DeadlineExceeded) {
			return true
		}
		var netErr net.Error
		if errors.As(cause, &netErr) {
			return true
		}
		var urlErr *url.Error
		if errors.As(cause, &urlErr) {
			return true
		}
	}
	for _, pattern := range []string{
		"fetch failed",
		"econnrefused",
		"enotfound",
		"etimedout",
		"network error",
		"connection refused",
		"connection timeout",
		"connection reset",
		"no such host",
		"i/o timeout",
		"context deadline exceeded",
		"deadline exceeded",
		"timed out",
		"websocket",
		"ws connection",
		"connection lost to comfyui server",
	} {
		if strings.Contains(lowerMessage, pattern) {
			return true
		}
	}
	switch strings.ToUpper(code) {
	case "ECONNREFUSED", "ENOTFOUND", "ETIMEDOUT",
		"WS_CONNECTION_FAILED", "WS_TIMEOUT", "WS_HANDSHAKE_FAILED":
		return true
	}
	return false
}

func hasWorkflowSignal(payload *extractedError, lowerMessage string) bool {
	if payload.nodeID != "" || payload.nodeType != "" || len(payload.nodeErrors) > 0 {
		return true
	}
	if payload.typ == "workflow_error" {
		return true
	}
	for _, pattern := range []string{
		"node",
		"workflow",
		"execution",
		"prompt",
		"queue",
		"invalid input",
		"missing required",
		"node execution failed",
		"workflow validation",
	} {
		if strings.Contains(lowerMessage, pattern) {
			return true
		}
	}
	return false
}

func isModelError(lowerMessage, code, originalMessage string) bool {
	if strings.EqualFold(code, "MODEL_NOT_FOUND") {
		return true
	}
	for _, pattern := range []string{
		"model not found",
		"checkpoint not found",
		"model file not found",
		"ckpt_name",
		"no models available",
		"safetensors",
		".ckpt",
		".pt",
		".pth",
	} {
		if strings.Contains(lowerMessage, pattern) {
			return true
		}
	}
	_, _, ok := ExtractMissingFileInfo(originalMessage)
	return ok
}

func hasContentPolicySignal(values map[string]any) bool {
	var builder strings.Builder
	collectStrings(values, &builder)
	lower := strings.ToLower(builder.String())
	for _, pattern := range []string{
		"content policy",
		"content_policy",
		"content filter",
		"content_filter",
		"policy violation",
		"safety filter",
		"safety_policy",
		"blocked by safety",
		"inappropriate content",
		"prohibited content",
		"moderation",
		"nsfw",
	} {
		if strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

func collectStrings(value any, builder *strings.Builder) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		builder.WriteString(typed)
		builder.WriteByte(' ')
	case map[string]any:
		for _, key := range sortedAnyMapKeys(typed) {
			collectStrings(typed[key], builder)
		}
	case []any:
		for _, item := range typed {
			collectStrings(item, builder)
		}
	case []string:
		for _, item := range typed {
			builder.WriteString(item)
			builder.WriteByte(' ')
		}
	default:
		builder.WriteString(fmt.Sprint(typed))
		builder.WriteByte(' ')
	}
}

func findExecutionMessageDetail(object map[string]any) (map[string]any, string) {
	statusMap, ok := asMap(object["status"])
	if !ok {
		statusMap = object
	}
	for _, event := range []string{"execution_error", "execution_interrupted"} {
		if detail, ok := findHistoryMessageDetail(statusMap, event); ok {
			return detail, event
		}
	}
	return nil, ""
}

func findHistoryMessageDetail(object map[string]any, event string) (map[string]any, bool) {
	messages, ok := asSlice(object["messages"])
	if !ok {
		return nil, false
	}
	for _, rawMessage := range messages {
		pair, ok := asSlice(rawMessage)
		if !ok || len(pair) < 2 {
			continue
		}
		name, _ := asString(pair[0])
		if name != event {
			continue
		}
		detail, ok := asMap(pair[1])
		if !ok {
			continue
		}
		return detail, true
	}
	return nil, false
}

func (h *ErrorHandler) sanitizeText(text string) string {
	if text == "" {
		return text
	}
	secrets := make([]string, 0, len(h.secrets))
	if h != nil {
		secrets = append(secrets, h.secrets...)
	}
	text = redactTextValues(text, secrets...)
	text = authorizationPattern.ReplaceAllString(text, "${1}[REDACTED]")
	text = headerSecretPattern.ReplaceAllString(text, "${1}[REDACTED]")
	return text
}

func (h *ErrorHandler) sanitizeDetails(details map[string]any) map[string]any {
	if details == nil {
		return nil
	}
	sanitized := sanitizeAnyValue(details, h.sanitizeText)
	out, _ := sanitized.(map[string]any)
	return out
}

func (h *ErrorHandler) sanitizeNodeErrors(nodeErrors map[string]NodeErrorInfo) map[string]NodeErrorInfo {
	if len(nodeErrors) == 0 {
		return nil
	}
	sanitized, _ := sanitizeAnyValue(nodeErrors, h.sanitizeText).(map[string]NodeErrorInfo)
	return sanitized
}

func sanitizeAnyValue(value any, sanitize func(string) string) any {
	switch typed := value.(type) {
	case string:
		return sanitize(typed)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = sanitizeAnyValue(item, sanitize)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(typed))
		for key, item := range typed {
			out[key] = sanitize(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = sanitizeAnyValue(item, sanitize)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		for i, item := range typed {
			out[i] = sanitize(item)
		}
		return out
	case NodeErrorInfo:
		out := typed
		if typed.Errors != nil {
			out.Errors = make([]NodeValidationFailure, len(typed.Errors))
			for i, failure := range typed.Errors {
				var extraInfo map[string]any
				if failure.ExtraInfo != nil {
					extraInfo, _ = sanitizeAnyValue(failure.ExtraInfo, sanitize).(map[string]any)
				}
				out.Errors[i] = NodeValidationFailure{
					Type:      sanitize(failure.Type),
					Message:   sanitize(failure.Message),
					Details:   sanitize(failure.Details),
					ExtraInfo: extraInfo,
				}
			}
		}
		return out
	case map[string]NodeErrorInfo:
		out := make(map[string]NodeErrorInfo, len(typed))
		for key, item := range typed {
			out[key] = sanitizeAnyValue(item, sanitize).(NodeErrorInfo)
		}
		return out
	default:
		return value
	}
}

func sanitizeStrings(values []string, sanitize func(string) string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = sanitize(value)
	}
	return out
}

type sanitizedCauseError struct {
	message string
	cause   error
}

func (e *sanitizedCauseError) Error() string { return e.message }

func (e *sanitizedCauseError) Unwrap() error { return e.cause }

func isNonComfyJSONError(typ string, details map[string]any) bool {
	if typ != "SyntaxError" {
		return false
	}
	if details == nil {
		return false
	}
	_, ok := details["syntaxError"]
	return ok
}

func messagesBlank(message string) bool {
	return strings.TrimSpace(message) == "" || message == "Unknown error occurred" ||
		message == "Unknown error"
}

func isJSONSyntaxError(err error) (*json.SyntaxError, bool) {
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return syntaxErr, true
	}
	return nil, false
}

func asMap(value any) (map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	if typed, ok := value.(map[string]any); ok {
		return typed, true
	}
	if typed, ok := value.(map[string]string); ok {
		converted := make(map[string]any, len(typed))
		for key, item := range typed {
			converted[key] = item
		}
		return converted, true
	}
	return nil, false
}

func asSlice(value any) ([]any, bool) {
	if value == nil {
		return nil, false
	}
	if typed, ok := value.([]any); ok {
		return typed, true
	}
	if typed, ok := value.([]string); ok {
		converted := make([]any, len(typed))
		for i, item := range typed {
			converted[i] = item
		}
		return converted, true
	}
	return nil, false
}

func asString(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	typed, ok := value.(string)
	return typed, ok
}

func asStringOrEmpty(value any) string {
	typed, _ := asString(value)
	return typed
}

func asStringAny(value any) string {
	text, ok := asString(value)
	if ok {
		return text
	}
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func asInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		if typed == float64(int64(typed)) {
			return int(typed), true
		}
		return 0, false
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	default:
		return 0, false
	}
}

func nestedValue(object map[string]any, path ...string) any {
	var current any = object
	for _, key := range path {
		currentMap, ok := asMap(current)
		if !ok {
			return nil
		}
		current, ok = currentMap[key]
		if !ok {
			return nil
		}
	}
	return current
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func toStringSlice(value any) []string {
	items, ok := asSlice(value)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := asString(item); ok && text != "" {
			out = append(out, text)
		}
	}
	return out
}

func sortedAnyMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sortStrings(keys)
	return keys
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
