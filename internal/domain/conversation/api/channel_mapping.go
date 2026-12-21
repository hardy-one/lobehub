package api

import (
	"fmt"
	"strings"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func channelStatusFromProto(value conversationv1.ChannelStatus) (string, error) {
	switch value {
	case conversationv1.ChannelStatus_CHANNEL_STATUS_ACTIVE:
		return "active", nil
	case conversationv1.ChannelStatus_CHANNEL_STATUS_ARCHIVED:
		return "archived", nil
	default:
		return "", invalidArgument("status must be a known channel status")
	}
}

func channelStatusRecordToProto(value string) (conversationv1.ChannelStatus, error) {
	switch value {
	case "active":
		return conversationv1.ChannelStatus_CHANNEL_STATUS_ACTIVE, nil
	case "archived":
		return conversationv1.ChannelStatus_CHANNEL_STATUS_ARCHIVED, nil
	default:
		return conversationv1.ChannelStatus_CHANNEL_STATUS_UNSPECIFIED, fmt.Errorf("unsupported channel status %q", value)
	}
}

func channelVisibilityFromProto(value conversationv1.ChannelVisibility) (string, error) {
	switch value {
	case conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PRIVATE:
		return "private", nil
	case conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func channelVisibilityRecordToProto(value string) (conversationv1.ChannelVisibility, error) {
	switch value {
	case "private":
		return conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PRIVATE, nil
	case "public":
		return conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_PUBLIC, nil
	default:
		return conversationv1.ChannelVisibility_CHANNEL_VISIBILITY_UNSPECIFIED, fmt.Errorf("unsupported channel visibility %q", value)
	}
}

func channelMemberActorTypeFromProto(value conversationv1.ChannelMemberActorType) (string, error) {
	switch value {
	case conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER:
		return "user", nil
	case conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_AGENT:
		return "agent", nil
	default:
		return "", invalidArgument("actor type must be user or agent")
	}
}

func channelMemberActorTypeRecordToProto(value string) (conversationv1.ChannelMemberActorType, error) {
	switch value {
	case "user":
		return conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER, nil
	case "agent":
		return conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_AGENT, nil
	default:
		return conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_UNSPECIFIED, fmt.Errorf("unsupported channel member actor type %q", value)
	}
}

func channelMemberRoleFromProto(value conversationv1.ChannelMemberRole) (string, error) {
	switch value {
	case conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER:
		return "owner", nil
	case conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_ADMIN:
		return "admin", nil
	case conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER:
		return "member", nil
	default:
		return "", invalidArgument("role must be a known channel member role")
	}
}

func channelMemberRoleRecordToProto(value string) (conversationv1.ChannelMemberRole, error) {
	switch value {
	case "owner":
		return conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_OWNER, nil
	case "admin":
		return conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_ADMIN, nil
	case "member":
		return conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_MEMBER, nil
	default:
		return conversationv1.ChannelMemberRole_CHANNEL_MEMBER_ROLE_UNSPECIFIED, fmt.Errorf("unsupported channel member role %q", value)
	}
}

func channelMemberStatusFromProto(value conversationv1.ChannelMemberStatus) (string, error) {
	switch value {
	case conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_ACTIVE:
		return "active", nil
	case conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_LEFT:
		return "left", nil
	case conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_REMOVED:
		return "removed", nil
	default:
		return "", invalidArgument("status must be a known channel member status")
	}
}

func channelMemberStatusRecordToProto(value string) (conversationv1.ChannelMemberStatus, error) {
	switch value {
	case "active":
		return conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_ACTIVE, nil
	case "left":
		return conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_LEFT, nil
	case "removed":
		return conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_REMOVED, nil
	default:
		return conversationv1.ChannelMemberStatus_CHANNEL_MEMBER_STATUS_UNSPECIFIED, fmt.Errorf("unsupported channel member status %q", value)
	}
}

func channelMessageKindFromProto(value conversationv1.ChannelMessageKind) (string, error) {
	switch value {
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_TEXT:
		return "text", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_CONTACT:
		return "contact", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ASK:
		return "ask", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ERROR:
		return "error", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DEVICE_GRANT:
		return "deviceGrant", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_AGENT_ACCESS:
		return "agentAccess", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_VOICE:
		return "voice", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DIGEST:
		return "digest", nil
	case conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DECISION:
		return "decision", nil
	default:
		return "", invalidArgument("kind must be a known channel message kind")
	}
}

func channelMessageKindRecordToProto(value string) (conversationv1.ChannelMessageKind, error) {
	switch value {
	case "text":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_TEXT, nil
	case "contact":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_CONTACT, nil
	case "ask":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ASK, nil
	case "error":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_ERROR, nil
	case "deviceGrant":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DEVICE_GRANT, nil
	case "agentAccess":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_AGENT_ACCESS, nil
	case "voice":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_VOICE, nil
	case "digest":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DIGEST, nil
	case "decision":
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_DECISION, nil
	default:
		return conversationv1.ChannelMessageKind_CHANNEL_MESSAGE_KIND_UNSPECIFIED, fmt.Errorf("unsupported channel message kind %q", value)
	}
}

func channelMessageRoutingStatusFromProto(value conversationv1.ChannelMessageRoutingStatus) (string, error) {
	switch value {
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_ASSIGNED:
		return "assigned", nil
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_DIRECTED:
		return "directed", nil
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_PENDING:
		return "pending", nil
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_REPLY:
		return "reply", nil
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_SKIPPED:
		return "skipped", nil
	case conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_UNASSIGNED:
		return "unassigned", nil
	default:
		return "", invalidArgument("routing status must be a known value")
	}
}

func channelMessageRoutingStatusRecordToProto(value string) (conversationv1.ChannelMessageRoutingStatus, error) {
	switch value {
	case "assigned":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_ASSIGNED, nil
	case "directed":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_DIRECTED, nil
	case "pending":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_PENDING, nil
	case "reply":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_REPLY, nil
	case "skipped":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_SKIPPED, nil
	case "unassigned":
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_UNASSIGNED, nil
	default:
		return conversationv1.ChannelMessageRoutingStatus_CHANNEL_MESSAGE_ROUTING_STATUS_UNSPECIFIED, fmt.Errorf("unsupported routing status %q", value)
	}
}

func channelMessageRoutingSourceFromProto(value conversationv1.ChannelMessageRoutingSource) (string, error) {
	switch value {
	case conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_DECISION:
		return "decision", nil
	case conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_EXPLICIT:
		return "explicit", nil
	case conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_FALLBACK:
		return "fallback", nil
	default:
		return "", invalidArgument("routing source must be a known value")
	}
}

func channelMessageRoutingSourceRecordToProto(value string) (conversationv1.ChannelMessageRoutingSource, error) {
	switch value {
	case "decision":
		return conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_DECISION, nil
	case "explicit":
		return conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_EXPLICIT, nil
	case "fallback":
		return conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_FALLBACK, nil
	default:
		return conversationv1.ChannelMessageRoutingSource_CHANNEL_MESSAGE_ROUTING_SOURCE_UNSPECIFIED, fmt.Errorf("unsupported routing source %q", value)
	}
}

func channelThreadStatusFromProto(value conversationv1.ChannelThreadStatus) (string, error) {
	switch value {
	case conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ACTIVE:
		return "active", nil
	case conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ARCHIVED:
		return "archived", nil
	default:
		return "", invalidArgument("status must be a known channel thread status")
	}
}

func channelThreadStatusRecordToProto(value string) (conversationv1.ChannelThreadStatus, error) {
	switch value {
	case "active":
		return conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ACTIVE, nil
	case "archived":
		return conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_ARCHIVED, nil
	default:
		return conversationv1.ChannelThreadStatus_CHANNEL_THREAD_STATUS_UNSPECIFIED, fmt.Errorf("unsupported channel thread status %q", value)
	}
}

func nullableChannelVisibilityPatch(value *conversationv1.NullableChannelVisibility) (store.Optional[string], error) {
	if value == nil {
		return store.Optional[string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[string]{}, invalidArgument("visibility cannot be cleared")
	}
	mapped, err := channelVisibilityFromProto(*value.Value)
	if err != nil {
		return store.Optional[string]{}, err
	}
	return store.SetOptional(mapped), nil
}

func nullableChannelStatusPatch(value *conversationv1.NullableChannelStatus) (store.Optional[string], error) {
	if value == nil {
		return store.Optional[string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[string]{}, invalidArgument("status cannot be cleared")
	}
	mapped, err := channelStatusFromProto(*value.Value)
	if err != nil {
		return store.Optional[string]{}, err
	}
	return store.SetOptional(mapped), nil
}

func nullableChannelMemberRolePatch(value *conversationv1.NullableChannelMemberRole) (store.Optional[*string], error) {
	if value == nil {
		return store.Optional[*string]{}, nil
	}
	if value.Value == nil {
		return store.ClearOptional[*string](), nil
	}
	mapped, err := channelMemberRoleFromProto(*value.Value)
	if err != nil {
		return store.Optional[*string]{}, err
	}
	return store.SetOptional(&mapped), nil
}

func nullableChannelMemberStatusPatch(value *conversationv1.NullableChannelMemberStatus) (store.Optional[string], error) {
	if value == nil {
		return store.Optional[string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[string]{}, invalidArgument("status cannot be cleared")
	}
	mapped, err := channelMemberStatusFromProto(*value.Value)
	if err != nil {
		return store.Optional[string]{}, err
	}
	return store.SetOptional(mapped), nil
}

func nullableChannelMessageKindPatch(value *conversationv1.NullableChannelMessageKind) (store.Optional[string], error) {
	if value == nil {
		return store.Optional[string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[string]{}, invalidArgument("kind cannot be cleared")
	}
	mapped, err := channelMessageKindFromProto(*value.Value)
	if err != nil {
		return store.Optional[string]{}, err
	}
	return store.SetOptional(mapped), nil
}

func nullableChannelThreadStatusPatch(value *conversationv1.NullableChannelThreadStatus) (store.Optional[string], error) {
	if value == nil {
		return store.Optional[string]{}, nil
	}
	if value.Value == nil {
		return store.Optional[string]{}, invalidArgument("status cannot be cleared")
	}
	mapped, err := channelThreadStatusFromProto(*value.Value)
	if err != nil {
		return store.Optional[string]{}, err
	}
	return store.SetOptional(mapped), nil
}

func nullableInt32Patch(value *conversationv1.NullableInt32) store.Optional[*int] {
	if value == nil {
		return store.Optional[*int]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*int]()
	}
	mapped := int(*value.Value)
	return store.SetOptional(&mapped)
}

func nullableBoolValuePatch(value *conversationv1.NullableBool) (store.Optional[bool], error) {
	if value == nil {
		return store.Optional[bool]{}, nil
	}
	if value.Value == nil {
		return store.Optional[bool]{}, invalidArgument("boolean field cannot be cleared")
	}
	return store.SetOptional(*value.Value), nil
}

func channelStringListPatch(value *conversationv1.ChannelStringList) store.Optional[[]string] {
	if value == nil {
		return store.Optional[[]string]{}
	}
	values := copyStrings(value.Values)
	if values == nil {
		values = []string{}
	}
	return store.SetOptional(values)
}

func channelRecordToProto(rec *store.ChannelRecord) (*conversationv1.Channel, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := channelStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	visibility, err := channelVisibilityRecordToProto(rec.Visibility)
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
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(rec.Config)
	if err != nil {
		return nil, err
	}
	return &conversationv1.Channel{
		Id:                rec.ID,
		UserId:            copyString(rec.UserID),
		WorkspaceId:       copyString(rec.WorkspaceID),
		ProjectId:         copyString(rec.ProjectID),
		AgentId:           copyString(rec.AgentID),
		Title:             rec.Title,
		Sequence:          int32(rec.Sequence),
		Visibility:        visibility,
		Metadata:          metadata,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
		DeletedAt:         deletedAt,
		IsDeleted:         copyBool(rec.IsDeleted),
		Status:            status,
		Config:            config,
		PeerUserId:        copyString(rec.PeerUserID),
		AgentPairKey:      copyString(rec.AgentPairKey),
		AgentPairOriginId: copyString(rec.AgentPairOriginID),
		Avatar:            copyString(rec.Avatar),
		Version:           rec.Version,
	}, nil
}

func channelRecordsToProto(records []*store.ChannelRecord) ([]*conversationv1.Channel, error) {
	items := make([]*conversationv1.Channel, len(records))
	for i, rec := range records {
		item, err := channelRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelMemberRecordToProto(rec *store.ChannelMemberRecord) (*conversationv1.ChannelMember, error) {
	if rec == nil {
		return nil, nil
	}
	actorType, err := channelMemberActorTypeRecordToProto(rec.ActorType)
	if err != nil {
		return nil, err
	}
	status, err := channelMemberStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	var role *conversationv1.ChannelMemberRole
	if rec.Role != nil {
		mapped, err := channelMemberRoleRecordToProto(*rec.Role)
		if err != nil {
			return nil, err
		}
		role = &mapped
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := toProtoTimestamp(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}
	pinnedAt, err := toProtoOptionalTimestamp(rec.PinnedAt)
	if err != nil {
		return nil, err
	}
	config, err := toProtoStruct(rec.Config)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	var lastReadSequence *int32
	if rec.LastReadSequence != nil {
		v := int32(*rec.LastReadSequence)
		lastReadSequence = &v
	}
	var sectionSort *int32
	if rec.SectionSort != nil {
		v := int32(*rec.SectionSort)
		sectionSort = &v
	}
	return &conversationv1.ChannelMember{
		Id:               rec.ID,
		ChannelId:        rec.ChannelID,
		ActorType:        actorType,
		UserId:           copyString(rec.UserID),
		Role:             role,
		LastReadSequence: lastReadSequence,
		AgentId:          copyString(rec.AgentID),
		Name:             copyString(rec.Name),
		Description:      rec.Description,
		Config:           config,
		Metadata:         metadata,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
		Status:           status,
		PinnedAt:         pinnedAt,
		SectionId:        copyString(rec.SectionID),
		Pinned:           rec.Pinned,
		Hidden:           rec.Hidden,
		SectionSort:      sectionSort,
		Version:          rec.Version,
		Remark:           copyString(rec.Remark),
		Nickname:         copyString(rec.Nickname),
	}, nil
}

func channelMemberRecordsToProto(records []*store.ChannelMemberRecord) ([]*conversationv1.ChannelMember, error) {
	items := make([]*conversationv1.ChannelMember, len(records))
	for i, rec := range records {
		item, err := channelMemberRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelMessageRecordToProto(rec *store.ChannelMessageRecord) (*conversationv1.ChannelMessage, error) {
	if rec == nil {
		return nil, nil
	}
	kind, err := channelMessageKindRecordToProto(rec.Kind)
	if err != nil {
		return nil, err
	}
	routingStatus, err := channelMessageRoutingStatusRecordToProto(rec.RoutingStatus)
	if err != nil {
		return nil, err
	}
	var routingSource *conversationv1.ChannelMessageRoutingSource
	if rec.RoutingSource != nil {
		mapped, err := channelMessageRoutingSourceRecordToProto(*rec.RoutingSource)
		if err != nil {
			return nil, err
		}
		routingSource = &mapped
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMessage{
		Id:                 rec.ID,
		ChannelId:          rec.ChannelID,
		ThreadId:           copyString(rec.ThreadID),
		Sequence:           int32(rec.Sequence),
		Kind:               kind,
		Content:            rec.Content,
		UserId:             copyString(rec.UserID),
		AgentId:            copyString(rec.AgentID),
		Mentions:           copyStrings(rec.Mentions),
		RequestKey:         rec.RequestKey,
		ReplyToId:          copyString(rec.ReplyToID),
		RoutingStatus:      routingStatus,
		RoutingSource:      routingSource,
		RoutingReason:      copyString(rec.RoutingReason),
		RoutingAttempt:     int32(rec.RoutingAttempt),
		RecipientMemberIds: copyStrings(rec.RecipientMemberIDs),
		Metadata:           metadata,
		CreatedAt:          createdAt,
		Version:            rec.Version,
	}, nil
}

func channelMessageRecordsToProto(records []*store.ChannelMessageRecord) ([]*conversationv1.ChannelMessage, error) {
	items := make([]*conversationv1.ChannelMessage, len(records))
	for i, rec := range records {
		item, err := channelMessageRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelThreadRecordToProto(rec *store.ChannelThreadRecord) (*conversationv1.ChannelThread, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := channelThreadStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	deletedAt, err := toProtoOptionalTimestamp(rec.DeletedAt)
	if err != nil {
		return nil, err
	}
	metadata, err := toProtoStruct(rec.Metadata)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelThread{
		Id:                rec.ID,
		ChannelId:         rec.ChannelID,
		RootMessageId:     rec.RootMessageID,
		RootSequence:      int32(rec.RootSequence),
		FollowerMemberIds: copyStrings(rec.FollowerMemberIDs),
		Metadata:          metadata,
		CreatedAt:         createdAt,
		DeletedAt:         deletedAt,
		IsDeleted:         copyBool(rec.IsDeleted),
		Status:            status,
		Version:           rec.Version,
		CreatedByUserId:   copyString(rec.CreatedByUserID),
	}, nil
}

func channelThreadRecordsToProto(records []*store.ChannelThreadRecord) ([]*conversationv1.ChannelThread, error) {
	items := make([]*conversationv1.ChannelThread, len(records))
	for i, rec := range records {
		item, err := channelThreadRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelReactionRecordToProto(rec *store.ChannelReactionRecord) (*conversationv1.ChannelMessageReaction, error) {
	if rec == nil {
		return nil, nil
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMessageReaction{
		Id:        rec.ID,
		ChannelId: rec.ChannelID,
		MessageId: rec.MessageID,
		MemberId:  rec.MemberID,
		Emoji:     rec.Emoji,
		CreatedAt: createdAt,
	}, nil
}

func channelReactionRecordsToProto(records []*store.ChannelReactionRecord) ([]*conversationv1.ChannelMessageReaction, error) {
	items := make([]*conversationv1.ChannelMessageReaction, len(records))
	for i, rec := range records {
		item, err := channelReactionRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelPinRecordToProto(rec *store.ChannelPinRecord) (*conversationv1.ChannelMessagePin, error) {
	if rec == nil {
		return nil, nil
	}
	pinnedAt, err := toProtoTimestamp(rec.PinnedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMessagePin{
		Id:               rec.ID,
		ChannelId:        rec.ChannelID,
		MessageId:        rec.MessageID,
		PinnedByMemberId: copyString(rec.PinnedByMemberID),
		PinnedAt:         pinnedAt,
	}, nil
}

func channelPinRecordsToProto(records []*store.ChannelPinRecord) ([]*conversationv1.ChannelMessagePin, error) {
	items := make([]*conversationv1.ChannelMessagePin, len(records))
	for i, rec := range records {
		item, err := channelPinRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelFavoriteRecordToProto(rec *store.ChannelFavoriteRecord) (*conversationv1.ChannelMessageFavorite, error) {
	if rec == nil {
		return nil, nil
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	snapshot, err := toProtoStruct(rec.Snapshot)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ChannelMessageFavorite{
		Id:        rec.ID,
		UserId:    rec.UserID,
		MessageId: copyString(rec.MessageID),
		ChannelId: copyString(rec.ChannelID),
		Snapshot:  snapshot,
		CreatedAt: createdAt,
	}, nil
}

func channelFavoriteRecordsToProto(records []*store.ChannelFavoriteRecord) ([]*conversationv1.ChannelMessageFavorite, error) {
	items := make([]*conversationv1.ChannelMessageFavorite, len(records))
	for i, rec := range records {
		item, err := channelFavoriteRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func channelCreateInputFromProto(msg *conversationv1.ChannelCreateInput) (store.CreateChannelInput, error) {
	if msg == nil {
		return store.CreateChannelInput{}, invalidArgument("input is required")
	}
	if strings.TrimSpace(msg.GetTitle()) == "" {
		return store.CreateChannelInput{}, invalidArgument("title is required")
	}
	input := store.CreateChannelInput{
		ID:                msg.GetId(),
		ProjectID:         copyString(msg.ProjectId),
		AgentID:           copyString(msg.AgentId),
		Title:             msg.GetTitle(),
		PeerUserID:        copyString(msg.PeerUserId),
		AgentPairKey:      copyString(msg.AgentPairKey),
		AgentPairOriginID: copyString(msg.AgentPairOriginId),
		Avatar:            copyString(msg.Avatar),
	}
	if msg.Visibility != nil {
		visibility, err := channelVisibilityFromProto(*msg.Visibility)
		if err != nil {
			return store.CreateChannelInput{}, err
		}
		input.Visibility = &visibility
	}
	if msg.Status != nil {
		status, err := channelStatusFromProto(*msg.Status)
		if err != nil {
			return store.CreateChannelInput{}, err
		}
		input.Status = &status
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	if msg.Config != nil {
		input.Config = msg.Config.AsMap()
	}
	return input, nil
}

func channelUpdateFromProto(value *conversationv1.ChannelUpdateValue) (store.ChannelUpdate, error) {
	if value == nil {
		return store.ChannelUpdate{}, invalidArgument("value is required")
	}
	patch := store.ChannelUpdate{
		ProjectID:         nullableStringPatch(value.ProjectId),
		AgentID:           nullableStringPatch(value.AgentId),
		PeerUserID:        nullableStringPatch(value.PeerUserId),
		AgentPairKey:      nullableStringPatch(value.AgentPairKey),
		AgentPairOriginID: nullableStringPatch(value.AgentPairOriginId),
		Avatar:            nullableStringPatch(value.Avatar),
		Metadata:          nullableStructPatch(value.Metadata),
		Config:            nullableStructPatch(value.Config),
	}
	if value.Title != nil {
		patch.Title = store.SetOptional(*value.Title)
	}
	visibility, err := nullableChannelVisibilityPatch(value.Visibility)
	if err != nil {
		return store.ChannelUpdate{}, err
	}
	patch.Visibility = visibility
	status, err := nullableChannelStatusPatch(value.Status)
	if err != nil {
		return store.ChannelUpdate{}, err
	}
	patch.Status = status
	return patch, nil
}

func addChannelMemberInputFromProto(msg *conversationv1.AddChannelMemberRequest) (store.AddChannelMemberInput, error) {
	channelID := strings.TrimSpace(msg.GetChannelId())
	if channelID == "" {
		return store.AddChannelMemberInput{}, invalidArgument("channelId is required")
	}
	actorType, err := channelMemberActorTypeFromProto(msg.GetActorType())
	if err != nil {
		return store.AddChannelMemberInput{}, err
	}
	input := store.AddChannelMemberInput{
		ChannelID:   channelID,
		ActorType:   actorType,
		UserID:      copyString(msg.UserId),
		AgentID:     copyString(msg.AgentId),
		Name:        copyString(msg.Name),
		Description: msg.GetDescription(),
	}
	if msg.Role != nil {
		role, err := channelMemberRoleFromProto(*msg.Role)
		if err != nil {
			return store.AddChannelMemberInput{}, err
		}
		input.Role = &role
	}
	if msg.Config != nil {
		input.Config = msg.Config.AsMap()
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	return input, nil
}

func channelMemberUpdateFromProto(value *conversationv1.ChannelMemberUpdateValue) (store.ChannelMemberUpdate, error) {
	if value == nil {
		return store.ChannelMemberUpdate{}, invalidArgument("value is required")
	}
	role, err := nullableChannelMemberRolePatch(value.Role)
	if err != nil {
		return store.ChannelMemberUpdate{}, err
	}
	status, err := nullableChannelMemberStatusPatch(value.Status)
	if err != nil {
		return store.ChannelMemberUpdate{}, err
	}
	pinned, err := nullableBoolValuePatch(value.Pinned)
	if err != nil {
		return store.ChannelMemberUpdate{}, err
	}
	hidden, err := nullableBoolValuePatch(value.Hidden)
	if err != nil {
		return store.ChannelMemberUpdate{}, err
	}
	pinnedAt, err := nullableTimestampPatch(value.PinnedAt)
	if err != nil {
		return store.ChannelMemberUpdate{}, err
	}
	patch := store.ChannelMemberUpdate{
		Role:             role,
		Status:           status,
		Name:             nullableStringPatch(value.Name),
		Config:           nullableStructPatch(value.Config),
		Metadata:         nullableStructPatch(value.Metadata),
		LastReadSequence: nullableInt32Patch(value.LastReadSequence),
		PinnedAt:         pinnedAt,
		SectionID:        nullableStringPatch(value.SectionId),
		Pinned:           pinned,
		Hidden:           hidden,
		SectionSort:      nullableInt32Patch(value.SectionSort),
		Remark:           nullableStringPatch(value.Remark),
		Nickname:         nullableStringPatch(value.Nickname),
	}
	if value.Description != nil {
		if value.Description.Value == nil {
			return store.ChannelMemberUpdate{}, invalidArgument("description cannot be cleared")
		}
		patch.Description = store.SetOptional(*value.Description.Value)
	}
	return patch, nil
}

func channelMessageCreateInputFromProto(msg *conversationv1.ChannelMessageCreateInput) (store.CreateChannelMessageInput, error) {
	if msg == nil {
		return store.CreateChannelMessageInput{}, invalidArgument("input is required")
	}
	input := store.CreateChannelMessageInput{
		ID:                 msg.GetId(),
		ThreadID:           copyString(msg.ThreadId),
		Content:            msg.GetContent(),
		Mentions:           copyStrings(msg.Mentions),
		RequestKey:         msg.GetRequestKey(),
		ReplyToID:          copyString(msg.ReplyToId),
		RoutingReason:      copyString(msg.RoutingReason),
		RecipientMemberIDs: copyStrings(msg.RecipientMemberIds),
	}
	if msg.Kind != nil {
		kind, err := channelMessageKindFromProto(*msg.Kind)
		if err != nil {
			return store.CreateChannelMessageInput{}, err
		}
		input.Kind = &kind
	}
	if msg.RoutingStatus != nil {
		status, err := channelMessageRoutingStatusFromProto(*msg.RoutingStatus)
		if err != nil {
			return store.CreateChannelMessageInput{}, err
		}
		input.RoutingStatus = &status
	}
	if msg.RoutingSource != nil {
		source, err := channelMessageRoutingSourceFromProto(*msg.RoutingSource)
		if err != nil {
			return store.CreateChannelMessageInput{}, err
		}
		input.RoutingSource = &source
	}
	if msg.RoutingAttempt != nil {
		v := int(*msg.RoutingAttempt)
		input.RoutingAttempt = &v
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	return input, nil
}

func channelMessageUpdateFromProto(value *conversationv1.ChannelMessageUpdateValue) (store.ChannelMessageUpdate, error) {
	if value == nil {
		return store.ChannelMessageUpdate{}, invalidArgument("value is required")
	}
	kind, err := nullableChannelMessageKindPatch(value.Kind)
	if err != nil {
		return store.ChannelMessageUpdate{}, err
	}
	return store.ChannelMessageUpdate{
		Content:            nullableStringPatch(value.Content),
		Kind:               kind,
		Mentions:           channelStringListPatch(value.Mentions),
		RecipientMemberIDs: channelStringListPatch(value.RecipientMemberIds),
		Metadata:           nullableStructPatch(value.Metadata),
	}, nil
}

func channelThreadCreateInputFromProto(msg *conversationv1.ChannelThreadCreateInput) (store.CreateChannelThreadInput, error) {
	if msg == nil {
		return store.CreateChannelThreadInput{}, invalidArgument("input is required")
	}
	input := store.CreateChannelThreadInput{
		ID:                msg.GetId(),
		RootMessageID:     msg.GetRootMessageId(),
		FollowerMemberIDs: copyStrings(msg.FollowerMemberIds),
	}
	if strings.TrimSpace(input.RootMessageID) == "" {
		return store.CreateChannelThreadInput{}, invalidArgument("rootMessageId is required")
	}
	if msg.Status != nil {
		status, err := channelThreadStatusFromProto(*msg.Status)
		if err != nil {
			return store.CreateChannelThreadInput{}, err
		}
		input.Status = &status
	}
	if msg.Metadata != nil {
		input.Metadata = msg.Metadata.AsMap()
	}
	return input, nil
}

func channelThreadUpdateFromProto(value *conversationv1.ChannelThreadUpdateValue) (store.ChannelThreadUpdate, error) {
	if value == nil {
		return store.ChannelThreadUpdate{}, invalidArgument("value is required")
	}
	status, err := nullableChannelThreadStatusPatch(value.Status)
	if err != nil {
		return store.ChannelThreadUpdate{}, err
	}
	return store.ChannelThreadUpdate{
		Status:            status,
		FollowerMemberIDs: channelStringListPatch(value.FollowerMemberIds),
		Metadata:          nullableStructPatch(value.Metadata),
	}, nil
}

func channelQueryParamsFromProto(msg *conversationv1.ListChannelsRequest) (store.QueryChannelsParams, error) {
	params := store.QueryChannelsParams{
		ProjectID: copyString(msg.ProjectId),
		AgentID:   copyString(msg.AgentId),
	}
	if msg.Visibility != nil {
		visibility, err := channelVisibilityFromProto(*msg.Visibility)
		if err != nil {
			return store.QueryChannelsParams{}, err
		}
		params.Visibility = &visibility
	}
	if msg.Status != nil {
		status, err := channelStatusFromProto(*msg.Status)
		if err != nil {
			return store.QueryChannelsParams{}, err
		}
		params.Status = &status
	}
	if msg.MemberRole != nil {
		role, err := channelMemberRoleFromProto(*msg.MemberRole)
		if err != nil {
			return store.QueryChannelsParams{}, err
		}
		params.MemberRole = &role
	}
	if msg.Current != nil {
		if *msg.Current < 0 {
			return store.QueryChannelsParams{}, invalidArgument("current must be non-negative")
		}
		params.Current = int(*msg.Current)
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 1 || *msg.PageSize > 100 {
			return store.QueryChannelsParams{}, invalidArgument("pageSize must be between 1 and 100")
		}
		params.PageSize = int(*msg.PageSize)
	}
	return params, nil
}

func channelMemberQueryParamsFromProto(msg *conversationv1.ListChannelMembersRequest) (store.QueryChannelMembersParams, error) {
	channelID := strings.TrimSpace(msg.GetChannelId())
	if channelID == "" {
		return store.QueryChannelMembersParams{}, invalidArgument("channelId is required")
	}
	params := store.QueryChannelMembersParams{ChannelID: channelID}
	if msg.ActorType != nil {
		actorType, err := channelMemberActorTypeFromProto(*msg.ActorType)
		if err != nil {
			return store.QueryChannelMembersParams{}, err
		}
		params.ActorType = &actorType
	}
	if msg.Role != nil {
		role, err := channelMemberRoleFromProto(*msg.Role)
		if err != nil {
			return store.QueryChannelMembersParams{}, err
		}
		params.Role = &role
	}
	if msg.Status != nil {
		status, err := channelMemberStatusFromProto(*msg.Status)
		if err != nil {
			return store.QueryChannelMembersParams{}, err
		}
		params.Status = &status
	}
	if msg.Current != nil {
		if *msg.Current < 0 {
			return store.QueryChannelMembersParams{}, invalidArgument("current must be non-negative")
		}
		params.Current = int(*msg.Current)
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 1 || *msg.PageSize > 100 {
			return store.QueryChannelMembersParams{}, invalidArgument("pageSize must be between 1 and 100")
		}
		params.PageSize = int(*msg.PageSize)
	}
	return params, nil
}

func channelMessageQueryParamsFromProto(msg *conversationv1.ListChannelMessagesRequest) (store.QueryChannelMessagesParams, error) {
	channelID := strings.TrimSpace(msg.GetChannelId())
	if channelID == "" {
		return store.QueryChannelMessagesParams{}, invalidArgument("channelId is required")
	}
	params := store.QueryChannelMessagesParams{
		ChannelID: channelID,
		ThreadID:  copyString(msg.ThreadId),
		UserID:    copyString(msg.UserId),
		AgentID:   copyString(msg.AgentId),
	}
	if msg.Kind != nil {
		kind, err := channelMessageKindFromProto(*msg.Kind)
		if err != nil {
			return store.QueryChannelMessagesParams{}, err
		}
		params.Kind = &kind
	}
	if msg.RoutingStatus != nil {
		status, err := channelMessageRoutingStatusFromProto(*msg.RoutingStatus)
		if err != nil {
			return store.QueryChannelMessagesParams{}, err
		}
		params.RoutingStatus = &status
	}
	if msg.BeforeSequence != nil {
		if *msg.BeforeSequence < 0 {
			return store.QueryChannelMessagesParams{}, invalidArgument("beforeSequence must be non-negative")
		}
		v := int(*msg.BeforeSequence)
		params.BeforeSequence = &v
	}
	if msg.Limit != nil {
		if *msg.Limit < 1 || *msg.Limit > 200 {
			return store.QueryChannelMessagesParams{}, invalidArgument("limit must be between 1 and 200")
		}
		params.Limit = int(*msg.Limit)
	}
	return params, nil
}

func channelThreadQueryParamsFromProto(msg *conversationv1.ListChannelThreadsRequest) (store.QueryChannelThreadsParams, error) {
	channelID := strings.TrimSpace(msg.GetChannelId())
	if channelID == "" {
		return store.QueryChannelThreadsParams{}, invalidArgument("channelId is required")
	}
	params := store.QueryChannelThreadsParams{
		ChannelID:       channelID,
		CreatedByUserID: copyString(msg.CreatedByUserId),
	}
	if msg.Status != nil {
		status, err := channelThreadStatusFromProto(*msg.Status)
		if err != nil {
			return store.QueryChannelThreadsParams{}, err
		}
		params.Status = &status
	}
	if msg.Current != nil {
		if *msg.Current < 0 {
			return store.QueryChannelThreadsParams{}, invalidArgument("current must be non-negative")
		}
		params.Current = int(*msg.Current)
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 1 || *msg.PageSize > 100 {
			return store.QueryChannelThreadsParams{}, invalidArgument("pageSize must be between 1 and 100")
		}
		params.PageSize = int(*msg.PageSize)
	}
	return params, nil
}

func channelFavoriteQueryParamsFromProto(msg *conversationv1.ListChannelMessageFavoritesRequest) (store.QueryChannelFavoritesParams, error) {
	params := store.QueryChannelFavoritesParams{
		ChannelID: copyString(msg.ChannelId),
	}
	if msg.Current != nil {
		if *msg.Current < 0 {
			return store.QueryChannelFavoritesParams{}, invalidArgument("current must be non-negative")
		}
		params.Current = int(*msg.Current)
	}
	if msg.PageSize != nil {
		if *msg.PageSize < 1 || *msg.PageSize > 100 {
			return store.QueryChannelFavoritesParams{}, invalidArgument("pageSize must be between 1 and 100")
		}
		params.PageSize = int(*msg.PageSize)
	}
	return params, nil
}
