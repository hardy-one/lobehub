package app

import (
	"context"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func (s *AuthService) actorEmail(ctx context.Context, stores AuthStores) (string, error) {
	rec, err := stores.Profiles.Get(ctx)
	if err != nil {
		return "", mapAuthStoreError("load user profile", err)
	}
	if rec == nil || rec.Email == nil {
		return "", nil
	}
	return *rec.Email, nil
}

// CreateUserVerificationInput inserts one caller-owned verification row.
type CreateUserVerificationInput struct {
	ID         string
	Identifier string
	Value      string
	ExpiresAt  time.Time
}

// UpdateUserVerificationInput patches one caller-owned verification row.
type UpdateUserVerificationInput struct {
	Identifier *string
	Value      *string
	ExpiresAt  *time.Time
}

// ListUserVerifications lists caller-owned verification rows.
func (s *AuthService) ListUserVerifications(ctx context.Context, actor AuthActor, page store.AuthPageOptions) ([]store.VerificationRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return nil, err
	}
	records, err := stores.Verifications.List(ctx, store.ListVerificationsOptions{
		OwnerUserID: actor.UserID,
		OwnerEmail:  email,
		Page:        page,
	})
	if err != nil {
		return nil, mapAuthStoreError("list verifications", err)
	}
	owned := make([]store.VerificationRecord, 0, len(records))
	for _, rec := range records {
		if core.VerificationOwnedBy(rec.Identifier, rec.Value, actor.UserID, email) {
			owned = append(owned, rec)
		}
	}
	return owned, nil
}

// GetUserVerification returns one caller-owned verification row.
func (s *AuthService) GetUserVerification(ctx context.Context, actor AuthActor, id string) (*store.VerificationRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := stores.Verifications.GetByID(ctx, id)
	if err != nil {
		return nil, mapAuthStoreError("get verification", err)
	}
	if rec == nil {
		return nil, notFoundMessage("verification not found")
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return nil, err
	}
	if !core.VerificationOwnedBy(rec.Identifier, rec.Value, actor.UserID, email) {
		return nil, notFoundMessage("verification not found")
	}
	return rec, nil
}

// CreateUserVerification inserts one caller-owned verification row.
func (s *AuthService) CreateUserVerification(ctx context.Context, actor AuthActor, input CreateUserVerificationInput) (*store.VerificationRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Identifier) == "" {
		return nil, badRequest("identifier is required")
	}
	if strings.TrimSpace(input.Value) == "" {
		return nil, badRequest("value is required")
	}
	if input.ExpiresAt.IsZero() {
		return nil, badRequest("expiresAt is required")
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return nil, err
	}
	if !core.VerificationOwnedBy(input.Identifier, input.Value, actor.UserID, email) {
		return nil, forbidden("verification identifier is not owned by caller")
	}
	rec, err := stores.Verifications.Create(ctx, store.CreateVerificationParams{
		ID:         input.ID,
		Identifier: input.Identifier,
		Value:      input.Value,
		ExpiresAt:  input.ExpiresAt,
	})
	if err != nil {
		return nil, mapAuthStoreError("create verification", err)
	}
	return rec, nil
}

