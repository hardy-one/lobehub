package api_test

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	const query = `TRUNCATE TABLE
		resource_transfer_requests,
		user_favorites,
		push_tokens,
		notification_deliveries,
		notifications,
		oauth_handoffs,
		oidc_consents,
		oidc_grants,
		oidc_refresh_tokens,
		oidc_access_tokens,
		oidc_device_codes,
		oidc_authorization_codes,
		oidc_interactions,
		oidc_sessions,
		oidc_clients,
		api_keys,
		chat_groups_agents,
		agent_share_grants,
		agent_shares,
		document_shares,
		resource_permissions,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_permissions,
		rbac_roles,
		agents,
		agents_to_sessions,
		messages,
		topics,
		sessions,
		session_groups,
		chat_groups,
		documents,
		knowledge_bases,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`
	execSQL(t, query)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertUserProfile(t *testing.T, id, avatar, email, fullName, username string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id, avatar, email, full_name, username)
		VALUES ($1, $2, $3, $4, $5)`,
		id, nullString(avatar), nullString(email), nullString(fullName), nullString(username))
}

func insertWorkspace(t *testing.T, id, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, primaryOwnerID)
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID, role string, removed bool) {
	t.Helper()
	var deletedAt any
	if removed {
		deletedAt = time.Now().Add(-time.Hour)
	}
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role, deleted_at)
		VALUES ($1, $2, $3, $4)`, workspaceID, userID, role, deletedAt)
}

func insertAgent(t *testing.T, id, ownerID string, workspaceID sql.NullString, visibility string, deleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO agents
		(id, user_id, workspace_id, visibility, slug, virtual, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, NULL, false,
			CASE WHEN $5 THEN true ELSE NULL END,
			CASE WHEN $5 THEN now() ELSE NULL END)`,
		id, ownerID, workspaceID, visibility, deleted)
}

func insertDocument(t *testing.T, id, ownerID string, workspaceID sql.NullString, visibility string, deleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO documents
		(id, user_id, workspace_id, visibility, file_type, total_char_count, total_line_count, source_type, source, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, 'text/plain', 0, 0, 'file', 'test',
			CASE WHEN $5 THEN true ELSE NULL END,
			CASE WHEN $5 THEN now() ELSE NULL END)`,
		id, ownerID, workspaceID, visibility, deleted)
}

func countGrants(t *testing.T, workspaceID, resourceType, resourceID string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3`,
		workspaceID, resourceType, resourceID).Scan(&count); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	return count
}
