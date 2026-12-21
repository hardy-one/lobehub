package api_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func mcpLoopbackSSRFConfig() ssrf.Config {
	return ssrf.Config{
		AllowPrefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Timeout:       3 * time.Second,
	}
}

func mcpTestHandlerOptions(
	cipher *app.KeyVaultCipher,
	clock func() time.Time,
	timeout time.Duration,
) []api.HandlerOption {
	return []api.HandlerOption{
		api.WithSecretCipher(cipher),
		api.WithClock(clock),
		api.WithMCPSSRFConfig(mcpLoopbackSSRFConfig()),
		api.WithMCPTimeout(timeout),
	}
}

func createRemoteConnector(
	t *testing.T,
	client interface {
		CreateConnector(context.Context, *connect.Request[integrationv1.CreateConnectorRequest]) (*connect.Response[integrationv1.CreateConnectorResponse], error)
	},
	ctx context.Context,
	identifier, endpoint string,
	visibility integrationv1.ConnectorVisibility,
	options ...func(*integrationv1.CreateConnectorRequest),
) string {
	t.Helper()
	req := &integrationv1.CreateConnectorRequest{
		Identifier:        identifier,
		Name:              identifier,
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr(endpoint),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		Visibility:        visibility,
	}
	for _, option := range options {
		option(req)
	}
	created, err := client.CreateConnector(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatalf("CreateConnector(%s): %v", identifier, err)
	}
	return created.Msg.GetConnector().GetId()
}

