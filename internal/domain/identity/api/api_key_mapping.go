package api

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func apiKeyActorFromKernel(actor *kernel.ActorContext) app.APIKeyActor {
	if actor == nil {
		return app.APIKeyActor{}
	}
	return app.APIKeyActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
		APIKeyScopes:  actor.APIKeyScopes(),
	}
}

func optionalStringCopy(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func toProtoAPIKey(rec store.APIKeyRecord, actorUserID string) (*identityv1.ApiKey, error) {
	var scopes []string
	if rec.Scopes != nil {
		scopes = make([]string, len(*rec.Scopes))
		copy(scopes, *rec.Scopes)
	}
	expiresAt, err := toProtoOptionalTimestamp(rec.ExpiresAt)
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
	return &identityv1.ApiKey{
		Id:          rec.ID,
		Name:        rec.Name,
		UserId:      rec.UserID,
		WorkspaceId: optionalStringCopy(rec.WorkspaceID),
		Enabled:     rec.Enabled,
		Scopes:      scopes,
		FullAccess:  app.IsFullAccessAPIKeyScopes(scopesOrNil(rec.Scopes)),
		ExpiresAt:   expiresAt,
		LastUsedAt:  lastUsedAt,
		AccessedAt:  accessedAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		Creator:     optionalStringCopy(rec.Creator),
		IsMine:      rec.UserID == actorUserID,
	}, nil
}

func scopesOrNil(scopes *[]string) []string {
	if scopes == nil {
		return nil
	}
	return *scopes
}

func toProtoDeletedAPIKey(item store.DeletedAPIKey) *identityv1.DeletedApiKey {
	var scopes []string
	if item.Scopes != nil {
		scopes = make([]string, len(*item.Scopes))
		copy(scopes, *item.Scopes)
	}
	return &identityv1.DeletedApiKey{
		Id:         item.ID,
		Name:       item.Name,
		Scopes:     scopes,
		FullAccess: app.IsFullAccessAPIKeyScopes(scopesOrNil(item.Scopes)),
	}
}

func protoTimestampValue(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument("expiresAt is not a valid timestamp")
	}
	t := value.AsTime().UTC()
	return &t, nil
}

func updateAPIKeyInputFromProto(value *identityv1.UpdateApiKeyValue) (app.UpdateAPIKeyInput, error) {
	if value == nil {
		return app.UpdateAPIKeyInput{}, invalidArgument("value is required")
	}
	input := app.UpdateAPIKeyInput{}
	if value.Name != nil {
		copied := *value.Name
		input.Name = &copied
	}
	if value.Enabled != nil {
		copied := *value.Enabled
		input.Enabled = &copied
	}
	if value.ExpiresAt != nil {
		input.ExpiresAtSet = true
		parsed, err := protoTimestampValue(value.ExpiresAt.GetValue())
		if err != nil {
			return app.UpdateAPIKeyInput{}, err
		}
		input.ExpiresAt = parsed
	}
	if value.Scopes != nil {
		input.ScopesSet = true
		input.Scopes = append([]string(nil), value.Scopes.GetValues()...)
	}
	if input.Name == nil && input.Enabled == nil && !input.ExpiresAtSet && !input.ScopesSet {
		return app.UpdateAPIKeyInput{}, invalidArgument("value must contain at least one field")
	}
	return input, nil
}

func toProtoTimestampOrErr(value time.Time, field string) (*timestamppb.Timestamp, error) {
	ts, err := toProtoTimestamp(value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	return ts, nil
}
