package api

import (
	"fmt"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func pluginTypeFromProto(value integrationv1.PluginType, required bool) (string, error) {
	switch value {
	case integrationv1.PluginType_PLUGIN_TYPE_UNSPECIFIED:
		if required {
			return "", invalidArgument("type is required")
		}
		return "", nil
	case integrationv1.PluginType_PLUGIN_TYPE_PLUGIN:
		return core.PluginTypePlugin, nil
	case integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN:
		return core.PluginTypeCustomPlugin, nil
	default:
		return "", invalidArgument("type must be plugin or customPlugin")
	}
}

func pluginTypeRecordToProto(value string) integrationv1.PluginType {
	switch value {
	case core.PluginTypePlugin:
		return integrationv1.PluginType_PLUGIN_TYPE_PLUGIN
	case core.PluginTypeCustomPlugin:
		return integrationv1.PluginType_PLUGIN_TYPE_CUSTOM_PLUGIN
	default:
		return integrationv1.PluginType_PLUGIN_TYPE_UNSPECIFIED
	}
}

func skillSourceFromProto(value integrationv1.SkillSource, required bool) (string, error) {
	switch value {
	case integrationv1.SkillSource_SKILL_SOURCE_UNSPECIFIED:
		if required {
			return "", invalidArgument("source is required")
		}
		return "", nil
	case integrationv1.SkillSource_SKILL_SOURCE_BUILTIN:
		return core.SkillSourceBuiltin, nil
	case integrationv1.SkillSource_SKILL_SOURCE_MARKET:
		return core.SkillSourceMarket, nil
	case integrationv1.SkillSource_SKILL_SOURCE_USER:
		return core.SkillSourceUser, nil
	default:
		return "", invalidArgument("source must be builtin, market or user")
	}
}

func skillSourceRecordToProto(value string) integrationv1.SkillSource {
	switch value {
	case core.SkillSourceBuiltin:
		return integrationv1.SkillSource_SKILL_SOURCE_BUILTIN
	case core.SkillSourceMarket:
		return integrationv1.SkillSource_SKILL_SOURCE_MARKET
	case core.SkillSourceUser:
		return integrationv1.SkillSource_SKILL_SOURCE_USER
	default:
		return integrationv1.SkillSource_SKILL_SOURCE_UNSPECIFIED
	}
}

func skillVisibilityFromProto(value integrationv1.SkillVisibility, required bool) (string, error) {
	switch value {
	case integrationv1.SkillVisibility_SKILL_VISIBILITY_UNSPECIFIED:
		if required {
			return "", invalidArgument("visibility is required")
		}
		return "", nil
	case integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE:
		return core.SkillVisibilityPrivate, nil
	case integrationv1.SkillVisibility_SKILL_VISIBILITY_PUBLIC:
		return core.SkillVisibilityPublic, nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func skillVisibilityRecordToProto(value string) integrationv1.SkillVisibility {
	switch value {
	case core.SkillVisibilityPrivate:
		return integrationv1.SkillVisibility_SKILL_VISIBILITY_PRIVATE
	case core.SkillVisibilityPublic:
		return integrationv1.SkillVisibility_SKILL_VISIBILITY_PUBLIC
	default:
		return integrationv1.SkillVisibility_SKILL_VISIBILITY_UNSPECIFIED
	}
}

func skillBindingVersionPolicyFromProto(value integrationv1.SkillBindingVersionPolicy) (string, error) {
	switch value {
	case integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_UNSPECIFIED:
		return "", nil
	case integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_LATEST:
		return core.SkillVersionPolicyLatest, nil
	case integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED:
		return core.SkillVersionPolicyPinned, nil
	default:
		return "", invalidArgument("versionPolicy must be latest or pinned")
	}
}

func skillBindingVersionPolicyRecordToProto(value string) integrationv1.SkillBindingVersionPolicy {
	switch value {
	case core.SkillVersionPolicyLatest:
		return integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_LATEST
	case core.SkillVersionPolicyPinned:
		return integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_PINNED
	default:
		return integrationv1.SkillBindingVersionPolicy_SKILL_BINDING_VERSION_POLICY_UNSPECIFIED
	}
}

func optionalInt32Pointer(value *int) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value)
	return &converted
}

func toProtoInstalledPlugin(rec *store.PluginRecord) (*integrationv1.InstalledPlugin, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil installed plugin record")
	}
	manifest, err := toProtoStruct(rec.Manifest)
	if err != nil {
		return nil, err
	}
	settings, err := toProtoStruct(rec.Settings)
	if err != nil {
		return nil, err
	}
	customParams, err := toProtoStruct(rec.CustomParams)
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
	return &integrationv1.InstalledPlugin{
		UserId:       rec.UserID,
		Identifier:   rec.Identifier,
		Type:         pluginTypeRecordToProto(rec.Type),
		Manifest:     manifest,
		Settings:     settings,
		CustomParams: customParams,
		Source:       rec.Source,
		WorkspaceId:  rec.WorkspaceID,
		Enabled:      core.PluginEnabled(rec.Settings),
		AccessedAt:   accessedAt,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
	}, nil
}

