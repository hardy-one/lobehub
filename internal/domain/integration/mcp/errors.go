package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrorKind is the stable public classification of an MCP failure.
type ErrorKind string

const (
	ErrorKindProtocol           ErrorKind = "protocol"
	ErrorKindNetwork            ErrorKind = "network"
	ErrorKindTimeout            ErrorKind = "timeout"
	ErrorKindCanceled           ErrorKind = "canceled"
	ErrorKindUserDeclined       ErrorKind = "user_declined"
	ErrorKindAuth               ErrorKind = "auth"
	ErrorKindInvalidArgument    ErrorKind = "invalid_argument"
	ErrorKindNotFound           ErrorKind = "not_found"
	ErrorKindConflict           ErrorKind = "conflict"
	ErrorKindFailedPrecondition ErrorKind = "failed_precondition"
	ErrorKindUnsupported        ErrorKind = "unsupported"
	ErrorKindInternal           ErrorKind = "internal"
)

// Error is a sanitized MCP error. It deliberately carries no raw cause or
// upstream message, so credentials, internal URLs and panic details cannot
// reach callers or logs.
type Error struct {
	Kind    ErrorKind `json:"kind"`
	Message string    `json:"message"`
	Code    int       `json:"code,omitempty"`
	Op      string    `json:"op,omitempty"`
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Op != "" {
		return fmt.Sprintf("mcp %s: %s: %s", e.Op, e.Kind, e.Message)
	}
	return fmt.Sprintf("mcp %s: %s", e.Kind, e.Message)
}

// Is links timeout and cancellation errors to context sentinels without
// retaining the underlying cause.
func (e *Error) Is(target error) bool {
	if e == nil {
		return false
	}
	switch target {
	case context.DeadlineExceeded:
		return e.Kind == ErrorKindTimeout
	case context.Canceled:
		return e.Kind == ErrorKindCanceled
	default:
		return false
	}
}

// ErrorKindOf extracts the classification from err.
func ErrorKindOf(err error) (ErrorKind, bool) {
	var mcpErr *Error
	if errors.As(err, &mcpErr) && mcpErr != nil {
		return mcpErr.Kind, true
	}
	return "", false
}

// jsonRPCError is an internal JSON-RPC failure with an optional raw data
// payload. Its Error string never includes the server message or data.
type jsonRPCError struct {
	code int
	data []byte
}

func (e *jsonRPCError) Error() string {
	if e == nil {
		return ""
	}
	return "MCP JSON-RPC error (" + fmt.Sprintf("%d", e.code) + ")"
}

// transportClosedError marks a locally closed transport.
var transportClosedError = errors.New("MCP transport closed")

func normalizeError(op string, err error) *Error {
	if err == nil {
		return nil
	}
	var mcpErr *Error
	if errors.As(err, &mcpErr) && mcpErr != nil {
		if mcpErr.Op == "" {
			copied := *mcpErr
			copied.Op = op
			return &copied
		}
		return mcpErr
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: ErrorKindTimeout, Op: op, Message: "MCP request timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Kind: ErrorKindCanceled, Op: op, Message: "MCP request canceled"}
	}
	var rpcErr *jsonRPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return &Error{
			Kind:    ErrorKindProtocol,
			Op:      op,
			Code:    rpcErr.code,
			Message: "MCP protocol error",
		}
	}
	if errors.Is(err, transportClosedError) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return &Error{Kind: ErrorKindNetwork, Op: op, Message: "MCP connection closed"}
	}
	return &Error{Kind: ErrorKindNetwork, Op: op, Message: "MCP connection failed"}
}

func contextError(op string, ctxErr error) *Error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return &Error{Kind: ErrorKindTimeout, Op: op, Message: "MCP request timed out"}
	}
	return &Error{Kind: ErrorKindCanceled, Op: op, Message: "MCP request canceled"}
}

func protocolError(op, message string) *Error {
	return &Error{Kind: ErrorKindProtocol, Op: op, Message: message}
}

func invalidArgumentError(op, message string) *Error {
	return &Error{Kind: ErrorKindInvalidArgument, Op: op, Message: message}
}

func httpStatusError(op string, status int) *Error {
	if status == 401 || status == 403 {
		return &Error{
			Kind:    ErrorKindAuth,
			Op:      op,
			Code:    status,
			Message: "MCP server authorization failed",
		}
	}
	return &Error{
		Kind:    ErrorKindProtocol,
		Op:      op,
		Code:    status,
		Message: "MCP server returned an HTTP error",
	}
}

func userDeclinedError(op string) *Error {
	return &Error{Kind: ErrorKindUserDeclined, Op: op, Message: "MCP elicitation was declined"}
}

func elicitationCanceledError(op string) *Error {
	return &Error{Kind: ErrorKindCanceled, Op: op, Message: "MCP elicitation was canceled"}
}

func elicitationTimeoutError(op string) *Error {
	return &Error{Kind: ErrorKindTimeout, Op: op, Message: "MCP elicitation timed out"}
}
