package app

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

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
	ciphertext, err := cipher.Encrypt(`{"apiKey":"secret-key-1"}`)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if strings.Contains(ciphertext, "secret-key-1") {
		t.Fatalf("ciphertext contains plaintext: %q", ciphertext)
	}
	plaintext, err := cipher.Decrypt(ciphertext)
	if err != nil || plaintext != `{"apiKey":"secret-key-1"}` {
		t.Fatalf("Decrypt = %q, %v", plaintext, err)
	}
	if _, err := cipher.Decrypt("not-a-valid-ciphertext"); err == nil {
		t.Fatal("invalid ciphertext decrypted without error")
	}
	if _, err := NewKeyVaultCipher(nil); err == nil {
		t.Fatal("nil gatekeeper accepted")
	}
}

func TestMapStoreError(t *testing.T) {
	cases := []struct {
		err  error
		kind ErrorKind
		msg  string
	}{
		{store.ErrAgentSlugConflict, ErrorKindConflict, "agent slug already exists in this scope"},
		{store.ErrAgentIDConflict, ErrorKindConflict, "agent already exists"},
		{store.ErrAgentTransferInProgress, ErrorKindConflict, "a previous transfer of this agent is still migrating its history"},
		{store.ErrAgentCopyInProgress, ErrorKindConflict, "a previous copy of this agent is still duplicating its history"},
		{store.ErrAgentSharedTransfer, ErrorKindFailedPrecondition, "agent cannot be transferred while a share exists"},
		{store.ErrAgentOwnedGroup, ErrorKindConflict, "agent belongs to a chat group and cannot be moved on its own"},
		{store.ErrAgentForeignContent, ErrorKindForbidden, "only the workspace owner can transfer an agent carrying others' conversations"},
		{store.ErrAccountRoutingConflict, ErrorKindConflict, "agent account routing key already exists"},
		{store.ErrAccountAgentConflict, ErrorKindConflict, "agent already has a live account with this kind, provider and identifier"},
		{store.ErrConflict, ErrorKindConflict, "resource already exists"},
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

func TestGenerateAgentIdentifiers(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		id, err := generateAgentID()
		if err != nil {
			t.Fatalf("generateAgentID: %v", err)
		}
		if !strings.HasPrefix(id, "agt_") || len(id) != len("agt_")+agentIDSize {
			t.Fatalf("agent id shape = %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate generated agent id %q", id)
		}
		seen[id] = true
		slug, err := generateAgentSlug()
		if err != nil {
			t.Fatalf("generateAgentSlug: %v", err)
		}
		parts := strings.Split(slug, "-")
		if len(parts) != 3 {
			t.Fatalf("slug shape = %q", slug)
		}
		for _, part := range parts {
			if len(part) != 4 {
				t.Fatalf("slug group shape = %q", slug)
			}
		}
	}
}

func TestNormalizeAgencyConfig(t *testing.T) {
	if value, err := normalizeAgencyConfig(nil, false); err != nil || value != nil {
		t.Fatalf("personal nil agency config = %#v, %v", value, err)
	}
	value, err := normalizeAgencyConfig(nil, true)
	if err != nil {
		t.Fatalf("workspace nil agency config: %v", err)
	}
	object := value.(map[string]any)
	if object["executionTargetSelectionPolicy"] != "member" || object["topicSharePolicy"] != "member" {
		t.Fatalf("workspace defaults = %#v", object)
	}
	if _, err := normalizeAgencyConfig("bad", false); err == nil {
		t.Fatal("non-object agency config accepted")
	}
	if _, err := normalizeAgencyConfig([]any{1}, true); err == nil {
		t.Fatal("array agency config accepted")
	}
	agent := Actor{UserID: "alice"}
	normalized, err := agent.normalized()
	if err != nil || normalized.UserID != "alice" {
		t.Fatalf("actor normalize = %#v, %v", normalized, err)
	}
	if _, err := (Actor{UserID: " "}).normalized(); err == nil {
		t.Fatal("blank actor user accepted")
	}
	clock := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if got := clock.UTC().Format("2006-01-02T15:04:05.000Z"); got != "2026-12-20T12:00:00.000Z" {
		t.Fatalf("clock format = %q", got)
	}
}
