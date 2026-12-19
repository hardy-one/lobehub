package app

import "errors"

// ErrorKind is the stable category of an app-layer error. The future gRPC/API
// adapter maps it onto transport codes without inspecting SQL or store errors.
type ErrorKind string

const (
	ErrorKindBadRequest         ErrorKind = "BAD_REQUEST"
	ErrorKindNotFound           ErrorKind = "NOT_FOUND"
	ErrorKindForbidden          ErrorKind = "FORBIDDEN"
	ErrorKindUnauthenticated    ErrorKind = "UNAUTHENTICATED"
	ErrorKindFailedPrecondition ErrorKind = "FAILED_PRECONDITION"
	ErrorKindAlreadyExists      ErrorKind = "ALREADY_EXISTS"
	ErrorKindInternal           ErrorKind = "INTERNAL"
)

// Error is the typed error returned by the resource permission service.
// Message is safe to expose to callers; the underlying cause (which may contain
// SQL/store details) is only reachable through Unwrap for internal logging.
type Error struct {
	kind    ErrorKind
	message string
	cause   error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Unwrap exposes the wrapped cause to errors.Is/errors.As for logging.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Kind returns the error category.
func (e *Error) Kind() ErrorKind {
	if e == nil {
		return ""
	}
	return e.kind
}

// Message returns the caller-safe message.
func (e *Error) Message() string {
	if e == nil {
		return ""
	}
	return e.message
}

// ErrorKindOf extracts the app-layer error kind from err.
func ErrorKindOf(err error) (ErrorKind, bool) {
	var appErr *Error
	if errors.As(err, &appErr) && appErr != nil {
		return appErr.kind, true
	}
	return "", false
}

// IsNotFound reports whether err is an app NOT_FOUND error.
func IsNotFound(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindNotFound
}

// IsForbidden reports whether err is an app FORBIDDEN error.
func IsForbidden(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindForbidden
}

// IsAlreadyExists reports whether err is an app ALREADY_EXISTS error.
func IsAlreadyExists(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindAlreadyExists
}

// IsBadRequest reports whether err is an app BAD_REQUEST error.
func IsBadRequest(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindBadRequest
}

// IsInternal reports whether err is an app INTERNAL error.
func IsInternal(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindInternal
}

func badRequest(message string) *Error {
	return &Error{kind: ErrorKindBadRequest, message: message}
}

func notFound() *Error {
	return &Error{kind: ErrorKindNotFound, message: "Resource not found"}
}

func notFoundMessage(message string) *Error {
	return &Error{kind: ErrorKindNotFound, message: message}
}

func failedPrecondition(message string) *Error {
	return &Error{kind: ErrorKindFailedPrecondition, message: message}
}

func alreadyExists(message string) *Error {
	return &Error{kind: ErrorKindAlreadyExists, message: message}
}

func forbidden(message string) *Error {
	return &Error{kind: ErrorKindForbidden, message: message}
}

func unauthenticated(message string) *Error {
	return &Error{kind: ErrorKindUnauthenticated, message: message}
}

func internalError(operation string, cause error) *Error {
	wrapped := cause
	if operation != "" {
		wrapped = &operationError{operation: operation, cause: cause}
	}
	return &Error{kind: ErrorKindInternal, message: "internal error", cause: wrapped}
}

// operationError keeps operation context out of Error() while preserving the
// cause chain for logs. It is unexported so callers only see *app.Error.
type operationError struct {
	operation string
	cause     error
}

func (e *operationError) Error() string {
	if e == nil {
		return "identity/app"
	}
	return "identity/app: " + e.operation
}

func (e *operationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}
