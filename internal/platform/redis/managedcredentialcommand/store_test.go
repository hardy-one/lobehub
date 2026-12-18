package managedcredentialcommand_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialcommand"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestManagedCredentialCommandRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := managedcredentialcommand.New(env.Manager)

	// Verify digest matches Node `sha256(JSON.stringify([ticket, deviceId, sub, workspaceId]))`.
	wantPersonal := sha256.Sum256([]byte(`["tok","dev-1","u1",null]`))
	if got := managedcredentialcommand.Digest("tok", managedcredentialcommand.DeviceIdentity{
		DeviceID: "dev-1",
		Sub:      "u1",
	}); got != hex.EncodeToString(wantPersonal[:]) {
		t.Fatalf("personal digest mismatch: got %s, want %s", got, hex.EncodeToString(wantPersonal[:]))
	}
	wantWS := sha256.Sum256([]byte(`["tok","dev-1","ws-1","ws-1"]`))
	if got := managedcredentialcommand.Digest("tok", managedcredentialcommand.DeviceIdentity{
		DeviceID:    "dev-1",
		Sub:         "ws-1",
		WorkspaceID: strPtr("ws-1"),
	}); got != hex.EncodeToString(wantWS[:]) {
		t.Fatalf("workspace digest mismatch: got %s, want %s", got, hex.EncodeToString(wantWS[:]))
	}

	input := managedcredentialcommand.Input{
		Command:        "gh pr list",
		CredentialID:   42,
		Cwd:            strPtr("/repo"),
		DeviceID:       "dev-1",
		Key:            "github",
		OperationID:    "op-1",
		Sandbox:        boolPtr(true),
		SandboxNetwork: boolPtr(false),
		TopicID:        "tpc-1",
		UserID:         "u1",
	}

	ticket, ok, err := store.Issue(ctx, input)
	if err != nil || !ok || len(ticket) != 43 {
		t.Fatalf("Issue failed: ticket=%q ok=%v err=%v", ticket, ok, err)
	}

	// Wrong principal cannot consume OR burn the ticket!
	if _, ok, err := store.Consume(ctx, ticket, managedcredentialcommand.DeviceIdentity{
		DeviceID: "dev-other",
		Sub:      "u1",
	}); err != nil || ok {
		t.Fatalf("wrong device must not consume ticket")
	}

	// Right principal consumes atomically via GETDEL.
	consumed, ok, err := store.Consume(ctx, ticket, managedcredentialcommand.DeviceIdentity{
		DeviceID: "dev-1",
		Sub:      "u1",
	})
	if err != nil || !ok || consumed.Grant.Command != "gh pr list" || consumed.Grant.CredentialID != 42 {
		t.Fatalf("Consume failed: consumed=%+v ok=%v err=%v", consumed, ok, err)
	}

	// Second consume must fail (single-use GETDEL).
	if _, ok, err := store.Consume(ctx, ticket, managedcredentialcommand.DeviceIdentity{
		DeviceID: "dev-1",
		Sub:      "u1",
	}); err != nil || ok {
		t.Fatalf("second Consume must fail (GETDEL single-use)")
	}

	// Strict validation rejects untrimmed IDs and unknown JSON fields (secret smuggling).
	badInput := input
	badInput.UserID = " u1 "
	if _, ok, err := store.Issue(ctx, badInput); err != nil || ok {
		t.Fatalf("expected untrimmed userId to fail validation")
	}

	// Seed a record with an extra undeclared "env" field -> strict consume must reject it.
	fakeTicket := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" // 43 chars matching ^[\w-]{43}$
	principal := managedcredentialcommand.DeviceIdentity{DeviceID: "dev-1", Sub: "u1"}
	rawKey := env.FullKey(platformredis.ScopeAgentRun, managedcredentialcommand.Key(managedcredentialcommand.Digest(fakeTicket, principal)))
	smuggled := `{"expiresAt":` + "9999999999999" + `,"grant":{"command":"ls","credentialId":1,"deviceId":"dev-1","key":"k","operationId":"op","sandbox":true,"sandboxNetwork":false,"topicId":"t","userId":"u1","env":{"SECRET":"leak"}}}`
	if err := env.Raw.Set(ctx, rawKey, smuggled, time.Minute).Err(); err != nil {
		t.Fatalf("seed smuggled: %v", err)
	}
	if _, ok, err := store.Consume(ctx, fakeTicket, principal); err != nil || ok {
		t.Fatalf("strict consume must reject unknown field 'env'")
	}

	// Expired ticket via FixedClock is rejected.
	ticketExp, ok, err := store.Issue(ctx, input)
	if err != nil || !ok {
		t.Fatalf("Issue for expiry test failed: %v", err)
	}
	env.Clock.Advance(manageddeviceticket.TTL + time.Second)
	if _, ok, err := store.Consume(ctx, ticketExp, principal); err != nil || ok {
		t.Fatalf("expired ticket must be rejected")
	}
}
