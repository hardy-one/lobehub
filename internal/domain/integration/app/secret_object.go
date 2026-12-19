package app

import (
	"encoding/json"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
)

// encryptSecretObject serialises a credential object as canonical JSON and
// encrypts it through the keyvault port. A missing cipher is a precondition
// failure, never a reason to persist plaintext.
func encryptSecretObject(cipher integration.SecretCipher, value map[string]any) (string, error) {
	if value == nil {
		return "", badRequest("credentials are required")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", badRequest("credentials must be a JSON object")
	}
	if cipher == nil {
		return "", failedPrecondition("secure secret storage is unavailable")
	}
	ciphertext, err := cipher.Encrypt(string(raw))
	if err != nil {
		return "", internalError("encrypt credentials", err)
	}
	return ciphertext, nil
}
