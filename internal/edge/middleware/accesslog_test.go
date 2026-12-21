package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
)

type observerFunc func(middleware.AccessRecord)

func (f observerFunc) ObserveRequest(record middleware.AccessRecord) { f(record) }

func TestAccessLogEmitsStructuredRecordAndObserver(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	base := time.Unix(1_800_000_000, 0)
	times := []time.Time{base, base.Add(25 * time.Millisecond)}
	next := 0
	clock := func() time.Time {
		if next >= len(times) {
			return times[len(times)-1]
		}
		value := times[next]
		next++
		return value
	}

	var (
		mu       sync.Mutex
		observed []middleware.AccessRecord
	)
	observer := observerFunc(func(record middleware.AccessRecord) {
		mu.Lock()
		defer mu.Unlock()
		observed = append(observed, record)
	})

	handler := middleware.AccessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello"))
	}), middleware.AccessLogConfig{
		Logger:   logger,
		Observer: observer,
		Clock:    clock,
	})
	wrapped := middleware.RequestMeta(handler)

	req := httptest.NewRequest(http.MethodPost, "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback?x=1", nil)
	req.Header.Set(middleware.HeaderRequestID, "req-log-1")
	req.Header.Set(middleware.HeaderTraceparent, testTraceparent)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if rec.Body.String() != "hello" {
		t.Fatalf("body = %q", rec.Body.String())
	}

	records := decodeJSONLogs(t, &buf)
	if len(records) != 1 {
		t.Fatalf("log records = %d, want 1: %s", len(records), buf.String())
	}
	record := records[0]
	if record["msg"] != "edge request" {
		t.Fatalf("msg = %v", record["msg"])
	}
	if record["request_id"] != "req-log-1" || record["trace_id"] != testTraceID {
		t.Fatalf("correlation fields = %v", record)
	}
	if record["method"] != http.MethodPost || record["path"] != "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback" {
		t.Fatalf("request fields = %v", record)
	}
	if record["status"] != float64(http.StatusCreated) {
		t.Fatalf("status = %v, want 201", record["status"])
	}
	if record["duration_ms"] != float64(25) {
		t.Fatalf("duration_ms = %v, want 25", record["duration_ms"])
	}
	if record["bytes"] != float64(len("hello")) {
		t.Fatalf("bytes = %v, want %d", record["bytes"], len("hello"))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(observed) != 1 {
		t.Fatalf("observer calls = %d, want 1", len(observed))
	}
	got := observed[0]
	if got.RequestID != "req-log-1" || got.TraceID != testTraceID || got.Traceparent != testTraceparent {
		t.Fatalf("observed correlation = %+v", got)
	}
	if got.Method != http.MethodPost || got.Path != "/lobehub.v1.model.LLMGenerationTracingService/RecordFeedback" {
		t.Fatalf("observed request = %+v", got)
	}
	if got.Status != http.StatusCreated || got.BytesWritten != int64(len("hello")) {
		t.Fatalf("observed response = %+v", got)
	}
	if got.Duration != 25*time.Millisecond {
		t.Fatalf("observed duration = %s, want 25ms", got.Duration)
	}
	if got.RemoteAddr != req.RemoteAddr {
		t.Fatalf("observed remote addr = %q, want %q", got.RemoteAddr, req.RemoteAddr)
	}
}

func TestAccessLogDefaultsToOKAndHandlesEmptyWrites(t *testing.T) {
	cases := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus int
		wantBytes  int64
	}{
		{
			name: "implicit 200 on body write",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte("ok"))
			},
			wantStatus: http.StatusOK,
			wantBytes:  2,
		},
		{
			name:       "empty handler",
			handler:    func(http.ResponseWriter, *http.Request) {},
			wantStatus: http.StatusOK,
			wantBytes:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var observed *middleware.AccessRecord
			handler := middleware.AccessLog(tc.handler, middleware.AccessLogConfig{
				Logger: discardLogger(),
				Observer: observerFunc(func(record middleware.AccessRecord) {
					copied := record
					observed = &copied
				}),
			})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/empty", nil))

			if observed == nil {
				t.Fatal("observer not called")
			}
			if observed.Status != tc.wantStatus || observed.BytesWritten != tc.wantBytes {
				t.Fatalf("observed = %+v, want status %d bytes %d", *observed, tc.wantStatus, tc.wantBytes)
			}
		})
	}
}

func TestAccessLogNilNextAndFlushPassthrough(t *testing.T) {
	rec := httptest.NewRecorder()
	middleware.AccessLog(nil, middleware.AccessLogConfig{Logger: discardLogger()}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("nil next status = %d, want 404", rec.Code)
	}

	handler := middleware.AccessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush: %v", err)
		}
	}), middleware.AccessLogConfig{Logger: discardLogger()})
	flushRec := httptest.NewRecorder()
	handler.ServeHTTP(flushRec, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if !flushRec.Flushed {
		t.Fatal("underlying Flusher was not invoked")
	}
	if flushRec.Code != http.StatusOK {
		t.Fatalf("flushed status = %d, want 200", flushRec.Code)
	}
}
