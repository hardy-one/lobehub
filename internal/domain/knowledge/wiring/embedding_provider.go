package wiring

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	modelproviders "github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const (
	// embeddingUserAgent mirrors LOBE_USER_AGENT in the frozen baseline.
	embeddingUserAgent = "lobehub/2.3.9"
	// embeddingResponseLimit bounds decoding and error-body reads.
	embeddingResponseLimit = 8 << 20
	// embeddingErrorBodyLimit bounds upstream error text included in errors.
	embeddingErrorBodyLimit = 4 << 10
	// embeddingDefaultTimeout is used when the caller did not inject a client.
	embeddingDefaultTimeout = 60 * time.Second
	// EnvAPIKeySelectMode mirrors API_KEY_SELECT_MODE.
	EnvAPIKeySelectMode = "API_KEY_SELECT_MODE"
)

var (
	// ErrEmbeddingProviderUnsupported reports a provider protocol this native
	// OpenAI-compatible adapter does not implement.
	ErrEmbeddingProviderUnsupported = errors.New(
		"knowledge/wiring: embedding provider protocol is not supported",
	)
	// ErrEmbeddingProviderConfigRequired reports missing provider/model/endpoint
	// or credentials configuration.
	ErrEmbeddingProviderConfigRequired = errors.New(
		"knowledge/wiring: embedding provider configuration is incomplete",
	)
)

// EmbeddingProviderError is a sanitized HTTP error returned by the upstream
// embedding endpoint (no credentials, bounded message).
type EmbeddingProviderError struct {
	Provider   string
	StatusCode int
	Message    string
}

// Error returns the provider/status/message without any secret value.
func (e *EmbeddingProviderError) Error() string {
	if e == nil {
		return "embedding provider request failed"
	}
	message := strings.TrimSpace(e.Message)
	if message == "" {
		message = http.StatusText(e.StatusCode)
	}
	if message == "" {
		return fmt.Sprintf("embedding provider %s returned status %d", e.Provider, e.StatusCode)
	}
	return fmt.Sprintf("embedding provider %s returned status %d: %s", e.Provider, e.StatusCode, message)
}

// EmbeddingRequestMetadata is the request metadata handed to the optional
// observer (the baseline passes metadata.trigger and user to model-runtime
// hooks alongside the embeddings payload).
type EmbeddingRequestMetadata struct {
	Dimensions  int
	Model       string
	Provider    string
	Trigger     string
	UserID      string
	WorkspaceID string
}

// EmbeddingObserver receives sanitized request metadata before an outbound
// embedding call. It must not block and must never log secrets.
type EmbeddingObserver func(ctx context.Context, metadata EmbeddingRequestMetadata)

// EmbeddingProviderRecord is the `ai_providers` row projection consumed for
// provider credentials/baseURL/settings.
type EmbeddingProviderRecord struct {
	KeyVaults string
	Settings  map[string]any
}

// EmbeddingProviderConfigReader loads one provider row for a caller scope.
// WorkspaceID empty selects personal mode.
type EmbeddingProviderConfigReader interface {
	GetEmbeddingProvider(
		ctx context.Context,
		userID string,
		workspaceID string,
		provider string,
	) (*EmbeddingProviderRecord, error)
}

// SQLEmbeddingProviderConfigReader reads ai_providers with the baseline
// buildWorkspaceWhere scope: personal = user_id + workspace_id IS NULL;
// workspace = workspace_id (provider rows have no visibility column).
type SQLEmbeddingProviderConfigReader struct {
	db *sql.DB
}

// NewSQLEmbeddingProviderConfigReader builds a provider config reader over db.
func NewSQLEmbeddingProviderConfigReader(
	db *sql.DB,
) *SQLEmbeddingProviderConfigReader {
	return &SQLEmbeddingProviderConfigReader{db: db}
}

