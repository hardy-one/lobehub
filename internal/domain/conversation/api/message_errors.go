package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messageNotFoundError() error {
	return notFoundError("message not found")
}

// mapMessageStoreError maps conversation message store errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or the raw
// store error string.
func mapMessageStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	switch {
	case errors.Is(err, store.ErrMessageClientIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "message client id already exists for user")
	case errors.Is(err, store.ErrMessageIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "message id already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "message already exists")
	case errors.Is(err, store.ErrExternalServiceUnavailable):
		return newConnectError(connect.CodeUnimplemented, "operation requires an external service and is deferred")
	case errors.Is(err, store.ErrMessageNotFound):
		return notFoundError("message not found")
	case errors.Is(err, store.ErrMessagePluginNotFound):
		return notFoundError("message plugin not found")
	case errors.Is(err, store.ErrMessageGroupNotFound):
		return notFoundError("message group not found")
	case errors.Is(err, store.ErrToolCallNotFound):
		return notFoundError("tool call not found")
	case errors.Is(err, store.ErrMessageGroupScope):
		return invalidArgument("message group scope mismatch")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid message input")
	default:
		return internalError()
	}
}
