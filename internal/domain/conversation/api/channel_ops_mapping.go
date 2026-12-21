package api

import (
	"fmt"
	"strings"
	"time"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func channelGrantStatusFromProto(value conversationv1.ChannelGrantStatus) (string, error) {
	switch value {
	case conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_PENDING:
		return "pending", nil
	case conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_APPROVED:
		return "approved", nil
	case conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REJECTED:
		return "rejected", nil
	case conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED:
		return "revoked", nil
	default:
		return "", invalidArgument("status must be a known grant status")
	}
}

func channelGrantStatusRecordToProto(value string) (conversationv1.ChannelGrantStatus, error) {
	switch value {
	case "pending":
		return conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_PENDING, nil
	case "approved":
		return conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_APPROVED, nil
	case "rejected":
		return conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REJECTED, nil
	case "revoked":
		return conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_REVOKED, nil
	default:
		return conversationv1.ChannelGrantStatus_CHANNEL_GRANT_STATUS_UNSPECIFIED, fmt.Errorf("unsupported grant status %q", value)
	}
}

func channelMemberGrantRevokeReasonFromProto(value *conversationv1.ChannelMemberGrantRevokeReason) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_DEVICE_OWNER_LEFT:
		return "device_owner_left", nil
	case conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_REVOKED_BY_OWNER:
		return "revoked_by_owner", nil
	default:
		return "", invalidArgument("revoke reason must be a known value")
	}
}

func channelMemberGrantRevokeReasonRecordToProto(value string) (conversationv1.ChannelMemberGrantRevokeReason, error) {
	switch value {
	case "device_owner_left":
		return conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_DEVICE_OWNER_LEFT, nil
	case "revoked_by_owner":
		return conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_REVOKED_BY_OWNER, nil
	default:
		return conversationv1.ChannelMemberGrantRevokeReason_CHANNEL_MEMBER_GRANT_REVOKE_REASON_UNSPECIFIED, fmt.Errorf("unsupported member grant revoke reason %q", value)
	}
}

func channelAgentGrantRevokeReasonFromProto(value *conversationv1.ChannelAgentGrantRevokeReason) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_AGENT_REMOVED:
		return "agent_removed", nil
	case conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_GRANTEE_LEFT:
		return "grantee_left", nil
	case conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_OWNER_LEFT:
		return "owner_left", nil
	case conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_REVOKED_BY_OWNER:
		return "revoked_by_owner", nil
	default:
		return "", invalidArgument("revoke reason must be a known value")
	}
}

func channelAgentGrantRevokeReasonRecordToProto(value string) (conversationv1.ChannelAgentGrantRevokeReason, error) {
	switch value {
	case "agent_removed":
		return conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_AGENT_REMOVED, nil
	case "grantee_left":
		return conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_GRANTEE_LEFT, nil
	case "owner_left":
		return conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_OWNER_LEFT, nil
	case "revoked_by_owner":
		return conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_REVOKED_BY_OWNER, nil
	default:
		return conversationv1.ChannelAgentGrantRevokeReason_CHANNEL_AGENT_GRANT_REVOKE_REASON_UNSPECIFIED, fmt.Errorf("unsupported agent grant revoke reason %q", value)
	}
}

func channelCredentialGrantScopeFromProto(value conversationv1.ChannelCredentialGrantScope) (string, error) {
	switch value {
	case conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_ONCE:
		return "once", nil
	case conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_THREAD:
		return "thread", nil
	case conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL:
		return "channel", nil
	case conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT:
		return "agent", nil
	default:
		return "", invalidArgument("scope must be a known credential grant scope")
	}
}

func channelCredentialGrantScopeRecordToProto(value string) (conversationv1.ChannelCredentialGrantScope, error) {
	switch value {
	case "once":
		return conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_ONCE, nil
	case "thread":
		return conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_THREAD, nil
	case "channel":
		return conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_CHANNEL, nil
	case "agent":
		return conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_AGENT, nil
	default:
		return conversationv1.ChannelCredentialGrantScope_CHANNEL_CREDENTIAL_GRANT_SCOPE_UNSPECIFIED, fmt.Errorf("unsupported credential grant scope %q", value)
	}
}

func channelCredentialGrantRevokeReasonFromProto(value *conversationv1.ChannelCredentialGrantRevokeReason) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_AGENT_DELETED:
		return "agent_deleted", nil
	case conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_AGENT_REMOVED:
		return "agent_removed", nil
	case conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_DELETED:
		return "credential_deleted", nil
	case conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_ROTATED:
		return "credential_rotated", nil
	case conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_GRANTOR:
		return "grantor", nil
	default:
		return "", invalidArgument("revoke reason must be a known value")
	}
}

