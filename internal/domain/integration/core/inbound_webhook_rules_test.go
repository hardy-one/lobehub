package core

import (
	"strings"
	"testing"
)

func TestWebhookIdentifierRules(t *testing.T) {
	cases := []struct {
		name     string
		input    *string
		expected string
	}{
		{"ascii", strp("CI alerts"), "ci-alerts"},
		{"symbols", strp("  GitHub → PR #42 "), "github-pr-42"},
		{"accents", strp("Café déjà vu"), "cafe-deja-vu"},
		{"cjk", strp("告警通知"), "webhook"},
		{"empty", strp(""), "webhook"},
		{"nil", nil, "webhook"},
		{"truncate", strp(strings.Repeat("a", 47) + " b"), strings.Repeat("a", 47)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GenericWebhookIdentifierFromName(tc.input)
			if got != tc.expected {
				t.Fatalf("GenericWebhookIdentifierFromName = %q, want %q", got, tc.expected)
			}
			if err := ValidateWebhookIdentifier(got); err != nil {
				t.Fatalf("generated identifier %q rejected: %v", got, err)
			}
		})
	}
	for _, ok := range []string{"a", "webhook", "ci-alerts-2", strings.Repeat("a", 48)} {
		if err := ValidateWebhookIdentifier(ok); err != nil {
			t.Fatalf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "CI", "-ci", "ci-", "ci_alerts", "ci alerts", strings.Repeat("a", 49)} {
		if err := ValidateWebhookIdentifier(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	if got := UniqueGenericWebhookIdentifier("webhook", map[string]struct{}{}); got != "webhook" {
		t.Fatalf("no collision = %q", got)
	}
	taken := map[string]struct{}{"webhook": {}, "webhook-2": {}}
	if got := UniqueGenericWebhookIdentifier("webhook", taken); got != "webhook-3" {
		t.Fatalf("collision suffix = %q", got)
	}
	long := strings.Repeat("a", 48)
	next := UniqueGenericWebhookIdentifier(long, map[string]struct{}{long: {}})
	if next != strings.Repeat("a", 46)+"-2" || len(next) > 48 {
		t.Fatalf("long collision = %q (%d)", next, len(next))
	}
	if err := ValidateWebhookIdentifier(next); err != nil {
		t.Fatalf("long collision invalid: %v", err)
	}
	if got := GenericWebhookIdentifierOf(map[string]any{"identifier": "ci"}, "12345678-x"); got != "ci" {
		t.Fatalf("stored identifier = %q", got)
	}
	if got := GenericWebhookIdentifierOf(map[string]any{}, "0b6f3c2a-1111"); got != "webhook-0b6f3c2a" {
		t.Fatalf("fallback identifier = %q", got)
	}
}

func strp(value string) *string { return &value }

func TestWebhookConfigAndVerificationSchemas(t *testing.T) {
	validGeneric := map[string]any{
		"autoApprove": true,
		"delivery":    map[string]any{"channelId": "chn_1", "threadId": "cht_1"},
		"identifier":  "ci-alerts",
		"routes": []any{
			map[string]any{
				"channelId":    "chn_1",
				"id":           "rt_1",
				"instructions": "Only failures",
				"enabled":      false,
			},
		},
		"topicMode": "reuse",
		"topicId":   "tpc_1",
	}
	normalized, err := NormalizeGenericWebhookConfig(validGeneric)
	if err != nil {
		t.Fatalf("valid generic config rejected: %v", err)
	}
	if normalized["autoApprove"] != true || normalized["topicMode"] != "reuse" || normalized["identifier"] != "ci-alerts" {
		t.Fatalf("normalized generic config = %#v", normalized)
	}
	invalidGeneric := []map[string]any{
		{"topicMode": "new"},
		{"autoApprove": "yes", "topicMode": "new"},
		{"autoApprove": false, "topicMode": "other"},
		{"autoApprove": false, "topicMode": "new", "extra": true},
		{"autoApprove": false, "topicMode": "new", "delivery": map[string]any{}},
		{"autoApprove": false, "topicMode": "new", "delivery": map[string]any{"channelId": ""}},
		{"autoApprove": false, "topicMode": "new", "delivery": map[string]any{"channelId": "c", "extra": 1}},
		{"autoApprove": false, "topicMode": "new", "identifier": "Bad ID"},
		{"autoApprove": false, "topicMode": "new", "routes": "not-array"},
		{"autoApprove": false, "topicMode": "new", "routes": []any{map[string]any{
			"channelId": "c", "id": "rt_1", "instructions": strings.Repeat("x", MaxWebhookRouteInstructionsLength+1),
		}}},
		{"autoApprove": false, "topicMode": "new", "routes": []any{map[string]any{
			"channelId": "c", "id": strings.Repeat("r", MaxWebhookRouteIDLength+1), "instructions": "x",
		}}},
		{"autoApprove": false, "topicMode": "new", "routes": []any{
			map[string]any{"channelId": "c", "id": "dup", "instructions": "a"},
			map[string]any{"channelId": "c", "id": "dup", "instructions": "b"},
		}},
		{"autoApprove": false, "topicMode": "new", "routes": []any{
			map[string]any{"channelId": "c", "id": "rt_1", "instructions": "a"},
			map[string]any{"channelId": "c", "id": "rt_2", "instructions": "b"},
		}},
	}
	for index, bad := range invalidGeneric {
		if _, err := NormalizeGenericWebhookConfig(bad); err == nil {
			t.Fatalf("invalid generic config %d accepted: %#v", index, bad)
		}
	}
	routes := make([]any, MaxInboundWebhookRoutes+1)
	for i := range routes {
		routes[i] = map[string]any{
			"channelId": "c", "id": "rt_" + string(rune('a'+i)), "instructions": "x",
		}
	}
	if _, err := NormalizeGenericWebhookConfig(map[string]any{
		"autoApprove": false, "topicMode": "new", "routes": routes,
	}); err == nil {
		t.Fatal("too many routes accepted")
	}

	validMCP := map[string]any{
		"arguments": map[string]any{"team": "ENG"},
		"delivery":  map[string]any{"channelId": "chn_1"},
		"eventName": "issue.created",
		"linkId":    "lnk_1",
	}
	normalizedMCP, err := NormalizeMCPEventsWebhookConfig(validMCP)
	if err != nil || normalizedMCP["eventName"] != "issue.created" {
		t.Fatalf("valid mcp config rejected: %#v, %v", normalizedMCP, err)
	}
	for index, bad := range []map[string]any{
		{"arguments": map[string]any{}},
		{"eventName": "x"},
		{"eventName": "x", "arguments": []any{}},
		{"eventName": "", "arguments": map[string]any{}},
		{"eventName": "x", "arguments": map[string]any{}, "extra": true},
		{"eventName": "x", "arguments": map[string]any{}, "linkId": ""},
	} {
		if _, err := NormalizeMCPEventsWebhookConfig(bad); err == nil {
			t.Fatalf("invalid mcp config %d accepted: %#v", index, bad)
		}
	}

	if normalized, err := NormalizeGenericWebhookState(map[string]any{}); err != nil || len(normalized) != 0 {
		t.Fatalf("empty generic state = %#v, %v", normalized, err)
	}
	if _, err := NormalizeGenericWebhookState(map[string]any{"cursor": "x"}); err == nil {
		t.Fatal("non-empty generic state accepted")
	}
	for index, bad := range []map[string]any{
		{"scheme": "none"},
		{"scheme": "standard_webhooks"},
		{},
	} {
		if _, err := NormalizeWebhookData("generic", map[string]any{"autoApprove": false, "topicMode": "new"}, map[string]any{}, bad); err == nil {
			t.Fatalf("bad generic verification %d accepted", index)
		}
	}
	if _, err := NormalizeWebhookData("generic",
		map[string]any{"autoApprove": false, "topicMode": "new"},
		map[string]any{},
		map[string]any{"scheme": "bearer_token"},
	); err != nil {
		t.Fatalf("valid generic data rejected: %v", err)
	}
	if _, err := NormalizeWebhookData("mcp_events",
		map[string]any{"eventName": "issue.created", "arguments": map[string]any{}},
		map[string]any{},
		map[string]any{"scheme": "bearer_token"},
	); err == nil {
		t.Fatal("generic verification accepted for mcp_events")
	}
}

func TestWebhookStateSchemaAndKindParsing(t *testing.T) {
	valid := map[string]any{
		"cursor": "c1",
		"deliveryStatus": map[string]any{
			"active":       true,
			"failedSince":  "2026-01-01T00:00:00Z",
			"lastError":    nil,
			"retryAfterMs": float64(10),
			"throttled":    false,
			"serverHint":   "future",
		},
		"refreshBefore":        "2027-01-01T00:00:00+08:00",
		"remoteSubscriptionId": "sub_1",
		"truncated":            true,
	}
	normalized, err := NormalizeMCPEventsWebhookState(valid)
	if err != nil {
		t.Fatalf("valid mcp state rejected: %v", err)
	}
	deliveryStatus := normalized["deliveryStatus"].(map[string]any)
	if _, exists := deliveryStatus["serverHint"]; exists {
		t.Fatalf("nested unknown field was not stripped: %#v", deliveryStatus)
	}
	for index, bad := range []map[string]any{
		{"unknown": true},
		{"cursor": 42},
		{"refreshBefore": "tomorrow"},
		{"remoteSubscriptionId": nil},
		{"truncated": "yes"},
		{"deliveryStatus": map[string]any{"active": "yes"}},
		{"deliveryStatus": map[string]any{"retryAfterMs": -1}},
		{"deliveryStatus": map[string]any{"retryAfterMs": "1"}},
		{"deliveryStatus": map[string]any{"lastError": 1}},
	} {
		if _, err := NormalizeMCPEventsWebhookState(bad); err == nil {
			t.Fatalf("invalid mcp state %d accepted: %#v", index, bad)
		}
	}
	for _, ok := range []map[string]any{
		{},
		{"cursor": nil},
		{"refreshBefore": nil},
		{"cursor": nil, "deliveryStatus": map[string]any{"lastError": nil}},
	} {
		if _, err := NormalizeMCPEventsWebhookState(ok); err != nil {
			t.Fatalf("valid partial mcp state %#v rejected: %v", ok, err)
		}
	}

	kinds, normalizedPatch, err := ParseWebhookStateForKinds(map[string]any{})
	if err != nil || len(kinds) != 2 || len(normalizedPatch) != 0 {
		t.Fatalf("empty patch kinds = %v, %#v, %v", kinds, normalizedPatch, err)
	}
	kinds, _, err = ParseWebhookStateForKinds(map[string]any{"truncated": true})
	if err != nil || len(kinds) != 1 || kinds[0] != WebhookKindMCPEvents {
		t.Fatalf("mcp patch kinds = %v, %v", kinds, err)
	}
	if _, _, err := ParseWebhookStateForKinds(map[string]any{"cursor": 7}); err == nil {
		t.Fatal("invalid state patch accepted")
	}
	if IsWebhookStateKeyAllowed(WebhookKindGeneric, "cursor") {
		t.Fatal("generic state key allowed")
	}
	if !IsWebhookStateKeyAllowed(WebhookKindMCPEvents, "cursor") {
		t.Fatal("mcp cursor key not allowed")
	}
	if _, err := NormalizeWebhookStateField(WebhookKindMCPEvents, "cursor", 7); err == nil {
		t.Fatal("invalid state field accepted")
	}
}
