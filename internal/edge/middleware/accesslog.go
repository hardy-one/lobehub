package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

// AccessRecord is one structured access-log/observer record. It intentionally
// contains request metadata only, never request bodies or credentials.
type AccessRecord struct {
	RequestID    string
	TraceID      string
	Traceparent  string
	Method       string
	Path         string
	Status       int
	Duration     time.Duration
	BytesWritten int64
	RemoteAddr   string
}

// Observer receives one AccessRecord per completed request. Implementations
// may use it to feed metrics or audit pipelines; it runs on the request path
// and should be fast and non-blocking.
type Observer interface {
	ObserveRequest(AccessRecord)
}

// AccessLogConfig configures structured access logging.
type AccessLogConfig struct {
	// Logger emits one structured entry per request. Nil uses slog.Default().
	Logger *slog.Logger
	// Observer optionally receives the same AccessRecord.
	Observer Observer
	// Clock optionally injects monotonic request timing for tests.
	Clock func() time.Time
}

// AccessLog logs method, path, status, duration and request id for every
// request. It is placed outside Recover so recovered panics log their final 500
// status.
func AccessLog(next http.Handler, cfg AccessLogConfig) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := clock()
		recorder := newResponseRecorder(w)
		defer func() {
			duration := clock().Sub(start)
			if duration < 0 {
				duration = 0
			}
			meta, _ := RequestMetaFromContext(r.Context())
			requestID := meta.RequestID
			if requestID == "" {
				requestID = r.Header.Get(HeaderRequestID)
			}
			record := AccessRecord{
				RequestID:    requestID,
				TraceID:      meta.TraceID,
				Traceparent:  meta.Traceparent,
				Method:       r.Method,
				Path:         r.URL.Path,
				Status:       recorder.statusCode(),
				Duration:     duration,
				BytesWritten: recorder.bytes,
				RemoteAddr:   r.RemoteAddr,
			}
			logger.InfoContext(
				r.Context(),
				"edge request",
				slog.String(LogKeyRequestID, record.RequestID),
				slog.String(LogKeyTraceID, record.TraceID),
				slog.String("method", record.Method),
				slog.String("path", record.Path),
				slog.Int("status", record.Status),
				slog.Duration("duration", record.Duration),
				slog.Float64("duration_ms", float64(record.Duration)/float64(time.Millisecond)),
				slog.Int64("bytes", record.BytesWritten),
			)
			if cfg.Observer != nil {
				cfg.Observer.ObserveRequest(record)
			}
		}()
		next.ServeHTTP(recorder, r)
	})
}
