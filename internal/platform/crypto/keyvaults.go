// Package crypto provides LobeHub native platform cryptographic primitives.
//
// KeyVaultsGateKeeper implements byte-compatible AES-GCM encryption and
// decryption matching the frozen Node.js baseline at
// apps/server/src/modules/KeyVaultsEncrypt/index.ts.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"unicode"
)

const (
	// EnvKeyVaultsSecret is the environment variable for the active AES-GCM key (base64 encoded).
	EnvKeyVaultsSecret = "KEY_VAULTS_SECRET"
	// EnvKeyVaultsFallbackSecret is the optional environment variable for the fallback AES-GCM key during rotation.
	EnvKeyVaultsFallbackSecret = "KEY_VAULTS_FALLBACK_SECRET"

	keyVaultsIVSize  = 12
	keyVaultsTagSize = 16
	bearerPrefix     = "Bearer "
)

var (
	// ErrKeyVaultsSecretNotSet is returned when KEY_VAULTS_SECRET is unset or blank.
	ErrKeyVaultsSecretNotSet = errors.New(" `KEY_VAULTS_SECRET` is not set, please set it in your environment variables.\n\nIf you don't have it, please run `openssl rand -base64 32` to create one.\n")
	// ErrInvalidKeyLength is wrapped when a decoded KeyVaults secret is not 16, 24, or 32 bytes.
	ErrInvalidKeyLength = errors.New("invalid key vaults key length")
	// ErrInvalidBase64Secret is wrapped when a KeyVaults secret cannot be base64-decoded.
	ErrInvalidBase64Secret = errors.New("invalid base64 key vaults secret")
	// ErrInvalidEncryptedFormat is returned when Decrypt receives input that does not split into 3 ':'-separated parts.
	ErrInvalidEncryptedFormat = errors.New("Invalid encrypted data format")
)

// KeyVaultsSecrets holds the resolved active and optional fallback secret strings.
// An empty string indicates an unset secret (mirroring undefined in Node.js).
type KeyVaultsSecrets struct {
	Active   string
	Fallback string
}

// DecryptionResult is the result of KeyVaultsGateKeeper.Decrypt.
// Callers must check WasAuthentic rather than Plaintext != "" because an
// authentically encrypted empty string yields Plaintext == "" with WasAuthentic == true.
type DecryptionResult struct {
	Plaintext    string
	WasAuthentic bool
}

// ResolveKeyVaultsSecrets resolves raw active and fallback secret strings using
// the exact semantics of Node's getKeyVaultsSecrets():
//   - strings.TrimSpace is used solely as a non-blank guard; when non-blank,
//     the original untrimmed string is preserved.
//   - If active is empty or whitespace-only, both Active and Fallback are empty.
//   - If fallback equals active (exact string match), Fallback is deduplicated to empty.
func ResolveKeyVaultsSecrets(activeSecret, fallbackSecret string) KeyVaultsSecrets {
	if strings.TrimSpace(activeSecret) == "" {
		return KeyVaultsSecrets{}
	}

	fallback := ""
	if strings.TrimSpace(fallbackSecret) != "" && fallbackSecret != activeSecret {
		fallback = fallbackSecret
	}

	return KeyVaultsSecrets{
		Active:   activeSecret,
		Fallback: fallback,
	}
}

// GetKeyVaultsSecrets reads KEY_VAULTS_SECRET and KEY_VAULTS_FALLBACK_SECRET
// from the process environment and resolves them with ResolveKeyVaultsSecrets.
func GetKeyVaultsSecrets() KeyVaultsSecrets {
	return ResolveKeyVaultsSecrets(
		os.Getenv(EnvKeyVaultsSecret),
		os.Getenv(EnvKeyVaultsFallbackSecret),
	)
}

