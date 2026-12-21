package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// mapWorkStoreError maps Work/ProjectWork/ProjectKnowledgeBase store errors
// onto ConnectRPC codes without forwarding SQL text, bound values, driver
// messages or raw store error strings.
func mapWorkStoreError(err error) error {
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
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid input")
	case errors.Is(err, store.ErrPermissionDenied):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	case errors.Is(err, store.ErrWorkNotFound):
		return notFoundError("work not found")
	case errors.Is(err, store.ErrWorkIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "work id already exists")
	case errors.Is(err, store.ErrWorkResourceConflict):
		return newConnectError(connect.CodeAlreadyExists, "work resource already registered")
	case errors.Is(err, store.ErrWorkVersionNotFound):
		return notFoundError("work version not found")
	case errors.Is(err, store.ErrWorkVersionConflict):
		return newConnectError(connect.CodeAlreadyExists, "work version already exists")
	case errors.Is(err, store.ErrWorkVersionCurrent):
		return newConnectError(connect.CodeFailedPrecondition,
			"current work version cannot be deleted; publish another version first")
	case errors.Is(err, store.ErrWorkProjectNotFound):
		return notFoundError("project not found")
	case errors.Is(err, store.ErrWorkKnowledgeBaseNotFound):
		return notFoundError("knowledge base not found")
	case errors.Is(err, store.ErrWorkSharedResource):
		return invalidArgument("shared workspace project requires a public resource")
	case errors.Is(err, store.ErrWorkReferenced):
		return newConnectError(connect.CodeFailedPrecondition,
			"work is referenced by a goal or agent delivery")
	case errors.Is(err, store.ErrProjectWorkNotFound):
		return notFoundError("project work binding not found")
	case errors.Is(err, store.ErrProjectWorkConflict):
		return newConnectError(connect.CodeAlreadyExists, "project work binding already exists")
	case errors.Is(err, store.ErrProjectKnowledgeBaseNotFound):
		return notFoundError("project knowledge base binding not found")
	case errors.Is(err, store.ErrProjectKnowledgeBaseConflict):
		return newConnectError(connect.CodeAlreadyExists,
			"project knowledge base binding already exists")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	default:
		return internalError()
	}
}
