// Package telemetry initializes OpenTelemetry tracing and metrics, provides a
// structured slog logger correlated with the active trace, and exposes W3C
// traceparent helpers. It corresponds to the baseline packages/observability-otel
// and src/libs/observability/traceparent.ts.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
)

const (
	// EnvServiceName is the standard OTel service name variable.
	EnvServiceName = "OTEL_SERVICE_NAME"
	// EnvTracesExporter selects the trace exporter: none, stdout, or otlp.
	EnvTracesExporter = "OTEL_TRACES_EXPORTER"
	// EnvMetricsExporter selects the metric exporter: none, stdout, or otlp.
	EnvMetricsExporter = "OTEL_METRICS_EXPORTER"
	// EnvOTLPEndpoint is the standard OTLP HTTP endpoint variable.
	EnvOTLPEndpoint = "OTEL_EXPORTER_OTLP_ENDPOINT"
	// EnvOTLPInsecure allows plaintext OTLP connections.
	EnvOTLPInsecure = "OTEL_EXPORTER_OTLP_INSECURE"
	// EnvMetricInterval sets the metric export interval in milliseconds.
	EnvMetricInterval = "OTEL_METRIC_EXPORT_INTERVAL"
	// EnvLegacyMetricInterval mirrors the baseline OTEL_METRICS_EXPORTER_INTERVAL.
	EnvLegacyMetricInterval = "OTEL_METRICS_EXPORTER_INTERVAL"
	// EnvSampleRatio sets the trace sampling ratio when using a ratio sampler.
	EnvSampleRatio = "OTEL_TRACES_SAMPLER_ARG"

	defaultServiceName    = "lobehub"
	defaultMetricInterval = 60 * time.Second
)

// ExporterKind selects where telemetry is exported.
type ExporterKind string

const (
	// ExporterNone keeps providers installed but exports nothing.
	ExporterNone ExporterKind = "none"
	// ExporterStdout writes JSON telemetry to Config.Writer (stdout by default).
	ExporterStdout ExporterKind = "stdout"
	// ExporterOTLP exports over OTLP/HTTP using OTEL_EXPORTER_OTLP_ENDPOINT.
	ExporterOTLP ExporterKind = "otlp"
)

// Config controls OTel initialization. A zero Config selects the service name
// "lobehub", no exporters, always-on sampling, and a 60s metric interval.
type Config struct {
	ServiceName      string
	ServiceVersion   string
	Environment      string
	TraceExporter    ExporterKind
	MetricExporter   ExporterKind
	OTLPEndpoint     string
	OTLPInsecure     bool
	TraceSampleRatio float64
	MetricInterval   time.Duration
	// Writer receives stdout exporter output. Defaults to os.Stdout.
	Writer io.Writer
}

// ConfigFromEnv builds a Config from standard OTel environment variables plus
// the application variables used by the baseline (APP_VERSION, NODE_ENV).
func ConfigFromEnv() Config {
	environment := firstNonEmpty(
		os.Getenv("DEPLOYMENT_ENVIRONMENT"),
		os.Getenv("VERCEL_ENV"),
		os.Getenv("NODE_ENV"),
	)

	cfg := Config{
		ServiceName:      firstNonEmpty(os.Getenv(EnvServiceName), defaultServiceName),
		ServiceVersion:   firstNonEmpty(os.Getenv("APP_VERSION"), os.Getenv("OTEL_SERVICE_VERSION")),
		Environment:      environment,
		TraceExporter:    parseExporter(os.Getenv(EnvTracesExporter), ExporterNone),
		MetricExporter:   parseExporter(os.Getenv(EnvMetricsExporter), ExporterNone),
		OTLPEndpoint:     strings.TrimSpace(os.Getenv(EnvOTLPEndpoint)),
		OTLPInsecure:     isTruthy(os.Getenv(EnvOTLPInsecure)),
		TraceSampleRatio: sampleRatioFromEnv(),
		MetricInterval:   metricIntervalFromEnv(),
	}
	return cfg
}

// Telemetry owns the initialized tracer and meter providers.
type Telemetry struct {
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider

	mu           sync.Mutex
	shutdownDone bool
}

