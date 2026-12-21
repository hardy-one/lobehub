package api_test

import (
	"context"
	"database/sql"
	"testing"

	"connectrpc.com/connect"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	const query = `TRUNCATE TABLE
		project_completion_reviews,
		project_agents,
		project_chat_groups,
		acceptance_reviews,
		project_sites,
		verify_runs,
		acceptances,
		chat_groups,
		project_knowledge_bases,
		project_works,
		work_versions,
		works,
		knowledge_bases,
		messages,
		threads,
		topics,
		project_environments,
		project_working_directories,
		project_members,
		environment_instances,
		environments,
		projects,
		agents,
		workspace_team_members,
		workspace_teams,
		workspace_user_settings,
		workspace_invitations,
		workspace_members,
		workspace_audit_logs,
		tasks,
		resource_permissions,
		devices,
		agent_history_jobs,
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

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertUserWithEmail(t *testing.T, id, email string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id, email) VALUES ($1, $2)`, id, email)
}

func insertWorkspace(t *testing.T, id, slug, name, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, slug, name, primaryOwnerID)
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func countRows(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	query := "SELECT count(*) FROM " + table
	if where != "" {
		query += " WHERE " + where
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func queryMembership(t *testing.T, workspaceID, userID string) (role string, deletedAt sql.NullTime, config string) {
	t.Helper()
	err := testDB.QueryRowContext(context.Background(), `
		SELECT role, deleted_at, config::text
		FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID, userID,
	).Scan(&role, &deletedAt, &config)
	if err != nil {
		t.Fatalf("query membership (%s, %s): %v", workspaceID, userID, err)
	}
	return role, deletedAt, config
}

func withRequestHeaders(headers map[string]string) connect.ClientOption {
	return connect.WithInterceptors(headerInterceptor(headers))
}

func headerInterceptor(headers map[string]string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			for key, value := range headers {
				req.Header().Set(key, value)
			}
			return next(ctx, req)
		}
	}
}
