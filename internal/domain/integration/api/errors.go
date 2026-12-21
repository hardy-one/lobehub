package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
)

// newConnectError builds a ConnectRPC status with a caller-safe message only.
// Causes (which may be store/SQL details) are never attached.
func newConnectError(code connect.Code, message string) error {
	return connect.NewError(code, errors.New(message))
}

func invalidArgument(message string) error {
	return newConnectError(connect.CodeInvalidArgument, message)
}

func unauthenticatedError() error {
	return newConnectError(connect.CodeUnauthenticated, "authentication required")
}

func notFoundError(message string) error {
	return newConnectError(connect.CodeNotFound, message)
}

func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

func messageOr(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

// mapAppError maps app-layer typed errors onto ConnectRPC codes without
// forwarding SQL details. Unknown errors collapse to the generic Internal
// message.
func mapAppError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	var appErr *app.Error
	if !errors.As(err, &appErr) || appErr == nil {
		return internalError()
	}
	kind, ok := app.ErrorKindOf(appErr)
	if !ok {
		return internalError()
	}
	switch kind {
	case app.ErrorKindBadRequest:
		return invalidArgument(messageOr(appErr.Message(), "invalid request"))
	case app.ErrorKindUnauthenticated:
		return newConnectError(connect.CodeUnauthenticated, messageOr(appErr.Message(), "authentication required"))
	case app.ErrorKindForbidden:
		return newConnectError(connect.CodePermissionDenied, messageOr(appErr.Message(), "permission denied"))
	case app.ErrorKindNotFound:
		return notFoundError(messageOr(appErr.Message(), "resource not found"))
	case app.ErrorKindConflict:
		return newConnectError(connect.CodeAlreadyExists, messageOr(appErr.Message(), "resource already exists"))
	case app.ErrorKindFailedPrecondition:
		return newConnectError(connect.CodeFailedPrecondition, messageOr(appErr.Message(), "failed precondition"))
	case app.ErrorKindUnavailable:
		return newConnectError(connect.CodeUnavailable, messageOr(appErr.Message(), "service unavailable"))
	case app.ErrorKindRateLimited:
		return newConnectError(connect.CodeResourceExhausted, messageOr(appErr.Message(), "rate limit exceeded"))
	case app.ErrorKindInternal:
		return internalError()
	default:
		return internalError()
	}
}
