package router_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/router"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const openAIChatSuccessSSE = `data: {"id":"c1","choices":[{"index":0,"delta":{"reasoning_content":"think "},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"Hel"},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"c1","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":8,"total_tokens":20,"prompt_tokens_details":{"cached_tokens":4},"completion_tokens_details":{"reasoning_tokens":2}}}

data: [DONE]

`

const openAIChatEmptySSE = `data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`

type recordingUsageRecorder struct {
	mu      sync.Mutex
	records []model.UsageRecord
}

func (r *recordingUsageRecorder) Record(_ context.Context, record model.UsageRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, record)
	return nil
}

func (r *recordingUsageRecorder) snapshot() []model.UsageRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]model.UsageRecord(nil), r.records...)
}

type stageRecorder struct {
	mu     sync.Mutex
	stages []app.Stage
}

func (s *stageRecorder) hook(stage app.Stage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stages = append(s.stages, stage)
}

func (s *stageRecorder) snapshot() []app.Stage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]app.Stage(nil), s.stages...)
}

func allowLoopbackSSRF(t *testing.T) *ssrf.Client {
	t.Helper()
	client, err := ssrf.New(ssrf.Config{
		AllowPrefixes: []netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("::1/128"),
		},
	})
	if err != nil {
		t.Fatalf("create loopback SSRF client: %v", err)
	}
	return client
}

func TestIntegrationOpenAIChatStreamWith631(t *testing.T) {
	var (
		mu          sync.Mutex
		gotPath     string
		gotAuth     string
		gotBody     string
		gotHeader   string
		serverCalls int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		serverCalls++
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotBody = string(body)
		gotHeader = r.Header.Get("X-Channel")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessSSE)
	}))
	t.Cleanup(server.Close)

	usage := &recordingUsageRecorder{}
	stages := &stageRecorder{}
	invoker, err := app.New(app.Options{
		HTTPClient:    server.Client(),
		SSRFClient:    allowLoopbackSSRF(t),
		UsageRecorder: usage,
		StageHook:     stages.hook,
		Logger:        discardLogger(),
	})
	if err != nil {
		t.Fatalf("new app invoker: %v", err)
	}

	runtime := mustRuntime(t, router.Options{
		ID:      "lobehub",
		Invoker: invoker,
		Routers: []router.Router{{
			ID:       "router-openai",
			Provider: "openai",
			APIType:  "openai",
			Models:   []string{"gpt-4o-mini"},
			Options: []router.Option{{
				ID:             "channel-openai",
				Provider:       "openai",
				APIKey:         "test-key",
				BaseURL:        server.URL,
				DefaultHeaders: map[string]string{"X-Channel": "channel-openai"},
			}},
		}},
	})

	request := textRequest("gpt-4o-mini")
	request.Metadata = map[string]any{"traceId": "trace-int", "topicId": "tpc_int"}
	sink := &eventSink{}
	result, err := runtime.Chat(context.Background(), request, sink.emit)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	invoker.Wait()

	mu.Lock()
	path, auth, body, header, calls := gotPath, gotAuth, gotBody, gotHeader, serverCalls
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("server calls = %d, want 1", calls)
	}
	if path != "/chat/completions" {
		t.Fatalf("request path = %q, want /chat/completions", path)
	}
	if auth != "Bearer test-key" {
		t.Fatalf("authorization = %q", auth)
	}
	if header != "channel-openai" {
		t.Fatalf("X-Channel = %q", header)
	}
	if !strings.Contains(body, `"model":"gpt-4o-mini"`) ||
		!strings.Contains(body, `"stream":true`) {
		t.Fatalf("request body = %s", body)
	}

	if result.Serving == nil || result.Serving.Outcome != router.OutcomeCompleted ||
		!result.Serving.Success || result.Serving.ChannelID != "channel-openai" {
		t.Fatalf("serving = %#v", result.Serving)
	}
	if len(result.Attempts) != 1 {
		t.Fatalf("attempts = %d, want 1", len(result.Attempts))
	}
	attempt := result.Attempts[0]
	if attempt.RuntimeID != "lobehub" || attempt.RouterID != "router-openai" ||
		attempt.Provider != "openai" || attempt.Model != "gpt-4o-mini" ||
		attempt.Outcome != router.OutcomeCompleted {
		t.Fatalf("attempt = %#v", attempt)
	}
	if attempt.Usage == nil || attempt.Usage.PromptTokens != 12 ||
		attempt.Usage.CompletionTokens != 8 || attempt.Usage.TotalTokens != 20 ||
		attempt.Usage.CachedTokens != 4 || attempt.Usage.ReasoningTokens != 2 {
		t.Fatalf("attempt usage = %#v", attempt.Usage)
	}

	events := sink.snapshot()
	wantEvents := []protocol.Event{
		protocol.ReasoningDelta{Text: "think "},
		protocol.TextDelta{Text: "Hel"},
		protocol.TextDelta{Text: "lo"},
		protocol.Done{FinishReason: "stop"},
		protocol.Usage{
			PromptTokens:     12,
			CompletionTokens: 8,
			TotalTokens:      20,
			CachedTokens:     4,
			ReasoningTokens:  2,
		},
	}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events = %#v, want %#v", events, wantEvents)
	}

	wantStages := []app.Stage{
		app.StageTracing,
		app.StageQuotaCheck,
		app.StageKeyVaultsDecrypt,
		app.StageSSRFGuard,
		app.StageRateLimit,
		app.StageProtocolInvoke,
		app.StageUsageExtract,
	}
	if !reflect.DeepEqual(stages.snapshot(), wantStages) {
		t.Fatalf("stages = %v, want %v", stages.snapshot(), wantStages)
	}

	records := usage.snapshot()
	if len(records) != 1 {
		t.Fatalf("usage records = %d, want 1", len(records))
	}
	record := records[0]
	if record.Provider != "openai" || record.Model != "gpt-4o-mini" ||
		record.Protocol != "openai_chat" || record.Outcome != model.UsageOutcomeSuccess {
		t.Fatalf("usage record = %#v", record)
	}
	if record.Attempt == nil {
		t.Fatal("usage record missing attempt attribution")
	}
	if record.Attempt.RequestID != result.RequestID ||
		record.Attempt.AttemptID != attempt.AttemptID ||
		record.Attempt.RuntimeID != "lobehub" ||
		record.Attempt.RouterID != "router-openai" ||
		record.Attempt.ChannelID != "channel-openai" ||
		record.Attempt.OptionIndex != 0 {
		t.Fatalf("usage attempt = %#v", record.Attempt)
	}
	if record.Attempt.Metadata["traceId"] != "trace-int" ||
		record.Attempt.Metadata["topicId"] != "tpc_int" {
		t.Fatalf("usage metadata = %#v", record.Attempt.Metadata)
	}
}

func TestIntegrationFallbackHTTPThenSSE(t *testing.T) {
	var (
		mu          sync.Mutex
		server1Hits int
		server2Hits int
		server2Auth string
	)
	server1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		server1Hits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(
			w,
			`{"error":{"message":"rate limit exceeded","type":"rate_limit_error","code":"rate_limit_exceeded"}}`,
		)
	}))
	t.Cleanup(server1.Close)
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		server2Hits++
		server2Auth = r.Header.Get("Authorization")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessSSE)
	}))
	t.Cleanup(server2.Close)

	usage := &recordingUsageRecorder{}
	invoker, err := app.New(app.Options{
		HTTPClient:    server1.Client(),
		SSRFClient:    allowLoopbackSSRF(t),
		UsageRecorder: usage,
		Logger:        discardLogger(),
	})
	if err != nil {
		t.Fatalf("new app invoker: %v", err)
	}
	runtime := mustRuntime(t, router.Options{
		ID:      "lobehub",
		Invoker: invoker,
		Routers: []router.Router{{
			ID:       "router-openai",
			Provider: "openai",
			Models:   []string{"gpt-4o-mini"},
			Options: []router.Option{
				{ID: "channel-a", Provider: "openai", APIKey: "key-1", BaseURL: server1.URL},
				{ID: "channel-b", Provider: "openai", APIKey: "key-2", BaseURL: server2.URL},
			},
		}},
	})
	result, err := runtime.Chat(context.Background(), textRequest("gpt-4o-mini"), nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	invoker.Wait()

	mu.Lock()
	hits1, hits2, auth2 := server1Hits, server2Hits, server2Auth
	mu.Unlock()
	if hits1 != 1 || hits2 != 1 {
		t.Fatalf("hits = %d/%d, want 1/1", hits1, hits2)
	}
	if auth2 != "Bearer key-2" {
		t.Fatalf("second server authorization = %q", auth2)
	}
	if len(result.Attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(result.Attempts))
	}
	first, second := result.Attempts[0], result.Attempts[1]
	if first.ChannelID != "channel-a" || first.Outcome != router.OutcomeFailed ||
		first.ErrorKind != string(app.ErrorKindUpstreamHTTP) || first.StatusCode != 429 {
		t.Fatalf("first attempt = %#v", first)
	}
	if second.ChannelID != "channel-b" || second.Outcome != router.OutcomeCompleted ||
		!second.Success {
		t.Fatalf("second attempt = %#v", second)
	}
	if result.Serving == nil || result.Serving.ChannelID != "channel-b" {
		t.Fatalf("serving = %#v", result.Serving)
	}
	if result.TotalUsage.TotalTokens != 20 {
		t.Fatalf("total usage = %#v", result.TotalUsage)
	}

	records := usage.snapshot()
	if len(records) != 2 {
		t.Fatalf("usage records = %d, want 2", len(records))
	}
	if records[0].Attempt == nil || records[0].Attempt.ChannelID != "channel-a" ||
		records[0].Attempt.AttemptID != first.AttemptID ||
		records[0].Outcome != model.UsageOutcomeError ||
		records[0].StatusCode != 429 ||
		records[0].ErrorKind != string(app.ErrorKindUpstreamHTTP) {
		t.Fatalf("first usage record = %#v", records[0])
	}
	if records[1].Attempt == nil || records[1].Attempt.ChannelID != "channel-b" ||
		records[1].Attempt.AttemptID != second.AttemptID ||
		records[1].Outcome != model.UsageOutcomeSuccess {
		t.Fatalf("second usage record = %#v", records[1])
	}
	if records[0].Attempt.RequestID != records[1].Attempt.RequestID {
		t.Fatalf("usage attempts should share request id: %#v / %#v",
			records[0].Attempt, records[1].Attempt)
	}
	if records[0].Attempt.AttemptID == records[1].Attempt.AttemptID {
		t.Fatal("usage attempts should have distinct attempt ids")
	}
}

func TestIntegrationStreamFallbackEmptyBeforeOutput(t *testing.T) {
	var (
		mu          sync.Mutex
		server1Hits int
		server2Hits int
	)
	server1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		server1Hits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatEmptySSE)
	}))
	t.Cleanup(server1.Close)
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		server2Hits++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessSSE)
	}))
	t.Cleanup(server2.Close)

	invoker, err := app.New(app.Options{
		HTTPClient: server1.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new app invoker: %v", err)
	}
	var discarded []router.AttemptRecord
	runtime := mustRuntime(t, router.Options{
		ID:      "lobehub",
		Invoker: invoker,
		Routers: []router.Router{{
			ID:       "router-openai",
			Provider: "openai",
			Models:   []string{"gpt-4o-mini"},
			Options: []router.Option{
				{ID: "channel-a", Provider: "openai", APIKey: "key-1", BaseURL: server1.URL},
				{ID: "channel-b", Provider: "openai", APIKey: "key-2", BaseURL: server2.URL},
			},
		}},
		ShouldFallbackChatAttempt: func(
			_ context.Context,
			record router.AttemptRecord,
		) (bool, error) {
			return record.Outcome == router.OutcomeEmpty, nil
		},
		OnAttemptDiscarded: func(_ context.Context, record router.AttemptRecord) error {
			discarded = append(discarded, record)
			return nil
		},
	})
	sink := &eventSink{}
	result, err := runtime.Chat(context.Background(), textRequest("gpt-4o-mini"), sink.emit)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	mu.Lock()
	hits1, hits2 := server1Hits, server2Hits
	mu.Unlock()
	if hits1 != 1 || hits2 != 1 {
		t.Fatalf("hits = %d/%d, want 1/1", hits1, hits2)
	}
	if len(result.Attempts) != 2 ||
		result.Attempts[0].Outcome != router.OutcomeEmpty ||
		result.Attempts[1].Outcome != router.OutcomeCompleted {
		t.Fatalf("attempts = %#v", result.Attempts)
	}
	if len(discarded) != 1 || discarded[0].ChannelID != "channel-a" {
		t.Fatalf("discarded = %#v", discarded)
	}
	events := sink.snapshot()
	if len(events) != 5 {
		t.Fatalf("events = %#v, want only second server events", events)
	}
	if delta, ok := events[1].(protocol.TextDelta); !ok || delta.Text != "Hel" {
		t.Fatalf("event 1 = %#v", events[1])
	}
}
