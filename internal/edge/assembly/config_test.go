package assembly

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"testing"
	"time"
)

func testKeyVaultsSecret() string {
	return base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
}

func validEnv() map[string]string {
	return map[string]string{
		EnvDatabaseURL:     "postgres://postgres@127.0.0.1:5432/lobechat?sslmode=disable",
		EnvKeyVaultsSecret: testKeyVaultsSecret(),
	}
}

func loadFromMap(env map[string]string) (Config, error) {
	return LoadConfig(func(name string) string { return env[name] })
}

func requireConfigError(t *testing.T, err error, wantField string) *ConfigError {
	t.Helper()
	if err == nil {
		t.Fatal("LoadConfig succeeded, want configuration error")
	}
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("error does not match ErrInvalidConfig: %v", err)
	}
	var configErr *ConfigError
	if !errors.As(err, &configErr) {
		t.Fatalf("error is not *ConfigError: %T", err)
	}
	if wantField != "" && configErr.Field != wantField {
		t.Fatalf("ConfigError.Field = %q, want %q", configErr.Field, wantField)
	}
	return configErr
}

func TestLoadConfigRequiresDatabaseAndKeyVaults(t *testing.T) {
	_, err := LoadConfig(func(string) string { return "" })
	configErr := requireConfigError(t, err, "DATABASE_URL,KEY_VAULTS_SECRET")
	if !strings.Contains(configErr.Reason, "required") {
		t.Fatalf("Reason = %q, want required-variable explanation", configErr.Reason)
	}

	env := validEnv()
	delete(env, EnvDatabaseURL)
	_, err = loadFromMap(env)
	requireConfigError(t, err, EnvDatabaseURL)

	env = validEnv()
	delete(env, EnvKeyVaultsSecret)
	_, err = loadFromMap(env)
	requireConfigError(t, err, EnvKeyVaultsSecret)
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadFromMap(validEnv())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Addr != DefaultAddr {
		t.Fatalf("Addr = %q, want %q", cfg.Addr, DefaultAddr)
	}
	if cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Fatalf("ShutdownTimeout = %s, want %s", cfg.ShutdownTimeout, DefaultShutdownTimeout)
	}
	if cfg.TracingStoreMode != TracingStoreDisabled {
		t.Fatalf("TracingStoreMode = %q, want %q", cfg.TracingStoreMode, TracingStoreDisabled)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Fatalf("TrustedProxies = %v, want empty", cfg.TrustedProxies)
	}
}

func TestLoadConfigRejectsInvalidDatabaseDSNWithoutLeaking(t *testing.T) {
	const secret = "database-secret-should-not-leak"
	env := validEnv()
	env[EnvDatabaseURL] = "postgres://user:" + secret + "@%zz/db"

	_, err := loadFromMap(env)
	configErr := requireConfigError(t, err, EnvDatabaseURL)
	if strings.Contains(configErr.Reason, secret) || strings.Contains(configErr.Reason, "postgres://") {
		t.Fatal("configuration error leaked the database DSN")
	}
}

func TestLoadConfigKeyVaultsValidation(t *testing.T) {
	active := testKeyVaultsSecret()
	fallback := base64.StdEncoding.EncodeToString([]byte("abcdef0123456789abcdef0123456789"))

	env := validEnv()
	env[EnvKeyVaultsFallbackSecret] = fallback
	cfg, err := loadFromMap(env)
	if err != nil {
		t.Fatalf("valid active/fallback: %v", err)
	}
	if cfg.keyVaultsSecret != active || cfg.keyVaultsFallbackSecret != fallback {
		t.Fatal("raw KeyVaults secrets were not preserved")
	}

	env = validEnv()
	invalidActive := "not-base64-***"
	env[EnvKeyVaultsSecret] = invalidActive
	_, err = loadFromMap(env)
	configErr := requireConfigError(t, err, EnvKeyVaultsSecret)
	if strings.Contains(configErr.Reason, invalidActive) {
		t.Fatal("configuration error leaked the KeyVaults secret")
	}

	env = validEnv()
	env[EnvKeyVaultsSecret] = base64.StdEncoding.EncodeToString([]byte("short"))
	configErr = requireConfigError(t, errFromLoad(env), EnvKeyVaultsSecret)
	if !strings.Contains(configErr.Reason, "16, 24, or 32") {
		t.Fatalf("Reason = %q, want decoded-length guidance", configErr.Reason)
	}

	env = validEnv()
	invalidFallback := "invalid-fallback-***"
	env[EnvKeyVaultsFallbackSecret] = invalidFallback
	configErr = requireConfigError(t, errFromLoad(env), EnvKeyVaultsFallbackSecret)
	if strings.Contains(configErr.Reason, invalidFallback) {
		t.Fatal("configuration error leaked the fallback secret")
	}

	env = validEnv()
	delete(env, EnvKeyVaultsSecret)
	env[EnvKeyVaultsFallbackSecret] = fallback
	requireConfigError(t, errFromLoad(env), EnvKeyVaultsSecret)
}

