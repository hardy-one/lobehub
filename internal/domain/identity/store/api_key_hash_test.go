package store_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestAPIKeyHashCompatibilityVectors(t *testing.T) {
	fullKey := "sk-lh-" + strings.Repeat("a", 58)
	legacyKey := "sk-lh-" + strings.Repeat("b", 16)

	// Expected values computed with Node createHmac('sha256', secret)
	// .update(apiKey).digest('hex') (HMAC-SHA256 baseline).
	cases := []struct {
		key, secret, want string
	}{
		{fullKey, "test-secret", "a958ebaa55efece1cb3455abcc2cecbd38f247f5b7e01e85236d5bce6df39793"},
		{legacyKey, "test-secret", "44fdbba73ca0888cba1a9474c9912abf27042967a734b6a80514071008365b0d"},
		{fullKey, "fallback-secret", "2c1effee7675976694f98cc6c61dc8713ffda7790767d713dee1b0a7d6434cd9"},
	}
	for _, tc := range cases {
		if got := store.HashAPIKeyWithSecret(tc.key, tc.secret); got != tc.want {
			t.Fatalf("HashAPIKeyWithSecret(%q, %q) = %s, want %s", tc.key, tc.secret, got, tc.want)
		}
	}

	// No plain SHA-256 fallback is produced.
	sha := strings.Repeat("0", 64)
	if got := store.HashAPIKeyWithSecret(fullKey, ""); got == sha || len(got) != 64 {
		t.Fatalf("unexpected empty-secret hash shape: %q", got)
	}
}

func TestAPIKeyHashCandidates(t *testing.T) {
	key := "sk-lh-" + strings.Repeat("a", 58)

	if _, err := store.APIKeyHashCandidates(key, store.HashSecrets{}); !errors.Is(err, store.ErrMissingKeyVaultsSecret) {
		t.Fatalf("missing active secret error = %v, want ErrMissingKeyVaultsSecret", err)
	}
	if _, err := store.APIKeyHash(key, store.HashSecrets{Fallback: "fb"}); !errors.Is(err, store.ErrMissingKeyVaultsSecret) {
		t.Fatalf("missing active secret must not fall back to fallback secret: %v", err)
	}

	activeOnly, err := store.APIKeyHashCandidates(key, store.HashSecrets{Active: "active"})
	if err != nil || len(activeOnly) != 1 || activeOnly[0] != store.HashAPIKeyWithSecret(key, "active") {
		t.Fatalf("active only candidates = %v, err=%v", activeOnly, err)
	}

	blankFallback, err := store.APIKeyHashCandidates(key, store.HashSecrets{Active: "active", Fallback: "   "})
	if err != nil || len(blankFallback) != 1 {
		t.Fatalf("blank fallback candidates = %v, err=%v", blankFallback, err)
	}

	dedup, err := store.APIKeyHashCandidates(key, store.HashSecrets{Active: "active", Fallback: "active"})
	if err != nil || len(dedup) != 1 {
		t.Fatalf("dedup candidates = %v, err=%v", dedup, err)
	}

	rawFallback, err := store.APIKeyHashCandidates(key, store.HashSecrets{Active: "active", Fallback: " fb "})
	if err != nil || len(rawFallback) != 2 {
		t.Fatalf("fallback candidates = %v, err=%v", rawFallback, err)
	}
	if rawFallback[0] != store.HashAPIKeyWithSecret(key, "active") ||
		rawFallback[1] != store.HashAPIKeyWithSecret(key, " fb ") {
		t.Fatalf("fallback candidate order/raw value mismatch: %v", rawFallback)
	}

	whitespaceActive, err := store.APIKeyHashCandidates(key, store.HashSecrets{Active: "   ", Fallback: "fb"})
	if err != nil {
		t.Fatalf("whitespace active should be truthy like Node: %v", err)
	}
	if whitespaceActive[0] != store.HashAPIKeyWithSecret(key, "   ") {
		t.Fatalf("whitespace active was trimmed: %v", whitespaceActive)
	}

	if got := store.HashSecretsFromEnv(); got.Active != "" || got.Fallback != "" {
		t.Fatalf("env read unexpectedly non-empty: %+v", got)
	}
	t.Setenv(store.EnvKeyVaultsSecret, " active ")
	t.Setenv(store.EnvKeyVaultsFallbackSecret, "fb")
	env := store.HashSecretsFromEnv()
	if env.Active != " active " || env.Fallback != "fb" {
		t.Fatalf("env raw values not preserved: %+v", env)
	}
}

func TestAPIKeyFormatAndGeneration(t *testing.T) {
	if got := store.APIKeySuffixLength(store.APIKeyPrefix); got != 58 {
		t.Fatalf("default suffix length = %d, want 58", got)
	}
	if got := store.APIKeySuffixLength("x"); got != 63 {
		t.Fatalf("short prefix suffix length = %d, want 63", got)
	}
	if got := store.APIKeySuffixLength(strings.Repeat("p", 40)); got != 32 {
		t.Fatalf("long prefix suffix length = %d, want 32", got)
	}

	key, err := store.GenerateAPIKey("")
	if err != nil {
		t.Fatalf("GenerateAPIKey: %v", err)
	}
	if len(key) != 64 || !strings.HasPrefix(key, store.APIKeyPrefix) {
		t.Fatalf("generated key shape invalid: len=%d key=%q", len(key), key)
	}
	if !store.ValidateAPIKeyFormat(key, "") {
		t.Fatalf("generated key failed format validation: %q", key)
	}
	legacy := store.APIKeyPrefix + strings.Repeat("b", 16)
	if !store.ValidateAPIKeyFormat(legacy, store.APIKeyPrefix) {
		t.Fatal("legacy 16-char suffix must remain valid")
	}
	invalid := []string{
		"",
		"sk-other-" + strings.Repeat("a", 16),
		strings.ToUpper(key),
		" " + key,
		key + " ",
		store.APIKeyPrefix + strings.Repeat("a", 57),
		store.APIKeyPrefix + strings.Repeat("a", 10),
		store.APIKeyPrefix + strings.Repeat("a", 57) + "-",
		store.APIKeyPrefix + strings.Repeat("a", 58) + ";DROP TABLE api_keys",
	}
	for _, candidate := range invalid {
		if store.ValidateAPIKeyFormat(candidate, store.APIKeyPrefix) {
			t.Fatalf("invalid key accepted: %q", candidate)
		}
	}
	if _, err := store.GenerateAPIKey(strings.Repeat("p", 80)); err == nil {
		t.Fatal("expected error for overlong prefix")
	}
}
