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

// AgentBotProviderServiceOption customizes an AgentBotProviderService.
type AgentBotProviderServiceOption func(*AgentBotProviderService)

// WithAgentBotProviderClock overrides the clock used for persisted timestamps.
func WithAgentBotProviderClock(now func() time.Time) AgentBotProviderServiceOption {
	return func(s *AgentBotProviderService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithAgentBotProviderSecretCipher wires the keyvault cipher used for provider
// credentials.
func WithAgentBotProviderSecretCipher(cipher integration.SecretCipher) AgentBotProviderServiceOption {
	return func(s *AgentBotProviderService) {
		s.cipher = cipher
	}
}

// CreateAgentBotProviderInput is the application input for binding a platform
// application to an agent.
type CreateAgentBotProviderInput struct {
	AgentID       string
	Platform      string
	ApplicationID string
	Credentials   map[string]any
	Enabled       *bool
	Settings      map[string]any
}

// UpdateAgentBotProviderInput is the partial update accepted by
// UpdateAgentBotProvider.
type UpdateAgentBotProviderInput struct {
	Platform      store.Optional[string]
	ApplicationID store.Optional[string]
	Credentials   store.Optional[map[string]any]
	Enabled       store.Optional[bool]
	Settings      store.Optional[map[string]any]
}

// AgentBotProviderService implements the per-agent bot provider lifecycle.
type AgentBotProviderService struct {
	db      *sql.DB
	members *store.MembershipStore
	cipher  integration.SecretCipher
	now     func() time.Time
}

// NewAgentBotProviderService creates the agent bot provider service.
func NewAgentBotProviderService(
	db *sql.DB,
	opts ...AgentBotProviderServiceOption,
) *AgentBotProviderService {
	s := &AgentBotProviderService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *AgentBotProviderService) providerStore(actor Actor) *store.AgentBotProviderStore {
	return store.NewAgentBotProviderStore(s.db, store.AgentBotProviderStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func mapBotProviderStoreError(err error) error {
	if errors.Is(err, store.ErrReferenceViolation) {
		return notFound("agent not found")
	}
	if errors.Is(err, store.ErrNotFound) {
		return notFound("bot provider not found")
	}
	return mapStoreError("bot provider", err)
}

// CreateBotProvider binds one platform application to an agent in scope.
func (s *AgentBotProviderService) CreateBotProvider(
	ctx context.Context,
	actor Actor,
	input CreateAgentBotProviderInput,
) (*store.AgentBotProviderRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateAgentBotProviderFields(
		input.AgentID, input.Platform, input.ApplicationID,
	); err != nil {
		return nil, validationError(err)
	}
	var ciphertext *string
	if input.Credentials != nil {
		encrypted, err := encryptSecretObject(s.cipher, input.Credentials)
		if err != nil {
			return nil, err
		}
		ciphertext = &encrypted
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	rec, err := s.providerStore(normalized).Create(ctx, store.CreateAgentBotProviderInput{
		AgentID:               input.AgentID,
		Platform:              input.Platform,
		ApplicationID:         input.ApplicationID,
		CredentialsCiphertext: ciphertext,
		Enabled:               enabled,
		Settings:              input.Settings,
	})
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	return rec, nil
}

// GetBotProvider returns one visible bot provider.
func (s *AgentBotProviderService) GetBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentBotProviderRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.providerStore(normalized).GetByID(ctx, id)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	return rec, nil
}

// ListBotProviders lists visible providers filtered by agent/platform.
func (s *AgentBotProviderService) ListBotProviders(
	ctx context.Context,
	actor Actor,
	query store.AgentBotProviderQuery,
) ([]*store.AgentBotProviderRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	items, err := s.providerStore(normalized).List(ctx, query)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	return items, nil
}

// UpdateBotProvider patches one visible provider after enforcing creator/owner
// row management in workspace scope.
func (s *AgentBotProviderService) UpdateBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
	input UpdateAgentBotProviderInput,
) (*store.AgentBotProviderRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	providerStore := s.providerStore(normalized)
	target, err := providerStore.GetByID(ctx, id)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	if access.workspace && !core.CanManageAgentBotProvider(
		access.role, normalized.UserID, target.UserID,
	) {
		return nil, forbidden("only the creator or a workspace owner can modify this bot provider")
	}

	patch := store.AgentBotProviderUpdate{
		Enabled:  input.Enabled,
		Settings: input.Settings,
	}
	if input.Platform.Set {
		if strings.TrimSpace(input.Platform.Value) == "" {
			return nil, badRequest("platform is required")
		}
		if err := core.ValidatePlatform(input.Platform.Value); err != nil {
			return nil, validationError(err)
		}
		patch.Platform = input.Platform
	}
	if input.ApplicationID.Set {
		if err := core.ValidateApplicationID(input.ApplicationID.Value); err != nil {
			return nil, validationError(err)
		}
		patch.ApplicationID = input.ApplicationID
	}
	if input.Credentials.Set {
		if input.Credentials.Value == nil {
			patch.CredentialsCiphertext = store.ClearOptional[*string]()
		} else {
			encrypted, err := encryptSecretObject(s.cipher, input.Credentials.Value)
			if err != nil {
				return nil, err
			}
			patch.CredentialsCiphertext = store.SetOptional(&encrypted)
		}
	}

	rec, err := providerStore.Update(ctx, id, patch)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	return rec, nil
}

// DeleteBotProvider hard-deletes one manage-able provider binding.
func (s *AgentBotProviderService) DeleteBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	providerStore := s.providerStore(normalized)
	target, err := providerStore.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mapBotProviderStoreError(err)
	}
	if access.workspace && !core.CanManageAgentBotProvider(
		access.role, normalized.UserID, target.UserID,
	) {
		return false, forbidden("only the creator or a workspace owner can delete this bot provider")
	}
	if err := providerStore.Delete(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, mapBotProviderStoreError(err)
	}
	return true, nil
}

// MarkBotProviderActive records provider activity without touching updated_at.
func (s *AgentBotProviderService) MarkBotProviderActive(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.AgentBotProviderRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	providerStore := s.providerStore(normalized)
	target, err := providerStore.GetByID(ctx, id)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	if access.workspace && !core.CanManageAgentBotProvider(
		access.role, normalized.UserID, target.UserID,
	) {
		return nil, forbidden("only the creator or a workspace owner can mark this bot provider active")
	}
	rec, err := providerStore.MarkActive(ctx, id)
	if err != nil {
		return nil, mapBotProviderStoreError(err)
	}
	return rec, nil
}

// SystemBotProviderServiceOption customizes a SystemBotProviderService.
type SystemBotProviderServiceOption func(*SystemBotProviderService)

// WithSystemBotProviderClock overrides the clock used for timestamps.
func WithSystemBotProviderClock(now func() time.Time) SystemBotProviderServiceOption {
	return func(s *SystemBotProviderService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSystemBotProviderSecretCipher wires the keyvault cipher used for
// deployment-wide bot credentials.
func WithSystemBotProviderSecretCipher(
	cipher integration.SecretCipher,
) SystemBotProviderServiceOption {
	return func(s *SystemBotProviderService) {
		s.cipher = cipher
	}
}

// UpsertSystemBotProviderInput is the deployment-wide provider input.
type UpsertSystemBotProviderInput struct {
	Platform       string
	Credentials    map[string]any
	Enabled        *bool
	ApplicationID  *string
	ConnectionMode *string
	Settings       map[string]any
}

// UpdateSystemBotProviderInput is the partial patch for a system provider.
type UpdateSystemBotProviderInput struct {
	ApplicationID  store.Optional[*string]
	ConnectionMode store.Optional[*string]
	Settings       store.Optional[map[string]any]
	Credentials    store.Optional[map[string]any]
	Enabled        store.Optional[bool]
}

// SystemBotProviderService implements the deployment-wide provider lifecycle.
type SystemBotProviderService struct {
	db     *sql.DB
	cipher integration.SecretCipher
	now    func() time.Time
}

// NewSystemBotProviderService creates the system bot provider service.
func NewSystemBotProviderService(
	db *sql.DB,
	opts ...SystemBotProviderServiceOption,
) *SystemBotProviderService {
	s := &SystemBotProviderService{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *SystemBotProviderService) store() *store.SystemBotProviderStore {
	return store.NewSystemBotProviderStore(s.db, s.now)
}

func requireAuthenticatedActor(actor Actor) error {
	_, err := actor.normalized()
	return err
}

func mapSystemBotProviderStoreError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("system bot provider not found")
	}
	return mapStoreError("system bot provider", err)
}

// UpsertSystemBotProvider inserts or replaces the provider for a platform.
func (s *SystemBotProviderService) UpsertSystemBotProvider(
	ctx context.Context,
	actor Actor,
	input UpsertSystemBotProviderInput,
) (*store.SystemBotProviderRecord, bool, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return nil, false, err
	}
	if err := core.ValidateSystemBotProviderFields(
		input.Platform, input.ApplicationID, input.ConnectionMode,
	); err != nil {
		return nil, false, validationError(err)
	}
	encrypted, err := encryptSecretObject(s.cipher, input.Credentials)
	if err != nil {
		return nil, false, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	rec, created, err := s.store().Upsert(ctx, store.SystemBotProviderUpsertInput{
		Platform:              input.Platform,
		ApplicationID:         input.ApplicationID,
		CredentialsCiphertext: encrypted,
		Enabled:               enabled,
		Settings:              input.Settings,
		ConnectionMode:        input.ConnectionMode,
	})
	if err != nil {
		return nil, false, mapSystemBotProviderStoreError(err)
	}
	return rec, created, nil
}

// GetSystemBotProvider returns one provider by id.
func (s *SystemBotProviderService) GetSystemBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.SystemBotProviderRecord, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.store().GetByID(ctx, id)
	if err != nil {
		return nil, mapSystemBotProviderStoreError(err)
	}
	return rec, nil
}

// ListSystemBotProviders lists all providers by platform.
func (s *SystemBotProviderService) ListSystemBotProviders(
	ctx context.Context,
	actor Actor,
) ([]*store.SystemBotProviderRecord, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return nil, err
	}
	items, err := s.store().List(ctx)
	if err != nil {
		return nil, mapSystemBotProviderStoreError(err)
	}
	return items, nil
}

