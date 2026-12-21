package api

import (
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

// mapTaskCollabStoreError maps task comment/activity store errors onto
// ConnectRPC codes without forwarding SQL text, bound values or driver
// messages. Shared task/permission/input sentinels delegate to
// mapTaskStoreError.
func mapTaskCollabStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrTaskCommentNotFound):
		return notFoundError("task comment not found")
	case errors.Is(err, store.ErrTaskCommentConflict):
		return newConnectError(connect.CodeAlreadyExists, "task comment already exists")
	case errors.Is(err, store.ErrTaskActivityNotFound):
		return notFoundError("task activity not found")
	case errors.Is(err, store.ErrTaskActivityConflict):
		return newConnectError(connect.CodeAlreadyExists, "task activity already exists")
	case errors.Is(err, store.ErrTaskAgentNotFound):
		return notFoundError("agent not found")
	case errors.Is(err, store.ErrTaskBriefNotFound):
		return notFoundError("task brief not found")
	default:
		return mapTaskStoreError(err)
	}
}
