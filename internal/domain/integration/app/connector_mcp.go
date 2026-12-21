package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	integrationcore "github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	mcpcore "github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

const (
	defaultConnectorMCPTimeout = 30 * time.Second
	maxConnectorMCPListPages   = 100
	mcpErrorStatusTimeout      = 2 * time.Second
)

// WithConnectorToolSecretCipher wires the keyvault port used to decrypt
// connector credentials before calling a remote MCP server.
func WithConnectorToolSecretCipher(
	cipher integration.SecretCipher,
) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		s.cipher = cipher
	}
}

// WithConnectorToolSSRFConfig overrides the SSRF policy used for remote MCP
// endpoints. Nil keeps the environment-driven platform default.
func WithConnectorToolSSRFConfig(cfg ssrf.Config) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		copied := cfg
		s.ssrfConfig = &copied
	}
}

// WithConnectorToolMCPTimeout bounds one remote MCP operation (connect,
// negotiation, tools/list or tools/call). Non-positive values keep the default.
func WithConnectorToolMCPTimeout(timeout time.Duration) ConnectorToolServiceOption {
	return func(s *ConnectorToolService) {
		if timeout > 0 {
			s.mcpTimeout = timeout
		}
	}
}

// ConnectorRemoteSyncInput identifies one remote tools/list synchronization.
type ConnectorRemoteSyncInput struct {
	ConnectorID    string
	LinkID         string
	AgentID        string
	TopicID        string
	ReplaceCatalog bool
}

// ConnectorToolCallInput identifies one remote tools/call invocation.
type ConnectorToolCallInput struct {
	ConnectorID string
	ToolName    string
	LinkID      string
	AgentID     string
	TopicID     string
	Arguments   map[string]any
	Unattended  bool
}

// ConnectorToolResourceContent mirrors an embedded MCP resource block.
type ConnectorToolResourceContent struct {
	URI      string
	MimeType string
	Text     *string
	Blob     *string
}

// ConnectorToolContentBlock mirrors one normalized MCP content block.
type ConnectorToolContentBlock struct {
	Type        string
	Text        string
	Data        string
	MimeType    string
	URI         string
	Name        string
	Title       string
	Description string
	Size        *int64
	Resource    *ConnectorToolResourceContent
}

// ConnectorToolCallResult mirrors the normalized MCP tools/call result.
type ConnectorToolCallResult struct {
	Content           []ConnectorToolContentBlock
	StructuredContent any
	IsError           bool
}

type connectorMCPTarget struct {
	endpoint   string
	headers    http.Header
	secrets    []string
	ssrfClient *ssrf.Client
}

type storedMCPOAuthAccount struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Credentials map[string]any `json:"credentials"`
}

func (s *ConnectorToolService) toolStoreForConnector(
	actor Actor,
	connector *store.ConnectorRecord,
) *store.ConnectorToolStore {
	return store.NewConnectorToolStore(s.db, store.ConnectorToolStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: connector.WorkspaceID,
		Clock:       s.now,
	})
}

func (s *ConnectorToolService) scopeStoreForConnector(
	actor Actor,
	connector *store.ConnectorRecord,
) *store.ConnectorScopeStore {
	return store.NewConnectorScopeStore(s.db, store.ConnectorStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: connector.WorkspaceID,
		Clock:       s.now,
	})
}

func (s *ConnectorToolService) validateAgentUsable(
	ctx context.Context,
	actor Actor,
	agentID string,
) error {
	if err := s.scopeStore(actor).ValidateAgentUsable(ctx, agentID); err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return notFound("agent not found")
		}
		return mapStoreError("validate agent scope", err)
	}
	return nil
}

func (s *ConnectorToolService) resolveRunConnector(
	ctx context.Context,
	actor Actor,
	connectorID, agentID, topicID string,
) (*store.ConnectorRecord, error) {
	connectorID = strings.TrimSpace(connectorID)
	if connectorID == "" {
		return nil, badRequest("connector id is required")
	}
	agentID = strings.TrimSpace(agentID)
	topicID = strings.TrimSpace(topicID)
	if topicID != "" && agentID == "" {
		return nil, badRequest("agent id is required when topic id is set")
	}
	if agentID != "" {
		if err := s.validateAgentUsable(ctx, actor, agentID); err != nil {
			return nil, err
		}
	}
	rec, err := s.scopeStore(actor).GetRunVisibleByID(ctx, store.ConnectorRunTarget{
		AgentID: agentID,
		TopicID: topicID,
	}, connectorID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("connector not found")
	}
	if err != nil {
		return nil, mapStoreError("get connector", err)
	}
	return rec, nil
}

