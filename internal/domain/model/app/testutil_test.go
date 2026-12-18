package app_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const testAPIKey = "sk-test-secret-9f8e7d6c"

const openAIChatSuccessStream = `data: {"id":"c1","choices":[{"index":0,"delta":{"reasoning_content":"think "},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"Hel"},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":null}]}

data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: {"id":"c1","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":8,"total_tokens":20,"prompt_tokens_details":{"cached_tokens":4},"completion_tokens_details":{"reasoning_tokens":2}}}

data: [DONE]

`

const anthropicSuccessStream = `event: message_start
data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"usage":{"input_tokens":10,"cache_creation_input_tokens":5,"cache_read_input_tokens":20,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}

`

const openAIChatErrorStream = `data: {"id":"c1","choices":[],"error":{"message":"Rate limit exceeded","type":"rate_limit_error","code":"rate_limit_exceeded"}}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"must not be emitted"},"finish_reason":"stop"}]}

data: [DONE]

`

func manifestTOML(id, protocol, extra string) string {
	return fmt.Sprintf(
		"id = %q\nname = %q\nprotocol = %q\n%s\n[capabilities]\nchat = true\nstreaming = true\n",
		id,
		"Test "+id,
		protocol,
		extra,
	)
}

func newRegistry(t *testing.T, manifests map[string]string) *providers.Registry {
	t.Helper()
	fsys := fstest.MapFS{}
	for id, content := range manifests {
		fsys[id+".toml"] = &fstest.MapFile{Data: []byte(content)}
	}
	registry, err := providers.LoadFS(fsys)
	if err != nil {
		t.Fatalf("load test provider registry: %v", err)
	}
	return registry
}

func engineRegistry(t *testing.T) *providers.Registry {
	t.Helper()
	return newRegistry(t, map[string]string{
		"chat": manifestTOML(
			"chat",
			"openai_chat",
			"default_base_url = \"https://chat.example.test/v1\"\nauth_scheme = \"bearer\"",
		),
		"responses": manifestTOML(
			"responses",
			"openai_responses",
			"default_base_url = \"https://responses.example.test/v1\"\nauth_scheme = \"bearer\"",
		),
		"claude": manifestTOML(
			"claude",
			"anthropic",
			"default_base_url = \"https://claude.example.test\"\nauth_scheme = \"header\"\nauth_header = \"x-api-key\"",
		),
		"gem": manifestTOML(
			"gem",
			"gemini",
			"default_base_url = \"https://gem.example.test\"\nauth_scheme = \"header\"\nauth_header = \"x-goog-api-key\"",
		),
		"aws": manifestTOML(
			"aws",
			"bedrock",
			"default_base_url = \"https://bedrock.example.test\"\nauth_scheme = \"bearer\"",
		),
		"local": manifestTOML(
			"local",
			"ollama",
			"default_base_url = \"http://localhost:11434\"\nauth_scheme = \"none\"",
		),
		"dedicated": manifestTOML(
			"dedicated",
			"adapter",
			"adapter = \"special\"\nauth_scheme = \"none\"",
		),
	})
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

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type quotaCheckerFunc func(context.Context, model.QuotaCheckRequest) error

func (f quotaCheckerFunc) Check(ctx context.Context, req model.QuotaCheckRequest) error {
	return f(ctx, req)
}

type credentialResolverFunc func(context.Context, model.CredentialRequest) (model.Credential, error)

func (f credentialResolverFunc) Resolve(
	ctx context.Context,
	req model.CredentialRequest,
) (model.Credential, error) {
	return f(ctx, req)
}

type rateLimiterFunc func(context.Context, model.RateLimitRequest) error

func (f rateLimiterFunc) Allow(ctx context.Context, req model.RateLimitRequest) error {
	return f(ctx, req)
}

type recordingUsageRecorder struct {
	mu       sync.Mutex
	records  []model.UsageRecord
	ctxErrs  []error
	delay    <-chan struct{}
	started  chan struct{}
	startOne sync.Once
	err      error
}

func (r *recordingUsageRecorder) Record(ctx context.Context, record model.UsageRecord) error {
	if r.started != nil {
		r.startOne.Do(func() { close(r.started) })
	}
	if r.delay != nil {
		select {
		case <-r.delay:
		case <-ctx.Done():
			r.mu.Lock()
			r.ctxErrs = append(r.ctxErrs, ctx.Err())
			r.mu.Unlock()
			return ctx.Err()
		}
	}
	r.mu.Lock()
	r.records = append(r.records, record)
	r.ctxErrs = append(r.ctxErrs, ctx.Err())
	r.mu.Unlock()
	return r.err
}

func (r *recordingUsageRecorder) snapshot() ([]model.UsageRecord, []error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]model.UsageRecord(nil), r.records...),
		append([]error(nil), r.ctxErrs...)
}

type stageSpy struct {
	mu     sync.Mutex
	stages []app.Stage
}

func (s *stageSpy) hook(stage app.Stage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stages = append(s.stages, stage)
}

func (s *stageSpy) list() []app.Stage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]app.Stage(nil), s.stages...)
}

func sameStages(got, want []app.Stage) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func countingHTTPClient(
	handler func(*http.Request) (*http.Response, error),
) (*http.Client, *atomic.Int64) {
	var count atomic.Int64
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			count.Add(1)
			return handler(req)
		}),
	}, &count
}

func memoryResponse(status int, contentType, body string) *http.Response {
	header := make(http.Header)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    &http.Request{},
	}
}

type closeTrackingBody struct {
	reader io.Reader
	closed atomic.Bool
}

func (b *closeTrackingBody) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}

func (b *closeTrackingBody) Close() error {
	b.closed.Store(true)
	return nil
}

func newResponseWithBody(status int, contentType string, body io.ReadCloser) *http.Response {
	header := make(http.Header)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     header,
		Body:       body,
		Request:    &http.Request{},
	}
}

func requireErrorKind(t *testing.T, err error, kind app.ErrorKind) *app.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", kind)
	}
	typed, ok := app.AsError(err)
	if !ok {
		t.Fatalf("expected typed *app.Error, got %T: %v", err, err)
	}
	if typed.Kind != kind {
		t.Fatalf("error kind = %q, want %q (err: %v)", typed.Kind, kind, err)
	}
	return typed
}

type spanExporter struct {
	mu    sync.Mutex
	spans []sdktrace.ReadOnlySpan
}

func (e *spanExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.spans = append(e.spans, spans...)
	return nil
}

func (e *spanExporter) Shutdown(context.Context) error { return nil }

func (e *spanExporter) snapshot() []sdktrace.ReadOnlySpan {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]sdktrace.ReadOnlySpan(nil), e.spans...)
}

func newSpanRecorder(t *testing.T) (*spanExporter, trace.Tracer) {
	t.Helper()
	exporter := &spanExporter{}
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() {
		_ = provider.Shutdown(context.Background())
	})
	return exporter, provider.Tracer("model-runtime-test")
}

func waitForRecords(
	t *testing.T,
	invoker *app.Invoker,
	recorder *recordingUsageRecorder,
) []model.UsageRecord {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := invoker.WaitUsage(ctx); err != nil {
		t.Fatalf("wait for usage records: %v", err)
	}
	records, _ := recorder.snapshot()
	return records
}
