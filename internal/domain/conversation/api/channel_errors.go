package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func channelNotFoundError() error {
	return notFoundError("channel not found")
}

func channelMemberNotFoundError() error {
	return notFoundError("channel member not found")
}

func channelMessageNotFoundError() error {
	return notFoundError("channel message not found")
}

func channelThreadNotFoundError() error {
	return notFoundError("channel thread not found")
}

func channelPinNotFoundError() error {
	return notFoundError("channel message pin not found")
}

func channelFavoriteNotFoundError() error {
	return notFoundError("channel message favorite not found")
}

func channelReactionNotFoundError() error {
	return notFoundError("channel message reaction not found")
}

// mapChannelStoreError maps conversation channel store errors onto ConnectRPC
// codes without forwarding SQL text, bound values, driver messages or the raw
// store error string.
func mapChannelStoreError(err error) error {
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
	case errors.Is(err, store.ErrChannelIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel id already exists")
	case errors.Is(err, store.ErrChannelDirectConflict):
		return newConnectError(connect.CodeAlreadyExists, "direct channel already exists for user, agent and scope")
	case errors.Is(err, store.ErrChannelAgentPairConflict):
		return newConnectError(connect.CodeAlreadyExists, "agent pair channel already exists for user and scope")
	case errors.Is(err, store.ErrChannelMemberIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel member id already exists")
	case errors.Is(err, store.ErrChannelMemberUserConflict):
		return newConnectError(connect.CodeAlreadyExists, "user is already a member of this channel")
	case errors.Is(err, store.ErrChannelMessageIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel message id already exists")
	case errors.Is(err, store.ErrChannelMessageRequestKeyConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel message request key already exists")
	case errors.Is(err, store.ErrChannelMessageSequenceConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel message sequence already exists")
	case errors.Is(err, store.ErrChannelThreadIDConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel thread id already exists")
	case errors.Is(err, store.ErrChannelThreadRootConflict):
		return newConnectError(connect.CodeAlreadyExists, "live thread already exists for this root message")
	case errors.Is(err, store.ErrChannelReactionConflict):
		return newConnectError(connect.CodeAlreadyExists, "reaction already exists for this message, member and emoji")
	case errors.Is(err, store.ErrChannelPinConflict):
		return newConnectError(connect.CodeAlreadyExists, "message is already pinned in this channel")
	case errors.Is(err, store.ErrChannelFavoriteConflict):
		return newConnectError(connect.CodeAlreadyExists, "message is already favorited by this user")
	case errors.Is(err, store.ErrChannelNotFound):
		return channelNotFoundError()
	case errors.Is(err, store.ErrChannelMemberNotFound):
		return channelMemberNotFoundError()
	case errors.Is(err, store.ErrChannelMessageNotFound):
		return channelMessageNotFoundError()
	case errors.Is(err, store.ErrChannelThreadNotFound):
		return channelThreadNotFoundError()
	case errors.Is(err, store.ErrChannelFavoriteNotFound):
		return channelFavoriteNotFoundError()
	case errors.Is(err, store.ErrChannelForbidden):
		return newConnectError(connect.CodePermissionDenied, "permission denied")
	case errors.Is(err, store.ErrChannelArchived):
		return newConnectError(connect.CodeFailedPrecondition, "channel is archived")
	case errors.Is(err, store.ErrChannelThreadArchived):
		return newConnectError(connect.CodeFailedPrecondition, "channel thread is archived")
	case errors.Is(err, store.ErrChannelPinLimitReached):
		return newConnectError(connect.CodeFailedPrecondition, "channel pin limit reached")
	case errors.Is(err, store.ErrConflict):
		return newConnectError(connect.CodeAlreadyExists, "channel resource already exists")
	case errors.Is(err, store.ErrReferenceViolation):
		return notFoundError("referenced record not found")
	case errors.Is(err, store.ErrInvalidInput):
		return invalidArgument("invalid channel input")
	default:
		return internalError()
	}
}
