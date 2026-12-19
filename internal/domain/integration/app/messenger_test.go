package app

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func TestEncryptSecretObject(t *testing.T) {
	cipher := testCipherForMessenger(t)
	encrypted, err := encryptSecretObject(cipher, map[string]any{"botToken": "tok"})
	if err != nil {
		t.Fatalf("encryptSecretObject: %v", err)
	}
	if encrypted == "" || encrypted == `{"botToken":"tok"}` {
		t.Fatalf("secret was not encrypted: %q", encrypted)
	}
	decrypted, err := cipher.Decrypt(encrypted)
	if err != nil || decrypted != `{"botToken":"tok"}` {
		t.Fatalf("decrypted = %q, %v", decrypted, err)
	}
	if _, err := encryptSecretObject(nil, map[string]any{"botToken": "tok"}); err == nil {
		t.Fatal("nil cipher accepted")
	} else if kind, ok := ErrorKindOf(err); !ok || kind != ErrorKindFailedPrecondition {
		t.Fatalf("nil cipher error = %v", err)
	}
	if _, err := encryptSecretObject(cipher, nil); err == nil {
		t.Fatal("nil credentials accepted")
	}
	if _, err := encryptSecretObject(cipher, map[string]any{"bad": make(chan int)}); err == nil {
		t.Fatal("unencodable credentials accepted")
	}
}

func TestMapStoreErrorForMessengerAndInboxSentinels(t *testing.T) {
	cases := []struct {
		err  error
		kind ErrorKind
		msg  string
	}{
		{store.ErrBotProviderApplicationConflict, ErrorKindConflict, "application id is already bound"},
		{store.ErrSystemBotProviderConflict, ErrorKindConflict, "system bot provider already exists for platform"},
		{store.ErrInstallationConflict, ErrorKindConflict, "messenger installation already exists"},
		{store.ErrInstallationOwnedByOther, ErrorKindConflict, "messenger installation belongs to another user"},
		{store.ErrInstallationRevoked, ErrorKindFailedPrecondition, "messenger installation is revoked"},
		{store.ErrLinkIdentityConflict, ErrorKindConflict, "messenger identity is already linked to another user"},
		{store.ErrLinkRelinkRequired, ErrorKindConflict, "unlink the existing messenger link before relinking"},
		{store.ErrLinkApplicationConflict, ErrorKindConflict, "messenger application id is already claimed"},
		{store.ErrInboxSourceConflict, ErrorKindConflict, "inbox source already delivered"},
	}
	for _, tc := range cases {
		mapped := mapStoreError("test", tc.err)
		kind, ok := ErrorKindOf(mapped)
		if !ok || kind != tc.kind || mapped.Error() != tc.msg {
			t.Fatalf("mapStoreError(%v) = %q, %v; want %q, %v", tc.err, mapped.Error(), kind, tc.msg, tc.kind)
		}
	}
}

func testCipherForMessenger(t *testing.T) *KeyVaultCipher {
	t.Helper()
	secret := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("m", 32)))
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	cipher, err := NewKeyVaultCipher(gateKeeper)
	if err != nil {
		t.Fatalf("NewKeyVaultCipher: %v", err)
	}
	return cipher
}
