package assembly

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

const (
	// EnvDatabaseURL is the PostgreSQL connection string for lobe-core.
	EnvDatabaseURL = "DATABASE_URL"
	// EnvKeyVaultsSecret is the required active KeyVaults encryption/HMAC key.
	EnvKeyVaultsSecret = crypto.EnvKeyVaultsSecret
	// EnvKeyVaultsFallbackSecret optionally rotates the KeyVaults key.
	EnvKeyVaultsFallbackSecret = crypto.EnvKeyVaultsFallbackSecret
	// EnvAddr overrides the listen address (host:port). PORT/HOST are used as
	// a fallback when it is unset.
	EnvAddr = "LOBE_CORE_ADDR"
	// EnvPort is the fallback TCP port when EnvAddr is unset.
	EnvPort = "PORT"
	// EnvHost is the fallback TCP host when EnvAddr is unset.
	EnvHost = "HOST"
	// EnvShutdownTimeout bounds graceful HTTP shutdown.
	EnvShutdownTimeout = "LOBE_CORE_SHUTDOWN_TIMEOUT"
	// EnvTrustedProxies lists comma-separated trusted proxy IPs/CIDRs.
	EnvTrustedProxies = "LOBE_CORE_TRUSTED_PROXIES"
	// EnvTracingDir selects the local tracing payload store root when set.
	EnvTracingDir = "LOBE_CORE_TRACING_DIR"
	// EnvEnableTracingS3 mirrors the baseline S3 tracing toggle.
	EnvEnableTracingS3 = "ENABLE_LLM_GENERATION_TRACING_S3"
	// EnvNodeEnv mirrors NODE_ENV; "development" selects the file tracing store.
	EnvNodeEnv = "NODE_ENV"
	// EnvEnableOIDC is rejected explicitly until OIDC user/session stores land.
	EnvEnableOIDC = "ENABLE_OIDC"
	// EnvJWKSKey is rejected explicitly until OIDC user/session stores land.
	EnvJWKSKey = "JWKS_KEY"
	// EnvInternalJWKS optionally carries the RS256 JWKS JSON used to verify
	// hetero-operation internal Bearer tokens (HeteroOperationVerifier).
	EnvInternalJWKS = "LOBE_INTERNAL_JWKS"

	// DefaultAddr is used when no address, HOST, or PORT is configured.
	DefaultAddr = ":3010"
	// DefaultPort is the fallback PORT value.
	DefaultPort = "3010"
	// DefaultShutdownTimeout is the graceful shutdown budget.
	DefaultShutdownTimeout = 10 * time.Second

	// TracingStoreS3 stores payloads in S3 using the S3_* environment.
	TracingStoreS3 = "s3"
	// TracingStoreFile stores payloads below the local tracing directory.
	TracingStoreFile = "file"
	// TracingStoreDisabled leaves LLM tracing payload persistence disabled.
	TracingStoreDisabled = "disabled"
)

// ErrInvalidConfig matches every configuration error returned by LoadConfig
// and New.
var ErrInvalidConfig = errors.New("edge/assembly: invalid configuration")

// ConfigError describes one rejected configuration field. Messages contain
// only field names and fixed reasons; DSNs, keys, and other secret values are
// never formatted into the error.
type ConfigError struct {
	Field  string
	Reason string
}

// Error implements error.
func (e *ConfigError) Error() string {
	if e == nil {
		return ErrInvalidConfig.Error()
	}
	if e.Field == "" {
		return fmt.Sprintf("%s: %s", ErrInvalidConfig.Error(), e.Reason)
	}
	return fmt.Sprintf("%s: %s: %s", ErrInvalidConfig.Error(), e.Field, e.Reason)
}

// Unwrap lets errors.Is match ErrInvalidConfig.
func (e *ConfigError) Unwrap() error { return ErrInvalidConfig }

// Config is the validated runtime configuration. Database and KeyVaults values
// are intentionally unexported; String, GoString, and LogValue redact them.
type Config struct {
	// Addr is the TCP host:port listener address.
	Addr string
	// ShutdownTimeout bounds graceful shutdown.
	ShutdownTimeout time.Duration
	// TrustedProxies optionally lists trusted proxy IPs/CIDRs.
	TrustedProxies []string
	// TracingStoreMode is TracingStoreS3, TracingStoreFile, or
	// TracingStoreDisabled.
	TracingStoreMode string
	// TracingDir is the optional local tracing store base directory.
	TracingDir string

	databaseURL             string
	keyVaultsSecret         string
	keyVaultsFallbackSecret string
	internalJWKS            *authn.JWKS
}

