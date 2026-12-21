package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// mapGoalStoreError maps workspace goal store errors onto ConnectRPC codes
// without forwarding SQL text, bound values, driver messages or raw store
// error strings.
func mapGoalStoreError(err error) error {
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
	case errors.Is(err, store.ErrGoalArchived):
		return newConnectError(connect.CodeFailedPrecondition, "goal is archived; restore it first")
	case errors.Is(err, store.ErrGoalArchiveBlocked):
		return invalidArgument("only a completed or canceled goal can be archived")
	case errors.Is(err, store.ErrGoalNodeDeleteBlocked):
		return newConnectError(connect.CodeFailedPrecondition,
			"only unbound nodes of a draft goal can be removed")
	case errors.Is(err, store.ErrGoalEdgeDeleteBlocked):
		return newConnectError(connect.CodeFailedPrecondition,
			"only a draft goal can remove edges")
	case errors.Is(err, store.ErrGoalSubscriptionRevision):
		return newConnectError(connect.CodeFailedPrecondition, "binding revision changed")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrGoalEdgeInvalid):
		return invalidArgument("invalid goal edge")
	case errors.Is(err, store.ErrGoalDecisionInvalid):
		return invalidArgument("invalid goal decision")
	case errors.Is(err, store.ErrGoalConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal already exists")
	case errors.Is(err, store.ErrGoalNodeConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal node already exists or is already bound")
	case errors.Is(err, store.ErrGoalEdgeConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal edge already exists")
	case errors.Is(err, store.ErrGoalDecisionConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal decision already exists")
	case errors.Is(err, store.ErrGoalWorkVersionConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal node work version already linked")
	case errors.Is(err, store.ErrGoalShareConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal share already exists")
	case errors.Is(err, store.ErrGoalSubscriptionConflict):
		return newConnectError(connect.CodeAlreadyExists, "goal subscription already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrGoalSharePrivate):
		return newConnectError(connect.CodePermissionDenied, "this share is private")
	case errors.Is(err, store.ErrGoalNotFound):
		return notFoundError("goal not found")
	case errors.Is(err, store.ErrGoalProjectNotFound):
		return notFoundError("goal project not found")
	case errors.Is(err, store.ErrGoalNodeNotFound):
		return notFoundError("goal node not found")
	case errors.Is(err, store.ErrGoalEdgeNotFound):
		return notFoundError("goal edge not found")
	case errors.Is(err, store.ErrGoalDecisionNotFound):
		return notFoundError("goal decision not found")
	case errors.Is(err, store.ErrGoalWorkVersionNotFound):
		return notFoundError("goal work version not found")
	case errors.Is(err, store.ErrGoalShareNotFound):
		return notFoundError("goal share not found")
	case errors.Is(err, store.ErrGoalSubscriptionNotFound):
		return notFoundError("goal subscription not found")
	case errors.Is(err, store.ErrGoalSubscriptionSourceNotFound):
		return notFoundError("goal subscription source not found")
	case errors.Is(err, store.ErrGoalTraceNotFound):
		return notFoundError("goal trace not found")
	case errors.Is(err, store.ErrTaskNotFound):
		return notFoundError("task not found")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrNotFound):
		return notFoundError("resource not found")
	case errors.Is(err, store.ErrScopeMismatch):
		return notFoundError("workspace not found")
	case errors.Is(err, store.ErrPermissionDenied):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	default:
		return internalError()
	}
}
