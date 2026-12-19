package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const (
	// APIKeyFullAccessScope mirrors API_KEY_FULL_ACCESS_SCOPE.
	APIKeyFullAccessScope = "*"
	// AgentInboxScopePrefix mirrors AGENT_INBOX_SCOPE_PREFIX.
	AgentInboxScopePrefix = "agent-inbox:"
	// AgentInboxKeyDefaultDays mirrors AGENT_INBOX_KEY_DEFAULT_DAYS.
	AgentInboxKeyDefaultDays = 30
	// AgentInboxKeyMaxDays mirrors AGENT_INBOX_KEY_MAX_DAYS.
	AgentInboxKeyMaxDays = 365
)

// apiKeyScopeCatalog mirrors API_KEY_SCOPES in
// packages/const/src/apiKeyScope.ts (excluding the internal scopes that
// isValidApiKeyScope rejects).
var apiKeyScopeCatalog = map[string]struct{}{
	"*":                      {},
	"agent:read":             {},
	"agent:write":            {},
	"agent:credential:write": {},
	"agent:transfer":         {},
	"eval:read":              {},
	"eval:write":             {},
	"chat:read":              {},
	"chat:write":             {},
	"model:invoke":           {},
	"model:read":             {},
	"model:write":            {},
	"file:read":              {},
	"file:write":             {},
	"knowledge:read":         {},
	"knowledge:write":        {},
	"generation:read":        {},
	"generation:write":       {},
	"project:read":           {},
	"project:write":          {},
	"widget:read":            {},
	"widget:write":           {},
	"widget:publish":         {},
	"dashboard:read":         {},
	"dashboard:write":        {},
	"artifact:publish":       {},
	"document:read":          {},
	"document:write":         {},
	"mcp:read":               {},
	"mcp:write":              {},
	"tool:invoke":            {},
	"oauth_app:read":         {},
	"oauth_app:write":        {},
	"trash:read":             {},
	"trash:write":            {},
	"share:read":             {},
	"share:write":            {},
	"usage:read":             {},
	"workspace:read":         {},
	"workspace:write":        {},
	"user:read":              {},
	"user:write":             {},
	"run:read":               {},
	"run:write":              {},
	"device:read":            {},
	"device:operate":         {},
	"bot:read":               {},
	"bot:write":              {},
}

// apiKeyExplicitScopes mirrors API_KEY_EXPLICIT_SCOPES: full access never
// implies these and an issuing API key must already hold one to grant it.
var apiKeyExplicitScopes = map[string]struct{}{
	"device:operate": {},
}

// IsValidAPIKeyScope reports whether scope belongs to the issuable catalog.
func IsValidAPIKeyScope(scope string) bool {
	_, ok := apiKeyScopeCatalog[scope]
	return ok
}

// IsExplicitAPIKeyScope reports whether scope requires explicit naming.
func IsExplicitAPIKeyScope(scope string) bool {
	_, ok := apiKeyExplicitScopes[scope]
	return ok
}

// NormalizeAPIKeyScopes mirrors normalizeApiKeyScopes: full access collapses to
// ['*'] but keeps explicit scopes listed beside it. Empty input means full
// access (SQL NULL) for this service.
func NormalizeAPIKeyScopes(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	for _, scope := range requested {
		if !IsValidAPIKeyScope(scope) {
			return nil, badRequest(fmt.Sprintf("Unknown API key scope: %s", scope))
		}
	}
	hasFullAccess := false
	for _, scope := range requested {
		if scope == APIKeyFullAccessScope {
			hasFullAccess = true
			break
		}
	}
	if !hasFullAccess {
		out := make([]string, len(requested))
		copy(out, requested)
		return out, nil
	}
	out := []string{APIKeyFullAccessScope}
	for _, scope := range requested {
		if IsExplicitAPIKeyScope(scope) {
			out = append(out, scope)
		}
	}
	return out, nil
}