// IsKeyVaultsSecretBearerTokenForSecrets reports whether authorization matches
// "Bearer <active>" or "Bearer <fallback>" for the provided raw secret values
// using constant-time comparison.
//
// Matching Node's isKeyVaultsSecretBearerToken():
//   - If activeSecret is empty or whitespace-only, returns false even when fallbackSecret is set.
//   - Comparisons use the raw untrimmed resolved secret strings.
func IsKeyVaultsSecretBearerTokenForSecrets(authorization, activeSecret, fallbackSecret string) bool {
	secrets := ResolveKeyVaultsSecrets(activeSecret, fallbackSecret)
	if secrets.Active == "" {
		return false
	}

	authBytes := []byte(authorization)
	matched := subtle.ConstantTimeCompare(authBytes, []byte(bearerPrefix+secrets.Active))
	if secrets.Fallback != "" {
		matched |= subtle.ConstantTimeCompare(authBytes, []byte(bearerPrefix+secrets.Fallback))
	}

	return matched == 1
}

// IsKeyVaultsSecretBearerToken validates an Authorization header against
// KEY_VAULTS_SECRET and optional KEY_VAULTS_FALLBACK_SECRET from the environment
// using constant-time comparison.
func IsKeyVaultsSecretBearerToken(authorization string) bool {
	return IsKeyVaultsSecretBearerTokenForSecrets(
		authorization,
		os.Getenv(EnvKeyVaultsSecret),
		os.Getenv(EnvKeyVaultsFallbackSecret),
	)
}

// KeyVaultsGateKeeper performs AES-GCM encryption and decryption compatible
// with LobeHub's Node.js KeyVaultsGateKeeper.
// It is safe for concurrent use by multiple goroutines.
type KeyVaultsGateKeeper struct {
	activeAEAD   cipher.AEAD
	fallbackAEAD cipher.AEAD
	randReader   io.Reader
}

// NewKeyVaultsGateKeeper constructs a KeyVaultsGateKeeper from raw active and
// optional fallback secret strings (base64 encoded, decoding to 16, 24, or 32 bytes).
// Both active and non-empty distinct fallback keys are eagerly validated.
func NewKeyVaultsGateKeeper(activeSecret, fallbackSecret string) (*KeyVaultsGateKeeper, error) {
	secrets := ResolveKeyVaultsSecrets(activeSecret, fallbackSecret)
	if secrets.Active == "" {
		return nil, ErrKeyVaultsSecretNotSet
	}

	activeAEAD, err := importAESGCM(secrets.Active, EnvKeyVaultsSecret)
	if err != nil {
		return nil, err
	}

	var fallbackAEAD cipher.AEAD
	if secrets.Fallback != "" {
		fallbackAEAD, err = importAESGCM(secrets.Fallback, EnvKeyVaultsFallbackSecret)
		if err != nil {
			return nil, err
		}
	}

	return &KeyVaultsGateKeeper{
		activeAEAD:   activeAEAD,
		fallbackAEAD: fallbackAEAD,
		randReader:   rand.Reader,
	}, nil
}

// NewKeyVaultsGateKeeperFromEnv constructs a KeyVaultsGateKeeper from
// KEY_VAULTS_SECRET and optional KEY_VAULTS_FALLBACK_SECRET in the environment.
func NewKeyVaultsGateKeeperFromEnv() (*KeyVaultsGateKeeper, error) {
	return NewKeyVaultsGateKeeper(
		os.Getenv(EnvKeyVaultsSecret),
		os.Getenv(EnvKeyVaultsFallbackSecret),
	)
}

// Encrypt encrypts plaintext with the active AES-GCM key using a fresh 12-byte
// cryptographically random IV and returns "<ivHex>:<authTagHex>:<ciphertextHex>"
// in lowercase hex. Even when a fallback key is configured, Encrypt always uses
// the active key.
func (g *KeyVaultsGateKeeper) Encrypt(plaintext string) (string, error) {
	reader := g.randReader
	if reader == nil {
		reader = rand.Reader
	}

	iv := make([]byte, keyVaultsIVSize)
	if _, err := io.ReadFull(reader, iv); err != nil {
		return "", fmt.Errorf("generate key vaults IV: %w", err)
	}

	return g.encryptWithIV(plaintext, iv)
}

