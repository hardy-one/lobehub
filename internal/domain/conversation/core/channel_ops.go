package core

// ChannelGrantStatus mirrors ChannelGrantStatus in
// packages/types/src/channel.ts.
type ChannelGrantStatus string

const (
	ChannelGrantStatusPending  ChannelGrantStatus = "pending"
	ChannelGrantStatusApproved ChannelGrantStatus = "approved"
	ChannelGrantStatusRejected ChannelGrantStatus = "rejected"
	ChannelGrantStatusRevoked  ChannelGrantStatus = "revoked"
)

// IsValidChannelGrantStatus reports whether value is a known grant status.
func IsValidChannelGrantStatus(value string) bool {
	switch ChannelGrantStatus(value) {
	case ChannelGrantStatusPending, ChannelGrantStatusApproved,
		ChannelGrantStatusRejected, ChannelGrantStatusRevoked:
		return true
	default:
		return false
	}
}

// IsChannelGrantDecidable reports whether a grant in this status may still be
// approved or rejected (pending only).
func IsChannelGrantDecidable(value string) bool {
	return value == string(ChannelGrantStatusPending)
}

// IsChannelGrantRevocable reports whether a grant in this status may be
// revoked (pending or approved).
func IsChannelGrantRevocable(value string) bool {
	return value == string(ChannelGrantStatusPending) ||
		value == string(ChannelGrantStatusApproved)
}

// ChannelMemberGrantRevokeReason mirrors ChannelMemberGrantRevokeReason.
type ChannelMemberGrantRevokeReason string

const (
	ChannelMemberGrantRevokeDeviceOwnerLeft ChannelMemberGrantRevokeReason = "device_owner_left"
	ChannelMemberGrantRevokeByOwner         ChannelMemberGrantRevokeReason = "revoked_by_owner"
)

// IsValidChannelMemberGrantRevokeReason validates the reason enum.
func IsValidChannelMemberGrantRevokeReason(value string) bool {
	return value == "" ||
		value == string(ChannelMemberGrantRevokeDeviceOwnerLeft) ||
		value == string(ChannelMemberGrantRevokeByOwner)
}

// ChannelAgentGrantRevokeReason mirrors ChannelAgentGrantRevokeReason.
type ChannelAgentGrantRevokeReason string

const (
	ChannelAgentGrantRevokeAgentRemoved ChannelAgentGrantRevokeReason = "agent_removed"
	ChannelAgentGrantRevokeGranteeLeft  ChannelAgentGrantRevokeReason = "grantee_left"
	ChannelAgentGrantRevokeOwnerLeft    ChannelAgentGrantRevokeReason = "owner_left"
	ChannelAgentGrantRevokeByOwner      ChannelAgentGrantRevokeReason = "revoked_by_owner"
)

// IsValidChannelAgentGrantRevokeReason validates the reason enum.
func IsValidChannelAgentGrantRevokeReason(value string) bool {
	switch ChannelAgentGrantRevokeReason(value) {
	case "", ChannelAgentGrantRevokeAgentRemoved, ChannelAgentGrantRevokeGranteeLeft,
		ChannelAgentGrantRevokeOwnerLeft, ChannelAgentGrantRevokeByOwner:
		return true
	default:
		return false
	}
}

// ChannelCredentialGrantScope mirrors CHANNEL_CREDENTIAL_GRANT_SCOPES.
type ChannelCredentialGrantScope string

const (
	ChannelCredentialGrantScopeOnce    ChannelCredentialGrantScope = "once"
	ChannelCredentialGrantScopeThread  ChannelCredentialGrantScope = "thread"
	ChannelCredentialGrantScopeChannel ChannelCredentialGrantScope = "channel"
	ChannelCredentialGrantScopeAgent   ChannelCredentialGrantScope = "agent"
)

// IsValidChannelCredentialGrantScope validates the scope enum.
func IsValidChannelCredentialGrantScope(value string) bool {
	switch ChannelCredentialGrantScope(value) {
	case ChannelCredentialGrantScopeOnce, ChannelCredentialGrantScopeThread,
		ChannelCredentialGrantScopeChannel, ChannelCredentialGrantScopeAgent:
		return true
	default:
		return false
	}
}

// ChannelCredentialGrantRevokeReason mirrors
// ChannelCredentialGrantRevokeReason.
type ChannelCredentialGrantRevokeReason string

const (
	ChannelCredentialGrantRevokeAgentDeleted      ChannelCredentialGrantRevokeReason = "agent_deleted"
	ChannelCredentialGrantRevokeAgentRemoved      ChannelCredentialGrantRevokeReason = "agent_removed"
	ChannelCredentialGrantRevokeCredentialDeleted ChannelCredentialGrantRevokeReason = "credential_deleted"
	ChannelCredentialGrantRevokeCredentialRotated ChannelCredentialGrantRevokeReason = "credential_rotated"
	ChannelCredentialGrantRevokeGrantor           ChannelCredentialGrantRevokeReason = "grantor"
)