// Setup creates providers, installs them as the global OTel providers together
// with the W3C TraceContext/Baggage propagator, and returns a handle for
// graceful shutdown. Unknown exporter names return an error.
func Setup(ctx context.Context, cfg Config) (*Telemetry, error) {
	cfg = cfg.withDefaults()

	res, err := buildResource(ctx, cfg)
	if err != nil {
		return nil, err
	}

	traceExporter, err := newTraceExporter(ctx, cfg)
	if err != nil {
		return nil, err
	}

	metricExporter, err := newMetricExporter(ctx, cfg)
	if err != nil {
		if traceExporter != nil {
			_ = traceExporter.Shutdown(ctx)
		}
		return nil, err
	}

	traceOptions := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.TraceSampleRatio))),
	}
	if traceExporter != nil {
		traceOptions = append(traceOptions, sdktrace.WithBatcher(traceExporter))
	}
	tracerProvider := sdktrace.NewTracerProvider(traceOptions...)

	meterOptions := []sdkmetric.Option{
		sdkmetric.WithResource(res),
	}
	if metricExporter != nil {
		meterOptions = append(meterOptions, sdkmetric.WithReader(
			sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(cfg.MetricInterval)),
		))
	}
	meterProvider := sdkmetric.NewMeterProvider(meterOptions...)

	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return &Telemetry{
		tracerProvider: tracerProvider,
		meterProvider:  meterProvider,
	}, nil
}

// SetupDefault calls Setup and falls back to no exporters when configuration
// fails, so telemetry problems never crash process startup. The failure is
// logged to stderr.
func SetupDefault(ctx context.Context, cfg Config) *Telemetry {
	telemetry, err := Setup(ctx, cfg)
	if err == nil {
		return telemetry
	}

	logger := NewLogger(os.Stderr, slog.LevelWarn)
	logger.WarnContext(ctx, "telemetry initialization failed; continuing without exporters", "error", err)

	fallback := cfg
	fallback.TraceExporter = ExporterNone
	fallback.MetricExporter = ExporterNone
	if telemetry, fallbackErr := Setup(ctx, fallback); fallbackErr == nil {
		return telemetry
	} else {
		logger.WarnContext(ctx, "telemetry fallback initialization failed", "error", fallbackErr)
	}

	return &Telemetry{}
}

// TracerProvider exposes the initialized provider (nil for a zero-value handle).
func (t *Telemetry) TracerProvider() *sdktrace.TracerProvider {
	if t == nil {
		return nil
	}
	return t.tracerProvider
}

// MeterProvider exposes the initialized provider (nil for a zero-value handle).
func (t *Telemetry) MeterProvider() *sdkmetric.MeterProvider {
	if t == nil {
		return nil
	}
	return t.meterProvider
}

// Shutdown flushes and stops the providers. It is safe to call on a nil or
// zero-value Telemetry and safe to call more than once: repeated calls return
// nil without touching the providers again.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shutdownDone {
		return nil
	}
	t.shutdownDone = true

	var errs []error
	if t.tracerProvider != nil {
		if err := t.tracerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("telemetry: shutdown tracer provider: %w", err))
		}
	}
	if t.meterProvider != nil {
		if err := t.meterProvider.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("telemetry: shutdown meter provider: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (c Config) withDefaults() Config {
	if strings.TrimSpace(c.ServiceName) == "" {
		c.ServiceName = defaultServiceName
	}
	c.TraceExporter = normalizeExporter(c.TraceExporter)
	if c.TraceExporter == "" {
		c.TraceExporter = ExporterNone
	}
	c.MetricExporter = normalizeExporter(c.MetricExporter)
	if c.MetricExporter == "" {
		c.MetricExporter = ExporterNone
	}
	if c.TraceSampleRatio <= 0 || c.TraceSampleRatio > 1 {
		c.TraceSampleRatio = 1
	}
	if c.MetricInterval <= 0 {
		c.MetricInterval = defaultMetricInterval
	}
	if c.Writer == nil {
		c.Writer = os.Stdout
	}
	return c
}

func buildResource(ctx context.Context, cfg Config) (*resource.Resource, error) {
	attributes := []attribute.KeyValue{
		semconv.ServiceName(cfg.ServiceName),
	}
	if cfg.ServiceVersion != "" {
		attributes = append(attributes, semconv.ServiceVersion(cfg.ServiceVersion))
	}
	if cfg.Environment != "" {
		attributes = append(attributes, semconv.DeploymentEnvironmentName(cfg.Environment))
	}

	res, err := resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithAttributes(attributes...),
	)
	if err != nil {
		return nil, fmt.Errorf("telemetry: build resource: %w", err)
	}
	return res, nil
}

