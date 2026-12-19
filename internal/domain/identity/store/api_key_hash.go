package store

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	// APIKeyPrefix mirrors API_KEY_PREFIX default in packages/utils/src/apiKey.ts.
	APIKeyPrefix = "sk-lh-"
	// APIKeyLength mirrors API_KEY_LENGTH (prefix included, 64 characters).
	APIKeyLength = 64
	// LegacyAPIKeySuffixLength is the 16-char suffix of keys issued before
	// API_KEY_LENGTH changed; they remain valid.
	LegacyAPIKeySuffixLength = 16
	// MinAPIKeySuffixLength mirrors MIN_KEY_SUFFIX_LENGTH (about 165 bits).
	MinAPIKeySuffixLength = 32
	// MaxStoredAPIKeyBytes mirrors MAX_STORED_KEY_BYTES: the api_keys.key
	// column holds 256 chars and AES-GCM hex encryption adds 58 chars.
	MaxStoredAPIKeyBytes = 99

	// EnvKeyVaultsSecret is the active API key hash secret environment variable,
	// mirroring KEY_VAULTS_SECRET in packages/utils/src/server/apiKeyHash.ts.
	EnvKeyVaultsSecret = "KEY_VAULTS_SECRET"
	// EnvKeyVaultsFallbackSecret is the optional previous secret used during
	// key rotation, mirroring KEY_VAULTS_FALLBACK_SECRET.
	EnvKeyVaultsFallbackSecret = "KEY_VAULTS_FALLBACK_SECRET"
)

// ErrMissingKeyVaultsSecret is returned when no active hash secret is
// configured. It mirrors the baseline error thrown by hashApiKey /
// getApiKeyHashes. It names only the environment variable, never a value.
var ErrMissingKeyVaultsSecret = errors.New(
	"identity/store: `KEY_VAULTS_SECRET` is required for API key hash calculation",
)

// HashSecrets holds the raw active and optional previous hash secret strings.
// Empty Active means KEY_VAULTS_SECRET is unset. Values are used verbatim as
// HMAC keys and are never trimmed.
type HashSecrets struct {
	Active   string
	Fallback string
}

// HashSecretsFromEnv reads KEY_VAULTS_SECRET and KEY_VAULTS_FALLBACK_SECRET
// from the process environment, matching Node's read-at-call-time semantics.
func HashSecretsFromEnv() HashSecrets {
	return HashSecrets{
		Active:   os.Getenv(EnvKeyVaultsSecret),
		Fallback: os.Getenv(EnvKeyVaultsFallbackSecret),
	}
}

// HashAPIKeyWithSecret computes HMAC-SHA-256 as lowercase hex, mirroring
// hashApiKeyWithSecret in packages/utils/src/server/apiKeyHash.ts:
//
//	createHmac('sha256', secret).update(apiKey).digest('hex')
func HashAPIKeyWithSecret(apiKey, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(apiKey))
	return hex.EncodeToString(mac.Sum(nil))
}

// APIKeyHash computes the creation-time hash using the active secret only.
// Missing active secret returns ErrMissingKeyVaultsSecret.
func APIKeyHash(apiKey string, secrets HashSecrets) (string, error) {
	if secrets.Active == "" {
		return "", ErrMissingKeyVaultsSecret
	}
	return HashAPIKeyWithSecret(apiKey, secrets.Active), nil
}

// APIKeyHashCandidates returns lookup hashes in baseline order:
//  1. HMAC with Active (KEY_VAULTS_SECRET).
//  2. HMAC with Fallback (KEY_VAULTS_FALLBACK_SECRET) only when it is non-blank
//     after TrimSpace and differs from Active.
//
// The raw (untrimmed) fallback string is used as the HMAC key, matching
// getApiKeyHashes in packages/utils/src/server/apiKeyHash.ts. A
// whitespace-only Active is truthy in Node and accepted verbatim.
func APIKeyHashCandidates(apiKey string, secrets HashSecrets) ([]string, error) {
	activeHash, err := APIKeyHash(apiKey, secrets)
	if err != nil {
		return nil, err
	}
	candidates := []string{activeHash}
	if strings.TrimSpace(secrets.Fallback) != "" && secrets.Fallback != secrets.Active {
		candidates = append(candidates, HashAPIKeyWithSecret(apiKey, secrets.Fallback))
	}
	return candidates, nil
}

// APIKeySuffixLength mirrors KEY_SUFFIX_LENGTH in packages/utils/src/apiKey.ts:
// target total length 64, at least 32 suffix chars, at most 99 prefix bytes.
func APIKeySuffixLength(prefix string) int {
	prefixLen := len(prefix)
	suffix := APIKeyLength - prefixLen
	if suffix < MinAPIKeySuffixLength {
		suffix = MinAPIKeySuffixLength
	}
	if maxLen := MaxStoredAPIKeyBytes - prefixLen; suffix > maxLen {
		suffix = maxLen
	}
	return suffix
}

// ValidateAPIKeyFormat mirrors validateApiKeyFormat: prefix followed by either
// the current suffix length or the legacy 16-char suffix, lowercase alnum only.
func ValidateAPIKeyFormat(key, prefix string) bool {
	if prefix == "" {
		prefix = APIKeyPrefix
	}
	if !strings.HasPrefix(key, prefix) {
		return false
	}
	suffix := key[len(prefix):]
	current := APIKeySuffixLength(prefix)
	if current < LegacyAPIKeySuffixLength {
		current = LegacyAPIKeySuffixLength
	}
	if len(suffix) != current && len(suffix) != LegacyAPIKeySuffixLength {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		ch := suffix[i]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'z') {
			return false
		}
	}
	return true
}

// GenerateAPIKey mirrors generateApiKey in packages/utils/src/apiKey.ts:
// prefix plus lowercase alphanumeric suffix, 64 chars total for the default
// prefix, using rejection sampling to keep modulo unbiased.
func GenerateAPIKey(prefix string) (string, error) {
	if prefix == "" {
		prefix = APIKeyPrefix
	}
	prefixBytes := len(prefix)
	if prefixBytes > MaxStoredAPIKeyBytes-MinAPIKeySuffixLength {
		return "", fmt.Errorf("identity/store: API key prefix must be at most %d bytes, got %d",
			MaxStoredAPIKeyBytes-MinAPIKeySuffixLength, prefixBytes)
	}
	suffixLength := APIKeySuffixLength(prefix)
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	const maxUnbiasedByte = 256 - (256 % len(alphabet))
	out := make([]byte, 0, suffixLength)
	buf := make([]byte, suffixLength)
	for len(out) < suffixLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("identity/store: generate API key randomness: %w", err)
		}
		for _, b := range buf {
			if int(b) >= maxUnbiasedByte {
				continue
			}
			out = append(out, alphabet[int(b)%len(alphabet)])
			if len(out) == suffixLength {
				break
			}
		}
	}
	return prefix + string(out), nil
}
