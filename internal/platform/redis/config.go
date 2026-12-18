package redis

import (
	"crypto/tls"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// Default timeouts and circuit breaker settings aligned with
// apps/server/src/services/redis/client.ts.
const (
	DefaultPrefix                = "lobechat"
	DefaultAcquireTimeout        = 1500 * time.Millisecond
	DefaultConnectTimeout        = 1000 * time.Millisecond
	DefaultCommandTimeout        = 1000 * time.Millisecond
	DefaultCooldown              = 30 * time.Second
	DefaultPatientConnectTimeout = 2000 * time.Millisecond
	DefaultPatientCommandTimeout = 4000 * time.Millisecond
	DefaultInternalTimeout       = 1000 * time.Millisecond
)

// Config configures the platform Redis manager.
// Environment variable alignment matches packages/env/src/redis.ts and
// apps/server/src/modules/Redis/manager.ts.
type Config struct {
	// URL is REDIS_URL (e.g. redis://127.0.0.1:6379/0). Empty disables Redis.
	URL string
	// Prefix is REDIS_PREFIX. Defaults to "lobechat" when constructed via ConfigFromEnv.
	// An explicit empty Prefix disables the global prefix (namespaces still apply).
	Prefix string
	// Database is REDIS_DATABASE. Applied only when URL does not specify a DB path.
	Database *int
	// Username is REDIS_USERNAME. Applied only when URL does not specify a username.
	Username string
	// Password is REDIS_PASSWORD. Applied only when URL does not specify a password.
	Password string
	// TLS is REDIS_TLS ("true" or "1"). Applied when URL uses redis:// instead of rediss://.
	TLS bool
	// Disabled mirrors DISABLE_REDIS (any non-empty value disables Redis).
	Disabled bool
	// InternalURL is INTERNAL_REDIS_URL for private-network unprefixed Redis (edgeConfig).
	InternalURL string

	// AgentRuntimePrefix is empty in production (matching modules/AgentRuntime/redis.ts
	// which uses unprefixed wire keys such as tool_result:*). Tests may set this to
	// isolate real-Redis tests without touching existing keys.
	AgentRuntimePrefix string

	// Timeout and circuit-breaker tuning. Zero values fall back to baseline defaults.
	AcquireTimeout        time.Duration
	ConnectTimeout        time.Duration
	CommandTimeout        time.Duration
	Cooldown              time.Duration
	PatientConnectTimeout time.Duration
	PatientCommandTimeout time.Duration

	// Clock controls circuit-breaker cooldowns and domain timestamps.
	// Defaults to kernel.DefaultClock.
	Clock kernel.Clock
}

// ConfigFromEnv builds a Config from process environment variables matching Node's getRedisEnv().
func ConfigFromEnv() Config {
	return ConfigFromLookup(os.LookupEnv)
}

// ConfigFromLookup builds a Config from a custom lookup function (for deterministic tests).
func ConfigFromLookup(lookup func(string) (string, bool)) Config {
	get := func(key string) string {
		v, _ := lookup(key)
		return v
	}

	prefix := get("REDIS_PREFIX")
	if prefix == "" {
		prefix = DefaultPrefix
	}

	var db *int
	if rawDB := strings.TrimSpace(get("REDIS_DATABASE")); rawDB != "" {
		if parsed, err := strconv.Atoi(rawDB); err == nil {
			db = &parsed
		}
	}

	return Config{
		URL:                   get("REDIS_URL"),
		Prefix:                prefix,
		Database:              db,
		Username:              get("REDIS_USERNAME"),
		Password:              get("REDIS_PASSWORD"),
		TLS:                   parseBoolEnv(get("REDIS_TLS")),
		Disabled:              get("DISABLE_REDIS") != "",
		InternalURL:           strings.TrimSpace(get("INTERNAL_REDIS_URL")),
		AcquireTimeout:        DefaultAcquireTimeout,
		ConnectTimeout:        DefaultConnectTimeout,
		CommandTimeout:        DefaultCommandTimeout,
		Cooldown:              DefaultCooldown,
		PatientConnectTimeout: DefaultPatientConnectTimeout,
		PatientCommandTimeout: DefaultPatientCommandTimeout,
		Clock:                 kernel.DefaultClock,
	}
}

// Enabled reports whether main Redis is enabled.
func (c Config) Enabled() bool {
	return !c.Disabled && strings.TrimSpace(c.URL) != ""
}

func (c Config) withDefaults() Config {
	if c.AcquireTimeout <= 0 {
		c.AcquireTimeout = DefaultAcquireTimeout
	}
	if c.ConnectTimeout <= 0 {
		c.ConnectTimeout = DefaultConnectTimeout
	}
	if c.CommandTimeout <= 0 {
		c.CommandTimeout = DefaultCommandTimeout
	}
	if c.Cooldown <= 0 {
		c.Cooldown = DefaultCooldown
	}
	if c.PatientConnectTimeout <= 0 {
		c.PatientConnectTimeout = DefaultPatientConnectTimeout
	}
	if c.PatientCommandTimeout <= 0 {
		c.PatientCommandTimeout = DefaultPatientCommandTimeout
	}
	if c.Clock == nil {
		c.Clock = kernel.DefaultClock
	}
	return c
}

func parseBoolEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1":
		return true
	default:
		return false
	}
}

// parseRedisOptions parses a Redis URL and overlays Config credentials/db/TLS
// only when the URL did not already specify them (matching ioredis precedence).
func parseRedisOptions(rawURL string, cfg Config, applyEnvOverrides bool, connectTimeout, cmdTimeout time.Duration, maxRetries int) (*goredis.Options, error) {
	opts, err := goredis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}

	if applyEnvOverrides {
		u, uErr := url.Parse(rawURL)
		if uErr == nil {
			if u.User == nil {
				if cfg.Username != "" {
					opts.Username = cfg.Username
				}
				if cfg.Password != "" {
					opts.Password = cfg.Password
				}
			} else {
				if u.User.Username() == "" && cfg.Username != "" {
					opts.Username = cfg.Username
				}
				if _, hasPass := u.User.Password(); !hasPass && cfg.Password != "" {
					opts.Password = cfg.Password
				}
			}
			// Only override DB when URL path did not explicitly select one.
			pathDB := strings.TrimPrefix(u.Path, "/")
			if pathDB == "" && cfg.Database != nil {
				opts.DB = *cfg.Database
			}
			if cfg.TLS && opts.TLSConfig == nil {
				opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			}
		}
	}

	opts.DialTimeout = connectTimeout
	opts.ReadTimeout = cmdTimeout
	opts.WriteTimeout = cmdTimeout
	opts.MaxRetries = maxRetries
	return opts, nil
}
