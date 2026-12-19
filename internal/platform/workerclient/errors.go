package workerclient

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Sentinel errors for errors.Is checks against *Error values returned by this
// package. They correspond to gRPC status codes; the concrete status code and
// server message remain available through *Error.
var (
	ErrInvalidArgument   = errors.New("workerclient: invalid argument")
	ErrResourceExhausted = errors.New("workerclient: resource exhausted")
	ErrDeadlineExceeded  = errors.New("workerclient: deadline exceeded")
	ErrCanceled          = errors.New("workerclient: canceled")
	ErrUnavailable       = errors.New("workerclient: unavailable")
	ErrUnimplemented     = errors.New("workerclient: unimplemented")
	ErrInternal          = errors.New("workerclient: internal")
	ErrUnknown           = errors.New("workerclient: unknown")
	// ErrClosed is matched by calls made after Close, or on a nil client.
	ErrClosed = errors.New("workerclient: client closed")
)

// Error is the typed error returned for every failed WorkerService call.
// Op is the RPC short name (for example "ParseDocument"). Message is the gRPC
// status message; request payloads are never added by this package.
type Error struct {
	Op      string
	Code    codes.Code
	Message string
	cause   error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	op := e.Op
	if op == "" {
		op = "call"
	}
	if e.Message == "" {
		return fmt.Sprintf("workerclient: %s: rpc error: code = %s", op, e.Code)
	}
	return fmt.Sprintf("workerclient: %s: rpc error: code = %s desc = %s", op, e.Code, e.Message)
}

// Unwrap returns the underlying gRPC/context error so errors.As can inspect it.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Is allows errors.Is(err, ErrInvalidArgument) and friends, as well as
// errors.Is(err, ErrClosed) for calls after Close.
func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if target == ErrClosed {
		return errors.Is(e.cause, ErrClosed)
	}
	return target == sentinelForCode(e.Code)
}

// GRPCStatus preserves status details for status.FromError/status.Convert.
func (e *Error) GRPCStatus() *status.Status {
	if e == nil {
		return status.New(codes.Unknown, "")
	}
	if e.cause != nil {
		if st, ok := status.FromError(e.cause); ok {
			return st
		}
	}
	return status.New(e.Code, e.Message)
}

// Retryable reports whether this error is safe to retry with a fresh context.
// See the package documentation for the per-code rationale.
func (e *Error) Retryable() bool {
	if e == nil {
		return false
	}
	return isRetryableCode(e.Code)
}

// Retryable reports whether err is a *Error whose status code is considered
// retryable with a fresh context. Non-*Error values return false.
func Retryable(err error) bool {
	var target *Error
	if errors.As(err, &target) {
		return target.Retryable()
	}
	return false
}

// Code returns the gRPC status code for err. It returns codes.OK for nil and
// codes.Unknown when err is not a *Error (or otherwise has no gRPC status).
func Code(err error) codes.Code {
	if err == nil {
		return codes.OK
	}
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}
	if st, ok := status.FromError(err); ok {
		return st.Code()
	}
	return codes.Unknown
}

func sentinelForCode(code codes.Code) error {
	switch code {
	case codes.InvalidArgument:
		return ErrInvalidArgument
	case codes.ResourceExhausted:
		return ErrResourceExhausted
	case codes.DeadlineExceeded:
		return ErrDeadlineExceeded
	case codes.Canceled:
		return ErrCanceled
	case codes.Unavailable:
		return ErrUnavailable
	case codes.Unimplemented:
		return ErrUnimplemented
	case codes.Internal:
		return ErrInternal
	case codes.Unknown:
		return ErrUnknown
	default:
		return nil
	}
}

func isRetryableCode(code codes.Code) bool {
	switch code {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	default:
		return false
	}
}

// mapError wraps a gRPC/transport error as *Error without duplicating errors
// already typed by this package.
func mapError(op string, err error) error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		return existing
	}

	code := codes.Unknown
	message := err.Error()
	if st, ok := status.FromError(err); ok {
		code = st.Code()
		message = sanitizeMessage(st.Message())
	} else {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			code = codes.DeadlineExceeded
		case errors.Is(err, context.Canceled):
			code = codes.Canceled
		}
		message = sanitizeMessage(message)
	}
	return &Error{Op: op, Code: code, Message: message, cause: err}
}

var (
	urlCredentialPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/\s@]+)@`)
	bareUserinfoPattern  = regexp.MustCompile(`([^\s/:@]+:[^\s/@]+)@`)
	authHeaderPattern    = regexp.MustCompile(`(?i)\b(authorization)\s*:\s*(?:bearer|basic)\s+\S+`)
	secretKVPattern      = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:passw(?:or)?d|pwd|secret|token|api[_-]?key))\s*[=:]\s*([^\s,;&]+)`)
)

// sanitizeMessage removes URL userinfo and common secret key/value pairs from
// server or transport text before it is stored on *Error. Connection failures
// can embed the dial target; this keeps that text from leaking credentials
// while preserving the rest of the diagnostic.
func sanitizeMessage(message string) string {
	if message == "" {
		return ""
	}
	message = urlCredentialPattern.ReplaceAllString(message, "${1}***@")
	message = bareUserinfoPattern.ReplaceAllString(message, "***@")
	message = authHeaderPattern.ReplaceAllString(message, "${1}: ***")
	message = secretKVPattern.ReplaceAllString(message, "${1}=***")
	return message
}

// RedactSensitiveText applies the same URL-userinfo and secret key/value
// redaction used for *Error messages. Adapters that persist or log transport
// failures can use it to keep credentials out of job rows and logs.
func RedactSensitiveText(message string) string {
	return sanitizeMessage(message)
}

func closedError(op string) *Error {
	return &Error{
		Op:      op,
		Code:    codes.Canceled,
		Message: "workerclient: client is closed",
		cause:   ErrClosed,
	}
}

func invalidArgumentError(op, message string) *Error {
	return &Error{Op: op, Code: codes.InvalidArgument, Message: message}
}
