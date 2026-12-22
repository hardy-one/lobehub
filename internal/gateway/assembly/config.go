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
	gatewayauth "github.com/hardy-one/lobehub-native/internal/gateway/auth"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	EnvAddr                    = "LOBE_GATEWAY_ADDR"
	EnvGRPCAddr                = "LOBE_GATEWAY_GRPC_ADDR"
	EnvShutdownTimeout         = "LOBE_GATEWAY_SHUTDOWN_TIMEOUT"
	EnvDatabaseURL             = "DATABASE_URL"
	EnvKeyVaultsSecret         = crypto.EnvKeyVaultsSecret
	EnvKeyVaultsFallbackSecret = crypto.EnvKeyVaultsFallbackSecret
	EnvJWKSKey                 = "JWKS_KEY"
	EnvEnableOIDC              = "ENABLE_OIDC"
	EnvOIDCIssuer              = "OIDC_ISSUER"
	EnvOIDCAudiences           = "OIDC_AUDIENCES"
	EnvCookiePrefix            = "AUTH_COOKIE_PREFIX"
	EnvCookieSecure            = "LOBE_GATEWAY_AUTH_COOKIE_SECURE"
	EnvTrustedProxies          = "LOBE_GATEWAY_TRUSTED_PROXIES"
	EnvHeartbeat               = "LOBE_GATEWAY_HEARTBEAT_INTERVAL"
	EnvSubscriberQueue         = "LOBE_GATEWAY_SUBSCRIBER_QUEUE"
	EnvWSReadLimit             = "LOBE_GATEWAY_WS_READ_LIMIT"
	EnvCoreGRPCAddr            = "LOBE_GATEWAY_CORE_GRPC_ADDR"
	EnvRunnerURL               = "LOBE_GATEWAY_RUNNER_URL"

	EnvStandardWebhookSecret   = "LOBE_GATEWAY_WEBHOOK_STANDARD_SECRET"
	EnvLobeHubWebhookSecret    = "LOBE_GATEWAY_WEBHOOK_LOBEHUB_SECRET"
	EnvSlackSigningSecret      = "LOBE_GATEWAY_WEBHOOK_SLACK_SIGNING_SECRET"
	EnvFeishuVerificationToken = "LOBE_GATEWAY_WEBHOOK_FEISHU_VERIFICATION_TOKEN"
	EnvFeishuAppSecret         = "LOBE_GATEWAY_WEBHOOK_FEISHU_APP_SECRET"
	EnvFeishuEncryptKey        = "LOBE_GATEWAY_WEBHOOK_FEISHU_ENCRYPT_KEY"
	EnvDingTalkClientSecret    = "LOBE_GATEWAY_WEBHOOK_DINGTALK_CLIENT_SECRET"
	EnvWeComSecret             = "LOBE_GATEWAY_WEBHOOK_WECOM_SECRET"
	EnvTelegramSecretToken     = "LOBE_GATEWAY_WEBHOOK_TELEGRAM_SECRET_TOKEN"
	EnvLineChannelSecret       = "LOBE_GATEWAY_WEBHOOK_LINE_CHANNEL_SECRET"
	EnvQQClientSecret          = "LOBE_GATEWAY_WEBHOOK_QQ_CLIENT_SECRET"
	EnvDiscordPublicKeyHex     = "LOBE_GATEWAY_WEBHOOK_DISCORD_PUBLIC_KEY_HEX"
	EnvWeChatServiceToken      = "LOBE_GATEWAY_WEBHOOK_WECHAT_SERVICE_TOKEN"

	DefaultAddr              = ":8788"
	DefaultGRPCAddr          = ":8789"
	DefaultShutdownTimeout   = 10 * time.Second
	DefaultHeartbeatInterval = 15 * time.Second
	DefaultSubscriberQueue   = 64
	DefaultWSReadLimit       = 1 << 20
)

var ErrInvalidConfig = errors.New("gateway/assembly: invalid configuration")

// ConfigError identifies a rejected field without including secret values.
type ConfigError struct {
	Field  string
	Reason string
}

func (e *ConfigError) Error() string {
	if e == nil {
		return ErrInvalidConfig.Error()
	}
	if e.Field == "" {
		return ErrInvalidConfig.Error() + ": " + e.Reason
	}
	return fmt.Sprintf("%s: %s: %s", ErrInvalidConfig.Error(), e.Field, e.Reason)
}

