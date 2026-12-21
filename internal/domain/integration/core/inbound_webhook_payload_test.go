package core

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestParseGenericWebhookPayload(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	result := ParseGenericWebhookPayload(GenericDeliveryInput{
		Body:        `{"message":"hello"}`,
		ContentType: "application/json; charset=utf-8",
		Headers: map[string]string{
			"Content-Type":         "application/json",
			"User-Agent":           "tester",
			"Authorization":        "Bearer secret",
			"X-Trace-Id":           "trace-1",
			"X-Vercel-Id":          "infra",
			"X-Thread-Key":         "header-thread",
			"Idempotency-Key":      "evt-1",
			"X-Forwarded-For":      "1.2.3.4",
			"X-Request-Start":      "123",
			"X-Custom-Other":       "ok",
			"X-Too-Long":           strings.Repeat("z", 600),
			"Content-Length":       "18",
			"X-Vercel-Request":     "drop",
			"X-Provider-Signature": "sig",
		},
		Query: map[string][]string{
			"thread": {" query-thread "},
			"key":    {"secret-key"},
			"tag":    {"a", "b"},
			"single": {"one"},
		},
		Test: true,
		Now:  now,
	})
	if result.Status != 0 || result.Error != "" || result.Event == nil {
		t.Fatalf("valid generic payload rejected: %#v", result)
	}
	if result.Event["eventId"] != "evt-1" || result.Event["name"] != "webhook" {
		t.Fatalf("generic event = %#v", result.Event)
	}
	address := result.Event["address"].(map[string]any)
	if address["threadKey"] != "query-thread" {
		t.Fatalf("thread key = %#v", address)
	}
	if result.Event["extra"].(map[string]any)["test"] != true {
		t.Fatalf("test extra = %#v", result.Event["extra"])
	}
	data := result.Event["data"].(map[string]any)
	bodyMap := data["body"].(map[string]any)
	if bodyMap["message"] != "hello" {
		t.Fatalf("body = %#v", bodyMap)
	}
	headers := data["headers"].(map[string]any)
	if headers["content-type"] != "application/json" || headers["user-agent"] != "tester" ||
		headers["x-trace-id"] != "trace-1" || headers["x-custom-other"] != "ok" {
		t.Fatalf("picked headers = %#v", headers)
	}
	for _, dropped := range []string{"authorization", "x-vercel-id", "x-thread-key", "x-forwarded-for", "x-request-start", "x-provider-signature", "content-length"} {
		if _, exists := headers[dropped]; exists {
			t.Fatalf("sensitive/infra header %q kept: %#v", dropped, headers)
		}
	}
	if long, ok := headers["x-too-long"].(string); !ok || len(long) != 500 {
		t.Fatalf("header truncation = %#v", headers["x-too-long"])
	}
	query := data["query"].(map[string]any)
	if _, exists := query["thread"]; exists {
		t.Fatalf("reserved thread query leaked: %#v", query)
	}
	if _, exists := query["key"]; exists {
		t.Fatalf("reserved key query leaked: %#v", query)
	}
	if tags, ok := query["tag"].([]any); !ok || len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Fatalf("repeated query = %#v", query["tag"])
	}
	if query["single"] != "one" {
		t.Fatalf("single query = %#v", query["single"])
	}

	// Header thread key fallback and multi-megabyte idempotency hashing.
	headerResult := ParseGenericWebhookPayload(GenericDeliveryInput{
		Body: "plain text", ContentType: "text/plain",
		Headers: map[string]string{"X-Thread-Key": "  thread-a  ", "Webhook-Id": strings.Repeat("k", 201)},
		Now:     now,
	})
	if headerResult.Status != 0 || headerResult.Event["address"].(map[string]any)["threadKey"] != "thread-a" {
		t.Fatalf("header thread result = %#v", headerResult)
	}
	sum := sha256.Sum256([]byte(strings.Repeat("k", 201)))
	if headerResult.Event["eventId"] != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatalf("hashed event id = %#v", headerResult.Event["eventId"])
	}
	if headerResult.Event["data"].(map[string]any)["body"] != "plain text" {
		t.Fatalf("plain text body = %#v", headerResult.Event["data"])
	}

	formResult := ParseGenericWebhookPayload(GenericDeliveryInput{
		Body: "a=1&a=2&b=three", ContentType: "application/x-www-form-urlencoded", Now: now,
	})
	formBody := formResult.Event["data"].(map[string]any)["body"].(map[string]any)
	if formBody["b"] != "three" {
		t.Fatalf("form body = %#v", formBody)
	}
	if items, ok := formBody["a"].([]any); !ok || len(items) != 2 {
		t.Fatalf("form repeated = %#v", formBody["a"])
	}
	// JSON-looking body labeled as a form is parsed as JSON; blank is {}.
	jsonAsForm := ParseGenericWebhookPayload(GenericDeliveryInput{
		Body: `{"a":1}`, ContentType: "application/x-www-form-urlencoded", Now: now,
	})
	if jsonAsForm.Event["data"].(map[string]any)["body"].(map[string]any)["a"] != float64(1) {
		t.Fatalf("json-as-form = %#v", jsonAsForm)
	}
	blank := ParseGenericWebhookPayload(GenericDeliveryInput{Body: "  ", ContentType: "application/json", Now: now})
	if blank.Status != 0 || len(blank.Event["data"].(map[string]any)["body"].(map[string]any)) != 0 {
		t.Fatalf("blank body = %#v", blank)
	}

	// Error semantics match the baseline delivery parser.
	for _, tc := range []struct {
		name        string
		input       GenericDeliveryInput
		wantStatus  int
		wantMessage string
	}{
		{"multipart", GenericDeliveryInput{Body: "x", ContentType: "multipart/form-data; boundary=x"}, 415, "File uploads are not supported; send JSON, a form or text"},
		{"bad json", GenericDeliveryInput{Body: "{bad", ContentType: "application/json"}, 400, "Invalid JSON"},
		{"long thread", GenericDeliveryInput{Body: "{}", ContentType: "application/json", Query: map[string][]string{"thread": {strings.Repeat("t", 201)}}}, 400, "Thread key longer than 200 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := ParseGenericWebhookPayload(tc.input)
			if result.Status != tc.wantStatus || result.Error != tc.wantMessage {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}

func TestParseMCPEventEnvelope(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	const eventName = "issue.created"

	verification := ParseMCPEventEnvelope(`{"type":"verification","challenge":"abc"}`, eventName, "pending", "wh_1", now)
	if verification.Status != 200 || verification.Response["challenge"] != "abc" || verification.Event != nil {
		t.Fatalf("verification = %#v", verification)
	}
	occurrence := ParseMCPEventEnvelope(
		`{"eventId":"evt_1","name":"issue.created","timestamp":"2026-12-21T12:00:00Z","data":{"id":1},"cursor":"c1","unknown":true}`,
		eventName, "active", "wh_1", now,
	)
	if occurrence.Status != 0 || occurrence.Event == nil {
		t.Fatalf("occurrence rejected: %#v", occurrence)
	}
	if occurrence.Event["eventId"] != "evt_1" || occurrence.Event["name"] != eventName ||
		occurrence.Event["cursor"] != "c1" || occurrence.Event["unknown"] != nil {
		t.Fatalf("occurrence event = %#v", occurrence.Event)
	}
	gap := ParseMCPEventEnvelope(`{"type":"gap","cursor":"c2"}`, eventName, "active", "wh_1", now)
	if gap.Status != 0 || gap.Event["control"] != "gap" || gap.Event["cursor"] != "c2" || gap.Event["eventId"] != "wh_1" {
		t.Fatalf("gap = %#v", gap)
	}
	terminated := ParseMCPEventEnvelope(
		`{"type":"terminated","error":{"code":410,"message":"gone","data":{"x":true}}}`,
		eventName, "active", "wh_2", now,
	)
	if terminated.Status != 0 || terminated.Event["control"] != "terminated" || terminated.Event["eventId"] != "wh_2" {
		t.Fatalf("terminated = %#v", terminated)
	}
	unknownType := ParseMCPEventEnvelope(`{"type":"future_control","data":{}}`, eventName, "active", "wh_1", now)
	if unknownType.Status != 200 || unknownType.Event != nil || unknownType.Error != "" {
		t.Fatalf("unknown control = %#v", unknownType)
	}
	for _, tc := range []struct {
		name       string
		body       string
		status     string
		wantStatus int
		wantError  string
	}{
		{"bad json", "{", "active", 400, "Invalid JSON"},
		{"pending non-verification", `{"eventId":"e","name":"issue.created","timestamp":"2026-12-21T12:00:00Z","data":{}}`, "pending", 503, "Subscription not active yet"},
		{"terminated non-verification", `{"eventId":"e","name":"issue.created","timestamp":"2026-12-21T12:00:00Z","data":{}}`, "terminated", 410, "Subscription ended"},
		{"invalid control", `{"type":"gap"}`, "active", 400, "Invalid control envelope"},
		{"invalid verification", `{"type":"verification","challenge":""}`, "active", 400, "Invalid control envelope"},
		{"pending invalid verification", `{"type":"verification","challenge":""}`, "pending", 503, "Subscription not active yet"},
		{"invalid occurrence", `{"eventId":"","name":"issue.created","timestamp":"2026-12-21T12:00:00Z","data":{}}`, "active", 400, "Invalid event envelope"},
		{"bad timestamp", `{"eventId":"e","name":"issue.created","timestamp":"tomorrow","data":{}}`, "active", 400, "Invalid event envelope"},
		{"array body", `[]`, "active", 400, "Invalid event envelope"},
		{"name mismatch", `{"eventId":"e","name":"other.event","timestamp":"2026-12-21T12:00:00Z","data":{}}`, "active", 410, "Event does not match this subscription"},
		{"bad cursor type", `{"eventId":"e","name":"issue.created","timestamp":"2026-12-21T12:00:00Z","data":{},"cursor":42}`, "active", 400, "Invalid event envelope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := ParseMCPEventEnvelope(tc.body, eventName, tc.status, "wh_1", now)
			if result.Status != tc.wantStatus || result.Error != tc.wantError {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}