func (g *KeyVaultsGateKeeper) encryptWithIV(plaintext string, iv []byte) (string, error) {
	if len(iv) != keyVaultsIVSize {
		return "", fmt.Errorf("invalid key vaults IV length: want %d bytes, got %d", keyVaultsIVSize, len(iv))
	}

	// Go's cipher.AEAD.Seal returns ciphertext || authTag (last 16 bytes are the GCM tag).
	sealed := g.activeAEAD.Seal(nil, iv, []byte(plaintext), nil)
	tagOffset := len(sealed) - keyVaultsTagSize
	ciphertext := sealed[:tagOffset]
	authTag := sealed[tagOffset:]

	var b strings.Builder
	b.Grow(len(iv)*2 + 1 + len(authTag)*2 + 1 + len(ciphertext)*2)
	b.WriteString(hex.EncodeToString(iv))
	b.WriteByte(':')
	b.WriteString(hex.EncodeToString(authTag))
	b.WriteByte(':')
	b.WriteString(hex.EncodeToString(ciphertext))
	return b.String(), nil
}

// Decrypt decrypts "<ivHex>:<authTagHex>:<ciphertextHex>".
//
// Error and fallback boundaries match Node's KeyVaultsGateKeeper.decrypt():
//   - If encryptedData does not contain exactly 3 ':'-separated segments,
//     returns ErrInvalidEncryptedFormat.
//   - Otherwise attempts AES-GCM authentication with the active key first,
//     then the fallback key (if configured).
//   - Hex decoding errors, invalid IV/tag lengths (not 12/16 bytes), or GCM
//     authentication failures on all configured keys return
//     DecryptionResult{Plaintext: "", WasAuthentic: false} with a nil error.
func (g *KeyVaultsGateKeeper) Decrypt(encryptedData string) (DecryptionResult, error) {
	parts := strings.Split(encryptedData, ":")
	if len(parts) != 3 {
		return DecryptionResult{}, ErrInvalidEncryptedFormat
	}

	iv, err := hex.DecodeString(parts[0])
	if err != nil || len(iv) != keyVaultsIVSize {
		return DecryptionResult{}, nil
	}

	authTag, err := hex.DecodeString(parts[1])
	if err != nil || len(authTag) != keyVaultsTagSize {
		return DecryptionResult{}, nil
	}

	ciphertext, err := hex.DecodeString(parts[2])
	if err != nil {
		return DecryptionResult{}, nil
	}

	// Reassemble ciphertext || authTag expected by Go's cipher.AEAD.Open.
	combined := make([]byte, len(ciphertext)+len(authTag))
	copy(combined, ciphertext)
	copy(combined[len(ciphertext):], authTag)

	if plaintext, err := g.activeAEAD.Open(nil, iv, combined, nil); err == nil {
		return DecryptionResult{
			Plaintext:    string(plaintext),
			WasAuthentic: true,
		}, nil
	}

	if g.fallbackAEAD != nil {
		if plaintext, err := g.fallbackAEAD.Open(nil, iv, combined, nil); err == nil {
			return DecryptionResult{
				Plaintext:    string(plaintext),
				WasAuthentic: true,
			}, nil
		}
	}

	return DecryptionResult{}, nil
}