// GetEmbeddingProvider returns (nil, nil) when the row does not exist.
func (r *SQLEmbeddingProviderConfigReader) GetEmbeddingProvider(
	ctx context.Context,
	userID string,
	workspaceID string,
	provider string,
) (*EmbeddingProviderRecord, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || r.db == nil {
		return nil, errors.New("knowledge/wiring: ai providers database is nil")
	}
	var (
		row     *sql.Row
		trimmed = strings.TrimSpace(workspaceID)
	)
	if trimmed == "" {
		row = r.db.QueryRowContext(
			ctx,
			`SELECT key_vaults, settings
			 FROM ai_providers
			 WHERE id = $1 AND user_id = $2 AND workspace_id IS NULL
			 LIMIT 1`,
			provider, userID,
		)
	} else {
		row = r.db.QueryRowContext(
			ctx,
			`SELECT key_vaults, settings
			 FROM ai_providers
			 WHERE id = $1 AND workspace_id = $2
			 LIMIT 1`,
			provider, trimmed,
		)
	}
	var (
		keyVaults sql.NullString
		settings  []byte
	)
	err := row.Scan(&keyVaults, &settings)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: read ai provider %s: %w", provider, err)
	}
	record := &EmbeddingProviderRecord{KeyVaults: keyVaults.String}
	if len(settings) > 0 && strings.TrimSpace(string(settings)) != "null" {
		var decoded map[string]any
		if decodeErr := json.Unmarshal(settings, &decoded); decodeErr == nil {
			record.Settings = decoded
		}
	}
	return record, nil
}

// EmbeddingKeyVaultsDecryptor decrypts an ai_providers.key_vaults payload.
type EmbeddingKeyVaultsDecryptor func(
	encryptedKeyVaults string,
	userID string,
) (map[string]any, error)

// EmbeddingProviderConfig configures the OpenAI-compatible embedding adapter.
// Zero values use the existing environment/keyVaults/deployment configuration.
type EmbeddingProviderConfig struct {
	// BaseURL overrides the provider base URL (the adapter appends
	// "/embeddings"). Operator-injected endpoints may be plain http for local
	// test servers.
	BaseURL string
	// Endpoint optionally sets the complete embeddings URL and takes precedence
	// over BaseURL.
	Endpoint string
	// APIKey optionally overrides KeyVaults/env credentials.
	APIKey string
	// HTTPClient optionally injects the HTTP client.
	HTTPClient *http.Client
	// Getenv optionally overrides os.Getenv.
	Getenv func(string) string
	// ProviderConfigs optionally overrides the default SQL ai_providers reader.
	ProviderConfigs EmbeddingProviderConfigReader
	// KeyVaultsDecryptor optionally overrides the KEY_VAULTS_SECRET gatekeeper.
	KeyVaultsDecryptor EmbeddingKeyVaultsDecryptor
	// OnRequest optionally observes sanitized request metadata (including the
	// baseline semantic_search trigger).
	OnRequest EmbeddingObserver
}

// OpenAICompatibleEmbeddingProvider implements app.SearchEmbeddingGenerator
// against an OpenAI-compatible `POST .../embeddings` endpoint, resolving the
// provider/model/dimensions/trigger supplied by the app layer and reading
// credentials from ai_providers KeyVaults or deployment environment config.
//
// It is immutable after construction and safe for concurrent use.
type OpenAICompatibleEmbeddingProvider struct {
	db     *sql.DB
	config EmbeddingProviderConfig
}

var _ app.SearchEmbeddingGenerator = (*OpenAICompatibleEmbeddingProvider)(nil)
var _ EmbeddingProvider = (*OpenAICompatibleEmbeddingProvider)(nil)

// NewOpenAICompatibleEmbeddingProvider builds the real embedding adapter over
// db. A nil db is accepted with an injected ProviderConfigs; otherwise a
// missing provider row falls back to environment configuration like the
// baseline initModelRuntimeFromDB path.
func NewOpenAICompatibleEmbeddingProvider(
	db *sql.DB,
	config EmbeddingProviderConfig,
) *OpenAICompatibleEmbeddingProvider {
	return &OpenAICompatibleEmbeddingProvider{db: db, config: config}
}

func (p *OpenAICompatibleEmbeddingProvider) getenv() func(string) string {
	if p != nil && p.config.Getenv != nil {
		return p.config.Getenv
	}
	return os.Getenv
}

func (p *OpenAICompatibleEmbeddingProvider) httpClient() *http.Client {
	if p != nil && p.config.HTTPClient != nil {
		return p.config.HTTPClient
	}
	return &http.Client{Timeout: embeddingDefaultTimeout}
}

func (p *OpenAICompatibleEmbeddingProvider) providerConfigReader() EmbeddingProviderConfigReader {
	if p == nil {
		return nil
	}
	if p.config.ProviderConfigs != nil {
		return p.config.ProviderConfigs
	}
	if p.db != nil {
		return NewSQLEmbeddingProviderConfigReader(p.db)
	}
	return nil
}