func (s *ConnectorToolService) resolveManagedConnector(
	ctx context.Context,
	actor Actor,
	connectorID, agentID, topicID string,
) (*store.ConnectorRecord, error) {
	connectorID = strings.TrimSpace(connectorID)
	if connectorID == "" {
		return nil, badRequest("connector id is required")
	}
	agentID = strings.TrimSpace(agentID)
	topicID = strings.TrimSpace(topicID)
	if topicID != "" && agentID == "" {
		return nil, badRequest("agent id is required when topic id is set")
	}
	if agentID != "" {
		return s.resolveRunConnector(ctx, actor, connectorID, agentID, topicID)
	}
	connector, err := loadVisibleConnector(ctx, s.db, actor, connectorID)
	if err != nil {
		return nil, err
	}
	if connector.AgentID != nil {
		if err := s.validateAgentUsable(ctx, actor, *connector.AgentID); err != nil {
			if kind, ok := ErrorKindOf(err); ok && kind == ErrorKindNotFound {
				return nil, notFound("connector not found")
			}
			return nil, err
		}
	}
	return connector, nil
}

// SyncRemoteConnectorTools connects to the connector's configured remote MCP
// server, lists its tools and synchronizes user_connector_tools metadata.
func (s *ConnectorToolService) SyncRemoteConnectorTools(
	ctx context.Context,
	actor Actor,
	input ConnectorRemoteSyncInput,
) (int, []*store.ConnectorToolRecord, *store.ConnectorRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return 0, nil, nil, err
	}
	connector, err := s.resolveManagedConnector(
		ctx, normalized, input.ConnectorID, input.AgentID, input.TopicID,
	)
	if err != nil {
		return 0, nil, nil, err
	}
	policy, err := connectorMemberPolicy(ctx, s.db, normalized, access)
	if err != nil {
		return 0, nil, nil, err
	}
	if err := assertConnectorMaintainable(access, normalized, connector, policy); err != nil {
		return 0, nil, nil, err
	}
	if !connector.IsEnabled {
		return 0, nil, nil, forbidden("connector is disabled")
	}

	opCtx, cancel := s.mcpContext(ctx)
	defer cancel()
	target, err := s.resolveConnectorMCPTarget(opCtx, normalized, connector, input.LinkID)
	if err != nil {
		return 0, nil, nil, err
	}
	tools, err := s.listRemoteConnectorTools(opCtx, target)
	if err != nil {
		s.markConnectorError(ctx, normalized, connector)
		return 0, nil, nil, err
	}

	existing, err := s.toolStoreForConnector(normalized, connector).
		ListByConnector(ctx, connector.ID, true)
	if err != nil {
		return 0, nil, nil, mapStoreError("list connector tools", err)
	}
	keptMandatory := make(map[string]bool, len(existing))
	for _, tool := range existing {
		if metadataFlagTrue(tool.Metadata, integrationcore.MandatoryApprovalMetadataKey) {
			keptMandatory[tool.ToolName] = true
		}
	}
	inputs, err := buildRemoteSyncInputs(tools, keptMandatory)
	if err != nil {
		return 0, nil, nil, err
	}
	return s.syncToolCatalog(ctx, normalized, connector, inputs, input.ReplaceCatalog)
}