// IsValidChannelCredentialGrantRevokeReason validates the reason enum.
func IsValidChannelCredentialGrantRevokeReason(value string) bool {
	switch ChannelCredentialGrantRevokeReason(value) {
	case "", ChannelCredentialGrantRevokeAgentDeleted,
		ChannelCredentialGrantRevokeAgentRemoved,
		ChannelCredentialGrantRevokeCredentialDeleted,
		ChannelCredentialGrantRevokeCredentialRotated,
		ChannelCredentialGrantRevokeGrantor:
		return true
	default:
		return false
	}
}

// ChannelJobStatus mirrors ChannelJobStatus.
type ChannelJobStatus string

const (
	ChannelJobStatusQueued    ChannelJobStatus = "queued"
	ChannelJobStatusRunning   ChannelJobStatus = "running"
	ChannelJobStatusCompleted ChannelJobStatus = "completed"
	ChannelJobStatusFailed    ChannelJobStatus = "failed"
	ChannelJobStatusCancelled ChannelJobStatus = "cancelled"
	ChannelJobStatusSilent    ChannelJobStatus = "silent"
	ChannelJobStatusMerged    ChannelJobStatus = "merged"
)

// IsValidChannelJobStatus validates the job status enum.
func IsValidChannelJobStatus(value string) bool {
	switch ChannelJobStatus(value) {
	case ChannelJobStatusQueued, ChannelJobStatusRunning, ChannelJobStatusCompleted,
		ChannelJobStatusFailed, ChannelJobStatusCancelled, ChannelJobStatusSilent,
		ChannelJobStatusMerged:
		return true
	default:
		return false
	}
}

// IsChannelJobTerminal reports whether status is a settled state that can no
// longer transition.
func IsChannelJobTerminal(value string) bool {
	switch ChannelJobStatus(value) {
	case ChannelJobStatusCompleted, ChannelJobStatusFailed, ChannelJobStatusCancelled,
		ChannelJobStatusSilent, ChannelJobStatusMerged:
		return true
	default:
		return false
	}
}

// CanTransitionChannelJobStatus reports whether a job may move from -> to.
// Queued jobs may be claimed (running), merged behind another run, cancelled
// or failed without dispatch; running jobs may finish (completed/failed),
// become silent or be cancelled. Terminal jobs never transition.
func CanTransitionChannelJobStatus(from, to string) bool {
	if !IsValidChannelJobStatus(from) || !IsValidChannelJobStatus(to) {
		return false
	}
	switch ChannelJobStatus(from) {
	case ChannelJobStatusQueued:
		switch ChannelJobStatus(to) {
		case ChannelJobStatusRunning, ChannelJobStatusFailed,
			ChannelJobStatusCancelled, ChannelJobStatusMerged:
			return true
		}
	case ChannelJobStatusRunning:
		switch ChannelJobStatus(to) {
		case ChannelJobStatusCompleted, ChannelJobStatusFailed,
			ChannelJobStatusCancelled, ChannelJobStatusSilent:
			return true
		}
	}
	return false
}

// ChannelJobBlockCode mirrors ChannelJobBlockCode.
type ChannelJobBlockCode string

const (
	ChannelJobBlockAccessDenied          ChannelJobBlockCode = "access_denied"
	ChannelJobBlockAccessRequestPending  ChannelJobBlockCode = "access_request_pending"
	ChannelJobBlockAwaitingPrimary       ChannelJobBlockCode = "awaiting_primary"
	ChannelJobBlockDeviceApprovalPending ChannelJobBlockCode = "device_approval_pending"
	ChannelJobBlockDeviceOffline         ChannelJobBlockCode = "device_offline"
	ChannelJobBlockDeviceRequired        ChannelJobBlockCode = "device_required"
	ChannelJobBlockDirectoryLocked       ChannelJobBlockCode = "directory_locked"
	ChannelJobBlockInboxPending          ChannelJobBlockCode = "inbox_pending"
	ChannelJobBlockInboxSeen             ChannelJobBlockCode = "inbox_seen"
	ChannelJobBlockMemberBusy            ChannelJobBlockCode = "member_busy"
	ChannelJobBlockTopicAwaitingHuman    ChannelJobBlockCode = "topic_awaiting_human"
	ChannelJobBlockTopicBusy             ChannelJobBlockCode = "topic_busy"
	ChannelJobBlockUnavailable           ChannelJobBlockCode = "unavailable"
	ChannelJobBlockWorkspaceChanged      ChannelJobBlockCode = "workspace_changed"
)

// IsValidChannelJobBlockCode validates the block code enum.
func IsValidChannelJobBlockCode(value string) bool {
	switch ChannelJobBlockCode(value) {
	case ChannelJobBlockAccessDenied, ChannelJobBlockAccessRequestPending,
		ChannelJobBlockAwaitingPrimary, ChannelJobBlockDeviceApprovalPending,
		ChannelJobBlockDeviceOffline, ChannelJobBlockDeviceRequired,
		ChannelJobBlockDirectoryLocked, ChannelJobBlockInboxPending,
		ChannelJobBlockInboxSeen, ChannelJobBlockMemberBusy,
		ChannelJobBlockTopicAwaitingHuman, ChannelJobBlockTopicBusy,
		ChannelJobBlockUnavailable, ChannelJobBlockWorkspaceChanged:
		return true
	default:
		return false
	}
}
