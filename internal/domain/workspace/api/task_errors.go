package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func taskNotFoundError() error {
	return notFoundError("task not found")
}

// mapTaskStoreError maps workspace task store errors onto ConnectRPC codes
// without forwarding SQL text, bound values, driver messages or raw store
// error strings.
func mapTaskStoreError(err error) error {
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
	case errors.Is(err, store.ErrTaskArchiveBlocked):
		return newConnectError(connect.CodeFailedPrecondition,
			"stop the running task or its schedule/heartbeat before archiving it")
	case errors.Is(err, store.ErrTaskDependencyCycle):
		return newConnectError(connect.CodeFailedPrecondition,
			"task dependency would create a cycle")
	case errors.Is(err, store.ErrTaskTakeoverHiddenSubtasks):
		return newConnectError(connect.CodeFailedPrecondition,
			"subtree contains private subtasks the caller cannot see")
	case errors.Is(err, store.ErrTaskTakeoverRunning):
		return newConnectError(connect.CodeFailedPrecondition,
			"cannot take over a running task subtree")
	case errors.Is(err, store.ErrTaskTreeMoveInvalid):
		return invalidArgument("task tree cannot be moved to the project")
	case errors.Is(err, store.ErrTaskDependencyCrossProject):
		return invalidArgument("task dependencies cannot cross project boundaries")
	case errors.Is(err, store.ErrTaskDependencyInvalid):
		return invalidArgument("invalid task dependency")
	case errors.Is(err, store.ErrTaskLabelGroupConflict):
		return invalidArgument("a task can carry only one label from each group")
	case errors.Is(err, store.ErrTaskLabelInvalid):
		return invalidArgument("invalid task label")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrTaskConflict):
		return newConnectError(connect.CodeAlreadyExists, "task already exists")
	case errors.Is(err, store.ErrTaskLabelConflict):
		return newConnectError(connect.CodeAlreadyExists, "task label name already exists")
	case errors.Is(err, store.ErrTaskDependencyConflict):
		return newConnectError(connect.CodeAlreadyExists, "task dependency already exists")
	case errors.Is(err, store.ErrTaskExternalLinkConflict):
		return newConnectError(connect.CodeAlreadyExists, "task external link already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrTaskNotFound):
		return taskNotFoundError()
	case errors.Is(err, store.ErrTaskAssigneeNotFound):
		return notFoundError("task assignee not found")
	case errors.Is(err, store.ErrTaskProjectNotFound):
		return notFoundError("task project not found")
	case errors.Is(err, store.ErrTaskLabelNotFound):
		return notFoundError("task label not found")
	case errors.Is(err, store.ErrTaskExternalLinkNotFound):
		return notFoundError("task external link not found")
	case errors.Is(err, store.ErrTaskDocumentNotFound):
		return notFoundError("task document not found")
	case errors.Is(err, store.ErrTaskTopicNotFound):
		return notFoundError("task topic not found")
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
