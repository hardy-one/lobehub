package api

import (
	"fmt"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func toProtoDevice(rec *store.DeviceRecord) (*integrationv1.Device, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil device record")
	}
	firstSeen, err := toProtoTimestamp(rec.FirstSeenAt)
	if err != nil {
		return nil, err
	}
	lastSeen, err := toProtoTimestamp(rec.LastSeenAt)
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
	workingDirs, err := toProtoValue(rec.WorkingDirs)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	return &integrationv1.Device{
		Id:                 rec.ID,
		UserId:             rec.UserID,
		DeviceId:           rec.DeviceID,
		IdentitySource:     rec.IdentitySource,
		Hostname:           rec.Hostname,
		Platform:           rec.Platform,
		FriendlyName:       rec.FriendlyName,
		DefaultCwd:         rec.DefaultCWD,
		RecentCwds:         rec.RecentCWDs,
		FirstSeenAt:        firstSeen,
		LastSeenAt:         lastSeen,
		AccessedAt:         accessedAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		WorkspaceId:        rec.WorkspaceID,
		WorkingDirs:        workingDirs,
		Visibility:         deviceVisibilityPtr(rec.Visibility),
		SharedFromDeviceId: rec.SharedFromDeviceID,
		Architecture:       rec.Architecture,
		Metadata:           metadata,
	}, nil
}

func toProtoDeviceExecGrant(rec *store.DeviceExecGrantRecord) (*integrationv1.DeviceExecGrant, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil device exec grant record")
	}
	expiresAt, err := toProtoOptionalTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	revokedAt, err := toProtoOptionalTimestamp(rec.RevokedAt)
	if err != nil {
		return nil, err
	}
	lastUsedAt, err := toProtoOptionalTimestamp(rec.LastUsedAt)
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
	return &integrationv1.DeviceExecGrant{
		Id:          rec.ID,
		WorkspaceId: rec.WorkspaceID,
		DeviceId:    rec.DeviceID,
		GranteeId:   rec.GranteeID,
		GrantedBy:   rec.GrantedBy,
		Note:        rec.Note,
		ExpiresAt:   expiresAt,
		RevokedAt:   revokedAt,
		RevokedBy:   rec.RevokedBy,
		LastUsedAt:  lastUsedAt,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func toProtoManagedExecGrant(
	rec *store.ManagedDeviceExecGrantRecord,
) (*integrationv1.ManagedDeviceExecGrant, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil managed device exec grant")
	}
	grant, err := toProtoDeviceExecGrant(&rec.Grant)
	if err != nil {
		return nil, err
	}
	return &integrationv1.ManagedDeviceExecGrant{
		Grant:              grant,
		EnrollerUserId:     rec.EnrollerUserID,
		DeviceFriendlyName: rec.DeviceFriendlyName,
		DeviceHostname:     rec.DeviceHostname,
		DeviceVisibility:   deviceVisibilityRecordToProto(rec.DeviceVisibility),
		Grantee: &integrationv1.DeviceExecGrantUser{
			Id:       rec.Grant.GranteeID,
			Username: rec.GranteeUsername,
			FullName: rec.GranteeFullName,
			Avatar:   rec.GranteeAvatar,
		},
		Granter: &integrationv1.DeviceExecGrantUser{
			Id:       rec.Grant.GrantedBy,
			Username: rec.GranterUsername,
			FullName: rec.GranterFullName,
			Avatar:   rec.GranterAvatar,
		},
	}, nil
}

func toProtoConnector(rec *store.ConnectorRecord) (*integrationv1.Connector, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil connector record")
	}
	mcpStdio, err := toProtoStruct(rec.MCPStdioConfig)
	if err != nil {
		return nil, err
	}
	oidc, err := toProtoStruct(core.SanitizeConnectorOIDCConfig(rec.OIDCConfig))
	if err != nil {
		return nil, err
	}
	tokenExpiresAt, err := toProtoOptionalTimestamp(rec.TokenExpiresAt)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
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
	return &integrationv1.Connector{
		Id:                rec.ID,
		UserId:            rec.UserID,
		WorkspaceId:       rec.WorkspaceID,
		AgentId:           rec.AgentID,
		Identifier:        rec.Identifier,
		Name:              rec.Name,
		SourceType:        connectorSourceTypeRecordToProto(rec.SourceType),
		McpServerUrl:      rec.MCPServerURL,
		McpConnectionType: connectorMCPConnectionTypeRecordToProto(rec.MCPConnectionType),
		McpStdioConfig:    mcpStdio,
		Status:            connectorStatusRecordToProto(rec.Status),
		IsEnabled:         rec.IsEnabled,
		OidcConfig:        oidc,
		HasCredentials:    rec.HasCredentials,
		TokenExpiresAt:    tokenExpiresAt,
		Metadata:          metadata,
		Visibility:        connectorVisibilityRecordToProto(rec.Visibility),
		AccessedAt:        accessedAt,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}

