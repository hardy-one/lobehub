package app_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetDatabase(t *testing.T) {
	t.Helper()
	const query = `TRUNCATE TABLE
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
	res, err := testDB.ExecContext(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
	_ = res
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
		VALUES ($1, $2, $3, $4, $5)`, id, nullString(avatar), nullString(email), nullString(fullName), nullString(username))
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

func insertChatGroupAgent(t *testing.T, groupID, agentID, userID, workspaceID string) {
	t.Helper()
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, groupID, agentID, userID, workspaceID)
}

func newService() *app.ResourcePermissionService {
	return app.NewResourcePermissionService(testDB)
}

func resolveActor(t *testing.T, svc *app.ResourcePermissionService, userID, workspaceID string) app.ActorContext {
	t.Helper()
	ctx := testContext(t)
	actor, err := svc.ResolveActor(ctx, userID, workspaceID)
	if err != nil {
		t.Fatalf("ResolveActor(%s, %s): %v", userID, workspaceID, err)
	}
	return actor
}

func requireErrorKind(t *testing.T, err error, want app.ErrorKind) *app.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", want)
	}
	kind, ok := app.ErrorKindOf(err)
	if !ok {
		t.Fatalf("expected typed app error %s, got %T: %v", want, err, err)
	}
	if kind != want {
		t.Fatalf("error kind = %s, want %s (err: %v)", kind, want, err)
	}
	var appErr *app.Error
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *app.Error, got %T", err)
	}
	return appErr
}

type grantRow struct {
	AccessLevel string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CreatedBy   sql.NullString
	UserID      sql.NullString
	ID          string
}

func loadGrant(t *testing.T, workspaceID, resourceType, resourceID string, userID sql.NullString) (grantRow, bool) {
	t.Helper()
	var row grantRow
	var err error
	if userID.Valid {
		err = testDB.QueryRowContext(context.Background(), `SELECT id::text, access_level, created_at, updated_at, created_by, user_id
			FROM resource_permissions
			WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3 AND user_id = $4`,
			workspaceID, resourceType, resourceID, userID.String).
			Scan(&row.ID, &row.AccessLevel, &row.CreatedAt, &row.UpdatedAt, &row.CreatedBy, &row.UserID)
	} else {
		err = testDB.QueryRowContext(context.Background(), `SELECT id::text, access_level, created_at, updated_at, created_by, user_id
			FROM resource_permissions
			WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3 AND user_id IS NULL`,
			workspaceID, resourceType, resourceID).
			Scan(&row.ID, &row.AccessLevel, &row.CreatedAt, &row.UpdatedAt, &row.CreatedBy, &row.UserID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return grantRow{}, false
	}
	if err != nil {
		t.Fatalf("load grant: %v", err)
	}
	return row, true
}

func countGrants(t *testing.T, workspaceID, resourceType, resourceID string) int {
	t.Helper()
	var n int
	err := testDB.QueryRowContext(context.Background(), `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3`,
		workspaceID, resourceType, resourceID).Scan(&n)
	if err != nil {
		t.Fatalf("count grants: %v", err)
	}
	return n
}