// CallConnectorTool executes tools/call for one synchronized, callable tool
// on the connector's configured remote MCP server.
func (s *ConnectorToolService) CallConnectorTool(
	ctx context.Context,
	actor Actor,
	input ConnectorToolCallInput,
) (*ConnectorToolCallResult, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	connector, err := s.resolveRunConnector(
		ctx, normalized, input.ConnectorID, input.AgentID, input.TopicID,
	)
	if err != nil {
		return nil, err
	}
	if !connector.IsEnabled {
		return nil, forbidden("connector is disabled")
	}
	toolName := strings.TrimSpace(input.ToolName)
	if toolName == "" {
		return nil, badRequest("tool name is required")
	}
	tool, err := s.toolStoreForConnector(normalized, connector).
		FindByToolName(ctx, toolName, &connector.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, badRequest("connector tool is not available on this connector")
	}
	if err != nil {
		return nil, mapStoreError("get connector tool", err)
	}
	if tool.Permission == integrationcore.ConnectorToolPermissionDisabled {
		return nil, forbidden("connector tool is disabled")
	}
	if input.Unattended && (tool.Permission == integrationcore.ConnectorToolPermissionNeedsApproval ||
		metadataFlagTrue(tool.Metadata, integrationcore.MandatoryApprovalMetadataKey)) {
		return nil, forbidden("connector tool requires human approval")
	}

	opCtx, cancel := s.mcpContext(ctx)
	defer cancel()
	target, err := s.resolveConnectorMCPTarget(opCtx, normalized, connector, input.LinkID)
	if err != nil {
		return nil, err
	}
	var arguments json.RawMessage
	if input.Arguments != nil {
		encoded, marshalErr := json.Marshal(input.Arguments)
		if marshalErr != nil {
			return nil, badRequest("tool arguments must be a JSON object")
		}
		arguments = encoded
	}
	client, err := newConnectorMCPClient(target)
	if err != nil {
		return nil, mapMCPError(err)
	}
	defer func() { _ = client.Close() }()
	if err := client.Initialize(opCtx); err != nil {
		return nil, mapMCPError(err)
	}
	result, err := client.CallTool(opCtx, mcpcore.CallToolParams{
		Name:      tool.ToolName,
		Arguments: arguments,
	}, mcp.CallOptions{})
	if err != nil {
		return nil, mapMCPError(err)
	}
	return mapMCPToolCallResult(result), nil
}

func (s *ConnectorToolService) mcpContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := s.mcpTimeout
	if timeout <= 0 {
		timeout = defaultConnectorMCPTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

func (s *ConnectorToolService) resolveConnectorMCPTarget(
	ctx context.Context,
	actor Actor,
	connector *store.ConnectorRecord,
	linkID string,
) (*connectorMCPTarget, error) {
	if connector == nil {
		return nil, notFound("connector not found")
	}
	if connector.MCPConnectionType != nil {
		switch *connector.MCPConnectionType {
		case "", integrationcore.ConnectorMCPConnectionTypeHTTP:
		case integrationcore.ConnectorMCPConnectionTypeStdio,
			integrationcore.ConnectorMCPConnectionTypeCloud:
			return nil, badRequest("MCP connection type is not supported by the server runtime")
		default:
			return nil, badRequest("MCP connection type is invalid")
		}
	}
	if connector.MCPServerURL == nil || strings.TrimSpace(*connector.MCPServerURL) == "" {
		return nil, badRequest("connector has no MCP server URL configured")
	}
	endpoint := strings.TrimSpace(*connector.MCPServerURL)
	if err := integrationcore.ValidateConnectorMCPURL(endpoint); err != nil {
		return nil, validationError(err)
	}

	cfg := ssrf.ConfigFromEnv()
	if s.ssrfConfig != nil {
		cfg = *s.ssrfConfig
	}
	ssrfClient, err := ssrf.New(cfg)
	if err != nil {
		return nil, internalError("build MCP SSRF client", err)
	}
	if err := ssrfClient.ValidateURL(ctx, endpoint); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		if errors.Is(err, ssrf.ErrBlocked) {
			return nil, badRequest("MCP server URL is not allowed")
		}
		return nil, unavailable("MCP server endpoint is unavailable")
	}

	headers, secrets, err := s.resolveConnectorMCPCredentials(ctx, actor, connector, linkID)
	if err != nil {
		return nil, err
	}
	return &connectorMCPTarget{
		endpoint:   endpoint,
		headers:    headers,
		secrets:    secrets,
		ssrfClient: ssrfClient,
	}, nil
}

