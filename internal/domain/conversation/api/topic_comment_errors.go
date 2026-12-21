package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func topicCommentNotFoundError() error {
	return notFoundError("topic comment not found")
}

// mapTopicCommentStoreError maps conversation topic-comment store errors onto
// ConnectRPC codes without forwarding SQL text, bound values, driver messages
// or the raw store error string.
func mapTopicCommentStoreError(err error) error {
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
	case errors.Is(err, app.ErrTopicCommentForbidden):
		return permissionDeniedError("insufficient topic comment permission")
	case errors.Is(err, store.ErrTopicNotFound):
		return topicNotFoundError()
	case errors.Is(err, store.ErrModerationExpired):
		return invalidArgument("topic comment moderation window has expired")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic comment already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid topic comment input")
	default:
		return internalError()
	}
}
