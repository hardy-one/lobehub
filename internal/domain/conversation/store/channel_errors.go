package store

import "errors"

// Channel-specific store sentinels. They extend the classification sentinels in
// errors.go so API layers can map each failure to a stable ConnectRPC code and
// safe message without inspecting SQL text.
var (
	ErrChannelNotFound                  = errors.New("conversation/store: channel not found")
	ErrChannelMemberNotFound            = errors.New("conversation/store: channel member not found")
	ErrChannelMessageNotFound           = errors.New("conversation/store: channel message not found")
	ErrChannelThreadNotFound            = errors.New("conversation/store: channel thread not found")
	ErrChannelFavoriteNotFound          = errors.New("conversation/store: channel favorite not found")
	ErrChannelForbidden                 = errors.New("conversation/store: channel permission denied")
	ErrChannelArchived                  = errors.New("conversation/store: channel is archived")
	ErrChannelThreadArchived            = errors.New("conversation/store: channel thread is archived")
	ErrChannelPinLimitReached           = errors.New("conversation/store: channel pin limit reached")
	ErrChannelIDConflict                = errors.New("conversation/store: channel id already exists")
	ErrChannelDirectConflict            = errors.New("conversation/store: direct channel already exists for user/agent/scope")
	ErrChannelAgentPairConflict         = errors.New("conversation/store: agent pair channel already exists for user/scope")
	ErrChannelMemberIDConflict          = errors.New("conversation/store: channel member id already exists")
	ErrChannelMemberUserConflict        = errors.New("conversation/store: user is already a member of this channel")
	ErrChannelMessageIDConflict         = errors.New("conversation/store: channel message id already exists")
	ErrChannelMessageRequestKeyConflict = errors.New("conversation/store: channel message request key already exists")
	ErrChannelMessageSequenceConflict   = errors.New("conversation/store: channel message sequence already exists")
	ErrChannelThreadIDConflict          = errors.New("conversation/store: channel thread id already exists")
	ErrChannelThreadRootConflict        = errors.New("conversation/store: live thread already exists for this root message")
	ErrChannelReactionConflict          = errors.New("conversation/store: reaction already exists for this message, member and emoji")
	ErrChannelPinConflict               = errors.New("conversation/store: message is already pinned in this channel")
	ErrChannelFavoriteConflict          = errors.New("conversation/store: message is already favorited by this user")
)

func channelNotFoundError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation, sentinel},
		cause:     errorString(detail),
	}
}

func channelStateError(op string, sentinel error, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{sentinel},
		cause:     errorString(detail),
	}
}

func channelForbiddenError(op, detail string) error {
	return channelStateError(op, ErrChannelForbidden, detail)
}

func channelConflictSentinels(constraint string) []error {
	switch constraint {
	case "channels_pkey":
		return []error{ErrChannelIDConflict}
	case "channels_direct_unique":
		return []error{ErrChannelDirectConflict}
	case "channels_agent_pair_unique":
		return []error{ErrChannelAgentPairConflict}
	case "channel_members_pkey":
		return []error{ErrChannelMemberIDConflict}
	case "channel_members_channel_user_unique":
		return []error{ErrChannelMemberUserConflict}
	case "channel_messages_pkey":
		return []error{ErrChannelMessageIDConflict}
	case "channel_messages_request_key_unique":
		return []error{ErrChannelMessageRequestKeyConflict}
	case "channel_messages_sequence_unique":
		return []error{ErrChannelMessageSequenceConflict}
	case "channel_threads_pkey":
		return []error{ErrChannelThreadIDConflict}
	case "channel_threads_root_unique":
		return []error{ErrChannelThreadRootConflict}
	case "channel_message_reactions_message_member_emoji_unique":
		return []error{ErrChannelReactionConflict}
	case "channel_message_pins_channel_message_unique":
		return []error{ErrChannelPinConflict}
	case "channel_message_favorites_user_message_unique":
		return []error{ErrChannelFavoriteConflict}
	default:
		return nil
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }
