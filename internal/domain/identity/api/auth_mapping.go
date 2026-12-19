package api

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func authActorFromKernel(actor *kernel.ActorContext) app.AuthActor {
	if actor == nil {
		return app.AuthActor{}
	}
	return app.AuthActor{
		UserID:        actor.UserID(),
		WorkspaceID:   actor.WorkspaceID(),
		PrincipalType: actor.PrincipalType(),
	}
}

func authPageFromProto(limit, offset int32) (store.AuthPageOptions, error) {
	if limit < 0 {
		return store.AuthPageOptions{}, invalidArgument("limit must not be negative")
	}
	if offset < 0 {
		return store.AuthPageOptions{}, invalidArgument("offset must not be negative")
	}
	if limit > store.AuthMaxPageSize {
		return store.AuthPageOptions{}, invalidArgument(fmt.Sprintf("limit must be at most %d", store.AuthMaxPageSize))
	}
	return store.AuthPageOptions{Limit: int(limit), Offset: int(offset)}, nil
}

func authProtoTimestampValue(value *timestamppb.Timestamp, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument(field + " is not a valid timestamp")
	}
	utc := value.AsTime().UTC()
	return &utc, nil
}

func authRequiredProtoTimestamp(value *timestamppb.Timestamp, field string) (time.Time, error) {
	parsed, err := authProtoTimestampValue(value, field)
	if err != nil {
		return time.Time{}, err
	}
	if parsed == nil || parsed.IsZero() {
		return time.Time{}, invalidArgument(field + " is required")
	}
	return *parsed, nil
}

func authStringPatchFromProto(patch *identityv1.AuthStringPatch) store.Optional[*string] {
	if patch == nil {
		return store.Optional[*string]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*string](nil)
	}
	copied := *patch.Value
	return store.SetOptional(&copied)
}

func authBoolPatchFromProto(patch *identityv1.AuthBoolPatch) store.Optional[*bool] {
	if patch == nil {
		return store.Optional[*bool]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*bool](nil)
	}
	copied := *patch.Value
	return store.SetOptional(&copied)
}

func authInt32PatchFromProto(patch *identityv1.AuthInt32Patch) store.Optional[*int32] {
	if patch == nil {
		return store.Optional[*int32]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*int32](nil)
	}
	copied := *patch.Value
	return store.SetOptional(&copied)
}

func authTimestampPatchFromProto(patch *identityv1.AuthTimestampPatch, field string) (store.Optional[*time.Time], error) {
	if patch == nil {
		return store.Optional[*time.Time]{}, nil
	}
	parsed, err := authProtoTimestampValue(patch.Value, field)
	if err != nil {
		return store.Optional[*time.Time]{}, err
	}
	return store.SetOptional(parsed), nil
}

func authJSONPatchFromProto(patch *identityv1.AuthJsonPatch) store.Optional[*map[string]any] {
	if patch == nil {
		return store.Optional[*map[string]any]{}
	}
	if patch.Value == nil {
		return store.SetOptional[*map[string]any](nil)
	}
	converted := fromProtoStruct(patch.Value)
	return store.SetOptional(&converted)
}

func authStringListPatchFromProto(patch *identityv1.AuthStringListPatch) store.Optional[*[]string] {
	if patch == nil {
		return store.Optional[*[]string]{}
	}
	values := append([]string{}, patch.GetValues()...)
	return store.SetOptional(&values)
}

func toProtoAuthUserProfile(rec store.UserProfileRecord) (*identityv1.UserAuthProfile, error) {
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
	lastActiveAt, err := toProtoTimestamp(rec.LastActiveAt)
	if err != nil {
		return nil, err
	}
	clerkCreatedAt, err := toProtoOptionalTimestamp(rec.ClerkCreatedAt)
	if err != nil {
		return nil, err
	}
	emailVerifiedAt, err := toProtoOptionalTimestamp(rec.EmailVerifiedAt)
	if err != nil {
		return nil, err
	}
	banExpires, err := toProtoOptionalTimestamp(rec.BanExpires)
	if err != nil {
		return nil, err
	}
	preference, err := toProtoStruct(rec.Preference)
	if err != nil {
		return nil, err
	}
	onboarding, err := toProtoStruct(rec.Onboarding)
	if err != nil {
		return nil, err
	}
	agentOnboarding, err := toProtoStruct(rec.AgentOnboarding)
	if err != nil {
		return nil, err
	}
	return &identityv1.UserAuthProfile{
		Id:                  rec.ID,
		Username:            optionalStringCopy(rec.Username),
		Email:               optionalStringCopy(rec.Email),
		Avatar:              optionalStringCopy(rec.Avatar),
		Phone:               optionalStringCopy(rec.Phone),
		FirstName:           optionalStringCopy(rec.FirstName),
		LastName:            optionalStringCopy(rec.LastName),
		FullName:            optionalStringCopy(rec.FullName),
		IsOnboarded:         optionalBoolCopy(rec.IsOnboarded),
		ClerkCreatedAt:      clerkCreatedAt,
		Preference:          preference,
		CreatedAt:           createdAt,
		UpdatedAt:           updatedAt,
		EmailVerifiedAt:     emailVerifiedAt,
		AccessedAt:          accessedAt,
		EmailVerified:       rec.EmailVerified,
		Role:                optionalStringCopy(rec.Role),
		Banned:              optionalBoolCopy(rec.Banned),
		BanReason:           optionalStringCopy(rec.BanReason),
		BanExpires:          banExpires,
		TwoFactorEnabled:    optionalBoolCopy(rec.TwoFactorEnabled),
		PhoneNumberVerified: optionalBoolCopy(rec.PhoneNumberVerified),
		NormalizedEmail:     optionalStringCopy(rec.NormalizedEmail),
		LastActiveAt:        lastActiveAt,
		Interests:           append([]string(nil), rec.Interests...),
		Onboarding:          onboarding,
		AgentOnboarding:     agentOnboarding,
	}, nil
}

