package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func validConnectorOAuthRPCCalls(
	ctx context.Context,
	client integrationv1connect.ConnectorOAuthServiceClient,
) map[string]func() error {
	credentials := &integrationv1.ConnectorOAuthCredentials{AccessToken: "token"}
	return map[string]func() error{
		"ListConnectorLinks": func() error {
			_, err := client.ListConnectorLinks(ctx, connect.NewRequest(&integrationv1.ListConnectorLinksRequest{
				ConnectorId: missingUUID,
			}))
			return err
		},
		"GetConnectorLink": func() error {
			_, err := client.GetConnectorLink(ctx, connect.NewRequest(&integrationv1.GetConnectorLinkRequest{
				ConnectorId: missingUUID, LinkId: "lnk_missing",
			}))
			return err
		},
		"ApplyConnectorAuthorization": func() error {
			_, err := client.ApplyConnectorAuthorization(ctx, connect.NewRequest(&integrationv1.ApplyConnectorAuthorizationRequest{
				ConnectorId: missingUUID, Credentials: credentials,
			}))
			return err
		},
		"UpdateConnectorLinkCredentials": func() error {
			_, err := client.UpdateConnectorLinkCredentials(ctx, connect.NewRequest(&integrationv1.UpdateConnectorLinkCredentialsRequest{
				ConnectorId: missingUUID, LinkId: "lnk_missing", Credentials: credentials,
			}))
			return err
		},
		"UpdateConnectorLinkStatus": func() error {
			_, err := client.UpdateConnectorLinkStatus(ctx, connect.NewRequest(&integrationv1.UpdateConnectorLinkStatusRequest{
				ConnectorId: missingUUID, LinkId: "lnk_missing",
				Status: integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED,
			}))
			return err
		},
		"RenameConnectorLink": func() error {
			_, err := client.RenameConnectorLink(ctx, connect.NewRequest(&integrationv1.RenameConnectorLinkRequest{
				ConnectorId: missingUUID, LinkId: "lnk_missing", Name: "Work",
			}))
			return err
		},
		"RemoveConnectorLink": func() error {
			_, err := client.RemoveConnectorLink(ctx, connect.NewRequest(&integrationv1.RemoveConnectorLinkRequest{
				ConnectorId: missingUUID, LinkId: "lnk_missing",
			}))
			return err
		},
		"RevokeConnectorOAuth": func() error {
			_, err := client.RevokeConnectorOAuth(ctx, connect.NewRequest(&integrationv1.RevokeConnectorOAuthRequest{
				ConnectorId: missingUUID,
			}))
			return err
		},
	}
}

func TestConnectorOAuthHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil, api.WithSecretCipher(testCipher(t)))
		for name, call := range validConnectorOAuthRPCCalls(ctx, server.connectorOAuth) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(
			t, pgtest.DB, testAnonymousActor(t), api.WithSecretCipher(testCipher(t)),
		)
		for name, call := range validConnectorOAuthRPCCalls(ctx, server.connectorOAuth) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(
			t, nil, testActor(t, "alice", ""), api.WithSecretCipher(testCipher(t)),
		)
		for name, call := range validConnectorOAuthRPCCalls(ctx, server.connectorOAuth) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func testOAuthCredentials(accessToken string, expiresAt *int64) *integrationv1.ConnectorOAuthCredentials {
	return &integrationv1.ConnectorOAuthCredentials{
		AccessToken:  accessToken,
		ExpiresAt:    expiresAt,
		RefreshToken: strPtr(accessToken + "-refresh"),
	}
}

func TestConnectorOAuthHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cipher := testCipher(t)
	opts := []api.HandlerOption{api.WithSecretCipher(cipher), api.WithClock(clock)}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:   "linear",
		Name:         "Linear",
		SourceType:   integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl: strPtr("https://mcp.linear.app/sse"),
		OidcConfig:   mustStruct(t, map[string]any{"scheme": "dcr", "clientId": "client"}),
	}))
	if err != nil {
		t.Fatalf("CreateConnector: %v", err)
	}
	connectorID := created.Msg.GetConnector().GetId()
	expiryOne := now.Add(time.Hour).UnixMilli()

	first, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId:       connectorID,
			Target:            integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_NEW,
			ExternalAccountId: strPtr("issuer/alice"),
			Profile:           mustStruct(t, map[string]any{"email": "alice@example.com", "name": "Alice"}),
			Credentials:       testOAuthCredentials("alice-token", &expiryOne),
		}))
	if err != nil {
		t.Fatalf("ApplyConnectorAuthorization: %v", err)
	}
	if first.Msg.GetOutcome() != integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_CREATED ||
		!strings.HasPrefix(first.Msg.GetLinkId(), "lnk_") {
		t.Fatalf("first authorization = %#v", first.Msg)
	}
	link := first.Msg.GetLink()
	if link.GetConnectorId() != connectorID || link.GetUserId() != "alice" ||
		link.GetName() != "alice@example.com" ||
		link.GetStatus() != integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED ||
		link.GetExpired() ||
		link.GetTokenExpiresAt().AsTime().UnixMilli() != expiryOne ||
		link.GetProfile().AsMap()["email"] != "alice@example.com" {
		t.Fatalf("first link = %#v", link)
	}
	firstJSON := marshalProtoString(t, first.Msg)
	for _, secret := range []string{"alice-token", "alice-token-refresh"} {
		if strings.Contains(firstJSON, secret) {
			t.Fatalf("response leaked %q: %s", secret, firstJSON)
		}
	}
	raw := queryNullableString(t,
		`SELECT credentials FROM user_connectors WHERE id = $1::uuid`, connectorID)
	if raw == nil || strings.Contains(*raw, "alice-token") {
		t.Fatalf("stored credentials not encrypted: %v", raw)
	}
	plaintext, err := cipher.Decrypt(*raw)
	if err != nil {
		t.Fatalf("decrypt stored credentials: %v", err)
	}
	if !strings.Contains(plaintext, `"type":"oauth2"`) ||
		!strings.Contains(plaintext, `"accounts"`) ||
		strings.Contains(plaintext, `"idToken"`) {
		t.Fatalf("stored plaintext = %s", plaintext)
	}

	listed, err := alice.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: connectorID}))
	if err != nil || len(listed.Msg.GetItems()) != 1 {
		t.Fatalf("ListConnectorLinks = %v, %v", listed, err)
	}
	if linked := listed.Msg.GetItems()[0]; linked.GetAuthorizedByName() != "Full alice" ||
		linked.GetAuthorizedByAvatar() != "https://avatar/alice" {
		t.Fatalf("link authorizer = %#v", linked)
	}

	// Second account, then advance past the first token's expiry.
	second, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: connectorID,
			Profile:     mustStruct(t, map[string]any{"email": "bob@example.com"}),
			Credentials: testOAuthCredentials("bob-token", nil),
		}))
	if err != nil || second.Msg.GetLink().GetName() != "bob@example.com" ||
		second.Msg.GetLink().GetTokenExpiresAt() != nil {
		t.Fatalf("second authorization = %v, %v", second, err)
	}
	now = now.Add(2 * time.Hour)
	listed, err = alice.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: connectorID}))
	if err != nil || len(listed.Msg.GetItems()) != 2 {
		t.Fatalf("ListConnectorLinks after expiry = %v, %v", listed, err)
	}
	if !listed.Msg.GetItems()[0].GetExpired() || listed.Msg.GetItems()[1].GetExpired() {
		t.Fatalf("expiry flags = %v / %v",
			listed.Msg.GetItems()[0].GetExpired(), listed.Msg.GetItems()[1].GetExpired())
	}
	if _, err := bob.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: connectorID})); err == nil {
		t.Fatal("bob listed alice's personal connector links")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Refresh tokens and status update.
	updated, err := alice.connectorOAuth.UpdateConnectorLinkCredentials(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorLinkCredentialsRequest{
			ConnectorId: connectorID,
			LinkId:      first.Msg.GetLinkId(),
			Credentials: testOAuthCredentials("alice-refreshed", nil),
			Status:      integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_ERROR,
		}))
	if err != nil {
		t.Fatalf("UpdateConnectorLinkCredentials: %v", err)
	}
	if updated.Msg.GetLink().GetStatus() != integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_ERROR ||
		updated.Msg.GetLink().GetExpired() ||
		updated.Msg.GetLink().GetTokenExpiresAt() != nil {
		t.Fatalf("updated link = %#v", updated.Msg.GetLink())
	}
	statusUpdated, err := alice.connectorOAuth.UpdateConnectorLinkStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorLinkStatusRequest{
			ConnectorId: connectorID,
			LinkId:      first.Msg.GetLinkId(),
			Status:      integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED,
		}))
	if err != nil || statusUpdated.Msg.GetLink().GetStatus() !=
		integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_CONNECTED {
		t.Fatalf("UpdateConnectorLinkStatus = %v, %v", statusUpdated, err)
	}

	// Renaming, reauthorization and identity deduplication.
	renamed, err := alice.connectorOAuth.RenameConnectorLink(ctx, connect.NewRequest(
		&integrationv1.RenameConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: first.Msg.GetLinkId(), Name: "Work",
		}))
	if err != nil || renamed.Msg.GetLink().GetName() != "Work" {
		t.Fatalf("RenameConnectorLink = %v, %v", renamed, err)
	}
	if _, err := alice.connectorOAuth.RenameConnectorLink(ctx, connect.NewRequest(
		&integrationv1.RenameConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: first.Msg.GetLinkId(), Name: "bob@example.com",
		})); err == nil {
		t.Fatal("duplicate account name accepted")
	} else {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := alice.connectorOAuth.RenameConnectorLink(ctx, connect.NewRequest(
		&integrationv1.RenameConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: first.Msg.GetLinkId(), Name: "   ",
		})); err == nil {
		t.Fatal("blank account name accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	reauthorized, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId:       connectorID,
			Target:            integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_EXISTING,
			TargetLinkId:      strPtr(first.Msg.GetLinkId()),
			ExternalAccountId: strPtr("issuer/alice"),
			Credentials:       testOAuthCredentials("alice-reauth", nil),
		}))
	if err != nil ||
		reauthorized.Msg.GetOutcome() != integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_REAUTHORIZED ||
		reauthorized.Msg.GetLinkId() != first.Msg.GetLinkId() {
		t.Fatalf("reauthorization = %v, %v", reauthorized, err)
	}
	matched, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId:       connectorID,
			ExternalAccountId: strPtr("issuer/alice"),
			Credentials:       testOAuthCredentials("alice-dedup", nil),
		}))
	if err != nil || matched.Msg.GetLinkId() != first.Msg.GetLinkId() ||
		matched.Msg.GetOutcome() != integrationv1.ConnectorLinkAuthorizationOutcome_CONNECTOR_LINK_AUTHORIZATION_OUTCOME_MATCHED_EXISTING {
		t.Fatalf("identity dedupe = %v, %v", matched, err)
	}
	if _, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId:  connectorID,
			Target:       integrationv1.ConnectorLinkTargetMode_CONNECTOR_LINK_TARGET_MODE_EXISTING,
			TargetLinkId: strPtr("lnk_gone"),
			Credentials:  testOAuthCredentials("x", nil),
		})); err == nil {
		t.Fatal("missing target link accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: connectorID,
			Credentials: &integrationv1.ConnectorOAuthCredentials{},
		})); err == nil {
		t.Fatal("empty access token accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Removal, then revoke remaining accounts.
	removed, err := alice.connectorOAuth.RemoveConnectorLink(ctx, connect.NewRequest(
		&integrationv1.RemoveConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: first.Msg.GetLinkId(),
		}))
	if err != nil || !removed.Msg.GetRemoved() || removed.Msg.GetRemaining() != 1 {
		t.Fatalf("RemoveConnectorLink = %v, %v", removed, err)
	}
	if _, err := alice.connectorOAuth.GetConnectorLink(ctx, connect.NewRequest(
		&integrationv1.GetConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: first.Msg.GetLinkId(),
		})); err == nil {
		t.Fatal("removed link still readable")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	removed, err = alice.connectorOAuth.RemoveConnectorLink(ctx, connect.NewRequest(
		&integrationv1.RemoveConnectorLinkRequest{
			ConnectorId: connectorID, LinkId: second.Msg.GetLinkId(),
		}))
	if err != nil || !removed.Msg.GetRemoved() || removed.Msg.GetRemaining() != 0 {
		t.Fatalf("remove last link = %v, %v", removed, err)
	}
	if raw := queryNullableString(t,
		`SELECT credentials FROM user_connectors WHERE id = $1::uuid`, connectorID); raw != nil {
		t.Fatalf("credentials not cleared: %v", *raw)
	}
	if expired := queryNullableString(t,
		`SELECT token_expires_at::text FROM user_connectors WHERE id = $1::uuid`, connectorID); expired != nil {
		t.Fatalf("token expiry not cleared: %v", *expired)
	}
	if status := queryString(t,
		`SELECT status FROM user_connectors WHERE id = $1::uuid`, connectorID); status != "disconnected" {
		t.Fatalf("status after removing last link = %q", status)
	}

	_, _ = alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: connectorID, Credentials: testOAuthCredentials("one", nil),
		}))
	_, _ = alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: connectorID, Credentials: testOAuthCredentials("two", nil),
		}))
	revoked, err := alice.connectorOAuth.RevokeConnectorOAuth(ctx, connect.NewRequest(
		&integrationv1.RevokeConnectorOAuthRequest{ConnectorId: connectorID}))
	if err != nil || revoked.Msg.GetRemovedCount() != 2 {
		t.Fatalf("RevokeConnectorOAuth = %v, %v", revoked, err)
	}
	if _, err := alice.connectorOAuth.GetConnectorLink(ctx, connect.NewRequest(
		&integrationv1.GetConnectorLinkRequest{
			ConnectorId: missingUUID, LinkId: "lnk_x",
		})); err == nil {
		t.Fatal("missing connector readable")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.connectorOAuth.UpdateConnectorLinkStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorLinkStatusRequest{
			ConnectorId: connectorID, LinkId: "lnk_missing",
			Status: integrationv1.ConnectorLinkStatus_CONNECTOR_LINK_STATUS_UNSPECIFIED,
		})); err == nil {
		t.Fatal("unspecified status accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
}

func TestConnectorOAuthHandlerWorkspaceScopeAndCipher(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithSecretCipher(testCipher(t)), api.WithClock(fixedClock(now))}

	publicID := "11111111-1111-1111-1111-111111111111"
	alicePrivateID := "22222222-2222-2222-2222-222222222222"
	bobPrivateID := "33333333-3333-3333-3333-333333333333"
	insertConnectorRecord(t, publicID, "alice", strPtr(wsOne), nil, "public", "public", "connected", nil)
	insertConnectorRecord(t, alicePrivateID, "alice", strPtr(wsOne), nil, "alice-private", "private", "connected", nil)
	insertConnectorRecord(t, bobPrivateID, "bob", strPtr(wsOne), nil, "bob-private", "private", "connected", nil)

	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	otherWorkspace := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	// Viewers and members can read shared connectors; hidden private rows 404.
	if _, err := carol.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: publicID})); err != nil {
		t.Fatalf("viewer list public: %v", err)
	}
	if _, err := bob.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: alicePrivateID})); err == nil {
		t.Fatal("bob listed alice's private connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := otherWorkspace.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: publicID})); err == nil {
		t.Fatal("other workspace listed connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Members may maintain shared connectors; viewers and non-members may not.
	if _, err := bob.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: publicID, Credentials: testOAuthCredentials("bob-public", nil),
		})); err != nil {
		t.Fatalf("member apply public: %v", err)
	}
	for name, server := range map[string]integrationTestServer{
		"viewer":     carol,
		"non-member": dave,
	} {
		if _, err := server.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
			&integrationv1.ApplyConnectorAuthorizationRequest{
				ConnectorId: publicID, Credentials: testOAuthCredentials("denied", nil),
			})); err == nil {
			t.Fatalf("%s applied authorization", name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
	}
	// Another member's private connector is hidden from everyone else,
	// including the workspace owner; its creator can maintain it.
	if _, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: bobPrivateID, Credentials: testOAuthCredentials("owner-bob-private", nil),
		})); err == nil {
		t.Fatal("owner applied to hidden private connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: bobPrivateID, Credentials: testOAuthCredentials("creator-bob-private", nil),
		})); err != nil {
		t.Fatalf("creator apply private: %v", err)
	}
	if _, err := carol.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: bobPrivateID})); err == nil {
		t.Fatal("viewer read bob's private connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Missing cipher is a precondition failure, never plaintext storage.
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	if _, err := noCipher.connectorOAuth.ListConnectorLinks(ctx, connect.NewRequest(
		&integrationv1.ListConnectorLinksRequest{ConnectorId: publicID})); err == nil {
		t.Fatal("read succeeded without cipher")
	} else {
		requireCode(t, err, connect.CodeFailedPrecondition)
	}
	if _, err := noCipher.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: publicID, Credentials: testOAuthCredentials("plaintext", nil),
		})); err == nil {
		t.Fatal("write succeeded without cipher")
	} else {
		requireCode(t, err, connect.CodeFailedPrecondition)
	}
}
