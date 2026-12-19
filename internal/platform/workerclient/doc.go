// Package workerclient is the Go gRPC client for the Rust lobe-worker
// WorkerService (proto/lobehub/internal/v1/worker.proto): the 11 parse/media
// RPCs plus FtsSyncDrain and FtsSyncStatus (13 unary RPCs). The collab and
// FtsReindexStatus RPCs remain outside this client.
//
// It is an infrastructure adapter under internal/platform: domain packages
// depend on their own ports and adapters translate to this client. It never
// performs a local fallback — any transport, timeout, cancellation or server
// error is returned to the caller as a typed *Error.
//
// # Configuration
//
// Config carries the target address, dial/call timeouts, message size limit
// and transport security settings. ConfigFromEnv reads:
//
//	LOBE_WORKER_ADDR                 target address (default 127.0.0.1:50051)
//	LOBE_WORKER_DIAL_TIMEOUT_MS      per-connection-attempt timeout (default 10000)
//	LOBE_WORKER_DEFAULT_TIMEOUT_MS   default per-call timeout (default 30000)
//	LOBE_WORKER_MAX_MESSAGE_SIZE     max send/receive message bytes (default 80 MiB)
//	LOBE_WORKER_TLS                  force TLS for loopback targets too (bool)
//	LOBE_WORKER_INSECURE             explicitly allow plaintext to non-loopback targets (bool)
//	LOBE_WORKER_TLS_SERVER_NAME      TLS SNI/verification server name override
//	LOBE_WORKER_TLS_CA_FILE          PEM file with extra root CAs
//
// Comparison with the Rust worker (workers/crates/lobe-worker/src/config.rs):
//
//   - The worker binds LOBE_WORKER_LISTEN_ADDR (default 127.0.0.1:50051).
//     The client target variable is LOBE_WORKER_ADDR; its default matches the
//     worker's default listen address.
//   - LOBE_WORKER_DEFAULT_TIMEOUT_MS and LOBE_WORKER_MAX_MESSAGE_SIZE share
//     names and defaults with the worker (30s and 80 MiB). The worker caps
//     request timeouts at LOBE_WORKER_MAX_TIMEOUT_MS (300s) and also honours
//     the standard grpc-timeout header, which gRPC derives from the client
//     context deadline.
//   - The worker serves plaintext Tonic today. Therefore a non-loopback target
//     requires TLS by default, and plaintext to a non-loopback target is only
//     allowed when Insecure is set explicitly (LOBE_WORKER_INSECURE=1). A
//     loopback target defaults to plaintext unless TLS is requested.
//
// Dialing uses grpc.NewClient (lazy). DialTimeout bounds each connection
// attempt through grpc.ConnectParams.MinConnectTimeout; it does not block New.
//
// # Timeouts and cancellation
//
// Every call applies Config.DefaultTimeout only when the caller context has no
// deadline. A caller deadline always wins, and a per-call WithTimeout overrides
// the default when the context has no deadline. Cancelling the context cancels
// the RPC immediately. WithMetadata appends outgoing gRPC metadata for one call.
//
// # Trace propagation
//
// When the call context carries a valid OpenTelemetry span context, the client
// injects W3C trace context metadata (traceparent and, when present, tracestate)
// into the outgoing gRPC metadata using the standard OTel TraceContext
// propagator. No traceparent is generated when the context has no valid span.
//
// # Error mapping
//
// Non-nil gRPC errors are mapped to *Error, which preserves the status code,
// server message, RPC method name and the original error as its cause. The
// client never includes request payloads in errors it creates, and URL
// userinfo / secret-like key-value pairs are redacted from status text.
// Callers can use
// errors.As with *Error, errors.Is with the package sentinels (ErrInvalidArgument,
// ErrResourceExhausted, ErrDeadlineExceeded, ErrCanceled, ErrUnavailable,
// ErrUnimplemented, ErrInternal, ErrUnknown, ErrClosed), and errors.As with
// *status.Status through Unwrap.
//
// Retryable reports whether an error is safe to retry with a fresh context:
//
//	code             Retryable  rationale
//	Unavailable      true       network/transport failure or worker restarting
//	DeadlineExceeded true       timeout is transient; retry with a fresh budget
//	ResourceExhausted false     worker concurrency permits are saturated (or the
//	                            client message size limit was exceeded). Immediate
//	                            retries amplify overload; callers that must retry
//	                            should apply backoff/jitter and a fresh budget.
//	Canceled         false      caller cancellation or closed client
//	InvalidArgument  false      request is invalid and will not succeed unchanged
//	Unimplemented    false      method is not supported by this worker build
//	Internal         false      server fault; not safe to retry blindly
//	others           false
package workerclient
