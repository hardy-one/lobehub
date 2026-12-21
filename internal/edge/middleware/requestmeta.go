package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

const (
	// HeaderRequestID is the inbound/outbound request correlation header.
	HeaderRequestID = "X-Request-Id"
	// HeaderTraceparent is the W3C Trace Context traceparent header.
	HeaderTraceparent = "traceparent"
	// HeaderTracestate is the optional W3C Trace Context tracestate header.
	HeaderTracestate = "tracestate"

	// LogKeyRequestID is the structured log field for the request id.
	LogKeyRequestID = "request_id"
	// LogKeyTraceID is the structured log field for the W3C trace id.
	LogKeyTraceID = "trace_id"

	maxRequestIDLength = 128
	traceparentLength  = 55
)

type requestMetaKey struct{}

// RequestInfo is the request correlation metadata extracted or generated for an
// inbound HTTP request and stored in the request context.
type RequestInfo struct {
	RequestID   string
	Traceparent string
	TraceID     string
	SpanID      string
	TraceFlags  byte
}

// RequestIDFromContext returns the request id stored by RequestMeta middleware.
func RequestIDFromContext(ctx context.Context) string {
	meta, _ := RequestMetaFromContext(ctx)
	return meta.RequestID
}

// TraceparentFromContext returns the traceparent stored by RequestMeta
// middleware.
func TraceparentFromContext(ctx context.Context) string {
	meta, _ := RequestMetaFromContext(ctx)
	return meta.Traceparent
}

// TraceIDFromContext returns the W3C trace id stored by RequestMeta middleware.
func TraceIDFromContext(ctx context.Context) string {
	meta, _ := RequestMetaFromContext(ctx)
	return meta.TraceID
}

// RequestMetaFromContext returns the request correlation metadata, if present.
func RequestMetaFromContext(ctx context.Context) (RequestInfo, bool) {
	if ctx == nil {
		return RequestInfo{}, false
	}
	meta, ok := ctx.Value(requestMetaKey{}).(RequestInfo)
	if !ok || meta.RequestID == "" {
		return RequestInfo{}, false
	}
	return meta, true
}

// RequestMetaConfig configures RequestMeta middleware. Zero values use
// uuid.NewString for request ids and crypto/rand for generated traceparents.
type RequestMetaConfig struct {
	// RequestIDGenerator optionally overrides generated request ids.
	RequestIDGenerator func() string
	// TraceparentGenerator optionally overrides generated traceparents. It must
	// return a valid W3C traceparent value.
	TraceparentGenerator func() string
}

// RequestMeta preserves or generates X-Request-Id and traceparent, stores them
// in the request context and echoes them on the response.
func RequestMeta(next http.Handler) http.Handler {
	return RequestMetaWith(next, RequestMetaConfig{})
}

// RequestMetaWith is RequestMeta with injectable id generators.
func RequestMetaWith(next http.Handler, cfg RequestMetaConfig) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get(HeaderRequestID))
		if !isValidRequestID(requestID) {
			requestID = ""
			if cfg.RequestIDGenerator != nil {
				requestID = strings.TrimSpace(cfg.RequestIDGenerator())
			}
			if !isValidRequestID(requestID) {
				requestID = uuid.NewString()
			}
		}

		traceparent := strings.TrimSpace(r.Header.Get(HeaderTraceparent))
		traceID, spanID, flags, ok := parseTraceparent(traceparent)
		if !ok {
			generated := ""
			if cfg.TraceparentGenerator != nil {
				generated = strings.TrimSpace(cfg.TraceparentGenerator())
			}
			if tid, sid, fl, valid := parseTraceparent(generated); valid {
				traceparent, traceID, spanID, flags = generated, tid, sid, fl
			} else {
				traceparent, traceID, spanID, flags = newTraceparent()
			}
		}

		meta := RequestInfo{
			RequestID:   requestID,
			Traceparent: traceparent,
			TraceID:     traceID,
			SpanID:      spanID,
			TraceFlags:  flags,
		}

		ctx := context.WithValue(r.Context(), requestMetaKey{}, meta)
		if tid, err := trace.TraceIDFromHex(traceID); err == nil {
			if sid, err := trace.SpanIDFromHex(spanID); err == nil {
				spanContext := trace.NewSpanContext(trace.SpanContextConfig{
					TraceID:    tid,
					SpanID:     sid,
					TraceFlags: trace.TraceFlags(flags),
					Remote:     true,
				})
				ctx = trace.ContextWithSpanContext(ctx, spanContext)
			}
		}

		w.Header().Set(HeaderRequestID, requestID)
		w.Header().Set(HeaderTraceparent, traceparent)
		if tracestate := strings.TrimSpace(r.Header.Get(HeaderTracestate)); tracestate != "" {
			w.Header().Set(HeaderTracestate, tracestate)
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isValidRequestID(value string) bool {
	if value == "" || len(value) > maxRequestIDLength {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		switch {
		case ch >= 'a' && ch <= 'z',
			ch >= 'A' && ch <= 'Z',
			ch >= '0' && ch <= '9',
			ch == '-', ch == '_', ch == '.', ch == ':':
		default:
			return false
		}
	}
	return true
}

func parseTraceparent(value string) (traceID, spanID string, flags byte, ok bool) {
	if len(value) != traceparentLength {
		return "", "", 0, false
	}
	if value[2] != '-' || value[35] != '-' || value[52] != '-' {
		return "", "", 0, false
	}
	version := value[0:2]
	if version == "ff" || !isLowerHex(version) {
		return "", "", 0, false
	}
	traceID = value[3:35]
	spanID = value[36:52]
	flagsHex := value[53:55]
	if !isLowerHex(traceID) || !isLowerHex(spanID) || !isLowerHex(flagsHex) {
		return "", "", 0, false
	}
	if traceID == strings.Repeat("0", 32) || spanID == strings.Repeat("0", 16) {
		return "", "", 0, false
	}
	flagBytes, err := hex.DecodeString(flagsHex)
	if err != nil || len(flagBytes) != 1 {
		return "", "", 0, false
	}
	return traceID, spanID, flagBytes[0], true
}

func newTraceparent() (traceparent, traceID, spanID string, flags byte) {
	tid := make([]byte, 16)
	sid := make([]byte, 8)
	for {
		_, _ = rand.Read(tid)
		if allZero(tid) {
			continue
		}
		break
	}
	for {
		_, _ = rand.Read(sid)
		if allZero(sid) {
			continue
		}
		break
	}
	traceID = hex.EncodeToString(tid)
	spanID = hex.EncodeToString(sid)
	flags = 0x01
	traceparent = "00-" + traceID + "-" + spanID + "-01"
	return traceparent, traceID, spanID, flags
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

func isLowerHex(value string) bool {
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return len(value) > 0
}
