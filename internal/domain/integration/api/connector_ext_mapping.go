package api

import (
	"fmt"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func connectorLinkStatusFromProto(
	value integrationv1.ConnectorLinkStatus,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_UNSPECIFIED:
		if required {
			return "", invalidArgument("status is required")
		}
		return "", nil
	case integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED:
		return core.ConnectorLinkStatusConnected, nil
	case integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_ERROR:
		return core.ConnectorLinkStatusError, nil
	default:
		return "", invalidArgument("status must be connected or error")
	}
}

func connectorLinkStatusRecordToProto(value string) integrationv1.ConnectorLinkStatus {
	switch value {
	case core.ConnectorLinkStatusConnected:
		return integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED
	case core.ConnectorLinkStatusError:
		return integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_ERROR
	default:
		return integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_UNSPECIFIED
	}
}

func connectorLinkTargetModeFromProto(
	value integrationv1.ConnectorLinkTargetMode,
) (store.ConnectorLinkTargetMode, error) {
	switch value {
	case integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_UNSPECIFIED,
		integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_NEW:
		return store.ConnectorLinkTargetNew, nil
	case integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_EXISTING:
		return store.ConnectorLinkTargetExisting, nil
	default:
		return "", invalidArgument("target must be NEW or EXISTING")
	}
}

func connectorLinkOutcomeRecordToProto(
	value string,
) integrationv1.ConnectorLinkAuthorizationOutcome {
	switch value {
	case "created":
		return integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_CREATED
	case "reauthorized":
		return integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_REAUTHORIZED
	case "matchedExisting":
		return integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_MATCHED_EXISTING
	default:
		return integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_UNSPECIFIED
	}
}

func connectorOAuthCredentialsFromProto(
	value *integrationv1.ConnectorOAuthCredentials,
) (app.ConnectorOAuthCredentialsInput, error) {
	if value == nil {
		return app.ConnectorOAuthCredentialsInput{}, invalidArgument("credentials are required")
	}
	if value.AccessToken == "" {
		return app.ConnectorOAuthCredentialsInput{}, invalidArgument("accessToken is required")
	}
	return app.ConnectorOAuthCredentialsInput{
		AccessToken:             value.AccessToken,
		RefreshToken:            value.RefreshToken,
		ClientSecret:            value.ClientSecret,
		RegistrationAccessToken: value.RegistrationAccessToken,
		ExpiresAt:               value.ExpiresAt,
		Scope:                   value.Scope,
		RefreshState:            structFromProto(value.RefreshState),
	}, nil
}

func toProtoConnectorLink(
	rec *store.ConnectorLinkRecord,
	expired bool,
) (*integrationv1.ConnectorLink, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil connector link record")
	}
	profile, err := toProtoStruct(rec.Profile)
	if err != nil {
		return nil, err
	}
	tokenExpiresAt, err := toProtoOptionalTimestamp(rec.TokenExpiresAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.ConnectorLink{
		Id:                 rec.ID,
		ConnectorId:        rec.ConnectorID,
		UserId:             rec.UserID,
		Name:               rec.Name,
		Status:             connectorLinkStatusRecordToProto(rec.Status),
		ExternalAccountId:  rec.ExternalAccountID,
		Profile:            profile,
		TokenExpiresAt:     tokenExpiresAt,
		Expired:            expired,
		CreatedAt:          createdAt,
		AuthorizedByAvatar: rec.AuthorizedByAvatar,
		AuthorizedByName:   rec.AuthorizedByName,
	}, nil
}

func connectorToolCRUDTypeFromProto(
	value integrationv1.ToolCrudType,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ToolCrudType_TOOL_CRUD_TYPE_UNSPECIFIED:
		if required {
			return "", invalidArgument("crudType is required")
		}
		return "", nil
	case integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ:
		return core.ToolCRUDTypeRead, nil
	case integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE:
		return core.ToolCRUDTypeWrite, nil
	case integrationv1.ToolCrudType_TOOL_CRUD_TYPE_UPDATE:
		return core.ToolCRUDTypeUpdate, nil
	case integrationv1.ToolCrudType_TOOL_CRUD_TYPE_DELETE:
		return core.ToolCRUDTypeDelete, nil
	default:
		return "", invalidArgument("crudType must be read, write, update or delete")
	}
}

func connectorToolCRUDTypeRecordToProto(value string) integrationv1.ToolCrudType {
	switch value {
	case core.ToolCRUDTypeRead:
		return integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ
	case core.ToolCRUDTypeWrite:
		return integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE
	case core.ToolCRUDTypeUpdate:
		return integrationv1.ToolCrudType_TOOL_CRUD_TYPE_UPDATE
	case core.ToolCRUDTypeDelete:
		return integrationv1.ToolCrudType_TOOL_CRUD_TYPE_DELETE
	default:
		return integrationv1.ToolCrudType_TOOL_CRUD_TYPE_UNSPECIFIED
	}
}