// String returns a redacted summary safe for logs.
func (c Config) String() string {
	return fmt.Sprintf(
		"addr=%s tracing_store=%s shutdown_timeout=%s",
		c.Addr,
		c.TracingStoreMode,
		c.ShutdownTimeout,
	)
}

// GoString returns a redacted Go-syntax summary.
func (c Config) GoString() string {
	return fmt.Sprintf(
		"assembly.Config{Addr:%q, ShutdownTimeout:%s, TracingStoreMode:%q}",
		c.Addr,
		c.ShutdownTimeout,
		c.TracingStoreMode,
	)
}

// LogValue implements slog.LogValuer with secret fields omitted.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("addr", c.Addr),
		slog.String("tracing_store", c.TracingStoreMode),
		slog.Duration("shutdown_timeout", c.ShutdownTimeout),
		slog.Int("trusted_proxies", len(c.TrustedProxies)),
	)
}

// LoadConfigFromEnv loads and validates configuration from the process
// environment.
func LoadConfigFromEnv() (Config, error) {
	return LoadConfig(os.Getenv)
}

// LoadConfig reads and validates configuration using getenv. A nil getenv
// uses os.Getenv.
func LoadConfig(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	databaseURL := strings.TrimSpace(getenv(EnvDatabaseURL))
	activeSecret := getenv(EnvKeyVaultsSecret)
	missing := make([]string, 0, 2)
	if databaseURL == "" {
		missing = append(missing, EnvDatabaseURL)
	}
	if strings.TrimSpace(activeSecret) == "" {
		missing = append(missing, EnvKeyVaultsSecret)
	}
	if len(missing) > 0 {
		return Config{}, &ConfigError{
			Field:  strings.Join(missing, ","),
			Reason: "required environment variable(s) are not set",
		}
	}

	cfg := Config{
		ShutdownTimeout:         DefaultShutdownTimeout,
		databaseURL:             databaseURL,
		keyVaultsSecret:         activeSecret,
		keyVaultsFallbackSecret: getenv(EnvKeyVaultsFallbackSecret),
	}
	if rawJWKS := strings.TrimSpace(getenv(EnvInternalJWKS)); rawJWKS != "" {
		parsed, parseErr := authn.ParseJWKS([]byte(rawJWKS))
		if parseErr != nil {
			return Config{}, configError(EnvInternalJWKS, "must be a valid RS256 JWKS JSON document")
		}
		cfg.internalJWKS = parsed
	}

	addr, err := resolveAddr(getenv)
	if err != nil {
		return Config{}, err
	}
	cfg.Addr = addr

	if raw := strings.TrimSpace(getenv(EnvShutdownTimeout)); raw != "" {
		timeout, parseErr := time.ParseDuration(raw)
		if parseErr != nil || timeout <= 0 {
			return Config{}, configError(EnvShutdownTimeout, "must be a positive duration such as 10s")
		}
		cfg.ShutdownTimeout = timeout
	}

	if raw := strings.TrimSpace(getenv(EnvTrustedProxies)); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if proxy := strings.TrimSpace(part); proxy != "" {
				cfg.TrustedProxies = append(cfg.TrustedProxies, proxy)
			}
		}
	}

	if err := validateOIDCConfig(getenv); err != nil {
		return Config{}, err
	}

	mode, err := resolveTracingMode(getenv)
	if err != nil {
		return Config{}, err
	}
	cfg.TracingStoreMode = mode
	cfg.TracingDir = strings.TrimSpace(getenv(EnvTracingDir))

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if strings.TrimSpace(c.databaseURL) == "" {
		return configError(EnvDatabaseURL, "is required")
	}
	if _, err := pgxpool.ParseConfig(c.databaseURL); err != nil {
		return configError(EnvDatabaseURL, "must be a valid PostgreSQL connection string")
	}
	if strings.TrimSpace(c.keyVaultsSecret) == "" {
		return configError(EnvKeyVaultsSecret, "is required")
	}
	if _, err := newKeyVaultsGateKeeper(c); err != nil {
		return err
	}
	if reason := validateListenAddr(c.Addr); reason != "" {
		return configError(EnvAddr, reason)
	}
	if c.ShutdownTimeout <= 0 {
		return configError(EnvShutdownTimeout, "must be a positive duration such as 10s")
	}
	if _, err := authn.NewTrustedProxyConfig(c.TrustedProxies...); err != nil {
		return configError(EnvTrustedProxies, "must be a comma-separated list of IP addresses or CIDR ranges")
	}
	switch c.TracingStoreMode {
	case TracingStoreS3, TracingStoreFile, TracingStoreDisabled:
		return nil
	default:
		return configError("TracingStoreMode", "must be s3, file, or disabled")
	}
}

