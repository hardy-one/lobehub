package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func contactTypeFromProto(value conversationv1.ContactType) (string, error) {
	switch value {
	case conversationv1.ContactType_CONTACT_TYPE_USER:
		return "user", nil
	case conversationv1.ContactType_CONTACT_TYPE_AGENT:
		return "agent", nil
	default:
		return "", invalidArgument("type must be user or agent")
	}
}

func contactTypeRecordToProto(value string) (conversationv1.ContactType, error) {
	switch value {
	case "user":
		return conversationv1.ContactType_CONTACT_TYPE_USER, nil
	case "agent":
		return conversationv1.ContactType_CONTACT_TYPE_AGENT, nil
	default:
		return conversationv1.ContactType_CONTACT_TYPE_UNSPECIFIED, fmt.Errorf("unsupported contact type %q", value)
	}
}

func contactRequestStatusFromProto(value conversationv1.ContactRequestStatus) (string, error) {
	switch value {
	case conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_PENDING:
		return "pending", nil
	case conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_ACCEPTED:
		return "accepted", nil
	case conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_DECLINED:
		return "declined", nil
	case conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_CANCELLED:
		return "cancelled", nil
	default:
		return "", invalidArgument("status must be a known contact request status")
	}
}

func contactRequestStatusRecordToProto(value string) (conversationv1.ContactRequestStatus, error) {
	switch value {
	case "pending":
		return conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_PENDING, nil
	case "accepted":
		return conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_ACCEPTED, nil
	case "declined":
		return conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_DECLINED, nil
	case "cancelled":
		return conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_CANCELLED, nil
	default:
		return conversationv1.ContactRequestStatus_CONTACT_REQUEST_STATUS_UNSPECIFIED, fmt.Errorf("unsupported contact request status %q", value)
	}
}

func contactRequestDirectionFromProto(value conversationv1.ContactRequestDirection) (string, error) {
	switch value {
	case conversationv1.ContactRequestDirection_CONTACT_REQUEST_DIRECTION_INCOMING:
		return "incoming", nil
	case conversationv1.ContactRequestDirection_CONTACT_REQUEST_DIRECTION_OUTGOING:
		return "outgoing", nil
	default:
		return "", invalidArgument("direction must be incoming or outgoing")
	}
}

func emojiPackScopeFromProto(value conversationv1.EmojiPackScope) (string, error) {
	switch value {
	case conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_USER:
		return "user", nil
	case conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_WORKSPACE:
		return "workspace", nil
	default:
		return "", invalidArgument("scope must be user or workspace")
	}
}

func emojiPackScopeRecordToProto(value string) (conversationv1.EmojiPackScope, error) {
	switch value {
	case "user":
		return conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_USER, nil
	case "workspace":
		return conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_WORKSPACE, nil
	default:
		return conversationv1.EmojiPackScope_EMOJI_PACK_SCOPE_UNSPECIFIED, fmt.Errorf("unsupported emoji pack scope %q", value)
	}
}

func emojiPackKindFromProto(value conversationv1.EmojiPackKind) (string, error) {
	switch value {
	case conversationv1.EmojiPackKind_EMOJI_PACK_KIND_FAVORITES:
		return "favorites", nil
	case conversationv1.EmojiPackKind_EMOJI_PACK_KIND_PACK:
		return "pack", nil
	default:
		return "", invalidArgument("kind must be favorites or pack")
	}
}

func emojiPackKindRecordToProto(value string) (conversationv1.EmojiPackKind, error) {
	switch value {
	case "favorites":
		return conversationv1.EmojiPackKind_EMOJI_PACK_KIND_FAVORITES, nil
	case "pack":
		return conversationv1.EmojiPackKind_EMOJI_PACK_KIND_PACK, nil
	default:
		return conversationv1.EmojiPackKind_EMOJI_PACK_KIND_UNSPECIFIED, fmt.Errorf("unsupported emoji pack kind %q", value)
	}
}

