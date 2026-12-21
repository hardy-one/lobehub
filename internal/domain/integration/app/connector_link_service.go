package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// ConnectorLinkServiceOption customizes a ConnectorLinkService.
type ConnectorLinkServiceOption func(*ConnectorLinkService)

// WithConnectorLinkClock overrides the clock used for link creation and expiry.
func WithConnectorLinkClock(now func() time.Time) ConnectorLinkServiceOption {
	return func(s *ConnectorLinkService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithConnectorLinkSecretCipher wires the keyvault port used to read and write
// encrypted OAuth accounts.
func WithConnectorLinkSecretCipher(
	cipher integration.SecretCipher,
) ConnectorLinkServiceOption {
	return func(s *ConnectorLinkService) {
		s.cipher = cipher
	}
}

// ConnectorOAuthCredentialsInput is the writable OAuth2 token payload.
type ConnectorOAuthCredentialsInput struct {
	AccessToken             string
	RefreshToken            *string
	ClientSecret            *string
	RegistrationAccessToken *string
	ExpiresAt               *int64
	Scope                   *string
	RefreshState            map[string]any
}

func (c ConnectorOAuthCredentialsInput) toMap() map[string]any {
	credentials := map[string]any{
		"type":        "oauth2",
		"accessToken": c.AccessToken,
	}
	if c.RefreshToken != nil {
		credentials["refreshToken"] = *c.RefreshToken
	}
	if c.ClientSecret != nil {
		credentials["clientSecret"] = *c.ClientSecret
	}
	if c.RegistrationAccessToken != nil {
		credentials["registrationAccessToken"] = *c.RegistrationAccessToken
	}
	if c.ExpiresAt != nil {
		credentials["expiresAt"] = *c.ExpiresAt
	}
	if c.Scope != nil {
		credentials["scope"] = *c.Scope
	}
	if c.RefreshState != nil {
		credentials["refreshState"] = c.RefreshState
	}
	return credentials
}

// ConnectorAuthorizationInput is one completed OAuth authorization exchange.
type ConnectorAuthorizationInput struct {
	Target            store.ConnectorLinkTargetMode
	TargetLinkID      string
	ExternalAccountID *string
	Profile           map[string]any
	Credentials       ConnectorOAuthCredentialsInput
}

// ConnectorLinkService implements the OAuth account lifecycle over the
// connector row's encrypted credentials column.
type ConnectorLinkService struct {
	db      *sql.DB
	members *store.MembershipStore
	cipher  integration.SecretCipher
	now     func() time.Time
}

// NewConnectorLinkService creates the connector OAuth account service.
func NewConnectorLinkService(
	db *sql.DB,
	opts ...ConnectorLinkServiceOption,
) *ConnectorLinkService {
	s := &ConnectorLinkService{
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

func (s *ConnectorLinkService) requireCipher() error {
	if s.cipher == nil {
		return failedPrecondition("secure secret storage is unavailable")
	}
	return nil
}

func (s *ConnectorLinkService) linkStore(actor Actor) *store.ConnectorLinkStore {
	return store.NewConnectorLinkStore(s.db, store.ConnectorLinkStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Cipher:      s.cipher,
		Clock:       s.now,
	})
}

// IsLinkExpired reports whether link's access token is expired as of now.
func (s *ConnectorLinkService) IsLinkExpired(link *store.ConnectorLinkRecord) bool {
	if link == nil || link.TokenExpiresAt == nil {
		return false
	}
	return !link.TokenExpiresAt.After(s.now())
}

// ListConnectorLinks returns every OAuth account of one visible connector.
func (s *ConnectorLinkService) ListConnectorLinks(
	ctx context.Context,
	actor Actor,
	connectorID string,
) ([]*store.ConnectorLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	connector, err := loadVisibleConnector(ctx, s.db, normalized, connectorID)
	if err != nil {
		return nil, err
	}
	items, err := s.linkStore(normalized).ListByConnectorIDs(ctx, []string{connector.ID})
	if err != nil {
		return nil, mapStoreError("list connector links", err)
	}
	return items, nil
}

// GetConnectorLink returns one OAuth account of one visible connector.
func (s *ConnectorLinkService) GetConnectorLink(
	ctx context.Context,
	actor Actor,
	connectorID, linkID string,
) (*store.ConnectorLinkRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	connector, err := loadVisibleConnector(ctx, s.db, normalized, connectorID)
	if err != nil {
		return nil, err
	}
	link, err := s.linkStore(normalized).FindByID(ctx, connector.ID, linkID)
	if err != nil {
		return nil, mapStoreError("get connector link", err)
	}
	return link, nil
}

// ApplyConnectorAuthorization stores one completed OAuth authorization.
func (s *ConnectorLinkService) ApplyConnectorAuthorization(
	ctx context.Context,
	actor Actor,
	connectorID string,
	input ConnectorAuthorizationInput,
) (*store.ConnectorLinkAuthorizationResult, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return nil, err
	}
	credentials := input.Credentials.toMap()
	if err := core.ValidateConnectorOAuthCredentials(credentials); err != nil {
		return nil, validationError(err)
	}
	target := input.Target
	if target == "" {
		target = store.ConnectorLinkTargetNew
	}
	result, err := s.linkStore(normalized).ApplyAuthorization(ctx, connector.ID, store.ApplyConnectorAuthorizationInput{
		AuthorizerID:      normalized.UserID,
		Target:            target,
		TargetLinkID:      input.TargetLinkID,
		Credentials:       credentials,
		ExternalAccountID: input.ExternalAccountID,
		Profile:           input.Profile,
	})
	if err != nil {
		return nil, mapStoreError("apply connector authorization", err)
	}
	return result, nil
}

// UpdateConnectorLinkCredentials replaces one account's tokens.
func (s *ConnectorLinkService) UpdateConnectorLinkCredentials(
	ctx context.Context,
	actor Actor,
	connectorID, linkID string,
	credentials ConnectorOAuthCredentialsInput,
	status *string,
) (*store.ConnectorLinkRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return nil, err
	}
	credentialsMap := credentials.toMap()
	if err := core.ValidateConnectorOAuthCredentials(credentialsMap); err != nil {
		return nil, validationError(err)
	}
	if status != nil {
		if err := core.ValidateConnectorLinkStatus(*status); err != nil {
			return nil, validationError(err)
		}
	}
	link, found, err := s.linkStore(normalized).UpdateCredentials(
		ctx, connector.ID, linkID, credentialsMap, status,
	)
	if err != nil {
		return nil, mapStoreError("update connector link credentials", err)
	}
	if !found {
		return nil, notFound("connector account not found")
	}
	return link, nil
}

// UpdateConnectorLinkStatus updates one account's connection status.
func (s *ConnectorLinkService) UpdateConnectorLinkStatus(
	ctx context.Context,
	actor Actor,
	connectorID, linkID, status string,
) (*store.ConnectorLinkRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorLinkStatus(status); err != nil {
		return nil, validationError(err)
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return nil, err
	}
	link, found, err := s.linkStore(normalized).UpdateStatus(ctx, connector.ID, linkID, status)
	if err != nil {
		return nil, mapStoreError("update connector link status", err)
	}
	if !found {
		return nil, notFound("connector account not found")
	}
	return link, nil
}

// RenameConnectorLink renames one OAuth account.
func (s *ConnectorLinkService) RenameConnectorLink(
	ctx context.Context,
	actor Actor,
	connectorID, linkID, name string,
) (*store.ConnectorLinkRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCipher(); err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorLinkName(name); err != nil {
		return nil, validationError(err)
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return nil, err
	}
	link, err := s.linkStore(normalized).Rename(ctx, connector.ID, linkID, name)
	if err != nil {
		return nil, mapStoreError("rename connector link", err)
	}
	return link, nil
}

// RemoveConnectorLink removes one OAuth account.
func (s *ConnectorLinkService) RemoveConnectorLink(
	ctx context.Context,
	actor Actor,
	connectorID, linkID string,
) (int, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, err
	}
	if err := s.requireCipher(); err != nil {
		return 0, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return 0, err
	}
	remaining, removed, err := s.linkStore(normalized).Remove(ctx, connector.ID, linkID)
	if err != nil {
		return 0, mapStoreError("remove connector link", err)
	}
	if !removed {
		return 0, notFound("connector account not found")
	}
	return remaining, nil
}

// RevokeConnectorOAuth removes every OAuth account of one connector.
func (s *ConnectorLinkService) RevokeConnectorOAuth(
	ctx context.Context,
	actor Actor,
	connectorID string,
) (int, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, err
	}
	if err := s.requireCipher(); err != nil {
		return 0, err
	}
	connector, err := loadMaintainableConnector(ctx, s.db, normalized, access, connectorID)
	if err != nil {
		return 0, err
	}
	removed, err := s.linkStore(normalized).RemoveAll(ctx, connector.ID)
	if err != nil {
		return 0, mapStoreError("revoke connector OAuth", err)
	}
	return removed, nil
}
