package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// InboundWebhookPayloadResult is the pure per-kind payload validation result
// mirroring the baseline generic/mcp_events delivery parsers. Status 0 means
// the delivery was accepted and Event is populated; a non-zero Status is the
// response status for an ignored/rejected envelope (with caller-safe Error or
// Response). HTTP receiver wiring and signature verification are out of scope.
type InboundWebhookPayloadResult struct {
	Status   int
	Error    string
	Response map[string]any
	Event    map[string]any
}

// GenericDeliveryInput is one generic webhook payload before any I/O.
type GenericDeliveryInput struct {
	Body        string
	ContentType string
	Headers     map[string]string
	Query       map[string][]string
	Test        bool
	Now         time.Time
}

const maxGenericEventIDLength = 200

var (
	webhookSensitiveHeader = regexp.MustCompile(`(?i)auth|token|signature|secret|key|cookie|forwarded|session|csrf|(^|-)ip(-|$)`)
	webhookInfraHeader     = regexp.MustCompile(`(?i)^x-(vercel|amz|middleware|nextjs|real|cloud|cf|envoy|b3|datadog|request-start)`)
	webhookReservedQuery   = map[string]struct{}{"thread": {}, "key": {}}
)

func parseGenericBody(body, contentType string) (value any, status int, errorMessage string) {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(mediaType, "multipart/") {
		return nil, 415, "File uploads are not supported; send JSON, a form or text"
	}
	if strings.TrimSpace(body) == "" {
		return map[string]any{}, 0, ""
	}
	tryJSON := func() (any, bool) {
		var parsed any
		if err := json.Unmarshal([]byte(body), &parsed); err == nil {
			return parsed, true
		}
		return nil, false
	}
	if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") {
		if parsed, ok := tryJSON(); ok {
			return parsed, 0, ""
		}
		return nil, 400, "Invalid JSON"
	}
	trimmed := strings.TrimSpace(body)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if parsed, ok := tryJSON(); ok {
			return parsed, 0, ""
		}
	}
	if mediaType == "application/x-www-form-urlencoded" && strings.Contains(body, "=") {
		values, err := url.ParseQuery(body)
		if err != nil {
			return nil, 400, "Invalid form body"
		}
		record := map[string]any{}
		for key, list := range values {
			if len(list) == 1 {
				record[key] = list[0]
			} else {
				items := make([]any, len(list))
				for i, item := range list {
					items[i] = item
				}
				record[key] = items
			}
		}
		return record, 0, ""
	}
	return body, 0, ""
}

func pickGenericHeaders(headers map[string]string) map[string]any {
	picked := map[string]any{}
	for name, value := range headers {
		lower := strings.ToLower(strings.TrimSpace(name))
		keep := lower == "content-type" || lower == "user-agent" ||
			(strings.HasPrefix(lower, "x-") &&
				!webhookSensitiveHeader.MatchString(lower) &&
				!webhookInfraHeader.MatchString(lower))
		if !keep || lower == "x-thread-key" {
			continue
		}
		truncated := value
		if len(truncated) > 500 {
			truncated = truncated[:500]
		}
		picked[lower] = truncated
	}
	return picked
}

