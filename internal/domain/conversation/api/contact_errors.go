package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// mapContactStoreError maps contact/tag/emoji-pack store errors onto
// ConnectRPC codes without forwarding SQL text, bound values, driver messages
// or the raw store error string.
func mapContactStoreError(err error) error {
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
	case errors.Is(err, store.ErrContactNotFound):
		return notFoundError("contact not found")
	case errors.Is(err, store.ErrContactUserNotFound):
		return notFoundError("user not found")
	case errors.Is(err, store.ErrContactShareNotFound):
		return notFoundError("agent share not found")
	case errors.Is(err, store.ErrContactMemberConflict):
		return newConnectError(connect.CodeAlreadyExists, "already a member of this workspace")
	case errors.Is(err, store.ErrContactForbidden), errors.Is(err, store.ErrPermissionDenied):
		return newConnectError(connect.CodePermissionDenied, "contact operation forbidden")
	case errors.Is(err, store.ErrContactRequestNotFound):
		return notFoundError("contact request not found")
	case errors.Is(err, store.ErrContactRequestNotPending):
		return newConnectError(connect.CodeFailedPrecondition, "contact request is not pending")
	case errors.Is(err, store.ErrContactAlreadyExists):
		return newConnectError(connect.CodeAlreadyExists, "contact already exists")
	case errors.Is(err, store.ErrContactUserConflict):
		return newConnectError(connect.CodeAlreadyExists, "user contact already exists in scope")
	case errors.Is(err, store.ErrContactAgentConflict):
		return newConnectError(connect.CodeAlreadyExists, "agent contact already exists in scope")
	case errors.Is(err, store.ErrContactRequestPendingConflict):
		return newConnectError(connect.CodeAlreadyExists, "pending contact request already exists")
	case errors.Is(err, store.ErrContactTagNotFound):
		return notFoundError("contact tag not found")
	case errors.Is(err, store.ErrContactTagNameConflict):
		return newConnectError(connect.CodeAlreadyExists, "contact tag name already exists for user")
	case errors.Is(err, store.ErrContactTagAssignmentConflict):
		return newConnectError(connect.CodeAlreadyExists, "contact tag already assigned to contact")
	case errors.Is(err, store.ErrEmojiPackNotFound):
		return notFoundError("emoji pack not found")
	case errors.Is(err, store.ErrEmojiPackConflict):
		return newConnectError(connect.CodeAlreadyExists, "emoji pack already added")
	case errors.Is(err, store.ErrEmojiPackEntryNotFound):
		return notFoundError("user emoji pack entry not found")
	case errors.Is(err, store.ErrEmojiPackFavoritesProtected):
		return newConnectError(connect.CodeFailedPrecondition, "favorites emoji pack cannot be deleted")
	case errors.Is(err, store.ErrEmojiNotFound):
		return notFoundError("custom emoji not found")
	case errors.Is(err, store.ErrEmojiNameConflict):
		return newConnectError(connect.CodeAlreadyExists, "custom emoji name already exists in pack")
	case errors.Is(err, store.ErrEmojiFileNotFound):
		return notFoundError("emoji source file not found")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "contact resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid contact input")
	default:
		return internalError()
	}
}
