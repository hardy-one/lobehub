package api

import (
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func mapAuditLogStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrWorkspaceScopeRequired):
		return newConnectError(connect.CodeFailedPrecondition, "workspace scope is required")
	case errors.Is(err, store.ErrAuditLogConflict):
		return newConnectError(connect.CodeAlreadyExists, "audit log already exists")
	default:
		return mapWorkspaceStoreError(err)
	}
}
