package api_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

const (
	wsOne       = "ws_integration_one"
	wsTwo       = "ws_integration_two"
	connectorID = "11111111-1111-1111-1111-111111111111"
	missingUUID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		agent_skill_bindings,
		agent_skill_versions,
		agent_skills,
		user_installed_plugins,
		agent_mails,
		signals,
		agent_inbox_messages,
		messenger_account_links,
		messenger_installations,
		system_bot_providers,
		agent_bot_providers,
		agent_accounts,
		user_connector_tools,
		topic_shares,
		chat_groups,
		device_exec_grants,
		devices,
		channel_threads,
		channel_messages,
		channel_members,
		channels,
		inbound_webhooks,
		user_connectors,
		agents,
		topics,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES ($1, $2, $3, $4)`,
		id, id+"_name", "Full "+id, "https://avatar/"+id)
}

func insertWorkspace(t *testing.T, id string) {
	t.Helper()
	ownerID := "owner_" + id
	execSQL(t, `INSERT INTO users (id) VALUES ($1) ON CONFLICT (id) DO NOTHING`, ownerID)
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, "slug-"+id, "Workspace "+id, ownerID)
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertAgent(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility) VALUES ($1, $2, $3, $4)`,
		id, userID, workspaceID, visibility)
}
func insertSignal(
	t *testing.T, id, userID string, workspaceID, agentID, accountID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO signals (
			id, user_id, workspace_id, source, type, external_id, agent_id, account_id
		) VALUES ($1::uuid, $2, $3, 'agent-mail', 'mail', $4, $5, $6::uuid)`,
		id, userID, workspaceID, id+"-ext", agentID, accountID)
}
func insertAgentAccount(t *testing.T, id, agentID, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_accounts (
			id, agent_id, user_id, workspace_id, kind, identifier, provider, capabilities
		) VALUES ($1, $2, $3, $4, 'mail', $5, 'lobe-mail', '{"receive":true}'::jsonb)`,
		id, agentID, userID, workspaceID, id+"@inbox.test")
}

func insertTopic(t *testing.T, id, userID, agentID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, title, workspace_id) VALUES ($1, $2, $3, $4, $5)`,
		id, userID, agentID, "Topic "+id, workspaceID)
}

func insertConnectorRow(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO user_connectors (
			id, user_id, workspace_id, identifier, name, source_type, status, visibility
		) VALUES ($1, $2, $3, $4, $5, 'custom', 'disconnected', $6)`,
		id, userID, workspaceID, "ident-"+id, "Connector "+id, visibility)
}

func insertConnectorRecord(
	t *testing.T,
	id, userID string,
	workspaceID, agentID *string,
	identifier, visibility, status string,
	metadata map[string]any,
) {
	t.Helper()
	var metadataArg any
	if metadata != nil {
		raw, err := json.Marshal(metadata)
		if err != nil {
			t.Fatalf("encode connector metadata: %v", err)
		}
		metadataArg = string(raw)
	}
	execSQL(t, `INSERT INTO user_connectors (
			id, user_id, workspace_id, agent_id, identifier, name, source_type,
			mcp_server_url, mcp_connection_type, status, visibility, metadata
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, 'custom',
			'https://mcp.example/sse', 'http', $7, $8, $9::jsonb)`,
		id, userID, workspaceID, agentID, identifier, "Connector "+identifier,
		status, visibility, metadataArg)
}

func insertConnectorToolRow(
	t *testing.T,
	id, connectorID, userID string,
	workspaceID *string,
	toolName, permission string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO user_connector_tools (
			id, user_connector_id, user_id, workspace_id, tool_name, crud_type, permission
		) VALUES ($1::uuid, $2::uuid, $3, $4, $5, 'read', $6)`,
		id, connectorID, userID, workspaceID, toolName, permission)
}

func insertManagedDevice(t *testing.T, userID, deviceID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1, $2, 'managed-cloud-device', $3, 'private')`,
		userID, deviceID, workspaceID)
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v\nquery: %s", err, query)
	}
	return count
}

func queryString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query string: %v\nquery: %s", err, query)
	}
	return value
}

func queryNullableString(t *testing.T, query string, args ...any) *string {
	t.Helper()
	var value *string
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query nullable string: %v\nquery: %s", err, query)
	}
	return value
}

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
