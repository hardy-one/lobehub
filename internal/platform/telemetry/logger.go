package telemetry

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	// LogKeyTraceID is the structured log field carrying the active trace ID.
	LogKeyTraceID = "trace_id"
	// LogKeySpanID is the structured log field carrying the active span ID.
	LogKeySpanID = "span_id"
)

// NewLogger creates a structured JSON slog logger whose records include
// trace_id and span_id whenever the logging context carries a valid span.
func NewLogger(w io.Writer, level slog.Level) *slog.Logger {
	if w == nil {
		w = os.Stdout
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(NewTraceHandler(handler))
}

// NewLoggerFromEnv creates a JSON logger using the LOG_LEVEL environment
// variable (debug, info, warn, error). Unknown values default to info.
func NewLoggerFromEnv(w io.Writer) *slog.Logger {
	return NewLogger(w, ParseLogLevel(os.Getenv("LOG_LEVEL")))
}

// ParseLogLevel converts a case-insensitive level name to slog.Level.
func ParseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NewTraceHandler wraps h so every record logged with a context carrying a
// valid span gets trace_id and span_id attributes. Existing attributes with
// those keys are preserved.
func NewTraceHandler(h slog.Handler) slog.Handler {
	if h == nil {
		return nil
	}
	return &traceHandler{Handler: h}
}

type traceHandler struct {
	slog.Handler
}

func (h *traceHandler) Handle(ctx context.Context, record slog.Record) error {
	if spanContext := trace.SpanContextFromContext(ctx); spanContext.IsValid() {
		if !hasAttr(record, LogKeyTraceID) {
			record.AddAttrs(slog.String(LogKeyTraceID, spanContext.TraceID().String()))
		}
		if !hasAttr(record, LogKeySpanID) {
			record.AddAttrs(slog.String(LogKeySpanID, spanContext.SpanID().String()))
		}
	}
	return h.Handler.Handle(ctx, record)
}

func (h *traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h *traceHandler) WithGroup(name string) slog.Handler {
	return &traceHandler{Handler: h.Handler.WithGroup(name)}
}

func hasAttr(record slog.Record, key string) bool {
	found := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == key {
			found = true
			return false
		}
		return true
	})
	return found
}

// InjectTraceparent injects the active W3C trace context into headers.
func InjectTraceparent(ctx context.Context, headers http.Header) {
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(headers))
}

// ExtractTraceparent extracts a W3C traceparent/tracestate from headers and
// returns a context carrying the remote span context.
func ExtractTraceparent(ctx context.Context, headers http.Header) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, propagation.HeaderCarrier(headers))
}
