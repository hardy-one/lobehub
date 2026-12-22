package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func TestAgentMailResidualQueries(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_mail_q", "alice", nil, "private")
	insertAgentAccount(t, mailAccountAlice, "agt_mail_q", "alice", nil)

	ctx := context.Background()
	clock := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	alice := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "alice", Clock: now,
	})
	bob := store.NewAgentMailStore(pgtest.DB, store.AgentMailStoreOptions{
		UserID: "bob", Clock: now,
	})
	base := clock
	record := func(storeRef *store.AgentMailStore, input store.RecordAgentMailInput) *store.AgentMailRecord {
		t.Helper()
		rec, _, err := storeRef.Record(ctx, input)
		if err != nil {
			t.Fatalf("Record(%s): %v", input.ProviderMessageID, err)
		}
		return rec
	}
	record(alice, store.RecordAgentMailInput{
		AgentID:           "agt_mail_q",
		AccountID:         mailAccountAlice,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-q1",
		ThreadKey:         strPtr("thread-1"),
		FromAddress:       "Billing@Example.com",
		Subject:           strPtr("Invoice 123456"),
		Text:              "Pay at https://pay.example.com/secret?token=AB12CD34EF56",
		To:                []store.AgentMailAddress{{Address: "agent-q@example.com"}},
		Codes:             []string{"123456"},
		DeliveredAt:       base.Add(time.Minute),
	})
	record(alice, store.RecordAgentMailInput{
		AgentID:           "agt_mail_q",
		AccountID:         mailAccountAlice,
		Direction:         "inbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-q2",
		ThreadKey:         strPtr("thread-2"),
		FromAddress:       "other@example.com",
		Subject:           strPtr("Welcome"),
		Text:              "Use token AB12CD34EF56 here",
		To:                []store.AgentMailAddress{{Address: "agent-q@example.com"}},
		Codes:             []string{"998877"},
		DeliveredAt:       base.Add(2 * time.Minute),
	})
	record(alice, store.RecordAgentMailInput{
		AgentID:           "agt_mail_q",
		AccountID:         mailAccountAlice,
		Direction:         "outbound",
		Provider:          "agent-mail",
		ProviderMessageID: "pm-q3",
		ThreadKey:         strPtr("thread-1"),
		FromAddress:       "agent-q@example.com",
		Subject:           strPtr("Re: Invoice"),
		Text:              "Sent back code 123456",
		To:                []store.AgentMailAddress{{Address: "billing@example.com"}},
		Cc:                []store.AgentMailAddress{{Address: "copy@example.com"}},
		DeliveredAt:       base.Add(3 * time.Minute),
	})

	since := base
	has, err := alice.HasSentInThreadTo(ctx, mailAccountAlice, " BILLING@example.com ", "thread-1")
	if err != nil || !has {
		t.Fatalf("HasSentInThreadTo = %v, %v", has, err)
	}
	if has, err := alice.HasSentInThreadTo(ctx, mailAccountAlice, "copy@example.com", "thread-1"); err != nil || !has {
		t.Fatalf("HasSentInThreadTo cc = %v, %v", has, err)
	}
	if has, err := alice.HasSentInThreadTo(ctx, mailAccountAlice, "billing@example.com", "thread-2"); err != nil || has {
		t.Fatalf("HasSentInThreadTo wrong thread = %v, %v", has, err)
	}

	from, found, err := alice.FindTextFromOtherSender(ctx, "agt_mail_q",
		[]string{"invoice", "123456"}, "agent-q@example.com", since)
	if err != nil || !found || from != "billing@example.com" {
		t.Fatalf("FindTextFromOtherSender = %q, %v, %v", from, found, err)
	}
	if from, found, err := alice.FindTextFromOtherSender(ctx, "agt_mail_q",
		[]string{"nope"}, "agent-q@example.com", since); err != nil || found || from != "" {
		t.Fatalf("FindTextFromOtherSender miss = %q, %v, %v", from, found, err)
	}
	if _, found, err := alice.FindTextFromOtherSender(ctx, "agt_mail_q",
		[]string{"invoice"}, "billing@example.com", since); err != nil || found {
		t.Fatalf("FindTextFromOtherSender excluded recipient = %v, %v", found, err)
	}
	if _, found, err := bob.FindTextFromOtherSender(ctx, "agt_mail_q",
		[]string{"invoice"}, "agent-q@example.com", since); err != nil || found {
		t.Fatalf("FindTextFromOtherSender cross user = %v, %v", found, err)
	}

	codes, err := alice.ListCodesFromOtherSenders(ctx, "agt_mail_q", "agent-q@example.com", since)
	if err != nil || len(codes) != 2 {
		t.Fatalf("ListCodesFromOtherSenders = %#v, %v", codes, err)
	}
	if codes[0].Code != "123456" || codes[0].From != "billing@example.com" ||
		codes[1].Code != "998877" || codes[1].From != "other@example.com" {
		t.Fatalf("codes = %#v", codes)
	}
	if codes, err := bob.ListCodesFromOtherSenders(ctx, "agt_mail_q", "agent-q@example.com", since); err != nil || len(codes) != 0 {
		t.Fatalf("bob codes = %#v, %v", codes, err)
	}

	from, found, err = alice.FindSecretRepeatedFromOtherSender(ctx, "agt_mail_q",
		"please check ab12cd34ef56 now", "agent-q@example.com", since)
	if err != nil || !found || (from != "other@example.com" && from != "billing@example.com") {
		t.Fatalf("FindSecretRepeatedFromOtherSender = %q, %v, %v", from, found, err)
	}
	if _, found, err := alice.FindSecretRepeatedFromOtherSender(ctx, "agt_mail_q",
		"no secrets here", "agent-q@example.com", since); err != nil || found {
		t.Fatalf("FindSecretRepeatedFromOtherSender miss = %v, %v", found, err)
	}
	if _, found, err := bob.FindSecretRepeatedFromOtherSender(ctx, "agt_mail_q",
		"please check ab12cd34ef56 now", "agent-q@example.com", since); err != nil || found {
		t.Fatalf("FindSecretRepeatedFromOtherSender cross user = %v, %v", found, err)
	}
	// Outbound mail never counts as another sender's secret.
	if _, found, err := alice.FindSecretRepeatedFromOtherSender(ctx, "agt_mail_q",
		"123456", "agent-q@example.com", since); err != nil || found {
		t.Fatalf("outbound secret matched = %v, %v", found, err)
	}
}

