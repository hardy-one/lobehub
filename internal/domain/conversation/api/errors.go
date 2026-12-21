package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/app"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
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

func permissionDeniedError(message string) error {
	return newConnectError(connect.CodePermissionDenied, message)
}

func topicNotFoundError() error {
	return notFoundError("topic not found")
}

// internalError returns Connect CodeInternal with a fixed generic message so
// no store/SQL detail or wrapped cause can leak to the caller.
func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

// mapTopicStoreError maps conversation store errors onto ConnectRPC codes
// without forwarding SQL text, bound values, driver messages or the raw store
// error string. Context cancellation propagates as Canceled/DeadlineExceeded,
// validation/conflict/reference sentinels map to their typed codes, and
// everything else (including ErrNilDB and database failures) collapses to the
// generic Internal message.
func mapTopicStoreError(err error) error {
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
	case errors.Is(err, app.ErrTopicNotFound), errors.Is(err, store.ErrTopicNotFound):
		return topicNotFoundError()
	case errors.Is(err, app.ErrOperationNotFound):
		return notFoundError("operation not found")
	case errors.Is(err, app.ErrOperationInactive):
		return newConnectError(connect.CodeFailedPrecondition, "operation has already ended")
	case errors.Is(err, app.ErrOperationNotOwner), errors.Is(err, app.ErrOperationForbidden):
		return permissionDeniedError("operation token cannot read this topic")
	case errors.Is(err, store.ErrPermissionDenied):
		return permissionDeniedError("you do not have permission to perform this action")
	case errors.Is(err, app.ErrTopicContentForbidden):
		var forbidden *app.TopicContentForbiddenError
		if errors.As(err, &forbidden) {
			return permissionDeniedError(forbidden.Message())
		}
		return permissionDeniedError("only knowledge base managers can view this content")
	case errors.Is(err, store.ErrConversationContextNotFound):
		return notFoundError("agent context not found")
	case errors.Is(err, store.ErrConversationContextInvalid):
		return invalidArgument("a group or multi-agent session is not an agent context")
	case errors.Is(err, store.ErrTopicMessageNotFound):
		return notFoundError("topic message not found")
	case errors.Is(err, store.ErrImportNoValidMessages):
		return invalidArgument("invalid import data")
	case errors.Is(err, store.ErrClientIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic client id already exists for user")
	case errors.Is(err, store.ErrTopicIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic id already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "topic already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid topic input")
	default:
		return internalError()
	}
}
