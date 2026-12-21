package api

import (
	"fmt"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func oauthServerActorFromKernel(actor *kernel.ActorContext) app.OAuthServerActor {
	if actor == nil {
		return app.OAuthServerActor{}
	}
	return app.OAuthServerActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func toProtoOauthAuthorizationCode(rec store.OAuthAuthorizationCodeRecord) (*identityv1.OauthAuthorizationCode, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	consumedAt, err := toProtoOptionalTimestamp(rec.ConsumedAt)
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
	return &identityv1.OauthAuthorizationCode{
		Id:         rec.ID,
		UserId:     rec.UserID,
		ClientId:   rec.ClientID,
		GrantId:    copyStringPointer(rec.GrantID),
		Data:       data,
		ExpiresAt:  expiresAt,
		ConsumedAt: consumedAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthAccessToken(rec store.OAuthAccessTokenRecord) (*identityv1.OauthAccessToken, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	consumedAt, err := toProtoOptionalTimestamp(rec.ConsumedAt)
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
	return &identityv1.OauthAccessToken{
		Id:         rec.ID,
		UserId:     rec.UserID,
		ClientId:   rec.ClientID,
		GrantId:    copyStringPointer(rec.GrantID),
		Data:       data,
		ExpiresAt:  expiresAt,
		ConsumedAt: consumedAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthRefreshToken(rec store.OAuthRefreshTokenRecord) (*identityv1.OauthRefreshToken, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	consumedAt, err := toProtoOptionalTimestamp(rec.ConsumedAt)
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
	return &identityv1.OauthRefreshToken{
		Id:         rec.ID,
		UserId:     rec.UserID,
		ClientId:   rec.ClientID,
		GrantId:    copyStringPointer(rec.GrantID),
		Data:       data,
		ExpiresAt:  expiresAt,
		ConsumedAt: consumedAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthGrant(rec store.OAuthGrantRecord) (*identityv1.OauthGrant, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	consumedAt, err := toProtoOptionalTimestamp(rec.ConsumedAt)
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
	return &identityv1.OauthGrant{
		Id:         rec.ID,
		UserId:     rec.UserID,
		ClientId:   rec.ClientID,
		Data:       data,
		ExpiresAt:  expiresAt,
		ConsumedAt: consumedAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthConsent(rec store.OAuthConsentRecord) (*identityv1.OauthConsent, error) {
	expiresAt, err := toProtoOptionalTimestamp(rec.ExpiresAt)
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
	return &identityv1.OauthConsent{
		UserId:     rec.UserID,
		ClientId:   rec.ClientID,
		Scopes:     append([]string{}, rec.Scopes...),
		ExpiresAt:  expiresAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthInteraction(rec store.OAuthInteractionRecord) (*identityv1.OauthInteraction, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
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
	return &identityv1.OauthInteraction{
		Id:         rec.ID,
		Data:       data,
		ExpiresAt:  expiresAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthSession(rec store.OAuthSessionRecord) (*identityv1.OauthSession, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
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
	return &identityv1.OauthSession{
		Id:         rec.ID,
		UserId:     rec.UserID,
		Data:       data,
		ExpiresAt:  expiresAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOauthDeviceCode(rec store.OAuthDeviceCodeRecord) (*identityv1.OauthDeviceCode, error) {
	data, err := toProtoStruct(rec.Data)
	if err != nil {
		return nil, err
	}
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
	if err != nil {
		return nil, err
	}
	consumedAt, err := toProtoOptionalTimestamp(rec.ConsumedAt)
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
	return &identityv1.OauthDeviceCode{
		Id:         rec.ID,
		UserId:     copyStringPointer(rec.UserID),
		ClientId:   rec.ClientID,
		GrantId:    copyStringPointer(rec.GrantID),
		Data:       data,
		ExpiresAt:  expiresAt,
		ConsumedAt: consumedAt,
		AccessedAt: accessedAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}

func toProtoOAuthDeviceCodeStatus(
	status core.OAuthDeviceCodeStatus,
) (identityv1.OauthDeviceCodeStatus, error) {
	switch status {
	case core.OAuthDeviceCodeStatusPending:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_PENDING, nil
	case core.OAuthDeviceCodeStatusApproved:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_APPROVED, nil
	case core.OAuthDeviceCodeStatusDenied:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_DENIED, nil
	case core.OAuthDeviceCodeStatusConsumed:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_CONSUMED, nil
	case core.OAuthDeviceCodeStatusExpired:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_EXPIRED, nil
	default:
		return identityv1.OauthDeviceCodeStatus_OAUTH_DEVICE_CODE_STATUS_UNSPECIFIED,
			fmt.Errorf("unsupported oauth device code status %q", status)
	}
}
