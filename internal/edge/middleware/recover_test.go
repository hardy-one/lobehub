package middleware_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/edge/middleware"
)

func decodeJSONLogs(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestRecoverCatchesPanicReturns500AndLogsStructured(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	handler := middleware.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom-secret")
	}), middleware.RecoverConfig{Logger: logger})
	wrapped := middleware.RequestMeta(handler)

	req := httptest.NewRequest(http.MethodPost, "/lobehub.v1.test.PanicService/Boom", nil)
	req.Header.Set(middleware.HeaderRequestID, "req-panic-1")
	req.Header.Set(middleware.HeaderTraceparent, testTraceparent)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := rec.Body.String(); got != "internal error\n" {
		t.Fatalf("body = %q, want %q", got, "internal error\n")
	}
	if rec.Header().Get(middleware.HeaderRequestID) != "req-panic-1" {
		t.Fatalf("missing request id on panic response: %v", rec.Header())
	}

	records := decodeJSONLogs(t, &buf)
	if len(records) != 1 {
		t.Fatalf("log records = %d, want 1: %s", len(records), buf.String())
	}
	record := records[0]
	if record["msg"] != "edge panic recovered" {
		t.Fatalf("msg = %v", record["msg"])
	}
	if record["request_id"] != "req-panic-1" {
		t.Fatalf("request_id = %v", record["request_id"])
	}
	if record["trace_id"] != testTraceID {
		t.Fatalf("trace_id = %v, want %s", record["trace_id"], testTraceID)
	}
	if record["method"] != http.MethodPost {
		t.Fatalf("method = %v", record["method"])
	}
	if record["path"] != "/lobehub.v1.test.PanicService/Boom" {
		t.Fatalf("path = %v", record["path"])
	}
	if record["panic"] != "boom-secret" {
		t.Fatalf("panic = %v", record["panic"])
	}
	stack, ok := record["stack"].(string)
	if !ok || !strings.Contains(stack, "goroutine") || !strings.Contains(stack, "middleware_test") {
		t.Fatalf("stack = %v, want goroutine stack", record["stack"])
	}
}

func TestRecoverPassesNormalResponsesThrough(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	handler := middleware.Recover(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Normal", "yes")
		w.WriteHeader(http.StatusNoContent)
	}), middleware.RecoverConfig{Logger: logger})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if rec.Header().Get("X-Normal") != "yes" {
		t.Fatalf("normal response header lost: %v", rec.Header())
	}
	if buf.Len() != 0 {
		t.Fatalf("normal response logged a panic: %s", buf.String())
	}
}

func TestRecoverUsesCustomWriteError(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	called := 0

	handler := middleware.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}), middleware.RecoverConfig{
		Logger: logger,
		WriteError: func(w http.ResponseWriter, _ *http.Request) {
			called++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"internal"}`))
		},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/panic", nil))

	if called != 1 {
		t.Fatalf("WriteError calls = %d, want 1", called)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if rec.Body.String() != `{"code":"internal"}` {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if records := decodeJSONLogs(t, &buf); len(records) != 1 {
		t.Fatalf("log records = %d, want 1", len(records))
	}
}

func TestRecoverDoesNotRewriteHeadersAfterWrite(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	writeErrCalled := false

	handler := middleware.Recover(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("partial"))
		panic("late panic")
	}), middleware.RecoverConfig{
		Logger: logger,
		WriteError: func(http.ResponseWriter, *http.Request) {
			writeErrCalled = true
		},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/late", nil))

	if writeErrCalled {
		t.Fatal("WriteError must not run after response headers were written")
	}
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	if rec.Body.String() != "partial" {
		t.Fatalf("body = %q, want partial", rec.Body.String())
	}
	records := decodeJSONLogs(t, &buf)
	if len(records) != 1 || records[0]["panic"] != "late panic" {
		t.Fatalf("log records = %+v", records)
	}
}

func TestRecoverNilNext(t *testing.T) {
	rec := httptest.NewRecorder()
	middleware.Recover(nil, middleware.RecoverConfig{Logger: discardLogger()}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