func TestConnectorMCPRemoteStreamableSyncAndCall(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cipher := testCipher(t)
	behavior := newFakeMCPBehavior(
		fakeMCPTool{
			Name:        "search_issues",
			Description: "Search issues",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string"},
				},
			},
			OutputSchema: map[string]any{"type": "object"},
		},
		fakeMCPTool{
			Name:        "create_issue",
			Description: "Create an issue",
			InputSchema: map[string]any{"type": "object"},
		},
		fakeMCPTool{
			Name:        "delete_issue",
			Description: "Delete an issue",
			InputSchema: map[string]any{"type": "object"},
		},
	)
	behavior.SetRequireBearer("secret-bearer-token")
	behavior.SetCallResult("search_issues", map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": "found 2"}},
		"structuredContent": map[string]any{"count": 2},
	})
	behavior.SetCallResult("create_issue", map[string]any{
		"content": []any{map[string]any{"type": "text", "text": "denied"}},
		"isError": true,
	})
	mcpServer := newFakeMCPStreamableServer(t, behavior)
	alice := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", ""),
		mcpTestHandlerOptions(cipher, clock, 5*time.Second)...,
	)

	connectorID := createRemoteConnector(
		t, alice.connector, ctx, "remote-http", mcpServer.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
		func(req *integrationv1.CreateConnectorRequest) {
			req.Credentials = &integrationv1.ConnectorCredentials{
				Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "secret-bearer-token"},
			}
		},
	)
	rawCredentials := queryNullableString(t,
		`SELECT credentials FROM user_connectors WHERE id = $1::uuid`, connectorID)
	if rawCredentials == nil || strings.Contains(*rawCredentials, "secret-bearer-token") {
		t.Fatalf("stored connector credentials not encrypted: %v", rawCredentials)
	}

	synced, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	))
	if err != nil {
		t.Fatalf("SyncRemoteConnectorTools: %v", err)
	}
	if synced.Msg.GetToolCount() != 3 || len(synced.Msg.GetItems()) != 3 {
		t.Fatalf("synced tool count = %d, items = %d", synced.Msg.GetToolCount(), len(synced.Msg.GetItems()))
	}
	if synced.Msg.GetConnector().GetStatus() != integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED {
		t.Fatalf("connector status = %v", synced.Msg.GetConnector().GetStatus())
	}
	names := []string{
		synced.Msg.GetItems()[0].GetToolName(),
		synced.Msg.GetItems()[1].GetToolName(),
		synced.Msg.GetItems()[2].GetToolName(),
	}
	if strings.Join(names, ",") != "create_issue,delete_issue,search_issues" {
		t.Fatalf("synced tool order = %v", names)
	}
	searchTool := toolFromItems(t, synced.Msg.GetItems(), "search_issues")
	if searchTool.GetCrudType() != integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ ||
		searchTool.GetDescription() != "Search issues" ||
		searchTool.GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO ||
		searchTool.GetInputSchema().AsMap()["type"] != "object" ||
		searchTool.GetOutputSchema().AsMap()["type"] != "object" {
		t.Fatalf("search_issues tool = %#v", searchTool)
	}
	if got := toolFromItems(t, synced.Msg.GetItems(), "create_issue").GetCrudType(); got != integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE {
		t.Fatalf("create_issue crud = %v", got)
	}
	if got := toolFromItems(t, synced.Msg.GetItems(), "delete_issue").GetCrudType(); got != integrationv1.ToolCrudType_TOOL_CRUD_TYPE_DELETE {
		t.Fatalf("delete_issue crud = %v", got)
	}
	listRequest, ok := behavior.LastRequest("tools/list")
	if !ok || listRequest.Auth != "Bearer secret-bearer-token" {
		t.Fatalf("tools/list request = %+v, ok = %v", listRequest, ok)
	}
	if status := queryString(t, `SELECT status FROM user_connectors WHERE id = $1::uuid`, connectorID); status != "connected" {
		t.Fatalf("db connector status = %q", status)
	}

	called, err := alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "search_issues",
			Arguments:   mustStruct(t, map[string]any{"query": "bug"}),
		},
	))
	if err != nil {
		t.Fatalf("CallConnectorTool search_issues: %v", err)
	}
	result := called.Msg.GetResult()
	if result.GetIsError() || len(result.GetContent()) != 1 ||
		result.GetContent()[0].GetType() != "text" ||
		result.GetContent()[0].GetText() != "found 2" {
		t.Fatalf("search result = %#v", result)
	}
	if result.GetStructuredContent().GetStructValue().AsMap()["count"] != float64(2) {
		t.Fatalf("structured content = %#v", result.GetStructuredContent())
	}
	callRequest, ok := behavior.LastRequest("tools/call")
	if !ok || callRequest.ToolName != "search_issues" ||
		callRequest.Auth != "Bearer secret-bearer-token" ||
		callRequest.Arguments["query"] != "bug" {
		t.Fatalf("tools/call request = %+v, ok = %v", callRequest, ok)
	}

	errorResult, err := alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "create_issue",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	if err != nil {
		t.Fatalf("CallConnectorTool create_issue: %v", err)
	}
	if !errorResult.Msg.GetResult().GetIsError() ||
		errorResult.Msg.GetResult().GetContent()[0].GetText() != "denied" {
		t.Fatalf("isError result = %#v", errorResult.Msg.GetResult())
	}

	// Disabled and unsynced tools never reach the remote server.
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     searchTool.GetId(),
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED,
		},
	)); err != nil {
		t.Fatalf("disable search tool: %v", err)
	}
	hitsBefore := behavior.HitCount()
	_, err = alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "search_issues",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("disabled tool contacted remote server")
	}
	_, err = alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "unknown_tool",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("unsynced tool contacted remote server")
	}
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     searchTool.GetId(),
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO,
		},
	)); err != nil {
		t.Fatalf("restore search tool: %v", err)
	}

	// Upstream errors are classified and sanitized: no token, URL or upstream message leaks.
	behavior.SetCallError("search_issues", -32000, "secret-bearer-token upstream detail", map[string]any{"url": mcpServer.URL})
	_, err = alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "search_issues",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	connErr := requireCode(t, err, connect.CodeUnavailable)
	if containsAnySecret(connErr.Message(), "secret-bearer-token", "upstream detail", mcpServer.URL) {
		t.Fatalf("remote error leaked sanitized data: %q", connErr.Message())
	}
	behavior.ClearCallError("search_issues")

	// Remote authorization failures map to FailedPrecondition (never LobeHub Unauthenticated).
	behavior.SetRequireBearer("rotated-secret")
	_, err = alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	))
	connErr = requireCode(t, err, connect.CodeFailedPrecondition)
	if containsAnySecret(connErr.Message(), "rotated-secret", "secret-bearer-token", "upstream body") {
		t.Fatalf("auth error leaked data: %q", connErr.Message())
	}
	if status := queryString(t, `SELECT status FROM user_connectors WHERE id = $1::uuid`, connectorID); status != "error" {
		t.Fatalf("connector status after remote failure = %q", status)
	}
	behavior.SetRequireBearer("secret-bearer-token")
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	)); err != nil {
		t.Fatalf("resync after auth recovery: %v", err)
	}

	// Disabled connector is refused before any network call.
	execSQL(t, `UPDATE user_connectors SET is_enabled = false WHERE id = $1::uuid`, connectorID)
	hitsBefore = behavior.HitCount()
	_, err = alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	))
	connErr = requireCode(t, err, connect.CodePermissionDenied)
	if !strings.Contains(connErr.Message(), "disabled") {
		t.Fatalf("disabled connector message = %q", connErr.Message())
	}
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("disabled connector contacted remote server")
	}
}

