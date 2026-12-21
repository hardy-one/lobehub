package store_test

import (
	"context"
	"database/sql"
	"fmt"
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
		agent_share_grants,
		agent_shares,
		document_shares,
		resource_permissions,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_permissions,
		rbac_roles,
		agents,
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

func insertAgent(t *testing.T, id, ownerID string, workspaceID sql.NullString, visibility, slug string, virtual, deleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO agents
		(id, user_id, workspace_id, visibility, slug, virtual, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6,
			CASE WHEN $7 THEN true ELSE NULL END,
			CASE WHEN $7 THEN now() ELSE NULL END)`,
		id, ownerID, workspaceID, visibility, nullString(slug), virtual, deleted)
}

func insertAgentGroup(t *testing.T, id, ownerID string, workspaceID sql.NullString, visibility string, deleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO chat_groups
		(id, user_id, workspace_id, visibility, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4,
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

func insertKnowledgeBase(t *testing.T, id, ownerID string, workspaceID sql.NullString, visibility string, deleted bool) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility, is_deleted, deleted_at)
		VALUES ($1, $1, $2, $3, $4,
			CASE WHEN $5 THEN true ELSE NULL END,
			CASE WHEN $5 THEN now() ELSE NULL END)`,
		id, ownerID, workspaceID, visibility, deleted)
}

func insertResourcePermission(t *testing.T, workspaceID, resourceType, resourceID, accessLevel string, userID sql.NullString) {
	t.Helper()
	execSQL(t, `INSERT INTO resource_permissions
		(resource_type, resource_id, workspace_id, access_level, user_id)
		VALUES ($1, $2, $3, $4, $5)`,
		resourceType, resourceID, workspaceID, accessLevel, userID)
}

func insertRBACRole(t *testing.T, id string, active bool, workspaceID sql.NullString) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_roles (id, name, display_name, is_active, workspace_id)
		VALUES ($1, $1, $1, $2, $3)`, id, active, workspaceID)
}

func insertRBACPermission(t *testing.T, id, code string, active bool) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_permissions (id, code, name, category, is_active)
		VALUES ($1, $2, $2, 'test', $3)`, id, code, active)
}

func linkRolePermission(t *testing.T, roleID, permissionID string) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_role_permissions (role_id, permission_id) VALUES ($1, $2)`,
		roleID, permissionID)
}

func assignUserRole(t *testing.T, userID, roleID string, workspaceID sql.NullString, expiresAt sql.NullTime) {
	t.Helper()
	execSQL(t, `INSERT INTO rbac_user_roles (user_id, role_id, workspace_id, expires_at)
		VALUES ($1, $2, $3, $4)`, userID, roleID, workspaceID, expiresAt)
}

func insertAgentShare(t *testing.T, agentID, visibility, slug string) string {
	t.Helper()
	var shareConfig any
	if slug != "" {
		shareConfig = fmt.Sprintf(`{"slug":%q}`, slug)
	}
	var id string
	err := testDB.QueryRowContext(context.Background(), `INSERT INTO agent_shares (agent_id, visibility, share_config)
		VALUES ($1, $2, $3::jsonb) RETURNING id::text`, agentID, visibility, shareConfig).Scan(&id)
	if err != nil {
		t.Fatalf("insert agent share: %v", err)
	}
	return id
}

func insertAgentShareGrant(t *testing.T, shareID, userID string, revoked bool) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_share_grants (share_id, user_id, source, revoked_at)
		VALUES ($1::uuid, $2, '{"type":"card"}'::jsonb, CASE WHEN $3 THEN now() ELSE NULL END)`,
		shareID, userID, revoked)
}

func insertDocumentShare(t *testing.T, documentID, userID, workspaceID, visibility, permission string) string {
	t.Helper()
	var id string
	err := testDB.QueryRowContext(context.Background(), `INSERT INTO document_shares
		(document_id, user_id, workspace_id, visibility, permission)
		VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
		documentID, userID, nullString(workspaceID), visibility, permission).Scan(&id)
	if err != nil {
		t.Fatalf("insert document share: %v", err)
	}
	return id
}