func TestMessengerAndBotProviderRuntimeQueries(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_personal", "alice", nil, "private")
	ctx := context.Background()
	clock := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }

	agentStore := store.NewAgentBotProviderStore(pgtest.DB, store.AgentBotProviderStoreOptions{
		UserID: "alice", Clock: now,
	})
	provider, err := agentStore.Create(ctx, store.CreateAgentBotProviderInput{
		AgentID:               "agt_personal",
		Platform:              "telegram",
		ApplicationID:         "tg-app-1",
		CredentialsCiphertext: strPtr("agent-creds-cipher"),
		Enabled:               true,
		Settings:              map[string]any{"dmPolicy": "open"},
	})
	if err != nil {
		t.Fatalf("Create agent provider: %v", err)
	}
	byApp, err := agentStore.FindEnabledByPlatformAndApplication(ctx, "telegram", "tg-app-1")
	if err != nil || byApp.ID != provider.ID || byApp.AgentID != "agt_personal" {
		t.Fatalf("FindEnabledByPlatformAndApplication = %+v, %v", byApp, err)
	}
	runtimeProvider, err := agentStore.FindEnabledRuntimeByPlatformAndApplication(ctx, "telegram", "tg-app-1")
	if err != nil || runtimeProvider.CredentialsCiphertext != "agent-creds-cipher" {
		t.Fatalf("FindEnabledRuntime = %+v, %v", runtimeProvider, err)
	}
	if _, err := agentStore.FindEnabledByPlatformAndApplication(ctx, "telegram", "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing app err = %v", err)
	}
	if _, err := agentStore.Update(ctx, provider.ID, store.AgentBotProviderUpdate{
		Enabled: store.SetOptional(false),
	}); err != nil {
		t.Fatalf("disable provider: %v", err)
	}
	if _, err := agentStore.FindEnabledByPlatformAndApplication(ctx, "telegram", "tg-app-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("disabled provider err = %v", err)
	}
	if items, err := agentStore.ListEnabledByPlatform(ctx, "telegram"); err != nil || len(items) != 0 {
		t.Fatalf("ListEnabledByPlatform = %+v, %v", items, err)
	}

	systemStore := store.NewSystemBotProviderStore(pgtest.DB, now)
	appID := "discord-app-1"
	created, _, err := systemStore.Upsert(ctx, store.SystemBotProviderUpsertInput{
		Platform:              "discord",
		ApplicationID:         &appID,
		CredentialsCiphertext: "system-creds-cipher",
		Enabled:               true,
		Settings:              map[string]any{},
	})
	if err != nil {
		t.Fatalf("Upsert system provider: %v", err)
	}
	systemEnabled, err := systemStore.FindEnabledByPlatform(ctx, "discord")
	if err != nil || systemEnabled.ID != created.ID {
		t.Fatalf("FindEnabledByPlatform = %+v, %v", systemEnabled, err)
	}
	systemRuntime, err := systemStore.FindEnabledRuntimeByPlatform(ctx, "discord")
	if err != nil || systemRuntime.CredentialsCiphertext != "system-creds-cipher" {
		t.Fatalf("FindEnabledRuntimeByPlatform = %+v, %v", systemRuntime, err)
	}
	if _, err := systemStore.SetEnabled(ctx, created.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := systemStore.FindEnabledByPlatform(ctx, "discord"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("disabled system provider err = %v", err)
	}

	installationStore := store.NewMessengerInstallationStore(pgtest.DB, store.MessengerInstallationStoreOptions{
		InstallerUserID: "alice", Clock: now,
	})
	expiresSoon := clock.Add(10 * time.Minute)
	install, err := installationStore.Upsert(ctx, store.UpsertMessengerInstallationInput{
		Platform:              "slack",
		TenantID:              "team-1",
		ApplicationID:         "slack-app-1",
		CredentialsCiphertext: "install-creds-cipher",
		TokenExpiresAt:        &expiresSoon,
		Metadata:              map[string]any{"tenantName": "Acme"},
	})
	if err != nil {
		t.Fatalf("Upsert installation: %v", err)
	}
	loaded, err := installationStore.FindByTenant(ctx, "slack", "team-1", "slack-app-1")
	if err != nil || loaded.ID != install.ID {
		t.Fatalf("FindByTenant = %+v, %v", loaded, err)
	}
	loadRuntime, err := installationStore.FindRuntimeByTenant(ctx, "slack", "team-1", "slack-app-1")
	if err != nil || loadRuntime.CredentialsCiphertext != "install-creds-cipher" {
		t.Fatalf("FindRuntimeByTenant = %+v, %v", loadRuntime, err)
	}
	expiring, err := installationStore.ListExpiringSoon(ctx, 30*time.Minute)
	if err != nil || len(expiring) != 1 || expiring[0].ID != install.ID {
		t.Fatalf("ListExpiringSoon 30m = %+v, %v", expiring, err)
	}
	expiring, err = installationStore.ListExpiringSoon(ctx, 5*time.Minute)
	if err != nil || len(expiring) != 0 {
		t.Fatalf("ListExpiringSoon 5m = %+v, %v", expiring, err)
	}
	if _, err := installationStore.Revoke(ctx, install.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := installationStore.FindByTenant(ctx, "slack", "team-1", "slack-app-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked FindByTenant err = %v", err)
	}
	if expiring, err := installationStore.ListExpiringSoon(ctx, 30*time.Minute); err != nil || len(expiring) != 0 {
		t.Fatalf("revoked ListExpiringSoon = %+v, %v", expiring, err)
	}

	linkStore := store.NewMessengerAccountLinkStore(pgtest.DB, store.MessengerAccountLinkStoreOptions{
		UserID: "alice", Clock: now,
	})
	credentials := "link-creds-cipher"
	link, err := linkStore.UpsertForPlatform(ctx, store.UpsertMessengerAccountLinkInput{
		Platform:              "telegram",
		TenantID:              "",
		PlatformUserID:        "tg-alice-q",
		PlatformUsername:      strPtr("alice_tg"),
		CredentialsCiphertext: &credentials,
		ActiveAgentID:         store.SetOptional(strPtr("agt_personal")),
	})
	if err != nil {
		t.Fatalf("Upsert link: %v", err)
	}
	safe, err := linkStore.FindByPlatformUser(ctx, "telegram", "tg-alice-q", "")
	if err != nil || safe.ID != link.ID || safe.UserID != "alice" {
		t.Fatalf("FindByPlatformUser = %+v, %v", safe, err)
	}
	runtimeLink, err := linkStore.FindByPlatformUserWithCredentials(ctx, "telegram", "tg-alice-q", "", "")
	if err != nil || runtimeLink.CredentialsCiphertext != "link-creds-cipher" {
		t.Fatalf("FindByPlatformUserWithCredentials = %+v, %v", runtimeLink, err)
	}
	allLinks, err := linkStore.FindAllByPlatformWithCredentials(ctx, "telegram")
	if err != nil || len(allLinks) != 1 || allLinks[0].ID != link.ID ||
		allLinks[0].CredentialsCiphertext != "link-creds-cipher" {
		t.Fatalf("FindAllByPlatformWithCredentials = %+v, %v", allLinks, err)
	}
	byUsers, err := linkStore.FindByUserIDs(ctx, []string{"alice", "bob"}, nil)
	if err != nil || len(byUsers) != 1 || byUsers[0].ID != link.ID {
		t.Fatalf("FindByUserIDs = %+v, %v", byUsers, err)
	}
	if _, err := linkStore.FindByPlatformUser(ctx, "telegram", "missing", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing link err = %v", err)
	}
}