func (p *OpenAICompatibleEmbeddingProvider) keyVaultsDecryptor() EmbeddingKeyVaultsDecryptor {
	if p != nil && p.config.KeyVaultsDecryptor != nil {
		return p.config.KeyVaultsDecryptor
	}
	return defaultKeyVaultsDecryptor
}

func defaultKeyVaultsDecryptor(
	encryptedKeyVaults string,
	userID string,
) (map[string]any, error) {
	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		return nil, err
	}
	return gateKeeper.DecryptUserKeyVaults(encryptedKeyVaults, userID, nil)
}

// Embed generates query embeddings through the configured provider endpoint.
// Provider/model/dimensions/trigger come from params; errors are returned
// unwrapped only for context cancellation, and otherwise as typed/sanitized
// errors that app captures as vector-path errors.
func (p *OpenAICompatibleEmbeddingProvider) Embed(
	ctx context.Context,
	params app.EmbeddingParams,
) (app.EmbeddingResponse, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return app.EmbeddingResponse{}, err
	}
	if p == nil {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"%w: nil embedding provider receiver", ErrEmbeddingProviderConfigRequired,
		)
	}
	provider := strings.TrimSpace(params.Provider)
	model := strings.TrimSpace(params.Model)
	if provider == "" || model == "" {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"%w: provider and model are required", ErrEmbeddingProviderConfigRequired,
		)
	}

	record, err := p.loadProviderRecord(ctx, params)
	if err != nil {
		return app.EmbeddingResponse{}, err
	}
	keyVaults := p.decryptProviderKeyVaults(params, record)
	runtimeProvider, supported, err := resolveEmbeddingRuntimeProvider(provider, record)
	if err != nil {
		return app.EmbeddingResponse{}, err
	}
	if !supported {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"%w: provider %s resolves to %s", ErrEmbeddingProviderUnsupported, provider, runtimeProvider,
		)
	}

	payloadBaseURL := embeddingPayloadBaseURL(runtimeProvider, keyVaults)
	useServerConfig := embeddingUseServerConfig(provider, runtimeProvider, payloadBaseURL)
	apiKey, err := p.resolveEmbeddingAPIKey(params, keyVaults, runtimeProvider, useServerConfig)
	if err != nil {
		return app.EmbeddingResponse{}, err
	}
	endpoint, err := p.resolveEmbeddingEndpoint(
		provider, runtimeProvider, payloadBaseURL, useServerConfig,
	)
	if err != nil {
		return app.EmbeddingResponse{}, err
	}

	if p.config.OnRequest != nil {
		p.config.OnRequest(ctx, EmbeddingRequestMetadata{
			Dimensions:  params.Dimensions,
			Model:       model,
			Provider:    provider,
			Trigger:     params.Trigger,
			UserID:      params.UserID,
			WorkspaceID: params.WorkspaceID,
		})
	}

	var input any = params.Input
	if len(params.Inputs) > 0 {
		input = params.Inputs
	}
	requestBody := map[string]any{
		"encoding_format": "float",
		"input":           input,
		"model":           model,
	}
	if params.Dimensions > 0 {
		requestBody["dimensions"] = params.Dimensions
	}
	if params.UserID != "" {
		requestBody["user"] = params.UserID
	}
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"knowledge/wiring: encode embedding request: %w", err,
		)
	}

	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, endpoint, bytes.NewReader(encoded),
	)
	if err != nil {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"knowledge/wiring: build embedding request for provider %s: %w", provider, err,
		)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", embeddingUserAgent)
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}

	response, err := p.httpClient().Do(request)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return app.EmbeddingResponse{}, ctxErr
		}
		return app.EmbeddingResponse{}, fmt.Errorf(
			"knowledge/wiring: embedding request for provider %s failed: %w", provider, err,
		)
	}
	defer func() { _ = response.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(response.Body, embeddingResponseLimit))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return app.EmbeddingResponse{}, ctxErr
		}
		return app.EmbeddingResponse{}, fmt.Errorf(
			"knowledge/wiring: read embedding response for provider %s: %w", provider, err,
		)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return app.EmbeddingResponse{}, ctxErr
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return app.EmbeddingResponse{}, &EmbeddingProviderError{
			Provider:   provider,
			StatusCode: response.StatusCode,
			Message:    extractEmbeddingErrorMessage(body, apiKey),
		}
	}

	var decoded struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return app.EmbeddingResponse{}, fmt.Errorf(
			"knowledge/wiring: decode embedding response for provider %s: %w", provider, err,
		)
	}
	if len(decoded.Data) == 0 {
		return app.EmbeddingResponse{}, nil
	}
	embeddings := make([][]float32, len(decoded.Data))
	for index, item := range decoded.Data {
		vector := make([]float32, len(item.Embedding))
		for i, value := range item.Embedding {
			vector[i] = float32(value)
		}
		embeddings[index] = vector
	}
	return app.EmbeddingResponse{Embeddings: embeddings}, nil
}