// DecryptUserKeyVaults decrypts a user's encrypted keyVaults payload and parses
// it as a JSON object, mirroring Node's KeyVaultsGateKeeper.getUserKeyVaults().
//
// An empty input returns an empty map immediately. Unauthentic ciphertexts or
// empty decrypted plaintexts silently return an empty map. Invalid JSON in an
// authentic plaintext logs an error via logger (or slog.Default() if nil) and
// returns an empty map. Structural format errors (not 3 colon-separated segments)
// propagate as errors.
func (g *KeyVaultsGateKeeper) DecryptUserKeyVaults(
	encryptedKeyVaults string,
	userID string,
	logger *slog.Logger,
) (map[string]any, error) {
	if encryptedKeyVaults == "" {
		return map[string]any{}, nil
	}

	res, err := g.Decrypt(encryptedKeyVaults)
	if err != nil {
		return nil, err
	}

	if !res.WasAuthentic || res.Plaintext == "" {
		return map[string]any{}, nil
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.Plaintext), &parsed); err != nil {
		if logger == nil {
			logger = slog.Default()
		}
		logger.Error("Failed to parse keyVaults",
			slog.String("userId", userID),
			slog.Any("error", err),
		)
		return map[string]any{}, nil
	}

	if parsed == nil {
		return map[string]any{}, nil
	}

	return parsed, nil
}

// GetUserKeyVaults decrypts and parses a user's encrypted keyVaults blob using
// KEY_VAULTS_SECRET / KEY_VAULTS_FALLBACK_SECRET from the environment.
//
// Matching Node's KeyVaultsGateKeeper.getUserKeyVaults():
//   - nil or empty string short-circuits to an empty map without reading or
//     validating environment keys.
//   - Key initialization errors and 3-part structural format errors propagate.
//   - Unauthentic ciphertexts or empty plaintexts silently return an empty map.
//   - Authentic non-JSON plaintexts log an error via slog.Default() and return an empty map.
func GetUserKeyVaults(encryptedKeyVaults *string, userID string) (map[string]any, error) {
	return GetUserKeyVaultsWithLogger(encryptedKeyVaults, userID, nil)
}

// GetUserKeyVaultsWithLogger behaves like GetUserKeyVaults, directing JSON
// parse failure logs to logger (or slog.Default() when logger is nil).
func GetUserKeyVaultsWithLogger(
	encryptedKeyVaults *string,
	userID string,
	logger *slog.Logger,
) (map[string]any, error) {
	if encryptedKeyVaults == nil || *encryptedKeyVaults == "" {
		return map[string]any{}, nil
	}

	gateKeeper, err := NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		return nil, err
	}

	return gateKeeper.DecryptUserKeyVaults(*encryptedKeyVaults, userID, logger)
}

func importAESGCM(secret, envName string) (cipher.AEAD, error) {
	rawKey, err := decodeBase64Key(secret)
	if err != nil {
		return nil, fmt.Errorf("%w: `%s`: %w", ErrInvalidBase64Secret, envName, err)
	}

	switch len(rawKey) {
	case 16, 24, 32:
	default:
		return nil, fmt.Errorf(
			"%w: `%s` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got %d bytes. Please run `openssl rand -base64 32` to create a valid key.",
			ErrInvalidKeyLength, envName, len(rawKey),
		)
	}

	block, err := aes.NewCipher(rawKey)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher for `%s`: %w", envName, err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create AES-GCM cipher for `%s`: %w", envName, err)
	}

	return aead, nil
}

// decodeBase64Key decodes a base64-encoded AES key while ignoring whitespace
// (matching Node's Buffer.from(secret, 'base64') behavior for whitespace-wrapped
// secrets) and tolerating unpadded or URL-safe base64 encodings.
func decodeBase64Key(secret string) ([]byte, error) {
	var b strings.Builder
	b.Grow(len(secret))
	for _, r := range secret {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	if cleaned == "" {
		return []byte{}, nil
	}

	isURLSafe := strings.ContainsAny(cleaned, "-_") && !strings.ContainsAny(cleaned, "+/")
	hasPadding := strings.ContainsRune(cleaned, '=')

	switch {
	case isURLSafe && hasPadding:
		return base64.URLEncoding.DecodeString(cleaned)
	case isURLSafe:
		return base64.RawURLEncoding.DecodeString(cleaned)
	case hasPadding:
		return base64.StdEncoding.DecodeString(cleaned)
	default:
		return base64.RawStdEncoding.DecodeString(cleaned)
	}
}
