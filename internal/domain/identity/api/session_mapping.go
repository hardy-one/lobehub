package api

import (
	"fmt"
	"math"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func toProtoTimestamp(value time.Time) (*timestamppb.Timestamp, error) {
	ts := timestamppb.New(value)
	if err := ts.CheckValid(); err != nil {
		return nil, fmt.Errorf("invalid timestamp: %w", err)
	}
	return ts, nil
}

func toProtoOptionalTimestamp(value *time.Time) (*timestamppb.Timestamp, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoTimestamp(*value)
}

func toProtoStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewStruct(value)
	if err != nil {
		return nil, fmt.Errorf("encode struct: %w", err)
	}
	return converted, nil
}

func toProtoValue(value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewValue(value)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	return converted, nil
}

func fromProtoStruct(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func fromProtoValue(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

func copyStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func sessionTypeRecordToProto(value *string) (*identityv1.SessionType, error) {
	if value == nil {
		return nil, nil
	}
	var mapped identityv1.SessionType
	switch *value {
	case "agent":
		mapped = identityv1.SessionType_SESSION_TYPE_AGENT
	case "group":
		mapped = identityv1.SessionType_SESSION_TYPE_GROUP
	default:
		return nil, fmt.Errorf("unsupported session type %q", *value)
	}
	return &mapped, nil
}

func sessionTypeFromProto(value identityv1.SessionType) (string, error) {
	switch value {
	case identityv1.SessionType_SESSION_TYPE_AGENT:
		return "agent", nil
	case identityv1.SessionType_SESSION_TYPE_GROUP:
		return "group", nil
	case identityv1.SessionType_SESSION_TYPE_UNSPECIFIED:
		return "", invalidArgument("type is required")
	default:
		return "", invalidArgument("type must be agent or group")
	}
}

func sessionTypePatchFromProto(value *identityv1.NullableSessionType) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mapped, err := sessionTypeFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	pointer := mapped
	return store.SetOptional(&pointer), nil
}

func sessionGroupVisibilityRecordToProto(value string) (identityv1.SessionGroupVisibility, error) {
	switch value {
	case "private":
		return identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE, nil
	case "public":
		return identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PUBLIC, nil
	case "owner":
		return identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_OWNER, nil
	default:
		return identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_UNSPECIFIED,
			fmt.Errorf("unsupported session group visibility %q", value)
	}
}

func sessionGroupVisibilityCreateFromProto(value *identityv1.SessionGroupVisibility) (*string, error) {
	if value == nil {
		return nil, nil
	}
	var visibility string
	switch *value {
	case identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE:
		visibility = "private"
	case identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PUBLIC:
		visibility = "public"
	case identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_UNSPECIFIED:
		return nil, invalidArgument("visibility is required")
	default:
		return nil, invalidArgument("visibility must be private or public")
	}
	return &visibility, nil
}

func nullableStringPatch(value *identityv1.NullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func nullableBoolPatch(value *identityv1.NullableBool) store.Optional[*bool] {
	if value == nil {
		return store.Optional[*bool]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*bool]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func toProtoSession(rec store.SessionRecord) (*identityv1.Session, error) {
	sessionType, err := sessionTypeRecordToProto(rec.Type)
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
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.Session{
		Id:              rec.ID,
		Slug:            rec.Slug,
		Title:           copyStringPointer(rec.Title),
		Description:     copyStringPointer(rec.Description),
		Avatar:          copyStringPointer(rec.Avatar),
		BackgroundColor: copyStringPointer(rec.BackgroundColor),
		Type:            sessionType,
		UserId:          rec.UserID,
		GroupId:         copyStringPointer(rec.GroupID),
		Pinned:          copyBoolPointer(rec.Pinned),
		ClientId:        copyStringPointer(rec.ClientID),
		WorkspaceId:     copyStringPointer(rec.WorkspaceID),
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
		AccessedAt:      accessedAt,
	}, nil
}

func toProtoSessionAgent(rec store.SessionAgentRecord) (*identityv1.SessionAgent, error) {
	plugins, err := toProtoValue(rec.Plugins)
	if err != nil {
		return nil, err
	}
	chatConfig, err := toProtoStruct(rec.ChatConfig)
	if err != nil {
		return nil, err
	}
	fewShots, err := toProtoValue(rec.FewShots)
	if err != nil {
		return nil, err
	}
	params, err := toProtoStruct(rec.Params)
	if err != nil {
		return nil, err
	}
	tts, err := toProtoStruct(rec.TTS)
	if err != nil {
		return nil, err
	}
	editorData, err := toProtoValue(rec.EditorData)
	if err != nil {
		return nil, err
	}
	agencyConfig, err := toProtoStruct(rec.AgencyConfig)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	profile, err := toProtoStruct(rec.Profile)
	if err != nil {
		return nil, err
	}
	visibility, err := mapVisibility(rec.Visibility)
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
	accessedAt, err := toProtoTimestamp(rec.AccessedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.SessionAgent{
		Id:               rec.ID,
		Slug:             copyStringPointer(rec.Slug),
		Title:            copyStringPointer(rec.Title),
		Description:      copyStringPointer(rec.Description),
		Tags:             copyStringSlice(rec.Tags),
		Avatar:           copyStringPointer(rec.Avatar),
		BackgroundColor:  copyStringPointer(rec.BackgroundColor),
		Plugins:          plugins,
		UserId:           rec.UserID,
		ChatConfig:       chatConfig,
		FewShots:         fewShots,
		Model:            copyStringPointer(rec.Model),
		Params:           params,
		Provider:         copyStringPointer(rec.Provider),
		SystemRole:       copyStringPointer(rec.SystemRole),
		Tts:              tts,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
		AccessedAt:       accessedAt,
		ClientId:         copyStringPointer(rec.ClientID),
		OpeningMessage:   copyStringPointer(rec.OpeningMessage),
		OpeningQuestions: copyStringSlice(rec.OpeningQuestions),
		Virtual:          copyBoolPointer(rec.Virtual),
		MarketIdentifier: copyStringPointer(rec.MarketIdentifier),
		EditorData:       editorData,
		Pinned:           copyBoolPointer(rec.Pinned),
		SessionGroupId:   copyStringPointer(rec.SessionGroupID),
		AgencyConfig:     agencyConfig,
		WorkspaceId:      copyStringPointer(rec.WorkspaceID),
		Visibility:       visibility,
		Name:             copyStringPointer(rec.Name),
		Metadata:         metadata,
		Profile:          profile,
		SocietyId:        copyStringPointer(rec.SocietyID),
		DeletedAt:        deletedAt,
		IsDeleted:        copyBoolPointer(rec.IsDeleted),
	}, nil
}

func toProtoSessionGroup(rec store.SessionGroupRecord) (*identityv1.SessionGroup, error) {
	visibility, err := sessionGroupVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	var sortValue *int32
	if rec.Sort != nil {
		if *rec.Sort < math.MinInt32 || *rec.Sort > math.MaxInt32 {
			return nil, fmt.Errorf("session group sort out of range: %d", *rec.Sort)
		}
		converted := int32(*rec.Sort)
		sortValue = &converted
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
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.SessionGroup{
		Id:          rec.ID,
		Name:        rec.Name,
		Sort:        sortValue,
		UserId:      rec.UserID,
		ClientId:    copyStringPointer(rec.ClientID),
		WorkspaceId: copyStringPointer(rec.WorkspaceID),
		Visibility:  visibility,
		DeletedAt:   deletedAt,
		IsDeleted:   copyBoolPointer(rec.IsDeleted),
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func toProtoSessionWithRelations(item store.SessionWithRelations) (*identityv1.SessionWithRelations, error) {
	session, err := toProtoSession(item.Session)
	if err != nil {
		return nil, err
	}
	agents := make([]*identityv1.SessionAgent, 0, len(item.Agents))
	for _, agent := range item.Agents {
		mapped, mapErr := toProtoSessionAgent(agent)
		if mapErr != nil {
			return nil, mapErr
		}
		agents = append(agents, mapped)
	}
	var group *identityv1.SessionGroup
	if item.Group != nil {
		group, err = toProtoSessionGroup(*item.Group)
		if err != nil {
			return nil, err
		}
	}
	return &identityv1.SessionWithRelations{
		Session: session,
		Agents:  agents,
		Group:   group,
	}, nil
}

func toProtoSessionDetail(detail store.SessionDetail) (*identityv1.SessionDetail, error) {
	session, err := toProtoSession(detail.Session)
	if err != nil {
		return nil, err
	}
	var agent *identityv1.SessionAgent
	if detail.Agent != nil {
		agent, err = toProtoSessionAgent(*detail.Agent)
		if err != nil {
			return nil, err
		}
	}
	var group *identityv1.SessionGroup
	if detail.Group != nil {
		group, err = toProtoSessionGroup(*detail.Group)
		if err != nil {
			return nil, err
		}
	}
	return &identityv1.SessionDetail{
		Session: session,
		Agent:   agent,
		Group:   group,
	}, nil
}

func copyBoolPointer(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func agentConfigFromProto(msg *identityv1.AgentCreateConfig) (*store.AgentCreateConfig, error) {
	if msg == nil {
		return nil, nil
	}
	return &store.AgentCreateConfig{
		Title:            copyStringPointer(msg.Title),
		Description:      copyStringPointer(msg.Description),
		Tags:             copyStringSlice(msg.Tags),
		Avatar:           copyStringPointer(msg.Avatar),
		BackgroundColor:  copyStringPointer(msg.BackgroundColor),
		Model:            copyStringPointer(msg.Model),
		Params:           fromProtoStruct(msg.Params),
		SystemRole:       copyStringPointer(msg.SystemRole),
		Provider:         copyStringPointer(msg.Provider),
		Plugins:          fromProtoValue(msg.Plugins),
		OpeningMessage:   copyStringPointer(msg.OpeningMessage),
		OpeningQuestions: copyStringSlice(msg.OpeningQuestions),
		TTS:              fromProtoStruct(msg.Tts),
		ChatConfig:       fromProtoStruct(msg.ChatConfig),
		FewShots:         fromProtoValue(msg.FewShots),
		EditorData:       fromProtoValue(msg.EditorData),
		MarketIdentifier: copyStringPointer(msg.MarketIdentifier),
	}, nil
}

func createSessionParamsFromProto(msg *identityv1.CreateSessionRequest) (store.CreateSessionParams, error) {
	sessionType, err := sessionTypeFromProto(msg.GetType())
	if err != nil {
		return store.CreateSessionParams{}, err
	}
	config, err := agentConfigFromProto(msg.Config)
	if err != nil {
		return store.CreateSessionParams{}, err
	}
	params := store.CreateSessionParams{
		ID:     msg.GetId(),
		Type:   sessionType,
		Slug:   msg.GetSlug(),
		Config: config,
	}
	if msg.Session != nil {
		fields := msg.Session
		params.Session = store.SessionCreateFields{
			Title:           copyStringPointer(fields.Title),
			Description:     copyStringPointer(fields.Description),
			Avatar:          copyStringPointer(fields.Avatar),
			BackgroundColor: copyStringPointer(fields.BackgroundColor),
			GroupID:         copyStringPointer(fields.GroupId),
			ClientID:        copyStringPointer(fields.ClientId),
			Pinned:          copyBoolPointer(fields.Pinned),
		}
	}
	return params, nil
}

func updateSessionPatchFromProto(value *identityv1.UpdateSessionValue) (store.SessionUpdate, error) {
	patch := store.SessionUpdate{}
	if value.Slug != nil {
		patch.Slug = store.SetOptional(value.GetSlug())
	}
	patch.Title = nullableStringPatch(value.Title)
	patch.Description = nullableStringPatch(value.Description)
	patch.Avatar = nullableStringPatch(value.Avatar)
	patch.BackgroundColor = nullableStringPatch(value.BackgroundColor)
	sessionType, err := sessionTypePatchFromProto(value.Type)
	if err != nil {
		return store.SessionUpdate{}, err
	}
	patch.Type = sessionType
	patch.GroupID = nullableStringPatch(value.GroupId)
	patch.ClientID = nullableStringPatch(value.ClientId)
	patch.Pinned = nullableBoolPatch(value.Pinned)
	if value.UpdatedAt != nil {
		if err := value.UpdatedAt.CheckValid(); err != nil {
			return store.SessionUpdate{}, invalidArgument("updatedAt must be a valid timestamp")
		}
		patch.UpdatedAt = store.SetOptional(value.UpdatedAt.AsTime())
	}
	if value.AccessedAt != nil {
		if err := value.AccessedAt.CheckValid(); err != nil {
			return store.SessionUpdate{}, invalidArgument("accessedAt must be a valid timestamp")
		}
		patch.AccessedAt = store.SetOptional(value.AccessedAt.AsTime())
	}
	return patch, nil
}

func updateSessionGroupPatchFromProto(value *identityv1.UpdateSessionGroupValue) (store.SessionGroupUpdate, error) {
	patch := store.SessionGroupUpdate{}
	if value.Name != nil {
		if value.GetName() == "" {
			return store.SessionGroupUpdate{}, invalidArgument("name must not be empty")
		}
		patch.Name = store.SetOptional(value.GetName())
	}
	if value.Sort != nil {
		if value.Sort.Value == nil {
			patch.Sort = store.ClearOptional[*int]()
		} else {
			converted := int(value.Sort.GetValue())
			patch.Sort = store.SetOptional(&converted)
		}
	}
	return patch, nil
}
