package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// ErrorKind is the stable category of an app-layer error. The API adapter maps
// it onto ConnectRPC codes without inspecting SQL or store details.
type ErrorKind string

const (
	ErrorKindBadRequest         ErrorKind = "BAD_REQUEST"
	ErrorKindUnauthenticated    ErrorKind = "UNAUTHENTICATED"
	ErrorKindForbidden          ErrorKind = "FORBIDDEN"
	ErrorKindNotFound           ErrorKind = "NOT_FOUND"
	ErrorKindConflict           ErrorKind = "CONFLICT"
	ErrorKindFailedPrecondition ErrorKind = "FAILED_PRECONDITION"
	ErrorKindUnavailable        ErrorKind = "UNAVAILABLE"
	ErrorKindInternal           ErrorKind = "INTERNAL"
)

// Error is the typed error returned by agent app services. Message is safe to
// expose to callers; the underlying cause is only reachable through Unwrap for
// internal logging.
type Error struct {
	kind    ErrorKind
	message string
	cause   error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Unwrap exposes the wrapped cause to errors.Is/errors.As for logging.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Kind returns the error category.
func (e *Error) Kind() ErrorKind {
	if e == nil {
		return ""
	}
	return e.kind
}

// Message returns the caller-safe message.
func (e *Error) Message() string {
	if e == nil {
		return ""
	}
	return e.message
}

// ErrorKindOf extracts the app-layer error kind from err.
func ErrorKindOf(err error) (ErrorKind, bool) {
	var appErr *Error
	if errors.As(err, &appErr) && appErr != nil {
		return appErr.kind, true
	}
	return "", false
}

func badRequest(message string) *Error {
	return &Error{kind: ErrorKindBadRequest, message: message}
}

func unauthenticated(message string) *Error {
	return &Error{kind: ErrorKindUnauthenticated, message: message}
}

func forbidden(message string) *Error {
	return &Error{kind: ErrorKindForbidden, message: message}
}

func notFound(message string) *Error {
	return &Error{kind: ErrorKindNotFound, message: message}
}

func conflict(message string) *Error {
	return &Error{kind: ErrorKindConflict, message: message}
}

func failedPrecondition(message string) *Error {
	return &Error{kind: ErrorKindFailedPrecondition, message: message}
}

func internalError(operation string, cause error) *Error {
	wrapped := cause
	if operation != "" {
		wrapped = &operationError{operation: operation, cause: cause}
	}
	return &Error{kind: ErrorKindInternal, message: "internal error", cause: wrapped}
}

type operationError struct {
	operation string
	cause     error
}

func (e *operationError) Error() string {
	if e == nil {
		return "agent/app"
	}
	return "agent/app: " + e.operation
}

func (e *operationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// validationError converts a core ValidationError into a caller-safe bad
// request.
func validationError(err error) error {
	if err == nil {
		return nil
	}
	var verr *core.ValidationError
	if errors.As(err, &verr) {
		return badRequest(verr.Error())
	}
	return badRequest(err.Error())
}

// mapStoreError translates persistence sentinels into caller-safe app errors.
// Context cancellation is propagated unchanged so the API can return Canceled
// or DeadlineExceeded. Unknown store errors collapse to a generic Internal.
func mapStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	switch {
	case errors.Is(err, store.ErrAgentSlugConflict):
		return conflict("agent slug already exists in this scope")
	case errors.Is(err, store.ErrAgentIDConflict):
		return conflict("agent already exists")
	case errors.Is(err, store.ErrAgentTransferInProgress):
		return conflict("a previous transfer of this agent is still migrating its history")
	case errors.Is(err, store.ErrAgentCopyInProgress):
		return conflict("a previous copy of this agent is still duplicating its history")
	case errors.Is(err, store.ErrAgentSharedTransfer):
		return failedPrecondition("agent cannot be transferred while a share exists")
	case errors.Is(err, store.ErrAgentOwnedGroup):
		return conflict("agent belongs to a chat group and cannot be moved on its own")
	case errors.Is(err, store.ErrAgentForeignContent):
		return forbidden("only the workspace owner can transfer an agent carrying others' conversations")
	case errors.Is(err, store.ErrTransferRequestPending):
		return conflict("a transfer request is already pending for this agent")
	case errors.Is(err, store.ErrTransferRequestNotFound):
		return notFound("transfer request not found")
	case errors.Is(err, store.ErrTransferRequestNotPending):
		return failedPrecondition("transfer request was already resolved")
	case errors.Is(err, store.ErrTransferRequestExpired):
		return failedPrecondition("transfer request expired")
	case errors.Is(err, store.ErrTransferRequestStale):
		return failedPrecondition("the resource changed since this request was created")
	case errors.Is(err, store.ErrTransferRecipientIneligible):
		return badRequest("the recipient is not an active member of this workspace")
	case errors.Is(err, store.ErrTransferRecipientViewer):
		return badRequest("the recipient cannot own resources in this workspace")
	case errors.Is(err, store.ErrAccountRoutingConflict):
		return conflict("agent account routing key already exists")
	case errors.Is(err, store.ErrAccountAgentConflict):
		return conflict("agent already has a live account with this kind, provider and identifier")
	case errors.Is(err, store.ErrDocumentBindingConflict):
		return conflict("agent document binding already exists")
	case errors.Is(err, store.ErrLabelNameConflict):
		return conflict("agent label name already exists in this scope")
	case errors.Is(err, store.ErrLabelNotFound):
		return notFound("agent label not found in current scope")
	case errors.Is(err, store.ErrLabelArchived):
		return failedPrecondition("agent label is archived")
	case errors.Is(err, store.ErrShareSlugConflict):
		return conflict("agent share slug already exists")
	case errors.Is(err, store.ErrQuotaWindowConflict):
		return conflict("quota window already exists")
	case errors.Is(err, store.ErrQuotaLedgerEventConflict):
		return conflict("quota usage ledger event already exists")
	case errors.Is(err, store.ErrCronJobExhausted):
		return failedPrecondition("cron job execution limit is exhausted; reset executions to resume")
	case errors.Is(err, store.ErrHistoryJobAssociationConflict):
		return conflict("agent history job association already exists")
	case errors.Is(err, store.ErrHistoryJobInvalidState):
		return failedPrecondition("agent history job state transition is not allowed")
	case errors.Is(err, store.ErrOperationConflict):
		return conflict("agent operation already exists")
	case errors.Is(err, store.ErrOperationInvalidState):
		return failedPrecondition("agent operation state transition is not allowed")
	case errors.Is(err, store.ErrInterventionIdentityConflict):
		return conflict("agent intervention identity conflicts with an existing batch")
	case errors.Is(err, store.ErrInterventionInvalidState):
		return failedPrecondition("agent intervention state transition is not allowed")
	case errors.Is(err, store.ErrInterventionResolutionConflict):
		return conflict("agent intervention resolution request conflicts with an earlier request")
	case errors.Is(err, store.ErrAgentWorktreeCleanupPending):
		return failedPrecondition("an owned worktree cleanup is still waiting for its device")
	case errors.Is(err, store.ErrAgentFileObjectCleanup):
		return failedPrecondition("releasing stored file objects failed; retry the purge")
	case errors.Is(err, store.ErrConflict):
		return conflict("resource already exists")
	case errors.Is(err, store.ErrNotMember):
		return forbidden("workspace membership required")
	case errors.Is(err, store.ErrScopeMismatch):
		return failedPrecondition("workspace context is required")
	case errors.Is(err, store.ErrInvalidInput):
		return badRequest("invalid input")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFound("referenced record not found")
	case errors.Is(err, store.ErrNotFound):
		return notFound("resource not found")
	default:
		return internalError(operation, fmt.Errorf("%s: %w", operation, err))
	}
}