func (s *ConnectorToolService) resolveConnectorMCPCredentials(
	ctx context.Context,
	actor Actor,
	connector *store.ConnectorRecord,
	linkID string,
) (http.Header, []string, error) {
	headers := make(http.Header)
	secrets := make([]string, 0)
	requestedLink := strings.TrimSpace(linkID)

	if connector.HasCredentials {
		if s.cipher == nil {
			return nil, nil, failedPrecondition("secure secret storage is unavailable")
		}
		ciphertext, ok, err := s.scopeStoreForConnector(actor, connector).
			GetVisibleCredentialsCiphertext(ctx, connector.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, notFound("connector not found")
		}
		if err != nil {
			return nil, nil, mapStoreError("get connector credentials", err)
		}
		if !ok {
			if err := missingCredentialPrecondition(connector, requestedLink); err != nil {
				return nil, nil, err
			}
		} else {
			plaintext, err := s.cipher.Decrypt(ciphertext)
			if err != nil {
				return nil, nil, failedPrecondition("connector credentials are unreadable")
			}
			var stored map[string]any
			if err := json.Unmarshal([]byte(plaintext), &stored); err != nil || stored == nil {
				return nil, nil, failedPrecondition("connector credentials are unreadable")
			}
			credType, _ := stored["type"].(string)
			if credType == "oauth2" {
				credentials, err := selectOAuthMCPCredentials(stored, requestedLink)
				if err != nil {
					return nil, nil, err
				}
				oauthSecrets, err := applyOAuthCredentials(headers, credentials, s.now())
				if err != nil {
					return nil, nil, err
				}
				secrets = append(secrets, oauthSecrets...)
			} else {
				if requestedLink != "" {
					return nil, nil, notFound("connector account not found")
				}
				staticSecrets, err := applyStaticCredentials(headers, credType, stored)
				if err != nil {
					return nil, nil, err
				}
				secrets = append(secrets, staticSecrets...)
			}
		}
	} else {
		if err := missingCredentialPrecondition(connector, requestedLink); err != nil {
			return nil, nil, err
		}
	}

	if raw, ok := connector.Metadata["customHeaders"]; ok && raw != nil {
		custom, ok := raw.(map[string]any)
		if !ok {
			return nil, nil, failedPrecondition("connector credentials are invalid")
		}
		for key, value := range custom {
			text, ok := value.(string)
			if !ok {
				return nil, nil, failedPrecondition("connector credentials are invalid")
			}
			if err := setConnectorHeader(headers, key, text); err != nil {
				return nil, nil, err
			}
			if text != "" {
				secrets = append(secrets, text)
			}
		}
	}
	return headers, secrets, nil
}

func missingCredentialPrecondition(
	connector *store.ConnectorRecord,
	requestedLink string,
) error {
	if requestedLink != "" {
		return failedPrecondition("connector credentials are missing")
	}
	if len(connector.OIDCConfig) > 0 {
		return failedPrecondition("connector credentials are missing; reconnect this connector")
	}
	return nil
}

func selectOAuthMCPCredentials(
	stored map[string]any,
	requestedLink string,
) (map[string]any, error) {
	rawAccounts, hasAccounts := stored["accounts"]
	if !hasAccounts {
		if requestedLink != "" && requestedLink != integrationcore.LegacyConnectorLinkID {
			return nil, notFound("connector account not found")
		}
		return stored, nil
	}
	encoded, err := json.Marshal(rawAccounts)
	if err != nil {
		return nil, failedPrecondition("connector credentials are unreadable")
	}
	var accounts []storedMCPOAuthAccount
	if err := json.Unmarshal(encoded, &accounts); err != nil {
		return nil, failedPrecondition("connector credentials are unreadable")
	}
	if len(accounts) == 0 {
		return nil, failedPrecondition("connector credentials are missing")
	}
	var selected *storedMCPOAuthAccount
	if requestedLink != "" {
		for index := range accounts {
			if accounts[index].ID == requestedLink {
				selected = &accounts[index]
				break
			}
		}
		if selected == nil {
			return nil, notFound("connector account not found")
		}
	} else {
		for index := range accounts {
			if accounts[index].Status == integrationcore.ConnectorLinkStatusConnected {
				selected = &accounts[index]
				break
			}
		}
		if selected == nil {
			selected = &accounts[0]
		}
	}
	if selected.Status == integrationcore.ConnectorLinkStatusError {
		return nil, failedPrecondition("connector account is unavailable; reconnect this connector")
	}
	if selected.Credentials == nil {
		return nil, failedPrecondition("connector credentials are missing")
	}
	return selected.Credentials, nil
}

func applyOAuthCredentials(
	headers http.Header,
	credentials map[string]any,
	now time.Time,
) ([]string, error) {
	accessToken, ok := credentials["accessToken"].(string)
	if !ok || strings.TrimSpace(accessToken) == "" {
		return nil, failedPrecondition("connector credentials are missing")
	}
	if refreshState, ok := credentials["refreshState"].(map[string]any); ok {
		if status, _ := refreshState["status"].(string); status == "reconnect_required" {
			return nil, failedPrecondition("connector authorization requires reconnection")
		}
	}
	if rawExpires, ok := credentials["expiresAt"]; ok && rawExpires != nil {
		expiresAt, valid := numericMillis(rawExpires)
		if !valid {
			return nil, failedPrecondition("connector credentials are invalid")
		}
		if expiresAt > 0 && expiresAt <= now.UnixMilli() {
			return nil, failedPrecondition("connector authorization has expired; reconnect this connector")
		}
	}
	if err := setConnectorHeader(headers, "Authorization", "Bearer "+accessToken); err != nil {
		return nil, err
	}
	secrets := []string{accessToken}
	if refreshToken, ok := credentials["refreshToken"].(string); ok && refreshToken != "" {
		secrets = append(secrets, refreshToken)
	}
	if clientSecret, ok := credentials["clientSecret"].(string); ok && clientSecret != "" {
		secrets = append(secrets, clientSecret)
	}
	return secrets, nil
}

