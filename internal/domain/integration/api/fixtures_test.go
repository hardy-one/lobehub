package api_test

import (
	"context"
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
		agent_inbox_messages,
		messenger_account_links,
		messenger_installations,
		system_bot_providers,
		agent_bot_providers,
		agent_accounts,
		device_exec_grants,
		devices,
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

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }
