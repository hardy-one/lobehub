package authn

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

const (
	// DefaultAPIKeyPrefix mirrors API_KEY_PREFIX default in packages/utils/src/apiKey.ts.
	DefaultAPIKeyPrefix = "sk-lh-"
	// APIFullAccessScope is the explicit full-access scope.
	APIFullAccessScope = "*"
	// AgentInboxScopePrefix is the per-agent inbox key scope prefix.
	AgentInboxScopePrefix = "agent-inbox:"
	// AgentInboxPath is the REST path an agent inbox key is restricted to.
	AgentInboxPath = "/api/v1/agent/inbox"
	// MCPPath is also permitted for an agent inbox key (Cloud /mcp endpoint).
	MCPPath = "/mcp"
)

// APIKeySuffixLength mirrors the KEY_SUFFIX_LENGTH computation in
// packages/utils/src/apiKey.ts (total 64 chars, min 32 suffix, max 99 bytes).
func APIKeySuffixLength(prefix string) int {
	prefixLen := len(prefix)
	suffix := 64 - prefixLen
	if suffix < 32 {
		suffix = 32
	}
	if maxLen := 99 - prefixLen; suffix > maxLen {
		suffix = maxLen
	}
	return suffix
}

// ValidateAPIKeyFormat mirrors validateApiKeyFormat: prefix followed by either
// the current suffix length or the legacy 16-char suffix, lowercase alnum.
func ValidateAPIKeyFormat(key, prefix string) bool {
	if prefix == "" {
		prefix = DefaultAPIKeyPrefix
	}
	if !strings.HasPrefix(key, prefix) {
		return false
	}
	suffix := key[len(prefix):]
	current := APIKeySuffixLength(prefix)
	if current < 16 {
		current = 16
	}
	if len(suffix) != current && len(suffix) != 16 {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		ch := suffix[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'z') {
			return false
		}
	}
	return true
}

// IsFullAccessAPIKey mirrors isFullAccessApiKey: NULL (nil) and ['*'] both mean
// full access. A non-nil empty slice is a restricted key with no scopes.
func IsFullAccessAPIKey(scopes []string) bool {
	if scopes == nil {
		return true
	}
	for _, scope := range scopes {
		if scope == APIFullAccessScope {
			return true
		}
	}
	return false
}

// IsExplicitAPIKeyScope mirrors API_KEY_EXPLICIT_SCOPES handling: an explicit
// scope is only satisfied by naming it; full access does not imply it.
func IsExplicitAPIKeyScope(scope string) bool {
	for _, explicit := range ExplicitAPIKeyScopes {
		if explicit == scope {
			return true
		}
	}
	return false
}

// HasAPIKeyScope mirrors hasApiKeyScope: explicit scopes must be named,
// full-access keys satisfy non-explicit scopes, and x:write implies x:read.
func HasAPIKeyScope(scopes []string, required string) bool {
	if IsExplicitAPIKeyScope(required) {
		for _, scope := range scopes {
			if scope == required {
				return true
			}
		}
		return false
	}
	if IsFullAccessAPIKey(scopes) {
		return true
	}
	for _, scope := range scopes {
		if scope == required {
			return true
		}
	}
	if strings.HasSuffix(required, ":read") {
		writeTwin := strings.TrimSuffix(required, ":read") + ":write"
		for _, scope := range scopes {
			if scope == writeTwin {
				return true
			}
		}
	}
	return false
}

// RequireAPIKeyScope checks one required scope against an API key scope list.
func RequireAPIKeyScope(scopes []string, required string) error {
	if HasAPIKeyScope(scopes, required) {
		return nil
	}
	return fmt.Errorf("%w: API key is missing required scope %q", ErrForbidden, required)
}

// RequireAPIKeyScopes checks every required scope against an API key scope list.
func RequireAPIKeyScopes(scopes []string, required ...string) error {
	for _, scope := range required {
		if err := RequireAPIKeyScope(scopes, scope); err != nil {
			return err
		}
	}
	return nil
}

// RequireScopes checks this verified API key result against required scopes.
// It is the hook an edge middleware uses after APIKeyVerifier.Verify succeeds.
func (r *APIKeyResult) RequireScopes(required ...string) error {
	if r == nil {
		return fmt.Errorf("%w: API key result is missing", ErrForbidden)
	}
	return RequireAPIKeyScopes(r.Scopes, required...)
}

