package app_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

func TestInvokeAttemptAttributionInUsageAndSpan(t *testing.T) {
	server := newHTTPTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessStream)
	})
	usage := &recordingUsageRecorder{}
	exporter, tracer := newSpanRecorder(t)
	invoker, err := app.New(app.Options{
		Registry:      engineRegistry(t),
		HTTPClient:    server.Client(),
		SSRFClient:    allowLoopbackSSRF(t),
		UsageRecorder: usage,
		Tracer:        tracer,
		Logger:        discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}

	attempt := &model.UsageAttempt{
		RequestID:   "req-attribution-1",
		AttemptID:   "attempt-attribution-1",
		RuntimeID:   "lobehub",
		RouterID:    "router-1",
		ChannelID:   "channel-1",
		OptionIndex: 2,
		Metadata:    map[string]any{"traceId": "trace-attribution-1", "topicId": "tpc_1"},
	}
	var events []protocol.Event
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider: "chat",
		Model:    "m-chat",
		Credentials: model.Credential{
			APIKey:  testAPIKey,
			BaseURL: server.URL,
		},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
		Attempt: attempt,
	}, func(event protocol.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}

	records := waitForRecords(t, invoker, usage)
	if len(records) != 1 {
		t.Fatalf("usage records = %d, want 1", len(records))
	}
	record := records[0]
	if record.Attempt == nil {
		t.Fatal("usage record missing attempt attribution")
	}
	if record.Attempt.RequestID != "req-attribution-1" ||
		record.Attempt.AttemptID != "attempt-attribution-1" ||
		record.Attempt.RuntimeID != "lobehub" ||
		record.Attempt.RouterID != "router-1" ||
		record.Attempt.ChannelID != "channel-1" ||
		record.Attempt.OptionIndex != 2 {
		t.Fatalf("record attempt = %#v", record.Attempt)
	}
	if !reflect.DeepEqual(record.Attempt.Metadata, map[string]any{
		"traceId": "trace-attribution-1",
		"topicId": "tpc_1",
	}) {
		t.Fatalf("record metadata = %#v", record.Attempt.Metadata)
	}

	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	attrs := map[string]any{}
	for _, attr := range spans[0].Attributes() {
		attrs[string(attr.Key)] = attr.Value.AsInterface()
	}
	wantAttrs := map[string]any{
		"route.request_id":   "req-attribution-1",
		"route.attempt_id":   "attempt-attribution-1",
		"route.runtime_id":   "lobehub",
		"route.router_id":    "router-1",
		"route.channel_id":   "channel-1",
		"route.option_index": int64(2),
		"route.trace_id":     "trace-attribution-1",
	}
	for key, want := range wantAttrs {
		if got := attrs[key]; got != want {
			t.Fatalf("span attribute %s = %#v, want %#v", key, got, want)
		}
	}
	metadataAttr, ok := attrs["route.metadata"].(string)
	if !ok || !strings.Contains(metadataAttr, `"traceId":"trace-attribution-1"`) ||
		!strings.Contains(metadataAttr, `"topicId":"tpc_1"`) {
		t.Fatalf("span route.metadata = %#v", attrs["route.metadata"])
	}
}
