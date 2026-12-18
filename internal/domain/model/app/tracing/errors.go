package tracing

import (
	"errors"
)

var (
	// ErrNotFound reports that no tracing row matched the id and caller scope.
	ErrNotFound = errors.New("tracing: not found")
	// ErrDBFailure reports a database operation failure.
	ErrDBFailure = errors.New("tracing: database failure")
	// ErrInvalidInput reports a caller input that failed baseline validation.
	ErrInvalidInput = errors.New("tracing: invalid input")
)

// ErrorKind is the stable category of a tracing service error.
type ErrorKind string

const (
	// ErrorKindNotFound maps to a missing or out-of-scope tracing row.
	ErrorKindNotFound ErrorKind = "not_found"
	// ErrorKindDBFailure maps to a database outage or query failure.
	ErrorKindDBFailure ErrorKind = "db_failure"
	// ErrorKindInvalidInput maps to validation failures formerly handled by
	// the tRPC router's zod schema.
	ErrorKindInvalidInput ErrorKind = "invalid_input"
)

// Error is the typed error returned by TracingService. Error() returns only a
// caller-safe message; the underlying cause is reachable through Unwrap for
// internal logging and never appears in Error().
type Error struct {
	Kind    ErrorKind
	Message string
	cause   error
}

// Error implements error without echoing the wrapped cause.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap exposes the cause to errors.Is/errors.As for internal classification.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Is lets errors.Is(err, ErrNotFound/ErrDBFailure/ErrInvalidInput) match by Kind.
func (e *Error) Is(target error) bool {
	if e == nil {
		return false
	}
	switch e.Kind {
	case ErrorKindNotFound:
		return target == ErrNotFound
	case ErrorKindDBFailure:
		return target == ErrDBFailure
	case ErrorKindInvalidInput:
		return target == ErrInvalidInput
	default:
		return false
	}
}

// KindOf extracts the typed error kind from err.
func KindOf(err error) (ErrorKind, bool) {
	var typed *Error
	if errors.As(err, &typed) && typed != nil {
		return typed.Kind, true
	}
	return "", false
}

// IsNotFound reports whether err is a typed not-found error.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

// IsDBFailure reports whether err is a typed database failure.
func IsDBFailure(err error) bool {
	return errors.Is(err, ErrDBFailure)
}

// IsInvalidInput reports whether err is a typed validation error.
func IsInvalidInput(err error) bool {
	return errors.Is(err, ErrInvalidInput)
}

func invalidInput(message string) *Error {
	return &Error{Kind: ErrorKindInvalidInput, Message: message}
}

func notFound() *Error {
	return &Error{Kind: ErrorKindNotFound, Message: "tracing row not found"}
}

type operationError struct {
	operation string
	cause     error
}

func (e *operationError) Error() string {
	if e == nil {
		return "tracing"
	}
	return "tracing: " + e.operation
}

func (e *operationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

func dbFailure(operation string, cause error) *Error {
	return &Error{
		Kind:    ErrorKindDBFailure,
		Message: "tracing storage unavailable",
		cause:   &operationError{operation: operation, cause: cause},
	}
}
