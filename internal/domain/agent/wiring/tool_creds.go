package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const managedCredentialApprovalsKey = "managedCredentialApprovals"

// CredsOAuthConnector initiates provider OAuth connections and reports their
// persisted connection status. The default adapter leaves it nil (fail-closed).
type CredsOAuthConnector interface {
	ConnectionStatus(ctx context.Context, scope tools.Scope, provider string) (bool, error)
	AuthorizeURL(ctx context.Context, scope tools.Scope, provider, redirectURI string) (string, error)
}

// LocalOAuthConnectorConfig configures the network-free OAuth connector.
type LocalOAuthConnectorConfig struct {
	AuthorizeURLs map[string]string
	ClientIDs     map[string]string
	Scopes        map[string]string
}

// LocalOAuthConnector builds authorization URLs and reads connection status
// from user_connectors without performing any external HTTP request.
type LocalOAuthConnector struct {
	db            *sql.DB
	authorizeURLs map[string]string
	clientIDs     map[string]string
	scopes        map[string]string
	now           func() time.Time
}

// NewLocalOAuthConnector validates the provider configuration.
func NewLocalOAuthConnector(
	db *sql.DB,
	config LocalOAuthConnectorConfig,
	now func() time.Time,
) (*LocalOAuthConnector, error) {
	if db == nil {
		return nil, errors.New("creds oauth: database is required")
	}
	if len(config.AuthorizeURLs) == 0 || len(config.ClientIDs) == 0 {
		return nil, errors.New("creds oauth: authorize URLs and client ids are required")
	}
	if now == nil {
		now = time.Now
	}
	for provider, endpoint := range config.AuthorizeURLs {
		parsed, err := url.Parse(strings.TrimSpace(endpoint))
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return nil, fmt.Errorf("creds oauth: invalid authorize URL for %s", provider)
		}
		if strings.TrimSpace(config.ClientIDs[provider]) == "" {
			return nil, fmt.Errorf("creds oauth: client id is required for %s", provider)
		}
	}
	return &LocalOAuthConnector{
		db:            db,
		authorizeURLs: config.AuthorizeURLs,
		clientIDs:     config.ClientIDs,
		scopes:        config.Scopes,
		now:           now,
	}, nil
}

