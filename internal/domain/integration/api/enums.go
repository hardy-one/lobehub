package api

import (
	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
)

func deviceScopeFromProto(value integrationv1.DeviceScope) (app.DeviceScope, error) {
	switch value {
	case integrationv1.DeviceScope_DEVICE_SCOPE_UNSPECIFIED:
		return app.DeviceScopeAuto, nil
	case integrationv1.DeviceScope_DEVICE_SCOPE_PERSONAL:
		return app.DeviceScopePersonal, nil
	case integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE:
		return app.DeviceScopeWorkspace, nil
	default:
		return app.DeviceScopeAuto, invalidArgument("invalid device scope")
	}
}

func deviceVisibilityFromProto(
	value integrationv1.DeviceVisibility,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.DeviceVisibility_DEVICE_VISIBILITY_UNSPECIFIED:
		if required {
			return "", invalidArgument("visibility is required")
		}
		return "", nil
	case integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PRIVATE:
		return core.DeviceVisibilityPrivate, nil
	case integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC:
		return core.DeviceVisibilityPublic, nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func deviceVisibilityRecordToProto(value string) integrationv1.DeviceVisibility {
	switch value {
	case core.DeviceVisibilityPrivate:
		return integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PRIVATE
	case core.DeviceVisibilityPublic:
		return integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC
	default:
		return integrationv1.DeviceVisibility_DEVICE_VISIBILITY_UNSPECIFIED
	}
}

func deviceVisibilityPtr(value string) *integrationv1.DeviceVisibility {
	converted := deviceVisibilityRecordToProto(value)
	if converted == integrationv1.DeviceVisibility_DEVICE_VISIBILITY_UNSPECIFIED {
		return nil
	}
	return &converted
}

func connectorSourceTypeFromProto(value integrationv1.ConnectorSourceType) (string, error) {
	switch value {
	case integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_BUILTIN:
		return core.ConnectorSourceTypeBuiltin, nil
	case integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM:
		return core.ConnectorSourceTypeCustom, nil
	case integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_MARKETPLACE:
		return core.ConnectorSourceTypeMarketplace, nil
	default:
		return "", invalidArgument("sourceType must be builtin, custom or marketplace")
	}
}

func connectorSourceTypeRecordToProto(value string) integrationv1.ConnectorSourceType {
	switch value {
	case core.ConnectorSourceTypeBuiltin:
		return integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_BUILTIN
	case core.ConnectorSourceTypeCustom:
		return integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM
	case core.ConnectorSourceTypeMarketplace:
		return integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_MARKETPLACE
	default:
		return integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_UNSPECIFIED
	}
}

func connectorStatusFromProto(
	value integrationv1.ConnectorStatus,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ConnectorStatus_CONNECTOR_STATUS_UNSPECIFIED:
		if required {
			return "", invalidArgument("status is required")
		}
		return "", nil
	case integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED:
		return core.ConnectorStatusConnected, nil
	case integrationv1.ConnectorStatus_CONNECTOR_STATUS_DISCONNECTED:
		return core.ConnectorStatusDisconnected, nil
	case integrationv1.ConnectorStatus_CONNECTOR_STATUS_ERROR:
		return core.ConnectorStatusError, nil
	default:
		return "", invalidArgument("status must be connected, disconnected or error")
	}
}

func connectorStatusRecordToProto(value string) integrationv1.ConnectorStatus {
	switch value {
	case core.ConnectorStatusConnected:
		return integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED
	case core.ConnectorStatusDisconnected:
		return integrationv1.ConnectorStatus_CONNECTOR_STATUS_DISCONNECTED
	case core.ConnectorStatusError:
		return integrationv1.ConnectorStatus_CONNECTOR_STATUS_ERROR
	default:
		return integrationv1.ConnectorStatus_CONNECTOR_STATUS_UNSPECIFIED
	}
}

func connectorMCPConnectionTypeFromProto(
	value integrationv1.ConnectorMcpConnectionType,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_UNSPECIFIED:
		if required {
			return "", invalidArgument("mcpConnectionType is required")
		}
		return "", nil
	case integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP:
		return core.ConnectorMCPConnectionTypeHTTP, nil
	case integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_STDIO:
		return core.ConnectorMCPConnectionTypeStdio, nil
	case integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_CLOUD:
		return core.ConnectorMCPConnectionTypeCloud, nil
	default:
		return "", invalidArgument("mcpConnectionType must be http, stdio or cloud")
	}
}

func connectorMCPConnectionTypeRecordToProto(
	value *string,
) *integrationv1.ConnectorMcpConnectionType {
	if value == nil {
		return nil
	}
	var converted integrationv1.ConnectorMcpConnectionType
	switch *value {
	case core.ConnectorMCPConnectionTypeHTTP:
		converted = integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP
	case core.ConnectorMCPConnectionTypeStdio:
		converted = integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_STDIO
	case core.ConnectorMCPConnectionTypeCloud:
		converted = integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_CLOUD
	default:
		converted = integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_UNSPECIFIED
	}
	return &converted
}

func connectorVisibilityFromProto(
	value integrationv1.ConnectorVisibility,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED:
		if required {
			return "", invalidArgument("visibility is required")
		}
		return "", nil
	case integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE:
		return core.ConnectorVisibilityPrivate, nil
	case integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC:
		return core.ConnectorVisibilityPublic, nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func connectorVisibilityRecordToProto(value string) integrationv1.ConnectorVisibility {
	switch value {
	case core.ConnectorVisibilityPrivate:
		return integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE
	case core.ConnectorVisibilityPublic:
		return integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC
	default:
		return integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED
	}
}

func webhookKindFromProto(value integrationv1.InboundWebhookKind) (string, error) {
	switch value {
	case integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_UNSPECIFIED:
		return "", nil
	case integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC:
		return core.WebhookKindGeneric, nil
	case integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS:
		return core.WebhookKindMCPEvents, nil
	default:
		return "", invalidArgument("kind must be generic or mcp_events")
	}
}

func webhookKindRecordToProto(value string) integrationv1.InboundWebhookKind {
	switch value {
	case core.WebhookKindGeneric:
		return integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_GENERIC
	case core.WebhookKindMCPEvents:
		return integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_MCP_EVENTS
	default:
		return integrationv1.InboundWebhookKind_INBOUND_WEBHOOK_KIND_UNSPECIFIED
	}
}

func webhookStatusFromProto(
	value integrationv1.InboundWebhookStatus,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_UNSPECIFIED:
		if required {
			return "", invalidArgument("status is required")
		}
		return "", nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PENDING:
		return core.WebhookStatusPending, nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE:
		return core.WebhookStatusActive, nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR:
		return core.WebhookStatusError, nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_TERMINATED:
		return core.WebhookStatusTerminated, nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_DELETING:
		return core.WebhookStatusDeleting, nil
	case integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED:
		return core.WebhookStatusPaused, nil
	default:
		return "", invalidArgument("status must be a known webhook status")
	}
}

func webhookStatusRecordToProto(value string) integrationv1.InboundWebhookStatus {
	switch value {
	case core.WebhookStatusPending:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PENDING
	case core.WebhookStatusActive:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ACTIVE
	case core.WebhookStatusError:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_ERROR
	case core.WebhookStatusTerminated:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_TERMINATED
	case core.WebhookStatusDeleting:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_DELETING
	case core.WebhookStatusPaused:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_PAUSED
	default:
		return integrationv1.InboundWebhookStatus_INBOUND_WEBHOOK_STATUS_UNSPECIFIED
	}
}
