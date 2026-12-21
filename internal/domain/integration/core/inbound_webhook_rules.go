package core

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Inbound webhook per-kind schema and runtime rules mirror
// packages/types/src/inboundWebhook.ts, packages/database/src/schemas/inboundWebhook.ts
// and packages/database/src/models/inboundWebhook.ts.
const (
	WebhookIdentifierMaxLength = 48
	WebhookDefaultIdentifier   = "webhook"

	MaxInboundWebhookRoutes           = 20
	MaxWebhookRouteIDLength           = 64
	MaxWebhookRouteInstructionsLength = 4000
	MaxWebhookThreadKeyLength         = 200

	GenericWebhookTopicModeNew   = "new"
	GenericWebhookTopicModeReuse = "reuse"

	WebhookVerificationBearerToken       = "bearer_token"
	WebhookVerificationStandardWebhooks  = "standard_webhooks"
	DefaultWebhookRunsPerWindow          = 30
	DefaultWebhookRunWindowSeconds       = 600
	DefaultWebhookCreateLimitPerMember   = 50
	DefaultWebhookCreateLimitTopic       = 10
	DefaultWebhookCreateLimitUser        = 50
	MaxWebhookNameColumn                 = 100
	MaxWebhookInstructionsColumn         = 4000
	MaxWebhookSecretColumn               = 512
	MaxWebhookDedupeKeyColumn            = 255
	MaxWebhookErrorColumn                = 64
	WebhookWakeWindowDurationSeconds     = 600
	WebhookWakeWindowDefaultMilliseconds = 600000
)

var genericWebhookIdentifierPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,46}[a-z0-9])?$`)

// InboundWebhookErrorValues mirrors INBOUND_WEBHOOK_ERRORS.
var InboundWebhookErrorValues = []string{
	"auth",
	"connection_refused",
	"timeout",
	"tls_error",
	"http_4xx",
	"http_5xx",
	"challenge_failed",
	"delivery_suspended",
	"wake_cap",
	"insufficient_budget",
	"access_revoked",
	"event_unavailable",
	"server_unreachable",
	"channel_unavailable",
	"unknown",
}

// IsValidInboundWebhookError validates a persisted last_error value.
func IsValidInboundWebhookError(value string) bool {
	for _, item := range InboundWebhookErrorValues {
		if item == value {
			return true
		}
	}
	return false
}

// ValidateWebhookIdentifier enforces the generic webhook identifier pattern
// (^[a-z0-9](?:[a-z0-9-]{0,46}[a-z0-9])?$, max 48 characters).
func ValidateWebhookIdentifier(identifier string) error {
	if identifier == "" {
		return validationErr("identifier", "is required")
	}
	if len(identifier) > WebhookIdentifierMaxLength {
		return validationErr("identifier", fmt.Sprintf("must be at most %d characters", WebhookIdentifierMaxLength))
	}
	if !genericWebhookIdentifierPattern.MatchString(identifier) {
		return validationErr("identifier", "must contain only lowercase letters, digits and interior dashes")
	}
	return nil
}

// GenericWebhookIdentifierFromName mirrors genericWebhookIdentifierFromName:
// NFKD-normalize, drop combining marks, lowercase, join ASCII words with
// dashes, cap at 48 characters and fall back to "webhook".
func GenericWebhookIdentifierFromName(name *string) string {
	raw := ""
	if name != nil {
		raw = *name
	}
	decomposed := norm.NFKD.String(raw)
	var withoutMarks strings.Builder
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		withoutMarks.WriteRune(r)
	}
	lower := strings.ToLower(withoutMarks.String())
	var slug strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			slug.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && slug.Len() > 0 {
			slug.WriteByte('-')
			lastDash = true
		}
	}
	value := strings.Trim(slug.String(), "-")
	if len(value) > WebhookIdentifierMaxLength {
		value = value[:WebhookIdentifierMaxLength]
		value = strings.TrimRight(value, "-")
	}
	if value == "" {
		return WebhookDefaultIdentifier
	}
	return value
}

// UniqueGenericWebhookIdentifier returns base, or base-2, base-3, ... within
// the identifier length limit when the agent already uses an identifier.
func UniqueGenericWebhookIdentifier(base string, taken map[string]struct{}) string {
	if _, exists := taken[base]; !exists {
		return base
	}
	for n := 2; ; n++ {
		suffix := "-" + strconv.Itoa(n)
		maxBase := WebhookIdentifierMaxLength - len(suffix)
		trimmed := base
		if len(trimmed) > maxBase {
			trimmed = trimmed[:maxBase]
		}
		trimmed = strings.TrimRight(trimmed, "-")
		candidate := trimmed + suffix
		if _, exists := taken[candidate]; !exists {
			return candidate
		}
	}
}

// GenericWebhookIdentifierOf returns the stored identifier, or the stable
// legacy fallback derived from the row id.
func GenericWebhookIdentifierOf(config map[string]any, id string) string {
	if config != nil {
		if value, ok := config["identifier"].(string); ok && value != "" {
			return value
		}
	}
	suffix := id
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return WebhookDefaultIdentifier + "-" + suffix
}

func asObject(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok
}

func asString(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok
}

func asBool(value any) (bool, bool) {
	flag, ok := value.(bool)
	return flag, ok
}

func asNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}
		return number, true
	case float32:
		converted := float64(number)
		if math.IsNaN(converted) || math.IsInf(converted, 0) {
			return 0, false
		}
		return converted, true
	case int:
		return float64(number), true
	case int8:
		return float64(number), true
	case int16:
		return float64(number), true
	case int32:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint:
		return float64(number), true
	case uint8:
		return float64(number), true
	case uint16:
		return float64(number), true
	case uint32:
		return float64(number), true
	case uint64:
		return float64(number), true
	default:
		return 0, false
	}
}

func asArray(value any) ([]any, bool) {
	switch items := value.(type) {
	case []any:
		return items, true
	case []map[string]any:
		converted := make([]any, len(items))
		for index, item := range items {
			converted[index] = item
		}
		return converted, true
	default:
		return nil, false
	}
}

func rejectUnknownKeys(field string, object map[string]any, allowed map[string]struct{}) error {
	for key := range object {
		if _, ok := allowed[key]; !ok {
			return validationErr(field+"."+key, "unknown field")
		}
	}
	return nil
}

func requireStringMin(field string, value any, maxLength int) (string, error) {
	text, ok := asString(value)
	if !ok {
		return "", validationErr(field, "must be a string")
	}
	if len(text) < 1 {
		return "", validationErr(field, "is required")
	}
	if maxLength > 0 && len(text) > maxLength {
		return "", validationErr(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return text, nil
}

func normalizeWebhookDelivery(field string, value any) (map[string]any, error) {
	object, ok := asObject(value)
	if !ok {
		return nil, validationErr(field, "must be an object")
	}
	if err := rejectUnknownKeys(field, object, map[string]struct{}{
		"channelId": {},
		"threadId":  {},
	}); err != nil {
		return nil, err
	}
	rawChannel, exists := object["channelId"]
	if !exists {
		return nil, validationErr(field+".channelId", "is required")
	}
	channelID, err := requireStringMin(field+".channelId", rawChannel, 0)
	if err != nil {
		return nil, err
	}
	normalized := map[string]any{"channelId": channelID}
	if rawThread, exists := object["threadId"]; exists {
		threadID, err := requireStringMin(field+".threadId", rawThread, 0)
		if err != nil {
			return nil, err
		}
		normalized["threadId"] = threadID
	}
	return normalized, nil
}

func normalizeWebhookRoute(field string, value any) (map[string]any, error) {
	object, ok := asObject(value)
	if !ok {
		return nil, validationErr(field, "must be an object")
	}
	if err := rejectUnknownKeys(field, object, map[string]struct{}{
		"channelId":    {},
		"enabled":      {},
		"id":           {},
		"instructions": {},
		"threadId":     {},
	}); err != nil {
		return nil, err
	}
	normalized := map[string]any{}
	rawChannel, exists := object["channelId"]
	if !exists {
		return nil, validationErr(field+".channelId", "is required")
	}
	channelID, err := requireStringMin(field+".channelId", rawChannel, 0)
	if err != nil {
		return nil, err
	}
	normalized["channelId"] = channelID

	if rawEnabled, exists := object["enabled"]; exists {
		enabled, ok := asBool(rawEnabled)
		if !ok {
			return nil, validationErr(field+".enabled", "must be a boolean")
		}
		normalized["enabled"] = enabled
	}
	rawID, exists := object["id"]
	if !exists {
		return nil, validationErr(field+".id", "is required")
	}
	id, err := requireStringMin(field+".id", rawID, MaxWebhookRouteIDLength)
	if err != nil {
		return nil, err
	}
	normalized["id"] = id

	rawInstructions, exists := object["instructions"]
	if !exists {
		return nil, validationErr(field+".instructions", "is required")
	}
	instructions, err := requireStringMin(field+".instructions", rawInstructions, MaxWebhookRouteInstructionsLength)
	if err != nil {
		return nil, err
	}
	normalized["instructions"] = instructions

	if rawThread, exists := object["threadId"]; exists {
		threadID, err := requireStringMin(field+".threadId", rawThread, 0)
		if err != nil {
			return nil, err
		}
		normalized["threadId"] = threadID
	}
	return normalized, nil
}

// NormalizeGenericWebhookConfig validates GenericWebhookConfigSchema and
// returns the strict projection (unknown keys rejected).
func NormalizeGenericWebhookConfig(config map[string]any) (map[string]any, error) {
	if config == nil {
		config = map[string]any{}
	}
	if err := rejectUnknownKeys("config", config, map[string]struct{}{
		"autoApprove": {},
		"delivery":    {},
		"identifier":  {},
		"routes":      {},
		"topicMode":   {},
		"topicId":     {},
	}); err != nil {
		return nil, err
	}
	rawAutoApprove, exists := config["autoApprove"]
	if !exists {
		return nil, validationErr("config.autoApprove", "is required")
	}
	autoApprove, ok := asBool(rawAutoApprove)
	if !ok {
		return nil, validationErr("config.autoApprove", "must be a boolean")
	}
	normalized := map[string]any{"autoApprove": autoApprove}

	rawTopicMode, exists := config["topicMode"]
	if !exists {
		return nil, validationErr("config.topicMode", "is required")
	}
	topicMode, ok := asString(rawTopicMode)
	if !ok || (topicMode != GenericWebhookTopicModeNew && topicMode != GenericWebhookTopicModeReuse) {
		return nil, validationErr("config.topicMode", "must be new or reuse")
	}
	normalized["topicMode"] = topicMode

	if rawDelivery, exists := config["delivery"]; exists {
		delivery, err := normalizeWebhookDelivery("config.delivery", rawDelivery)
		if err != nil {
			return nil, err
		}
		normalized["delivery"] = delivery
	}
	if rawIdentifier, exists := config["identifier"]; exists {
		identifier, ok := asString(rawIdentifier)
		if !ok {
			return nil, validationErr("config.identifier", "must be a string")
		}
		if err := ValidateWebhookIdentifier(identifier); err != nil {
			return nil, err
		}
		normalized["identifier"] = identifier
	}
	if rawRoutes, exists := config["routes"]; exists {
		routes, ok := asArray(rawRoutes)
		if !ok {
			return nil, validationErr("config.routes", "must be an array")
		}
		if len(routes) > MaxInboundWebhookRoutes {
			return nil, validationErr("config.routes", fmt.Sprintf("must have at most %d items", MaxInboundWebhookRoutes))
		}
		normalizedRoutes := make([]any, 0, len(routes))
		seenIDs := make(map[string]struct{}, len(routes))
		seenTargets := make(map[string]struct{}, len(routes))
		for index, rawRoute := range routes {
			route, err := normalizeWebhookRoute(fmt.Sprintf("config.routes[%d]", index), rawRoute)
			if err != nil {
				return nil, err
			}
			id := route["id"].(string)
			if _, duplicate := seenIDs[id]; duplicate {
				return nil, validationErr("config.routes", "route ids must be unique")
			}
			seenIDs[id] = struct{}{}
			target := route["channelId"].(string) + "\x00"
			if thread, hasThread := route["threadId"].(string); hasThread {
				target += thread
			}
			if _, duplicate := seenTargets[target]; duplicate {
				return nil, validationErr("config.routes", "route targets must be unique")
			}
			seenTargets[target] = struct{}{}
			normalizedRoutes = append(normalizedRoutes, route)
		}
		normalized["routes"] = normalizedRoutes
	}
	if rawTopicID, exists := config["topicId"]; exists {
		topicID, err := requireStringMin("config.topicId", rawTopicID, 0)
		if err != nil {
			return nil, err
		}
		normalized["topicId"] = topicID
	}
	return normalized, nil
}

// NormalizeMCPEventsWebhookConfig validates McpEventsWebhookConfigSchema.
func NormalizeMCPEventsWebhookConfig(config map[string]any) (map[string]any, error) {
	if config == nil {
		config = map[string]any{}
	}
	if err := rejectUnknownKeys("config", config, map[string]struct{}{
		"arguments": {},
		"delivery":  {},
		"eventName": {},
		"linkId":    {},
	}); err != nil {
		return nil, err
	}
	rawArguments, exists := config["arguments"]
	if !exists {
		return nil, validationErr("config.arguments", "is required")
	}
	arguments, ok := asObject(rawArguments)
	if !ok {
		return nil, validationErr("config.arguments", "must be an object")
	}
	normalized := map[string]any{"arguments": arguments}

	rawEventName, exists := config["eventName"]
	if !exists {
		return nil, validationErr("config.eventName", "is required")
	}
	eventName, err := requireStringMin("config.eventName", rawEventName, 0)
	if err != nil {
		return nil, err
	}
	normalized["eventName"] = eventName

	if rawDelivery, exists := config["delivery"]; exists {
		delivery, err := normalizeWebhookDelivery("config.delivery", rawDelivery)
		if err != nil {
			return nil, err
		}
		normalized["delivery"] = delivery
	}
	if rawLinkID, exists := config["linkId"]; exists {
		linkID, err := requireStringMin("config.linkId", rawLinkID, 0)
		if err != nil {
			return nil, err
		}
		normalized["linkId"] = linkID
	}
	return normalized, nil
}

// NormalizeGenericWebhookState validates GenericWebhookStateSchema: a strict
// empty object.
func NormalizeGenericWebhookState(state map[string]any) (map[string]any, error) {
	if len(state) > 0 {
		for key := range state {
			return nil, validationErr("state."+key, "unknown field")
		}
	}
	return map[string]any{}, nil
}

// NormalizeMCPEventsWebhookState validates McpEventsWebhookStateSchema. Nested
// deliveryStatus is intentionally non-strict, mirroring the baseline schema
// which strips unknown delivery-health fields while keeping top-level keys
// strict. Partial state patches use the same schema (all fields optional).
func NormalizeMCPEventsWebhookState(state map[string]any) (map[string]any, error) {
	if state == nil {
		return map[string]any{}, nil
	}
	if err := rejectUnknownKeys("state", state, map[string]struct{}{
		"cursor":               {},
		"deliveryStatus":       {},
		"refreshBefore":        {},
		"remoteSubscriptionId": {},
		"truncated":            {},
	}); err != nil {
		return nil, err
	}
	normalized := map[string]any{}
	if rawCursor, exists := state["cursor"]; exists {
		if rawCursor != nil {
			if _, ok := asString(rawCursor); !ok {
				return nil, validationErr("state.cursor", "must be a string or null")
			}
		}
		normalized["cursor"] = rawCursor
	}
	if rawDeliveryStatus, exists := state["deliveryStatus"]; exists {
		object, ok := asObject(rawDeliveryStatus)
		if !ok {
			return nil, validationErr("state.deliveryStatus", "must be an object")
		}
		status := map[string]any{}
		if rawActive, exists := object["active"]; exists {
			active, ok := asBool(rawActive)
			if !ok {
				return nil, validationErr("state.deliveryStatus.active", "must be a boolean")
			}
			status["active"] = active
		}
		if rawFailedSince, exists := object["failedSince"]; exists {
			failedSince, ok := asString(rawFailedSince)
			if !ok {
				return nil, validationErr("state.deliveryStatus.failedSince", "must be a string")
			}
			status["failedSince"] = failedSince
		}
		if rawLastDeliveryAt, exists := object["lastDeliveryAt"]; exists {
			lastDeliveryAt, ok := asString(rawLastDeliveryAt)
			if !ok {
				return nil, validationErr("state.deliveryStatus.lastDeliveryAt", "must be a string")
			}
			status["lastDeliveryAt"] = lastDeliveryAt
		}
		if rawLastError, exists := object["lastError"]; exists {
			if rawLastError != nil {
				if _, ok := asString(rawLastError); !ok {
					return nil, validationErr("state.deliveryStatus.lastError", "must be a string or null")
				}
			}
			status["lastError"] = rawLastError
		}
		if rawRetryAfter, exists := object["retryAfterMs"]; exists {
			retryAfter, ok := asNumber(rawRetryAfter)
			if !ok || retryAfter < 0 {
				return nil, validationErr("state.deliveryStatus.retryAfterMs", "must be a non-negative number")
			}
			status["retryAfterMs"] = retryAfter
		}
		if rawThrottled, exists := object["throttled"]; exists {
			throttled, ok := asBool(rawThrottled)
			if !ok {
				return nil, validationErr("state.deliveryStatus.throttled", "must be a boolean")
			}
			status["throttled"] = throttled
		}
		normalized["deliveryStatus"] = status
	}
	if rawRefreshBefore, exists := state["refreshBefore"]; exists {
		if rawRefreshBefore != nil {
			text, ok := asString(rawRefreshBefore)
			if !ok {
				return nil, validationErr("state.refreshBefore", "must be an ISO datetime string or null")
			}
			if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
				return nil, validationErr("state.refreshBefore", "must be an ISO datetime with offset")
			}
		}
		normalized["refreshBefore"] = rawRefreshBefore
	}
	if rawRemoteID, exists := state["remoteSubscriptionId"]; exists {
		remoteID, ok := asString(rawRemoteID)
		if !ok {
			return nil, validationErr("state.remoteSubscriptionId", "must be a string")
		}
		normalized["remoteSubscriptionId"] = remoteID
	}
	if rawTruncated, exists := state["truncated"]; exists {
		truncated, ok := asBool(rawTruncated)
		if !ok {
			return nil, validationErr("state.truncated", "must be a boolean")
		}
		normalized["truncated"] = truncated
	}
	return normalized, nil
}

func normalizeWebhookVerification(kind string, verification map[string]any) (map[string]any, error) {
	if verification == nil {
		return nil, validationErr("verification", "is required")
	}
	if err := rejectUnknownKeys("verification", verification, map[string]struct{}{
		"scheme": {},
	}); err != nil {
		return nil, err
	}
	rawScheme, exists := verification["scheme"]
	if !exists {
		return nil, validationErr("verification.scheme", "is required")
	}
	scheme, ok := asString(rawScheme)
	if !ok {
		return nil, validationErr("verification.scheme", "must be a string")
	}
	expected := WebhookVerificationBearerToken
	if kind == WebhookKindMCPEvents {
		expected = WebhookVerificationStandardWebhooks
	}
	if scheme != expected {
		return nil, validationErr("verification.scheme", "must be "+expected)
	}
	return map[string]any{"scheme": expected}, nil
}

// NormalizedWebhookData is the strict per-kind projection of the jsonb columns.
type NormalizedWebhookData struct {
	Config       map[string]any
	State        map[string]any
	Verification map[string]any
}

// NormalizeWebhookData validates kind-specific config, state and verification.
func NormalizeWebhookData(
	kind string,
	config, state, verification map[string]any,
) (NormalizedWebhookData, error) {
	var (
		normalizedConfig map[string]any
		normalizedState  map[string]any
		err              error
	)
	switch kind {
	case WebhookKindGeneric:
		normalizedConfig, err = NormalizeGenericWebhookConfig(config)
		if err != nil {
			return NormalizedWebhookData{}, err
		}
		normalizedState, err = NormalizeGenericWebhookState(state)
		if err != nil {
			return NormalizedWebhookData{}, err
		}
	case WebhookKindMCPEvents:
		normalizedConfig, err = NormalizeMCPEventsWebhookConfig(config)
		if err != nil {
			return NormalizedWebhookData{}, err
		}
		normalizedState, err = NormalizeMCPEventsWebhookState(state)
		if err != nil {
			return NormalizedWebhookData{}, err
		}
	default:
		return NormalizedWebhookData{}, validationErr("kind", "must be generic or mcp_events")
	}
	normalizedVerification, err := normalizeWebhookVerification(kind, verification)
	if err != nil {
		return NormalizedWebhookData{}, err
	}
	return NormalizedWebhookData{
		Config:       normalizedConfig,
		State:        normalizedState,
		Verification: normalizedVerification,
	}, nil
}

// NormalizeWebhookStateForKind validates a full or partial state payload for
// one concrete kind.
func NormalizeWebhookStateForKind(kind string, state map[string]any) (map[string]any, error) {
	switch kind {
	case WebhookKindGeneric:
		return NormalizeGenericWebhookState(state)
	case WebhookKindMCPEvents:
		return NormalizeMCPEventsWebhookState(state)
	default:
		return nil, validationErr("kind", "must be generic or mcp_events")
	}
}

// ParseWebhookConfigForKinds mirrors parseForKinds('config'): returns the kinds
// whose schema accepts the replacement config plus its strict projection.
func ParseWebhookConfigForKinds(config map[string]any) ([]string, map[string]any, error) {
	var (
		kinds      []string
		normalized map[string]any
	)
	if candidate, err := NormalizeMCPEventsWebhookConfig(config); err == nil {
		kinds = append(kinds, WebhookKindMCPEvents)
		if normalized == nil {
			normalized = candidate
		}
	}
	if candidate, err := NormalizeGenericWebhookConfig(config); err == nil {
		kinds = append(kinds, WebhookKindGeneric)
		if normalized == nil {
			normalized = candidate
		}
	}
	if len(kinds) == 0 {
		return nil, nil, validationErr("config", "invalid inbound webhook config")
	}
	return kinds, normalized, nil
}

// ParseWebhookStateForKinds mirrors parseForKinds('state'): returns the kinds
// whose state schema accepts the partial patch plus its projection.
func ParseWebhookStateForKinds(state map[string]any) ([]string, map[string]any, error) {
	var (
		kinds      []string
		normalized map[string]any
	)
	if candidate, err := NormalizeMCPEventsWebhookState(state); err == nil {
		kinds = append(kinds, WebhookKindMCPEvents)
		if normalized == nil {
			normalized = candidate
		}
	}
	if candidate, err := NormalizeGenericWebhookState(state); err == nil {
		kinds = append(kinds, WebhookKindGeneric)
		if normalized == nil {
			normalized = candidate
		}
	}
	if len(kinds) == 0 {
		return nil, nil, validationErr("state", "invalid inbound webhook state")
	}
	return kinds, normalized, nil
}

// NormalizeWebhookStateField validates one state key/value pair for a kind,
// used by mergeStateIf expectations.
func NormalizeWebhookStateField(kind, key string, value any) (any, error) {
	switch kind {
	case WebhookKindGeneric:
		return nil, validationErr("state."+key, "unknown field")
	case WebhookKindMCPEvents:
		normalized, err := NormalizeMCPEventsWebhookState(map[string]any{key: value})
		if err != nil {
			return nil, err
		}
		return normalized[key], nil
	default:
		return nil, validationErr("kind", "must be generic or mcp_events")
	}
}

// IsWebhookStateKeyAllowed reports whether key is a known top-level state key
// for kind (generic has no keys).
func IsWebhookStateKeyAllowed(kind, key string) bool {
	if kind != WebhookKindMCPEvents {
		return false
	}
	switch key {
	case "cursor", "deliveryStatus", "refreshBefore", "remoteSubscriptionId", "truncated":
		return true
	default:
		return false
	}
}

// DefaultWebhookVerification returns the per-kind verification scheme.
func DefaultWebhookVerification(kind string) map[string]any {
	if kind == WebhookKindMCPEvents {
		return map[string]any{"scheme": WebhookVerificationStandardWebhooks}
	}
	return map[string]any{"scheme": WebhookVerificationBearerToken}
}

// CloneWebhookMap returns a shallow copy of a JSON map.
func CloneWebhookMap(value map[string]any) map[string]any {
	if value == nil {
		return nil
	}
	cloned := make(map[string]any, len(value))
	for key, item := range value {
		cloned[key] = item
	}
	return cloned
}