// ConnectionStatus reports whether an active user connector with credentials
// exists for the provider in the caller's scope.
func (c *LocalOAuthConnector) ConnectionStatus(
	ctx context.Context,
	scope tools.Scope,
	provider string,
) (bool, error) {
	if c == nil || c.db == nil {
		return false, tools.ErrUnavailable
	}
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return false, tools.ErrPermissionDenied
	}
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	var connected bool
	err := c.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM user_connectors
			WHERE lower(identifier) = lower($3)
			  AND credentials IS NOT NULL
			  AND is_enabled = true
			  AND status = 'active'
			  AND (
			    ($2 = '' AND user_id = $1 AND workspace_id IS NULL)
			    OR ($2 <> '' AND workspace_id = $2 AND (visibility IS NULL OR visibility = 'public' OR user_id = $1))
			  )
		)`, userID, workspaceID, strings.TrimSpace(provider),
	).Scan(&connected)
	if err != nil {
		return false, err
	}
	return connected, nil
}

// AuthorizeURL builds the provider authorization URL with a state token. The
// callback exchange remains external.
func (c *LocalOAuthConnector) AuthorizeURL(
	ctx context.Context,
	scope tools.Scope,
	provider, redirectURI string,
) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c == nil {
		return "", tools.ErrUnavailable
	}
	if strings.TrimSpace(scope.UserID) == "" {
		return "", tools.ErrPermissionDenied
	}
	provider = strings.TrimSpace(provider)
	endpoint := c.authorizeURLs[provider]
	clientID := c.clientIDs[provider]
	if endpoint == "" || clientID == "" {
		return "", fmt.Errorf("%w: OAuth provider %q is not configured", tools.ErrUnavailable, provider)
	}
	parsed, err := url.Parse(strings.TrimSpace(redirectURI))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", tools.ErrInvalidInput
	}
	authorize, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	query := authorize.Query()
	query.Set("client_id", clientID)
	query.Set("redirect_uri", strings.TrimSpace(redirectURI))
	query.Set("response_type", "code")
	query.Set("state", uuid.NewString())
	if scopeValue := strings.TrimSpace(c.scopes[provider]); scopeValue != "" {
		query.Set("scope", scopeValue)
	}
	authorize.RawQuery = query.Encode()
	return authorize.String(), nil
}

// CredsAdapter implements tools.CredsPort. Managed credential resolution,
// Composio, OAuth connect and sandbox injection depend on external Market and
// sandbox services and fail closed as unavailable. authorizeDeviceCredential
// records a non-secret approval reference in the operation metadata after
// checking the device and operation scope.
type CredsAdapter struct {
	db    *sql.DB
	oauth CredsOAuthConnector
}

var _ tools.CredsPort = (*CredsAdapter)(nil)

// CredsAdapterOption customizes a CredsAdapter.
type CredsAdapterOption func(*CredsAdapter)

// WithCredsOAuthConnector injects the local/market OAuth connector.
func WithCredsOAuthConnector(connector CredsOAuthConnector) CredsAdapterOption {
	return func(adapter *CredsAdapter) {
		adapter.oauth = connector
	}
}

// NewCredsAdapter builds the real creds tool port over db.
func NewCredsAdapter(db *sql.DB, opts ...CredsAdapterOption) *CredsAdapter {
	adapter := &CredsAdapter{db: db}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *CredsAdapter) ready() error {
	if a == nil || a.db == nil {
		return tools.ErrUnavailable
	}
	return nil
}

// CheckDeviceCredential requires the external managed-credential catalog,
// which is not wired into the native adapter.
func (a *CredsAdapter) CheckDeviceCredential(
	ctx context.Context,
	scope tools.Scope,
	key string,
) (tools.CredsDeviceReference, error) {
	if err := a.ready(); err != nil {
		return tools.CredsDeviceReference{}, err
	}
	if strings.TrimSpace(key) == "" {
		return tools.CredsDeviceReference{}, tools.ErrInvalidInput
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return tools.CredsDeviceReference{}, err
	}
	return tools.CredsDeviceReference{}, tools.ErrUnavailable
}

func (a *CredsAdapter) deviceVisibleInScope(
	ctx context.Context,
	scope tools.Scope,
	deviceID string,
) (string, error) {
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return "", err
	}
	var one int
	if workspaceID == "" {
		err = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM devices
			WHERE user_id = $1 AND device_id = $2 AND workspace_id IS NULL
			LIMIT 1`, userID, deviceID).Scan(&one)
	} else {
		err = a.db.QueryRowContext(ctx, `
			SELECT 1 FROM devices
			WHERE workspace_id = $1 AND device_id = $2
				AND (visibility IS NULL OR visibility = 'public' OR user_id = $3)
			LIMIT 1`, workspaceID, deviceID, userID).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", tools.ErrPermissionDenied
	}
	if err != nil {
		return "", mapDBError("check device scope", ctx, err)
	}
	return workspaceID, nil
}

func sameApprovalReference(existing map[string]any, ref tools.CredsDeviceReference) bool {
	if existing == nil {
		return false
	}
	credential, ok := existing["credentialId"].(float64)
	if !ok {
		if integer, intOK := existing["credentialId"].(int64); intOK {
			credential = float64(integer)
		}
	}
	workspace := ""
	if ref.WorkspaceID != nil {
		workspace = *ref.WorkspaceID
	}
	existingWorkspace := ""
	if value, ok := existing["workspaceId"].(string); ok {
		existingWorkspace = value
	}
	return int64(credential) == ref.CredentialID &&
		stringValue(existing["deviceId"]) == ref.DeviceID &&
		stringValue(existing["key"]) == ref.Key &&
		existingWorkspace == workspace
}