func emojiPackVisibilityFromProto(value conversationv1.EmojiPackVisibility) (string, error) {
	switch value {
	case conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PRIVATE:
		return "private", nil
	case conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func emojiPackVisibilityRecordToProto(value string) (conversationv1.EmojiPackVisibility, error) {
	switch value {
	case "private":
		return conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PRIVATE, nil
	case "public":
		return conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_PUBLIC, nil
	default:
		return conversationv1.EmojiPackVisibility_EMOJI_PACK_VISIBILITY_UNSPECIFIED, fmt.Errorf("unsupported emoji pack visibility %q", value)
	}
}

func contactRecordToProto(rec *store.ContactRecord) (*conversationv1.Contact, error) {
	if rec == nil {
		return nil, nil
	}
	contactType, err := contactTypeRecordToProto(rec.Type)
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
	userProfile, err := contactUserProfileToProto(rec.UserProfile)
	if err != nil {
		return nil, err
	}
	agentProfile, err := contactAgentProfileToProto(rec.AgentProfile)
	if err != nil {
		return nil, err
	}
	return &conversationv1.Contact{
		Id:                 rec.ID,
		UserId:             rec.UserID,
		WorkspaceId:        copyString(rec.WorkspaceID),
		Type:               contactType,
		ContactUserId:      copyString(rec.ContactUserID),
		AgentId:            copyString(rec.AgentID),
		Remark:             copyString(rec.Remark),
		Description:        copyString(rec.Description),
		Phones:             copyStrings(rec.Phones),
		Metadata:           metadata,
		AccessedAt:         accessedAt,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		UserProfile:        userProfile,
		AgentProfile:       agentProfile,
		AgentAvailable:     rec.AgentAvailable,
		ExternalOpenedToMe: rec.ExternalOpenedToMe,
	}, nil
}

func contactRecordsToProto(records []*store.ContactRecord) ([]*conversationv1.Contact, error) {
	items := make([]*conversationv1.Contact, len(records))
	for i, rec := range records {
		item, err := contactRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func contactRequestRecordToProto(rec *store.ContactRequestRecord) (*conversationv1.ContactRequest, error) {
	if rec == nil {
		return nil, nil
	}
	status, err := contactRequestStatusRecordToProto(rec.Status)
	if err != nil {
		return nil, err
	}
	source, err := toProtoStruct(rec.Source)
	if err != nil {
		return nil, err
	}
	respondedAt, err := toProtoOptionalTimestamp(rec.RespondedAt)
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
	return &conversationv1.ContactRequest{
		Id:          rec.ID,
		RequesterId: rec.RequesterID,
		AddresseeId: rec.AddresseeID,
		WorkspaceId: copyString(rec.WorkspaceID),
		Message:     copyString(rec.Message),
		Source:      source,
		Status:      status,
		RespondedAt: respondedAt,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func contactRequestRecordsToProto(records []*store.ContactRequestRecord) ([]*conversationv1.ContactRequest, error) {
	items := make([]*conversationv1.ContactRequest, len(records))
	for i, rec := range records {
		item, err := contactRequestRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func contactTagRecordToProto(rec *store.ContactTagRecord) (*conversationv1.ContactTag, error) {
	if rec == nil {
		return nil, nil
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
	return &conversationv1.ContactTag{
		Id:         rec.ID,
		UserId:     rec.UserID,
		Name:       rec.Name,
		Color:      copyString(rec.Color),
		SortOrder:  int32(rec.SortOrder),
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func contactTagRecordsToProto(records []*store.ContactTagRecord) ([]*conversationv1.ContactTag, error) {
	items := make([]*conversationv1.ContactTag, len(records))
	for i, rec := range records {
		item, err := contactTagRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func contactTagAssignmentRecordToProto(rec *store.ContactTagAssignmentRecord) (*conversationv1.ContactTagAssignment, error) {
	if rec == nil {
		return nil, nil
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
	return &conversationv1.ContactTagAssignment{
		Id:         rec.ID,
		TagId:      rec.TagID,
		ContactId:  rec.ContactID,
		UserId:     rec.UserID,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func emojiPackRecordToProto(rec *store.EmojiPackRecord) (*conversationv1.EmojiPack, error) {
	if rec == nil {
		return nil, nil
	}
	scope, err := emojiPackScopeRecordToProto(rec.Scope)
	if err != nil {
		return nil, err
	}
	kind, err := emojiPackKindRecordToProto(rec.Kind)
	if err != nil {
		return nil, err
	}
	visibility, err := emojiPackVisibilityRecordToProto(rec.Visibility)
	if err != nil {
		return nil, err
	}
	removedAt, err := toProtoOptionalTimestamp(rec.RemovedAt)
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
	return &conversationv1.EmojiPack{
		Id:          rec.ID,
		Scope:       scope,
		UserId:      copyString(rec.UserID),
		WorkspaceId: copyString(rec.WorkspaceID),
		Kind:        kind,
		Title:       rec.Title,
		RemovedAt:   removedAt,
		Visibility:  visibility,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func customEmojiRecordToProto(rec *store.CustomEmojiRecord) (*conversationv1.CustomEmoji, error) {
	if rec == nil {
		return nil, nil
	}
	removedAt, err := toProtoOptionalTimestamp(rec.RemovedAt)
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
	var width, height *int32
	if rec.Width != nil {
		v := int32(*rec.Width)
		width = &v
	}
	if rec.Height != nil {
		v := int32(*rec.Height)
		height = &v
	}
	return &conversationv1.CustomEmoji{
		Id:          rec.ID,
		PackId:      rec.PackID,
		UserId:      copyString(rec.UserID),
		FileHash:    rec.FileHash,
		Name:        rec.Name,
		Keywords:    copyStrings(rec.Keywords),
		BoundEmojis: copyStrings(rec.BoundEmojis),
		Animated:    rec.Animated,
		Width:       width,
		Height:      height,
		SortOrder:   int32(rec.SortOrder),
		RemovedAt:   removedAt,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		Url:         copyString(rec.URL),
		FileType:    copyString(rec.FileType),
	}, nil
}

func customEmojiRecordsToProto(records []*store.CustomEmojiRecord) ([]*conversationv1.CustomEmoji, error) {
	items := make([]*conversationv1.CustomEmoji, len(records))
	for i, rec := range records {
		item, err := customEmojiRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func userEmojiPackRecordToProto(rec *store.UserEmojiPackRecord) (*conversationv1.UserEmojiPack, error) {
	if rec == nil {
		return nil, nil
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	pack, err := emojiPackRecordToProto(rec.Pack)
	if err != nil {
		return nil, err
	}
	return &conversationv1.UserEmojiPack{
		Id:        rec.ID,
		UserId:    rec.UserID,
		PackId:    rec.PackID,
		SortOrder: int32(rec.SortOrder),
		CreatedAt: createdAt,
		Pack:      pack,
	}, nil
}

func userEmojiPackRecordsToProto(records []*store.UserEmojiPackRecord) ([]*conversationv1.UserEmojiPack, error) {
	items := make([]*conversationv1.UserEmojiPack, len(records))
	for i, rec := range records {
		item, err := userEmojiPackRecordToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}

func contactNullableStringPatch(value *conversationv1.ContactNullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

func contactNullableStructPatch(value *conversationv1.ContactNullableStruct) store.Optional[map[string]any] {
	if value == nil {
		return store.Optional[map[string]any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(value.Value.AsMap())
}

func contactPhonesPatch(value *conversationv1.ContactStringList) store.Optional[[]string] {
	if value == nil {
		return store.Optional[[]string]{}
	}
	if len(value.Values) == 0 {
		return store.SetOptional[[]string](nil)
	}
	return store.SetOptional(append([]string(nil), value.Values...))
}

func contactScopeRoleRecordToProto(value string) (conversationv1.ContactScopeRole, error) {
	switch value {
	case "personal":
		return conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_PERSONAL, nil
	case "member":
		return conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_MEMBER, nil
	case "external":
		return conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_EXTERNAL, nil
	default:
		return conversationv1.ContactScopeRole_CONTACT_SCOPE_ROLE_UNSPECIFIED,
			fmt.Errorf("unsupported contact scope role %q", value)
	}
}

func contactRelationRecordToProto(value string) (conversationv1.ContactRelation, error) {
	switch value {
	case "self":
		return conversationv1.ContactRelation_CONTACT_RELATION_SELF, nil
	case "contact":
		return conversationv1.ContactRelation_CONTACT_RELATION_CONTACT, nil
	case "member":
		return conversationv1.ContactRelation_CONTACT_RELATION_MEMBER, nil
	case "request_sent":
		return conversationv1.ContactRelation_CONTACT_RELATION_REQUEST_SENT, nil
	case "request_received":
		return conversationv1.ContactRelation_CONTACT_RELATION_REQUEST_RECEIVED, nil
	case "none":
		return conversationv1.ContactRelation_CONTACT_RELATION_NONE, nil
	default:
		return conversationv1.ContactRelation_CONTACT_RELATION_UNSPECIFIED,
			fmt.Errorf("unsupported contact relation %q", value)
	}
}

func contactUserProfileToProto(
	rec *store.ContactUserProfileRecord,
) (*conversationv1.ContactUserProfile, error) {
	if rec == nil {
		return nil, nil
	}
	return &conversationv1.ContactUserProfile{
		Id:       rec.ID,
		Username: copyString(rec.Username),
		FullName: copyString(rec.FullName),
		Avatar:   copyString(rec.Avatar),
	}, nil
}

func contactAgentProfileToProto(
	rec *store.ContactAgentProfileRecord,
) (*conversationv1.ContactAgentProfile, error) {
	if rec == nil {
		return nil, nil
	}
	owner, err := contactUserProfileToProto(rec.Owner)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ContactAgentProfile{
		AgentId:         rec.AgentID,
		Avatar:          copyString(rec.Avatar),
		BackgroundColor: copyString(rec.BackgroundColor),
		Description:     copyString(rec.Description),
		Name:            copyString(rec.Name),
		Owner:           owner,
		ShareId:         rec.ShareID,
		Slug:            copyString(rec.Slug),
		Title:           copyString(rec.Title),
	}, nil
}

func contactWorkspaceToProto(
	rec *store.ContactWorkspaceRecord,
) *conversationv1.ContactWorkspace {
	if rec == nil {
		return nil
	}
	return &conversationv1.ContactWorkspace{
		Id:     rec.ID,
		Name:   rec.Name,
		Avatar: copyString(rec.Avatar),
	}
}

func addressBookItemToProto(
	rec *store.AddressBookItemRecord,
) (*conversationv1.AddressBookItem, error) {
	if rec == nil {
		return nil, nil
	}
	contactType, err := contactTypeRecordToProto(rec.Type)
	if err != nil {
		return nil, err
	}
	user, err := contactUserProfileToProto(rec.User)
	if err != nil {
		return nil, err
	}
	agent, err := contactAgentProfileToProto(rec.Agent)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &conversationv1.AddressBookItem{
		Type:        contactType,
		User:        user,
		Agent:       agent,
		Available:   rec.Available,
		External:    rec.External,
		OpenedToMe:  rec.OpenedToMe,
		CreatedAt:   createdAt,
		Remark:      copyString(rec.Remark),
		ContactId:   rec.ContactID,
		WorkspaceId: copyString(rec.WorkspaceID),
	}, nil
}

func contactSearchResultToProto(
	rec *store.ContactSearchResultRecord,
) (*conversationv1.ContactSearchResult, error) {
	if rec == nil {
		return nil, nil
	}
	contactType, err := contactTypeRecordToProto(rec.Type)
	if err != nil {
		return nil, err
	}
	relation, err := contactRelationRecordToProto(rec.Relation)
	if err != nil {
		return nil, err
	}
	user, err := contactUserProfileToProto(rec.User)
	if err != nil {
		return nil, err
	}
	agent, err := contactAgentProfileToProto(rec.Agent)
	if err != nil {
		return nil, err
	}
	return &conversationv1.ContactSearchResult{
		Type:     contactType,
		Relation: relation,
		User:     user,
		Agent:    agent,
	}, nil
}

func contactPagination(current, pageSize *int32) (int, int, error) {
	c := 0
	size := 0
	if current != nil {
		if *current < 0 {
			return 0, 0, invalidArgument("current must be non-negative")
		}
		c = int(*current)
	}
	if pageSize != nil {
		if *pageSize < 1 || *pageSize > 100 {
			return 0, 0, invalidArgument("pageSize must be between 1 and 100")
		}
		size = int(*pageSize)
	}
	return c, size, nil
}

func contactStructMap(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func emojiPackCollectionToProto(
	rec *store.EmojiPackCollectionRecord,
) (*conversationv1.EmojiPackCollection, error) {
	if rec == nil {
		return nil, nil
	}
	pack, err := emojiPackRecordToProto(rec.Pack)
	if err != nil {
		return nil, err
	}
	emojis, err := customEmojiRecordsToProto(rec.Emojis)
	if err != nil {
		return nil, err
	}
	var sortOrder *int32
	if rec.SortOrder != nil {
		v := int32(*rec.SortOrder)
		sortOrder = &v
	}
	return &conversationv1.EmojiPackCollection{
		Pack:        pack,
		Emojis:      emojis,
		TotalEmojis: rec.TotalEmojis,
		Owned:       rec.Owned,
		InUserPacks: rec.InUserPacks,
		SortOrder:   sortOrder,
	}, nil
}

func emojiPackCollectionsToProto(
	records []*store.EmojiPackCollectionRecord,
) ([]*conversationv1.EmojiPackCollection, error) {
	items := make([]*conversationv1.EmojiPackCollection, len(records))
	for i, rec := range records {
		item, err := emojiPackCollectionToProto(rec)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}
	return items, nil
}