func TestConnectorMCPRemoteSSEAndOAuthAccounts(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cipher := testCipher(t)
	behavior := newFakeMCPBehavior(fakeMCPTool{
		Name:        "list_docs",
		Description: "List documents",
		InputSchema: map[string]any{"type": "object"},
	})
	behavior.SetRequireBearer("oauth-token-1")
	mcpServer := newFakeMCPSSEServer(t, behavior)
	alice := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", ""),
		mcpTestHandlerOptions(cipher, clock, 5*time.Second)...,
	)
	connectorID := createRemoteConnector(
		t, alice.connector, ctx, "remote-sse", mcpServer.URL+"/sse",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
		func(req *integrationv1.CreateConnectorRequest) {
			req.OidcConfig = mustStruct(t, map[string]any{"scheme": "dcr", "clientId": "client"})
		},
	)

	// OAuth connector without stored credentials fails closed before connecting.
	_, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	))
	connErr := requireCode(t, err, connect.CodeFailedPrecondition)
	if !strings.Contains(connErr.Message(), "credentials are missing") {
		t.Fatalf("missing credentials message = %q", connErr.Message())
	}
	if behavior.HitCount() != 0 {
		t.Fatalf("missing credentials contacted remote server %d times", behavior.HitCount())
	}

	expiry := now.Add(time.Hour).UnixMilli()
	authorized, err := alice.connectorOAuth.ApplyConnectorAuthorization(ctx, connect.NewRequest(
		&integrationv1.ApplyConnectorAuthorizationRequest{
			ConnectorId: connectorID,
			Profile:     mustStruct(t, map[string]any{"email": "alice@example.com"}),
			Credentials: &integrationv1.ConnectorOAuthCredentials{
				AccessToken:  "oauth-token-1",
				RefreshToken: strPtr("refresh-token-1"),
				ExpiresAt:    &expiry,
			},
		},
	))
	if err != nil {
		t.Fatalf("ApplyConnectorAuthorization: %v", err)
	}
	linkID := authorized.Msg.GetLinkId()

	synced, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID, LinkId: strPtr(linkID)},
	))
	if err != nil {
		t.Fatalf("SyncRemoteConnectorTools over SSE: %v", err)
	}
	if synced.Msg.GetToolCount() != 1 || synced.Msg.GetItems()[0].GetToolName() != "list_docs" {
		t.Fatalf("SSE synced tools = %#v", synced.Msg)
	}
	listRequest, ok := behavior.LastRequest("tools/list")
	if !ok || listRequest.Auth != "Bearer oauth-token-1" {
		t.Fatalf("SSE tools/list request = %+v, ok = %v", listRequest, ok)
	}

	called, err := alice.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: connectorID,
			ToolName:    "list_docs",
			LinkId:      strPtr(linkID),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	if err != nil {
		t.Fatalf("CallConnectorTool over SSE: %v", err)
	}
	if called.Msg.GetResult().GetContent()[0].GetText() != "ok:list_docs" {
		t.Fatalf("SSE call result = %#v", called.Msg.GetResult())
	}
	callRequest, ok := behavior.LastRequest("tools/call")
	if !ok || callRequest.Auth != "Bearer oauth-token-1" {
		t.Fatalf("SSE tools/call request = %+v, ok = %v", callRequest, ok)
	}

	// Existing OAuth refresh boundary: update stored account token, then reuse it.
	behavior.SetRequireBearer("oauth-token-2")
	if _, err := alice.connectorOAuth.UpdateConnectorLinkCredentials(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorLinkCredentialsRequest{
			ConnectorId: connectorID,
			LinkId:      linkID,
			Credentials: &integrationv1.ConnectorOAuthCredentials{
				AccessToken: "oauth-token-2",
				ExpiresAt:   &expiry,
			},
		},
	)); err != nil {
		t.Fatalf("UpdateConnectorLinkCredentials: %v", err)
	}
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID, LinkId: strPtr(linkID)},
	)); err != nil {
		t.Fatalf("SyncRemoteConnectorTools after token update: %v", err)
	}
	listRequest, ok = behavior.LastRequest("tools/list")
	if !ok || listRequest.Auth != "Bearer oauth-token-2" {
		t.Fatalf("updated token request = %+v, ok = %v", listRequest, ok)
	}
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID, LinkId: strPtr("lnk_missing")},
	)); err == nil {
		t.Fatal("unknown account link accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Refresh/idempotency: manifest fields refresh, user permission survives, pruned auto rows go away.
	listedBefore, err := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID},
	))
	if err != nil || len(listedBefore.Msg.GetItems()) != 1 {
		t.Fatalf("ListConnectorTools before refresh = %v, %v", listedBefore, err)
	}
	listDocsID := listedBefore.Msg.GetItems()[0].GetId()
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     listDocsID,
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL,
		},
	)); err != nil {
		t.Fatalf("set needs_approval: %v", err)
	}
	behavior.SetTools(
		fakeMCPTool{
			Name:        "list_docs",
			Description: "List documents v2",
			InputSchema: map[string]any{"type": "object", "required": []any{"space"}},
		},
		fakeMCPTool{
			Name:        "create_doc",
			Description: "Create a document",
			InputSchema: map[string]any{"type": "object"},
		},
	)
	refreshed, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{
			ConnectorId: connectorID, LinkId: strPtr(linkID), ReplaceCatalog: true,
		},
	))
	if err != nil {
		t.Fatalf("refresh sync: %v", err)
	}
	if refreshed.Msg.GetToolCount() != 2 || len(refreshed.Msg.GetItems()) != 2 {
		t.Fatalf("refreshed catalog = %#v", refreshed.Msg)
	}
	listDocs := toolFromItems(t, refreshed.Msg.GetItems(), "list_docs")
	if listDocs.GetDescription() != "List documents v2" ||
		listDocs.GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL ||
		listDocs.GetInputSchema().AsMap()["required"] == nil {
		t.Fatalf("refreshed list_docs = %#v", listDocs)
	}
	idempotent, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{
			ConnectorId: connectorID, LinkId: strPtr(linkID), ReplaceCatalog: true,
		},
	))
	if err != nil || len(idempotent.Msg.GetItems()) != 2 {
		t.Fatalf("idempotent sync = %v, %v", idempotent, err)
	}
	if count := countRows(t,
		`SELECT count(*) FROM user_connector_tools WHERE user_connector_id = $1::uuid`, connectorID,
	); count != 2 {
		t.Fatalf("tool rows after idempotent sync = %d", count)
	}

	behavior.SetTools(fakeMCPTool{
		Name:        "delete_doc",
		Description: "Delete a document",
		InputSchema: map[string]any{"type": "object"},
	})
	if _, err := alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{
			ConnectorId: connectorID, LinkId: strPtr(linkID), ReplaceCatalog: true,
		},
	)); err != nil {
		t.Fatalf("prune refresh sync: %v", err)
	}
	visible, err := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID},
	))
	if err != nil || len(visible.Msg.GetItems()) != 1 || visible.Msg.GetItems()[0].GetToolName() != "delete_doc" {
		t.Fatalf("visible tools after prune = %v, %v", visible, err)
	}
	withUnavailable, err := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID, IncludeUnavailable: true},
	))
	if err != nil || len(withUnavailable.Msg.GetItems()) != 2 {
		t.Fatalf("tools including tombstone = %v, %v", withUnavailable, err)
	}
	tombstone := toolFromItems(t, withUnavailable.Msg.GetItems(), "list_docs")
	if tombstone.GetMetadata().AsMap()["unavailable"] != true {
		t.Fatalf("list_docs tombstone metadata = %#v", tombstone.GetMetadata())
	}

	// Expired OAuth token fails closed without contacting the server.
	behavior.SetRequireBearer("expired-token")
	expiredAt := now.Add(-time.Second).UnixMilli()
	if _, err := alice.connectorOAuth.UpdateConnectorLinkCredentials(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorLinkCredentialsRequest{
			ConnectorId: connectorID,
			LinkId:      linkID,
			Credentials: &integrationv1.ConnectorOAuthCredentials{
				AccessToken: "expired-token",
				ExpiresAt:   &expiredAt,
			},
		},
	)); err != nil {
		t.Fatalf("expire link credentials: %v", err)
	}
	hitsBefore := behavior.HitCount()
	_, err = alice.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID, LinkId: strPtr(linkID)},
	))
	connErr = requireCode(t, err, connect.CodeFailedPrecondition)
	if !strings.Contains(connErr.Message(), "expired") {
		t.Fatalf("expired token message = %q", connErr.Message())
	}
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("expired token contacted remote server")
	}

	// Without a wired cipher, encrypted credentials fail closed.
	noCipher := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", ""),
		api.WithClock(clock),
		api.WithMCPSSRFConfig(mcpLoopbackSSRFConfig()),
		api.WithMCPTimeout(5*time.Second),
	)
	_, err = noCipher.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: connectorID},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
}