func toProtoSkill(rec *store.SkillRecord) (*integrationv1.Skill, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil skill record")
	}
	manifest, err := toProtoStruct(rec.Manifest)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoStruct(rec.EditorData)
	if err != nil {
		return nil, err
	}
	resources, err := toProtoStruct(rec.Resources)
	if err != nil {
		return nil, err
	}
	upstream, err := toProtoStruct(rec.Upstream)
	if err != nil {
		return nil, err
	}
	forkedFrom, err := toProtoStruct(rec.ForkedFrom)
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
	return &integrationv1.Skill{
		Id:              rec.ID,
		Name:            rec.Name,
		Description:     rec.Description,
		Identifier:      rec.Identifier,
		Source:          skillSourceRecordToProto(rec.Source),
		Manifest:        manifest,
		Content:         rec.Content,
		EditorData:      editorData,
		Resources:       resources,
		ZipFileHash:     rec.ZipFileHash,
		Upstream:        upstream,
		LatestVersion:   optionalInt32Pointer(rec.LatestVersion),
		DraftDocumentId: rec.DraftDocumentID,
		ForkedFrom:      forkedFrom,
		OwnerAgentId:    rec.OwnerAgentID,
		Visibility:      skillVisibilityRecordToProto(rec.Visibility),
		UserId:          rec.UserID,
		WorkspaceId:     rec.WorkspaceID,
		AccessedAt:      accessedAt,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

func toProtoSkillVersion(rec *store.SkillVersionRecord) (*integrationv1.SkillVersion, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil skill version record")
	}
	manifest, err := toProtoStruct(rec.Manifest)
	if err != nil {
		return nil, err
	}
	resources, err := toProtoStruct(rec.Resources)
	if err != nil {
		return nil, err
	}
	origin, err := toProtoStruct(rec.Origin)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &integrationv1.SkillVersion{
		Id:          rec.ID,
		SkillId:     rec.SkillID,
		UserId:      rec.UserID,
		WorkspaceId: rec.WorkspaceID,
		Version:     int32(rec.Version),
		Content:     rec.Content,
		Manifest:    manifest,
		Resources:   resources,
		ZipFileHash: rec.ZipFileHash,
		Note:        rec.Note,
		Origin:      origin,
		CreatedAt:   createdAt,
	}, nil
}

func toProtoSkillBinding(rec *store.SkillBindingRecord) (*integrationv1.SkillBinding, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil skill binding record")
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
	return &integrationv1.SkillBinding{
		Id:            rec.ID,
		AgentId:       rec.AgentID,
		SkillId:       rec.SkillID,
		UserId:        rec.UserID,
		WorkspaceId:   rec.WorkspaceID,
		VersionPolicy: skillBindingVersionPolicyRecordToProto(rec.VersionPolicy),
		PinnedVersion: optionalInt32Pointer(rec.PinnedVersion),
		AccessedAt:    accessedAt,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}
