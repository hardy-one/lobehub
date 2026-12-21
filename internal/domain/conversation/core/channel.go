package core

import "strings"

// ChannelStatus mirrors ChannelStatus in packages/types/src/channel.ts:
// active | archived.
type ChannelStatus string

const (
	ChannelStatusActive   ChannelStatus = "active"
	ChannelStatusArchived ChannelStatus = "archived"
)

// IsValidChannelStatus reports whether value is one of the baseline
// ChannelStatus values.
func IsValidChannelStatus(value string) bool {
	return value == string(ChannelStatusActive) || value == string(ChannelStatusArchived)
}

// DefaultChannelStatus resolves an omitted create status to active and
// validates an explicit value.
func DefaultChannelStatus(value *string) (string, bool) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return string(ChannelStatusActive), true
	}
	if !IsValidChannelStatus(*value) {
		return "", false
	}
	return *value, true
}

// ChannelVisibility mirrors ChannelVisibility in packages/types/src/channel.ts:
// private | public.
type ChannelVisibility string

const (
	ChannelVisibilityPrivate ChannelVisibility = "private"
	ChannelVisibilityPublic  ChannelVisibility = "public"
)

// IsValidChannelVisibility reports whether value is one of the baseline
// ChannelVisibility values.
func IsValidChannelVisibility(value string) bool {
	return value == string(ChannelVisibilityPrivate) || value == string(ChannelVisibilityPublic)
}

// DefaultChannelVisibility resolves an omitted create visibility to private
// (the schema default) and validates an explicit value.
func DefaultChannelVisibility(value *string) (string, bool) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return string(ChannelVisibilityPrivate), true
	}
	if !IsValidChannelVisibility(*value) {
		return "", false
	}
	return *value, true
}

// ChannelMemberActorType mirrors ChannelMemberActorType: user | agent.
type ChannelMemberActorType string

const (
	ChannelMemberActorUser  ChannelMemberActorType = "user"
	ChannelMemberActorAgent ChannelMemberActorType = "agent"
)

// IsValidChannelMemberActorType reports whether value is a known actor type.
func IsValidChannelMemberActorType(value string) bool {
	return value == string(ChannelMemberActorUser) || value == string(ChannelMemberActorAgent)
}

// ChannelMemberRole mirrors ChannelMemberRole: owner | admin | member.
type ChannelMemberRole string

const (
	ChannelMemberRoleOwner  ChannelMemberRole = "owner"
	ChannelMemberRoleAdmin  ChannelMemberRole = "admin"
	ChannelMemberRoleMember ChannelMemberRole = "member"
)

// IsValidChannelMemberRole reports whether value is a known human member role.
func IsValidChannelMemberRole(value string) bool {
	switch ChannelMemberRole(value) {
	case ChannelMemberRoleOwner, ChannelMemberRoleAdmin, ChannelMemberRoleMember:
		return true
	default:
		return false
	}
}

// CanManageChannel reports whether role may administer channel settings and
// other members (owner or admin).
func CanManageChannel(role string) bool {
	return role == string(ChannelMemberRoleOwner) || role == string(ChannelMemberRoleAdmin)
}

// IsChannelOwner reports whether role is owner.
func IsChannelOwner(role string) bool {
	return role == string(ChannelMemberRoleOwner)
}

// ChannelMemberStatus mirrors ChannelMemberStatus: active | left | removed.
type ChannelMemberStatus string

const (
	ChannelMemberStatusActive  ChannelMemberStatus = "active"
	ChannelMemberStatusLeft    ChannelMemberStatus = "left"
	ChannelMemberStatusRemoved ChannelMemberStatus = "removed"
)

// IsValidChannelMemberStatus reports whether value is a known member status.
func IsValidChannelMemberStatus(value string) bool {
	switch ChannelMemberStatus(value) {
	case ChannelMemberStatusActive, ChannelMemberStatusLeft, ChannelMemberStatusRemoved:
		return true
	default:
		return false
	}
}

// ChannelMessageKind mirrors CHANNEL_MESSAGE_KINDS in
// packages/types/src/channelAsk.ts.
type ChannelMessageKind string

const (
	ChannelMessageKindText        ChannelMessageKind = "text"
	ChannelMessageKindContact     ChannelMessageKind = "contact"
	ChannelMessageKindAsk         ChannelMessageKind = "ask"
	ChannelMessageKindError       ChannelMessageKind = "error"
	ChannelMessageKindDeviceGrant ChannelMessageKind = "deviceGrant"
	ChannelMessageKindAgentAccess ChannelMessageKind = "agentAccess"
	ChannelMessageKindVoice       ChannelMessageKind = "voice"
	ChannelMessageKindDigest      ChannelMessageKind = "digest"
	ChannelMessageKindDecision    ChannelMessageKind = "decision"
)