// IsFullAccessAPIKeyScopes mirrors isFullAccessApiKey: nil and ['*'] mean full
// access; an empty non-nil slice is a restricted key with no scopes.
func IsFullAccessAPIKeyScopes(scopes []string) bool {
	if scopes == nil {
		return true
	}
	for _, scope := range scopes {
		if scope == APIKeyFullAccessScope {
			return true
		}
	}
	return false
}

// APIKeyActor is the verified caller facts consumed by ApiKeyService. It is
// derived exclusively from kernel.ActorContext in the API adapter.
type APIKeyActor struct {
	UserID        string
	WorkspaceID   string
	PrincipalType kernel.AuthPrincipalType
	APIKeyScopes  []string
}

func (a APIKeyActor) isAPIKey() bool {
	return a.PrincipalType == kernel.PrincipalAPIKey
}

// APIKeyService is the app layer for the identity API key lifecycle. It owns
// actor/scope rules (API key callers must be full-access; explicit scope grants
// are restricted to what the issuing key holds), scope catalog
// validation/normalization, creator-only updates and agent-inbox key rules.
type APIKeyService struct {
	db          *sql.DB
	now         func() time.Time
	prefix      string
	hashSecrets *store.HashSecrets
	gateKeeper  *crypto.KeyVaultsGateKeeper
	keyGen      func() (string, error)
	idGen       func() (string, error)
}

// APIKeyServiceOption configures an APIKeyService.
type APIKeyServiceOption func(*APIKeyService)

// WithAPIKeyClock overrides the service/store clock.
func WithAPIKeyClock(now func() time.Time) APIKeyServiceOption {
	return func(s *APIKeyService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithAPIKeyPrefix overrides the API key prefix.
func WithAPIKeyPrefix(prefix string) APIKeyServiceOption {
	return func(s *APIKeyService) {
		if prefix != "" {
			s.prefix = prefix
		}
	}
}

// WithAPIKeyHashSecrets injects HMAC hash secrets instead of reading env.
func WithAPIKeyHashSecrets(active, fallback string) APIKeyServiceOption {
	return func(s *APIKeyService) {
		s.hashSecrets = &store.HashSecrets{Active: active, Fallback: fallback}
	}
}

// WithAPIKeyGateKeeper injects the KeyVaults encryption gatekeeper.
func WithAPIKeyGateKeeper(gateKeeper *crypto.KeyVaultsGateKeeper) APIKeyServiceOption {
	return func(s *APIKeyService) {
		s.gateKeeper = gateKeeper
	}
}

// WithAPIKeyKeyGenerator injects a plaintext key generator (tests).
func WithAPIKeyKeyGenerator(fn func() (string, error)) APIKeyServiceOption {
	return func(s *APIKeyService) {
		s.keyGen = fn
	}
}

// WithAPIKeyIDGenerator injects an id generator (tests).
func WithAPIKeyIDGenerator(fn func() (string, error)) APIKeyServiceOption {
	return func(s *APIKeyService) {
		s.idGen = fn
	}
}

// NewAPIKeyService creates the service over db.
func NewAPIKeyService(db *sql.DB, opts ...APIKeyServiceOption) *APIKeyService {
	s := &APIKeyService{db: db, now: time.Now, prefix: store.APIKeyPrefix}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *APIKeyService) authorizeActor(actor APIKeyActor) error {
	if strings.TrimSpace(actor.UserID) == "" {
		return unauthenticated("authentication required")
	}
	switch actor.PrincipalType {
	case kernel.PrincipalBrowserSession, kernel.PrincipalOIDC, kernel.PrincipalAPIKey,
		kernel.PrincipalInternal:
	default:
		return unauthenticated("authentication required")
	}
	if actor.isAPIKey() && !IsFullAccessAPIKeyScopes(actor.APIKeyScopes) {
		return forbidden("API keys cannot manage API keys")
	}
	return nil
}

func checkExplicitScopesBeyondIssuer(actor APIKeyActor, requested []string) error {
	if !actor.isAPIKey() {
		return nil
	}
	held := make(map[string]struct{}, len(actor.APIKeyScopes))
	for _, scope := range actor.APIKeyScopes {
		held[scope] = struct{}{}
	}
	beyond := make([]string, 0)
	for _, scope := range requested {
		if IsExplicitAPIKeyScope(scope) {
			if _, ok := held[scope]; !ok {
				beyond = append(beyond, scope)
			}
		}
	}
	if len(beyond) > 0 {
		return forbidden("An API key cannot grant a scope it does not hold: " + strings.Join(beyond, ", "))
	}
	return nil
}

func mapAPIKeyStoreError(operation string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrInvalidAPIKeyArgument):
		return badRequest(err.Error())
	case errors.Is(err, store.ErrEmptyAPIKeyUpdate):
		return badRequest("value must contain at least one field")
	case errors.Is(err, store.ErrMissingKeyVaultsSecret):
		return internalError(operation, err)
	default:
		return internalError(operation, err)
	}
}

func (s *APIKeyService) storeFor(ctx context.Context, actor APIKeyActor) (*store.APIKeyStore, error) {
	if s == nil {
		return nil, internalError("api key service", errors.New("nil service"))
	}
	var workspaceID *string
	if trimmed := strings.TrimSpace(actor.WorkspaceID); trimmed != "" {
		workspaceID = &trimmed
	}
	opts := store.APIKeyStoreOptions{
		UserID:       actor.UserID,
		WorkspaceID:  workspaceID,
		Clock:        s.now,
		Prefix:       s.prefix,
		HashSecrets:  s.hashSecrets,
		GateKeeper:   s.gateKeeper,
		KeyGenerator: s.keyGen,
		IDGenerator:  s.idGen,
	}
	if workspaceID != nil && s.db != nil {
		admin, err := store.HasWorkspaceAdminAccess(ctx, s.db, actor.UserID, *workspaceID)
		if err != nil {
			return nil, internalError("resolve workspace api key admin access", err)
		}
		opts.CanManageAll = admin
	}
	return store.NewAPIKeyStore(s.db, opts), nil
}

// CreateAPIKeyInput is the CreateApiKey input.
type CreateAPIKeyInput struct {
	Name      string
	ExpiresAt *time.Time
	Scopes    []string
}

// UpdateAPIKeyInput is the UpdateApiKey patch. ExpiresAtSet/ScopesSet encode
// presence; a set nil expires clears it and a set empty scopes clears to SQL
// NULL full access.
type UpdateAPIKeyInput struct {
	Name         *string
	Enabled      *bool
	ExpiresAtSet bool
	ExpiresAt    *time.Time
	ScopesSet    bool
	Scopes       []string
}

// InboxKeyResult is the plaintext-once agent inbox key response.
type InboxKeyResult struct {
	ID        string
	Name      string
	Key       string
	ExpiresAt *time.Time
}

// CreateAPIKey issues a key in actor scope and returns the plaintext once.
func (s *APIKeyService) CreateAPIKey(ctx context.Context, actor APIKeyActor, input CreateAPIKeyInput) (*store.CreatedAPIKey, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	name := input.Name
	if strings.TrimSpace(name) == "" {
		return nil, badRequest("name is required")
	}
	if len(name) > 256 {
		return nil, badRequest("name must be at most 256 characters")
	}
	if err := checkExplicitScopesBeyondIssuer(actor, input.Scopes); err != nil {
		return nil, err
	}
	normalized, err := NormalizeAPIKeyScopes(input.Scopes)
	if err != nil {
		return nil, err
	}
	var scopesPtr *[]string
	if normalized != nil {
		copied := append([]string(nil), normalized...)
		scopesPtr = &copied
	}
	var expiresAt *time.Time
	if input.ExpiresAt != nil {
		utc := input.ExpiresAt.UTC()
		expiresAt = &utc
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	created, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{
		Name:      name,
		ExpiresAt: expiresAt,
		Scopes:    scopesPtr,
	})
	if err != nil {
		return nil, mapAPIKeyStoreError("create api key", err)
	}
	return created, nil
}