// UpdateUserVerification patches one caller-owned verification row.
func (s *AuthService) UpdateUserVerification(ctx context.Context, actor AuthActor, id string, input UpdateUserVerificationInput) (*store.VerificationRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if input.Identifier == nil && input.Value == nil && input.ExpiresAt == nil {
		return nil, badRequest("value must contain at least one field")
	}
	existing, err := stores.Verifications.GetByID(ctx, id)
	if err != nil {
		return nil, mapAuthStoreError("get verification", err)
	}
	if existing == nil {
		return nil, notFoundMessage("verification not found")
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return nil, err
	}
	if !core.VerificationOwnedBy(existing.Identifier, existing.Value, actor.UserID, email) {
		return nil, notFoundMessage("verification not found")
	}
	effectiveIdentifier := existing.Identifier
	effectiveValue := existing.Value
	if input.Identifier != nil {
		if strings.TrimSpace(*input.Identifier) == "" {
			return nil, badRequest("identifier must not be empty")
		}
		effectiveIdentifier = *input.Identifier
	}
	if input.Value != nil {
		if strings.TrimSpace(*input.Value) == "" {
			return nil, badRequest("value must not be empty")
		}
		effectiveValue = *input.Value
	}
	if input.ExpiresAt != nil && input.ExpiresAt.IsZero() {
		return nil, badRequest("expiresAt must be a valid timestamp")
	}
	if !core.VerificationOwnedBy(effectiveIdentifier, effectiveValue, actor.UserID, email) {
		return nil, forbidden("verification identifier is not owned by caller")
	}
	rec, err := stores.Verifications.Update(ctx, id, store.UpdateVerificationParams{
		Identifier: input.Identifier,
		Value:      input.Value,
		ExpiresAt:  input.ExpiresAt,
	})
	if err != nil {
		return nil, mapAuthStoreError("update verification", err)
	}
	if rec == nil {
		return nil, notFoundMessage("verification not found")
	}
	return rec, nil
}

// DeleteUserVerification deletes one caller-owned verification row.
func (s *AuthService) DeleteUserVerification(ctx context.Context, actor AuthActor, id string) (bool, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	existing, err := stores.Verifications.GetByID(ctx, id)
	if err != nil {
		return false, mapAuthStoreError("get verification", err)
	}
	if existing == nil {
		return false, nil
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return false, err
	}
	if !core.VerificationOwnedBy(existing.Identifier, existing.Value, actor.UserID, email) {
		return false, nil
	}
	deleted, err := stores.Verifications.DeleteByID(ctx, id)
	if err != nil {
		return false, mapAuthStoreError("delete verification", err)
	}
	return deleted, nil
}

// ConsumeUserVerification atomically consumes an owned verification row.
// (nil, nil) means missing, expired or not owned; the guard rolls back
// non-owned rows without deleting them.
func (s *AuthService) ConsumeUserVerification(ctx context.Context, actor AuthActor, identifier string) (*store.VerificationRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(identifier) == "" {
		return nil, badRequest("identifier is required")
	}
	email, err := s.actorEmail(ctx, stores)
	if err != nil {
		return nil, err
	}
	rec, err := stores.Verifications.Consume(ctx, identifier, func(rowIdentifier, rowValue string) bool {
		return core.VerificationOwnedBy(rowIdentifier, rowValue, actor.UserID, email)
	})
	if err != nil {
		return nil, mapAuthStoreError("consume verification", err)
	}
	return rec, nil
}

// CreatePasskeyInput registers one passkey for the caller.
type CreatePasskeyInput struct {
	ID           string
	CredentialID string
	PublicKey    string
	Counter      *int32
	DeviceType   *string
	BackedUp     *bool
	Transports   *string
	AAGUID       *string
	Name         *string
}

// UpdatePasskeyInput patches one owned passkey.
type UpdatePasskeyInput struct {
	Name       store.Optional[*string]
	Counter    store.Optional[*int32]
	DeviceType store.Optional[*string]
	BackedUp   store.Optional[*bool]
	Transports store.Optional[*string]
	AAGUID     store.Optional[*string]
}

// ListPasskeys lists the caller's passkeys.
func (s *AuthService) ListPasskeys(ctx context.Context, actor AuthActor, page store.AuthPageOptions) ([]store.PasskeyRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	records, err := stores.Passkeys.List(ctx, page)
	if err != nil {
		return nil, mapAuthStoreError("list passkeys", err)
	}
	return records, nil
}

// GetPasskey returns one owned passkey.
func (s *AuthService) GetPasskey(ctx context.Context, actor AuthActor, id string) (*store.PasskeyRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	rec, err := stores.Passkeys.Get(ctx, id)
	if err != nil {
		return nil, mapAuthStoreError("get passkey", err)
	}
	if rec == nil {
		return nil, notFoundMessage("passkey not found")
	}
	return rec, nil
}