// RequireAPIKeyScopes enforces required scopes on an authn outcome after the
// unified Authenticator pipeline. Non-API-key outcomes are refused.
func (o *AuthOutcome) RequireAPIKeyScopes(required ...string) error {
	if o == nil || o.APIKey == nil {
		return fmt.Errorf("%w: API key authentication is required", ErrForbidden)
	}
	return o.APIKey.RequireScopes(required...)
}

// ResolveAgentInboxAgentID mirrors resolveAgentInboxAgentId: returns the agent
// id from the first "agent-inbox:<agentId>" scope, or "" when absent/empty.
func ResolveAgentInboxAgentID(scopes []string) string {
	for _, scope := range scopes {
		if strings.HasPrefix(scope, AgentInboxScopePrefix) {
			agentID := strings.TrimPrefix(scope, AgentInboxScopePrefix)
			if agentID != "" {
				return agentID
			}
		}
	}
	return ""
}

// IsAgentInboxPath reports whether path is under /api/v1/agent/inbox or /mcp.
func IsAgentInboxPath(rawPath string) bool {
	normalized, err := normalizeRequestPath(rawPath)
	if err != nil {
		return false
	}
	return isUnderPath(normalized, AgentInboxPath) || isUnderPath(normalized, MCPPath)
}

func isUnderPath(pathname, base string) bool {
	return pathname == base || strings.HasPrefix(pathname, base+"/")
}

func normalizeRequestPath(rawPath string) (string, error) {
	if rawPath == "" {
		return "/", nil
	}
	if idx := strings.IndexByte(rawPath, '?'); idx >= 0 {
		rawPath = rawPath[:idx]
	}
	unescaped, err := url.PathUnescape(rawPath)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(unescaped, "\\\x00") {
		return "", fmt.Errorf("authn: invalid request path")
	}
	if !strings.HasPrefix(unescaped, "/") {
		unescaped = "/" + unescaped
	}
	return path.Clean(unescaped), nil
}

// APIKeyRecord is the database row projected for API key verification.
type APIKeyRecord struct {
	ID          string
	Name        string
	UserID      string
	WorkspaceID *string
	Enabled     bool
	ExpiresAt   *time.Time
	// Scopes nil represents SQL NULL = full access. A non-nil empty slice is a
	// restricted key with no scopes and must NOT be widened to full access.
	Scopes *[]string
}

// APIKeyStore is the injectable lookup port (ApiKeyModel.findByKey).
type APIKeyStore interface {
	FindByKey(ctx context.Context, key string) (*APIKeyRecord, error)
}

// LastUsedUpdater is the injectable asynchronous last_used_at update port.
// Implementations should enqueue/non-block; the verifier invokes them in a
// detached goroutine.
type LastUsedUpdater interface {
	UpdateLastUsed(ctx context.Context, apiKeyID string) error
}

// WorkspaceAccessPort covers the workspace-key gates from createLambdaContext
// and the OpenAPI workspace middleware.
type WorkspaceAccessPort interface {
	HasActiveWorkspaceMembership(ctx context.Context, userID, workspaceID string) (bool, error)
	CanUseWorkspaceAPIKeys(ctx context.Context, workspaceID string) (bool, error)
}

// APIKeyVerifier authenticates scoped API keys.
type APIKeyVerifier struct {
	Store     APIKeyStore
	LastUsed  LastUsedUpdater
	Workspace WorkspaceAccessPort
	Prefix    string
	Clock     func() time.Time
}

// APIKeyResult is the strongly typed API key verification result.
type APIKeyResult struct {
	Actor        *kernel.ActorContext
	APIKeyID     string
	APIKeyName   string
	UserID       string
	WorkspaceID  string
	Scopes       []string
	InboxAgentID string
}

func (v *APIKeyVerifier) now() time.Time {
	if v.Clock != nil {
		return v.Clock()
	}
	return time.Now()
}

func (v *APIKeyVerifier) extractKey(transport Transport, req Request) (string, error) {
	switch transport {
	case TransportTRPC:
		key := req.HeaderValue(HeaderAPIKey)
		if key == "" {
			return "", fmt.Errorf("%w: %s header missing", ErrUnauthenticated, HeaderAPIKey)
		}
		return key, nil
	case TransportOpenAPI:
		token, ok := req.BearerToken()
		if !ok {
			return "", fmt.Errorf("%w: bearer API key missing", ErrUnauthenticated)
		}
		return token, nil
	default:
		return "", fmt.Errorf("%w: API keys are not accepted on %s", ErrUnsupportedSurface, transport)
	}
}

