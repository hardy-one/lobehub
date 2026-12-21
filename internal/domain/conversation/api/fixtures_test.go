package api_test

import (
	"context"
	"database/sql"
	"testing"

	"connectrpc.com/connect"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE users, workspaces RESTART IDENTITY CASCADE`)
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

func insertWorkspace(t *testing.T, id, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, $4)`,
		id, id, id, primaryOwnerID)
}

func insertWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertSession(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO sessions (id, slug, title, user_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5)`, id, id, id, userID, ws)
}

func insertAgent(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, id, id, userID, ws, visibility)
}

func insertChatGroup(t *testing.T, id, userID string, workspaceID *string, visibility string) {
	t.Helper()
	if visibility == "" {
		visibility = "public"
	}
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO chat_groups (id, title, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`, id, id, userID, ws, visibility)
}

const testProjectDirectoryID = "11111111-1111-4111-8111-111111111111"

func insertProject(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, $4, $5, 'public')`, id, id, id, userID, ws)
}

func insertProjectDirectory(t *testing.T, id, projectID string, workspaceID *string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO project_working_directories (id, project_id, workspace_id, path, name)
		VALUES ($1::text::uuid, $2, $3, $4, $5)`, id, projectID, ws, "/tmp/"+id, id)
}

func countTopics(t *testing.T, where string, args ...any) int {
	t.Helper()
	query := "SELECT count(*) FROM topics"
	if where != "" {
		query += " WHERE " + where
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count topics: %v", err)
	}
	return count
}

func queryTopicDeleted(t *testing.T, id string) (deletedAt sql.NullTime, isDeleted sql.NullBool) {
	t.Helper()
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT deleted_at, is_deleted FROM topics WHERE id = $1`, id,
	).Scan(&deletedAt, &isDeleted); err != nil {
		t.Fatalf("query topic deleted columns: %v", err)
	}
	return deletedAt, isDeleted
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
