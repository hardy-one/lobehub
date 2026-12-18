package kernel

import (
	"errors"
	"fmt"

	commonv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/common/v1"
)

// Common machine-readable error codes. They are strings on the wire to match
// lobehub.common.v1.ErrorDetail.code.
const (
	CodeInvalidArgument  = "invalid_argument"
	CodeUnauthenticated  = "unauthenticated"
	CodePermissionDenied = "permission_denied"
	CodeNotFound         = "not_found"
	CodeConflict         = "conflict"
	CodeRateLimited      = "rate_limited"
	CodeInternal         = "internal"
	CodeUnavailable      = "unavailable"
)

// ErrorDetail is the domain-side mirror of the proto
// lobehub.common.v1.ErrorDetail message.
type ErrorDetail struct {
	Code    string
	Message string
	TraceID string
}

// Error is a structured, traceable error carrying an ErrorDetail plus an
// optional wrapped cause.
type Error struct {
	Code    string
	Message string
	TraceID string
	cause   error
}

// NewError constructs an Error with a machine-readable code and message.
func NewError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Errorf constructs an Error with a formatted message.
func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// WrapError constructs an Error that wraps cause.
func WrapError(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Code == "" {
		return e.Message
	}
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// Unwrap returns the wrapped cause, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// WithTraceID returns a copy of the error with traceID attached. The receiver
// is not mutated.
func (e *Error) WithTraceID(traceID string) *Error {
	if e == nil {
		return nil
	}
	clone := *e
	clone.TraceID = traceID
	return &clone
}

// Detail returns the ErrorDetail projection of the error.
func (e *Error) Detail() ErrorDetail {
	if e == nil {
		return ErrorDetail{}
	}
	return ErrorDetail{Code: e.Code, Message: e.Message, TraceID: e.TraceID}
}

// ToProto converts the error to the proto ErrorDetail payload.
func (e *Error) ToProto() *commonv1.ErrorDetail {
	if e == nil {
		return nil
	}
	return e.Detail().ToProto()
}

// NewErrorFromDetail builds an Error from an ErrorDetail.
func NewErrorFromDetail(d ErrorDetail) *Error {
	return &Error{Code: d.Code, Message: d.Message, TraceID: d.TraceID}
}

// Err returns the Error representation of the detail.
func (d ErrorDetail) Err() *Error {
	return NewErrorFromDetail(d)
}

// ToProto converts an ErrorDetail to the proto message.
func (d ErrorDetail) ToProto() *commonv1.ErrorDetail {
	return &commonv1.ErrorDetail{
		Code:    d.Code,
		Message: d.Message,
		TraceId: d.TraceID,
	}
}

// ErrorDetailFromProto converts the proto message into an ErrorDetail.
func ErrorDetailFromProto(pb *commonv1.ErrorDetail) ErrorDetail {
	if pb == nil {
		return ErrorDetail{}
	}
	return ErrorDetail{
		Code:    pb.GetCode(),
		Message: pb.GetMessage(),
		TraceID: pb.GetTraceId(),
	}
}

// ErrorFromProto converts the proto message into an Error.
func ErrorFromProto(pb *commonv1.ErrorDetail) *Error {
	if pb == nil {
		return nil
	}
	return NewErrorFromDetail(ErrorDetailFromProto(pb))
}

// AsError extracts a *kernel.Error from an error chain, if present.
func AsError(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// DetailOf converts any error into an ErrorDetail. A *kernel.Error keeps its
// code/message/trace id; any other error is mapped to CodeInternal with the
// configured traceID.
func DetailOf(err error, traceID string) ErrorDetail {
	if err == nil {
		return ErrorDetail{}
	}
	if ke, ok := AsError(err); ok {
		detail := ke.Detail()
		if detail.TraceID == "" {
			detail.TraceID = traceID
		}
		return detail
	}
	return ErrorDetail{Code: CodeInternal, Message: err.Error(), TraceID: traceID}
}