func channelCredentialGrantRevokeReasonRecordToProto(value string) (conversationv1.ChannelCredentialGrantRevokeReason, error) {
	switch value {
	case "agent_deleted":
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_AGENT_DELETED, nil
	case "agent_removed":
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_AGENT_REMOVED, nil
	case "credential_deleted":
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_DELETED, nil
	case "credential_rotated":
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_CREDENTIAL_ROTATED, nil
	case "grantor":
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_GRANTOR, nil
	default:
		return conversationv1.ChannelCredentialGrantRevokeReason_CHANNEL_CREDENTIAL_GRANT_REVOKE_REASON_UNSPECIFIED, fmt.Errorf("unsupported credential grant revoke reason %q", value)
	}
}

func channelJobStatusFromProto(value conversationv1.ChannelJobStatus) (string, error) {
	switch value {
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_QUEUED:
		return "queued", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING:
		return "running", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_COMPLETED:
		return "completed", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_FAILED:
		return "failed", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_CANCELLED:
		return "cancelled", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_SILENT:
		return "silent", nil
	case conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_MERGED:
		return "merged", nil
	default:
		return "", invalidArgument("status must be a known job status")
	}
}

func channelJobStatusRecordToProto(value string) (conversationv1.ChannelJobStatus, error) {
	switch value {
	case "queued":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_QUEUED, nil
	case "running":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_RUNNING, nil
	case "completed":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_COMPLETED, nil
	case "failed":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_FAILED, nil
	case "cancelled":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_CANCELLED, nil
	case "silent":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_SILENT, nil
	case "merged":
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_MERGED, nil
	default:
		return conversationv1.ChannelJobStatus_CHANNEL_JOB_STATUS_UNSPECIFIED, fmt.Errorf("unsupported job status %q", value)
	}
}

func channelJobBlockCodeFromProto(value *conversationv1.ChannelJobBlockCode) (string, error) {
	if value == nil {
		return "", nil
	}
	switch *value {
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_ACCESS_DENIED:
		return "access_denied", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_ACCESS_REQUEST_PENDING:
		return "access_request_pending", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_AWAITING_PRIMARY:
		return "awaiting_primary", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_APPROVAL_PENDING:
		return "device_approval_pending", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_OFFLINE:
		return "device_offline", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_REQUIRED:
		return "device_required", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DIRECTORY_LOCKED:
		return "directory_locked", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_INBOX_PENDING:
		return "inbox_pending", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_INBOX_SEEN:
		return "inbox_seen", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_MEMBER_BUSY:
		return "member_busy", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_TOPIC_AWAITING_HUMAN:
		return "topic_awaiting_human", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_TOPIC_BUSY:
		return "topic_busy", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_UNAVAILABLE:
		return "unavailable", nil
	case conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_WORKSPACE_CHANGED:
		return "workspace_changed", nil
	default:
		return "", invalidArgument("blocked code must be a known value")
	}
}

func channelJobBlockCodeRecordToProto(value string) (conversationv1.ChannelJobBlockCode, error) {
	switch value {
	case "access_denied":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_ACCESS_DENIED, nil
	case "access_request_pending":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_ACCESS_REQUEST_PENDING, nil
	case "awaiting_primary":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_AWAITING_PRIMARY, nil
	case "device_approval_pending":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_APPROVAL_PENDING, nil
	case "device_offline":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_OFFLINE, nil
	case "device_required":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DEVICE_REQUIRED, nil
	case "directory_locked":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_DIRECTORY_LOCKED, nil
	case "inbox_pending":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_INBOX_PENDING, nil
	case "inbox_seen":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_INBOX_SEEN, nil
	case "member_busy":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_MEMBER_BUSY, nil
	case "topic_awaiting_human":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_TOPIC_AWAITING_HUMAN, nil
	case "topic_busy":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_TOPIC_BUSY, nil
	case "unavailable":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_UNAVAILABLE, nil
	case "workspace_changed":
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_WORKSPACE_CHANGED, nil
	default:
		return conversationv1.ChannelJobBlockCode_CHANNEL_JOB_BLOCK_CODE_UNSPECIFIED, fmt.Errorf("unsupported job block code %q", value)
	}
}