func newKeyVaultsGateKeeper(cfg Config) (*crypto.KeyVaultsGateKeeper, error) {
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(
		cfg.keyVaultsSecret,
		cfg.keyVaultsFallbackSecret,
	)
	if err == nil {
		return gateKeeper, nil
	}
	return nil, keyVaultsConfigError(err)
}

func keyVaultsConfigError(err error) error {
	field := EnvKeyVaultsSecret
	if strings.Contains(err.Error(), EnvKeyVaultsFallbackSecret) {
		field = EnvKeyVaultsFallbackSecret
	}
	switch {
	case errors.Is(err, crypto.ErrKeyVaultsSecretNotSet):
		return configError(field, "is required")
	case errors.Is(err, crypto.ErrInvalidBase64Secret):
		return configError(field, "must be valid base64")
	case errors.Is(err, crypto.ErrInvalidKeyLength):
		return configError(field, "must decode to 16, 24, or 32 bytes")
	default:
		return configError(field, "is not a valid KeyVaults secret")
	}
}

func resolveAddr(getenv func(string) string) (string, error) {
	raw := strings.TrimSpace(getenv(EnvAddr))
	if raw == "" {
		host := strings.TrimSpace(getenv(EnvHost))
		port := strings.TrimSpace(getenv(EnvPort))
		switch {
		case host == "" && port == "":
			raw = DefaultAddr
		case host == "":
			raw = ":" + port
		default:
			if port == "" {
				port = DefaultPort
			}
			raw = net.JoinHostPort(host, port)
		}
	}
	if reason := validateListenAddr(raw); reason != "" {
		return "", configError(EnvAddr, reason)
	}
	return raw, nil
}

func validateListenAddr(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "must not be empty"
	}
	if _, port, err := net.SplitHostPort(raw); err != nil {
		return "must be a valid host:port address"
	} else if port == "" {
		return "must include a port"
	} else if number, parseErr := strconv.Atoi(port); parseErr != nil || number < 0 || number > 65535 {
		return "port must be an integer between 0 and 65535"
	}
	return ""
}

func validateOIDCConfig(getenv func(string) string) error {
	raw := strings.TrimSpace(getenv(EnvEnableOIDC))
	enabled := raw != "" && raw != "0" && !strings.EqualFold(raw, "false")
	if enabled {
		return configError(
			EnvEnableOIDC,
			"OIDC authentication is not available in this build: the user-status and browser-session stores are not delivered",
		)
	}
	if strings.TrimSpace(getenv(EnvJWKSKey)) != "" {
		return configError(
			EnvJWKSKey,
			"OIDC authentication is not available in this build: the user-status and browser-session stores are not delivered",
		)
	}
	return nil
}

func resolveTracingMode(getenv func(string) string) (string, error) {
	switch strings.TrimSpace(getenv(EnvEnableTracingS3)) {
	case "", "0":
	case "1":
		return TracingStoreS3, nil
	default:
		return "", configError(EnvEnableTracingS3, "must be 1 or 0")
	}

	if strings.TrimSpace(getenv(EnvTracingDir)) != "" ||
		strings.TrimSpace(getenv(EnvNodeEnv)) == "development" {
		return TracingStoreFile, nil
	}
	return TracingStoreDisabled, nil
}

func configError(field, reason string) error {
	return &ConfigError{Field: field, Reason: reason}
}
