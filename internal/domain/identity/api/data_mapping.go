package api

import (
	"context"
	"time"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func resolveDataActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func oauthAppActorFromKernel(actor *kernel.ActorContext) app.OAuthAppActor {
	if actor == nil {
		return app.OAuthAppActor{}
	}
	return app.OAuthAppActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func notificationActorFromKernel(actor *kernel.ActorContext) app.NotificationActor {
	if actor == nil {
		return app.NotificationActor{}
	}
	return app.NotificationActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func pushTokenActorFromKernel(actor *kernel.ActorContext) app.PushTokenActor {
	if actor == nil {
		return app.PushTokenActor{}
	}
	return app.PushTokenActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func oauthAppTypeFromProto(value identityv1.OauthAppType) (string, error) {
	switch value {
	case identityv1.OauthAppType_OAUTH_APP_TYPE_UNSPECIFIED,
		identityv1.OauthAppType_OAUTH_APP_TYPE_DEVICE:
		return "", nil
	case identityv1.OauthAppType_OAUTH_APP_TYPE_WEB:
		return "web", nil
	default:
		return "", invalidArgument("type is invalid")
	}
}

func oauthAppStringPatchFromProto(patch *identityv1.OauthAppStringPatch) store.Optional[*string] {
	if patch == nil {
		return store.Optional[*string]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*string](nil)
	}
	copied := *patch.Value
	return store.SetOptional(&copied)
}

func oauthAppRedirectURIsPatchFromProto(
	patch *identityv1.OauthAppRedirectUrisPatch,
) *[]string {
	if patch == nil {
		return nil
	}
	values := append([]string{}, patch.GetValues()...)
	return &values
}

func oauthAppScopesPatchFromProto(patch *identityv1.OauthAppScopesPatch) *[]string {
	if patch == nil {
		return nil
	}
	values := append([]string{}, patch.GetValues()...)
	return &values
}

func notificationDeliveryStringPatchFromProto(
	patch *identityv1.NotificationDeliveryStringPatch,
) store.Optional[*string] {
	if patch == nil {
		return store.Optional[*string]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*string](nil)
	}
	copied := *patch.Value
	return store.SetOptional(&copied)
}

func notificationDeliveryTimestampPatchFromProto(
	patch *identityv1.NotificationDeliveryTimestampPatch,
	field string,
) (store.Optional[*time.Time], error) {
	if patch == nil {
		return store.Optional[*time.Time]{}, nil
	}
	if patch.Value == nil {
		return store.SetOptional[*time.Time](nil), nil
	}
	parsed, err := authProtoTimestampValue(patch.Value, field)
	if err != nil {
		return store.Optional[*time.Time]{}, err
	}
	return store.SetOptional(parsed), nil
}

func toProtoOauthApp(rec store.OIDCClientRecord) (*identityv1.OauthApp, error) {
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
	return &identityv1.OauthApp{
		Id:                      rec.ID,
		Name:                    rec.Name,
		Description:             copyStringPointer(rec.Description),
		HasSecret:               rec.HasSecret,
		RedirectUris:            append([]string{}, rec.RedirectURIs...),
		Grants:                  append([]string{}, rec.Grants...),
		ResponseTypes:           append([]string{}, rec.ResponseTypes...),
		Scopes:                  append([]string{}, rec.Scopes...),
		TokenEndpointAuthMethod: copyStringPointer(rec.TokenEndpointAuthMethod),
		ApplicationType:         copyStringPointer(rec.ApplicationType),
		ClientUri:               copyStringPointer(rec.ClientURI),
		LogoUri:                 copyStringPointer(rec.LogoURI),
		PolicyUri:               copyStringPointer(rec.PolicyURI),
		TosUri:                  copyStringPointer(rec.TosURI),
		IsFirstParty:            rec.IsFirstParty,
		UserId:                  copyStringPointer(rec.UserID),
		WorkspaceId:             copyStringPointer(rec.WorkspaceID),
		Enabled:                 copyBoolPointer(rec.Enabled),
		LastUsedAt:              lastUsedAt,
		AccessedAt:              accessedAt,
		CreatedAt:               createdAt,
		UpdatedAt:               updatedAt,
	}, nil
}

func toProtoNotification(rec store.NotificationRecord) (*identityv1.Notification, error) {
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
	return &identityv1.Notification{
		Id:          rec.ID,
		UserId:      rec.UserID,
		WorkspaceId: copyStringPointer(rec.WorkspaceID),
		Category:    rec.Category,
		Type:        rec.Type,
		Title:       rec.Title,
		Content:     rec.Content,
		Context:     copyStringPointer(rec.Context),
		Metadata:    metadata,
		DedupeKey:   copyStringPointer(rec.DedupeKey),
		ActionUrl:   copyStringPointer(rec.ActionURL),
		IsRead:      rec.IsRead,
		IsArchived:  rec.IsArchived,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}

func toProtoNotificationDelivery(
	rec store.NotificationDeliveryRecord,
) (*identityv1.NotificationDelivery, error) {
	sentAt, err := toProtoOptionalTimestamp(rec.SentAt)
	if err != nil {
		return nil, err
	}
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.NotificationDelivery{
		Id:                rec.ID,
		NotificationId:    rec.NotificationID,
		Channel:           rec.Channel,
		Status:            rec.Status,
		ProviderMessageId: copyStringPointer(rec.ProviderMessageID),
		FailedReason:      copyStringPointer(rec.FailedReason),
		SentAt:            sentAt,
		CreatedAt:         createdAt,
	}, nil
}

func toProtoNotificationCategoryCount(
	rec store.NotificationCategoryCount,
) *identityv1.NotificationCategoryCount {
	return &identityv1.NotificationCategoryCount{
		Category:    rec.Category,
		ReadCount:   rec.ReadCount,
		TotalCount:  rec.TotalCount,
		UnreadCount: rec.UnreadCount,
	}
}

func toProtoPushToken(rec store.PushTokenRecord) (*identityv1.PushToken, error) {
	createdAt, err := toProtoTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	lastSeenAt, err := toProtoTimestamp(rec.LastSeenAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.PushToken{
		Id:              rec.ID,
		UserId:          rec.UserID,
		DeviceId:        rec.DeviceID,
		Platform:        rec.Platform,
		App:             rec.App,
		ApnsEnvironment: copyStringPointer(rec.APNSEnvironment),
		AppVersion:      copyStringPointer(rec.AppVersion),
		Locale:          copyStringPointer(rec.Locale),
		CreatedAt:       createdAt,
		LastSeenAt:      lastSeenAt,
	}, nil
}