func channelSectionRecordToProto(rec *store.ChannelSectionRecord) (*conversationv1.ChannelSection, error) {
	if rec == nil {
		return nil, nil
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	var sortValue *int32
	if rec.Sort != nil {
		v := int32(*rec.Sort)
		sortValue = &v
	}
	return &conversationv1.ChannelSection{
		Id:          rec.ID,
		UserId:      rec.UserID,
		WorkspaceId: copyString(rec.WorkspaceID),
		Name:        rec.Name,
		Sort:        sortValue,
		Collapsed:   rec.Collapsed,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func channelSectionRecordsToProto(records []*store.ChannelSectionRecord) ([]*conversationv1.ChannelSection, error) {
	items := make([]*conversationv1.ChannelSection, len(records))
	for i, rec := range records {
		item, err := channelSectionRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelMessageFileRecordToProto(rec *store.ChannelMessageFileRecord) (*conversationv1.ChannelMessageFile, error) {
	if rec == nil {
		return nil, nil
	}
	metadata, err := toProtoStruct(rec.FileMetadata)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMessageFile{
		Id:           rec.ID,
		MessageId:    rec.MessageID,
		FileId:       rec.FileID,
		SortOrder:    int32(rec.SortOrder),
		FileName:     rec.FileName,
		FileType:     rec.FileType,
		FileSize:     int32(rec.FileSize),
		FileUrl:      rec.FileURL,
		FileMetadata: metadata,
	}, nil
}

func channelMessageFileRecordsToProto(records []*store.ChannelMessageFileRecord) ([]*conversationv1.ChannelMessageFile, error) {
	items := make([]*conversationv1.ChannelMessageFile, len(records))
	for i, rec := range records {
		item, err := channelMessageFileRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelMemberGrantRecordToProto(rec *store.ChannelMemberGrantRecord) (*conversationv1.ChannelMemberGrant, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := channelGrantStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	decidedAt, err := toProtoOptionalTimestamp(rec.DecidedAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	var revokeReason *conversationv1.ChannelMemberGrantRevokeReason
	if rec.RevokeReason != nil && *rec.RevokeReason != "" {
		mapped, mapErr := channelMemberGrantRevokeReasonRecordToProto(*rec.RevokeReason)
		if mapErr != nil {
			return nil, mapErr
		}
		revokeReason = &mapped
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMemberGrant{
		Id:                  rec.ID,
		ChannelId:           rec.ChannelID,
		MemberId:            rec.MemberID,
		DeviceOwnerId:       rec.DeviceOwnerID,
		DeviceId:            rec.DeviceID,
		WorkingDirectory:    rec.WorkingDirectory,
		RequestedByMemberId: rec.RequestedByMemberID,
		Status:              status,
		DecidedAt:           decidedAt,
		RevokedAt:           revokedAt,
		RevokeReason:        revokeReason,
		Metadata:            metadata,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
	}, nil
}

func channelMemberGrantRecordsToProto(records []*store.ChannelMemberGrantRecord) ([]*conversationv1.ChannelMemberGrant, error) {
	items := make([]*conversationv1.ChannelMemberGrant, len(records))
	for i, rec := range records {
		item, err := channelMemberGrantRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelAgentGrantRecordToProto(rec *store.ChannelAgentGrantRecord) (*conversationv1.ChannelAgentGrant, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := channelGrantStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	decidedAt, err := toProtoOptionalTimestamp(rec.DecidedAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	var revokeReason *conversationv1.ChannelAgentGrantRevokeReason
	if rec.RevokeReason != nil && *rec.RevokeReason != "" {
		mapped, mapErr := channelAgentGrantRevokeReasonRecordToProto(*rec.RevokeReason)
		if mapErr != nil {
			return nil, mapErr
		}
		revokeReason = &mapped
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelAgentGrant{
		Id:                  rec.ID,
		ChannelId:           rec.ChannelID,
		MemberId:            rec.MemberID,
		OwnerId:             rec.OwnerID,
		GranteeMemberId:     copyString(rec.GranteeMemberID),
		ThreadId:            copyString(rec.ThreadID),
		RequestedByMemberId: copyString(rec.RequestedByMemberID),
		Status:              status,
		DecidedAt:           decidedAt,
		RevokedAt:           revokedAt,
		RevokeReason:        revokeReason,
		Metadata:            metadata,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
	}, nil
}

func channelAgentGrantRecordsToProto(records []*store.ChannelAgentGrantRecord) ([]*conversationv1.ChannelAgentGrant, error) {
	items := make([]*conversationv1.ChannelAgentGrant, len(records))
	for i, rec := range records {
		item, err := channelAgentGrantRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelCredentialGrantRecordToProto(rec *store.ChannelCredentialGrantRecord) (*conversationv1.ChannelCredentialGrant, error) {
	if rec == nil {
		return nil, nil
	}
	scope, err := channelCredentialGrantScopeRecordToProto(rec.Scope)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoOptionalTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	var revokeReason *conversationv1.ChannelCredentialGrantRevokeReason
	if rec.RevokeReason != nil && *rec.RevokeReason != "" {
		mapped, mapErr := channelCredentialGrantRevokeReasonRecordToProto(*rec.RevokeReason)
		if mapErr != nil {
			return nil, mapErr
		}
		revokeReason = &mapped
	}
	lastUsedAt, err := toProtoOptionalTimestamp(rec.LastUsedAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelCredentialGrant{
		Id:                rec.ID,
		GrantorId:         rec.GrantorID,
		WorkspaceId:       copyString(rec.WorkspaceID),
		AgentId:           rec.AgentID,
		Key:               rec.Key,
		CredentialId:      int32(rec.CredentialID),
		Scope:             scope,
		ChannelId:         copyString(rec.ChannelID),
		ThreadId:          copyString(rec.ThreadID),
		SourceMessageId:   copyString(rec.SourceMessageID),
		RequesterId:       copyString(rec.RequesterID),
		ContinueMessageId: copyString(rec.ContinueMessageID),
		ExpiresAt:         expiresAt,
		RevokedAt:         revokedAt,
		RevokeReason:      revokeReason,
		LastUsedAt:        lastUsedAt,
		LastUsedBy:        copyString(rec.LastUsedBy),
		LastOperationId:   copyString(rec.LastOperationID),
		UseCount:          int32(rec.UseCount),
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
		Expired:           rec.Expired(time.Now()),
	}, nil
}

func channelCredentialGrantRecordsToProto(records []*store.ChannelCredentialGrantRecord) ([]*conversationv1.ChannelCredentialGrant, error) {
	items := make([]*conversationv1.ChannelCredentialGrant, len(records))
	for i, rec := range records {
		item, err := channelCredentialGrantRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelJobRecordToProto(rec *store.ChannelJobRecord) (*conversationv1.ChannelJob, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := channelJobStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	var blockedCode *conversationv1.ChannelJobBlockCode
	if rec.BlockedCode != nil && *rec.BlockedCode != "" {
		mapped, mapErr := channelJobBlockCodeRecordToProto(*rec.BlockedCode)
		if mapErr != nil {
			return nil, mapErr
		}
		blockedCode = &mapped
	}
	claimedAt, err := toProtoOptionalTimestamp(rec.ClaimedAt)
	if err != nil {
		return nil, err
	}
	acceptedAt, err := toProtoOptionalTimestamp(rec.AcceptedAt)
	if err != nil {
		return nil, err
	}
	leaseExpiresAt, err := toProtoOptionalTimestamp(rec.LeaseExpiresAt)
	if err != nil {
		return nil, err
	}
	isolatedAt, err := toProtoOptionalTimestamp(rec.IsolatedAt)
	if err != nil {
		return nil, err
	}
	manifest, err := toProtoStruct(rec.Manifest)
	if err != nil {
		return nil, err
	}
	executionConfig, err := toProtoStruct(rec.ExecutionConfig)
	if err != nil {
		return nil, err
	}
	wake, err := toProtoStruct(rec.Wake)
	if err != nil {
		return nil, err
	}
	ask, err := toProtoStruct(rec.Ask)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelJob{
		Id:                 rec.ID,
		ChannelId:          rec.ChannelID,
		MemberId:           rec.MemberID,
		MessageId:          rec.MessageID,
		ThreadId:           copyString(rec.ThreadID),
		RequesterMemberId:  rec.RequesterMemberID,
		DeliveryKey:        rec.DeliveryKey,
		Status:             status,
		BlockedReason:      copyString(rec.BlockedReason),
		BlockedCode:        blockedCode,
		ClaimedAt:          claimedAt,
		TopicId:            copyString(rec.TopicID),
		OperationId:        copyString(rec.OperationID),
		Manifest:           manifest,
		ExecutionConfig:    executionConfig,
		DeviceId:           copyString(rec.DeviceID),
		WorkingDirectory:   copyString(rec.WorkingDirectory),
		AcceptedAt:         acceptedAt,
		LeaseOwner:         copyString(rec.LeaseOwner),
		LeaseExpiresAt:     leaseExpiresAt,
		WriterHeld:         rec.WriterHeld,
		IsolatedAt:         isolatedAt,
		Draft:              copyString(rec.Draft),
		PublicationRevoked: rec.PublicationRevoked,
		PublishedMessageId: copyString(rec.PublishedMessageID),
		Wake:               wake,
		Ask:                ask,
		Version:            rec.Version,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func channelJobRecordsToProto(records []*store.ChannelJobRecord) ([]*conversationv1.ChannelJob, error) {
	items := make([]*conversationv1.ChannelJob, len(records))
	for i, rec := range records {
		item, err := channelJobRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelAuditRecordToProto(rec *store.ChannelAuditRecord) (*conversationv1.ChannelAudit, error) {
	if rec == nil {
		return nil, nil
	}
	details, err := toProtoStruct(rec.Details)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelAudit{
		Id:        rec.ID,
		ChannelId: rec.ChannelID,
		Event:     rec.Event,
		TargetId:  rec.TargetID,
		Details:   details,
		CreatedAt: createdAt,
	}, nil
}

func channelAuditRecordsToProto(records []*store.ChannelAuditRecord) ([]*conversationv1.ChannelAudit, error) {
	items := make([]*conversationv1.ChannelAudit, len(records))
	for i, rec := range records {
		item, err := channelAuditRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func optionalStringValue(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