func TestConnectorMCPScopePermissionsSSRFAndLimits(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "viewer")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "viewer", "viewer")
	insertAgent(t, "alice-private-agent", "alice", strPtr(wsOne), "private")
	insertTopic(t, "topic-alice-private", "alice", "alice-private-agent", strPtr(wsOne))
	ctx := testContext(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cipher := testCipher(t)
	behavior := newFakeMCPBehavior(fakeMCPTool{
		Name:        "list_items",
		Description: "List items",
		InputSchema: map[string]any{"type": "object"},
	})
	mcpServer := newFakeMCPStreamableServer(t, behavior)
	opts := mcpTestHandlerOptions(cipher, clock, 5*time.Second)
	aliceWs := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWs := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	viewerWs := startIntegrationServer(t, pgtest.DB, testActor(t, "viewer", wsOne), opts...)
	alicePersonal := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)

	publicID := createRemoteConnector(
		t, aliceWs.connector, ctx, "public-remote", mcpServer.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC,
	)
	privateID := createRemoteConnector(
		t, aliceWs.connector, ctx, "private-remote", mcpServer.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
	)
	personalID := createRemoteConnector(
		t, alicePersonal.connector, ctx, "personal-remote", mcpServer.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
	)

	// Public workspace connector: workspace members may sync/call; viewers may not.
	if _, err := bobWs.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: publicID},
	)); err != nil {
		t.Fatalf("bob sync public connector: %v", err)
	}
	if _, err := bobWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: publicID,
			ToolName:    "list_items",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	)); err != nil {
		t.Fatalf("bob call public connector: %v", err)
	}
	hitsBefore := behavior.HitCount()
	_, err := viewerWs.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: publicID},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: publicID,
			ToolName:    "list_items",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodePermissionDenied)
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("viewer requests reached remote server")
	}

	// Private workspace connector is invisible to other members; personal is isolated.
	for _, id := range []string{privateID, personalID} {
		_, err = bobWs.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
			&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: id},
		))
		requireCode(t, err, connect.CodeNotFound)
		_, err = bobWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
			&integrationv1.CallConnectorToolRequest{
				ConnectorId: id,
				ToolName:    "list_items",
				Arguments:   mustStruct(t, map[string]any{}),
			},
		))
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := aliceWs.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: privateID},
	)); err != nil {
		t.Fatalf("alice sync own private connector: %v", err)
	}

	// Strict agent scope: a private agent's connector is callable only by its
	// owner in its own direct topic, never without agent context or by others.
	_, err = aliceWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: privateID,
			ToolName:    "list_items",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: privateID,
			ToolName:    "list_items",
			AgentId:     strPtr("alice-private-agent"),
			TopicId:     strPtr("topic-alice-private"),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	if err != nil {
		t.Fatalf("alice agent-scoped private call: %v", err)
	}
	_, err = bobWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: privateID,
			ToolName:    "list_items",
			AgentId:     strPtr("alice-private-agent"),
			TopicId:     strPtr("topic-alice-private"),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: privateID,
			ToolName:    "list_items",
			TopicId:     strPtr("topic-alice-private"),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Agent-owned connectors require matching agent context.
	agentOwnedID := "60000000-0000-0000-0000-000000000006"
	insertConnectorRecord(
		t, agentOwnedID, "alice", strPtr(wsOne), strPtr("alice-private-agent"),
		"agent-owned-remote", "public", "disconnected", nil,
	)
	execSQL(t, `UPDATE user_connectors SET mcp_server_url = $1, mcp_connection_type = 'http'
		WHERE id = $2::uuid`, mcpServer.URL+"/mcp", agentOwnedID)
	if _, err := aliceWs.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{
			ConnectorId: agentOwnedID, AgentId: strPtr("alice-private-agent"),
		},
	)); err != nil {
		t.Fatalf("sync agent-owned connector: %v", err)
	}
	if _, err := aliceWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: agentOwnedID,
			ToolName:    "list_items",
			AgentId:     strPtr("alice-private-agent"),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	)); err != nil {
		t.Fatalf("call agent-owned connector: %v", err)
	}
	_, err = aliceWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: agentOwnedID,
			ToolName:    "list_items",
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWs.connectorTool.CallConnectorTool(ctx, connect.NewRequest(
		&integrationv1.CallConnectorToolRequest{
			ConnectorId: agentOwnedID,
			ToolName:    "list_items",
			AgentId:     strPtr("alice-private-agent"),
			Arguments:   mustStruct(t, map[string]any{}),
		},
	))
	requireCode(t, err, connect.CodeNotFound)

	// SSRF rejection: private/cloud metadata destinations never leave the process.
	ssrfID := createRemoteConnector(
		t, alicePersonal.connector, ctx, "metadata-remote", "http://169.254.169.254/latest/meta-data",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
		func(req *integrationv1.CreateConnectorRequest) {
			req.Credentials = &integrationv1.ConnectorCredentials{
				Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "ssrf-secret-token"},
			}
		},
	)
	_, err = alicePersonal.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: ssrfID},
	))
	connErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(connErr.Message(), "not allowed") ||
		containsAnySecret(connErr.Message(), "169.254.169.254", "ssrf-secret-token") {
		t.Fatalf("SSRF error = %q", connErr.Message())
	}
	blocked := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", ""),
		api.WithSecretCipher(cipher),
		api.WithClock(clock),
		api.WithMCPSSRFConfig(ssrf.Config{Timeout: 2 * time.Second}),
		api.WithMCPTimeout(2*time.Second),
	)
	loopbackID := createRemoteConnector(
		t, blocked.connector, ctx, "loopback-remote", mcpServer.URL+"/mcp",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
	)
	hitsBefore = behavior.HitCount()
	_, err = blocked.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: loopbackID},
	))
	connErr = requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(connErr.Message(), "not allowed") ||
		containsAnySecret(connErr.Message(), mcpServer.URL) {
		t.Fatalf("loopback SSRF error = %q", connErr.Message())
	}
	if behavior.HitCount() != hitsBefore {
		t.Fatalf("SSRF-blocked request reached remote server")
	}

	// Connection configuration validation.
	noEndpointID := createRemoteConnector(
		t, alicePersonal.connector, ctx, "no-endpoint", "",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
		func(req *integrationv1.CreateConnectorRequest) { req.McpServerUrl = nil },
	)
	_, err = alicePersonal.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: noEndpointID},
	))
	connErr = requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(connErr.Message(), "no MCP server URL") {
		t.Fatalf("no endpoint error = %q", connErr.Message())
	}
	stdioID := createRemoteConnector(
		t, alicePersonal.connector, ctx, "stdio-remote", "",
		integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_UNSPECIFIED,
		func(req *integrationv1.CreateConnectorRequest) {
			req.McpServerUrl = nil
			req.McpConnectionType = integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_STDIO
		},
	)
	_, err = alicePersonal.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: stdioID},
	))
	connErr = requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(connErr.Message(), "not supported") {
		t.Fatalf("stdio error = %q", connErr.Message())
	}

	// Timeout and cancellation map to Connect DeadlineExceeded/Canceled and never leak the token.
	timeoutServer := startIntegrationServer(
		t, pgtest.DB, testActor(t, "alice", wsOne),
		mcpTestHandlerOptions(cipher, clock, 50*time.Millisecond)...,
	)
	behavior.SetListDelay(200 * time.Millisecond)
	_, err = timeoutServer.connectorTool.SyncRemoteConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: publicID},
	))
	requireCode(t, err, connect.CodeDeadlineExceeded)
	behavior.SetListDelay(300 * time.Millisecond)

	beforeCancel := len(behavior.Requests())
	callCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := timeoutServer.connectorTool.SyncRemoteConnectorTools(callCtx, connect.NewRequest(
			&integrationv1.SyncRemoteConnectorToolsRequest{ConnectorId: publicID},
		))
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(behavior.Requests()) <= beforeCancel && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(behavior.Requests()) <= beforeCancel {
		t.Fatalf("cancel test never reached remote server")
	}
	cancel()
	select {
	case err := <-done:
		requireCode(t, err, connect.CodeCanceled)
	case <-time.After(2 * time.Second):
		t.Fatalf("canceled call did not return")
	}
	behavior.SetListDelay(0)
}
