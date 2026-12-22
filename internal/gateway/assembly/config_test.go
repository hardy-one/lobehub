package assembly

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest"
)

func validGatewayEnv() map[string]string {
	return map[string]string{
		EnvDatabaseURL:     pgtest.DSN,
		EnvKeyVaultsSecret: base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		"REDIS_URL":        "redis://127.0.0.1:6379",
	}
}

func TestLoadConfigDefaultsAndRedaction(t *testing.T) {
	env := validGatewayEnv()
	cfg, err := LoadConfig(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Addr != DefaultAddr || cfg.GRPCAddr != DefaultGRPCAddr ||
		cfg.ShutdownTimeout != DefaultShutdownTimeout ||
		cfg.HeartbeatInterval != DefaultHeartbeatInterval {
		t.Fatalf("defaults = %+v", cfg)
	}
	summary := cfg.String()
	if strings.Contains(summary, "0123456789abcdef") ||
		strings.Contains(summary, "postgres://") ||
		strings.Contains(summary, "redis://") {
		t.Fatalf("config summary leaked a secret or DSN: %s", summary)
	}
}

func TestLoadConfigRejectsIncompleteOrUnsafeValues(t *testing.T) {
	for _, field := range []string{EnvDatabaseURL, EnvKeyVaultsSecret, "REDIS_URL"} {
		env := validGatewayEnv()
		delete(env, field)
		if _, err := LoadConfig(func(name string) string { return env[name] }); err == nil {
			t.Fatalf("LoadConfig accepted missing %s", field)
		}
	}
	env := validGatewayEnv()
	env[EnvEnableOIDC] = "1"
	if _, err := LoadConfig(func(name string) string { return env[name] }); err == nil {
		t.Fatal("LoadConfig accepted OIDC without JWKS")
	}
	env = validGatewayEnv()
	env[EnvAddr] = "not-an-address"
	if _, err := LoadConfig(func(name string) string { return env[name] }); err == nil {
		t.Fatal("LoadConfig accepted an invalid listen address")
	}
}
