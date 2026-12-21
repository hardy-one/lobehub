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

func validConnectorToolRPCCalls(
	ctx context.Context,
	client integrationv1connect.ConnectorToolServiceClient,
) map[string]func() error {
	return map[string]func() error{
		"ListConnectorTools": func() error {
			_, err := client.ListConnectorTools(ctx, connect.NewRequest(&integrationv1.ListConnectorToolsRequest{
				ConnectorId: missingUUID,
			}))
			return err
		},
		"QueryConnectorTools": func() error {
			_, err := client.QueryConnectorTools(ctx, connect.NewRequest(&integrationv1.QueryConnectorToolsRequest{
				ConnectorIds: []string{missingUUID},
			}))
			return err
		},
		"GetConnectorTool": func() error {
			_, err := client.GetConnectorTool(ctx, connect.NewRequest(&integrationv1.GetConnectorToolRequest{
				Id: strPtr(missingUUID),
			}))
			return err
		},
		"SyncConnectorTools": func() error {
			_, err := client.SyncConnectorTools(ctx, connect.NewRequest(&integrationv1.SyncConnectorToolsRequest{
				ConnectorId: missingUUID,
				Tools: []*integrationv1.ConnectorToolInput{{
					ToolName: "search",
					CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ,
				}},
			}))
			return err
		},
		"DeleteConnectorToolsNotIn": func() error {
			_, err := client.DeleteConnectorToolsNotIn(ctx, connect.NewRequest(&integrationv1.DeleteConnectorToolsNotInRequest{
				ConnectorId: missingUUID, KeepToolNames: []string{"search"},
			}))
			return err
		},
		"UpdateConnectorToolPermission": func() error {
			_, err := client.UpdateConnectorToolPermission(ctx, connect.NewRequest(
				&integrationv1.UpdateConnectorToolPermissionRequest{
					ToolId:     missingUUID,
					Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO,
				}))
			return err
		},
		"ResetConnectorToolPermissions": func() error {
			_, err := client.ResetConnectorToolPermissions(ctx, connect.NewRequest(
				&integrationv1.ResetConnectorToolPermissionsRequest{ConnectorId: missingUUID}))
			return err
		},
	}
}

func TestConnectorToolHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil)
		for name, call := range validConnectorToolRPCCalls(ctx, server.connectorTool) {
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
		for name, call := range validConnectorToolRPCCalls(ctx, server.connectorTool) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", ""))
		for name, call := range validConnectorToolRPCCalls(ctx, server.connectorTool) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func toolFromItems(t *testing.T, items []*integrationv1.ConnectorTool, name string) *integrationv1.ConnectorTool {
	t.Helper()
	for _, item := range items {
		if item.GetToolName() == name {
			return item
		}
	}
	t.Fatalf("tool %q not found in %v", name, items)
	return nil
}

func TestConnectorToolHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(fixedClock(now))}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	connectorID := "11111111-1111-1111-1111-111111111111"
	insertConnectorRecord(t, connectorID, "alice", nil, nil, "linear", "public", "disconnected", nil)

	synced, err := alice.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId: connectorID,
			Tools: []*integrationv1.ConnectorToolInput{
				{
					ToolName: "search",
					CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ,
				},
				{
					ToolName:          "create_issue",
					CrudType:          integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE,
					DefaultPermission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL,
					DisplayName:       strPtr("Create Issue"),
					Description:       strPtr("Create an issue"),
					InputSchema:       mustStruct(t, map[string]any{"type": "object"}),
					OutputSchema:      mustStruct(t, map[string]any{"type": "string"}),
					RenderConfig:      mustStruct(t, map[string]any{"streaming": true}),
					Metadata:          mustStruct(t, map[string]any{"visibility": []any{"app"}}),
				},
			},
		}))
	if err != nil {
		t.Fatalf("SyncConnectorTools: %v", err)
	}
	if synced.Msg.GetToolCount() != 2 {
		t.Fatalf("tool count = %d", synced.Msg.GetToolCount())
	}
	if synced.Msg.GetConnector().GetStatus() != integrationv1.ConnectorStatus_CONNECTOR_STATUS_CONNECTED {
		t.Fatalf("connector status = %v", synced.Msg.GetConnector().GetStatus())
	}
	if names := []string{
		synced.Msg.GetItems()[0].GetToolName(), synced.Msg.GetItems()[1].GetToolName(),
	}; strings.Join(names, ",") != "create_issue,search" {
		t.Fatalf("synced tool order = %v", names)
	}
	createIssue := toolFromItems(t, synced.Msg.GetItems(), "create_issue")
	if createIssue.GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL ||
		createIssue.GetCrudType() != integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE ||
		createIssue.GetUserId() != "alice" || createIssue.WorkspaceId != nil ||
		createIssue.GetDisplayName() != "Create Issue" ||
		createIssue.GetDescription() != "Create an issue" ||
		createIssue.GetInputSchema().AsMap()["type"] != "object" ||
		createIssue.GetOutputSchema().AsMap()["type"] != "string" ||
		createIssue.GetRenderConfig().AsMap()["streaming"] != true ||
		createIssue.GetMetadata().AsMap()["visibility"] == nil ||
		createIssue.GetIsWorkArtifact() {
		t.Fatalf("create_issue = %#v", createIssue)
	}
	search := toolFromItems(t, synced.Msg.GetItems(), "search")
	if search.GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO {
		t.Fatalf("search permission = %v", search.GetPermission())
	}
	if status := queryString(t, `SELECT status FROM user_connectors WHERE id = $1::uuid`, connectorID); status != "connected" {
		t.Fatalf("db connector status = %q", status)
	}

	// Unavailable tombstones are hidden unless requested.
	execSQL(t, `UPDATE user_connector_tools SET metadata = '{"unavailable":true}'::jsonb
		WHERE user_connector_id = $1::uuid AND tool_name = 'create_issue'`, connectorID)
	visible, err := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID}))
	if err != nil || len(visible.Msg.GetItems()) != 1 ||
		visible.Msg.GetItems()[0].GetToolName() != "search" {
		t.Fatalf("visible tools = %v, %v", visible, err)
	}
	withUnavailable, err := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{
			ConnectorId: connectorID, IncludeUnavailable: true,
		}))
	if err != nil || len(withUnavailable.Msg.GetItems()) != 2 {
		t.Fatalf("tools with unavailable = %v, %v", withUnavailable, err)
	}

	// Permissions: disabled tools are hidden from QueryConnectorTools by default.
	permissionUpdated, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     search.GetId(),
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED,
		}))
	if err != nil ||
		permissionUpdated.Msg.GetTool().GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED {
		t.Fatalf("UpdateConnectorToolPermission = %v, %v", permissionUpdated, err)
	}
	enabledOnly, err := alice.connectorTool.QueryConnectorTools(ctx, connect.NewRequest(
		&integrationv1.QueryConnectorToolsRequest{ConnectorIds: []string{connectorID}}))
	if err != nil || len(enabledOnly.Msg.GetItems()) != 0 {
		t.Fatalf("enabled query = %v, %v", enabledOnly, err)
	}
	withDisabled, err := alice.connectorTool.QueryConnectorTools(ctx, connect.NewRequest(
		&integrationv1.QueryConnectorToolsRequest{
			ConnectorIds: []string{connectorID}, IncludeDisabled: true,
		}))
	if err != nil || len(withDisabled.Msg.GetItems()) != 1 ||
		withDisabled.Msg.GetItems()[0].GetToolName() != "search" {
		t.Fatalf("disabled-included query = %v, %v", withDisabled, err)
	}
	withAll, err := alice.connectorTool.QueryConnectorTools(ctx, connect.NewRequest(
		&integrationv1.QueryConnectorToolsRequest{
			ConnectorIds: []string{connectorID}, IncludeDisabled: true, IncludeUnavailable: true,
		}))
	if err != nil || len(withAll.Msg.GetItems()) != 2 {
		t.Fatalf("all-included query = %v, %v", withAll, err)
	}

	// Get by id / tool name and selector validation.
	foundByID, err := alice.connectorTool.GetConnectorTool(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolRequest{Id: strPtr(search.GetId())}))
	if err != nil || foundByID.Msg.GetTool().GetToolName() != "search" {
		t.Fatalf("GetConnectorTool by id = %v, %v", foundByID, err)
	}
	foundByName, err := alice.connectorTool.GetConnectorTool(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolRequest{
			ToolName: strPtr("search"), ConnectorId: strPtr(connectorID),
		}))
	if err != nil || foundByName.Msg.GetTool().GetId() != search.GetId() {
		t.Fatalf("GetConnectorTool by name = %v, %v", foundByName, err)
	}
	for _, req := range []*integrationv1.GetConnectorToolRequest{
		{},
		{Id: strPtr(search.GetId()), ToolName: strPtr("search")},
	} {
		if _, err := alice.connectorTool.GetConnectorTool(ctx, connect.NewRequest(req)); err == nil {
			t.Fatalf("invalid selector %v accepted", req)
		} else {
			requireCode(t, err, connect.CodeInvalidArgument)
		}
	}
	if _, err := alice.connectorTool.GetConnectorTool(ctx, connect.NewRequest(
		&integrationv1.GetConnectorToolRequest{Id: strPtr(missingUUID)})); err == nil {
		t.Fatal("missing tool returned")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Replacing the catalog keeps user-controlled permission and tombstones
	// rows carrying user settings.
	replaced, err := alice.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId:    connectorID,
			ReplaceCatalog: true,
			Tools: []*integrationv1.ConnectorToolInput{
				{ToolName: "search", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ},
				{ToolName: "new_tool", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE},
			},
		}))
	if err != nil {
		t.Fatalf("replace catalog: %v", err)
	}
	if len(replaced.Msg.GetItems()) != 2 {
		t.Fatalf("replaced items = %v", replaced.Msg.GetItems())
	}
	if got := toolFromItems(t, replaced.Msg.GetItems(), "search").GetPermission(); got !=
		integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED {
		t.Fatalf("search permission after replace = %v", got)
	}
	withUnavailable, _ = alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{
			ConnectorId: connectorID, IncludeUnavailable: true,
		}))
	if toolFromItems(t, withUnavailable.Msg.GetItems(), "create_issue") == nil {
		t.Fatal("create_issue tombstone missing")
	}

	// Prune to keep list, then reset permissions.
	pruned, err := alice.connectorTool.DeleteConnectorToolsNotIn(ctx, connect.NewRequest(
		&integrationv1.DeleteConnectorToolsNotInRequest{
			ConnectorId: connectorID, KeepToolNames: []string{"search"},
		}))
	if err != nil || pruned.Msg.GetDeletedCount() != 2 {
		t.Fatalf("DeleteConnectorToolsNotIn = %v, %v", pruned, err)
	}
	reset, err := alice.connectorTool.ResetConnectorToolPermissions(ctx, connect.NewRequest(
		&integrationv1.ResetConnectorToolPermissionsRequest{ConnectorId: connectorID}))
	if err != nil || reset.Msg.GetToolCount() != 1 {
		t.Fatalf("ResetConnectorToolPermissions = %v, %v", reset, err)
	}
	resetTools, _ := alice.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID}))
	if len(resetTools.Msg.GetItems()) != 1 ||
		resetTools.Msg.GetItems()[0].GetPermission() != integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_AUTO {
		t.Fatalf("reset tools = %v", resetTools.Msg.GetItems())
	}

	// Bob's personal scope never sees Alice's tools.
	if items, err := bob.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: connectorID})); err == nil {
		t.Fatalf("bob listed alice connector tools: %v", items)
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if items, err := bob.connectorTool.QueryConnectorTools(ctx, connect.NewRequest(
		&integrationv1.QueryConnectorToolsRequest{ConnectorIds: []string{connectorID}})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("bob queried alice tools = %v, %v", items, err)
	}

	// Invalid enum / empty selectors.
	if _, err := alice.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId: connectorID,
			Tools: []*integrationv1.ConnectorToolInput{{
				ToolName: "bad", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_UNSPECIFIED,
			}},
		})); err == nil {
		t.Fatal("unspecified crud type accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     search.GetId(),
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_UNSPECIFIED,
		})); err == nil {
		t.Fatal("unspecified permission accepted")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alice.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{ConnectorId: missingUUID})); err == nil {
		t.Fatal("missing connector sync accepted")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
}

