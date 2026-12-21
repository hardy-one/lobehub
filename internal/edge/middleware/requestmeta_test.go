package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
)

const (
	testTraceID       = "4bf92f3577b34da6a3ce929d0e0e4736"
	testSpanID        = "00f067aa0ba902b7"
	testTraceparent   = "00-" + testTraceID + "-" + testSpanID + "-01"
	generatedTraceID  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	generatedSpanID   = "bbbbbbbbbbbbbbbb"
	generatedTracepar = "00-" + generatedTraceID + "-" + generatedSpanID + "-01"
)

var (
	uuidPattern       = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	traceparentFormat = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-01$`)
)

func TestRequestMetaPreservesValidInbound(t *testing.T) {
	const requestID = "req-abc_123.xyz:9"

	var (
		gotInfo  middleware.RequestInfo
		gotOK    bool
		spanCtx  trace.SpanContext
		gotID    string
		gotTrace string
	)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotInfo, gotOK = middleware.RequestMetaFromContext(r.Context())
		gotID = middleware.RequestIDFromContext(r.Context())
		gotTrace = middleware.TraceparentFromContext(r.Context())
		if gotTraceID := middleware.TraceIDFromContext(r.Context()); gotTraceID != testTraceID {
			t.Errorf("TraceIDFromContext = %q, want %q", gotTraceID, testTraceID)
		}
		spanCtx = trace.SpanContextFromContext(r.Context())
		w.WriteHeader(http.StatusAccepted)
	})

	req := httptest.NewRequest(http.MethodPost, "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback", nil)
	req.Header.Set(middleware.HeaderRequestID, requestID)
	req.Header.Set(middleware.HeaderTraceparent, testTraceparent)
	req.Header.Set(middleware.HeaderTracestate, "vendor=value")
	rec := httptest.NewRecorder()

	middleware.RequestMeta(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
	if got := rec.Header().Get(middleware.HeaderRequestID); got != requestID {
		t.Fatalf("response %s = %q, want %q", middleware.HeaderRequestID, got, requestID)
	}
	if got := rec.Header().Get(middleware.HeaderTraceparent); got != testTraceparent {
		t.Fatalf("response traceparent = %q, want %q", got, testTraceparent)
	}
	if got := rec.Header().Get(middleware.HeaderTracestate); got != "vendor=value" {
		t.Fatalf("response tracestate = %q, want vendor=value", got)
	}
	if !gotOK {
		t.Fatal("RequestMetaFromContext reported no metadata")
	}
	if gotInfo.RequestID != requestID || gotID != requestID {
		t.Fatalf("request id = (%q, %q), want %q", gotInfo.RequestID, gotID, requestID)
	}
	if gotInfo.Traceparent != testTraceparent || gotTrace != testTraceparent {
		t.Fatalf("traceparent = (%q, %q), want %q", gotInfo.Traceparent, gotTrace, testTraceparent)
	}
	if gotInfo.TraceID != testTraceID || gotInfo.SpanID != testSpanID || gotInfo.TraceFlags != 0x01 {
		t.Fatalf("trace info = %+v", gotInfo)
	}
	if !spanCtx.IsValid() || !spanCtx.IsRemote() {
		t.Fatalf("span context = %+v, want valid remote", spanCtx)
	}
	if spanCtx.TraceID().String() != testTraceID || spanCtx.SpanID().String() != testSpanID {
		t.Fatalf("span context ids = (%s, %s)", spanCtx.TraceID(), spanCtx.SpanID())
	}
	if spanCtx.TraceFlags() != trace.FlagsSampled {
		t.Fatalf("trace flags = %v, want sampled", spanCtx.TraceFlags())
	}
}

func TestRequestMetaGeneratesWhenMissingOrInvalid(t *testing.T) {
	cases := []struct {
		name             string
		requestID        string
		traceparent      string
		wantRequestID    string
		wantTraceparent  string
		wantTraceIDValue string
	}{
		{
			name:             "both missing",
			wantRequestID:    "generated-request-id",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "invalid request id replaced",
			requestID:        "bad id with spaces",
			wantRequestID:    "generated-request-id",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "overlong request id replaced",
			requestID:        strings.Repeat("a", 129),
			wantRequestID:    "generated-request-id",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "valid request id kept while trace generated",
			requestID:        "client-req-1",
			wantRequestID:    "client-req-1",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "malformed traceparent replaced",
			requestID:        "client-req-2",
			traceparent:      "not-a-traceparent",
			wantRequestID:    "client-req-2",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "forbidden version replaced",
			requestID:        "client-req-3",
			traceparent:      "ff-" + testTraceID + "-" + testSpanID + "-01",
			wantRequestID:    "client-req-3",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
		{
			name:             "all-zero trace id replaced",
			requestID:        "client-req-4",
			traceparent:      "00-00000000000000000000000000000000-" + testSpanID + "-01",
			wantRequestID:    "client-req-4",
			wantTraceparent:  generatedTracepar,
			wantTraceIDValue: generatedTraceID,
		},
	}

	cfg := middleware.RequestMetaConfig{
		RequestIDGenerator:   func() string { return "generated-request-id" },
		TraceparentGenerator: func() string { return generatedTracepar },
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got middleware.RequestInfo
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, _ = middleware.RequestMetaFromContext(r.Context())
			})
			req := httptest.NewRequest(http.MethodGet, "/traced", nil)
			if tc.requestID != "" {
				req.Header.Set(middleware.HeaderRequestID, tc.requestID)
			}
			if tc.traceparent != "" {
				req.Header.Set(middleware.HeaderTraceparent, tc.traceparent)
			}
			rec := httptest.NewRecorder()
			middleware.RequestMetaWith(next, cfg).ServeHTTP(rec, req)

			if got.RequestID != tc.wantRequestID {
				t.Fatalf("context request id = %q, want %q", got.RequestID, tc.wantRequestID)
			}
			if got.Traceparent != tc.wantTraceparent {
				t.Fatalf("context traceparent = %q, want %q", got.Traceparent, tc.wantTraceparent)
			}
			if got.TraceID != tc.wantTraceIDValue {
				t.Fatalf("context trace id = %q, want %q", got.TraceID, tc.wantTraceIDValue)
			}
			if rec.Header().Get(middleware.HeaderRequestID) != tc.wantRequestID {
				t.Fatalf("response request id = %q, want %q", rec.Header().Get(middleware.HeaderRequestID), tc.wantRequestID)
			}
			if rec.Header().Get(middleware.HeaderTraceparent) != tc.wantTraceparent {
				t.Fatalf("response traceparent = %q, want %q", rec.Header().Get(middleware.HeaderTraceparent), tc.wantTraceparent)
			}
			if rec.Header().Get(middleware.HeaderTracestate) != "" {
				t.Fatalf("unexpected tracestate %q", rec.Header().Get(middleware.HeaderTracestate))
			}
		})
	}
}

func TestRequestMetaFallsBackToGeneratedDefaults(t *testing.T) {
	var got middleware.RequestInfo
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = middleware.RequestMetaFromContext(r.Context())
	})
	cfg := middleware.RequestMetaConfig{
		RequestIDGenerator:   func() string { return "invalid id" },
		TraceparentGenerator: func() string { return "invalid-traceparent" },
	}
	rec := httptest.NewRecorder()
	middleware.RequestMetaWith(next, cfg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if !uuidPattern.MatchString(got.RequestID) {
		t.Fatalf("generated request id = %q, want UUID v4", got.RequestID)
	}
	if !traceparentFormat.MatchString(got.Traceparent) {
		t.Fatalf("generated traceparent = %q, want W3C format", got.Traceparent)
	}
	if got.TraceFlags != 0x01 {
		t.Fatalf("generated trace flags = %#x, want 0x01", got.TraceFlags)
	}
	if _, err := trace.TraceIDFromHex(got.TraceID); err != nil {
		t.Fatalf("generated trace id invalid: %v", err)
	}
	if _, err := trace.SpanIDFromHex(got.SpanID); err != nil {
		t.Fatalf("generated span id invalid: %v", err)
	}
	if rec.Header().Get(middleware.HeaderRequestID) != got.RequestID ||
		rec.Header().Get(middleware.HeaderTraceparent) != got.Traceparent {
		t.Fatalf("response headers do not echo generated metadata: %v", rec.Header())
	}
}

func TestRequestMetaNilHandlerAndEmptyContext(t *testing.T) {
	rec := httptest.NewRecorder()
	middleware.RequestMeta(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil next status = %d, want 404", rec.Code)
	}
	if rec.Header().Get(middleware.HeaderRequestID) == "" {
		t.Fatal("nil next response missing request id")
	}
	if rec.Header().Get(middleware.HeaderTraceparent) == "" {
		t.Fatal("nil next response missing traceparent")
	}

	if _, ok := middleware.RequestMetaFromContext(context.Background()); ok {
		t.Fatal("empty context unexpectedly carried request metadata")
	}
	if middleware.RequestIDFromContext(context.Background()) != "" ||
		middleware.TraceparentFromContext(context.Background()) != "" ||
		middleware.TraceIDFromContext(context.Background()) != "" {
		t.Fatal("empty context accessors must return empty strings")
	}

	//nolint:staticcheck // nil context must not panic in read-only accessors.
	var nilCtx context.Context
	if _, ok := middleware.RequestMetaFromContext(nilCtx); ok {
		t.Fatal("nil context unexpectedly carried request metadata")
	}
	if middleware.RequestIDFromContext(nilCtx) != "" {
		t.Fatal("nil context accessor must return an empty string")
	}
}
