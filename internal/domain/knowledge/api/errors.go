package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

// newConnectError builds a ConnectRPC status with a caller-safe message only.
// Causes (which may be store/SQL details) are never attached.
func newConnectError(code connect.Code, message string) error {
	return connect.NewError(code, errors.New(message))
}

func invalidArgument(message string) error {
	return newConnectError(connect.CodeInvalidArgument, message)
}

func notFoundError() error {
	return newConnectError(connect.CodeNotFound, "knowledge base not found")
}

func documentNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "document not found")
}

func fileNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "file not found")
}

func documentHistoryNotFoundError() error {
	return newConnectError(connect.CodeNotFound, "document history not found")
}

func unauthenticatedError() error {
	return newConnectError(connect.CodeUnauthenticated, "authentication required")
}

func permissionDenied(message string) error {
	return newConnectError(connect.CodePermissionDenied, message)
}

// internalError returns Connect CodeInternal with a fixed generic message so
// no store/SQL detail or wrapped cause can leak to the caller.
func internalError() error {
	return newConnectError(connect.CodeInternal, "internal error")
}

// mapStoreError maps a knowledge store error onto its ConnectRPC code without
// forwarding SQL text, bound values or driver messages:
//   - context.Canceled / DeadlineExceeded -> Canceled / DeadlineExceeded
//   - ErrDocumentNotFound -> NotFound with a fixed safe message
//   - ErrHistoryNotFound -> NotFound with a fixed safe message
//   - ErrInvalidInput -> InvalidArgument with a fixed safe message
//   - ErrConflict -> AlreadyExists with a fixed safe message
//   - ErrReferenceViolation -> NotFound with a fixed safe message
//   - ErrNilDB, ErrDatabase and unknown/non-typed errors -> Internal generic
func mapStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	if mapped, ok := mapObjectCleanupError(err); ok {
		return mapped
	}
	switch {
	case errors.Is(err, store.ErrDocumentNotFound):
		return documentNotFoundError()
	case errors.Is(err, store.ErrFileNotFound):
		return fileNotFoundError()
	case errors.Is(err, store.ErrHistoryNotFound):
		return documentHistoryNotFoundError()
	case errors.Is(err, store.ErrDocumentCommentNotFound):
		return newConnectError(connect.CodeNotFound, "document comment not found")
	case errors.Is(err, store.ErrDocumentCommentParentNotFound):
		return newConnectError(connect.CodeNotFound, "document comment parent not found")
	case errors.Is(err, store.ErrDocumentCommentForbidden):
		return newConnectError(connect.CodePermissionDenied, "document comment operation not permitted")
	case errors.Is(err, store.ErrDocumentShareNotFound):
		return newConnectError(connect.CodeNotFound, "document share not found")
	case errors.Is(err, store.ErrDocumentShareConflict):
		return newConnectError(connect.CodeAlreadyExists, "document share already exists")
	case errors.Is(err, store.ErrDocumentShareForbidden):
		return newConnectError(connect.CodePermissionDenied, "document share is private")
	case errors.Is(err, store.ErrFileShareNotFound):
		return newConnectError(connect.CodeNotFound, "file share not found")
	case errors.Is(err, store.ErrFileShareConflict):
		return newConnectError(connect.CodeAlreadyExists, "file share already exists")
	case errors.Is(err, store.ErrFileShareForbidden):
		return newConnectError(connect.CodePermissionDenied, "file share is private")
	case errors.Is(err, store.ErrShareExpired):
		return newConnectError(connect.CodeFailedPrecondition, "share has expired")
	case errors.Is(err, store.ErrTargetWorkspaceNotFound):
		return newConnectError(connect.CodeNotFound, "target workspace not found")
	case errors.Is(err, store.ErrNotFound):
		return newConnectError(connect.CodeNotFound, "knowledge resource not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid knowledge base input")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "knowledge base resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return newConnectError(connect.CodeNotFound, "referenced resource not found")
	default:
		return internalError()
	}
}

// mapAppError maps knowledge app errors onto ConnectRPC codes without leaking
// wrapped causes. Structured refusals keep their caller-safe message; internal
// failures always collapse to the fixed generic message.
func mapAppError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	if mapped, ok := mapObjectCleanupError(err); ok {
		return mapped
	}
	if appErr, ok := app.AsError(err); ok {
		switch appErr.Kind() {
		case app.ErrorKindBadRequest:
			return newConnectError(connect.CodeInvalidArgument, appErr.Message())
		case app.ErrorKindNotFound:
			return newConnectError(connect.CodeNotFound, appErr.Message())
		case app.ErrorKindForbidden:
			return newConnectError(connect.CodePermissionDenied, appErr.Message())
		case app.ErrorKindUnauthenticated:
			return unauthenticatedError()
		case app.ErrorKindConflict:
			return newConnectError(connect.CodeAborted, appErr.Message())
		case app.ErrorKindPreconditionFailed:
			return newConnectError(connect.CodeFailedPrecondition, appErr.Message())
		case app.ErrorKindUnimplemented:
			return newConnectError(connect.CodeUnimplemented, appErr.Message())
		default:
			return internalError()
		}
	}
	return mapStoreError(err)
}

// mapObjectCleanupError maps a wrapped *store.ObjectCleanupError to an
// explicit storage failure without leaking credentials or provider details.
// The store has already rolled the transaction back, so callers may retry.
func mapObjectCleanupError(err error) (error, bool) {
	var cleanupErr *store.ObjectCleanupError
	if !errors.As(err, &cleanupErr) {
		return nil, false
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled"), true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded"), true
	}
	switch {
	case errors.Is(err, wiring.ErrObjectStorageDisabled):
		return newConnectError(connect.CodeFailedPrecondition, "object storage is disabled"), true
	case errors.Is(err, wiring.ErrObjectStorageCredentialsMissing):
		return newConnectError(connect.CodeFailedPrecondition, "object storage credentials are missing"), true
	default:
		return newConnectError(connect.CodeUnavailable, "object storage operation failed"), true
	}
}
