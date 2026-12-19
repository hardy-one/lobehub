package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func newPersonalAccountStore(dbUser string, clock *time.Time) *store.AgentAccountStore {
	return store.NewAgentAccountStore(pgtest.DB, store.AgentAccountStoreOptions{
		UserID: dbUser,
		Clock:  func() time.Time { return *clock },
	})
}

func newWorkspaceAccountStore(dbUser, workspaceID string, clock *time.Time) *store.AgentAccountStore {
	return store.NewAgentAccountStore(pgtest.DB, store.AgentAccountStoreOptions{
		UserID:      dbUser,
		WorkspaceID: strPtr(workspaceID),
		Clock:       func() time.Time { return *clock },
	})
}

func createTestAgent(
	t *testing.T,
	agentStore *store.AgentStore,
	id, slug, visibility string,
) *store.AgentRecord {
	t.Helper()
	rec, err := agentStore.Create(context.Background(), store.CreateAgentInput{
		ID:         id,
		Slug:       strPtr(slug),
		Title:      strPtr("Agent " + id),
		Visibility: visibility,
	})
	if err != nil {
		t.Fatalf("create agent %s: %v", id, err)
	}
	return rec
}

func TestAgentAccountStorePersonalLifecycleAndSecrets(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	clock := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	ctx := context.Background()
	aliceAgentStore := newPersonalAgentStore("alice", &clock)
	bobAgentStore := newPersonalAgentStore("bob", &clock)
	createTestAgent(t, aliceAgentStore, "agt_a", "agent-a", "")
	createTestAgent(t, bobAgentStore, "agt_bob", "agent-bob", "")

	alice := newPersonalAccountStore("alice", &clock)
	bob := newPersonalAccountStore("bob", &clock)

	created, err := alice.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID:      "agt_a",
		Kind:         "mail",
		Provider:     "agent-mail",
		Identifier:   "alice@mail.test",
		DisplayName:  strPtr("Work"),
		Status:       "active",
		Capabilities: map[string]any{"receive": true, "send": false, "login": false},
		Metadata:     map[string]any{"inboxId": "in-1"},
		Settings:     map[string]any{"wake": map[string]any{"mode": "on"}},
	})
	if err != nil {
		t.Fatalf("alice CreateAccount: %v", err)
	}
	if created.ID == "" || created.AgentID != "agt_a" || created.UserID != "alice" ||
		created.WorkspaceID != nil || created.Kind != "mail" || created.Provider != "agent-mail" ||
		created.Identifier != "alice@mail.test" || created.Status != "active" ||
		created.DisplayName == nil || *created.DisplayName != "Work" ||
		created.HasCredential || created.CredentialHint != nil || created.RevokedAt != nil {
		t.Fatalf("created account = %#v", created)
	}
	if created.Capabilities["receive"] != true || created.Capabilities["send"] != false {
		t.Fatalf("created capabilities = %#v", created.Capabilities)
	}
	if created.Metadata["inboxId"] != "in-1" ||
		created.Settings["wake"].(map[string]any)["mode"] != "on" {
		t.Fatalf("created json = metadata=%#v settings=%#v", created.Metadata, created.Settings)
	}
	if !created.CreatedAt.Equal(clock) || !created.UpdatedAt.Equal(clock) || !created.AccessedAt.Equal(clock) {
		t.Fatalf("created timestamps = %#v", created)
	}

	// Default provisioning status when omitted.
	provisioning, err := alice.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a", Kind: "service", Provider: "user", Identifier: "login-a",
		Capabilities: map[string]any{"receive": false, "send": false, "login": true},
	})
	if err != nil || provisioning.Status != "provisioning" {
		t.Fatalf("default status account = %#v, %v", provisioning, err)
	}
	if provisioning.Metadata == nil || len(provisioning.Metadata) != 0 ||
		provisioning.Settings == nil || len(provisioning.Settings) != 0 {
		t.Fatalf("default json should be empty objects: %#v", provisioning)
	}

	// Scoped list, filters and cross-user isolation.
	items, total, err := alice.ListAccounts(ctx, store.ListAgentAccountsParams{})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("alice ListAccounts = %d items, total=%d, err=%v", len(items), total, err)
	}
	filtered, filteredTotal, err := alice.ListAccounts(ctx, store.ListAgentAccountsParams{
		AgentID: strPtr("agt_a"), Kind: "mail", Provider: strPtr("agent-mail"), LiveOnly: true,
	})
	if err != nil || filteredTotal != 1 || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("filtered ListAccounts = %#v total=%d err=%v", filtered, filteredTotal, err)
	}
	if bobItems, bobTotal, err := bob.ListAccounts(ctx, store.ListAgentAccountsParams{}); err != nil || bobTotal != 0 || len(bobItems) != 0 {
		t.Fatalf("bob ListAccounts = %#v total=%d err=%v", bobItems, bobTotal, err)
	}
	if _, err := bob.GetAccount(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetAccount err = %v, want ErrNotFound", err)
	}
	if _, err := bob.UpdateAccount(ctx, created.ID, store.AgentAccountUpdate{
		DisplayName: store.SetOptional(strPtr("stolen")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob UpdateAccount err = %v, want ErrNotFound", err)
	}
	if _, err := bob.SetCredential(ctx, created.ID, "cipher", map[string]any{"rotatedAt": "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob SetCredential err = %v, want ErrNotFound", err)
	}
	if _, err := bob.RevokeAccount(ctx, created.ID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob RevokeAccount err = %v, want ErrNotFound", err)
	}
	if _, err := bob.GetCredentialCiphertext(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetCredentialCiphertext err = %v, want ErrNotFound", err)
	}

	// Patch non-secret fields, clearing display_name and replacing JSON blobs.
	clock = clock.Add(time.Minute)
	updated, err := alice.UpdateAccount(ctx, created.ID, store.AgentAccountUpdate{
		DisplayName:  store.ClearOptional[*string](),
		Capabilities: store.SetOptional(map[string]any{"receive": false, "send": true}),
		Metadata:     store.SetOptional(map[string]any{"replaced": true}),
		Settings:     store.SetOptional(map[string]any{}),
	})
	if err != nil {
		t.Fatalf("alice UpdateAccount: %v", err)
	}
	if updated.DisplayName != nil || updated.Capabilities["send"] != true ||
		updated.Capabilities["receive"] != false || updated.Metadata["replaced"] != true ||
		len(updated.Settings) != 0 || !updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated account = %#v", updated)
	}
	if _, err := alice.UpdateAccount(ctx, created.ID, store.AgentAccountUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty UpdateAccount err = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.GetAccount(ctx, "not-a-uuid"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid uuid GetAccount err = %v, want ErrInvalidInput", err)
	}

	// Credential write and readback.
	clock = clock.Add(time.Minute)
	rotated, err := alice.SetCredential(ctx, created.ID, "cipher-1", map[string]any{
		"masked": "•••• 1", "rotatedAt": "2026-12-20T14:02:00.000Z",
	})
	if err != nil {
		t.Fatalf("alice SetCredential: %v", err)
	}
	if !rotated.HasCredential || rotated.CredentialHint == nil ||
		rotated.CredentialHint["masked"] != "•••• 1" || rotated.CredentialHint["rotatedAt"] == nil {
		t.Fatalf("rotated account = %#v", rotated)
	}
	ciphertext, err := alice.GetCredentialCiphertext(ctx, created.ID)
	if err != nil || ciphertext == nil || *ciphertext != "cipher-1" {
		t.Fatalf("alice GetCredentialCiphertext = %v, %v", ciphertext, err)
	}
	if raw := queryString(t, `SELECT credentials FROM agent_accounts WHERE id = $1::uuid`, created.ID); raw != "cipher-1" {
		t.Fatalf("stored credentials = %q", raw)
	}
	// A metadata patch leaves the credential in place.
	afterPatch, err := alice.UpdateAccount(ctx, created.ID, store.AgentAccountUpdate{
		Metadata: store.SetOptional(map[string]any{"patched": true}),
	})
	if err != nil || !afterPatch.HasCredential || afterPatch.CredentialHint == nil {
		t.Fatalf("post-credential patch = %#v, %v", afterPatch, err)
	}

	// Revoke preserving credentials, then revoke purging them.
	clock = clock.Add(time.Minute)
	revokedKeep, err := alice.RevokeAccount(ctx, created.ID, false)
	if err != nil {
		t.Fatalf("RevokeAccount keep: %v", err)
	}
	if revokedKeep.Status != "revoked" || revokedKeep.RevokedAt == nil || !revokedKeep.HasCredential ||
		revokedKeep.CredentialHint == nil {
		t.Fatalf("revoked keep = %#v", revokedKeep)
	}
	if keepCipher, err := alice.GetCredentialCiphertext(ctx, created.ID); err != nil || keepCipher == nil || *keepCipher != "cipher-1" {
		t.Fatalf("kept ciphertext = %v, %v", keepCipher, err)
	}
	revokedPurge, err := alice.RevokeAccount(ctx, created.ID, true)
	if err != nil {
		t.Fatalf("RevokeAccount purge: %v", err)
	}
	if revokedPurge.Status != "revoked" || revokedPurge.HasCredential || revokedPurge.CredentialHint != nil {
		t.Fatalf("revoked purge = %#v", revokedPurge)
	}
	if purgedCipher, err := alice.GetCredentialCiphertext(ctx, created.ID); err != nil || purgedCipher != nil {
		t.Fatalf("purged ciphertext = %v, %v", purgedCipher, err)
	}
	if _, liveTotal, err := alice.ListAccounts(ctx, store.ListAgentAccountsParams{LiveOnly: true}); err != nil || liveTotal != 1 {
		t.Fatalf("liveOnly after revoke total = %d, err=%v; want 1 (provisioning service)", liveTotal, err)
	}
}

func TestAgentAccountStoreUniqueConflictsAndRevokedReuse(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	ctx := context.Background()
	agentStore := newPersonalAgentStore("alice", &clock)
	createTestAgent(t, agentStore, "agt_a1", "agent-a1", "")
	createTestAgent(t, agentStore, "agt_a2", "agent-a2", "")
	accounts := newPersonalAccountStore("alice", &clock)

	first, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	})
	if err != nil {
		t.Fatalf("create first account: %v", err)
	}
	// Same agent + kind + provider + identifier violates the agent-scoped
	// partial unique index (and the global one; Postgres may report either).
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); !errors.Is(err, store.ErrConflict) ||
		(!errors.Is(err, store.ErrAccountAgentConflict) && !errors.Is(err, store.ErrAccountRoutingConflict)) {
		t.Fatalf("duplicate account err = %v, want agent/routing conflict", err)
	}
	// Different agent and kind on the same provider+identifier violates only
	// the global routing-key partial unique index.
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a2", Kind: "wallet", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": false, "send": true},
	}); !errors.Is(err, store.ErrAccountRoutingConflict) || !errors.Is(err, store.ErrConflict) {
		t.Fatalf("routing key conflict err = %v, want ErrAccountRoutingConflict", err)
	}
	// Different identifier / provider on the same agent+kind stays allowed.
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-x", Identifier: "handle-2",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); err != nil {
		t.Fatalf("different identifier create: %v", err)
	}
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-y", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); err != nil {
		t.Fatalf("different provider create: %v", err)
	}

	// Revoking the holder releases the routing key (partial indexes exclude
	// status='revoked'), so another agent/kind can claim it while the revoked
	// audit row remains.
	if _, err := accounts.RevokeAccount(ctx, first.ID, true); err != nil {
		t.Fatalf("revoke first: %v", err)
	}
	reused, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a2", Kind: "wallet", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": false, "send": true},
	})
	if err != nil {
		t.Fatalf("reuse routing key after revoke: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_accounts WHERE provider = 'provider-x' AND identifier = 'handle-1'`); got != 2 {
		t.Fatalf("rows for reused routing key = %d, want 2", got)
	}
	// The live replacement now blocks a third claim.
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); !errors.Is(err, store.ErrAccountRoutingConflict) {
		t.Fatalf("third claim err = %v, want ErrAccountRoutingConflict", err)
	}
	if _, err := accounts.RevokeAccount(ctx, reused.ID, true); err != nil {
		t.Fatalf("revoke reused: %v", err)
	}
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a1", Kind: "mail", Provider: "provider-x", Identifier: "handle-1",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); err != nil {
		t.Fatalf("reclaim after second revoke: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_accounts WHERE provider = 'provider-x' AND identifier = 'handle-1'`); got != 3 {
		t.Fatalf("rows after reclaim = %d, want 3", got)
	}
}