func TestConnectorToolHandlerWorkspaceScope(t *testing.T) {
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

	publicID := "11111111-1111-1111-1111-111111111111"
	alicePrivateID := "22222222-2222-2222-2222-222222222222"
	bobPrivateID := "33333333-3333-3333-3333-333333333333"
	alicePersonalID := "44444444-4444-4444-4444-444444444444"
	insertConnectorRecord(t, publicID, "alice", strPtr(wsOne), nil, "shared", "public", "connected", nil)
	insertConnectorRecord(t, alicePrivateID, "alice", strPtr(wsOne), nil, "alice-private", "private", "connected", nil)
	insertConnectorRecord(t, bobPrivateID, "bob", strPtr(wsOne), nil, "bob-private", "private", "connected", nil)
	insertConnectorRecord(t, alicePersonalID, "alice", nil, nil, "personal", "public", "connected", nil)
	insertConnectorToolRow(t, "aaaaaaaa-0000-0000-0000-000000000001", publicID, "alice", strPtr(wsOne), "public-tool", "auto")
	insertConnectorToolRow(t, "aaaaaaaa-0000-0000-0000-000000000002", alicePrivateID, "alice", strPtr(wsOne), "alice-private-tool", "auto")
	insertConnectorToolRow(t, "aaaaaaaa-0000-0000-0000-000000000003", bobPrivateID, "bob", strPtr(wsOne), "bob-private-tool", "auto")
	insertConnectorToolRow(t, "aaaaaaaa-0000-0000-0000-000000000004", alicePersonalID, "alice", nil, "personal-tool", "auto")

	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), api.WithClock(fixedClock(time.Now())))
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne))
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne))
	otherWorkspace := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo))

	// Shared tools are readable by every member, including viewers.
	if items, err := carol.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: publicID})); err != nil ||
		len(items.Msg.GetItems()) != 1 || items.Msg.GetItems()[0].GetToolName() != "public-tool" {
		t.Fatalf("viewer list = %v, %v", items, err)
	}
	if _, err := bob.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: alicePrivateID})); err == nil {
		t.Fatal("bob listed alice private tools")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if items, err := otherWorkspace.connectorTool.ListConnectorTools(ctx, connect.NewRequest(
		&integrationv1.ListConnectorToolsRequest{ConnectorId: publicID})); err == nil {
		t.Fatalf("other workspace listed tools: %v", items)
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Query by ids filters hidden connectors and never reaches personal tools.
	queried, err := bob.connectorTool.QueryConnectorTools(ctx, connect.NewRequest(
		&integrationv1.QueryConnectorToolsRequest{
			ConnectorIds: []string{publicID, alicePrivateID, bobPrivateID, alicePersonalID},
		}))
	if err != nil || len(queried.Msg.GetItems()) != 2 {
		t.Fatalf("bob mixed query = %v, %v", queried, err)
	}
	names := []string{
		queried.Msg.GetItems()[0].GetToolName(), queried.Msg.GetItems()[1].GetToolName(),
	}
	if strings.Join(names, ",") != "public-tool,bob-private-tool" {
		t.Fatalf("bob mixed query names = %v", names)
	}

	// Members maintain shared connectors; viewers and non-members are rejected.
	if _, err := bob.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId: publicID,
			Tools: []*integrationv1.ConnectorToolInput{{
				ToolName: "bob-added", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ,
			}},
		})); err != nil {
		t.Fatalf("member sync public: %v", err)
	}
	for name, server := range map[string]integrationTestServer{"viewer": carol, "non-member": dave} {
		if _, err := server.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
			&integrationv1.SyncConnectorToolsRequest{
				ConnectorId: publicID,
				Tools: []*integrationv1.ConnectorToolInput{{
					ToolName: "denied", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_READ,
				}},
			})); err == nil {
			t.Fatalf("%s synced tools", name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
		if _, err := server.connectorTool.ResetConnectorToolPermissions(ctx, connect.NewRequest(
			&integrationv1.ResetConnectorToolPermissionsRequest{ConnectorId: publicID})); err == nil {
			t.Fatalf("%s reset tools", name)
		} else {
			requireCode(t, err, connect.CodePermissionDenied)
		}
	}
	// Another member's private connector is hidden; its creator maintains it.
	if _, err := alice.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId: bobPrivateID,
			Tools: []*integrationv1.ConnectorToolInput{{
				ToolName: "owner-added", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE,
			}},
		})); err == nil {
		t.Fatal("owner synced a hidden private connector")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.connectorTool.SyncConnectorTools(ctx, connect.NewRequest(
		&integrationv1.SyncConnectorToolsRequest{
			ConnectorId: bobPrivateID,
			Tools: []*integrationv1.ConnectorToolInput{{
				ToolName: "creator-added", CrudType: integrationv1.ToolCrudType_TOOL_CRUD_TYPE_WRITE,
			}},
		})); err != nil {
		t.Fatalf("creator sync private: %v", err)
	}
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     "aaaaaaaa-0000-0000-0000-000000000002",
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_NEEDS_APPROVAL,
		})); err != nil {
		t.Fatalf("owner update own private tool permission: %v", err)
	}
	if _, err := bob.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     "aaaaaaaa-0000-0000-0000-000000000002",
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED,
		})); err == nil {
		t.Fatal("member updated hidden private tool")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     "aaaaaaaa-0000-0000-0000-000000000003",
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED,
		})); err == nil {
		t.Fatal("owner updated hidden private tool")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.connectorTool.UpdateConnectorToolPermission(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorToolPermissionRequest{
			ToolId:     "aaaaaaaa-0000-0000-0000-000000000003",
			Permission: integrationv1.ConnectorToolPermission_CONNECTOR_TOOL_PERMISSION_DISABLED,
		})); err != nil {
		t.Fatalf("creator update private tool permission: %v", err)
	}
}