func optionalBoolCopy(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func toProtoUserAccount(rec store.UserAccountRecord) (*identityv1.UserAccount, error) {
	accessExpires, err := toProtoOptionalTimestamp(rec.AccessTokenExpiresAt)
	if err != nil {
		return nil, err
	}
	refreshExpires, err := toProtoOptionalTimestamp(rec.RefreshTokenExpiresAt)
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
	return &identityv1.UserAccount{
		Id:                    rec.ID,
		UserId:                rec.UserID,
		AccountId:             rec.AccountID,
		ProviderId:            rec.ProviderID,
		Scope:                 optionalStringCopy(rec.Scope),
		HasAccessToken:        rec.HasAccessToken,
		HasRefreshToken:       rec.HasRefreshToken,
		HasIdToken:            rec.HasIDToken,
		HasPasswordHash:       rec.HasPasswordHash,
		AccessTokenExpiresAt:  accessExpires,
		RefreshTokenExpiresAt: refreshExpires,
		CreatedAt:             createdAt,
		UpdatedAt:             updatedAt,
	}, nil
}

func toProtoAuthSession(view app.AuthSessionView) (*identityv1.AuthSession, error) {
	rec := view.Record
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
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
	return &identityv1.AuthSession{
		Id:             rec.ID,
		UserId:         rec.UserID,
		ExpiresAt:      expiresAt,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		IpAddress:      optionalStringCopy(rec.IPAddress),
		UserAgent:      optionalStringCopy(rec.UserAgent),
		ImpersonatedBy: optionalStringCopy(rec.ImpersonatedBy),
		Expired:        view.Expired,
	}, nil
}

func toProtoUserVerification(rec store.VerificationRecord, now time.Time) (*identityv1.UserVerification, error) {
	expiresAt, err := toProtoTimestamp(rec.ExpiresAt)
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
	return &identityv1.UserVerification{
		Id:         rec.ID,
		Identifier: rec.Identifier,
		ExpiresAt:  expiresAt,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
		Expired:    core.IsVerificationExpired(rec.ExpiresAt, now),
	}, nil
}

func toProtoPasskey(rec store.PasskeyRecord) (*identityv1.Passkey, error) {
	createdAt, err := toProtoOptionalTimestamp(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &identityv1.Passkey{
		Id:           rec.ID,
		UserId:       rec.UserID,
		CredentialId: rec.CredentialID,
		PublicKey:    rec.PublicKey,
		Counter:      optionalInt32Copy(rec.Counter),
		DeviceType:   optionalStringCopy(rec.DeviceType),
		BackedUp:     optionalBoolCopy(rec.BackedUp),
		Transports:   optionalStringCopy(rec.Transports),
		Aaguid:       optionalStringCopy(rec.AAGUID),
		Name:         optionalStringCopy(rec.Name),
		CreatedAt:    createdAt,
	}, nil
}

func optionalInt32Copy(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func toProtoTwoFactor(rec store.TwoFactorRecord) *identityv1.TwoFactor {
	return &identityv1.TwoFactor{
		Configured:     rec.Configured,
		Enabled:        rec.Enabled,
		Id:             rec.ID,
		UserId:         rec.UserID,
		HasSecret:      rec.HasSecret,
		HasBackupCodes: rec.HasBackupCodes,
	}
}

func cloneProtoStruct(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func trimRequired(value, field string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", invalidArgument(field + " is required")
	}
	return value, nil
}
