package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func topicDocumentNotFoundError() error {
	return notFoundError("topic document association not found")
}

func documentNotFoundError() error {
	return notFoundError("document not found")
}

// mapTopicDocumentStoreError maps conversation topic-document store errors onto
// ConnectRPC codes without forwarding SQL text, bound values, driver messages
// or the raw store error string.
func mapTopicDocumentStoreError(err error) error {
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
	case errors.Is(err, store.ErrTopicNotFound):
		return topicNotFoundError()
	case errors.Is(err, store.ErrDocumentNotFound):
		return documentNotFoundError()
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic document association already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid topic document input")
	default:
		return internalError()
	}
}
