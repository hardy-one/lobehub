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

func validConnectorRPCCalls(
	ctx context.Context,
	client integrationv1connect.ConnectorServiceClient,
) map[string]func() error {
	return map[string]func() error{
		"CreateConnector": func() error {
			_, err := client.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
				Identifier: "linear",
				Name:       "Linear",
				SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
			}))
			return err
		},
		"GetConnector": func() error {
			_, err := client.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: missingUUID}))
			return err
		},
		"ListConnectors": func() error {
			_, err := client.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{}))
			return err
		},
		"UpdateConnector": func() error {
			_, err := client.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
				Id:   missingUUID,
				Name: &integrationv1.NullableString{Value: strPtr("Renamed")},
			}))
			return err
		},
		"UpdateConnectorStatus": func() error {
			_, err := client.UpdateConnectorStatus(ctx, connect.NewRequest(&integrationv1.UpdateConnectorStatusRequest{
				Id:     missingUUID,
				Status: integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED,
			}))
			return err
		},
		"DeleteConnector": func() error {
			_, err := client.DeleteConnector(ctx, connect.NewRequest(&integrationv1.DeleteConnectorRequest{Id: missingUUID}))
			return err
		},
	}
}

func TestConnectorHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)

	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil)
		for name, call := range validConnectorRPCCalls(ctx, server.connector) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})
	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t))
		for name, call := range validConnectorRPCCalls(ctx, server.connector) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", wsOne), api.WithSecretCipher(testCipher(t)))
		for name, call := range validConnectorRPCCalls(ctx, server.connector) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestConnectorHandlerPersonalLifecycleAndSecrets(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cipher := testCipher(t)
	opts := []api.HandlerOption{api.WithSecretCipher(cipher), api.WithClock(fixedClock(now))}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	created, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:        "linear",
		Name:              "Linear",
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr("https://mcp.linear.app/sse"),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		McpStdioConfig:    mustStruct(t, map[string]any{"command": "npx"}),
		OidcConfig:        mustStruct(t, map[string]any{"clientId": "cid", "clientSecret": "super-secret"}),
		Credentials: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "tok-123"},
		},
		Metadata:  mustStruct(t, map[string]any{"avatar": "https://cdn/linear.svg"}),
		IsEnabled: boolPtr(true),
	}))
	if err != nil {
		t.Fatalf("CreateConnector: %v", err)
	}
	if !created.Msg.GetCreated() {
		t.Fatal("first create was not marked created")
	}
	connector := created.Msg.GetConnector()
	if connector.GetUserId() != "alice" || connector.WorkspaceId != nil ||
		connector.GetIdentifier() != "linear" || connector.GetName() != "Linear" ||
		connector.GetSourceType() != integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM ||
		connector.GetMcpConnectionType() != integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP ||
		connector.GetStatus() != integrationv1.ConnectorStatus_CONNECTOR_STATUS_DISCONNECTED ||
		!connector.GetIsEnabled() || !connector.GetHasCredentials() ||
		connector.GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC {
		t.Fatalf("created connector = %#v", connector)
	}
	if connector.GetMcpStdioConfig().AsMap()["command"] != "npx" ||
		connector.GetMetadata().AsMap()["avatar"] == nil {
		t.Fatalf("json fields = %#v", connector)
	}
	if connector.GetOidcConfig().AsMap()["clientId"] != "cid" {
		t.Fatalf("oidc config missing clientId: %#v", connector.GetOidcConfig())
	}
	if _, leaked := connector.GetOidcConfig().AsMap()["clientSecret"]; leaked {
		t.Fatal("clientSecret leaked in response")
	}
	createdJSON := marshalProtoString(t, created.Msg)
	for _, secret := range []string{"tok-123", "super-secret"} {
		if strings.Contains(createdJSON, secret) {
			t.Fatalf("response leaked %q: %s", secret, createdJSON)
		}
	}
	rawCredentials := queryString(t, `SELECT credentials FROM user_connectors WHERE id = $1::uuid`, connector.GetId())
	if rawCredentials == "tok-123" || strings.Contains(rawCredentials, "tok-123") {
		t.Fatalf("credentials stored in plaintext: %q", rawCredentials)
	}
	decrypted, err := cipher.Decrypt(rawCredentials)
	if err != nil {
		t.Fatalf("decrypt stored credentials: %v", err)
	}
	if decrypted != `{"type":"bearer","token":"tok-123"}` {
		t.Fatalf("decrypted credentials = %q", decrypted)
	}

	// Re-creating the same identifier upserts the row and clears credentials
	// because the request omitted them (baseline connector.create semantics).
	recreated, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "linear",
		Name:       "Linear 2",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
	}))
	if err != nil {
		t.Fatalf("re-create: %v", err)
	}
	if recreated.Msg.GetCreated() || recreated.Msg.GetConnector().GetId() != connector.GetId() ||
		recreated.Msg.GetConnector().GetName() != "Linear 2" ||
		recreated.Msg.GetConnector().GetHasCredentials() {
		t.Fatalf("re-created connector = %#v", recreated.Msg)
	}

	listed, err := alice.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{}))
	if err != nil || len(listed.Msg.GetItems()) != 1 || listed.Msg.GetItems()[0].GetId() != connector.GetId() {
		t.Fatalf("ListConnectors = %v, %v", listed, err)
	}
	if otherList, err := bob.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{})); err != nil || len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("bob personal list = %v, %v", otherList, err)
	}
	if _, err := bob.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: connector.GetId()})); err == nil {
		t.Fatal("bob read alice's personal connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Patch metadata, OIDC, credentials and status.
	updated, err := alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:           connector.GetId(),
		Name:         &integrationv1.NullableString{Value: strPtr("Linear Team")},
		McpServerUrl: &integrationv1.NullableString{Value: strPtr("https://mcp.linear.app/v2")},
		OidcConfig: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{
			"clientId": "cid-2", "clientSecret": "new-secret",
		})},
		Credentials: &integrationv1.NullableConnectorCredentials{Value: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_ApiKey{ApiKey: "key-456"},
		}},
		IsEnabled:  &integrationv1.NullableBool{Value: boolPtr(false)},
		Metadata:   &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"description": "issues"})},
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE)},
	}))
	if err != nil {
		t.Fatalf("UpdateConnector: %v", err)
	}
	updatedConnector := updated.Msg.GetConnector()
	if updatedConnector.GetName() != "Linear Team" ||
		updatedConnector.GetMcpServerUrl() != "https://mcp.linear.app/v2" ||
		updatedConnector.GetIsEnabled() || !updatedConnector.GetHasCredentials() ||
		updatedConnector.GetStatus() != integrationv1.ConnectorStatus_CONNECTOR_STATUS_DISCONNECTED ||
		updatedConnector.GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC ||
		updatedConnector.GetOidcConfig().AsMap()["clientId"] != "cid-2" ||
		updatedConnector.GetMetadata().AsMap()["description"] != "issues" {
		t.Fatalf("updated connector = %#v", updatedConnector)
	}
	if _, leaked := updatedConnector.GetOidcConfig().AsMap()["clientSecret"]; leaked {
		t.Fatal("updated response leaked clientSecret")
	}
	updatedJSON := marshalProtoString(t, updated.Msg)
	for _, secret := range []string{"key-456", "new-secret"} {
		if strings.Contains(updatedJSON, secret) {
			t.Fatalf("update response leaked %q", secret)
		}
	}
	rawCredentials = queryString(t, `SELECT credentials FROM user_connectors WHERE id = $1::uuid`, connector.GetId())
	decrypted, err = cipher.Decrypt(rawCredentials)
	if err != nil || decrypted != `{"type":"apikey","apiKey":"key-456"}` {
		t.Fatalf("decrypted updated credentials = %q, %v", decrypted, err)
	}

	statusUpdated, err := alice.connector.UpdateConnectorStatus(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorStatusRequest{
			Id:     connector.GetId(),
			Status: integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED,
		}))
	if err != nil || statusUpdated.Msg.GetConnector().GetStatus() != integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED {
		t.Fatalf("UpdateConnectorStatus = %v, %v", statusUpdated, err)
	}

	cleared, err := alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:          connector.GetId(),
		Credentials: &integrationv1.NullableConnectorCredentials{},
		Metadata:    &integrationv1.NullableStruct{},
	}))
	if err != nil {
		t.Fatalf("clear credentials: %v", err)
	}
	if cleared.Msg.GetConnector().GetHasCredentials() || cleared.Msg.GetConnector().GetMetadata() != nil {
		t.Fatalf("clear did not take effect: %#v", cleared.Msg.GetConnector())
	}
	if count := countRows(t, `SELECT count(*) FROM user_connectors WHERE id = $1::uuid AND credentials IS NULL AND metadata IS NULL`, connector.GetId()); count != 1 {
		t.Fatalf("credentials/metadata were not cleared in DB")
	}

	// Validation and missing-resource mappings.
	_, err = alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "bad", Name: "Bad",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_UNSPECIFIED,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "bad-url", Name: "Bad URL",
		SourceType:   integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl: strPtr("ftp://example.com"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "bad-creds", Name: "Bad Creds",
		SourceType:  integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		Credentials: &integrationv1.ConnectorCredentials{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: "not-a-uuid"}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: missingUUID}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id: missingUUID, Name: &integrationv1.NullableString{Value: strPtr("x")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.connector.UpdateConnectorStatus(ctx, connect.NewRequest(&integrationv1.UpdateConnectorStatusRequest{
		Id: missingUUID, Status: integrationv1.ConnectorStatus_CONNECTOR_STATUS_UNSPECIFIED,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.connector.UpdateConnectorStatus(ctx, connect.NewRequest(&integrationv1.UpdateConnectorStatusRequest{
		Id: missingUUID, Status: integrationv1.ConnectorStatus_CONNECTOR_STATUS_ERROR,
	}))
	requireCode(t, err, connect.CodeNotFound)

	deleted, err := alice.connector.DeleteConnector(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorRequest{Id: connector.GetId()}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteConnector = %v, %v", deleted, err)
	}
	deletedAgain, err := alice.connector.DeleteConnector(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorRequest{Id: connector.GetId()}))
	if err != nil || deletedAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteConnector = %v, %v", deletedAgain, err)
	}

	// Without a cipher, credential writes fail closed while metadata writes work.
	noCipher := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""))
	_, err = noCipher.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "secret-required", Name: "Secret Required",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		Credentials: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "tok"},
		},
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if _, err := noCipher.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "metadata-only", Name: "Metadata Only",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
	})); err != nil {
		t.Fatalf("metadata-only create without cipher: %v", err)
	}
}

