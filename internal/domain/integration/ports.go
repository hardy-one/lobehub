// Package integration is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package integration

// SecretCipher encrypts and decrypts persisted secrets through the platform
// keyvault (internal/platform/crypto.KeyVaultsGateKeeper). Implementations
// must be safe for concurrent use. Connector credentials and inbound webhook
// secrets never reach a store unencrypted when a cipher is wired.
type SecretCipher interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// TokenGenerator produces a fresh inbound webhook token. The default app
// implementation draws 256 bits from crypto/rand and encodes them as base64url
// (mirroring apps/server/src/services/inboundWebhook/kinds/generic/token.ts).
type TokenGenerator func() (string, error)
