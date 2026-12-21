package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func threadNotFoundError() error {
	return notFoundError("thread not found")
}

// mapThreadStoreError maps conversation thread store errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or the raw
// store error string.
func mapThreadStoreError(err error) error {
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
	case errors.Is(err, store.ErrThreadClientIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "thread client id already exists for user")
	case errors.Is(err, store.ErrThreadIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "thread id already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "thread already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid thread input")
	default:
		return internalError()
	}
}
