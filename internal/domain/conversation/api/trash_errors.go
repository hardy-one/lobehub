package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func trashItemNotFoundError() error {
	return notFoundError("trash item not found")
}

// mapTrashStoreError maps conversation trash store errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or the raw
// store error string.
func mapTrashStoreError(err error) error {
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
	case errors.Is(err, store.ErrTrashItemNotFound):
		return trashItemNotFoundError()
	case errors.Is(err, store.ErrTrashParentTrashed):
		return newConnectError(connect.CodeFailedPrecondition, "parent resource is in the recycle bin")
	case errors.Is(err, store.ErrTrashPurgeBlocked):
		return newConnectError(connect.CodeFailedPrecondition, "trash item cannot be purged yet")
	case errors.Is(err, store.ErrModerationExpired):
		return newConnectError(connect.CodeFailedPrecondition, "topic comment moderation window has expired")
	case errors.Is(err, store.ErrTopicNotFound):
		return topicNotFoundError()
	case errors.Is(err, store.ErrDocumentNotFound):
		return documentNotFoundError()
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "trash resource conflict")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid trash input")
	default:
		return internalError()
	}
}