var validChannelMessageKinds = map[string]struct{}{
	string(ChannelMessageKindText):        {},
	string(ChannelMessageKindContact):     {},
	string(ChannelMessageKindAsk):         {},
	string(ChannelMessageKindError):       {},
	string(ChannelMessageKindDeviceGrant): {},
	string(ChannelMessageKindAgentAccess): {},
	string(ChannelMessageKindVoice):       {},
	string(ChannelMessageKindDigest):      {},
	string(ChannelMessageKindDecision):    {},
}

// IsValidChannelMessageKind reports whether value is one of the baseline
// CHANNEL_MESSAGE_KINDS.
func IsValidChannelMessageKind(value string) bool {
	_, ok := validChannelMessageKinds[value]
	return ok
}

// DefaultChannelMessageKind resolves an omitted create kind to text and
// validates an explicit value.
func DefaultChannelMessageKind(value *string) (string, bool) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return string(ChannelMessageKindText), true
	}
	if !IsValidChannelMessageKind(*value) {
		return "", false
	}
	return *value, true
}

// ChannelMessageRoutingStatus mirrors ChannelMessageRoutingStatus.
type ChannelMessageRoutingStatus string

const (
	ChannelMessageRoutingStatusAssigned   ChannelMessageRoutingStatus = "assigned"
	ChannelMessageRoutingStatusDirected   ChannelMessageRoutingStatus = "directed"
	ChannelMessageRoutingStatusPending    ChannelMessageRoutingStatus = "pending"
	ChannelMessageRoutingStatusReply      ChannelMessageRoutingStatus = "reply"
	ChannelMessageRoutingStatusSkipped    ChannelMessageRoutingStatus = "skipped"
	ChannelMessageRoutingStatusUnassigned ChannelMessageRoutingStatus = "unassigned"
)

// IsValidChannelMessageRoutingStatus reports whether value is a known routing
// status.
func IsValidChannelMessageRoutingStatus(value string) bool {
	switch ChannelMessageRoutingStatus(value) {
	case ChannelMessageRoutingStatusAssigned, ChannelMessageRoutingStatusDirected,
		ChannelMessageRoutingStatusPending, ChannelMessageRoutingStatusReply,
		ChannelMessageRoutingStatusSkipped, ChannelMessageRoutingStatusUnassigned:
		return true
	default:
		return false
	}
}

// ChannelMessageRoutingSource mirrors ChannelMessageRoutingSource.
type ChannelMessageRoutingSource string

const (
	ChannelMessageRoutingSourceDecision ChannelMessageRoutingSource = "decision"
	ChannelMessageRoutingSourceExplicit ChannelMessageRoutingSource = "explicit"
	ChannelMessageRoutingSourceFallback ChannelMessageRoutingSource = "fallback"
)

// IsValidChannelMessageRoutingSource reports whether value is a known routing
// source.
func IsValidChannelMessageRoutingSource(value string) bool {
	switch ChannelMessageRoutingSource(value) {
	case ChannelMessageRoutingSourceDecision, ChannelMessageRoutingSourceExplicit,
		ChannelMessageRoutingSourceFallback:
		return true
	default:
		return false
	}
}

// ChannelThreadStatus mirrors ChannelThreadStatus: active | archived.
type ChannelThreadStatus string

const (
	ChannelThreadStatusActive   ChannelThreadStatus = "active"
	ChannelThreadStatusArchived ChannelThreadStatus = "archived"
)

// IsValidChannelThreadStatus reports whether value is a known thread status.
func IsValidChannelThreadStatus(value string) bool {
	return value == string(ChannelThreadStatusActive) || value == string(ChannelThreadStatusArchived)
}

// DefaultChannelThreadStatus resolves an omitted create status to active and
// validates an explicit value.
func DefaultChannelThreadStatus(value *string) (string, bool) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return string(ChannelThreadStatusActive), true
	}
	if !IsValidChannelThreadStatus(*value) {
		return "", false
	}
	return *value, true
}

// ChannelPinLimit mirrors CHANNEL_PIN_LIMIT in
// packages/types/src/channelPin.ts: a channel's main timeline holds at most
// five pinned messages.
const ChannelPinLimit = 5
