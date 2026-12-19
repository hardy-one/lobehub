package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestAgentBotProviderStoreLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_bob_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_private", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_other_ws", "alice", strPtr(wsTwo), "public")

	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "bob", Clock: now,
	})

	created, err := alice.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID:               "agt_alice_personal",
		Platform:              "discord",
		ApplicationID:         "discord-app-1",
		CredentialsCiphertext: strPtr("cipher-1"),
		Enabled:               true,
		Settings:              map[string]any{"dmPolicy": "open"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil ||
		created.AgentID != "agt_alice_personal" || created.Platform != "discord" ||
		created.ApplicationID != "discord-app-1" || !created.HasCredentials ||
		!created.Enabled || created.Settings["dmPolicy"] != "open" ||
		!created.LastActiveAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) {
		t.Fatalf("created provider = %#v", created)
	}

	// (platform, application_id) is globally unique, even across users.
	if _, err := bob.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID:       "agt_bob_personal",
		Platform:      "discord",
		ApplicationID: "discord-app-1",
		Enabled:       true,
	}); !errors.Is(err, store.ErrBotProviderApplicationConflict) {
		t.Fatalf("duplicate application err = %v, want bot provider conflict", err)
	}
	// The bound agent must be usable in the caller's scope.
	if _, err := bob.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID:       "agt_alice_personal",
		Platform:      "discord",
		ApplicationID: "discord-app-bob",
		Enabled:       true,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign agent err = %v, want ErrReferenceViolation", err)
	}
	if _, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil || !ok {
		t.Fatalf("GetCredentialsCiphertext = ok:%v err:%v", ok, err)
	} else if ciphertext, _, _ := alice.GetCredentialsCiphertext(ctx, created.ID); ciphertext != "cipher-1" {
		t.Fatalf("ciphertext = %q", ciphertext)
	}
	if _, err := bob.GetByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v, want ErrNotFound", err)
	}
	if items, err := bob.List(ctx, store.AgentBotProviderQuery{}); err != nil || len(items) != 0 {
		t.Fatalf("bob List = %v, %v", items, err)
	}
	filtered, err := alice.List(ctx, store.AgentBotProviderQuery{
		AgentID: strPtr("agt_alice_personal"), Platform: strPtr("discord"),
	})
	if err != nil || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("filtered List = %v, %v", filtered, err)
	}

	clock = clock.Add(time.Minute)
	updated, err := alice.Update(ctx, created.ID, store.AgentBotProviderUpdate{
		Platform:              store.SetOptional("slack"),
		ApplicationID:         store.SetOptional("slack-app-1"),
		CredentialsCiphertext: store.SetOptional(strPtr("cipher-2")),
		Enabled:               store.SetOptional(false),
		Settings:              store.SetOptional(map[string]any{"mode": "mention"}),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Platform != "slack" || updated.ApplicationID != "slack-app-1" ||
		updated.Enabled || updated.Settings["mode"] != "mention" ||
		!updated.UpdatedAt.Equal(clock) || !updated.LastActiveAt.Equal(clock.Add(-time.Minute)) {
		t.Fatalf("updated provider = %#v", updated)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil ||
		!ok || ciphertext != "cipher-2" {
		t.Fatalf("updated ciphertext = %q/%v, %v", ciphertext, ok, err)
	}
	if _, err := alice.Update(ctx, created.ID, store.AgentBotProviderUpdate{
		CredentialsCiphertext: store.ClearOptional[*string](),
		Settings:              store.ClearOptional[map[string]any](),
	}); err != nil {
		t.Fatalf("clear credentials/settings: %v", err)
	}
	if _, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil || ok {
		t.Fatalf("cleared credentials = ok:%v err:%v", ok, err)
	}

	activeAt := clock.Add(2 * time.Minute)
	clock = activeAt
	active, err := alice.MarkActive(ctx, created.ID)
	if err != nil {
		t.Fatalf("MarkActive: %v", err)
	}
	if !active.LastActiveAt.Equal(activeAt) || !active.UpdatedAt.Equal(clock.Add(-2*time.Minute)) {
		t.Fatalf("MarkActive record = %#v", active)
	}

	// Workspace scope: members see public-agent bindings, never a colleague's
	// private agent binding, and other workspaces see nothing.
	aliceWS := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	bobWS := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: now,
	})
	otherWS := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: now,
	})
	publicProvider, err := aliceWS.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID: "agt_ws_public", Platform: "discord", ApplicationID: "ws-public-app",
		Enabled: true, CredentialsCiphertext: strPtr("cipher-ws-public"),
	})
	if err != nil {
		t.Fatalf("aliceWS Create public: %v", err)
	}
	privateProvider, err := aliceWS.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID: "agt_ws_private", Platform: "discord", ApplicationID: "ws-private-app",
		Enabled: true, CredentialsCiphertext: strPtr("cipher-ws-private"),
	})
	if err != nil {
		t.Fatalf("aliceWS Create private: %v", err)
	}
	if _, err := bobWS.GetByID(ctx, privateProvider.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob private GetByID err = %v, want ErrNotFound", err)
	}
	if item, err := bobWS.GetByID(ctx, publicProvider.ID); err != nil || item.ID != publicProvider.ID {
		t.Fatalf("bob public GetByID = %#v, %v", item, err)
	}
	bobItems, err := bobWS.List(ctx, store.AgentBotProviderQuery{})
	if err != nil || len(bobItems) != 1 || bobItems[0].ID != publicProvider.ID {
		t.Fatalf("bobWS List = %v, %v", bobItems, err)
	}
	if items, err := otherWS.List(ctx, store.AgentBotProviderQuery{}); err != nil || len(items) != 0 {
		t.Fatalf("otherWS List = %v, %v", items, err)
	}
	if _, err := otherWS.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID: "agt_other_ws", Platform: "discord", ApplicationID: "cross-scope-app",
		Enabled: true,
	}); err != nil {
		t.Fatalf("otherWS create own agent: %v", err)
	}
	if _, err := bobWS.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID: "agt_other_ws", Platform: "discord", ApplicationID: "cross-scope-agent",
		Enabled: true,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("bobWS cross workspace agent err = %v", err)
	}

	if err := alice.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := alice.Delete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
	if _, err := store.NewAgentBotProviderStore(nil, store.AgentBotProviderStoreOptions{
		UserID: "alice",
	}).List(ctx, store.AgentBotProviderQuery{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestSystemBotProviderStoreLifecycle(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	providers := store.NewSystemBotProviderStore(pgtest.DB, func() time.Time { return clock })

	created, isNew, err := providers.Upsert(ctx, store.SystemBotProviderUpsertInput{
		Platform:              "discord",
		ApplicationID:         strPtr("discord-app"),
		CredentialsCiphertext: "encrypted-1",
		Enabled:               true,
		Settings:              map[string]any{"mode": "websocket"},
		ConnectionMode:        strPtr("websocket"),
	})
	if err != nil {
		t.Fatalf("Upsert create: %v", err)
	}
	if !isNew || created.Platform != "discord" || !created.Enabled ||
		!created.HasCredentials || created.ApplicationID == nil ||
		*created.ApplicationID != "discord-app" || created.ConnectionMode == nil ||
		*created.ConnectionMode != "websocket" || created.Settings["mode"] != "websocket" {
		t.Fatalf("created system provider = %#v, created=%v", created, isNew)
	}

	clock = clock.Add(time.Minute)
	replaced, isNew, err := providers.Upsert(ctx, store.SystemBotProviderUpsertInput{
		Platform:              "discord",
		ApplicationID:         strPtr("discord-app-2"),
		CredentialsCiphertext: "encrypted-2",
		Enabled:               false,
		Settings:              map[string]any{"mode": "webhook"},
	})
	if err != nil {
		t.Fatalf("Upsert replace: %v", err)
	}
	if isNew || replaced.ID != created.ID || !replaced.CreatedAt.Equal(created.CreatedAt) ||
		!replaced.UpdatedAt.Equal(clock) || replaced.Enabled ||
		replaced.Settings["mode"] != "webhook" || replaced.ConnectionMode != nil {
		t.Fatalf("replaced system provider = %#v created=%v", replaced, isNew)
	}
	if _, _, err := providers.Upsert(ctx, store.SystemBotProviderUpsertInput{
		Platform:              "telegram",
		CredentialsCiphertext: "encrypted-tg",
		Enabled:               true,
	}); err != nil {
		t.Fatalf("Upsert telegram: %v", err)
	}

	items, err := providers.List(ctx)
	if err != nil || len(items) != 2 || items[0].Platform != "discord" ||
		items[1].Platform != "telegram" {
		t.Fatalf("List = %v, %v", items, err)
	}
	fetched, err := providers.GetByID(ctx, created.ID)
	if err != nil || fetched.ID != created.ID {
		t.Fatalf("GetByID = %#v, %v", fetched, err)
	}
	clock = clock.Add(time.Minute)
	updated, err := providers.Update(ctx, created.ID, store.SystemBotProviderUpdate{
		ApplicationID:         store.SetOptional(strPtr("discord-app-3")),
		ConnectionMode:        store.SetOptional(strPtr("webhook")),
		Settings:              store.SetOptional(map[string]any{"mode": "webhook-v2"}),
		CredentialsCiphertext: store.SetOptional("encrypted-3"),
		Enabled:               store.SetOptional(true),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.ApplicationID == nil || *updated.ApplicationID != "discord-app-3" ||
		updated.ConnectionMode == nil || *updated.ConnectionMode != "webhook" ||
		updated.Settings["mode"] != "webhook-v2" || !updated.Enabled ||
		!updated.UpdatedAt.Equal(clock) {
		t.Fatalf("updated system provider = %#v", updated)
	}
	clock = clock.Add(time.Minute)
	disabled, err := providers.SetEnabled(ctx, created.ID, false)
	if err != nil || disabled.Enabled || !disabled.UpdatedAt.Equal(clock) {
		t.Fatalf("SetEnabled = %#v, %v", disabled, err)
	}
	if err := providers.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := providers.Delete(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete err = %v", err)
	}
	if _, err := providers.GetByID(ctx, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing GetByID err = %v", err)
	}
	if _, err := store.NewSystemBotProviderStore(nil, nil).List(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}