func connectorToolPermissionFromProto(
	value integrationv1.ConnectorToolPermission,
	required bool,
) (string, error) {
	switch value {
	case integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_UNSPECIFIED:
		if required {
			return "", invalidArgument("permission is required")
		}
		return "", nil
	case integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO:
		return core.ConnectorToolPermissionAuto, nil
	case integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL:
		return core.ConnectorToolPermissionNeedsApproval, nil
	case integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED:
		return core.ConnectorToolPermissionDisabled, nil
	default:
		return "", invalidArgument("permission must be auto, needs_approval or disabled")
	}
}

func connectorToolPermissionRecordToProto(value string) integrationv1.ConnectorToolPermission {
	switch value {
	case core.ConnectorToolPermissionAuto:
		return integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO
	case core.ConnectorToolPermissionNeedsApproval:
		return integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL
	case core.ConnectorToolPermissionDisabled:
		return integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED
	default:
		return integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_UNSPECIFIED
	}
}

func toProtoConnectorTool(rec *store.ConnectorToolRecord) (*integrationv1.ConnectorTool, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil connector tool record")
	}
	inputSchema, err := toProtoStruct(rec.InputSchema)
	if err != nil {
		return nil, err
	}
	outputSchema, err := toProtoStruct(rec.OutputSchema)
	if err != nil {
		return nil, err
	}
	renderConfig, err := toProtoStruct(rec.RenderConfig)
	if err != nil {
		return nil, err
	}
	workArtifactConfig, err := toProtoStruct(rec.WorkArtifactConfig)
	if err != nil {
		return nil, err
	}
	limitConfig, err := toProtoStruct(rec.LimitConfig)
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
	return &integrationv1.ConnectorTool{
		Id:                 rec.ID,
		UserConnectorId:    rec.UserConnectorID,
		UserId:             rec.UserID,
		WorkspaceId:        rec.WorkspaceID,
		ToolName:           rec.ToolName,
		DisplayName:        rec.DisplayName,
		Description:        rec.Description,
		InputSchema:        inputSchema,
		OutputSchema:       outputSchema,
		CrudType:           connectorToolCRUDTypeRecordToProto(rec.CRUDType),
		RenderConfig:       renderConfig,
		Permission:         connectorToolPermissionRecordToProto(rec.Permission),
		IsWorkArtifact:     rec.IsWorkArtifact,
		WorkArtifactConfig: workArtifactConfig,
		LimitConfig:        limitConfig,
		Metadata:           metadata,
		AccessedAt:         accessedAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func toProtoConfigurableConnector(
	rec *store.ConfigurableConnectorRecord,
) (*integrationv1.ConfigurableConnector, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil configurable connector record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.ConfigurableConnector{
		Id:                       rec.ID,
		Identifier:               rec.Identifier,
		AgentId:                  rec.AgentID,
		SourceType:               connectorSourceTypeRecordToProto(rec.SourceType),
		Status:                   connectorStatusRecordToProto(rec.Status),
		IsEnabled:                rec.IsEnabled,
		MigratedFromCustomPlugin: rec.MigratedFromCustomPlugin,
		CreatedAt:                createdAt,
	}, nil
}

func connectorToolInputsFromProto(
	items []*integrationv1.ConnectorToolInput,
) ([]app.SyncConnectorToolInput, error) {
	inputs := make([]app.SyncConnectorToolInput, 0, len(items))
	for _, item := range items {
		if item == nil {
			return nil, invalidArgument("tool entries must not be empty")
		}
		crudType, err := connectorToolCRUDTypeFromProto(item.GetCrudType(), true)
		if err != nil {
			return nil, err
		}
		permission, err := connectorToolPermissionFromProto(item.GetDefaultPermission(), false)
		if err != nil {
			return nil, err
		}
		var permissionPtr *string
		if permission != "" {
			permissionPtr = &permission
		}
		inputs = append(inputs, app.SyncConnectorToolInput{
			ToolName:          item.GetToolName(),
			DisplayName:       item.DisplayName,
			Description:       item.Description,
			InputSchema:       structFromProto(item.GetInputSchema()),
			OutputSchema:      structFromProto(item.GetOutputSchema()),
			CRUDType:          crudType,
			DefaultPermission: permissionPtr,
			RenderConfig:      structFromProto(item.GetRenderConfig()),
			Metadata:          structFromProto(item.GetMetadata()),
		})
	}
	return inputs, nil
}

func connectorRunTargetFromProto(
	value *integrationv1.ConnectorRunTarget,
) store.ConnectorRunTarget {
	if value == nil {
		return store.ConnectorRunTarget{}
	}
	target := store.ConnectorRunTarget{}
	if value.AgentId != nil {
		target.AgentID = *value.AgentId
	}
	if value.TopicId != nil {
		target.TopicID = *value.TopicId
	}
	return target
}