func errFromLoad(env map[string]string) error {
	_, err := loadFromMap(env)
	return err
}

func TestLoadConfigAddr(t *testing.T) {
	cases := []struct {
		name    string
		extra   map[string]string
		want    string
		wantErr bool
	}{
		{
			name:  "port only",
			extra: map[string]string{EnvPort: "4010"},
			want:  ":4010",
		},
		{
			name:  "host and port",
			extra: map[string]string{EnvHost: "127.0.0.1", EnvPort: "4010"},
			want:  "127.0.0.1:4010",
		},
		{
			name:  "host default port",
			extra: map[string]string{EnvHost: "127.0.0.1"},
			want:  "127.0.0.1:3010",
		},
		{
			name:  "explicit address wins",
			extra: map[string]string{EnvAddr: "0.0.0.0:8080", EnvHost: "127.0.0.1", EnvPort: "4010"},
			want:  "0.0.0.0:8080",
		},
		{
			name:    "invalid explicit address",
			extra:   map[string]string{EnvAddr: "not-an-address"},
			wantErr: true,
		},
		{
			name:    "port out of range",
			extra:   map[string]string{EnvAddr: ":70000"},
			wantErr: true,
		},
		{
			name:    "non-numeric fallback port",
			extra:   map[string]string{EnvPort: "abc"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			for key, value := range tc.extra {
				env[key] = value
			}
			cfg, err := loadFromMap(env)
			if tc.wantErr {
				requireConfigError(t, err, EnvAddr)
				return
			}
			if err != nil {
				t.Fatalf("LoadConfig: %v", err)
			}
			if cfg.Addr != tc.want {
				t.Fatalf("Addr = %q, want %q", cfg.Addr, tc.want)
			}
		})
	}
}

func TestLoadConfigShutdownAndProxies(t *testing.T) {
	env := validEnv()
	env[EnvShutdownTimeout] = "30s"
	env[EnvTrustedProxies] = "127.0.0.1, 10.0.0.0/8"
	cfg, err := loadFromMap(env)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.ShutdownTimeout != 30*time.Second {
		t.Fatalf("ShutdownTimeout = %s, want 30s", cfg.ShutdownTimeout)
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Fatalf("TrustedProxies = %v, want 2 entries", cfg.TrustedProxies)
	}

	for _, value := range []string{"0s", "-1s", "soon"} {
		env := validEnv()
		env[EnvShutdownTimeout] = value
		requireConfigError(t, errFromLoad(env), EnvShutdownTimeout)
	}

	env = validEnv()
	env[EnvTrustedProxies] = "not-an-ip"
	requireConfigError(t, errFromLoad(env), EnvTrustedProxies)
}

