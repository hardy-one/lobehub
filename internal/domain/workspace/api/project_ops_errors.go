package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// mapProjectOpsStoreError maps project review/site/binding store errors onto
// ConnectRPC codes without forwarding SQL, bound values or driver messages.
func mapProjectOpsStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	var originErr *core.InvalidSiteOriginError
	if errors.As(err, &originErr) {
		return invalidArgument(originErr.Error())
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrPermissionDenied):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	case errors.Is(err, store.ErrProjectNotFound):
		return notFoundError("project not found")
	case errors.Is(err, store.ErrProjectCompletionReviewNotFound):
		return notFoundError("completion review not found")
	case errors.Is(err, store.ErrProjectCompletionReviewConflict):
		return newConnectError(connect.CodeAlreadyExists, "completion review already exists")
	case errors.Is(err, store.ErrProjectCompletionState):
		return newConnectError(connect.CodeFailedPrecondition,
			"project is not awaiting completion review")
	case errors.Is(err, store.ErrProjectCompletionNotRequestable):
		return newConnectError(connect.CodeFailedPrecondition,
			"project cannot request completion review")
	case errors.Is(err, store.ErrProjectCompletionNotReopenable):
		return newConnectError(connect.CodeFailedPrecondition,
			"project cannot be reopened")
	case errors.Is(err, store.ErrProjectSiteNotFound):
		return notFoundError("project site not found")
	case errors.Is(err, store.ErrProjectSiteConflict):
		return newConnectError(connect.CodeAlreadyExists, "project site already exists")
	case errors.Is(err, store.ErrProjectAgentNotFound):
		return notFoundError("project agent binding not found")
	case errors.Is(err, store.ErrProjectAgentConflict):
		return newConnectError(connect.CodeAlreadyExists,
			"project agent binding already exists")
	case errors.Is(err, store.ErrProjectAgentCoordinator):
		return newConnectError(connect.CodeFailedPrecondition,
			"project coordinator agent is managed by the project")
	case errors.Is(err, store.ErrProjectAgentAgentNotFound):
		return notFoundError("agent not found")
	case errors.Is(err, store.ErrProjectAgentSharedResource):
		return invalidArgument("shared workspace project requires a public agent")
	case errors.Is(err, store.ErrProjectChatGroupNotFound):
		return notFoundError("project chat group binding not found")
	case errors.Is(err, store.ErrProjectChatGroupConflict):
		return newConnectError(connect.CodeAlreadyExists,
			"project chat group binding already exists")
	case errors.Is(err, store.ErrProjectChatGroupChatGroupNotFound):
		return notFoundError("chat group not found")
	case errors.Is(err, store.ErrProjectChatGroupSharedResource):
		return invalidArgument("shared workspace project requires a public chat group")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	default:
		return internalError()
	}
}