func headerLookup(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func genericEventID(headers map[string]string) string {
	for _, name := range []string{"idempotency-key", "x-request-id", "webhook-id"} {
		trimmed := strings.TrimSpace(headerLookup(headers, name))
		if trimmed == "" {
			continue
		}
		if len(trimmed) > maxGenericEventIDLength {
			sum := sha256.Sum256([]byte(trimmed))
			return "sha256:" + hex.EncodeToString(sum[:])
		}
		return trimmed
	}
	return uuid.NewString()
}

// ParseGenericWebhookPayload mirrors parseGenericDelivery: thread key cap,
// content-type/body parsing, header filtering, query record (excluding reserved
// thread/key) and idempotency event id handling.
func ParseGenericWebhookPayload(input GenericDeliveryInput) InboundWebhookPayloadResult {
	threadKey := ""
	if values := input.Query["thread"]; len(values) > 0 {
		threadKey = values[0]
	}
	if threadKey == "" {
		threadKey = headerLookup(input.Headers, "x-thread-key")
	}
	threadKey = strings.TrimSpace(threadKey)
	if len(threadKey) > MaxWebhookThreadKeyLength {
		return InboundWebhookPayloadResult{
			Status: 400,
			Error:  "Thread key longer than 200 characters",
		}
	}
	parsedBody, status, errorMessage := parseGenericBody(input.Body, input.ContentType)
	if status != 0 {
		return InboundWebhookPayloadResult{Status: status, Error: errorMessage}
	}
	query := map[string]any{}
	for key, values := range input.Query {
		if _, reserved := webhookReservedQuery[strings.ToLower(key)]; reserved {
			continue
		}
		if len(values) == 1 {
			query[key] = values[0]
		} else if len(values) > 1 {
			items := make([]any, len(values))
			for i, item := range values {
				items[i] = item
			}
			query[key] = items
		}
	}
	data := map[string]any{
		"body":    parsedBody,
		"headers": pickGenericHeaders(input.Headers),
	}
	if len(query) > 0 {
		data["query"] = query
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	event := map[string]any{
		"data":      data,
		"eventId":   genericEventID(input.Headers),
		"name":      "webhook",
		"timestamp": now.UTC().Format(time.RFC3339Nano),
	}
	if threadKey != "" {
		event["address"] = map[string]any{"threadKey": threadKey}
	}
	if input.Test {
		event["extra"] = map[string]any{"test": true}
	}
	return InboundWebhookPayloadResult{Event: event}
}

func parseMCPControlEnvelope(body map[string]any) (map[string]any, string, bool) {
	rawType, ok := body["type"].(string)
	if !ok {
		return nil, "Invalid control envelope", false
	}
	switch rawType {
	case "verification":
		challenge, ok := body["challenge"].(string)
		if !ok || len(challenge) < 1 {
			return nil, "Invalid control envelope", false
		}
		return map[string]any{"type": "verification", "challenge": challenge}, "verification", true
	case "gap":
		rawCursor, exists := body["cursor"]
		if !exists {
			return nil, "Invalid control envelope", false
		}
		normalized := map[string]any{"type": "gap", "cursor": rawCursor}
		if rawCursor != nil {
			cursor, ok := rawCursor.(string)
			if !ok {
				return nil, "Invalid control envelope", false
			}
			normalized["cursor"] = cursor
		}
		return normalized, "gap", true
	case "terminated":
		rawError, ok := body["error"].(map[string]any)
		if !ok {
			return nil, "Invalid control envelope", false
		}
		code, ok := asNumber(rawError["code"])
		if !ok {
			return nil, "Invalid control envelope", false
		}
		message, ok := rawError["message"].(string)
		if !ok {
			return nil, "Invalid control envelope", false
		}
		normalizedError := map[string]any{"code": code, "message": message}
		if rawData, exists := rawError["data"]; exists {
			data, ok := asObject(rawData)
			if !ok {
				return nil, "Invalid control envelope", false
			}
			normalizedError["data"] = data
		}
		return map[string]any{"type": "terminated", "error": normalizedError}, "terminated", true
	default:
		return nil, "Invalid control envelope", false
	}
}

// ParseMCPEventEnvelope mirrors mcp_events parseDelivery/handleMcpEventDelivery:
// JSON parsing, pending/terminated status semantics, verification control,
// unknown control envelope ignore, control/occurrence validation and event-name
// matching.
func ParseMCPEventEnvelope(
	body, expectedEventName, status, deliveryID string,
	now time.Time,
) InboundWebhookPayloadResult {
	var parsed any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid JSON"}
	}
	object, isObject := parsed.(map[string]any)
	control, controlType, controlValid := map[string]any(nil), "", false
	if isObject {
		if rawType, hasType := object["type"]; hasType {
			typeString, _ := rawType.(string)
			if typeString != "verification" && typeString != "gap" && typeString != "terminated" {
				// A future signed control envelope must never fall through as an
				// occurrence; it is acknowledged without storing.
				return InboundWebhookPayloadResult{Status: 200}
			}
			control, controlType, controlValid = parseMCPControlEnvelope(object)
		}
	}
	isVerification := controlValid && controlType == "verification"
	if !isVerification {
		if status == "pending" {
			return InboundWebhookPayloadResult{Status: 503, Error: "Subscription not active yet"}
		}
		if status == "terminated" {
			return InboundWebhookPayloadResult{Status: 410, Error: "Subscription ended"}
		}
	}
	if isObject {
		if _, hasType := object["type"]; hasType {
			if !controlValid {
				return InboundWebhookPayloadResult{Status: 400, Error: "Invalid control envelope"}
			}
			if controlType == "verification" {
				return InboundWebhookPayloadResult{
					Status:   200,
					Response: map[string]any{"challenge": control["challenge"]},
				}
			}
			if now.IsZero() {
				now = time.Now()
			}
			event := map[string]any{
				"control":   controlType,
				"data":      control,
				"eventId":   deliveryID,
				"name":      expectedEventName,
				"timestamp": now.UTC().Format(time.RFC3339Nano),
			}
			if controlType == "gap" {
				event["cursor"] = control["cursor"]
			}
			return InboundWebhookPayloadResult{Event: event}
		}
	}
	if !isObject {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	eventID, ok := object["eventId"].(string)
	if !ok || eventID == "" {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	name, ok := object["name"].(string)
	if !ok || name == "" {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	timestamp, ok := object["timestamp"].(string)
	if !ok || timestamp == "" {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	if _, err := time.Parse(time.RFC3339Nano, timestamp); err != nil {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	data, ok := object["data"].(map[string]any)
	if !ok {
		return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
	}
	if name != expectedEventName {
		return InboundWebhookPayloadResult{Status: 410, Error: "Event does not match this subscription"}
	}
	event := map[string]any{
		"data":      data,
		"eventId":   eventID,
		"name":      name,
		"timestamp": timestamp,
	}
	if rawCursor, exists := object["cursor"]; exists {
		if rawCursor != nil {
			cursor, ok := rawCursor.(string)
			if !ok {
				return InboundWebhookPayloadResult{Status: 400, Error: "Invalid event envelope"}
			}
			event["cursor"] = cursor
		} else {
			event["cursor"] = nil
		}
	}
	return InboundWebhookPayloadResult{Event: event}
}