// Verify checks format, database record, enabled/expiry state, agent-inbox
// path restrictions, workspace binding/membership/entitlement and scopes, then
// builds the ActorContext. An invalid API key is rejected without permission
// to fall back to another credential.
func (v *APIKeyVerifier) Verify(ctx context.Context, transport Transport, req Request, edge EdgeInfo) (*APIKeyResult, error) {
	if v.Store == nil {
		return nil, fmt.Errorf("%w: API key store is not configured", ErrMisconfigured)
	}
	key, err := v.extractKey(transport, req)
	if err != nil {
		return nil, err
	}
	prefix := v.Prefix
	if prefix == "" {
		prefix = DefaultAPIKeyPrefix
	}
	if !ValidateAPIKeyFormat(key, prefix) {
		return nil, fmt.Errorf("%w: malformed API key format", ErrInvalidCredential)
	}
	record, err := v.Store.FindByKey(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("%w: API key lookup failed: %v", ErrInvalidCredential, err)
	}
	if record == nil || strings.TrimSpace(record.UserID) == "" {
		return nil, fmt.Errorf("%w: API key not found", ErrInvalidCredential)
	}
	if !record.Enabled {
		return nil, fmt.Errorf("%w: API key is disabled", ErrInvalidCredential)
	}
	now := v.now()
	if record.ExpiresAt != nil && now.After(*record.ExpiresAt) {
		return nil, fmt.Errorf("%w: API key is expired", ErrExpired)
	}

	var scopes []string
	if record.Scopes != nil {
		scopes = append([]string{}, (*record.Scopes)...)
	}
	inboxAgentID := ResolveAgentInboxAgentID(scopes)
	if inboxAgentID != "" {
		if transport == TransportTRPC {
			return nil, fmt.Errorf("%w: agent inbox keys are rejected on tRPC", ErrForbidden)
		}
		if transport != TransportOpenAPI || !IsAgentInboxPath(req.Path) {
			return nil, fmt.Errorf("%w: agent inbox key used outside %s or %s", ErrForbidden, AgentInboxPath, MCPPath)
		}
	}

	headerWorkspace := req.HeaderValue(HeaderWorkspaceID)
	var keyWorkspace string
	if record.WorkspaceID != nil {
		keyWorkspace = strings.TrimSpace(*record.WorkspaceID)
	}
	if keyWorkspace == "" && headerWorkspace != "" {
		return nil, fmt.Errorf("%w: personal API key cannot access workspace data", ErrForbidden)
	}
	if keyWorkspace != "" && headerWorkspace != "" && headerWorkspace != keyWorkspace {
		return nil, fmt.Errorf("%w: workspace API key cannot access a different workspace", ErrForbidden)
	}
	if keyWorkspace != "" {
		if v.Workspace == nil {
			return nil, fmt.Errorf("%w: workspace access port is not configured", ErrMisconfigured)
		}
		active, err := v.Workspace.HasActiveWorkspaceMembership(ctx, record.UserID, keyWorkspace)
		if err != nil {
			return nil, fmt.Errorf("%w: workspace membership lookup failed: %v", ErrForbidden, err)
		}
		if !active {
			return nil, fmt.Errorf("%w: workspace API key issuer is no longer an active member", ErrForbidden)
		}
		allowed, err := v.Workspace.CanUseWorkspaceAPIKeys(ctx, keyWorkspace)
		if err != nil {
			return nil, fmt.Errorf("%w: workspace API key entitlement lookup failed: %v", ErrForbidden, err)
		}
		if !allowed {
			return nil, fmt.Errorf("%w: workspace API key access is not available for this workspace", ErrForbidden)
		}
	}

	if v.LastUsed != nil && record.ID != "" {
		apiKeyID := record.ID
		go func() {
			updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			// Fire-and-forget by design: failures must never affect auth.
			_ = v.LastUsed.UpdateLastUsed(updateCtx, apiKeyID)
		}()
	}

	principal, err := kernel.NewAPIKeyPrincipal(record.UserID, keyWorkspace, scopes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	actor, err := NewActor(principal, edge)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	return &APIKeyResult{
		Actor:        actor,
		APIKeyID:     record.ID,
		APIKeyName:   record.Name,
		UserID:       record.UserID,
		WorkspaceID:  keyWorkspace,
		Scopes:       scopes,
		InboxAgentID: inboxAgentID,
	}, nil
}