func (e *ConfigError) Unwrap() error { return ErrInvalidConfig }

// Config is the validated gateway configuration. Secrets are unexported and
// omitted from logs.
type Config struct {
	Addr              string
	GRPCAddr          string
	ShutdownTimeout   time.Duration
	HeartbeatInterval time.Duration
	SubscriberQueue   int
	WSReadLimit       int64
	CoreGRPCAddr      string
	RunnerURL         string
	TrustedProxies    []string
	EnableOIDC        bool
	OIDCIssuer        string
	OIDCAudiences     []string
	CookiePrefix      string
	CookieSecure      bool
	WebhookSecrets    gatewayauth.WebhookSecrets

	databaseURL string
	keyVaults   crypto.KeyVaultsSecrets
	gateKeeper  *crypto.KeyVaultsGateKeeper
	jwks        *authn.JWKS
	redisConfig platformredis.Config
}

func (c Config) String() string {
	return fmt.Sprintf(
		"addr=%s grpc_addr=%s shutdown_timeout=%s heartbeat=%s oidc=%t",
		c.Addr,
		c.GRPCAddr,
		c.ShutdownTimeout,
		c.HeartbeatInterval,
		c.EnableOIDC,
	)
}

func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("addr", c.Addr),
		slog.String("grpc_addr", c.GRPCAddr),
		slog.Duration("shutdown_timeout", c.ShutdownTimeout),
		slog.Duration("heartbeat", c.HeartbeatInterval),
		slog.Bool("oidc", c.EnableOIDC),
		slog.Int("subscriber_queue", c.SubscriberQueue),
	)
}

// LoadConfigFromEnv loads the gateway configuration from the process
// environment.
func LoadConfigFromEnv() (Config, error) {
	return LoadConfig(os.Getenv)
}

