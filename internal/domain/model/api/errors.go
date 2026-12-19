package api

import (
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
)

// newConnectError builds a ConnectRPC status with a caller-safe message only.
// Causes (which may be store/SQL details) are never attached.
func newConnectError(code connect.Code, message string) error {
	return connect.NewError(code, errors.New(message))
}

func invalidArgument(message string) error {
	return newConnectError(connect.CodeInvalidArgument, message)
}

func notFoundError() error {
	return newConnectError(connect.CodeNotFound, "tracing row not found")
}

func unauthenticatedError() error {
	return newConnectError(connect.CodeUnauthenticated, "authentication required")
}

// internalError returns Connect CodeInternal with a fixed generic message so
// no store/SQL detail or wrapped cause can leak to the caller.
func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

// mapServiceError maps a tracing service error onto its ConnectRPC code:
//   - ErrNotFound -> CodeNotFound with the safe service message
//   - ErrInvalidInput -> CodeInvalidArgument with the safe service message
//   - ErrDBFailure, unknown and non-typed errors -> CodeInternal with the
//     generic message (never forwarding the wrapped cause or SQL details)
func mapServiceError(err error) error {
	if err == nil {
		return nil
	}
	if tracing.IsNotFound(err) {
		return newConnectError(connect.CodeNotFound, messageOr(err.Error(), "tracing row not found"))
	}
	if tracing.IsInvalidInput(err) {
		return newConnectError(connect.CodeInvalidArgument, messageOr(err.Error(), "invalid request"))
	}
	return internalError()
}

func messageOr(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}
