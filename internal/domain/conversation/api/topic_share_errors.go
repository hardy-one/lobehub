package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func topicShareNotFoundError() error {
	return notFoundError("topic share not found")
}

func topicShareForbiddenError() error {
	return newConnectError(connect.CodePermissionDenied, "topic share is private")
}

// mapTopicShareStoreError maps conversation topic-share errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or raw store
// error strings.
func mapTopicShareStoreError(err error) error {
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
	case errors.Is(err, app.ErrTopicShareForbidden):
		return topicShareForbiddenError()
	case errors.Is(err, store.ErrTopicShareIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic share id already exists")
	case errors.Is(err, store.ErrTopicShareTopicConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic share already exists for topic")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic share already exists")
	case errors.Is(err, store.ErrTopicNotFound):
		return topicNotFoundError()
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid topic share input")
	default:
		return internalError()
	}
}