func (p *OpenAICompatibleEmbeddingProvider) loadProviderRecord(
	ctx context.Context,
	params app.EmbeddingParams,
) (*EmbeddingProviderRecord, error) {
	reader := p.providerConfigReader()
	if reader == nil {
		return nil, nil
	}
	record, err := reader.GetEmbeddingProvider(
		ctx, params.UserID, params.WorkspaceID, strings.TrimSpace(params.Provider),
	)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	return record, nil
}

func (p *OpenAICompatibleEmbeddingProvider) decryptProviderKeyVaults(
	params app.EmbeddingParams,
	record *EmbeddingProviderRecord,
) map[string]any {
	if record == nil || strings.TrimSpace(record.KeyVaults) == "" {
		return map[string]any{}
	}
	decryptor := p.keyVaultsDecryptor()
	if decryptor == nil {
		return map[string]any{}
	}
	decrypted, err := decryptor(record.KeyVaults, params.UserID)
	if err != nil || decrypted == nil {
		// The baseline AiProviderModel.getAiProviderById catches decryption
		// failures and continues with empty keyVaults (falling back to env).
		return map[string]any{}
	}
	return decrypted
}

func resolveEmbeddingRuntimeProvider(
	provider string,
	record *EmbeddingProviderRecord,
) (string, bool, error) {
	if manifest, ok := embeddingProviderManifest(provider); ok {
		switch manifest.Protocol {
		case modelproviders.ProtocolOpenAIChat, modelproviders.ProtocolOpenAIResponses:
			return provider, true, nil
		default:
			return provider, false, nil
		}
	}
	sdkType := "openai"
	if record != nil && record.Settings != nil {
		if value, ok := record.Settings["sdkType"].(string); ok && strings.TrimSpace(value) != "" {
			sdkType = strings.TrimSpace(value)
		}
	}
	if sdkType == "openai" {
		return "openai", true, nil
	}
	return sdkType, false, nil
}

func embeddingUseServerConfig(
	provider string,
	runtimeProvider string,
	payloadBaseURL string,
) bool {
	if payloadBaseURL != "" {
		return false
	}
	// Deployment credentials are valid only for builtin providers with no
	// user-supplied base URL, matching canUseServerProviderConfig.
	_, builtin := embeddingProviderManifest(provider)
	return builtin && runtimeProvider == provider
}
func embeddingPayloadBaseURL(runtimeProvider string, keyVaults map[string]any) string {
	if runtimeProvider == "azure" {
		if value := mapString(keyVaults, "baseURL"); value != "" {
			return value
		}
		return mapString(keyVaults, "endpoint")
	}
	return mapString(keyVaults, "baseURL")
}

func (p *OpenAICompatibleEmbeddingProvider) resolveEmbeddingAPIKey(
	params app.EmbeddingParams,
	keyVaults map[string]any,
	runtimeProvider string,
	useServerConfig bool,
) (string, error) {
	getenv := p.getenv()
	rawKey := strings.TrimSpace(p.config.APIKey)
	if rawKey == "" {
		rawKey = strings.TrimSpace(mapString(keyVaults, "apiKey"))
	}
	if rawKey == "" && useServerConfig {
		rawKey = strings.TrimSpace(getenv(strings.ToUpper(runtimeProvider) + "_API_KEY"))
	}
	if rawKey == "" {
		return "", fmt.Errorf(
			"%w: API key not configured for provider %s",
			ErrEmbeddingProviderConfigRequired, params.Provider,
		)
	}
	return pickEmbeddingAPIKey(rawKey, getenv), nil
}

