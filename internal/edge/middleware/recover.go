package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// RecoverConfig configures panic recovery.
type RecoverConfig struct {
	// Logger receives the structured panic log entry. Nil uses slog.Default().
	Logger *slog.Logger
	// WriteError writes the client-facing error response. Nil writes a plain
	// 500 "internal error" response. It is only called when no response headers
	// have been written yet.
	WriteError func(w http.ResponseWriter, r *http.Request)
}

// Recover catches handler panics, logs a structured record and returns HTTP
// 500. Normal responses pass through unchanged; once response headers have
// been written the panic is logged but cannot change the status.
func Recover(next http.Handler, cfg RecoverConfig) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := newResponseRecorder(w)
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			meta, _ := RequestMetaFromContext(r.Context())
			logger.ErrorContext(
				r.Context(),
				"edge panic recovered",
				slog.String(LogKeyRequestID, meta.RequestID),
				slog.String(LogKeyTraceID, meta.TraceID),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.String("panic", fmt.Sprint(recovered)),
				slog.String("stack", string(debug.Stack())),
			)
			if recorder.wroteHeader {
				return
			}
			if cfg.WriteError != nil {
				cfg.WriteError(recorder, r)
				return
			}
			http.Error(recorder, "internal error", http.StatusInternalServerError)
		}()
		next.ServeHTTP(recorder, r)
	})
}
