package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestAgentBotProviderHandlerPersonalAndWorkspaceLifecycle(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "member")
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_bob_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_private", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_ws_two", "alice", strPtr(wsTwo), "public")

	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithClock(func() time.Time { return clockNow }),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	aliceWS2 := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	created, err := alice.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId:       "agt_alice_personal",
			Platform:      "discord",
			ApplicationId: "discord-app-1",
			Credentials:   mustStruct(t, map[string]any{"botToken": "discord-bot-token"}),
			Settings:      mustStruct(t, map[string]any{"dmPolicy": "open"}),
		}),
	)
	if err != nil {
		t.Fatalf("CreateBotProvider: %v", err)
	}
	provider := created.Msg.GetProvider()
	if provider.GetUserId() != "alice" || provider.WorkspaceId != nil ||
		provider.GetAgentId() != "agt_alice_personal" || provider.GetPlatform() != "discord" ||
		provider.GetApplicationId() != "discord-app-1" || !provider.GetHasCredentials() ||
		!provider.GetEnabled() || provider.GetSettings().AsMap()["dmPolicy"] != "open" ||
		provider.GetLastActiveAt() == nil || provider.GetCreatedAt() == nil {
		t.Fatalf("created provider = %#v", provider)
	}
	if strings.Contains(marshalProtoString(t, created.Msg), "discord-bot-token") {
		t.Fatal("CreateBotProvider response leaked credentials")
	}
	rawCredentials := queryString(t,
		`SELECT credentials FROM agent_bot_providers WHERE id = $1::uuid`, provider.GetId())
	if strings.Contains(rawCredentials, "discord-bot-token") {
		t.Fatalf("credentials stored in plaintext: %q", rawCredentials)
	}
	decrypted, err := testCipher(t).Decrypt(rawCredentials)
	if err != nil || decrypted != `{"botToken":"discord-bot-token"}` {
		t.Fatalf("decrypted credentials = %q, %v", decrypted, err)
	}

	_, err = bob.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_bob_personal", Platform: "discord", ApplicationId: "discord-app-1",
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = bob.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_alice_personal", Platform: "discord", ApplicationId: "discord-app-other",
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.agentBotProvider.GetBotProvider(
		ctx, connect.NewRequest(&integrationv1.GetBotProviderRequest{Id: provider.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.agentBotProvider.ListBotProviders(
		ctx, connect.NewRequest(&integrationv1.ListBotProvidersRequest{}),
	)
	if err != nil || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListBotProviders = %v, %v", bobList, err)
	}
	aliceList, err := alice.agentBotProvider.ListBotProviders(
		ctx,
		connect.NewRequest(&integrationv1.ListBotProvidersRequest{
			AgentId: strPtr("agt_alice_personal"), Platform: strPtr("discord"),
		}),
	)
	if err != nil || len(aliceList.Msg.GetItems()) != 1 ||
		aliceList.Msg.GetItems()[0].GetId() != provider.GetId() {
		t.Fatalf("alice ListBotProviders = %v, %v", aliceList, err)
	}

	clockNow = clockNow.Add(time.Minute)
	updated, err := alice.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:            provider.GetId(),
			Platform:      &integrationv1.NullableString{Value: strPtr("slack")},
			ApplicationId: &integrationv1.NullableString{Value: strPtr("slack-app-1")},
			Credentials: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
				"signingSecret": "slack-signing-secret",
			})},
			Enabled:  &integrationv1.NullableBool{Value: boolPtr(false)},
			Settings: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"mode": "mention"})},
		}),
	)
	if err != nil {
		t.Fatalf("UpdateBotProvider: %v", err)
	}
	updatedProvider := updated.Msg.GetProvider()
	if updatedProvider.GetPlatform() != "slack" ||
		updatedProvider.GetApplicationId() != "slack-app-1" ||
		updatedProvider.GetEnabled() || !updatedProvider.GetHasCredentials() ||
		updatedProvider.GetSettings().AsMap()["mode"] != "mention" ||
		!updatedProvider.GetUpdatedAt().AsTime().Equal(clockNow) {
		t.Fatalf("updated provider = %#v", updatedProvider)
	}
	if strings.Contains(marshalProtoString(t, updated.Msg), "slack-signing-secret") {
		t.Fatal("UpdateBotProvider response leaked credentials")
	}
	updatedRaw := queryString(t,
		`SELECT credentials FROM agent_bot_providers WHERE id = $1::uuid`, provider.GetId())
	if decrypted, err := testCipher(t).Decrypt(updatedRaw); err != nil ||
		decrypted != `{"signingSecret":"slack-signing-secret"}` {
		t.Fatalf("updated decrypted credentials = %q, %v", decrypted, err)
	}

	cleared, err := alice.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:          provider.GetId(),
			Credentials: &integrationv1.NullableStruct{},
			Settings:    &integrationv1.NullableStruct{},
		}),
	)
	if err != nil || cleared.Msg.GetProvider().GetHasCredentials() ||
		cleared.Msg.GetProvider().GetSettings() != nil {
		t.Fatalf("clear credentials/settings = %v, %v", cleared, err)
	}
	_, err = alice.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:       provider.GetId(),
			Platform: &integrationv1.NullableString{},
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	previousUpdated := cleared.Msg.GetProvider().GetUpdatedAt().AsTime()
	clockNow = clockNow.Add(time.Minute)
	active, err := alice.agentBotProvider.MarkBotProviderActive(
		ctx,
		connect.NewRequest(&integrationv1.MarkBotProviderActiveRequest{Id: provider.GetId()}),
	)
	if err != nil {
		t.Fatalf("MarkBotProviderActive: %v", err)
	}
	if !active.Msg.GetProvider().GetLastActiveAt().AsTime().Equal(clockNow) ||
		!active.Msg.GetProvider().GetUpdatedAt().AsTime().Equal(previousUpdated) {
		t.Fatalf("active provider = %#v", active.Msg.GetProvider())
	}

	// Workspace scope: public-agent providers are shared reads, private-agent
	// providers stay hidden, and mutations require creator or workspace owner.
	publicProvider, err := aliceWS.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_ws_public", Platform: "discord", ApplicationId: "ws-public-app",
			Credentials: mustStruct(t, map[string]any{"botToken": "ws-public-token"}),
		}),
	)
	if err != nil {
		t.Fatalf("aliceWS Create public: %v", err)
	}
	privateProvider, err := aliceWS.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_ws_private", Platform: "discord", ApplicationId: "ws-private-app",
			Credentials: mustStruct(t, map[string]any{"botToken": "ws-private-token"}),
		}),
	)
	if err != nil {
		t.Fatalf("aliceWS Create private: %v", err)
	}
	_, err = bobWS.agentBotProvider.GetBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.GetBotProviderRequest{Id: privateProvider.Msg.GetProvider().GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobWSList, err := bobWS.agentBotProvider.ListBotProviders(
		ctx, connect.NewRequest(&integrationv1.ListBotProvidersRequest{}),
	)
	if err != nil || len(bobWSList.Msg.GetItems()) != 1 ||
		bobWSList.Msg.GetItems()[0].GetId() != publicProvider.Msg.GetProvider().GetId() {
		t.Fatalf("bobWS List = %v, %v", bobWSList, err)
	}
	_, err = bobWS.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:       publicProvider.Msg.GetProvider().GetId(),
			Settings: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:       publicProvider.Msg.GetProvider().GetId(),
			Settings: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.agentBotProvider.UpdateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateBotProviderRequest{
			Id:       publicProvider.Msg.GetProvider().GetId(),
			Settings: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"owner": true})},
		}),
	)
	if err != nil {
		t.Fatalf("aliceWS update own provider: %v", err)
	}
	_, err = bobWS.agentBotProvider.DeleteBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.DeleteBotProviderRequest{
			Id: publicProvider.Msg.GetProvider().GetId(),
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	if items, err := aliceWS2.agentBotProvider.ListBotProviders(
		ctx, connect.NewRequest(&integrationv1.ListBotProvidersRequest{}),
	); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("aliceWS2 List = %v, %v", items, err)
	}
	_, err = aliceWS2.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_ws_public", Platform: "discord", ApplicationId: "cross-ws-app",
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	deleted, err := alice.agentBotProvider.DeleteBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.DeleteBotProviderRequest{Id: provider.GetId()}),
	)
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteBotProvider = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.agentBotProvider.DeleteBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.DeleteBotProviderRequest{Id: provider.GetId()}),
	)
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteBotProvider = %v, %v", deletedAgain, err)
	}

	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.agentBotProvider.CreateBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.CreateBotProviderRequest{
			AgentId: "agt_alice_personal", Platform: "discord", ApplicationId: "no-cipher-app",
			Credentials: mustStruct(t, map[string]any{"botToken": "must-not-store"}),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
}

func TestSystemBotProviderHandlerLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	cipher := testCipher(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithClock(func() time.Time { return clockNow }),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.systemBotProvider.UpsertSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpsertSystemBotProviderRequest{
			Platform:       "discord",
			Credentials:    mustStruct(t, map[string]any{"botToken": "system-discord-token"}),
			ApplicationId:  strPtr("system-app-1"),
			ConnectionMode: strPtr("websocket"),
			Settings:       mustStruct(t, map[string]any{"mode": "gateway"}),
		}),
	)
	if err != nil {
		t.Fatalf("UpsertSystemBotProvider: %v", err)
	}
	provider := created.Msg.GetProvider()
	if !created.Msg.GetCreated() || provider.GetPlatform() != "discord" ||
		!provider.GetEnabled() || !provider.GetHasCredentials() ||
		provider.GetApplicationId() != "system-app-1" ||
		provider.GetConnectionMode() != "websocket" ||
		provider.GetSettings().AsMap()["mode"] != "gateway" {
		t.Fatalf("created system provider = %#v created=%v", provider, created.Msg.GetCreated())
	}
	if strings.Contains(marshalProtoString(t, created.Msg), "system-discord-token") {
		t.Fatal("UpsertSystemBotProvider response leaked credentials")
	}
	raw := queryString(t,
		`SELECT credentials FROM system_bot_providers WHERE id = $1::uuid`, provider.GetId())
	if strings.Contains(raw, "system-discord-token") {
		t.Fatalf("system credentials stored in plaintext: %q", raw)
	}
	if decrypted, err := cipher.Decrypt(raw); err != nil ||
		decrypted != `{"botToken":"system-discord-token"}` {
		t.Fatalf("system decrypted credentials = %q, %v", decrypted, err)
	}

	clockNow = clockNow.Add(time.Minute)
	replaced, err := alice.systemBotProvider.UpsertSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpsertSystemBotProviderRequest{
			Platform:    "discord",
			Credentials: mustStruct(t, map[string]any{"botToken": "system-discord-token-2"}),
			Enabled:     boolPtr(false),
			Settings:    mustStruct(t, map[string]any{"mode": "webhook"}),
		}),
	)
	if err != nil {
		t.Fatalf("second UpsertSystemBotProvider: %v", err)
	}
	if replaced.Msg.GetCreated() || replaced.Msg.GetProvider().GetId() != provider.GetId() ||
		replaced.Msg.GetProvider().GetEnabled() ||
		replaced.Msg.GetProvider().GetSettings().AsMap()["mode"] != "webhook" {
		t.Fatalf("replaced system provider = %#v", replaced.Msg)
	}
	_, err = alice.systemBotProvider.UpsertSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpsertSystemBotProviderRequest{
			Platform: "telegram", Credentials: mustStruct(t, map[string]any{"botToken": "tg-secret"}),
		}),
	)
	if err != nil {
		t.Fatalf("upsert telegram: %v", err)
	}
	listed, err := bob.systemBotProvider.ListSystemBotProviders(
		ctx, connect.NewRequest(&integrationv1.ListSystemBotProvidersRequest{}),
	)
	if err != nil || len(listed.Msg.GetItems()) != 2 ||
		listed.Msg.GetItems()[0].GetPlatform() != "discord" ||
		listed.Msg.GetItems()[1].GetPlatform() != "telegram" {
		t.Fatalf("ListSystemBotProviders = %v, %v", listed, err)
	}
	if strings.Contains(marshalProtoString(t, listed.Msg), "tg-secret") ||
		strings.Contains(marshalProtoString(t, listed.Msg), "system-discord-token") {
		t.Fatal("ListSystemBotProviders leaked credentials")
	}

	clockNow = clockNow.Add(time.Minute)
	updated, err := alice.systemBotProvider.UpdateSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateSystemBotProviderRequest{
			Id:             provider.GetId(),
			ApplicationId:  &integrationv1.NullableString{Value: strPtr("system-app-2")},
			ConnectionMode: &integrationv1.NullableString{Value: strPtr("webhook")},
			Settings:       &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"mode": "v2"})},
			Credentials: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
				"botToken": "system-discord-token-3",
			})},
			Enabled: &integrationv1.NullableBool{Value: boolPtr(true)},
		}),
	)
	if err != nil {
		t.Fatalf("UpdateSystemBotProvider: %v", err)
	}
	if updated.Msg.GetProvider().GetApplicationId() != "system-app-2" ||
		updated.Msg.GetProvider().GetConnectionMode() != "webhook" ||
		!updated.Msg.GetProvider().GetEnabled() ||
		updated.Msg.GetProvider().GetSettings().AsMap()["mode"] != "v2" ||
		!updated.Msg.GetProvider().GetUpdatedAt().AsTime().Equal(clockNow) {
		t.Fatalf("updated system provider = %#v", updated.Msg.GetProvider())
	}
	if strings.Contains(marshalProtoString(t, updated.Msg), "system-discord-token-3") {
		t.Fatal("UpdateSystemBotProvider leaked credentials")
	}
	_, err = alice.systemBotProvider.UpdateSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateSystemBotProviderRequest{
			Id:          provider.GetId(),
			Credentials: &integrationv1.NullableStruct{},
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.systemBotProvider.UpdateSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpdateSystemBotProviderRequest{
			Id:       provider.GetId(),
			Settings: &integrationv1.NullableStruct{},
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	disabled, err := alice.systemBotProvider.SetSystemBotProviderEnabled(
		ctx,
		connect.NewRequest(&integrationv1.SetSystemBotProviderEnabledRequest{
			Id: provider.GetId(), Enabled: false,
		}),
	)
	if err != nil || disabled.Msg.GetProvider().GetEnabled() {
		t.Fatalf("SetSystemBotProviderEnabled = %v, %v", disabled, err)
	}
	deleted, err := alice.systemBotProvider.DeleteSystemBotProvider(
		ctx, connect.NewRequest(&integrationv1.DeleteSystemBotProviderRequest{Id: provider.GetId()}),
	)
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteSystemBotProvider = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.systemBotProvider.DeleteSystemBotProvider(
		ctx, connect.NewRequest(&integrationv1.DeleteSystemBotProviderRequest{Id: provider.GetId()}),
	)
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteSystemBotProvider = %v, %v", deletedAgain, err)
	}
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.systemBotProvider.UpsertSystemBotProvider(
		ctx,
		connect.NewRequest(&integrationv1.UpsertSystemBotProviderRequest{
			Platform:    "slack",
			Credentials: mustStruct(t, map[string]any{"clientSecret": "must-not-store"}),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
}