// LoadConfig parses and validates configuration from getenv.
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
	redisConfig := platformredis.ConfigFromLookup(func(name string) (string, bool) {
		value := getenv(name)
		return value, value != ""
	})
	if !redisConfig.Enabled() {
		return Config{}, &ConfigError{
			Field:  "REDIS_URL",
			Reason: "Redis is required for the resumable event bus and device presence",
		}
	}

	cfg := Config{
		Addr:              DefaultAddr,
		GRPCAddr:          DefaultGRPCAddr,
		ShutdownTimeout:   DefaultShutdownTimeout,
		HeartbeatInterval: DefaultHeartbeatInterval,
		SubscriberQueue:   DefaultSubscriberQueue,
		WSReadLimit:       DefaultWSReadLimit,
		CookiePrefix:      strings.TrimSpace(getenv(EnvCookiePrefix)),
		CookieSecure:      parseBool(getenv(EnvCookieSecure)),
		OIDCIssuer:        strings.TrimSpace(getenv(EnvOIDCIssuer)),
		TrustedProxies:    splitCSV(getenv(EnvTrustedProxies)),
		OIDCAudiences:     splitCSV(getenv(EnvOIDCAudiences)),
		databaseURL:       databaseURL,
		keyVaults: crypto.ResolveKeyVaultsSecrets(
			activeSecret,
			getenv(EnvKeyVaultsFallbackSecret),
		),
		redisConfig: redisConfig,
	}
	if value := strings.TrimSpace(getenv(EnvAddr)); value != "" {
		cfg.Addr = value
	}
	cfg.CoreGRPCAddr = strings.TrimSpace(getenv(EnvCoreGRPCAddr))
	cfg.RunnerURL = strings.TrimSpace(getenv(EnvRunnerURL))
	if value := strings.TrimSpace(getenv(EnvGRPCAddr)); value != "" {
		cfg.GRPCAddr = value
	}
	if raw := strings.TrimSpace(getenv(EnvShutdownTimeout)); raw != "" {
		duration, err := time.ParseDuration(raw)
		if err != nil || duration <= 0 {
			return Config{}, &ConfigError{Field: EnvShutdownTimeout, Reason: "must be a positive duration"}
		}
		cfg.ShutdownTimeout = duration
	}
	if raw := strings.TrimSpace(getenv(EnvHeartbeat)); raw != "" {
		duration, err := time.ParseDuration(raw)
		if err != nil || duration <= 0 {
			return Config{}, &ConfigError{Field: EnvHeartbeat, Reason: "must be a positive duration"}
		}
		cfg.HeartbeatInterval = duration
	}
	if raw := strings.TrimSpace(getenv(EnvSubscriberQueue)); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil || size <= 0 || size > 100_000 {
			return Config{}, &ConfigError{Field: EnvSubscriberQueue, Reason: "must be a positive integer"}
		}
		cfg.SubscriberQueue = size
	}
	if raw := strings.TrimSpace(getenv(EnvWSReadLimit)); raw != "" {
		limit, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || limit <= 0 {
			return Config{}, &ConfigError{Field: EnvWSReadLimit, Reason: "must be a positive byte count"}
		}
		cfg.WSReadLimit = limit
	}
	cfg.EnableOIDC = parseBool(getenv(EnvEnableOIDC))
	if raw := strings.TrimSpace(getenv(EnvJWKSKey)); raw != "" {
		jwks, err := authn.ParseJWKS([]byte(raw))
		if err != nil {
			return Config{}, &ConfigError{Field: EnvJWKSKey, Reason: "must be a valid RS256 JWKS JSON document"}
		}
		cfg.jwks = jwks
	}
	if cfg.EnableOIDC && cfg.jwks == nil {
		return Config{}, &ConfigError{Field: EnvJWKSKey, Reason: "is required when ENABLE_OIDC is enabled"}
	}
	cfg.WebhookSecrets = gatewayauth.WebhookSecrets{
		Standard:                getenv(EnvStandardWebhookSecret),
		LobeHub:                 getenv(EnvLobeHubWebhookSecret),
		SlackSigningSecret:      getenv(EnvSlackSigningSecret),
		FeishuVerificationToken: getenv(EnvFeishuVerificationToken),
		FeishuAppSecret:         getenv(EnvFeishuAppSecret),
		FeishuEncryptKey:        getenv(EnvFeishuEncryptKey),
		DingTalkClientSecret:    getenv(EnvDingTalkClientSecret),
		WeComSecret:             getenv(EnvWeComSecret),
		TelegramSecretToken:     getenv(EnvTelegramSecretToken),
		LineChannelSecret:       getenv(EnvLineChannelSecret),
		QQClientSecret:          getenv(EnvQQClientSecret),
		DiscordPublicKeyHex:     getenv(EnvDiscordPublicKeyHex),
		WeChatServiceToken:      getenv(EnvWeChatServiceToken),
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if strings.TrimSpace(c.databaseURL) == "" {
		return &ConfigError{Field: EnvDatabaseURL, Reason: "is required"}
	}
	if _, err := pgxpool.ParseConfig(c.databaseURL); err != nil {
		return &ConfigError{Field: EnvDatabaseURL, Reason: "must be a valid PostgreSQL connection string"}
	}
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(c.keyVaults.Active, c.keyVaults.Fallback)
	if err != nil {
		return &ConfigError{Field: EnvKeyVaultsSecret, Reason: "must be a valid base64 AES-GCM key"}
	}
	c.gateKeeper = gateKeeper
	if c.ShutdownTimeout <= 0 {
		return &ConfigError{Field: EnvShutdownTimeout, Reason: "must be positive"}
	}
	if c.HeartbeatInterval <= 0 {
		return &ConfigError{Field: EnvHeartbeat, Reason: "must be positive"}
	}
	if c.SubscriberQueue <= 0 {
		return &ConfigError{Field: EnvSubscriberQueue, Reason: "must be positive"}
	}
	if c.WSReadLimit <= 0 {
		return &ConfigError{Field: EnvWSReadLimit, Reason: "must be positive"}
	}
	if reason := validateAddr(c.Addr); reason != "" {
		return &ConfigError{Field: EnvAddr, Reason: reason}
	}
	if reason := validateAddr(c.GRPCAddr); reason != "" {
		return &ConfigError{Field: EnvGRPCAddr, Reason: reason}
	}
	if _, err := authn.NewTrustedProxyConfig(c.TrustedProxies...); err != nil {
		return &ConfigError{Field: EnvTrustedProxies, Reason: "must be comma-separated IPs or CIDRs"}
	}
	return nil
}

func validateAddr(addr string) string {
	host, portString, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "must be host:port"
	}
	if host != "" && net.ParseIP(host) == nil && strings.ContainsAny(host, " /") {
		return "must be a valid host or IP"
	}
	port, err := strconv.Atoi(portString)
	if err != nil || port < 0 || port > 65535 {
		return "must use a valid TCP port"
	}
	return ""
}

func parseBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func splitCSV(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
