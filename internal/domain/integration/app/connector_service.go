package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// ConnectorServiceOption customizes a ConnectorService.
type ConnectorServiceOption func(*ConnectorService)

// WithConnectorClock overrides the clock used for persisted timestamps.
func WithConnectorClock(now func() time.Time) ConnectorServiceOption {
	return func(s *ConnectorService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithConnectorSecretCipher wires the keyvault port used to encrypt
// credentials. Without it, metadata-only connectors work but create/update
// with credentials returns FailedPrecondition.
func WithConnectorSecretCipher(cipher integration.SecretCipher) ConnectorServiceOption {
	return func(s *ConnectorService) {
		s.cipher = cipher
	}
}

// ConnectorCredentials is the non-OAuth credential input accepted on
// create/update. It serialises to canonical JSON matching the baseline
// ConnectorCredentials shape before encryption.
type ConnectorCredentials struct {
	Type    string
	Token   string
	APIKey  string
	Headers map[string]string
}

func (c *ConnectorCredentials) canonicalJSON() (string, error) {
	if c == nil {
		return "", errors.New("credentials are required")
	}
	switch c.Type {
	case "bearer":
		if strings.TrimSpace(c.Token) == "" {
			return "", errors.New("token is required")
		}
		raw, err := json.Marshal(struct {
			Type  string `json:"type"`
			Token string `json:"token"`
		}{Type: "bearer", Token: c.Token})
		return string(raw), err
	case "apikey":
		if strings.TrimSpace(c.APIKey) == "" {
			return "", errors.New("apiKey is required")
		}
		raw, err := json.Marshal(struct {
			Type   string `json:"type"`
			APIKey string `json:"apiKey"`
		}{Type: "apikey", APIKey: c.APIKey})
		return string(raw), err
	case "header":
		if len(c.Headers) == 0 {
			return "", errors.New("headers must contain at least one entry")
		}
		for key := range c.Headers {
			if strings.TrimSpace(key) == "" {
				return "", errors.New("header names must not be empty")
			}
		}
		raw, err := json.Marshal(struct {
			Type    string            `json:"type"`
			Headers map[string]string `json:"headers"`
		}{Type: "header", Headers: c.Headers})
		return string(raw), err
	default:
		return "", errors.New("credentials type must be bearer, apikey or header")
	}
}

// CreateConnectorInput is the application input for connector creation.
type CreateConnectorInput struct {
	Identifier        string
	Name              string
	SourceType        string
	MCPServerURL      *string
	MCPConnectionType *string
	MCPStdioConfig    map[string]any
	OIDCConfig        map[string]any
	Credentials       *ConnectorCredentials
	Metadata          map[string]any
	Visibility        string
	IsEnabled         *bool
}

// UpdateConnectorInput is the partial update accepted by UpdateConnector.
type UpdateConnectorInput struct {
	Name              store.Optional[string]
	MCPServerURL      store.Optional[*string]
	MCPConnectionType store.Optional[*string]
	MCPStdioConfig    store.Optional[map[string]any]
	OIDCConfig        store.Optional[map[string]any]
	Credentials       *ConnectorCredentials
	ClearCredentials  bool
	IsEnabled         store.Optional[bool]
	Metadata          store.Optional[map[string]any]
	Visibility        store.Optional[string]
	Status            store.Optional[string]
}

// CreateConnectorResult reports the stored connector and whether it was newly
// inserted (false means an existing base row was updated idempotently).
type CreateConnectorResult struct {
	Connector *store.ConnectorRecord
	Created   bool
}

// ConnectorService implements connector application rules over ConnectorStore.
type ConnectorService struct {
	db      *sql.DB
	members *store.MembershipStore
	cipher  integration.SecretCipher
	now     func() time.Time
}

// NewConnectorService creates the connector application service.
func NewConnectorService(db *sql.DB, opts ...ConnectorServiceOption) *ConnectorService {
	s := &ConnectorService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *ConnectorService) connectorPolicy(
	ctx context.Context,
	actor Actor,
	access scopeAccess,
) (string, error) {
	return connectorMemberPolicy(ctx, s.db, actor, access)
}

func (s *ConnectorService) connectorStore(actor Actor) *store.ConnectorStore {
	return store.NewConnectorStore(s.db, store.ConnectorStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *ConnectorService) encryptCredentials(
	creds *ConnectorCredentials,
) (*string, error) {
	if creds == nil {
		return nil, nil
	}
	raw, err := creds.canonicalJSON()
	if err != nil {
		return nil, badRequest(err.Error())
	}
	if s.cipher == nil {
		return nil, failedPrecondition("secure credential storage is unavailable")
	}
	encrypted, err := s.cipher.Encrypt(raw)
	if err != nil {
		return nil, internalError("encrypt connector credentials", err)
	}
	return &encrypted, nil
}

func validateConnectorCreate(input CreateConnectorInput) (string, error) {
	if err := core.ValidateConnectorIdentifier(input.Identifier); err != nil {
		return "", validationError(err)
	}
	if err := core.ValidateConnectorName(input.Name); err != nil {
		return "", validationError(err)
	}
	if err := core.ValidateConnectorSourceType(input.SourceType); err != nil {
		return "", validationError(err)
	}
	if input.MCPServerURL != nil {
		if err := core.ValidateConnectorMCPURL(*input.MCPServerURL); err != nil {
			return "", validationError(err)
		}
	}
	if input.MCPConnectionType != nil {
		if err := core.ValidateConnectorMCPConnectionType(*input.MCPConnectionType); err != nil {
			return "", validationError(err)
		}
	}
	if input.Visibility != "" {
		if err := core.ValidateConnectorVisibility(input.Visibility); err != nil {
			return "", validationError(err)
		}
	}
	visibility := core.ConnectorVisibilityPublic
	if input.Visibility == core.ConnectorVisibilityPrivate {
		visibility = core.ConnectorVisibilityPrivate
	}
	return visibility, nil
}

// CreateConnector creates a base connector or idempotently updates the
// existing base connector with the same identifier and visibility.
func (s *ConnectorService) CreateConnector(
	ctx context.Context,
	actor Actor,
	input CreateConnectorInput,
) (*CreateConnectorResult, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	requestedVisibility, err := validateConnectorCreate(input)
	if err != nil {
		return nil, err
	}
	visibility := requestedVisibility
	if !access.workspace {
		visibility = core.ConnectorVisibilityPublic
	}
	enabled := true
	if input.IsEnabled != nil {
		enabled = *input.IsEnabled
	}
	ciphertext, err := s.encryptCredentials(input.Credentials)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	var visibilityFilter *string
	if access.workspace {
		visibilityFilter = &visibility
	}
	existing, findErr := connStore.FindBaseByIdentifier(ctx, input.Identifier, visibilityFilter, "")
	switch {
	case findErr == nil:
		if !core.CanMaintainConnectorWithPolicy(access.role, normalized.UserID, existing.UserID, existing.Visibility, policy) {
			return nil, forbidden("only the creator or a workspace owner/admin can modify this connector")
		}
		sensitive := input.Credentials != nil || input.MCPServerURL != nil ||
			input.MCPConnectionType != nil || input.MCPStdioConfig != nil || input.OIDCConfig != nil
		if access.workspace && sensitive &&
			!core.CanManageConnectorCredentialsWithPolicy(access.role, normalized.UserID, existing.UserID, existing.Visibility, policy) {
			return nil, forbidden("only the creator or a workspace owner can change connector credentials or endpoints")
		}
		update := store.ConnectorUpdate{
			Name:                  store.SetOptional(input.Name),
			MCPServerURL:          store.SetOptional(input.MCPServerURL),
			MCPConnectionType:     store.SetOptional(input.MCPConnectionType),
			MCPStdioConfig:        store.SetOptional(input.MCPStdioConfig),
			OIDCConfig:            store.SetOptional(input.OIDCConfig),
			CredentialsCiphertext: store.SetOptional(ciphertext),
			Metadata:              store.SetOptional(input.Metadata),
			IsEnabled:             store.SetOptional(enabled),
			Status:                store.SetOptional(core.ConnectorStatusDisconnected),
		}
		rec, err := connStore.Update(ctx, existing.ID, update)
		if errors.Is(err, store.ErrNotFound) {
			return nil, conflict("connector changed, try again")
		}
		if err != nil {
			return nil, mapStoreError("update existing connector", err)
		}
		return &CreateConnectorResult{Connector: rec, Created: false}, nil
	case errors.Is(findErr, store.ErrNotFound):
		if access.workspace && visibility != core.ConnectorVisibilityPrivate &&
			!core.CanManageWorkspaceConnectors(access.role, policy) {
			return nil, forbidden("Only workspace owners and admins can change connectors in this workspace")
		}
		rec, err := connStore.Create(ctx, store.CreateConnectorInput{
			Identifier:            input.Identifier,
			Name:                  input.Name,
			SourceType:            input.SourceType,
			MCPServerURL:          input.MCPServerURL,
			MCPConnectionType:     input.MCPConnectionType,
			MCPStdioConfig:        input.MCPStdioConfig,
			Status:                core.ConnectorStatusDisconnected,
			IsEnabled:             enabled,
			OIDCConfig:            input.OIDCConfig,
			CredentialsCiphertext: ciphertext,
			Metadata:              input.Metadata,
			Visibility:            visibility,
		})
		if err != nil {
			return nil, mapStoreError("create connector", err)
		}
		return &CreateConnectorResult{Connector: rec, Created: true}, nil
	default:
		return nil, mapStoreError("find connector by identifier", findErr)
	}
}

// GetConnector returns one visible base connector.
func (s *ConnectorService) GetConnector(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.ConnectorRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.connectorStore(normalized).GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	return rec, nil
}

// ListConnectors lists visible base connectors in caller scope.
func (s *ConnectorService) ListConnectors(
	ctx context.Context,
	actor Actor,
) ([]*store.ConnectorRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	items, err := s.connectorStore(normalized).List(ctx)
	if err != nil {
		return nil, mapStoreError("list connectors", err)
	}
	return items, nil
}

// UpdateConnector patches one visible base connector.
func (s *ConnectorService) UpdateConnector(
	ctx context.Context,
	actor Actor,
	id string,
	input UpdateConnectorInput,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	target, err := connStore.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	if !core.CanMaintainConnectorWithPolicy(access.role, normalized.UserID, target.UserID, target.Visibility, policy) {
		return nil, forbidden("only the creator or a workspace owner/admin can modify this connector")
	}
	sensitive := input.Credentials != nil || input.ClearCredentials || input.MCPServerURL.Set ||
		input.MCPConnectionType.Set || input.MCPStdioConfig.Set || input.OIDCConfig.Set
	if access.workspace && sensitive &&
		!core.CanManageConnectorCredentialsWithPolicy(access.role, normalized.UserID, target.UserID, target.Visibility, policy) {
		return nil, forbidden("only the creator or a workspace owner can change connector credentials or endpoints")
	}

	if input.Name.Set {
		if utf8.RuneCountInString(strings.TrimSpace(input.Name.Value)) == 0 {
			return nil, badRequest("name is required")
		}
		if err := core.ValidateConnectorName(input.Name.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.MCPServerURL.Set && input.MCPServerURL.Value != nil {
		if err := core.ValidateConnectorMCPURL(*input.MCPServerURL.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.MCPConnectionType.Set && input.MCPConnectionType.Value != nil {
		if err := core.ValidateConnectorMCPConnectionType(*input.MCPConnectionType.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.Status.Set {
		if err := core.ValidateConnectorStatus(input.Status.Value); err != nil {
			return nil, validationError(err)
		}
	}

	patch := store.ConnectorUpdate{
		Name:              input.Name,
		MCPServerURL:      input.MCPServerURL,
		MCPConnectionType: input.MCPConnectionType,
		MCPStdioConfig:    input.MCPStdioConfig,
		OIDCConfig:        input.OIDCConfig,
		IsEnabled:         input.IsEnabled,
		Metadata:          input.Metadata,
		Status:            input.Status,
	}

	if input.Visibility.Set {
		if err := core.ValidateConnectorVisibility(input.Visibility.Value); err != nil {
			return nil, validationError(err)
		}
		if access.workspace && input.Visibility.Value != target.Visibility {
			if !core.CanChangeConnectorVisibilityWithPolicy(access.role, normalized.UserID, target.UserID, input.Visibility.Value, policy) {
				return nil, forbidden("only the member who added this connector can change who it is shared with")
			}
			requested := input.Visibility.Value
			clash, err := connStore.FindBaseByIdentifier(ctx, target.Identifier, &requested, target.ID)
			if err == nil && clash != nil {
				if requested == core.ConnectorVisibilityPublic {
					return nil, conflict("the workspace already shares this connector identifier")
				}
				return nil, conflict("you already have a private connector with this identifier")
			}
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, mapStoreError("check connector visibility conflict", err)
			}
			patch.Visibility = input.Visibility
		} else if access.workspace {
			patch.Visibility = store.Optional[string]{}
		} else {
			patch.Visibility = store.Optional[string]{}
		}
	}

	if input.ClearCredentials {
		patch.CredentialsCiphertext = store.ClearOptional[*string]()
		patch.TokenExpiresAt = store.ClearOptional[*time.Time]()
	} else if input.Credentials != nil {
		ciphertext, err := s.encryptCredentials(input.Credentials)
		if err != nil {
			return nil, err
		}
		patch.CredentialsCiphertext = store.SetOptional(ciphertext)
	}
	if input.OIDCConfig.Set && !input.Status.Set {
		patch.Status = store.SetOptional(core.ConnectorStatusDisconnected)
	}

	rec, err := connStore.Update(ctx, id, patch)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("update connector", err)
	}
	return rec, nil
}

// UpdateConnectorStatus updates the connection status of one visible
// connector.
func (s *ConnectorService) UpdateConnectorStatus(
	ctx context.Context,
	actor Actor,
	id, status string,
) (*store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateConnectorStatus(status); err != nil {
		return nil, validationError(err)
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return nil, err
	}
	connStore := s.connectorStore(normalized)
	target, err := connStore.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	if !core.CanMaintainConnectorWithPolicy(access.role, normalized.UserID, target.UserID, target.Visibility, policy) {
		return nil, forbidden("only the creator or a workspace owner/admin can modify this connector")
	}
	rec, err := connStore.UpdateStatus(ctx, id, status)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("update connector status", err)
	}
	return rec, nil
}

// DeleteConnector deletes one visible base connector. Missing or out-of-scope
// ids report deleted=false without error, matching the baseline idempotent
// connector.delete.
func (s *ConnectorService) DeleteConnector(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	policy, err := s.connectorPolicy(ctx, normalized, access)
	if err != nil {
		return false, err
	}
	connStore := s.connectorStore(normalized)
	target, err := connStore.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mapStoreError("get connector", err)
	}
	if !core.CanMaintainConnectorWithPolicy(access.role, normalized.UserID, target.UserID, target.Visibility, policy) {
		return false, forbidden("only the creator or a workspace owner/admin can delete this connector")
	}
	if err := connStore.Delete(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, mapStoreError("delete connector", err)
	}
	return true, nil
}
