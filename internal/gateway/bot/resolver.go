package bot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	integrationapp "github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	integrationstore "github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

// SQLResolver resolves bot configs from the integration provider tables using
// the server-only runtime lookups added on top of the L3 stores.
type SQLResolver struct {
	DB     *sql.DB
	Cipher *integrationapp.KeyVaultCipher
	Clock  func() time.Time
}

// NewSQLResolver builds the resolver. It fails closed when db/cipher are nil.
func NewSQLResolver(
	db *sql.DB,
	gateKeeper *crypto.KeyVaultsGateKeeper,
	clock func() time.Time,
) (*SQLResolver, error) {
	if db == nil || gateKeeper == nil {
		return nil, fmt.Errorf("%w: database and KeyVaults gatekeeper are required", ErrInvalidConfig)
	}
	cipher, err := integrationapp.NewKeyVaultCipher(gateKeeper)
	if err != nil {
		return nil, err
	}
	if clock == nil {
		clock = time.Now
	}
	return &SQLResolver{DB: db, Cipher: cipher, Clock: clock}, nil
}

// ResolveBot resolves an enabled system provider, agent bot provider or
// messenger installation for platform/applicationID.
func (r *SQLResolver) ResolveBot(
	ctx context.Context,
	platform, applicationID string,
) (Config, error) {
	if r == nil || r.DB == nil || r.Cipher == nil {
		return Config{}, fmt.Errorf("%w: bot resolver is not configured", ErrInvalidConfig)
	}
	platform = strings.ToLower(strings.TrimSpace(platform))
	applicationID = strings.TrimSpace(applicationID)
	if platform == "" || applicationID == "" {
		return Config{}, fmt.Errorf("%w: platform and application id are required", ErrInvalidConfig)
	}
	now := r.Clock
	if now == nil {
		now = time.Now
	}
	systemStore := integrationstore.NewSystemBotProviderStore(r.DB, now)
	if system, err := systemStore.FindEnabledRuntimeByPlatform(ctx, platform); err == nil && system != nil {
		recordAppID := ""
		if system.ApplicationID != nil {
			recordAppID = strings.TrimSpace(*system.ApplicationID)
		}
		if recordAppID == "" || recordAppID == applicationID {
			creds, decryptErr := r.decryptCredentials(system.CredentialsCiphertext)
			if decryptErr != nil {
				return Config{}, decryptErr
			}
			return buildResolvedConfig(platform, firstNonEmptyString(applicationID, recordAppID, platform),
				"", "", system.Settings, creds, now), nil
		}
	} else if !errors.Is(err, integrationstore.ErrNotFound) {
		return Config{}, fmt.Errorf("%w: load system bot provider: %v", ErrInvalidConfig, err)
	}

	agentStore := integrationstore.NewAgentBotProviderStore(r.DB, integrationstore.AgentBotProviderStoreOptions{Clock: now})
	if provider, err := agentStore.FindEnabledRuntimeByPlatformAndApplication(ctx, platform, applicationID); err == nil && provider != nil {
		creds, decryptErr := r.decryptCredentials(provider.CredentialsCiphertext)
		if decryptErr != nil {
			return Config{}, decryptErr
		}
		return buildResolvedConfig(platform, applicationID, "", provider.UserID, provider.Settings, creds, now), nil
	} else if !errors.Is(err, integrationstore.ErrNotFound) {
		return Config{}, fmt.Errorf("%w: load agent bot provider: %v", ErrInvalidConfig, err)
	}

	installationStore := integrationstore.NewMessengerInstallationStore(r.DB, integrationstore.MessengerInstallationStoreOptions{Clock: now})
	if install, err := installationStore.FindRuntimeByTenant(ctx, platform, "", applicationID); err == nil && install != nil {
		creds, decryptErr := r.decryptCredentials(install.CredentialsCiphertext)
		if decryptErr != nil {
			return Config{}, decryptErr
		}
		return buildResolvedConfig(platform, applicationID, install.TenantID, "", install.Metadata, creds, now), nil
	} else if !errors.Is(err, integrationstore.ErrNotFound) {
		return Config{}, fmt.Errorf("%w: load messenger installation: %v", ErrInvalidConfig, err)
	}
	return Config{}, fmt.Errorf("%w: %s/%s", ErrNotRegistered, platform, applicationID)
}

func (r *SQLResolver) decryptCredentials(ciphertext string) (map[string]string, error) {
	creds := map[string]string{}
	if strings.TrimSpace(ciphertext) == "" {
		return creds, nil
	}
	plaintext, err := r.Cipher.Decrypt(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: decrypt bot credentials: %v", ErrInvalidConfig, err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(plaintext), &raw); err != nil {
		return nil, fmt.Errorf("%w: bot credentials are not a JSON object", ErrInvalidConfig)
	}
	for key, value := range raw {
		switch typed := value.(type) {
		case string:
			creds[key] = typed
		case float64, bool:
			creds[key] = fmt.Sprint(typed)
		case nil:
		default:
			encoded, _ := json.Marshal(typed)
			creds[key] = string(encoded)
		}
	}
	return creds, nil
}

func buildResolvedConfig(
	platform, applicationID, tenantID, userID string,
	settings map[string]any,
	credentials map[string]string,
	now func() time.Time,
) Config {
	cfg := Config{
		Platform:      platform,
		ApplicationID: applicationID,
		TenantID:      tenantID,
		UserID:        userID,
		Credentials:   credentials,
		Settings:      settings,
		Clock:         now,
	}
	if value, ok := settings["apiBaseUrl"].(string); ok {
		cfg.APIBaseURL = value
	}
	if cfg.APIBaseURL == "" {
		cfg.APIBaseURL = firstNonEmptyString(credentials["apiBaseUrl"], credentials["baseUrl"])
	}
	if value, ok := settings["deviceId"].(string); ok {
		cfg.DeviceID = value
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = firstNonEmptyString(credentials["desktopDeviceId"], credentials["deviceId"])
	}
	return cfg
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
