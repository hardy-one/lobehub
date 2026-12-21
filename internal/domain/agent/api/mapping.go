package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func toProtoAgent(rec *store.AgentRecord) (*agentv1.Agent, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent record")
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	plugins, err := toProtoValue(rec.Plugins)
	if err != nil {
		return nil, err
	}
	chatConfig, err := toProtoValue(rec.ChatConfig)
	if err != nil {
		return nil, err
	}
	fewShots, err := toProtoValue(rec.FewShots)
	if err != nil {
		return nil, err
	}
	params, err := toProtoValue(rec.Params)
	if err != nil {
		return nil, err
	}
	tts, err := toProtoValue(rec.TTS)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
	if err != nil {
		return nil, err
	}
	agencyConfig, err := toProtoValue(rec.AgencyConfig)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoValue(rec.Metadata)
	if err != nil {
		return nil, err
	}
	profile, err := toProtoValue(rec.Profile)
	if err != nil {
		return nil, err
	}
	return &agentv1.Agent{
		Id:               rec.ID,
		Slug:             rec.Slug,
		Title:            rec.Title,
		Name:             rec.Name,
		Description:      rec.Description,
		Tags:             rec.Tags,
		Avatar:           rec.Avatar,
		BackgroundColor:  rec.BackgroundColor,
		Plugins:          plugins,
		UserId:           rec.UserID,
		ChatConfig:       chatConfig,
		FewShots:         fewShots,
		Model:            rec.Model,
		Params:           params,
		Provider:         rec.Provider,
		SystemRole:       rec.SystemRole,
		Tts:              tts,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
		AccessedAt:       accessedAt,
		ClientId:         rec.ClientID,
		OpeningMessage:   rec.OpeningMessage,
		OpeningQuestions: rec.OpeningQuestions,
		Virtual:          rec.Virtual,
		MarketIdentifier: rec.MarketIdentifier,
		EditorData:       editorData,
		Pinned:           rec.Pinned,
		SessionGroupId:   rec.SessionGroupID,
		AgencyConfig:     agencyConfig,
		WorkspaceId:      rec.WorkspaceID,
		Visibility:       agentVisibilityRecordToProto(rec.Visibility),
		Metadata:         metadata,
		Profile:          profile,
		SocietyId:        rec.SocietyID,
		DeletedAt:        deletedAt,
		IsDeleted:        rec.IsDeleted,
	}, nil
}

func toProtoPlatformAgentSummary(
	summary app.PlatformAgentSummary,
) *agentv1.PlatformAgentSummary {
	return &agentv1.PlatformAgentSummary{
		Id:              summary.ID,
		Title:           summary.Title,
		Description:     summary.Description,
		Avatar:          summary.Avatar,
		BackgroundColor: summary.BackgroundColor,
		Tags:            summary.Tags,
	}
}

func toProtoRankedAgent(rec store.AgentRankRecord) *agentv1.RankedAgent {
	return &agentv1.RankedAgent{
		Id:              rec.ID,
		Slug:            rec.Slug,
		Title:           rec.Title,
		Name:            rec.Name,
		Avatar:          rec.Avatar,
		BackgroundColor: rec.BackgroundColor,
		Count:           int32(rec.Count),
	}
}

func toProtoAgentGroupMembershipRef(
	ref store.AgentGroupMembershipRef,
) *agentv1.AgentGroupMembershipRef {
	return &agentv1.AgentGroupMembershipRef{
		AgentId:              ref.AgentID,
		GroupId:              ref.GroupID,
		GroupTitle:           ref.GroupTitle,
		GroupAvatar:          ref.GroupAvatar,
		GroupBackgroundColor: ref.GroupBackgroundColor,
		GroupVisible:         ref.GroupVisible,
	}
}

func toProtoDeviceBoundAgent(rec *store.AgentRecord) (*agentv1.DeviceBoundAgent, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent record")
	}
	agencyConfig, err := toProtoValue(rec.AgencyConfig)
	if err != nil {
		return nil, err
	}
	return &agentv1.DeviceBoundAgent{
		Id:              rec.ID,
		Slug:            rec.Slug,
		Title:           rec.Title,
		Name:            rec.Name,
		Avatar:          rec.Avatar,
		BackgroundColor: rec.BackgroundColor,
		UserId:          rec.UserID,
		WorkspaceId:     rec.WorkspaceID,
		Visibility:      agentVisibilityRecordToProto(rec.Visibility),
		AgencyConfig:    agencyConfig,
	}, nil
}

