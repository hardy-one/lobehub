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

func TestConnectorAgentBindingCopyMountAndManagePolicy(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "dave")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertAgent(t, "agt_pub", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_pub2", "alice", strPtr(wsOne), "public")
	insertAgent(t, "agt_priv", "alice", strPtr(wsOne), "private")
	insertAgent(t, "agt_bob_priv", "bob", strPtr(wsOne), "private")

	ctx := testContext(t)
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	options := []api.HandlerOption{
		api.WithSecretCipher(testCipher(t)),
		api.WithClock(clock),
	}
	aliceWS := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), options...)
	bobWS := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), options...)
	daveWS := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), options...)
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), options...)

	createPublic := func(server integrationTestServer, identifier string) string {
		t.Helper()
		response, err := server.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
			Identifier:        identifier,
			Name:              "Name " + identifier,
			SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
			McpServerUrl:      strPtr("https://mcp.example/" + identifier),
			McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
			Credentials: &integrationv1.ConnectorCredentials{
				Kind: &integrationv1.ConnectorCredentials_BearerToken{BearerToken: "secret-" + identifier},
			},
			Visibility: integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC,
		}))
		if err != nil {
			t.Fatalf("create connector %s: %v", identifier, err)
		}
		return response.Msg.GetConnector().GetId()
	}

	sourceID := createPublic(aliceWS, "svc")
	// Seed a mounted metadata key and a tool row so copy must strip the mount
	// and clone the tool catalog.
	execSQL(t, `UPDATE user_connectors SET metadata = '{"avatar":"a","mountedByAgentId":"agt_pub"}'::jsonb
		WHERE id = $1::uuid`, sourceID)
	insertConnectorToolRow(t, "33333333-3333-3333-3333-333333333333", sourceID, "alice", strPtr(wsOne), "svc_tool", "auto")
	sourceCipher := queryString(t, `SELECT credentials FROM user_connectors WHERE id = $1::uuid`, sourceID)

	// Another workspace member cannot bind/copy/mount someone else's shared
	// connector under the default all_members policy.
	for name, call := range map[string]func() error{
		"bind": func() error {
			_, err := bobWS.connector.BindConnectorAgent(ctx, connect.NewRequest(
				&integrationv1.BindConnectorAgentRequest{ConnectorId: sourceID, AgentId: "agt_bob_priv"}))
			return err
		},
		"copy": func() error {
			_, err := bobWS.connector.CopyConnectorToAgent(ctx, connect.NewRequest(
				&integrationv1.CopyConnectorToAgentRequest{ConnectorId: sourceID, AgentId: "agt_bob_priv"}))
			return err
		},
		"mount": func() error {
			_, err := bobWS.connector.MountConnectorToAgent(ctx, connect.NewRequest(
				&integrationv1.MountConnectorToAgentRequest{ConnectorId: sourceID, AgentId: "agt_bob_priv"}))
			return err
		},
	} {
		t.Run("non-creator-"+name, func(t *testing.T) {
			requireCode(t, call(), connect.CodePermissionDenied)
		})
	}

	// Private connector cannot target a shared agent.
	privateResp, err := aliceWS.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:        "private-svc",
		Name:              "Private service",
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr("https://mcp.example/private"),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		Visibility:        integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private connector: %v", err)
	}
	privateID := privateResp.Msg.GetConnector().GetId()
	_, err = aliceWS.connector.BindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.BindConnectorAgentRequest{ConnectorId: privateID, AgentId: "agt_pub"}))
	requireCode(t, err, connect.CodePermissionDenied)
	// But it can bind/copy onto alice's own private agent.
	privateCopy, err := aliceWS.connector.CopyConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.CopyConnectorToAgentRequest{ConnectorId: privateID, AgentId: "agt_priv"}))
	if err != nil || privateCopy.Msg.GetConnector().GetAgentId() != "agt_priv" ||
		privateCopy.Msg.GetConnector().GetVisibility() != integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE {
		t.Fatalf("copy private connector to own private agent = (%v, %v)", privateCopy, err)
	}

	// Copy clones credentials ciphertext verbatim, strips mountedByAgentId and
	// copies the tool catalog.
	copied, err := aliceWS.connector.CopyConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.CopyConnectorToAgentRequest{ConnectorId: sourceID, AgentId: "agt_pub"}))
	if err != nil {
		t.Fatalf("CopyConnectorToAgent: %v", err)
	}
	copyID := copied.Msg.GetConnector().GetId()
	if copyID == sourceID || copied.Msg.GetConnector().GetAgentId() != "agt_pub" ||
		copied.Msg.GetConnector().GetIdentifier() != "svc" {
		t.Fatalf("copied connector = %#v", copied.Msg.GetConnector())
	}
	if got := queryString(t, `SELECT credentials FROM user_connectors WHERE id = $1::uuid`, copyID); got != sourceCipher {
		t.Fatalf("copied credentials ciphertext differs from source")
	}
	copyMeta := queryString(t, `SELECT metadata::text FROM user_connectors WHERE id = $1::uuid`, copyID)
	if !strings.Contains(copyMeta, `"avatar"`) || strings.Contains(copyMeta, "mountedByAgentId") {
		t.Fatalf("copied metadata = %s", copyMeta)
	}
	if got := countRows(t, `SELECT count(*) FROM user_connector_tools WHERE user_connector_id = $1::uuid`, copyID); got != 1 {
		t.Fatalf("copied tool rows = %d", got)
	}
	// Copying again into the same agent collides with its existing identifier slot.
	_, err = aliceWS.connector.CopyConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.CopyConnectorToAgentRequest{ConnectorId: sourceID, AgentId: "agt_pub"}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Bind moves a base row to the agent; a second identifier row in an
	// occupied agent slot conflicts; unbind returns it; an occupied base slot conflicts.
	bindSourceID := createPublic(aliceWS, "bind-svc")
	bound, err := aliceWS.connector.BindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.BindConnectorAgentRequest{ConnectorId: bindSourceID, AgentId: "agt_pub2"}))
	if err != nil || bound.Msg.GetConnector().GetAgentId() != "agt_pub2" {
		t.Fatalf("BindConnectorAgent = (%v, %v)", bound, err)
	}
	duplicateBaseID := "44444444-4444-4444-4444-444444444444"
	execSQL(t, `INSERT INTO user_connectors (
			id, user_id, workspace_id, identifier, name, source_type, status, visibility
		) VALUES ($1::uuid, 'alice', $2, 'bind-svc', 'Duplicate', 'custom', 'disconnected', 'public')`,
		duplicateBaseID, wsOne)
	_, err = aliceWS.connector.BindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.BindConnectorAgentRequest{ConnectorId: duplicateBaseID, AgentId: "agt_pub2"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	unbound, err := aliceWS.connector.UnbindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.UnbindConnectorAgentRequest{ConnectorId: bindSourceID}))
	if err == nil || unbound != nil {
		t.Fatalf("unbind into occupied base slot succeeded: (%v, %v)", unbound, err)
	}
	requireCode(t, err, connect.CodeAlreadyExists)
	// Remove the occupying base row then unbind succeeds; unbinding base is a no-op.
	execSQL(t, `DELETE FROM user_connectors WHERE id = $1::uuid`, duplicateBaseID)
	unbound, err = aliceWS.connector.UnbindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.UnbindConnectorAgentRequest{ConnectorId: bindSourceID}))
	if err != nil || unbound.Msg.GetConnector().GetAgentId() != "" {
		t.Fatalf("UnbindConnectorAgent = (%v, %v)", unbound, err)
	}
	noop, err := aliceWS.connector.UnbindConnectorAgent(ctx, connect.NewRequest(
		&integrationv1.UnbindConnectorAgentRequest{ConnectorId: bindSourceID}))
	if err != nil || noop.Msg.GetConnector().GetId() != bindSourceID {
		t.Fatalf("unbind base no-op = (%v, %v)", noop, err)
	}

	// Mount sets mountedByAgentId, rejects a second agent and clears on unmount.
	mountID := createPublic(aliceWS, "mount-svc")
	mounted, err := aliceWS.connector.MountConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.MountConnectorToAgentRequest{ConnectorId: mountID, AgentId: "agt_pub"}))
	if err != nil {
		t.Fatalf("MountConnectorToAgent: %v", err)
	}
	if mounted.Msg.GetConnector().GetMetadata().AsMap()["mountedByAgentId"] != "agt_pub" {
		t.Fatalf("mounted metadata = %#v", mounted.Msg.GetConnector().GetMetadata())
	}
	_, err = aliceWS.connector.MountConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.MountConnectorToAgentRequest{ConnectorId: mountID, AgentId: "agt_pub2"}))
	requireCode(t, err, connect.CodeAlreadyExists)
	unmounted, err := aliceWS.connector.UnmountConnectorFromAgent(ctx, connect.NewRequest(
		&integrationv1.UnmountConnectorFromAgentRequest{ConnectorId: mountID}))
	if err != nil {
		t.Fatalf("UnmountConnectorFromAgent: %v", err)
	}
	if _, exists := unmounted.Msg.GetConnector().GetMetadata().AsMap()["mountedByAgentId"]; exists {
		t.Fatalf("unmounted metadata still has mount: %#v", unmounted.Msg.GetConnector().GetMetadata())
	}
	_, err = aliceWS.connector.MountConnectorToAgent(ctx, connect.NewRequest(
		&integrationv1.MountConnectorToAgentRequest{ConnectorId: copyID, AgentId: "agt_pub2"}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// admins_only member policy blocks shared connector creation/management
	// while private rows remain allowed for members.
	policyBefore, err := bobWS.connector.GetConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.GetConnectorManagePolicyRequest{}))
	if err != nil || policyBefore.Msg.GetPolicy().GetCanManage() != true ||
		policyBefore.Msg.GetPolicy().GetCanEditPolicy() != false ||
		policyBefore.Msg.GetPolicy().GetMemberManage() != "all_members" {
		t.Fatalf("member policy before = (%v, %v)", policyBefore, err)
	}
	updatedPolicy, err := aliceWS.connector.UpdateConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorManagePolicyRequest{MemberManage: "admins_only"}))
	if err != nil || updatedPolicy.Msg.GetPolicy().GetMemberManage() != "admins_only" ||
		!updatedPolicy.Msg.GetPolicy().GetCanEditPolicy() {
		t.Fatalf("UpdateConnectorManagePolicy = (%v, %v)", updatedPolicy, err)
	}
	policyAfter, err := bobWS.connector.GetConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.GetConnectorManagePolicyRequest{}))
	if err != nil || policyAfter.Msg.GetPolicy().GetCanManage() != false ||
		policyAfter.Msg.GetPolicy().GetMemberManage() != "admins_only" {
		t.Fatalf("member policy after = (%v, %v)", policyAfter, err)
	}
	_, err = bobWS.connector.UpdateConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorManagePolicyRequest{MemberManage: "all_members"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.connector.UpdateConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.UpdateConnectorManagePolicyRequest{MemberManage: "all_members"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:        "blocked-shared",
		Name:              "Blocked shared",
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr("https://mcp.example/blocked"),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		Visibility:        integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PUBLIC,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	bobPrivate, err := bobWS.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:        "bob-private",
		Name:              "Bob private",
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr("https://mcp.example/bob-private"),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		Visibility:        integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
	}))
	if err != nil || bobPrivate.Msg.GetConnector().GetUserId() != "bob" {
		t.Fatalf("member private create under admins_only = (%v, %v)", bobPrivate, err)
	}
	_, err = bobWS.connector.UpdateConnector(ctx, connect.NewRequest(&integrationv1.UpdateConnectorRequest{
		Id:   sourceID,
		Name: &integrationv1.NullableString{Value: strPtr("Hijacked")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = daveWS.connector.CreateConnector(ctx, connect.NewRequest(&integrationv1.CreateConnectorRequest{
		Identifier:        "viewer-private",
		Name:              "Viewer private",
		SourceType:        integrationv1.ConnectorSourceType_CONNECTOR_SOURCE_TYPE_CUSTOM,
		McpServerUrl:      strPtr("https://mcp.example/viewer-private"),
		McpConnectionType: integrationv1.ConnectorMcpConnectionType_CONNECTOR_MCP_CONNECTION_TYPE_HTTP,
		Visibility:        integrationv1.ConnectorVisibility_CONNECTOR_VISIBILITY_PRIVATE,
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	auditMeta := queryString(t, `SELECT metadata::text FROM workspace_audit_logs
		WHERE workspace_id = $1 AND action = 'security.policy_updated'
		ORDER BY created_at DESC LIMIT 1`, wsOne)
	if !strings.Contains(auditMeta, `"policy": "connector.member_manage"`) ||
		!strings.Contains(auditMeta, `"previous": "all_members"`) ||
		!strings.Contains(auditMeta, `"value": "admins_only"`) {
		t.Fatalf("policy audit metadata = %s", auditMeta)
	}

	// Personal scope has no workspace policy.
	personalPolicy, err := alice.connector.GetConnectorManagePolicy(ctx, connect.NewRequest(
		&integrationv1.GetConnectorManagePolicyRequest{}))
	if err != nil || personalPolicy.Msg.GetPolicy().GetCanManage() != true ||
		personalPolicy.Msg.GetPolicy().GetCanEditPolicy() != false ||
		personalPolicy.Msg.GetPolicy().GetMemberManage() != "all_members" {
		t.Fatalf("personal policy = (%v, %v)", personalPolicy, err)
	}
}