// UpdateSystemBotProvider patches one system provider.
func (s *SystemBotProviderService) UpdateSystemBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
	input UpdateSystemBotProviderInput,
) (*store.SystemBotProviderRecord, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return nil, err
	}
	if input.ApplicationID.Set {
		if err := core.ValidateOptionalApplicationID(input.ApplicationID.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.ConnectionMode.Set {
		if input.ConnectionMode.Value != nil &&
			len(*input.ConnectionMode.Value) > core.MaxConnectionModeLength {
			return nil, badRequest("connection mode must be at most 20 characters")
		}
	}
	patch := store.SystemBotProviderUpdate{
		ApplicationID:  input.ApplicationID,
		ConnectionMode: input.ConnectionMode,
		Enabled:        input.Enabled,
	}
	if input.Settings.Set {
		if input.Settings.Value == nil {
			return nil, badRequest("settings must be an object")
		}
		patch.Settings = input.Settings
	}
	if input.Credentials.Set {
		if input.Credentials.Value == nil {
			return nil, badRequest("credentials cannot be cleared")
		}
		encrypted, err := encryptSecretObject(s.cipher, input.Credentials.Value)
		if err != nil {
			return nil, err
		}
		patch.CredentialsCiphertext = store.SetOptional(encrypted)
	}
	rec, err := s.store().Update(ctx, id, patch)
	if err != nil {
		return nil, mapSystemBotProviderStoreError(err)
	}
	return rec, nil
}

// SetSystemBotProviderEnabled toggles one provider.
func (s *SystemBotProviderService) SetSystemBotProviderEnabled(
	ctx context.Context,
	actor Actor,
	id string,
	enabled bool,
) (*store.SystemBotProviderRecord, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return nil, err
	}
	rec, err := s.store().SetEnabled(ctx, id, enabled)
	if err != nil {
		return nil, mapSystemBotProviderStoreError(err)
	}
	return rec, nil
}

// DeleteSystemBotProvider hard-deletes one provider.
func (s *SystemBotProviderService) DeleteSystemBotProvider(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return false, err
	}
	if err := s.store().Delete(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, mapSystemBotProviderStoreError(err)
	}
	return true, nil
}
