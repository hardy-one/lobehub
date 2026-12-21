package app

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

func TestConnectorCredentialsCanonicalJSON(t *testing.T) {
	cases := []struct {
		name string
		in   ConnectorCredentials
		want string
	}{
		{
			name: "bearer",
			in:   ConnectorCredentials{Type: "bearer", Token: "tok"},
			want: `{"type":"bearer","token":"tok"}`,
		},
		{
			name: "api key",
			in:   ConnectorCredentials{Type: "apikey", APIKey: "key"},
			want: `{"type":"apikey","apiKey":"key"}`,
		},
		{
			name: "header",
			in:   ConnectorCredentials{Type: "header", Headers: map[string]string{"Authorization": "Bearer x"}},
			want: `{"type":"header","headers":{"Authorization":"Bearer x"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.in.canonicalJSON()
			if err != nil || got != tc.want {
				t.Fatalf("canonicalJSON = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	for _, bad := range []ConnectorCredentials{
		{Type: "bearer"},
		{Type: "apikey"},
		{Type: "header", Headers: map[string]string{}},
		{Type: "header", Headers: map[string]string{" ": "v"}},
		{Type: "unknown"},
	} {
		if _, err := bad.canonicalJSON(); err == nil {
			t.Fatalf("expected error for %#v", bad)
		}
	}
}

func TestMapStoreError(t *testing.T) {
	cases := []struct {
		err  error
		kind ErrorKind
		msg  string
	}{
		{store.ErrManagedDeviceConflict, ErrorKindConflict, "device is a managed cloud device and cannot be overwritten"},
		{store.ErrPrivateDeviceConflict, ErrorKindConflict, "device is already privately enrolled by another workspace member"},
		{store.ErrWebhookDedupeConflict, ErrorKindConflict, "webhook dedupe key already exists"},
		{store.ErrWebhookLimitUser, ErrorKindRateLimited, "inbound webhook user subscription limit reached"},
		{store.ErrWebhookLimitTopic, ErrorKindRateLimited, "inbound webhook topic subscription limit reached"},
		{store.ErrWebhookLimitWorkspace, ErrorKindRateLimited, "inbound webhook workspace subscription limit reached"},
		{store.ErrWebhookChannelUnavailable, ErrorKindBadRequest, "channel delivery target is unavailable"},
		{store.ErrPluginConflict, ErrorKindConflict, "installed plugin already exists"},
		{store.ErrSkillIDConflict, ErrorKindConflict, "skill id already exists"},
		{store.ErrSkillNameConflict, ErrorKindConflict, "skill name already exists in scope"},
		{store.ErrSkillVersionConflict, ErrorKindConflict, "skill version already exists"},
		{store.ErrSkillVersionStale, ErrorKindFailedPrecondition, "skill version is stale; reload and retry"},
		{store.ErrSkillBindingConflict, ErrorKindConflict, "skill binding already exists"},
		{store.ErrConnectorLinkNotFound, ErrorKindNotFound, "connector account not found"},
		{store.ErrConnectorLinkNameTaken, ErrorKindConflict, "an account with this name already exists"},
		{store.ErrConnectorToolConflict, ErrorKindConflict, "connector tool already exists"},
		{store.ErrCipherUnavailable, ErrorKindFailedPrecondition, "secure secret storage is unavailable"},
		{store.ErrNotMember, ErrorKindForbidden, "workspace membership required"},
		{store.ErrScopeMismatch, ErrorKindFailedPrecondition, "workspace context is required"},
		{store.ErrInvalidInput, ErrorKindBadRequest, "invalid input"},
		{store.ErrReferenceViolation, ErrorKindNotFound, "referenced record not found"},
		{store.ErrNotFound, ErrorKindNotFound, "resource not found"},
	}
	for _, tc := range cases {
		mapped := mapStoreError("test", tc.err)
		kind, ok := ErrorKindOf(mapped)
		if !ok || kind != tc.kind {
			t.Fatalf("mapStoreError(%v) kind = %q, want %q", tc.err, kind, tc.kind)
		}
		if mapped.Error() != tc.msg {
			t.Fatalf("mapStoreError(%v) msg = %q, want %q", tc.err, mapped.Error(), tc.msg)
		}
	}
	if mapped := mapStoreError("test", store.ErrNilDB); mapped.Error() != "internal error" {
		t.Fatalf("nil db mapped to %q", mapped.Error())
	}
	if mapped := mapStoreError("test", context.Canceled); !errors.Is(mapped, context.Canceled) {
		t.Fatalf("context canceled was not preserved: %v", mapped)
	}
}

func TestKeyVaultCipherRoundTrip(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("v", 32)))
	gateKeeper, err := crypto.NewKeyVaultsGateKeeper(secret, "")
	if err != nil {
		t.Fatalf("NewKeyVaultsGateKeeper: %v", err)
	}
	cipher, err := NewKeyVaultCipher(gateKeeper)
	if err != nil {
		t.Fatalf("NewKeyVaultCipher: %v", err)
	}
	ciphertext, err := cipher.Encrypt(`{"type":"bearer","token":"tok"}`)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if strings.Contains(ciphertext, "tok") {
		t.Fatalf("ciphertext contains plaintext: %q", ciphertext)
	}
	plaintext, err := cipher.Decrypt(ciphertext)
	if err != nil || plaintext != `{"type":"bearer","token":"tok"}` {
		t.Fatalf("Decrypt = %q, %v", plaintext, err)
	}
	if _, err := cipher.Decrypt("not-a-valid-ciphertext"); err == nil {
		t.Fatal("invalid ciphertext decrypted without error")
	}
	if _, err := NewKeyVaultCipher(nil); err == nil {
		t.Fatal("nil gatekeeper accepted")
	}
}