// ListAPIKeys returns visible metadata rows.
func (s *APIKeyService) ListAPIKeys(ctx context.Context, actor APIKeyActor) ([]store.APIKeyRecord, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := apiKeys.List(ctx)
	if err != nil {
		return nil, mapAPIKeyStoreError("list api keys", err)
	}
	return rows, nil
}

// GetAPIKeyByKey looks up a visible key by plaintext value.
func (s *APIKeyService) GetAPIKeyByKey(ctx context.Context, actor APIKeyActor, key string) (*store.APIKeyRecord, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	if key == "" {
		return nil, badRequest("key is required")
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	rec, err := apiKeys.FindByKey(ctx, key)
	if err != nil {
		return nil, mapAPIKeyStoreError("find api key by key", err)
	}
	if rec == nil {
		return nil, notFoundMessage("API key not found")
	}
	return rec, nil
}

// GetAPIKeyByID returns one visible key by id.
func (s *APIKeyService) GetAPIKeyByID(ctx context.Context, actor APIKeyActor, id string) (*store.APIKeyRecord, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	rec, err := apiKeys.FindByID(ctx, id)
	if err != nil {
		return nil, mapAPIKeyStoreError("find api key by id", err)
	}
	if rec == nil {
		return nil, notFoundMessage("API key not found")
	}
	return rec, nil
}

// UpdateAPIKey applies a creator-only partial update.
func (s *APIKeyService) UpdateAPIKey(ctx context.Context, actor APIKeyActor, id string, input UpdateAPIKeyInput) (*store.APIKeyRecord, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, badRequest("id is required")
	}
	patch := store.UpdateAPIKeyParams{}
	if input.Name == nil && input.Enabled == nil && !input.ExpiresAtSet && !input.ScopesSet {
		return nil, badRequest("value must contain at least one field")
	}
	if input.Name != nil {
		if strings.TrimSpace(*input.Name) == "" {
			return nil, badRequest("name must not be empty")
		}
		if len(*input.Name) > 256 {
			return nil, badRequest("name must be at most 256 characters")
		}
		copied := *input.Name
		patch.Name = &copied
	}
	if input.Enabled != nil {
		copied := *input.Enabled
		patch.Enabled = &copied
	}
	if input.ExpiresAtSet {
		if input.ExpiresAt == nil {
			patch.ExpiresAt = store.SetOptional[*time.Time](nil)
		} else {
			utc := input.ExpiresAt.UTC()
			patch.ExpiresAt = store.SetOptional(&utc)
		}
	}
	if input.ScopesSet {
		if len(input.Scopes) == 0 {
			patch.Scopes = store.SetOptional[*[]string](nil)
		} else {
			if err := checkExplicitScopesBeyondIssuer(actor, input.Scopes); err != nil {
				return nil, err
			}
			normalized, err := NormalizeAPIKeyScopes(input.Scopes)
			if err != nil {
				return nil, err
			}
			copied := append([]string(nil), normalized...)
			patch.Scopes = store.SetOptional(&copied)
		}
	}

	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	existing, err := apiKeys.FindByID(ctx, id)
	if err != nil {
		return nil, mapAPIKeyStoreError("find api key by id", err)
	}
	if existing == nil {
		return nil, notFoundMessage("API key not found")
	}
	if existing.UserID != actor.UserID {
		return nil, forbidden("Only the API Key creator can edit this key")
	}
	updated, err := apiKeys.Update(ctx, id, patch)
	if err != nil {
		return nil, mapAPIKeyStoreError("update api key", err)
	}
	if updated == nil {
		return nil, notFoundMessage("API key not found")
	}
	return updated, nil
}

// DeleteAPIKey permanently removes one visible key.
func (s *APIKeyService) DeleteAPIKey(ctx context.Context, actor APIKeyActor, id string) (bool, error) {
	if err := s.authorizeActor(actor); err != nil {
		return false, err
	}
	if strings.TrimSpace(id) == "" {
		return false, badRequest("id is required")
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return false, err
	}
	affected, err := apiKeys.Delete(ctx, id)
	if err != nil {
		return false, mapAPIKeyStoreError("delete api key", err)
	}
	return affected > 0, nil
}

