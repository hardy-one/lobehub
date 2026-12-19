package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func sessionNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "session not found")
}

func sessionGroupNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "session group not found")
}

// mapSessionStoreError maps identity session/session-group store errors onto
// ConnectRPC codes without forwarding SQL text, bound values or driver
// messages. Context cancellation propagates as Canceled/DeadlineExceeded,
// typed validation errors become InvalidArgument, the private-children
// publish refusal becomes FailedPrecondition, and everything else (including
// ErrNilDB and database failures) collapses to the generic Internal message.
func mapSessionStoreError(err error) error {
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
	case errors.Is(err, store.ErrInvalidSessionArgument):
		return invalidArgument("invalid pagination argument")
	case errors.Is(err, store.ErrInvalidSessionType):
		return invalidArgument("type must be agent or group")
	case errors.Is(err, store.ErrEmptyUpdate):
		return invalidArgument("value must contain at least one field")
	case errors.Is(err, store.ErrSessionGroupHasPrivateChildren):
		return newConnectError(connect.CodeFailedPrecondition,
			"move or publish the private items inside this folder before sharing it with the workspace")
	default:
		return internalError()
	}
}