// CreatePasskey registers one passkey record for the caller.
func (s *AuthService) CreatePasskey(ctx context.Context, actor AuthActor, input CreatePasskeyInput) (*store.PasskeyRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.CredentialID) == "" {
		return nil, badRequest("credentialId is required")
	}
	if strings.TrimSpace(input.PublicKey) == "" {
		return nil, badRequest("publicKey is required")
	}
	exists, err := stores.Passkeys.CredentialExists(ctx, input.CredentialID)
	if err != nil {
		return nil, mapAuthStoreError("check passkey credential id", err)
	}
	if exists {
		return nil, alreadyExists("credential id already registered")
	}
	rec, err := stores.Passkeys.Create(ctx, store.CreatePasskeyParams{
		ID:           input.ID,
		CredentialID: input.CredentialID,
		PublicKey:    input.PublicKey,
		Counter:      input.Counter,
		DeviceType:   copyStringPtr(input.DeviceType),
		BackedUp:     input.BackedUp,
		Transports:   copyStringPtr(input.Transports),
		AAGUID:       copyStringPtr(input.AAGUID),
		Name:         copyStringPtr(input.Name),
	})
	if err != nil {
		return nil, mapAuthStoreError("create passkey", err)
	}
	return rec, nil
}

// UpdatePasskey patches one owned passkey.
func (s *AuthService) UpdatePasskey(ctx context.Context, actor AuthActor, id string, input UpdatePasskeyInput) (*store.PasskeyRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	if !input.Name.Set && !input.Counter.Set && !input.DeviceType.Set &&
		!input.BackedUp.Set && !input.Transports.Set && !input.AAGUID.Set {
		return nil, badRequest("value must contain at least one field")
	}
	rec, err := stores.Passkeys.Update(ctx, id, store.UpdatePasskeyParams{
		Name:       input.Name,
		Counter:    input.Counter,
		DeviceType: input.DeviceType,
		BackedUp:   input.BackedUp,
		Transports: input.Transports,
		AAGUID:     input.AAGUID,
	})
	if err != nil {
		return nil, mapAuthStoreError("update passkey", err)
	}
	if rec == nil {
		return nil, notFoundMessage("passkey not found")
	}
	return rec, nil
}

// DeletePasskey removes one owned passkey.
func (s *AuthService) DeletePasskey(ctx context.Context, actor AuthActor, id string) (bool, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	deleted, err := stores.Passkeys.Delete(ctx, id)
	if err != nil {
		return false, mapAuthStoreError("delete passkey", err)
	}
	return deleted, nil
}

// GetTwoFactor returns the caller's two-factor configuration state.
func (s *AuthService) GetTwoFactor(ctx context.Context, actor AuthActor) (*store.TwoFactorRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	rec, err := stores.TwoFactors.Get(ctx)
	if err != nil {
		return nil, mapAuthStoreError("get two factor", err)
	}
	if rec == nil {
		return nil, notFoundMessage("user profile not found")
	}
	return rec, nil
}

// SetTwoFactor replaces the caller's two-factor row and enables the flag.
func (s *AuthService) SetTwoFactor(ctx context.Context, actor AuthActor, secret, backupCodes string) (*store.TwoFactorRecord, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(secret) == "" {
		return nil, badRequest("secret is required")
	}
	if strings.TrimSpace(backupCodes) == "" {
		return nil, badRequest("backupCodes is required")
	}
	rec, err := stores.TwoFactors.Set(ctx, store.SetTwoFactorParams{Secret: secret, BackupCodes: backupCodes})
	if err != nil {
		return nil, mapAuthStoreError("set two factor", err)
	}
	if rec == nil {
		return nil, notFoundMessage("user profile not found")
	}
	return rec, nil
}

// DeleteTwoFactor removes the caller's two-factor rows and disables the flag.
func (s *AuthService) DeleteTwoFactor(ctx context.Context, actor AuthActor) (int64, error) {
	stores, err := s.storesFor(actor)
	if err != nil {
		return 0, err
	}
	deleted, err := stores.TwoFactors.Delete(ctx)
	if err != nil {
		return 0, mapAuthStoreError("delete two factor", err)
	}
	return deleted, nil
}