// DeleteAllAPIKeys removes every key owned by the actor in actor scope.
func (s *APIKeyService) DeleteAllAPIKeys(ctx context.Context, actor APIKeyActor) ([]store.DeletedAPIKey, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	items, err := apiKeys.DeleteAll(ctx)
	if err != nil {
		return nil, mapAPIKeyStoreError("delete all api keys", err)
	}
	return items, nil
}

// ValidateAPIKey reports whether key is visible in actor scope, enabled and
// not expired.
func (s *APIKeyService) ValidateAPIKey(ctx context.Context, actor APIKeyActor, key string) (bool, error) {
	if err := s.authorizeActor(actor); err != nil {
		return false, err
	}
	if key == "" {
		return false, badRequest("key is required")
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return false, err
	}
	valid, err := apiKeys.ValidateKey(ctx, key)
	if err != nil {
		return false, mapAPIKeyStoreError("validate api key", err)
	}
	return valid, nil
}

var externalAgentTypes = map[string]struct{}{
	"openclaw": {},
	"hermes":   {},
	"external": {},
}

func isInboxAgentConfig(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var config struct {
		HeterogeneousProvider *struct {
			Type     string `json:"type"`
			Delivery string `json:"delivery"`
		} `json:"heterogeneousProvider"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return false
	}
	if config.HeterogeneousProvider == nil {
		return false
	}
	if config.HeterogeneousProvider.Delivery != "inbox" {
		return false
	}
	_, ok := externalAgentTypes[config.HeterogeneousProvider.Type]
	return ok
}

// CreateAgentInboxKey mints an inbox-only key for a hosted External Agent owned
// by the caller in the active scope (baseline createAgentInboxKey).
func (s *APIKeyService) CreateAgentInboxKey(ctx context.Context, actor APIKeyActor, agentID string, expiresInDays *int32) (*InboxKeyResult, error) {
	if err := s.authorizeActor(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(agentID) == "" {
		return nil, badRequest("agentId is required")
	}
	apiKeys, err := s.storeFor(ctx, actor)
	if err != nil {
		return nil, err
	}
	agent, err := apiKeys.FindAgentForInboxKey(ctx, agentID)
	if err != nil {
		return nil, mapAPIKeyStoreError("find agent for inbox key", err)
	}
	agentWorkspace := ""
	if agent != nil && agent.WorkspaceID != nil {
		agentWorkspace = strings.TrimSpace(*agent.WorkspaceID)
	}
	actorWorkspace := strings.TrimSpace(actor.WorkspaceID)
	if agent == nil || agent.UserID != actor.UserID || agentWorkspace != actorWorkspace {
		return nil, notFoundMessage("Agent not found")
	}
	if !isInboxAgentConfig(agent.AgencyConfig) {
		return nil, failedPrecondition("Only a hosted External Agent has an inbox")
	}

	days := int32(AgentInboxKeyDefaultDays)
	if expiresInDays != nil {
		days = *expiresInDays
	}
	if days < 1 {
		days = 1
	}
	if days > AgentInboxKeyMaxDays {
		days = AgentInboxKeyMaxDays
	}
	expiresAt := s.now().UTC().Add(time.Duration(days) * 24 * time.Hour)
	title := ""
	if agent.Title != nil {
		title = *agent.Title
	}
	if title == "" {
		title = "Agent"
	}
	scopes := []string{AgentInboxScopePrefix + agentID}
	created, err := apiKeys.Create(ctx, store.CreateAPIKeyParams{
		Name:      title + " inbox",
		ExpiresAt: &expiresAt,
		Scopes:    &scopes,
	})
	if err != nil {
		return nil, mapAPIKeyStoreError("create agent inbox key", err)
	}
	expires := created.ExpiresAt
	return &InboxKeyResult{
		ID:        created.ID,
		Name:      created.Name,
		Key:       created.Key,
		ExpiresAt: expires,
	}, nil
}
