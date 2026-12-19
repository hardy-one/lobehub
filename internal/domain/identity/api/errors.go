package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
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

// internalError returns Connect CodeInternal with a fixed generic message so
// no store/SQL detail or wrapped cause can leak to the caller.
func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

// mapAppError maps an app-layer typed error onto its ConnectRPC code. Unknown
// errors, non-app errors and app INTERNAL errors all answer CodeInternal with
// the generic message; only app-message-blessed categories forward Message().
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
		return newConnectError(connect.CodeInvalidArgument, messageOr(appErr.Message(), "invalid request"))
	case app.ErrorKindNotFound:
		return newConnectError(connect.CodeNotFound, messageOr(appErr.Message(), "Resource not found"))
	case app.ErrorKindForbidden:
		return newConnectError(connect.CodePermissionDenied, messageOr(appErr.Message(), "permission denied"))
	case app.ErrorKindUnauthenticated:
		return newConnectError(connect.CodeUnauthenticated, messageOr(appErr.Message(), "authentication required"))
	case app.ErrorKindFailedPrecondition:
		return newConnectError(connect.CodeFailedPrecondition, messageOr(appErr.Message(), "failed precondition"))
	case app.ErrorKindAlreadyExists:
		return newConnectError(connect.CodeAlreadyExists, messageOr(appErr.Message(), "already exists"))
	case app.ErrorKindInternal:
		return internalError()
	default:
		return internalError()
	}
}

func messageOr(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}