func newTraceExporter(ctx context.Context, cfg Config) (sdktrace.SpanExporter, error) {
	switch cfg.TraceExporter {
	case ExporterNone:
		return nil, nil
	case ExporterStdout:
		exporter, err := stdouttrace.New(stdouttrace.WithWriter(cfg.Writer))
		if err != nil {
			return nil, fmt.Errorf("telemetry: create stdout trace exporter: %w", err)
		}
		return exporter, nil
	case ExporterOTLP:
		host, basePath, endpointInsecure, err := parseOTLPEndpoint(cfg.OTLPEndpoint)
		if err != nil {
			return nil, err
		}
		options := make([]otlptracehttp.Option, 0, 3)
		if host != "" {
			options = append(options, otlptracehttp.WithEndpoint(host))
			if basePath != "" {
				options = append(options, otlptracehttp.WithURLPath(basePath+"/v1/traces"))
			}
		}
		if cfg.OTLPInsecure || endpointInsecure {
			options = append(options, otlptracehttp.WithInsecure())
		}
		exporter, err := otlptracehttp.New(ctx, options...)
		if err != nil {
			return nil, fmt.Errorf("telemetry: create OTLP trace exporter: %w", err)
		}
		return exporter, nil
	default:
		return nil, fmt.Errorf("telemetry: unsupported trace exporter %q", cfg.TraceExporter)
	}
}

func newMetricExporter(ctx context.Context, cfg Config) (sdkmetric.Exporter, error) {
	switch cfg.MetricExporter {
	case ExporterNone:
		return nil, nil
	case ExporterStdout:
		exporter, err := stdoutmetric.New(stdoutmetric.WithWriter(cfg.Writer))
		if err != nil {
			return nil, fmt.Errorf("telemetry: create stdout metric exporter: %w", err)
		}
		return exporter, nil
	case ExporterOTLP:
		host, basePath, endpointInsecure, err := parseOTLPEndpoint(cfg.OTLPEndpoint)
		if err != nil {
			return nil, err
		}
		options := make([]otlpmetrichttp.Option, 0, 3)
		if host != "" {
			options = append(options, otlpmetrichttp.WithEndpoint(host))
			if basePath != "" {
				options = append(options, otlpmetrichttp.WithURLPath(basePath+"/v1/metrics"))
			}
		}
		if cfg.OTLPInsecure || endpointInsecure {
			options = append(options, otlpmetrichttp.WithInsecure())
		}
		exporter, err := otlpmetrichttp.New(ctx, options...)
		if err != nil {
			return nil, fmt.Errorf("telemetry: create OTLP metric exporter: %w", err)
		}
		return exporter, nil
	default:
		return nil, fmt.Errorf("telemetry: unsupported metric exporter %q", cfg.MetricExporter)
	}
}

// parseOTLPEndpoint parses an OTLP/HTTP base endpoint. An empty path keeps the
// exporter's default signal path (/v1/traces or /v1/metrics); a custom base
// path has the signal suffix appended, matching OTEL_EXPORTER_OTLP_ENDPOINT
// semantics.
func parseOTLPEndpoint(raw string) (host, basePath string, insecure bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false, nil
	}
	parsed, parseErr := url.Parse(raw)
	if parseErr != nil || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", false, fmt.Errorf("telemetry: invalid OTLP endpoint %q", raw)
	}
	return parsed.Host, strings.TrimRight(parsed.Path, "/"), parsed.Scheme == "http", nil
}

func normalizeExporter(kind ExporterKind) ExporterKind {
	return ExporterKind(strings.ToLower(strings.TrimSpace(string(kind))))
}

func parseExporter(raw string, fallback ExporterKind) ExporterKind {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	switch strings.ToLower(raw) {
	case "none":
		return ExporterNone
	case "stdout", "console":
		return ExporterStdout
	case "otlp":
		return ExporterOTLP
	default:
		return ExporterKind(strings.ToLower(raw))
	}
}

func metricIntervalFromEnv() time.Duration {
	for _, key := range []string{EnvMetricInterval, EnvLegacyMetricInterval} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		milliseconds, err := strconv.Atoi(raw)
		if err == nil && milliseconds > 0 {
			return time.Duration(milliseconds) * time.Millisecond
		}
	}
	return defaultMetricInterval
}

func sampleRatioFromEnv() float64 {
	raw := strings.TrimSpace(os.Getenv(EnvSampleRatio))
	if raw == "" {
		return 1
	}
	ratio, err := strconv.ParseFloat(raw, 64)
	if err != nil || ratio <= 0 || ratio > 1 {
		return 1
	}
	return ratio
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func isTruthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