// AuthorizeDeviceCredential records an approved non-secret reference for the
// current operation after verifying operation and device scope. The approval
// intervention gate is enforced by the tool registry before this call.
func (a *CredsAdapter) AuthorizeDeviceCredential(
	ctx context.Context,
	scope tools.Scope,
	ref tools.CredsDeviceReference,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	ctx = normalizeContext(ctx)
	if ref.CredentialID <= 0 || strings.TrimSpace(ref.DeviceID) == "" || strings.TrimSpace(ref.Key) == "" {
		return tools.ErrInvalidInput
	}
	userID, workspaceID, err := agentScopeReady(scope)
	if err != nil {
		return err
	}
	effectiveWorkspace, err := a.deviceVisibleInScope(ctx, scope, strings.TrimSpace(ref.DeviceID))
	if err != nil {
		return err
	}
	if workspaceID == "" {
		if ref.WorkspaceID != nil && strings.TrimSpace(*ref.WorkspaceID) != "" {
			return tools.ErrPermissionDenied
		}
	} else {
		if ref.WorkspaceID == nil || strings.TrimSpace(*ref.WorkspaceID) != effectiveWorkspace {
			return tools.ErrPermissionDenied
		}
	}
	if _, err := loadOperation(ctx, a.db, scope, scope.OperationID); err != nil {
		return err
	}
	var workspaceArg any
	if ref.WorkspaceID != nil {
		workspaceArg = *ref.WorkspaceID
	}
	aliasKey := strings.TrimSpace(ref.DeviceID) + ":" + strings.TrimSpace(ref.Key)
	_, err = updateOperationMetadata(ctx, a.db, scope, scope.OperationID, func(metadata map[string]any) error {
		raw, ok := metadata[managedCredentialApprovalsKey]
		existing := map[string]any{}
		if ok && raw != nil {
			if object, objectOK := raw.(map[string]any); objectOK {
				existing = object
			} else if list, listOK := raw.([]any); listOK {
				// Legacy list shape: index by device:key to stay idempotent.
				for _, item := range list {
					entry, entryOK := item.(map[string]any)
					if !entryOK {
						continue
					}
					entryKey := stringValue(entry["deviceId"]) + ":" + stringValue(entry["key"])
					if entryKey != ":" {
						existing[entryKey] = entry
					}
				}
			}
		}
		reference := map[string]any{
			"credentialId": ref.CredentialID,
			"deviceId":     strings.TrimSpace(ref.DeviceID),
			"key":          strings.TrimSpace(ref.Key),
			"workspaceId":  workspaceArg,
		}
		if current, exists := existing[aliasKey]; exists {
			if currentMap, mapOK := current.(map[string]any); mapOK && sameApprovalReference(currentMap, ref) {
				return nil
			}
		}
		existing[aliasKey] = reference
		metadata[managedCredentialApprovalsKey] = existing
		return nil
	})
	if err != nil {
		return err
	}
	_ = userID
	return nil
}

// ComposioService depends on the external Market catalog and is deferred.
func (a *CredsAdapter) ComposioService(
	ctx context.Context,
	scope tools.Scope,
	service string,
) (tools.CredsComposioService, error) {
	if err := a.ready(); err != nil {
		return tools.CredsComposioService{}, err
	}
	if strings.TrimSpace(service) == "" {
		return tools.CredsComposioService{}, tools.ErrInvalidInput
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return tools.CredsComposioService{}, err
	}
	return tools.CredsComposioService{}, tools.ErrUnavailable
}

// GetOAuthConnectionStatus depends on the external Market connect service.
func (a *CredsAdapter) GetOAuthConnectionStatus(
	ctx context.Context,
	scope tools.Scope,
	provider string,
) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return false, err
	}
	if a.oauth == nil {
		return false, tools.ErrUnavailable
	}
	return a.oauth.ConnectionStatus(ctx, scope, strings.TrimSpace(provider))
}

// GetOAuthAuthorizeURL depends on the external Market connect service.
func (a *CredsAdapter) GetOAuthAuthorizeURL(
	ctx context.Context,
	scope tools.Scope,
	provider, redirectURI string,
) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return "", err
	}
	if a.oauth == nil {
		return "", tools.ErrUnavailable
	}
	return a.oauth.AuthorizeURL(ctx, scope, strings.TrimSpace(provider), redirectURI)
}

// InjectCreds depends on the external Market and sandbox services and never
// returns or stores plaintext credentials in this adapter.
func (a *CredsAdapter) InjectCreds(
	ctx context.Context,
	scope tools.Scope,
	keys []string,
) (tools.CredsInjectResult, error) {
	if err := a.ready(); err != nil {
		return tools.CredsInjectResult{}, err
	}
	if len(keys) == 0 {
		return tools.CredsInjectResult{}, tools.ErrInvalidInput
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return tools.CredsInjectResult{}, err
	}
	return tools.CredsInjectResult{}, fmt.Errorf("%w: sandbox credential injection is not configured", tools.ErrUnavailable)
}

// ListCredKeys depends on the external Market credential store.
func (a *CredsAdapter) ListCredKeys(
	ctx context.Context,
	scope tools.Scope,
) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	if _, _, err := agentScopeReady(scope); err != nil {
		return nil, err
	}
	return nil, tools.ErrUnavailable
}