func agentCapabilitiesFromProto(
	value *agentv1.AgentAccountCapabilities,
) map[string]any {
	if value == nil {
		return nil
	}
	capabilities := map[string]any{
		"receive": value.Receive,
		"send":    value.Send,
	}
	if value.Login != nil {
		capabilities["login"] = *value.Login
	}
	if value.Sign != nil {
		capabilities["sign"] = *value.Sign
	}
	return capabilities
}

func agentCapabilitiesToProto(
	value map[string]any,
) *agentv1.AgentAccountCapabilities {
	capabilities := &agentv1.AgentAccountCapabilities{}
	if value == nil {
		return capabilities
	}
	if boolean, ok := value["receive"].(bool); ok {
		capabilities.Receive = boolean
	}
	if boolean, ok := value["send"].(bool); ok {
		capabilities.Send = boolean
	}
	if boolean, ok := value["login"].(bool); ok {
		capabilities.Login = &boolean
	}
	if boolean, ok := value["sign"].(bool); ok {
		capabilities.Sign = &boolean
	}
	return capabilities
}

func agentCredentialHintToProto(value map[string]any) *agentv1.AgentAccountCredentialHint {
	if value == nil {
		return nil
	}
	hint := &agentv1.AgentAccountCredentialHint{}
	if text, ok := value["masked"].(string); ok {
		hint.Masked = &text
	}
	if text, ok := value["username"].(string); ok {
		hint.Username = &text
	}
	if text, ok := value["expiresAt"].(string); ok {
		hint.ExpiresAt = &text
	}
	if text, ok := value["rotatedAt"].(string); ok {
		hint.RotatedAt = &text
	}
	return hint
}

func agentCredentialHintFromProto(
	value *agentv1.AgentAccountCredentialHint,
) map[string]string {
	if value == nil {
		return nil
	}
	hint := make(map[string]string)
	if value.Masked != nil {
		hint["masked"] = *value.Masked
	}
	if value.Username != nil {
		hint["username"] = *value.Username
	}
	if value.ExpiresAt != nil {
		hint["expiresAt"] = *value.ExpiresAt
	}
	// rotatedAt is stamped by the service; caller-sent values are ignored.
	return hint
}

func credentialsFromProto(value *structpb.Struct) (map[string]string, error) {
	if value == nil {
		return nil, nil
	}
	credentials := make(map[string]string, len(value.Fields))
	for key, field := range value.Fields {
		if field == nil {
			return nil, invalidArgument("credentials values must be strings")
		}
		text, ok := field.Kind.(*structpb.Value_StringValue)
		if !ok {
			return nil, invalidArgument("credentials values must be strings")
		}
		credentials[key] = text.StringValue
	}
	return credentials, nil
}

func toProtoAgentAccount(rec *store.AgentAccountRecord) (*agentv1.AgentAccount, error) {
	if rec == nil {
		return nil, fmt.Errorf("nil agent account record")
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	settings, err := toProtoStruct(rec.Settings)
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
	return &agentv1.AgentAccount{
		Id:             rec.ID,
		AgentId:        rec.AgentID,
		UserId:         rec.UserID,
		WorkspaceId:    rec.WorkspaceID,
		Kind:           agentAccountKindRecordToProto(rec.Kind),
		Identifier:     rec.Identifier,
		DisplayName:    rec.DisplayName,
		Provider:       rec.Provider,
		Status:         agentAccountStatusRecordToProto(rec.Status),
		Capabilities:   agentCapabilitiesToProto(rec.Capabilities),
		HasCredential:  rec.HasCredential,
		CredentialHint: agentCredentialHintToProto(rec.CredentialHint),
		Metadata:       metadata,
		Settings:       settings,
		RevokedAt:      revokedAt,
		AccessedAt:     accessedAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}, nil
}

// Ensure the mapping table stays tied to the core enum values used by tests.
var _ = []string{
	core.AgentVisibilityPrivate,
	core.AgentVisibilityPublic,
	core.AgentAccountKindMail,
	core.AgentAccountKindWallet,
	core.AgentAccountKindService,
}