func applyStaticCredentials(
	headers http.Header,
	credType string,
	stored map[string]any,
) ([]string, error) {
	secrets := make([]string, 0)
	switch credType {
	case "bearer":
		token, ok := stored["token"].(string)
		if !ok || strings.TrimSpace(token) == "" {
			return nil, failedPrecondition("connector credentials are missing")
		}
		if err := setConnectorHeader(headers, "Authorization", "Bearer "+token); err != nil {
			return nil, err
		}
		secrets = append(secrets, token)
	case "apikey":
		apiKey, ok := stored["apiKey"].(string)
		if !ok || strings.TrimSpace(apiKey) == "" {
			return nil, failedPrecondition("connector credentials are missing")
		}
		if err := setConnectorHeader(headers, "Authorization", "Bearer "+apiKey); err != nil {
			return nil, err
		}
		secrets = append(secrets, apiKey)
	case "header":
		rawHeaders, ok := stored["headers"].(map[string]any)
		if !ok || len(rawHeaders) == 0 {
			return nil, failedPrecondition("connector credentials are invalid")
		}
		for key, value := range rawHeaders {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(key) == "" {
				return nil, failedPrecondition("connector credentials are invalid")
			}
			if err := setConnectorHeader(headers, key, text); err != nil {
				return nil, err
			}
			if text != "" {
				secrets = append(secrets, text)
			}
		}
	default:
		return nil, failedPrecondition("connector credentials are invalid")
	}
	return secrets, nil
}

func setConnectorHeader(headers http.Header, key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "\r\n: \t") ||
		strings.ContainsAny(value, "\r\n") {
		return failedPrecondition("connector credentials are invalid")
	}
	headers.Set(key, value)
	return nil
}

func numericMillis(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			asFloat, floatErr := typed.Float64()
			if floatErr != nil {
				return 0, false
			}
			return int64(asFloat), true
		}
		return parsed, true
	default:
		return 0, false
	}
}

func newConnectorMCPClient(target *connectorMCPTarget) (*mcp.Client, error) {
	parsed, err := url.Parse(target.endpoint)
	if err != nil {
		return nil, mcpInvalidArgumentError("invalid MCP endpoint URL")
	}
	mode := mcp.NegotiationAuto
	var transport mcp.Transport
	if strings.HasSuffix(strings.ToLower(parsed.Path), "/sse") {
		sse, err := mcp.NewSSETransport(mcp.SSETransportOptions{
			Endpoint: target.endpoint,
			Client:   target.ssrfClient.HTTPClient(),
			Headers:  target.headers,
		})
		if err != nil {
			return nil, err
		}
		transport = sse
		mode = mcp.NegotiationLegacy
	} else {
		httpTransport, err := mcp.NewStreamableHTTPTransport(mcp.HTTPTransportOptions{
			Endpoint: target.endpoint,
			Client:   target.ssrfClient.HTTPClient(),
			Headers:  target.headers,
		})
		if err != nil {
			return nil, err
		}
		transport = httpTransport
	}
	return mcp.NewClient(transport, mcp.ClientOptions{
		ClientInfo:      mcp.Implementation{Name: "lobehub-native-connector", Version: "1.0.0"},
		NegotiationMode: mode,
		Secrets:         target.secrets,
	}), nil
}

func mcpInvalidArgumentError(message string) error {
	return &mcp.Error{
		Kind:    mcp.ErrorKindInvalidArgument,
		Op:      "transport",
		Message: message,
	}
}

func (s *ConnectorToolService) listRemoteConnectorTools(
	ctx context.Context,
	target *connectorMCPTarget,
) ([]mcpcore.Tool, error) {
	client, err := newConnectorMCPClient(target)
	if err != nil {
		return nil, mapMCPError(err)
	}
	defer func() { _ = client.Close() }()
	if err := client.Initialize(ctx); err != nil {
		return nil, mapMCPError(err)
	}
	tools, err := client.ListAllTools(ctx, maxConnectorMCPListPages)
	if err != nil {
		return nil, mapMCPError(err)
	}
	return tools, nil
}

