package app

import (
	"errors"

	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

// KeyVaultCipher adapts platform/crypto.KeyVaultsGateKeeper (byte-compatible
// with the Node KeyVaultsEncrypt module) to the integration.SecretCipher port.
// Decryption treats an inauthentic payload as an error rather than returning
// empty plaintext, so callers never mistake a failed authentication for an
// empty secret.
type KeyVaultCipher struct {
	gateKeeper *crypto.KeyVaultsGateKeeper
}

// NewKeyVaultCipher wraps an initialized KeyVaultsGateKeeper.
func NewKeyVaultCipher(gateKeeper *crypto.KeyVaultsGateKeeper) (*KeyVaultCipher, error) {
	if gateKeeper == nil {
		return nil, errors.New("integration/app: keyvaults gatekeeper is required")
	}
	return &KeyVaultCipher{gateKeeper: gateKeeper}, nil
}

// KeyVaultCipherFromEnv builds the cipher from KEY_VAULTS_SECRET and optional
// KEY_VAULTS_FALLBACK_SECRET.
func KeyVaultCipherFromEnv() (*KeyVaultCipher, error) {
	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		return nil, err
	}
	return NewKeyVaultCipher(gateKeeper)
}

// Encrypt implements integration.SecretCipher.
func (c *KeyVaultCipher) Encrypt(plaintext string) (string, error) {
	if c == nil || c.gateKeeper == nil {
		return "", errors.New("integration/app: keyvaults gatekeeper is not configured")
	}
	return c.gateKeeper.Encrypt(plaintext)
}

// Decrypt implements integration.SecretCipher.
func (c *KeyVaultCipher) Decrypt(ciphertext string) (string, error) {
	if c == nil || c.gateKeeper == nil {
		return "", errors.New("integration/app: keyvaults gatekeeper is not configured")
	}
	result, err := c.gateKeeper.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	if !result.WasAuthentic {
		return "", errors.New("integration/app: secret authentication failed")
	}
	return result.Plaintext, nil
}