func toProtoInboundWebhook(rec *store.InboundWebhookRecord) (*integrationv1.InboundWebhook, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil inbound webhook record")
	}
	verification, err := toProtoStruct(rec.Verification)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(rec.Config)
	if err != nil {
		return nil, err
	}
	state, err := toProtoStruct(rec.State)
	if err != nil {
		return nil, err
	}
	nextMaintenance, err := toProtoOptionalTimestamp(rec.NextMaintenanceAt)
	if err != nil {
		return nil, err
	}
	lastDelivery, err := toProtoOptionalTimestamp(rec.LastDeliveryAt)
	if err != nil {
		return nil, err
	}
	wakeWindow, err := toProtoTimestamp(rec.WakeWindowStartedAt)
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
	return &integrationv1.InboundWebhook{
		Id:                  rec.ID,
		UserId:              rec.UserID,
		WorkspaceId:         rec.WorkspaceID,
		Kind:                webhookKindRecordToProto(rec.Kind),
		Name:                rec.Name,
		Status:              webhookStatusRecordToProto(rec.Status),
		AgentId:             rec.AgentID,
		TopicId:             rec.TopicID,
		Instructions:        rec.Instructions,
		HasSecret:           rec.HasSecret,
		Verification:        verification,
		Config:              config,
		State:               state,
		ConnectorId:         rec.ConnectorID,
		DedupeKey:           rec.DedupeKey,
		NextMaintenanceAt:   nextMaintenance,
		MaintenanceFailures: int32(rec.MaintenanceFailures),
		LastDeliveryAt:      lastDelivery,
		LastError:           rec.LastError,
		WakeCount:           int32(rec.WakeCount),
		WakeWindowStartedAt: wakeWindow,
		AccessedAt:          accessedAt,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
		Identifier:          inboundWebhookIdentifier(rec),
	}, nil
}

func inboundWebhookIdentifier(rec *store.InboundWebhookRecord) string {
	if rec == nil {
		return ""
	}
	switch rec.Kind {
	case core.WebhookKindGeneric:
		return core.GenericWebhookIdentifierOf(rec.Config, rec.ID)
	case core.WebhookKindMCPEvents:
		if eventName, ok := rec.Config["eventName"].(string); ok {
			return eventName
		}
	}
	return ""
}

func connectorCredentialsFromProto(
	value *integrationv1.ConnectorCredentials,
) (*app.ConnectorCredentials, error) {
	if value == nil {
		return nil, nil
	}
	switch kind := value.Kind.(type) {
	case *integrationv1.ConnectorCredentials_BearerToken:
		if kind.BearerToken == "" {
			return nil, invalidArgument("token is required")
		}
		return &app.ConnectorCredentials{Type: "bearer", Token: kind.BearerToken}, nil
	case *integrationv1.ConnectorCredentials_ApiKey:
		if kind.ApiKey == "" {
			return nil, invalidArgument("apiKey is required")
		}
		return &app.ConnectorCredentials{Type: "apikey", APIKey: kind.ApiKey}, nil
	case *integrationv1.ConnectorCredentials_Header:
		if kind.Header == nil || len(kind.Header.Headers) == 0 {
			return nil, invalidArgument("headers must contain at least one entry")
		}
		headers := make(map[string]string, len(kind.Header.Headers))
		for key, headerValue := range kind.Header.Headers {
			headers[key] = headerValue
		}
		return &app.ConnectorCredentials{Type: "header", Headers: headers}, nil
	default:
		return nil, invalidArgument("credentials are required")
	}
}
