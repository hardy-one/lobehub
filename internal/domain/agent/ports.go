// Package agent is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package agent

// SecretCipher encrypts and decrypts persisted secrets through the platform
// keyvault (internal/platform/crypto.KeyVaultsGateKeeper). Implementations
// must be safe for concurrent use. Agent account credentials never reach a
// store unencrypted when a cipher is wired.
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}
