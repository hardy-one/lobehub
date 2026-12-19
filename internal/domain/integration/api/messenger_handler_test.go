package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func TestMessengerInstallationHandlerLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 15, 30, 0, 0, time.UTC)
	cipher := testCipher(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithClock(func() time.Time { return clockNow }),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	expires := clockNow.Add(24 * time.Hour)
	created, err := alice.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:                  "slack",
			TenantId:                  "team-1",
			ApplicationId:             "app-1",
			AccountId:                 strPtr("bot-user-1"),
			Credentials:               mustStruct(t, map[string]any{"botToken": "xoxb-installation-token"}),
			Metadata:                  mustStruct(t, map[string]any{"tenantName": "Acme"}),
			TokenExpiresAt:            timestamppb.New(expires),
			InstalledByPlatformUserId: strPtr("U123"),
		}),
	)
	if err != nil {
		t.Fatalf("UpsertInstallation: %v", err)
	}
	installation := created.Msg.GetInstallation()
	if installation.GetPlatform() != "slack" || installation.GetTenantId() != "team-1" ||
		installation.GetApplicationId() != "app-1" || installation.GetAccountId() != "bot-user-1" ||
		!installation.GetHasCredentials() || installation.GetInstalledByUserId() != "alice" ||
		installation.GetInstalledByPlatformUserId() != "U123" || installation.RevokedAt != nil ||
		installation.GetMetadata().AsMap()["tenantName"] != "Acme" ||
		!installation.GetTokenExpiresAt().AsTime().Equal(expires) {
		t.Fatalf("created installation = %#v", installation)
	}
	if strings.Contains(marshalProtoString(t, created.Msg), "xoxb-installation-token") {
		t.Fatal("UpsertInstallation response leaked credentials")
	}
	raw := queryString(t,
		`SELECT credentials FROM messenger_installations WHERE id = $1::uuid`,
		installation.GetId())
	if strings.Contains(raw, "xoxb-installation-token") {
		t.Fatalf("installation credentials stored in plaintext: %q", raw)
	}
	if decrypted, err := cipher.Decrypt(raw); err != nil ||
		decrypted != `{"botToken":"xoxb-installation-token"}` {
		t.Fatalf("installation decrypted credentials = %q, %v", decrypted, err)
	}

	// Another user cannot see, overwrite, revoke or rotate the installation.
	_, err = bob.installation.GetInstallation(
		ctx, connect.NewRequest(&integrationv1.GetInstallationRequest{Id: installation.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.installation.ListInstallations(
		ctx, connect.NewRequest(&integrationv1.ListInstallationsRequest{}),
	)
	if err != nil || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListInstallations = %v, %v", bobList, err)
	}
	_, err = bob.installation.RevokeInstallation(
		ctx, connect.NewRequest(&integrationv1.RevokeInstallationRequest{Id: installation.GetId()}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.installation.RotateInstallationCredentials(
		ctx,
		connect.NewRequest(&integrationv1.RotateInstallationCredentialsRequest{
			Id:          installation.GetId(),
			Credentials: mustStruct(t, map[string]any{"botToken": "bob-token"}),
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:      "slack",
			TenantId:      "team-1",
			ApplicationId: "app-1",
			Credentials:   mustStruct(t, map[string]any{"botToken": "bob-token"}),
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)

	// Re-installing the same key keeps id/created_at and updates the metadata.
	clockNow = clockNow.Add(time.Minute)
	reinstalled, err := alice.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:      "slack",
			TenantId:      "team-1",
			ApplicationId: "app-1",
			Credentials:   mustStruct(t, map[string]any{"botToken": "xoxb-reinstalled-token"}),
			Metadata:      mustStruct(t, map[string]any{"tenantName": "Acme 2"}),
		}),
	)
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if reinstalled.Msg.GetInstallation().GetId() != installation.GetId() ||
		!reinstalled.Msg.GetInstallation().GetCreatedAt().AsTime().Equal(installation.GetCreatedAt().AsTime()) ||
		!reinstalled.Msg.GetInstallation().GetUpdatedAt().AsTime().Equal(clockNow) ||
		reinstalled.Msg.GetInstallation().GetMetadata().AsMap()["tenantName"] != "Acme 2" {
		t.Fatalf("reinstalled = %#v", reinstalled.Msg.GetInstallation())
	}
	if _, err := alice.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:      "discord",
			TenantId:      "guild-1",
			ApplicationId: "discord-app",
			Credentials:   mustStruct(t, map[string]any{"botToken": "discord-install-token"}),
		}),
	); err != nil {
		t.Fatalf("second platform installation: %v", err)
	}
	all, err := alice.installation.ListInstallations(
		ctx, connect.NewRequest(&integrationv1.ListInstallationsRequest{}),
	)
	if err != nil || len(all.Msg.GetItems()) != 2 {
		t.Fatalf("ListInstallations = %v, %v", all, err)
	}
	slackOnly, err := alice.installation.ListInstallations(
		ctx,
		connect.NewRequest(&integrationv1.ListInstallationsRequest{Platform: strPtr("slack")}),
	)
	if err != nil || len(slackOnly.Msg.GetItems()) != 1 ||
		slackOnly.Msg.GetItems()[0].GetId() != installation.GetId() {
		t.Fatalf("filtered ListInstallations = %v, %v", slackOnly, err)
	}

	clockNow = clockNow.Add(time.Minute)
	rotatedExpiry := clockNow.Add(48 * time.Hour)
	rotated, err := alice.installation.RotateInstallationCredentials(
		ctx,
		connect.NewRequest(&integrationv1.RotateInstallationCredentialsRequest{
			Id:             installation.GetId(),
			Credentials:    mustStruct(t, map[string]any{"botToken": "xoxb-rotated-token"}),
			TokenExpiresAt: timestamppb.New(rotatedExpiry),
		}),
	)
	if err != nil {
		t.Fatalf("RotateInstallationCredentials: %v", err)
	}
	if !rotated.Msg.GetInstallation().GetTokenExpiresAt().AsTime().Equal(rotatedExpiry) ||
		!rotated.Msg.GetInstallation().GetUpdatedAt().AsTime().Equal(clockNow) ||
		strings.Contains(marshalProtoString(t, rotated.Msg), "xoxb-rotated-token") {
		t.Fatalf("rotated installation = %#v", rotated.Msg.GetInstallation())
	}
	raw = queryString(t,
		`SELECT credentials FROM messenger_installations WHERE id = $1::uuid`, installation.GetId())
	if decrypted, err := cipher.Decrypt(raw); err != nil ||
		decrypted != `{"botToken":"xoxb-rotated-token"}` {
		t.Fatalf("rotated decrypted credentials = %q, %v", decrypted, err)
	}

	clockNow = clockNow.Add(time.Minute)
	revoked, err := alice.installation.RevokeInstallation(
		ctx,
		connect.NewRequest(&integrationv1.RevokeInstallationRequest{Id: installation.GetId()}),
	)
	if err != nil || revoked.Msg.GetInstallation().GetRevokedAt() == nil ||
		!revoked.Msg.GetInstallation().GetRevokedAt().AsTime().Equal(clockNow) {
		t.Fatalf("RevokeInstallation = %v, %v", revoked, err)
	}
	revokedAgain, err := alice.installation.RevokeInstallation(
		ctx,
		connect.NewRequest(&integrationv1.RevokeInstallationRequest{Id: installation.GetId()}),
	)
	if err != nil || !revokedAgain.Msg.GetInstallation().GetRevokedAt().AsTime().Equal(clockNow) {
		t.Fatalf("second RevokeInstallation = %v, %v", revokedAgain, err)
	}
	activeAfterRevoke, err := alice.installation.ListInstallations(
		ctx, connect.NewRequest(&integrationv1.ListInstallationsRequest{}),
	)
	if err != nil || len(activeAfterRevoke.Msg.GetItems()) != 1 ||
		activeAfterRevoke.Msg.GetItems()[0].GetPlatform() != "discord" {
		t.Fatalf("ListInstallations after revoke = %v, %v", activeAfterRevoke, err)
	}
	_, err = alice.installation.RotateInstallationCredentials(
		ctx,
		connect.NewRequest(&integrationv1.RotateInstallationCredentialsRequest{
			Id:          installation.GetId(),
			Credentials: mustStruct(t, map[string]any{"botToken": "late-token"}),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
	reactivated, err := alice.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:      "slack",
			TenantId:      "team-1",
			ApplicationId: "app-1",
			Credentials:   mustStruct(t, map[string]any{"botToken": "xoxb-reactivated-token"}),
		}),
	)
	if err != nil || reactivated.Msg.GetInstallation().GetId() != installation.GetId() ||
		reactivated.Msg.GetInstallation().RevokedAt != nil {
		t.Fatalf("reactivated installation = %v, %v", reactivated, err)
	}

	_, err = alice.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform: "slack", TenantId: "team-2", ApplicationId: "app-2",
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.installation.GetInstallation(
		ctx, connect.NewRequest(&integrationv1.GetInstallationRequest{Id: "bad-id"}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.installation.UpsertInstallation(
		ctx,
		connect.NewRequest(&integrationv1.UpsertInstallationRequest{
			Platform:      "slack",
			TenantId:      "team-3",
			ApplicationId: "app-3",
			Credentials:   mustStruct(t, map[string]any{"botToken": "must-not-store"}),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
}

func TestMessengerAccountLinkHandlerLifecycleAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_alice_personal", "alice", nil, "private")
	insertAgent(t, "agt_bob_personal", "bob", nil, "private")
	insertAgent(t, "agt_ws_public", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_ws_private", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_ws_two", "alice", strPtr(wsTwo), "public")

	ctx := testContext(t)
	clockNow := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	cipher := testCipher(t)
	opts := []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithClock(func() time.Time { return clockNow }),
	}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", ""), opts...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)

	created, err := alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform:         "telegram",
			PlatformUserId:   "tg-alice",
			PlatformUsername: strPtr("alice_tg"),
			Credentials:      mustStruct(t, map[string]any{"botToken": "tg-user-token"}),
			ActiveAgentId:    &integrationv1.NullableString{Value: strPtr("agt_alice_personal")},
		}),
	)
	if err != nil {
		t.Fatalf("UpsertMessengerLink: %v", err)
	}
	link := created.Msg.GetLink()
	if link.GetUserId() != "alice" || link.WorkspaceId != nil ||
		link.GetPlatform() != "telegram" || link.GetTenantId() != "" ||
		link.GetPlatformUserId() != "tg-alice" || link.GetPlatformUsername() != "alice_tg" ||
		!link.GetHasCredentials() || link.GetActiveAgentId() != "agt_alice_personal" {
		t.Fatalf("created link = %#v", link)
	}
	if strings.Contains(marshalProtoString(t, created.Msg), "tg-user-token") {
		t.Fatal("UpsertMessengerLink response leaked credentials")
	}
	raw := queryString(t,
		`SELECT credentials FROM messenger_account_links WHERE id = $1::uuid`, link.GetId())
	if decrypted, err := cipher.Decrypt(raw); err != nil ||
		decrypted != `{"botToken":"tg-user-token"}` {
		t.Fatalf("link decrypted credentials = %q, %v", decrypted, err)
	}

	// Cross-user isolation.
	_, err = bob.messengerLink.GetMessengerLink(
		ctx, connect.NewRequest(&integrationv1.GetMessengerLinkRequest{Platform: "telegram"}),
	)
	requireCode(t, err, connect.CodeNotFound)
	bobList, err := bob.messengerLink.ListMessengerLinks(
		ctx, connect.NewRequest(&integrationv1.ListMessengerLinksRequest{}),
	)
	if err != nil || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListMessengerLinks = %v, %v", bobList, err)
	}
	unlinked, err := bob.messengerLink.UnlinkMessenger(
		ctx, connect.NewRequest(&integrationv1.UnlinkMessengerRequest{Platform: "telegram"}),
	)
	if err != nil || unlinked.Msg.GetDeletedCount() != 0 {
		t.Fatalf("bob UnlinkMessenger = %v, %v", unlinked, err)
	}
	_, err = bob.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform: "telegram", PlatformUserId: "tg-alice",
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform: "telegram", PlatformUserId: "tg-alice-other",
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)

	// Refreshing with a workspace agent derives workspace_id; omitted
	// credentials preserve stored ciphertext.
	clockNow = clockNow.Add(time.Minute)
	refreshed, err := alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform:       "telegram",
			PlatformUserId: "tg-alice",
			ActiveAgentId:  &integrationv1.NullableString{Value: strPtr("agt_ws_public")},
		}),
	)
	if err != nil {
		t.Fatalf("refresh link: %v", err)
	}
	if refreshed.Msg.GetLink().GetWorkspaceId() != wsOne ||
		refreshed.Msg.GetLink().GetActiveAgentId() != "agt_ws_public" ||
		!refreshed.Msg.GetLink().GetHasCredentials() ||
		refreshed.Msg.GetLink().GetPlatformUsername() != "" ||
		!refreshed.Msg.GetLink().GetUpdatedAt().AsTime().Equal(clockNow) {
		t.Fatalf("refreshed link = %#v", refreshed.Msg.GetLink())
	}
	raw = queryString(t,
		`SELECT credentials FROM messenger_account_links WHERE id = $1::uuid`, link.GetId())
	if decrypted, err := cipher.Decrypt(raw); err != nil ||
		decrypted != `{"botToken":"tg-user-token"}` {
		t.Fatalf("preserved credentials = %q, %v", decrypted, err)
	}

	// Agent routing authorization: private own agent works, another user's
	// personal agent is hidden, a non-member workspace agent is forbidden.
	_, err = alice.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform:      "telegram",
			ActiveAgentId: &integrationv1.NullableString{Value: strPtr("agt_ws_private")},
		}),
	)
	if err != nil {
		t.Fatalf("set own private workspace agent: %v", err)
	}
	_, err = alice.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform:      "telegram",
			ActiveAgentId: &integrationv1.NullableString{Value: strPtr("agt_bob_personal")},
		}),
	)
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform:      "telegram",
			ActiveAgentId: &integrationv1.NullableString{Value: strPtr("agt_ws_two")},
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform:       "telegram",
			PlatformUserId: "tg-alice",
			ActiveAgentId:  &integrationv1.NullableString{Value: strPtr("agt_bob_personal")},
		}),
	)
	requireCode(t, err, connect.CodeNotFound)

	cleared, err := alice.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform:      "telegram",
			ActiveAgentId: &integrationv1.NullableString{},
		}),
	)
	if err != nil || cleared.Msg.GetLink().ActiveAgentId != nil ||
		cleared.Msg.GetLink().WorkspaceId != nil {
		t.Fatalf("cleared active agent = %v, %v", cleared, err)
	}
	_, err = alice.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform: "telegram",
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)

	// A viewer in a workspace can read their own links but cannot unlink or
	// route to a workspace agent.
	if _, err := dave.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform: "linq", PlatformUserId: "dave-linq",
		}),
	); err != nil {
		t.Fatalf("dave personal link: %v", err)
	}
	if _, err := daveWS.messengerLink.ListMessengerLinks(
		ctx, connect.NewRequest(&integrationv1.ListMessengerLinksRequest{}),
	); err != nil {
		t.Fatalf("viewer ListMessengerLinks: %v", err)
	}
	_, err = daveWS.messengerLink.SetMessengerLinkActiveAgent(
		ctx,
		connect.NewRequest(&integrationv1.SetMessengerLinkActiveAgentRequest{
			Platform:      "linq",
			ActiveAgentId: &integrationv1.NullableString{Value: strPtr("agt_ws_public")},
		}),
	)
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.messengerLink.UnlinkMessenger(
		ctx,
		connect.NewRequest(&integrationv1.UnlinkMessengerRequest{Platform: "linq"}),
	)
	requireCode(t, err, connect.CodePermissionDenied)

	// Application-id partial unique conflict.
	if _, err := bob.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform:       "slack",
			TenantId:       strPtr("team-1"),
			PlatformUserId: "slack-bob",
			ApplicationId:  strPtr("shared-bot-app"),
		}),
	); err != nil {
		t.Fatalf("bob slack link: %v", err)
	}
	_, err = alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform:       "slack",
			TenantId:       strPtr("team-1"),
			PlatformUserId: "slack-alice",
			ApplicationId:  strPtr("shared-bot-app"),
		}),
	)
	requireCode(t, err, connect.CodeAlreadyExists)

	// Explicit unlink removes only the caller's links.
	removed, err := alice.messengerLink.UnlinkMessenger(
		ctx,
		connect.NewRequest(&integrationv1.UnlinkMessengerRequest{
			Platform: "telegram", TenantId: strPtr(""),
		}),
	)
	if err != nil || removed.Msg.GetDeletedCount() != 1 {
		t.Fatalf("UnlinkMessenger = %v, %v", removed, err)
	}
	removedAgain, err := alice.messengerLink.UnlinkMessenger(
		ctx,
		connect.NewRequest(&integrationv1.UnlinkMessengerRequest{Platform: "telegram"}),
	)
	if err != nil || removedAgain.Msg.GetDeletedCount() != 0 {
		t.Fatalf("second UnlinkMessenger = %v, %v", removedAgain, err)
	}
	if bobLinks, err := bob.messengerLink.ListMessengerLinks(
		ctx, connect.NewRequest(&integrationv1.ListMessengerLinksRequest{}),
	); err != nil || len(bobLinks.Msg.GetItems()) != 1 {
		t.Fatalf("bob links after alice unlink = %v, %v", bobLinks, err)
	}

	_, err = alice.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform: "", PlatformUserId: "x",
		}),
	)
	requireCode(t, err, connect.CodeInvalidArgument)
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.messengerLink.UpsertMessengerLink(
		ctx,
		connect.NewRequest(&integrationv1.UpsertMessengerLinkRequest{
			Platform: "linq", PlatformUserId: "alice-linq",
			Credentials: mustStruct(t, map[string]any{"token": "must-not-store"}),
		}),
	)
	requireCode(t, err, connect.CodeFailedPrecondition)
}
