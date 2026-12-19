package store

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

const (
	// EnvKeyVaultsSecret is the active API key hash secret environment variable,
	// mirroring KEY_VAULTS_SECRET in packages/utils/src/server/apiKeyHash.ts:3.
	EnvKeyVaultsSecret = "KEY_VAULTS_SECRET"
	// EnvKeyVaultsFallbackSecret is the optional previous secret used during
	// key rotation, mirroring KEY_VAULTS_FALLBACK_SECRET in
	// packages/utils/src/server/apiKeyHash.ts:5.
	EnvKeyVaultsFallbackSecret = "KEY_VAULTS_FALLBACK_SECRET"
)

// ErrMissingKeyVaultsSecret is returned when no active hash secret is
// configured. It mirrors the baseline error thrown by hashApiKey /
// getApiKeyHashes. The error deliberately names only the environment variable,
// never a secret value.
var ErrMissingKeyVaultsSecret = errors.New(
	"authn/store: `KEY_VAULTS_SECRET` is required for API key hash calculation",
)

// HashSecrets holds the raw active and optional previous hash secret strings.
// Empty Active means KEY_VAULTS_SECRET is unset. Values are used verbatim as
// HMAC keys; they are never trimmed (see APIKeyHashCandidates).
type HashSecrets struct {
	Active   string
	Fallback string
}

// HashSecretsFromEnv reads KEY_VAULTS_SECRET and KEY_VAULTS_FALLBACK_SECRET
// from the process environment. Like the Node baseline it reads the raw
// strings each time it is called; it does not trim them.
func HashSecretsFromEnv() HashSecrets {
	return HashSecrets{
		Active:   os.Getenv(EnvKeyVaultsSecret),
		Fallback: os.Getenv(EnvKeyVaultsFallbackSecret),
	}
}

// HashAPIKeyWithSecret computes HMAC over SHA-256 as lowercase hex.
// It mirrors hashApiKeyWithSecret in
// packages/utils/src/server/apiKeyHash.ts:7-8:
//
//	createHmac('sha256', secret).update(apiKey).digest('hex')
func HashAPIKeyWithSecret(apiKey, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(apiKey))
	return hex.EncodeToString(mac.Sum(nil))
}

// APIKeyHashCandidates returns the lookup hashes for apiKey in baseline order:
//
//  1. HMAC using SHA-256 with Active (KEY_VAULTS_SECRET).
//  2. HMAC using SHA-256 with Fallback (KEY_VAULTS_FALLBACK_SECRET), only when
//     Fallback is non-blank after TrimSpace and differs from Active.
//
// This mirrors getApiKeyHashes in
// packages/utils/src/server/apiKeyHash.ts:20-33:
//   - A missing/empty Active is an error; there is no plain SHA-256 or
//     no-secret fallback. A whitespace-only Active is truthy in Node and is
//     therefore accepted verbatim.
//   - A whitespace-only Fallback is ignored.
//   - The raw (untrimmed) Fallback is used as the HMAC key when kept.
//   - A Fallback exactly equal to Active is deduplicated.
//
// Legitimate keys issued before API_KEY_LENGTH changed still have a 16-char
// suffix (packages/utils/src/apiKey.ts:23, 106-114); they have always been
// hashed with the same HMAC function, so only the key format differs, not the
// hash candidate algorithm.
func APIKeyHashCandidates(apiKey string, secrets HashSecrets) ([]string, error) {
	if secrets.Active == "" {
		return nil, ErrMissingKeyVaultsSecret
	}

	candidates := make([]string, 0, 2)
	candidates = append(candidates, HashAPIKeyWithSecret(apiKey, secrets.Active))
	if strings.TrimSpace(secrets.Fallback) != "" && secrets.Fallback != secrets.Active {
		candidates = append(candidates, HashAPIKeyWithSecret(apiKey, secrets.Fallback))
	}
	return candidates, nil
}
