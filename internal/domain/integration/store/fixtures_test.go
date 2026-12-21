package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

const (
	wsOne     = "ws_integration_one"
	wsTwo     = "ws_integration_two"
	connector = "11111111-1111-1111-1111-111111111111"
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

func insertDeviceRow(t *testing.T, userID, deviceID string, workspaceID *string, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO devices (user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1, $2, 'machine-id', $3, $4)`,
		userID, deviceID, workspaceID, visibility)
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

func strPtr(value string) *string { return &value }

func insertSkillRow(t *testing.T, id, userID string, workspaceID, ownerAgentID *string, name, identifier, visibility string) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_skills (
			id, name, description, identifier, source, user_id, workspace_id,
			owner_agent_id, visibility
		) VALUES ($1, $2, $3, $4, 'user', $5, $6, $7, $8)`,
		id, name, name+" description", identifier, userID, workspaceID, ownerAgentID, visibility)
}
