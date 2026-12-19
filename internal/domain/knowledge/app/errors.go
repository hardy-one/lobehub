package app

import "errors"

// ErrorKind is the stable category of an app-layer error. It mirrors the
// baseline tRPC error code families used by writeFlow.ts and the services it
// calls; a future ConnectRPC/API adapter maps it onto wire status codes
// without inspecting database or port errors.
type ErrorKind string

const (
	// ErrorKindBadRequest mirrors tRPC BAD_REQUEST: parent-guard refusals
	// (DOCUMENT_PARENT_*), invalid serialized editorData and the per-document
	// character limit refusal.
	ErrorKindBadRequest ErrorKind = "BAD_REQUEST"
	// ErrorKindNotFound mirrors tRPC NOT_FOUND: a parent document that does
	// not exist or is not visible in the caller's workspace.
	ErrorKindNotFound ErrorKind = "NOT_FOUND"
	// ErrorKindForbidden mirrors tRPC FORBIDDEN: restricted knowledge-base
	// content and knowledge bases the caller cannot browse.
	ErrorKindForbidden ErrorKind = "FORBIDDEN"
	// ErrorKindUnauthenticated mirrors tRPC UNAUTHORIZED.
	ErrorKindUnauthenticated ErrorKind = "UNAUTHORIZED"
	// ErrorKindConflict mirrors tRPC CONFLICT: edit locks and optimistic
	// version mismatches raised by the room/update writer.
	ErrorKindConflict ErrorKind = "CONFLICT"
	// ErrorKindPreconditionFailed mirrors tRPC PRECONDITION_FAILED: a live
	// room that cannot take conditional writes.
	ErrorKindPreconditionFailed ErrorKind = "PRECONDITION_FAILED"
	// ErrorKindUnimplemented marks an explicitly deferred native capability
	// whose baseline depends on external infrastructure outside the current
	// delivery (for example background workflow scheduling).
	ErrorKindUnimplemented ErrorKind = "UNIMPLEMENTED"
	// ErrorKindInternal mirrors an uncaught baseline error (database or
	// upstream failure). The caller-safe message stays generic; the cause is
	// available through Unwrap for logging and errors.Is/As.
	ErrorKindInternal ErrorKind = "INTERNAL"
)

// Error is the typed error returned by the knowledge app layer. Message is
// safe to expose to callers; the underlying cause is only reachable through
// Unwrap. Data carries structured refusal details for callers that need them
// (currently the DocumentCharLimitExceeded payload).
//
// Port implementations may return *Error to signal a baseline TRPC code (for
// example a knowledge-base access port returning NewForbiddenError with the
// baseline message). The write-flow helpers propagate such typed errors
// unchanged; untyped port errors become ErrorKindInternal.
type Error struct {
	kind    ErrorKind
	message string
	cause   error
	data    any
}

// Error implements error. It returns the baseline message (for example
// "Parent document not found" or "DOCUMENT_PARENT_SELF").
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Unwrap exposes the wrapped cause to errors.Is/errors.As.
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

// Data returns the structured refusal payload, if any.
func (e *Error) Data() any {
	if e == nil {
		return nil
	}
	return e.data
}

// NewError builds a typed error with an explicit kind and caller-safe message.
func NewError(kind ErrorKind, message string) *Error {
	return &Error{kind: kind, message: message}
}

// NewBadRequestError builds a BAD_REQUEST error.
func NewBadRequestError(message string) *Error {
	return &Error{kind: ErrorKindBadRequest, message: message}
}

// NewNotFoundError builds a NOT_FOUND error.
func NewNotFoundError(message string) *Error {
	return &Error{kind: ErrorKindNotFound, message: message}
}

// NewForbiddenError builds a FORBIDDEN error.
func NewForbiddenError(message string) *Error {
	return &Error{kind: ErrorKindForbidden, message: message}
}

// NewUnauthenticatedError builds an UNAUTHORIZED error.
func NewUnauthenticatedError(message string) *Error {
	return &Error{kind: ErrorKindUnauthenticated, message: message}
}

// NewConflictError builds a CONFLICT error.
func NewConflictError(message string) *Error {
	return &Error{kind: ErrorKindConflict, message: message}
}

// NewPreconditionFailedError builds a PRECONDITION_FAILED error.
func NewPreconditionFailedError(message string) *Error {
	return &Error{kind: ErrorKindPreconditionFailed, message: message}
}

// NewUnimplementedError builds an UNIMPLEMENTED error.
func NewUnimplementedError(message string) *Error {
	return &Error{kind: ErrorKindUnimplemented, message: message}
}

// NewInternalError builds an INTERNAL error wrapping cause.
func NewInternalError(cause error) *Error {
	return internalError("", cause)
}

// AsError extracts an *Error from an error chain.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) && target != nil {
		return target, true
	}
	return nil, false
}

// ErrorKindOf extracts the app-layer error kind from err.
func ErrorKindOf(err error) (ErrorKind, bool) {
	target, ok := AsError(err)
	if !ok {
		return "", false
	}
	return target.kind, true
}

// IsBadRequest reports whether err is an app BAD_REQUEST error.
func IsBadRequest(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindBadRequest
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

// IsConflict reports whether err is an app CONFLICT error.
func IsConflict(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindConflict
}

// IsInternal reports whether err is an app INTERNAL error.
func IsInternal(err error) bool {
	kind, ok := ErrorKindOf(err)
	return ok && kind == ErrorKindInternal
}

// Config/port errors returned when a required dependency is missing. They are
// wrapped in an INTERNAL app error so callers can detect them with errors.Is.
var (
	ErrDocumentWriteContextRequired = errors.New("knowledge/app: document write context is required")
	ErrDocumentLookupRequired       = errors.New("knowledge/app: document lookup is required")
	ErrDocumentWriterRequired       = errors.New("knowledge/app: document writer is required")
	ErrRoomWriterRequired           = errors.New("knowledge/app: room writer is required")
	ErrKnowledgeBaseAccessRequired  = errors.New("knowledge/app: knowledge base access port is required")
	ErrResourceMetaReaderRequired   = errors.New("knowledge/app: resource meta reader is required")
	ErrResourcePermissionRequired   = errors.New("knowledge/app: resource permission writer is required")
)

func configError(err error) *Error {
	return &Error{kind: ErrorKindInternal, message: err.Error(), cause: err}
}

func internalError(operation string, cause error) *Error {
	wrapped := cause
	if operation != "" {
		wrapped = &operationError{operation: operation, cause: cause}
	}
	return &Error{kind: ErrorKindInternal, message: "internal error", cause: wrapped}
}

type operationError struct {
	operation string
	cause     error
}

func (e *operationError) Error() string {
	if e == nil {
		return "knowledge/app"
	}
	return "knowledge/app: " + e.operation
}

func (e *operationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}
