package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

func decodeLogLine(t *testing.T, line string) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatalf("decode log line %q: %v", line, err)
	}
	return record
}

func TestLoggerAddsTraceAndSpanIDFromContext(t *testing.T) {
	var buffer bytes.Buffer
	logger := NewLogger(&buffer, slog.LevelInfo)

	traceID, err := trace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
	if err != nil {
		t.Fatalf("trace id: %v", err)
	}
	spanID, err := trace.SpanIDFromHex("0102030405060708")
	if err != nil {
		t.Fatalf("span id: %v", err)
	}
	spanContext := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), spanContext)

	logger.With("component", "test").InfoContext(ctx, "hello", "key", "value")

	lines := strings.Split(strings.TrimSpace(buffer.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("log output = %q, want 1 line", buffer.String())
	}
	record := decodeLogLine(t, lines[0])
	if record["msg"] != "hello" {
		t.Fatalf("msg = %v", record["msg"])
	}
	if record["key"] != "value" || record["component"] != "test" {
		t.Fatalf("structured fields missing: %v", record)
	}
	if record[LogKeyTraceID] != traceID.String() {
		t.Fatalf("trace_id = %v, want %s", record[LogKeyTraceID], traceID)
	}
	if record[LogKeySpanID] != spanID.String() {
		t.Fatalf("span_id = %v, want %s", record[LogKeySpanID], spanID)
	}

	// Records logged without a span context do not carry trace fields.
	buffer.Reset()
	logger.Info("plain")
	record = decodeLogLine(t, strings.TrimSpace(buffer.String()))
	if _, ok := record[LogKeyTraceID]; ok {
		t.Fatalf("unexpected trace_id in plain record: %v", record)
	}
	if _, ok := record[LogKeySpanID]; ok {
		t.Fatalf("unexpected span_id in plain record: %v", record)
	}

	// Explicit trace_id/span_id attributes are preserved rather than duplicated.
	buffer.Reset()
	logger.InfoContext(ctx, "custom", LogKeyTraceID, "custom-trace", LogKeySpanID, "custom-span")
	record = decodeLogLine(t, strings.TrimSpace(buffer.String()))
	if record[LogKeyTraceID] != "custom-trace" || record[LogKeySpanID] != "custom-span" {
		t.Fatalf("explicit trace fields were overwritten: %v", record)
	}
}

func TestNewLoggerFromEnvAndLevels(t *testing.T) {
	t.Setenv("LOG_LEVEL", "warn")
	var buffer bytes.Buffer
	logger := NewLoggerFromEnv(&buffer)

	logger.Info("hidden")
	logger.Warn("shown")

	output := strings.TrimSpace(buffer.String())
	if strings.Contains(output, "hidden") {
		t.Fatalf("info record should be filtered: %q", output)
	}
	record := decodeLogLine(t, output)
	if record["msg"] != "shown" {
		t.Fatalf("warn record = %v", record)
	}

	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"WARN":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"":        slog.LevelInfo,
		"bogus":   slog.LevelInfo,
	}
	for input, want := range cases {
		if got := ParseLogLevel(input); got != want {
			t.Fatalf("ParseLogLevel(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestShutdownIsSafeForZeroValueAndRepeatedCalls(t *testing.T) {
	ctx := context.Background()

	var nilTelemetry *Telemetry
	if err := nilTelemetry.Shutdown(ctx); err != nil {
		t.Fatalf("nil Shutdown: %v", err)
	}

	var zero Telemetry
	if err := zero.Shutdown(ctx); err != nil {
		t.Fatalf("zero Shutdown: %v", err)
	}
	if err := zero.Shutdown(ctx); err != nil {
		t.Fatalf("repeated zero Shutdown: %v", err)
	}

	telemetry, err := Setup(ctx, Config{})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("first Shutdown: %v", err)
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown: %v", err)
	}
}

func TestStdoutExportersAndTraceCorrelation(t *testing.T) {
	var buffer bytes.Buffer
	ctx := context.Background()

	telemetry, err := Setup(ctx, Config{
		ServiceName:    "telemetry-test",
		TraceExporter:  ExporterStdout,
		MetricExporter: ExporterStdout,
		MetricInterval: time.Hour,
		Writer:         &buffer,
	})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer func() {
		if err := telemetry.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	}()

	tracer := telemetry.TracerProvider().Tracer("test")
	spanCtx, span := tracer.Start(ctx, "test-span")
	spanID := span.SpanContext().SpanID().String()
	traceID := span.SpanContext().TraceID().String()

	logger := NewLogger(&buffer, slog.LevelInfo)
	logger.InfoContext(spanCtx, "inside span", "answer", 42)
	span.End()

	meter := telemetry.MeterProvider().Meter("test")
	counter, err := meter.Int64Counter("test.counter")
	if err != nil {
		t.Fatalf("Int64Counter: %v", err)
	}
	counter.Add(spanCtx, 4)
	if err := telemetry.TracerProvider().ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush traces: %v", err)
	}
	if err := telemetry.MeterProvider().ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush metrics: %v", err)
	}

	output := buffer.String()
	for _, expected := range []string{
		"test-span",
		"telemetry-test",
		`"trace_id":"` + traceID + `"`,
		`"span_id":"` + spanID + `"`,
		"test.counter",
		"inside span",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output does not contain %q:\n%s", expected, output)
		}
	}
}