func buildRemoteSyncInputs(
	tools []mcpcore.Tool,
	keptMandatory map[string]bool,
) ([]SyncConnectorToolInput, error) {
	inputs := make([]SyncConnectorToolInput, 0, len(tools))
	for _, tool := range tools {
		var inputSchema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &inputSchema); err != nil || inputSchema == nil {
			return nil, unavailable("MCP server returned invalid tools")
		}
		var outputSchema map[string]any
		if len(tool.OutputSchema) > 0 && !mcpcore.IsNullRaw(tool.OutputSchema) {
			var decoded map[string]any
			if err := json.Unmarshal(tool.OutputSchema, &decoded); err == nil {
				outputSchema = decoded
			}
		}
		var description *string
		if tool.Description != "" {
			value := tool.Description
			description = &value
		}
		var metadata map[string]any
		if keptMandatory[tool.Name] {
			metadata = map[string]any{
				integrationcore.MandatoryApprovalMetadataKey: true,
			}
		}
		inputs = append(inputs, SyncConnectorToolInput{
			ToolName:     tool.Name,
			Description:  description,
			InputSchema:  inputSchema,
			OutputSchema: outputSchema,
			CRUDType:     integrationcore.InferConnectorToolCRUDType(tool.Name),
			Metadata:     metadata,
		})
	}
	return inputs, nil
}

func mapMCPToolCallResult(result *mcpcore.ToolCallResult) *ConnectorToolCallResult {
	if result == nil {
		return &ConnectorToolCallResult{}
	}
	out := &ConnectorToolCallResult{
		Content: make([]ConnectorToolContentBlock, 0, len(result.Content)),
		IsError: result.IsError,
	}
	for _, block := range result.Content {
		item := ConnectorToolContentBlock{
			Type:        block.Type,
			Text:        block.Text,
			Data:        block.Data,
			MimeType:    block.MimeType,
			URI:         block.URI,
			Name:        block.Name,
			Title:       block.Title,
			Description: block.Description,
			Size:        block.Size,
		}
		if block.Resource != nil {
			item.Resource = &ConnectorToolResourceContent{
				URI:      block.Resource.URI,
				MimeType: block.Resource.MimeType,
				Text:     block.Resource.Text,
				Blob:     block.Resource.Blob,
			}
		}
		out.Content = append(out.Content, item)
	}
	if len(result.StructuredContent) > 0 && !mcpcore.IsNullRaw(result.StructuredContent) {
		var value any
		if err := json.Unmarshal(result.StructuredContent, &value); err == nil {
			out.StructuredContent = value
		}
	}
	return out
}

func mapMCPError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	var inputRequired *mcp.InputRequiredError
	if errors.As(err, &inputRequired) {
		return failedPrecondition("MCP tool requires user input")
	}
	kind, ok := mcp.ErrorKindOf(err)
	if !ok {
		return unavailable("MCP server request failed")
	}
	switch kind {
	case mcp.ErrorKindTimeout:
		return context.DeadlineExceeded
	case mcp.ErrorKindCanceled:
		return context.Canceled
	case mcp.ErrorKindInvalidArgument:
		return badRequest("MCP request is invalid")
	case mcp.ErrorKindAuth:
		return failedPrecondition("MCP server authorization failed; reconnect this connector")
	case mcp.ErrorKindUnsupported:
		return failedPrecondition("MCP server operation is not supported")
	case mcp.ErrorKindUserDeclined:
		return failedPrecondition("MCP user declined the request")
	case mcp.ErrorKindConflict:
		return conflict("MCP elicitation state conflict")
	case mcp.ErrorKindNotFound:
		return notFound("MCP elicitation not found")
	case mcp.ErrorKindFailedPrecondition:
		return failedPrecondition("MCP request failed precondition")
	default:
		return unavailable("MCP server request failed")
	}
}

func metadataFlagTrue(metadata map[string]any, key string) bool {
	if metadata == nil {
		return false
	}
	value, ok := metadata[key]
	if !ok {
		return false
	}
	flag, ok := value.(bool)
	return ok && flag
}

func (s *ConnectorToolService) markConnectorError(
	ctx context.Context,
	actor Actor,
	connector *store.ConnectorRecord,
) {
	if ctx.Err() != nil {
		return
	}
	errorCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mcpErrorStatusTimeout)
	defer cancel()
	_, _ = s.scopeStoreForConnector(actor, connector).
		UpdateVisibleStatus(errorCtx, connector.ID, integrationcore.ConnectorStatusError)
}