func TestLoadConfigTracingMode(t *testing.T) {
	env := validEnv()
	cfg, err := loadFromMap(env)
	if err != nil {
		t.Fatalf("default LoadConfig: %v", err)
	}
	if cfg.TracingStoreMode != TracingStoreDisabled {
		t.Fatalf("TracingStoreMode = %q, want disabled", cfg.TracingStoreMode)
	}

	env = validEnv()
	env[EnvNodeEnv] = "development"
	cfg, err = loadFromMap(env)
	if err != nil {
		t.Fatalf("development LoadConfig: %v", err)
	}
	if cfg.TracingStoreMode != TracingStoreFile {
		t.Fatalf("TracingStoreMode = %q, want file", cfg.TracingStoreMode)
	}

	env = validEnv()
	env[EnvTracingDir] = "/tmp/lobe-core-tracing"
	cfg, err = loadFromMap(env)
	if err != nil {
		t.Fatalf("tracing dir LoadConfig: %v", err)
	}
	if cfg.TracingStoreMode != TracingStoreFile || cfg.TracingDir != "/tmp/lobe-core-tracing" {
		t.Fatalf("file tracing = (%q, %q)", cfg.TracingStoreMode, cfg.TracingDir)
	}

	env = validEnv()
	env[EnvEnableTracingS3] = "1"
	env[EnvNodeEnv] = "development"
	cfg, err = loadFromMap(env)
	if err != nil {
		t.Fatalf("S3 LoadConfig: %v", err)
	}
	if cfg.TracingStoreMode != TracingStoreS3 {
		t.Fatalf("TracingStoreMode = %q, want s3", cfg.TracingStoreMode)
	}

	env = validEnv()
	env[EnvEnableTracingS3] = "yes"
	requireConfigError(t, errFromLoad(env), EnvEnableTracingS3)
}

func TestLoadConfigRejectsOIDCUntilStoresAreDelivered(t *testing.T) {
	env := validEnv()
	env[EnvEnableOIDC] = "1"
	requireConfigError(t, errFromLoad(env), EnvEnableOIDC)

	env = validEnv()
	env[EnvJWKSKey] = "any-key-material"
	requireConfigError(t, errFromLoad(env), EnvJWKSKey)

	env = validEnv()
	env[EnvEnableOIDC] = "0"
	if _, err := loadFromMap(env); err != nil {
		t.Fatalf("ENABLE_OIDC=0 should be accepted: %v", err)
	}
}

func TestConfigRedactsSecrets(t *testing.T) {
	const dbMarker = "db-marker-for-redaction-test"
	active := strings.Repeat("a", 32)
	fallback := strings.Repeat("b", 32)
	env := validEnv()
	env[EnvDatabaseURL] = "postgres://postgres:" + dbMarker + "@127.0.0.1:5432/lobechat?sslmode=disable"
	env[EnvKeyVaultsSecret] = base64.StdEncoding.EncodeToString([]byte(active))
	env[EnvKeyVaultsFallbackSecret] = base64.StdEncoding.EncodeToString([]byte(fallback))

	cfg, err := loadFromMap(env)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("config", "config", cfg)

	rendered := strings.Join([]string{
		cfg.String(),
		cfg.GoString(),
		buf.String(),
	}, "\n")
	for _, forbidden := range []string{dbMarker, active, cfg.keyVaultsSecret, cfg.keyVaultsFallbackSecret} {
		if strings.Contains(rendered, forbidden) {
			t.Fatal("rendered configuration leaked a secret")
		}
	}
}

func TestNewRejectsZeroConfig(t *testing.T) {
	rt, err := New(context.Background(), Config{})
	if rt != nil {
		t.Fatal("New returned a runtime for zero config")
	}
	requireConfigError(t, err, EnvDatabaseURL)
}

func testInternalJWKS(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	n := base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
	return fmt.Sprintf(`{"keys":[{"kty":"RSA","alg":"RS256","kid":"internal-kid","n":%q,"e":%q}]}`, n, e)
}

func TestLoadConfigInternalJWKSForHeteroOperationVerifier(t *testing.T) {
	env := validEnv()
	env[EnvInternalJWKS] = testInternalJWKS(t)
	cfg, err := loadFromMap(env)
	if err != nil {
		t.Fatalf("LoadConfig with LOBE_INTERNAL_JWKS: %v", err)
	}
	if cfg.internalJWKS == nil {
		t.Fatal("internalJWKS was not parsed")
	}
	if strings.Contains(fmt.Sprintf("%v %#v %+v", cfg, cfg, cfg), "internal-kid") {
		t.Fatal("Config formatting leaked internal JWKS material")
	}

	env = validEnv()
	env[EnvInternalJWKS] = "{not-a-jwks"
	configErr := requireConfigError(t, errFromLoad(env), EnvInternalJWKS)
	if strings.Contains(configErr.Reason, "not-a-jwks") {
		t.Fatalf("ConfigError leaked raw JWKS: %q", configErr.Reason)
	}
}