func (p *OpenAICompatibleEmbeddingProvider) resolveEmbeddingEndpoint(
	provider string,
	runtimeProvider string,
	payloadBaseURL string,
	useServerConfig bool,
) (string, error) {
	if p.config.Endpoint != "" {
		endpoint, err := validateEmbeddingEndpoint(p.config.Endpoint)
		if err != nil {
			return "", err
		}
		return endpoint, nil
	}
	baseURL := strings.TrimSpace(p.config.BaseURL)
	if baseURL == "" {
		baseURL = payloadBaseURL
	}
	getenv := p.getenv()
	if baseURL == "" && useServerConfig {
		if runtimeProvider == "azure" {
			baseURL = strings.TrimSpace(getenv("AZURE_ENDPOINT"))
		} else {
			baseURL = strings.TrimSpace(getenv(strings.ToUpper(runtimeProvider) + "_PROXY_URL"))
		}
	}
	manifest, manifestOK := embeddingProviderManifest(provider)
	if baseURL == "" && manifestOK {
		baseURL = manifest.DefaultBaseURL
	}
	if baseURL == "" {
		return "", fmt.Errorf(
			"%w: base URL not configured for provider %s",
			ErrEmbeddingProviderConfigRequired, provider,
		)
	}
	if runtimeProvider == "azure" {
		baseURL = normalizeAzureEmbeddingBaseURL(baseURL)
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/embeddings"
	return validateEmbeddingEndpoint(endpoint)
}

func normalizeAzureEmbeddingBaseURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return raw
	}
	path := strings.TrimRight(parsed.Path, "/")
	hasOpenAISegment := false
	for _, segment := range strings.Split(strings.Trim(path, "/"), "/") {
		if segment == "openai" {
			hasOpenAISegment = true
			break
		}
	}
	if hasOpenAISegment {
		parsed.Path = "/openai/v1"
	} else if path == "" {
		parsed.Path = "/openai/v1"
	} else {
		parsed.Path = path + "/openai/v1"
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/")
}

func validateEmbeddingEndpoint(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf(
			"%w: embedding endpoint must be an absolute http(s) URL",
			ErrEmbeddingProviderConfigRequired,
		)
	}
	return parsed.String(), nil
}

func extractEmbeddingErrorMessage(body []byte, apiKey string) string {
	if len(body) > embeddingErrorBodyLimit {
		body = body[:embeddingErrorBodyLimit]
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return ""
	}
	var payload struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		switch value := payload.Error.(type) {
		case string:
			text = value
		case map[string]any:
			if message, ok := value["message"].(string); ok && strings.TrimSpace(message) != "" {
				text = message
			}
		}
		if text == "" && strings.TrimSpace(payload.Message) != "" {
			text = payload.Message
		}
	}
	if apiKey != "" {
		text = strings.ReplaceAll(text, apiKey, "[redacted]")
	}
	const maxMessageBytes = 512
	if len(text) > maxMessageBytes {
		text = text[:maxMessageBytes] + "..."
	}
	return text
}

func mapString(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	value, ok := values[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

var (
	apiKeyTurnCounter   atomic.Uint64
	providerManifestMu  sync.Once
	providerManifest    *modelproviders.Registry
	providerManifestErr error
)

func loadEmbeddingProviderRegistry() (*modelproviders.Registry, error) {
	providerManifestMu.Do(func() {
		providerManifest, providerManifestErr = modelproviders.Load()
	})
	return providerManifest, providerManifestErr
}

func embeddingProviderManifest(id string) (modelproviders.Provider, bool) {
	registry, err := loadEmbeddingProviderRegistry()
	if err != nil || registry == nil {
		return modelproviders.Provider{}, false
	}
	return registry.Get(id)
}

func pickEmbeddingAPIKey(rawKeys string, getenv func(string) string) string {
	parts := strings.Split(rawKeys, ",")
	keys := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			keys = append(keys, part)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	if len(keys) == 1 {
		return keys[0]
	}
	mode := "random"
	if getenv != nil {
		if configured := strings.TrimSpace(getenv(EnvAPIKeySelectMode)); configured != "" {
			mode = configured
		}
	}
	switch mode {
	case "turn":
		index := apiKeyTurnCounter.Add(1) - 1
		return keys[index%uint64(len(keys))]
	case "random":
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(keys))))
		if err != nil {
			return keys[0]
		}
		return keys[index.Int64()]
	default:
		return keys[0]
	}
}
