package api_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

const (
	wsOne       = "ws_agent_api_one"
	wsTwo       = "ws_agent_api_two"
	missingUUID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		agent_accounts,
		agent_label_assignments,
		agent_labels,
		agent_share_grants,
		agent_shares,
		agent_documents,
		documents,
		agents,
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

func insertRawAgent(t *testing.T, id, userID string, workspaceID *string, visibility, slug string, virtual bool) {
	t.Helper()
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual, title)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, userID, workspaceID, visibility, slug, virtual, "Raw "+id)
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