func TestTraceparentInjectAndExtract(t *testing.T) {
	ctx := context.Background()
	telemetry, err := Setup(ctx, Config{TraceExporter: ExporterNone, MetricExporter: ExporterNone})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer func() { _ = telemetry.Shutdown(ctx) }()

	spanCtx, span := otel.Tracer("test").Start(ctx, "outgoing")
	defer span.End()

	headers := http.Header{}
	InjectTraceparent(spanCtx, headers)

	traceparent := headers.Get("traceparent")
	if traceparent == "" {
		t.Fatal("traceparent header was not injected")
	}
	wantPrefix := "00-" + span.SpanContext().TraceID().String() + "-" + span.SpanContext().SpanID().String() + "-"
	if !strings.HasPrefix(traceparent, wantPrefix) {
		t.Fatalf("traceparent = %q, want prefix %q", traceparent, wantPrefix)
	}

	extractedCtx := ExtractTraceparent(context.Background(), headers)
	extracted := trace.SpanContextFromContext(extractedCtx)
	if !extracted.IsValid() {
		t.Fatal("extracted span context is not valid")
	}
	if extracted.TraceID() != span.SpanContext().TraceID() {
		t.Fatalf("extracted trace id = %s, want %s", extracted.TraceID(), span.SpanContext().TraceID())
	}
	if extracted.SpanID() != span.SpanContext().SpanID() {
		t.Fatalf("extracted span id = %s, want %s", extracted.SpanID(), span.SpanContext().SpanID())
	}
}

func TestSetupRejectsUnknownExporterAndSetupDefaultFallsBack(t *testing.T) {
	ctx := context.Background()

	if _, err := Setup(ctx, Config{TraceExporter: "bogus"}); err == nil {
		t.Fatal("Setup accepted an unknown trace exporter")
	}
	if _, err := Setup(ctx, Config{TraceExporter: ExporterOTLP, OTLPEndpoint: "not-a-url"}); err == nil {
		t.Fatal("Setup accepted an invalid OTLP endpoint")
	}

	telemetry := SetupDefault(ctx, Config{TraceExporter: "bogus"})
	if telemetry == nil {
		t.Fatal("SetupDefault returned nil")
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("fallback Shutdown: %v", err)
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("repeated fallback Shutdown: %v", err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("DEPLOYMENT_ENVIRONMENT", "staging")
	t.Setenv("VERCEL_ENV", "")
	t.Setenv("NODE_ENV", "")
	t.Setenv(EnvServiceName, "lobe-core")
	t.Setenv("APP_VERSION", "1.2.3")
	t.Setenv(EnvTracesExporter, "stdout")
	t.Setenv(EnvMetricsExporter, "otlp")
	t.Setenv(EnvOTLPEndpoint, "http://collector:4318")
	t.Setenv(EnvOTLPInsecure, "1")
	t.Setenv(EnvMetricInterval, "2500")
	t.Setenv(EnvSampleRatio, "0.25")

	cfg := ConfigFromEnv()
	if cfg.ServiceName != "lobe-core" || cfg.ServiceVersion != "1.2.3" || cfg.Environment != "staging" {
		t.Fatalf("identity config = %+v", cfg)
	}
	if cfg.TraceExporter != ExporterStdout || cfg.MetricExporter != ExporterOTLP {
		t.Fatalf("exporters = %q/%q", cfg.TraceExporter, cfg.MetricExporter)
	}
	if cfg.OTLPEndpoint != "http://collector:4318" || !cfg.OTLPInsecure {
		t.Fatalf("OTLP config = %+v", cfg)
	}
	if cfg.MetricInterval != 2500*time.Millisecond {
		t.Fatalf("MetricInterval = %v", cfg.MetricInterval)
	}
	if cfg.TraceSampleRatio != 0.25 {
		t.Fatalf("TraceSampleRatio = %v", cfg.TraceSampleRatio)
	}
}

func TestSetupNoneHasNoExporterSideEffects(t *testing.T) {
	ctx := context.Background()
	var buffer bytes.Buffer
	telemetry, err := Setup(ctx, Config{
		TraceExporter:  ExporterNone,
		MetricExporter: ExporterNone,
		Writer:         &buffer,
	})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, span := telemetry.TracerProvider().Tracer("test").Start(ctx, "span")
	span.End()
	if err := telemetry.TracerProvider().ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if buffer.Len() != 0 {
		t.Fatalf("none exporter wrote output: %q", buffer.String())
	}
}

func TestOTLPExporterUsesSignalPaths(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ctx := context.Background()
	telemetry, err := Setup(ctx, Config{
		TraceExporter:  ExporterOTLP,
		MetricExporter: ExporterOTLP,
		OTLPEndpoint:   server.URL,
		MetricInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, span := telemetry.TracerProvider().Tracer("test").Start(ctx, "otlp-span")
	span.End()
	counter, err := telemetry.MeterProvider().Meter("test").Int64Counter("otlp.counter")
	if err != nil {
		t.Fatalf("Int64Counter: %v", err)
	}
	counter.Add(ctx, 1)

	if err := telemetry.TracerProvider().ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush traces: %v", err)
	}
	if err := telemetry.MeterProvider().ForceFlush(ctx); err != nil {
		t.Fatalf("ForceFlush metrics: %v", err)
	}
	if err := telemetry.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawTraces, sawMetrics bool
	for _, path := range paths {
		switch path {
		case "/v1/traces":
			sawTraces = true
		case "/v1/metrics":
			sawMetrics = true
		}
	}
	if !sawTraces || !sawMetrics {
		t.Fatalf("OTLP paths = %v, want /v1/traces and /v1/metrics", paths)
	}
}
