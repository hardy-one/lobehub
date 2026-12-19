package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestMessengerInstallationStoreLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewMessengerInstallationStore(pgtest.DB, store.MessengerInstallationStoreOptions{
		InstallerUserID: "alice", Clock: now,
	})
	bob := store.NewMessengerInstallationStore(pgtest.DB, store.MessengerInstallationStoreOptions{
		InstallerUserID: "bob", Clock: now,
	})

	expires := clock.Add(24 * time.Hour)
	created, err := alice.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:                  "slack",
		TenantID:                  "team-1",
		ApplicationID:             "app-1",
		AccountID:                 strPtr("bot-user-1"),
		CredentialsCiphertext:     "encrypted-creds-1",
		Metadata:                  map[string]any{"tenantName": "Acme"},
		TokenExpiresAt:            &expires,
		InstalledByPlatformUserID: strPtr("platform-user-1"),
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if created.Platform != "slack" || created.TenantID != "team-1" ||
		created.ApplicationID != "app-1" || !created.HasCredentials ||
		created.AccountID == nil || *created.AccountID != "bot-user-1" ||
		created.InstalledByUserID == nil || *created.InstalledByUserID != "alice" ||
		created.RevokedAt != nil || created.Metadata["tenantName"] != "Acme" ||
		created.TokenExpiresAt == nil || !created.TokenExpiresAt.Equal(expires) ||
		!created.CreatedAt.Equal(clock) || !created.UpdatedAt.Equal(clock) {
		t.Fatalf("created installation = %#v", created)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil ||
		!ok || ciphertext != "encrypted-creds-1" {
		t.Fatalf("ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	// Installer scope isolates every read/write from another user.
	if _, err := bob.GetByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByID err = %v", err)
	}
	if items, err := bob.ListActive(ctx, nil); err != nil || len(items) != 0 {
		t.Fatalf("bob ListActive = %v, %v", items, err)
	}
	if _, err := bob.Revoke(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob Revoke err = %v", err)
	}
	if _, err := bob.RotateCredentials(ctx, created.ID, "bob-cipher", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob RotateCredentials err = %v", err)
	}
	if _, err := bob.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:              "slack",
		TenantID:              "team-1",
		ApplicationID:         "app-1",
		CredentialsCiphertext: "bob-cipher",
	}); !errors.Is(err, store.ErrInstallationOwnedByOther) {
		t.Fatalf("bob overwrite Upsert err = %v", err)
	}

	// Re-installing the same key updates in place and keeps id/created_at.
	clock = clock.Add(time.Minute)
	reinstalled, err := alice.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:              "slack",
		TenantID:              "team-1",
		ApplicationID:         "app-1",
		CredentialsCiphertext: "encrypted-creds-2",
	})
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if reinstalled.ID != created.ID || !reinstalled.CreatedAt.Equal(created.CreatedAt) ||
		!reinstalled.UpdatedAt.Equal(clock) || reinstalled.RevokedAt != nil ||
		reinstalled.Metadata["tenantName"] != nil {
		t.Fatalf("reinstalled = %#v", reinstalled)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil ||
		!ok || ciphertext != "encrypted-creds-2" {
		t.Fatalf("reinstalled ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	clock = clock.Add(time.Minute)
	rotated, err := alice.RotateCredentials(ctx, created.ID, "encrypted-creds-3", nil)
	if err != nil {
		t.Fatalf("RotateCredentials: %v", err)
	}
	if rotated.TokenExpiresAt != nil || !rotated.UpdatedAt.Equal(clock) {
		t.Fatalf("rotated = %#v", rotated)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID); err != nil ||
		!ok || ciphertext != "encrypted-creds-3" {
		t.Fatalf("rotated ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	clock = clock.Add(time.Minute)
	revoked, err := alice.Revoke(ctx, created.ID)
	if err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if revoked.RevokedAt == nil || !revoked.RevokedAt.Equal(clock) ||
		!revoked.UpdatedAt.Equal(clock) {
		t.Fatalf("revoked = %#v", revoked)
	}
	again, err := alice.Revoke(ctx, created.ID)
	if err != nil || again.RevokedAt == nil || !again.RevokedAt.Equal(clock) {
		t.Fatalf("idempotent Revoke = %#v, %v", again, err)
	}
	if items, err := alice.ListActive(ctx, nil); err != nil || len(items) != 0 {
		t.Fatalf("ListActive after revoke = %v, %v", items, err)
	}
	if _, err := alice.RotateCredentials(ctx, created.ID, "encrypted-creds-4", nil); !errors.Is(err, store.ErrInstallationRevoked) {
		t.Fatalf("rotate revoked err = %v, want ErrInstallationRevoked", err)
	}

	clock = clock.Add(time.Minute)
	reactivated, err := alice.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:              "slack",
		TenantID:              "team-1",
		ApplicationID:         "app-1",
		CredentialsCiphertext: "encrypted-creds-5",
	})
	if err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if reactivated.ID != created.ID || reactivated.RevokedAt != nil {
		t.Fatalf("reactivated = %#v", reactivated)
	}
	if _, err := alice.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:              "discord",
		TenantID:              "guild-1",
		ApplicationID:         "discord-app",
		CredentialsCiphertext: "discord-cipher",
	}); err != nil {
		t.Fatalf("second platform Upsert: %v", err)
	}
	items, err := alice.ListActive(ctx, strPtr("slack"))
	if err != nil || len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("ListActive filtered = %v, %v", items, err)
	}
	if _, err := store.NewMessengerInstallationStore(nil, store.MessengerInstallationStoreOptions{
		InstallerUserID: "alice",
	}).GetByID(ctx, created.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestMessengerAccountLinkStoreLifecycleAndConflicts(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewMessengerAccountLinkStore(pgtest.DB, store.MessengerAccountLinkStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewMessengerAccountLinkStore(pgtest.DB, store.MessengerAccountLinkStoreOptions{
		UserID: "bob", Clock: now,
	})

	created, err := alice.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:              "telegram",
		TenantID:              "",
		PlatformUserID:        "tg-alice",
		PlatformUsername:      strPtr("@alice"),
		ApplicationID:         store.SetOptional[*string](nil),
		CredentialsCiphertext: strPtr("cipher-link-1"),
		ActiveAgentID:         store.SetOptional(strPtr("agt_alice_personal")),
	})
	if err != nil {
		t.Fatalf("UpsertForPlatform create: %v", err)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil ||
		created.Platform != "telegram" || created.TenantID != "" ||
		created.PlatformUserID != "tg-alice" || created.PlatformUsername == nil ||
		*created.PlatformUsername != "@alice" || created.ApplicationID != nil ||
		!created.HasCredentials || created.ActiveAgentID == nil ||
		*created.ActiveAgentID != "agt_alice_personal" {
		t.Fatalf("created link = %#v", created)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID, "telegram"); err != nil ||
		!ok || ciphertext != "cipher-link-1" {
		t.Fatalf("link ciphertext = %q/%v, %v", ciphertext, ok, err)
	}

	// Cross-user reads and deletes are isolated.
	if _, err := bob.GetByPlatform(ctx, "telegram", strPtr("")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetByPlatform err = %v", err)
	}
	if items, err := bob.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("bob List = %v, %v", items, err)
	}
	if _, err := bob.SetActiveAgent(ctx, "telegram", nil, nil, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob SetActiveAgent err = %v", err)
	}
	if err := bob.DeleteByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob DeleteByID err = %v", err)
	}
	if _, _, err := alice.GetCredentialsCiphertext(ctx, "bad-id", "telegram"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid uuid err = %v", err)
	}

	// The same IM identity cannot be claimed by a second LobeHub user.
	if _, err := bob.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "telegram",
		TenantID:       "",
		PlatformUserID: "tg-alice",
	}); !errors.Is(err, store.ErrLinkIdentityConflict) {
		t.Fatalf("identity conflict err = %v", err)
	}
	// A user cannot silently switch to a different IM identity in the same tenant.
	if _, err := alice.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "telegram",
		TenantID:       "",
		PlatformUserID: "tg-alice-other",
	}); !errors.Is(err, store.ErrLinkRelinkRequired) {
		t.Fatalf("relink-required err = %v", err)
	}

	// Refreshing the same identity updates in place and preserves omitted
	// credentials/application while clearing an omitted username.
	clock = clock.Add(time.Minute)
	refreshed, err := alice.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "telegram",
		TenantID:       "",
		PlatformUserID: "tg-alice",
		ApplicationID:  store.SetOptional(strPtr("tg-app-1")),
		ActiveAgentID:  store.SetOptional(strPtr("agt_ws_public")),
		WorkspaceID:    strPtr(wsOne),
	})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshed.ID != created.ID || refreshed.PlatformUsername != nil ||
		refreshed.ApplicationID == nil || *refreshed.ApplicationID != "tg-app-1" ||
		refreshed.ActiveAgentID == nil || *refreshed.ActiveAgentID != "agt_ws_public" ||
		refreshed.WorkspaceID == nil || *refreshed.WorkspaceID != wsOne ||
		!refreshed.HasCredentials || !refreshed.UpdatedAt.Equal(clock) {
		t.Fatalf("refreshed link = %#v", refreshed)
	}
	if ciphertext, ok, err := alice.GetCredentialsCiphertext(ctx, created.ID, "telegram"); err != nil ||
		!ok || ciphertext != "cipher-link-1" {
		t.Fatalf("preserved ciphertext = %q/%v, %v", ciphertext, ok, err)
	}
	// Explicit ClearOptional clears application_id.
	cleared, err := alice.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "telegram",
		TenantID:       "",
		PlatformUserID: "tg-alice",
		ApplicationID:  store.ClearOptional[*string](),
	})
	if err != nil || cleared.ApplicationID != nil {
		t.Fatalf("cleared application = %#v, %v", cleared, err)
	}

	// Partial unique index: an application id claimed by Bob collides for Alice.
	bobSlack, err := bob.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "slack",
		TenantID:       "team-1",
		PlatformUserID: "slack-bob",
		ApplicationID:  store.SetOptional(strPtr("shared-bot-app")),
	})
	if err != nil {
		t.Fatalf("bob slack create: %v", err)
	}
	if _, err := alice.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:       "slack",
		TenantID:       "team-1",
		PlatformUserID: "slack-alice",
		ApplicationID:  store.SetOptional(strPtr("shared-bot-app")),
	}); !errors.Is(err, store.ErrLinkIdentityConflict) {
		t.Fatalf("application claim conflict err = %v", err)
	}

	clock = clock.Add(time.Minute)
	switched, err := alice.SetActiveAgent(ctx, "telegram", strPtr(""), nil, nil)
	if err != nil {
		t.Fatalf("SetActiveAgent clear: %v", err)
	}
	if switched.ActiveAgentID != nil || switched.WorkspaceID != nil ||
		!switched.UpdatedAt.Equal(clock) {
		t.Fatalf("switched link = %#v", switched)
	}
	found, err := alice.GetByPlatform(ctx, "telegram", strPtr(""))
	if err != nil || found.ID != created.ID || found.ActiveAgentID != nil {
		t.Fatalf("GetByPlatform = %#v, %v", found, err)
	}
	byID, err := alice.GetByID(ctx, created.ID, strPtr("telegram"))
	if err != nil || byID.ID != created.ID {
		t.Fatalf("GetByID = %#v, %v", byID, err)
	}
	if _, err := alice.GetByID(ctx, created.ID, strPtr("slack")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByID wrong platform err = %v", err)
	}

	deleted, err := alice.DeleteByPlatform(ctx, "telegram", strPtr(""))
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteByPlatform = %d, %v", deleted, err)
	}
	if deleted, err := alice.DeleteByPlatform(ctx, "telegram", strPtr("")); err != nil || deleted != 0 {
		t.Fatalf("second DeleteByPlatform = %d, %v", deleted, err)
	}
	if err := alice.DeleteByID(ctx, bobSlack.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("alice delete bob link err = %v", err)
	}
	if err := bob.DeleteByID(ctx, bobSlack.ID); err != nil {
		t.Fatalf("bob DeleteByID: %v", err)
	}
	if _, err := store.NewMessengerAccountLinkStore(nil, store.MessengerAccountLinkStoreOptions{
		UserID: "alice",
	}).List(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db err = %v", err)
	}
}
