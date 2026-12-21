package api

import (
	"fmt"
	"strings"
	"time"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func optionalTimestampFromProto(
	value *integrationv1.NullableTimestamp,
	field string,
) (store.Optional[*time.Time], error) {
	if value == nil {
		return store.Optional[*time.Time]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*time.Time](), nil
	}
	parsed, err := timestampFromProto(value.Value, field)
	if err != nil {
		return store.Optional[*time.Time]{}, err
	}
	return store.SetOptional(parsed), nil
}

func optionalApplicationIDFromProto(value *string) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if strings.TrimSpace(*value) == "" {
		return store.ClearOptional[*string]()
	}
	copied := *value
	return store.SetOptional(&copied)
}

func toProtoAgentBotProvider(
	rec *store.AgentBotProviderRecord,
) (*integrationv1.AgentBotProvider, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent bot provider record")
	}
	settings, err := toProtoStruct(rec.Settings)
	if err != nil {
		return nil, err
	}
	lastActive, err := toProtoTimestamp(rec.LastActiveAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	return &integrationv1.AgentBotProvider{
		Id:             rec.ID,
		AgentId:        rec.AgentID,
		UserId:         rec.UserID,
		WorkspaceId:    rec.WorkspaceID,
		Platform:       rec.Platform,
		ApplicationId:  rec.ApplicationID,
		HasCredentials: rec.HasCredentials,
		Enabled:        rec.Enabled,
		Settings:       settings,
		LastActiveAt:   lastActive,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func toProtoSystemBotProvider(
	rec *store.SystemBotProviderRecord,
) (*integrationv1.SystemBotProvider, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil system bot provider record")
	}
	settings, err := toProtoStruct(rec.Settings)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	return &integrationv1.SystemBotProvider{
		Id:             rec.ID,
		Platform:       rec.Platform,
		Enabled:        rec.Enabled,
		HasCredentials: rec.HasCredentials,
		ApplicationId:  rec.ApplicationID,
		Settings:       settings,
		ConnectionMode: rec.ConnectionMode,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func toProtoMessengerInstallation(
	rec *store.MessengerInstallationRecord,
) (*integrationv1.MessengerInstallation, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil messenger installation record")
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	tokenExpiresAt, err := toProtoOptionalTimestamp(rec.TokenExpiresAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	return &integrationv1.MessengerInstallation{
		Id:                        rec.ID,
		Platform:                  rec.Platform,
		TenantId:                  rec.TenantID,
		ApplicationId:             rec.ApplicationID,
		AccountId:                 rec.AccountID,
		HasCredentials:            rec.HasCredentials,
		Metadata:                  metadata,
		TokenExpiresAt:            tokenExpiresAt,
		InstalledByUserId:         rec.InstalledByUserID,
		InstalledByPlatformUserId: rec.InstalledByPlatformUserID,
		RevokedAt:                 revokedAt,
		AccessedAt:                accessedAt,
		CreatedAt:                 createdAt,
		UpdatedAt:                 updatedAt,
	}, nil
}

func toProtoMessengerAccountLink(
	rec *store.MessengerAccountLinkRecord,
) (*integrationv1.MessengerAccountLink, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil messenger account link record")
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	return &integrationv1.MessengerAccountLink{
		Id:               rec.ID,
		UserId:           rec.UserID,
		WorkspaceId:      rec.WorkspaceID,
		Platform:         rec.Platform,
		TenantId:         rec.TenantID,
		PlatformUserId:   rec.PlatformUserID,
		PlatformUsername: rec.PlatformUsername,
		ApplicationId:    rec.ApplicationID,
		HasCredentials:   rec.HasCredentials,
		ActiveAgentId:    rec.ActiveAgentID,
		AccessedAt:       accessedAt,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	}, nil
}

func toProtoAgentInboxMessage(
	rec *store.AgentInboxMessageRecord,
) (*integrationv1.AgentInboxMessage, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent inbox message record")
	}
	receivedAt, err := toProtoTimestamp(rec.ReceivedAt)
	if err != nil {
		return nil, err
	}
	readAt, err := toProtoOptionalTimestamp(rec.ReadAt)
	if err != nil {
		return nil, err
	}
	wakeClaimedAt, err := toProtoOptionalTimestamp(rec.WakeClaimedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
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
	waitConsumed := rec.WaitConsumedBy
	if waitConsumed == nil {
		waitConsumed = []string{}
	}
	return &integrationv1.AgentInboxMessage{
		Id:             rec.ID,
		AgentId:        rec.AgentID,
		UserId:         rec.UserID,
		WorkspaceId:    rec.WorkspaceID,
		AccountId:      rec.AccountID,
		SourceType:     rec.SourceType,
		SourceId:       rec.SourceID,
		Sender:         rec.Sender,
		Title:          rec.Title,
		Preview:        rec.Preview,
		ThreadKey:      rec.ThreadKey,
		ReceivedAt:     receivedAt,
		ReadAt:         readAt,
		TopicId:        rec.TopicID,
		WakeClaimedAt:  wakeClaimedAt,
		WaitConsumedBy: waitConsumed,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

func toProtoInboxCursor(cursor *store.AgentInboxCursor) (*integrationv1.InboxCursor, error) {
	if cursor == nil {
		return nil, nil
	}
	receivedAt, err := toProtoTimestamp(cursor.ReceivedAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.InboxCursor{Id: cursor.ID, ReceivedAt: receivedAt}, nil
}

// toProtoAgentInboxEntry maps one joined inbox entry to its proto projection.
func toProtoAgentInboxEntry(
	rec *store.AgentInboxEntryRecord,
) (*integrationv1.AgentInboxEntry, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent inbox entry")
	}
	receivedAt, err := toProtoTimestamp(rec.ReceivedAt)
	if err != nil {
		return nil, err
	}
	readAt, err := toProtoOptionalTimestamp(rec.ReadAt)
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
	return &integrationv1.AgentInboxEntry{
		Id:                rec.ID,
		AgentId:           rec.AgentID,
		AccountId:         rec.AccountID,
		SourceType:        rec.SourceType,
		SourceId:          rec.SourceID,
		From:              rec.From,
		Subject:           rec.Subject,
		Preview:           rec.Preview,
		Text:              rec.Text,
		To:                rec.To,
		MessageId:         rec.MessageID,
		ProviderMessageId: rec.ProviderMessageID,
		ReplyTo:           agentMailAddressesToProto(rec.ReplyTo),
		Attachments:       agentMailAttachmentsToProto(rec.Attachments),
		Codes:             append([]string(nil), rec.Codes...),
		ThreadKey:         rec.ThreadKey,
		ReceivedAt:        receivedAt,
		ReadAt:            readAt,
		TopicId:           rec.TopicID,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}