func connectorVisibilityForTest(
	value integrationv1.ConnectorVisibility,
) *integrationv1.ConnectorVisibility {
	return &value
}

func TestConnectorHandlerWorkspacePermissionsAndScope(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave", "erin"} {
		insertUser(t, user)
	}
	insertUser(t, "outsider")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")

	ctx := testContext(t)
	cipher := testCipher(t)
	opts := []api.HandlerOption{api.WithSecretCipher(cipher)}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	erin := startIntegrationServer(t, pgtest.DB, testActor(t, "erin", wsOne), opts...)
	outsider := startIntegrationServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceOther := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	alicePrivate, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "notion", Name: "Alice Notion",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		Visibility: integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
		Credentials: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_ApiKey{ApiKey: "alice-key"},
		},
	}))
	if err != nil {
		t.Fatalf("alice private create: %v", err)
	}
	if alicePrivate.Msg.GetConnector().GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE ||
		!alicePrivate.Msg.GetConnector().GetHasCredentials() {
		t.Fatalf("alice private = %#v", alicePrivate.Msg.GetConnector())
	}
	bobPublic, err := bob.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "notion", Name: "Shared Notion",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
	}))
	if err != nil || bobPublic.Msg.GetConnector().GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC {
		t.Fatalf("bob public create = %v, %v", bobPublic, err)
	}
	shared, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "shared-x", Name: "Shared X",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		Credentials: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "owner-token"},
		},
	}))
	if err != nil {
		t.Fatalf("shared create: %v", err)
	}
	sharedID := shared.Msg.GetConnector().GetId()

	aliceList, err := alice.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{}))
	if err != nil || len(aliceList.Msg.GetItems()) != 3 {
		t.Fatalf("alice list = %v, %v", aliceList, err)
	}
	for name, server := range map[string]integrationTestServer{"bob": bob, "carol": carol, "dave": dave} {
		items, err := server.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{}))
		if err != nil || len(items.Msg.GetItems()) != 2 {
			t.Fatalf("%s list = %v, %v; want 2", name, items, err)
		}
		if _, err := server.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{
			Id: alicePrivate.Msg.GetConnector().GetId(),
		})); err == nil {
			t.Fatalf("%s read alice's private connector", name)
		} else {
			requireCode(t, err, connect.CodeNotFound)
		}
	}
	if items, err := aliceOther.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("other workspace list = %v, %v", items, err)
	}
	if _, err := aliceOther.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: sharedID})); err == nil {
		t.Fatal("other workspace read connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := outsider.connector.ListConnectors(ctx, connect.NewRequest(&integrationv1.ListConnectorsRequest{})); err == nil {
		t.Fatal("non-member listed workspace connectors")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Viewer writes are rejected.
	if _, err := dave.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "viewer-new", Name: "Viewer",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
	})); err == nil {
		t.Fatal("viewer created connector")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := dave.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:       sharedID,
		Metadata: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"x": "y"})},
	})); err == nil {
		t.Fatal("viewer updated connector")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}

	// Shared connectors are co-maintained for metadata by members and admins,
	// but credentials and visibility stay creator/owner-only.
	if updated, err := bob.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:       sharedID,
		Metadata: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"tag": "bob"})},
	})); err != nil || updated.Msg.GetConnector().GetMetadata().AsMap()["tag"] != "bob" {
		t.Fatalf("member metadata update = %v, %v", updated, err)
	}
	if _, err := bob.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id: sharedID,
		Credentials: &integrationv1.NullableConnectorCredentials{Value: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_ApiKey{ApiKey: "stolen"},
		}},
	})); err == nil {
		t.Fatal("non-creator member changed credentials")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if _, err := erin.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id: sharedID,
		Credentials: &integrationv1.NullableConnectorCredentials{Value: &integrationv1.ConnectorCredentials{
			Kind: &integrationv1.ConnectorCredentials_ApiKey{ApiKey: "admin-stolen"},
		}},
	})); err == nil {
		t.Fatal("admin changed credentials")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if updated, err := erin.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:       sharedID,
		Metadata: &integrationv1.NullableStruct{Value: mustStruct(t, map[string]any{"tag": "admin"})},
	})); err != nil || updated.Msg.GetConnector().GetMetadata().AsMap()["tag"] != "admin" {
		t.Fatalf("admin metadata update = %v, %v", updated, err)
	}
	if _, err := bob.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:         sharedID,
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE)},
	})); err == nil {
		t.Fatal("non-creator changed visibility")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	privatized, err := alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:         sharedID,
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE)},
	}))
	if err != nil || privatized.Msg.GetConnector().GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE {
		t.Fatalf("creator privatize = %v, %v", privatized, err)
	}
	if _, err := bob.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: sharedID})); err == nil {
		t.Fatal("private connector stayed visible to teammate")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	rawCredentials := queryString(t, `SELECT credentials FROM user_connectors WHERE id = $1::uuid`, sharedID)
	if strings.Contains(rawCredentials, "owner-token") {
		t.Fatal("owner credentials stored in plaintext")
	}
	if decrypted, err := cipher.Decrypt(rawCredentials); err != nil || !strings.Contains(decrypted, "owner-token") {
		t.Fatalf("owner credentials ciphertext = %q, %v", decrypted, err)
	}

	// Visibility conflicts: one public and one private row per identifier.
	publicClash, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "clash", Name: "Clash Public",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
	}))
	if err != nil {
		t.Fatalf("create public clash: %v", err)
	}
	privateClash, err := alice.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier: "clash", Name: "Clash Private",
		SourceType: integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		Visibility: integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private clash: %v", err)
	}
	if publicClash.Msg.GetConnector().GetId() == privateClash.Msg.GetConnector().GetId() {
		t.Fatal("public and private connectors collapsed into one row")
	}
	_, err = alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:         privateClash.Msg.GetConnector().GetId(),
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC)},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:         publicClash.Msg.GetConnector().GetId(),
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE)},
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Missing rows map to NotFound (updates) or deleted=false (idempotent delete).
	if _, err := alice.connector.GetConnector(ctx, connect.NewRequest(&integrationv1.GetConnectorRequest{Id: missingUUID})); err == nil {
		t.Fatal("missing connector read")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id: missingUUID, Name: &integrationv1.NullableString{Value: strPtr("x")},
	})); err == nil {
		t.Fatal("missing connector updated")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:         sharedID,
		Visibility: &integrationv1.NullableConnectorVisibility{Value: connectorVisibilityForTest(integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC)},
	})); err != nil {
		t.Fatalf("restore visibility: %v", err)
	}
	if deleted, err := carol.connector.DeleteConnector(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorRequest{Id: missingUUID})); err != nil || deleted.Msg.GetDeleted() {
		t.Fatalf("delete missing = %v, %v", deleted, err)
	}
}