func TestAgentAccountStoreWorkspaceVisibilityAndTrashedAgent(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	clock := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	ctx := context.Background()

	aliceAgentStore := newWorkspaceAgentStore("alice", wsOne, &clock)
	bobAgentStore := newWorkspaceAgentStore("bob", wsOne, &clock)
	aliceOtherAgentStore := newWorkspaceAgentStore("alice", wsTwo, &clock)
	createTestAgent(t, aliceAgentStore, "agt_pub", "pub-agent", "public")
	createTestAgent(t, aliceAgentStore, "agt_priv", "priv-agent", "private")
	createTestAgent(t, bobAgentStore, "agt_bob", "bob-agent", "public")
	createTestAgent(t, aliceOtherAgentStore, "agt_other", "other-agent", "public")

	alice := newWorkspaceAccountStore("alice", wsOne, &clock)
	bob := newWorkspaceAccountStore("bob", wsOne, &clock)
	carol := newWorkspaceAccountStore("carol", wsOne, &clock)
	aliceOther := newWorkspaceAccountStore("alice", wsTwo, &clock)

	pubAccount, err := alice.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_pub", Kind: "mail", Provider: "agent-mail", Identifier: "pub@mail.test",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	})
	if err != nil {
		t.Fatalf("create pub account: %v", err)
	}
	if pubAccount.WorkspaceID == nil || *pubAccount.WorkspaceID != wsOne {
		t.Fatalf("workspace account = %#v", pubAccount)
	}
	privAccount, err := alice.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_priv", Kind: "mail", Provider: "agent-mail", Identifier: "priv@mail.test",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	})
	if err != nil {
		t.Fatalf("create priv account: %v", err)
	}
	if _, err := aliceOther.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_other", Kind: "mail", Provider: "agent-mail", Identifier: "other@mail.test",
		Status: "active", Capabilities: map[string]any{"receive": true, "send": true},
	}); err != nil {
		t.Fatalf("create other workspace account: %v", err)
	}

	// Public agent's account is visible across the workspace; the private
	// agent's account is hidden from every other member.
	bobItems, bobTotal, err := bob.ListAccounts(ctx, store.ListAgentAccountsParams{})
	if err != nil || bobTotal != 1 || len(bobItems) != 1 || bobItems[0].ID != pubAccount.ID {
		t.Fatalf("bob ListAccounts = %#v total=%d err=%v", bobItems, bobTotal, err)
	}
	if seen, err := bob.GetAccount(ctx, pubAccount.ID); err != nil || seen.ID != pubAccount.ID {
		t.Fatalf("bob GetAccount public = %#v, %v", seen, err)
	}
	if _, err := bob.GetAccount(ctx, privAccount.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetAccount private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.UpdateAccount(ctx, privAccount.ID, store.AgentAccountUpdate{
		DisplayName: store.SetOptional(strPtr("stolen")),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol UpdateAccount private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.SetCredential(ctx, privAccount.ID, "cipher", map[string]any{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol SetCredential private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.RevokeAccount(ctx, privAccount.ID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol RevokeAccount private err = %v, want ErrNotFound", err)
	}
	if _, err := carol.GetCredentialCiphertext(ctx, privAccount.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("carol GetCredentialCiphertext private err = %v, want ErrNotFound", err)
	}
	// Another workspace sees none of this workspace's rows.
	if otherItems, otherTotal, err := aliceOther.ListAccounts(ctx, store.ListAgentAccountsParams{}); err != nil || otherTotal != 1 || len(otherItems) != 1 {
		t.Fatalf("other workspace ListAccounts = %#v total=%d err=%v", otherItems, otherTotal, err)
	}
	if _, err := aliceOther.GetAccount(ctx, pubAccount.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace GetAccount err = %v, want ErrNotFound", err)
	}

	// Trashing the owning agent hides its accounts until restored.
	if _, err := aliceAgentStore.SoftDelete(ctx, "agt_pub"); err != nil {
		t.Fatalf("soft delete pub agent: %v", err)
	}
	if bobItems, bobTotal, err := bob.ListAccounts(ctx, store.ListAgentAccountsParams{}); err != nil || bobTotal != 0 || len(bobItems) != 0 {
		t.Fatalf("bob ListAccounts after trash = %#v total=%d err=%v", bobItems, bobTotal, err)
	}
	if _, err := alice.GetAccount(ctx, pubAccount.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice GetAccount trashed-agent account err = %v, want ErrNotFound", err)
	}
	if aliceItems, aliceTotal, err := alice.ListAccounts(ctx, store.ListAgentAccountsParams{}); err != nil || aliceTotal != 1 || len(aliceItems) != 1 || aliceItems[0].ID != privAccount.ID {
		t.Fatalf("alice ListAccounts after trash = %#v total=%d err=%v", aliceItems, aliceTotal, err)
	}
	if _, err := aliceAgentStore.Restore(ctx, "agt_pub"); err != nil {
		t.Fatalf("restore pub agent: %v", err)
	}
	if bobItems, bobTotal, err := bob.ListAccounts(ctx, store.ListAgentAccountsParams{}); err != nil || bobTotal != 1 || len(bobItems) != 1 {
		t.Fatalf("bob ListAccounts after restore = %#v total=%d err=%v", bobItems, bobTotal, err)
	}
}

func TestAgentAccountStoreListFiltersAndLiveOnly(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	ctx := context.Background()
	agentStore := newPersonalAgentStore("alice", &clock)
	createTestAgent(t, agentStore, "agt_1", "agent-1", "")
	createTestAgent(t, agentStore, "agt_2", "agent-2", "")
	accounts := newPersonalAccountStore("alice", &clock)

	inputs := []struct {
		id         string
		agentID    string
		kind       string
		provider   string
		status     string
		identifier string
	}{
		{"a1", "agt_1", "mail", "p1", "active", "id-1"},
		{"a2", "agt_1", "wallet", "p1", "provisioning", "id-2"},
		{"a3", "agt_2", "service", "p2", "suspended", "id-3"},
		{"a4", "agt_2", "mail", "p1", "active", "id-4"},
		{"a5", "agt_2", "phone", "p1", "active", "id-5"},
		{"a6", "agt_1", "mail", "p3", "revoked", "id-6"},
	}
	ids := make(map[string]string, len(inputs))
	for _, input := range inputs {
		clock = clock.Add(time.Second)
		rec, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
			AgentID: input.agentID, Kind: input.kind, Provider: input.provider,
			Identifier: input.identifier, Status: input.status,
			Capabilities: map[string]any{"receive": true, "send": false},
		})
		if err != nil {
			t.Fatalf("create %s: %v", input.id, err)
		}
		ids[input.id] = rec.ID
	}

	assertAccounts := func(name string, params store.ListAgentAccountsParams, wantKeys []string, wantTotal int) {
		t.Helper()
		items, total, err := accounts.ListAccounts(ctx, params)
		if err != nil {
			t.Fatalf("%s ListAccounts: %v", name, err)
		}
		if total != wantTotal || len(items) != len(wantKeys) {
			t.Fatalf("%s total=%d items=%d, want total=%d items=%d",
				name, total, len(items), wantTotal, len(wantKeys))
		}
		for i, key := range wantKeys {
			if items[i].ID != ids[key] {
				t.Fatalf("%s[%d] = %s, want %s", name, i, items[i].ID, ids[key])
			}
		}
	}

	assertAccounts("all", store.ListAgentAccountsParams{},
		[]string{"a6", "a5", "a4", "a3", "a2", "a1"}, 6)
	assertAccounts("page", store.ListAgentAccountsParams{Limit: 2, Offset: 1},
		[]string{"a5", "a4"}, 6)
	assertAccounts("agent", store.ListAgentAccountsParams{AgentID: strPtr("agt_1")},
		[]string{"a6", "a2", "a1"}, 3)
	assertAccounts("kind mail", store.ListAgentAccountsParams{Kind: "mail"},
		[]string{"a6", "a4", "a1"}, 3)
	assertAccounts("provider p1", store.ListAgentAccountsParams{Provider: strPtr("p1")},
		[]string{"a5", "a4", "a2", "a1"}, 4)
	// liveOnly keeps provisioning/active and drops revoked, suspended and the
	// retired phone kind.
	assertAccounts("liveOnly", store.ListAgentAccountsParams{LiveOnly: true},
		[]string{"a4", "a2", "a1"}, 3)
	assertAccounts("agent+kind+provider",
		store.ListAgentAccountsParams{
			AgentID: strPtr("agt_2"), Kind: "mail", Provider: strPtr("p1"), LiveOnly: true,
		},
		[]string{"a4"}, 1)
}

func TestAgentAccountStoreErrorsAndNilDB(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	ctx := context.Background()
	agentStore := newPersonalAgentStore("alice", &clock)
	createTestAgent(t, agentStore, "agt_a", "agent-a", "")

	var nilStore *store.AgentAccountStore
	if _, err := nilStore.CreateAccount(ctx, store.CreateAgentAccountInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store CreateAccount err = %v", err)
	}
	if _, _, err := nilStore.ListAccounts(ctx, store.ListAgentAccountsParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store ListAccounts err = %v", err)
	}
	nilDB := store.NewAgentAccountStore(nil, store.AgentAccountStoreOptions{UserID: "alice"})
	if _, err := nilDB.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a", Kind: "mail", Provider: "p", Identifier: "i",
		Capabilities: map[string]any{"receive": true, "send": true},
	}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db CreateAccount err = %v", err)
	}
	blankUser := store.NewAgentAccountStore(pgtest.DB, store.AgentAccountStoreOptions{})
	if _, err := blankUser.CreateAccount(ctx, store.CreateAgentAccountInput{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank user CreateAccount err = %v", err)
	}

	accounts := newPersonalAccountStore("alice", &clock)
	for _, input := range []store.CreateAgentAccountInput{
		{AgentID: "", Kind: "mail", Provider: "p", Identifier: "i", Capabilities: map[string]any{}},
		{AgentID: "agt_a", Kind: "", Provider: "p", Identifier: "i", Capabilities: map[string]any{}},
		{AgentID: "agt_a", Kind: "mail", Provider: "", Identifier: "i", Capabilities: map[string]any{}},
		{AgentID: "agt_a", Kind: "mail", Provider: "p", Identifier: "", Capabilities: map[string]any{}},
	} {
		if _, err := accounts.CreateAccount(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid CreateAccount %#v err = %v, want ErrInvalidInput", input, err)
		}
	}
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_missing", Kind: "mail", Provider: "p", Identifier: "i",
		Capabilities: map[string]any{"receive": true, "send": true},
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing agent CreateAccount err = %v, want ErrReferenceViolation", err)
	}
	if _, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a", Kind: "mail", Provider: "p", Identifier: "i",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("nil capabilities CreateAccount err = %v, want ErrInvalidInput", err)
	}
	valid, err := accounts.CreateAccount(ctx, store.CreateAgentAccountInput{
		AgentID: "agt_a", Kind: "mail", Provider: "p", Identifier: "i",
		Capabilities: map[string]any{"receive": true, "send": true},
	})
	if err != nil {
		t.Fatalf("create valid account: %v", err)
	}
	for _, operation := range []struct {
		name string
		call func() error
	}{
		{"GetAccount", func() error { _, err := accounts.GetAccount(ctx, "bad"); return err }},
		{"UpdateAccount", func() error {
			_, err := accounts.UpdateAccount(ctx, "bad", store.AgentAccountUpdate{})
			return err
		}},
		{"SetCredential", func() error { _, err := accounts.SetCredential(ctx, "bad", "c", nil); return err }},
		{"RevokeAccount", func() error { _, err := accounts.RevokeAccount(ctx, "bad", true); return err }},
		{"GetCredentialCiphertext", func() error { _, err := accounts.GetCredentialCiphertext(ctx, "bad"); return err }},
	} {
		if err := operation.call(); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("%s bad uuid err = %v, want ErrInvalidInput", operation.name, err)
		}
	}
	if _, err := accounts.UpdateAccount(ctx, valid.ID, store.AgentAccountUpdate{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty UpdateAccount err = %v, want ErrInvalidInput", err)
	}
	if _, err := accounts.SetCredential(ctx, valid.ID, "cipher", nil); err != nil {
		t.Fatalf("SetCredential nil hint: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := accounts.ListAccounts(cancelled, store.ListAgentAccountsParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ListAccounts err = %v", err)
	}
}
