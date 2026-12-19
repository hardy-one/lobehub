package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// MessengerInstallationServiceOption customizes a
// MessengerInstallationService.
type MessengerInstallationServiceOption func(*MessengerInstallationService)

// WithMessengerInstallationClock overrides the clock for persisted timestamps.
func WithMessengerInstallationClock(now func() time.Time) MessengerInstallationServiceOption {
	return func(s *MessengerInstallationService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithMessengerInstallationSecretCipher wires the keyvault cipher used for
// installation credentials.
func WithMessengerInstallationSecretCipher(
	cipher integration.SecretCipher,
) MessengerInstallationServiceOption {
	return func(s *MessengerInstallationService) {
		s.cipher = cipher
	}
}

// UpsertMessengerInstallationInput is the application payload for a
// per-tenant messenger installation.
type UpsertMessengerInstallationInput struct {
	Platform                  string
	TenantID                  string
	ApplicationID             string
	AccountID                 *string
	Credentials               map[string]any
	Metadata                  map[string]any
	TokenExpiresAt            *time.Time
	InstalledByPlatformUserID *string
}

// MessengerInstallationService implements the installation lifecycle.
type MessengerInstallationService struct {
	db     *sql.DB
	cipher integration.SecretCipher
	now    func() time.Time
}

// NewMessengerInstallationService creates the installation service.
func NewMessengerInstallationService(
	db *sql.DB,
	opts ...MessengerInstallationServiceOption,
) *MessengerInstallationService {
	s := &MessengerInstallationService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *MessengerInstallationService) store(actor Actor) *store.MessengerInstallationStore {
	return store.NewMessengerInstallationStore(s.db, store.MessengerInstallationStoreOptions{
		InstallerUserID: actor.UserID,
		Clock:           s.now,
	})
}

func mapInstallationStoreError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("messenger installation not found")
	}
	return mapStoreError("messenger installation", err)
}

// UpsertInstallation inserts or refreshes the caller's installation for
// (platform, application_id, tenant_id).
func (s *MessengerInstallationService) UpsertInstallation(
	ctx context.Context,
	actor Actor,
	input UpsertMessengerInstallationInput,
) (*store.MessengerInstallationRecord, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return nil, err
	}
	if err := core.ValidateMessengerInstallationFields(
		input.Platform, input.TenantID, input.ApplicationID, input.AccountID,
	); err != nil {
		return nil, validationError(err)
	}
	encrypted, err := encryptSecretObject(s.cipher, input.Credentials)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:                  input.Platform,
		TenantID:                  input.TenantID,
		ApplicationID:             input.ApplicationID,
		AccountID:                 input.AccountID,
		CredentialsCiphertext:     encrypted,
		Metadata:                  input.Metadata,
		TokenExpiresAt:            input.TokenExpiresAt,
		InstalledByPlatformUserID: input.InstalledByPlatformUserID,
	})
	if err != nil {
		return nil, mapInstallationStoreError(err)
	}
	return rec, nil
}

// GetInstallation returns one caller-installed record.
func (s *MessengerInstallationService) GetInstallation(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.MessengerInstallationRecord, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).GetByID(ctx, id)
	if err != nil {
		return nil, mapInstallationStoreError(err)
	}
	return rec, nil
}

// ListInstallations returns the caller's active installations.
func (s *MessengerInstallationService) ListInstallations(
	ctx context.Context,
	actor Actor,
	platform *string,
) ([]*store.MessengerInstallationRecord, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return nil, err
	}
	if platform != nil && strings.TrimSpace(*platform) != "" {
		if err := core.ValidatePlatform(*platform); err != nil {
			return nil, validationError(err)
		}
	}
	items, err := s.store(normalized).ListActive(ctx, platform)
	if err != nil {
		return nil, mapInstallationStoreError(err)
	}
	return items, nil
}

// RevokeInstallation marks one caller-installed record revoked.
func (s *MessengerInstallationService) RevokeInstallation(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.MessengerInstallationRecord, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).Revoke(ctx, id)
	if err != nil {
		return nil, mapInstallationStoreError(err)
	}
	return rec, nil
}

// RotateInstallationCredentials replaces encrypted credentials and expiry on
// one active caller-installed record.
func (s *MessengerInstallationService) RotateInstallationCredentials(
	ctx context.Context,
	actor Actor,
	id string,
	credentials map[string]any,
	tokenExpiresAt *time.Time,
) (*store.MessengerInstallationRecord, error) {
	normalized, err := actor.normalized()
	if err != nil {
		return nil, err
	}
	encrypted, err := encryptSecretObject(s.cipher, credentials)
	if err != nil {
		return nil, err
	}
	rec, err := s.store(normalized).RotateCredentials(ctx, id, encrypted, tokenExpiresAt)
	if err != nil {
		return nil, mapInstallationStoreError(err)
	}
	return rec, nil
}
