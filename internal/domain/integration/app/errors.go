package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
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
	ErrorKindRateLimited        ErrorKind = "RATE_LIMITED"
	ErrorKindInternal           ErrorKind = "INTERNAL"
)

// Error is the typed error returned by integration app services. Message is
// safe to expose to callers; the underlying cause is only reachable through
// Unwrap for internal logging.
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

func unavailable(message string) *Error {
	return &Error{kind: ErrorKindUnavailable, message: message}
}

func rateLimited(message string) *Error {
	return &Error{kind: ErrorKindRateLimited, message: message}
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
		return "integration/app"
	}
	return "integration/app: " + e.operation
}

func (e *operationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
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
	case errors.Is(err, store.ErrManagedDeviceConflict):
		return conflict("device is a managed cloud device and cannot be overwritten")
	case errors.Is(err, store.ErrPrivateDeviceConflict):
		return conflict("device is already privately enrolled by another workspace member")
	case errors.Is(err, store.ErrDeviceConflict):
		return conflict("device already exists in this scope")
	case errors.Is(err, store.ErrWebhookDedupeConflict):
		return conflict("webhook dedupe key already exists")
	case errors.Is(err, store.ErrWebhookLimitUser):
		return rateLimited("inbound webhook user subscription limit reached")
	case errors.Is(err, store.ErrWebhookLimitTopic):
		return rateLimited("inbound webhook topic subscription limit reached")
	case errors.Is(err, store.ErrWebhookLimitWorkspace):
		return rateLimited("inbound webhook workspace subscription limit reached")
	case errors.Is(err, store.ErrWebhookChannelUnavailable):
		return badRequest("channel delivery target is unavailable")
	case errors.Is(err, store.ErrWebhookConfigConflict):
		return conflict("Webhook configuration changed. Reload the webhook and retry your edit.")
	case errors.Is(err, store.ErrConnectorConflict):
		return conflict("connector already exists")
	case errors.Is(err, store.ErrConnectorLinkNotFound):
		return notFound("connector account not found")
	case errors.Is(err, store.ErrConnectorLinkNameTaken):
		return conflict("an account with this name already exists")
	case errors.Is(err, store.ErrConnectorToolConflict):
		return conflict("connector tool already exists")
	case errors.Is(err, store.ErrCipherUnavailable):
		return failedPrecondition("secure secret storage is unavailable")
	case errors.Is(err, store.ErrBotProviderApplicationConflict):
		return conflict("application id is already bound")
	case errors.Is(err, store.ErrSystemBotProviderConflict):
		return conflict("system bot provider already exists for platform")
	case errors.Is(err, store.ErrInstallationConflict):
		return conflict("messenger installation already exists")
	case errors.Is(err, store.ErrInstallationOwnedByOther):
		return conflict("messenger installation belongs to another user")
	case errors.Is(err, store.ErrInstallationRevoked):
		return failedPrecondition("messenger installation is revoked")
	case errors.Is(err, store.ErrLinkIdentityConflict):
		return conflict("messenger identity is already linked to another user")
	case errors.Is(err, store.ErrLinkRelinkRequired):
		return conflict("unlink the existing messenger link before relinking")
	case errors.Is(err, store.ErrLinkApplicationConflict):
		return conflict("messenger application id is already claimed")
	case errors.Is(err, store.ErrInboxSourceConflict):
		return conflict("inbox source already delivered")
	case errors.Is(err, store.ErrAgentMailConflict):
		return conflict("agent mail provider message already recorded")
	case errors.Is(err, store.ErrPluginConflict):
		return conflict("installed plugin already exists")
	case errors.Is(err, store.ErrSkillIDConflict):
		return conflict("skill id already exists")
	case errors.Is(err, store.ErrSkillNameConflict):
		return conflict("skill name already exists in scope")
	case errors.Is(err, store.ErrSkillVersionConflict):
		return conflict("skill version already exists")
	case errors.Is(err, store.ErrSkillVersionStale):
		return failedPrecondition("skill version is stale; reload and retry")
	case errors.Is(err, store.ErrSkillBindingConflict):
		return conflict("skill binding already exists")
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
