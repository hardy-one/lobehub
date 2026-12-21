package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func resetWorkspaceTables(t *testing.T) {
	t.Helper()
	_, err := testDB.ExecContext(context.Background(), `
		DELETE FROM project_completion_reviews;
		DELETE FROM project_agents;
		DELETE FROM project_chat_groups;
		DELETE FROM acceptance_reviews;
		DELETE FROM project_sites;
		DELETE FROM verify_runs;
		DELETE FROM acceptances;
		DELETE FROM chat_groups;
		DELETE FROM project_knowledge_bases;
		DELETE FROM project_works;
		DELETE FROM work_versions;
		DELETE FROM works;
		DELETE FROM knowledge_bases;
		DELETE FROM project_environments;
		DELETE FROM project_working_directories;
		DELETE FROM project_members;
		DELETE FROM environment_instances;
		DELETE FROM environments;
		DELETE FROM projects;
		DELETE FROM agents;
		DELETE FROM workspace_team_members;
		DELETE FROM workspace_teams;
		DELETE FROM workspace_user_settings;
		DELETE FROM workspace_invitations;
		DELETE FROM workspace_members;
		DELETE FROM workspaces;
		DELETE FROM workspace_audit_logs;
		DELETE FROM tasks;
		DELETE FROM resource_permissions;
		DELETE FROM devices;
		DELETE FROM agent_history_jobs;
		DELETE FROM users;`)
	if err != nil {
		t.Fatalf("reset workspace tables: %v", err)
	}
}

func mustInsertUser(t *testing.T, id string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(),
		`INSERT INTO users (id) VALUES ($1)`, id); err != nil {
		t.Fatalf("insert user %s: %v", id, err)
	}
}

func mustInsertUserWithEmail(t *testing.T, id, email string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(),
		`INSERT INTO users (id, email) VALUES ($1, $2)`, id, email); err != nil {
		t.Fatalf("insert user %s with email: %v", id, err)
	}
}

// seedWorkspace inserts a workspace and its primary-owner membership without
// the default team that WorkspaceStore.Create seeds, keeping team-store tests
// deterministic.
func seedWorkspace(t *testing.T, id, ownerID, name, slug string, at time.Time) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspaces (
			id, slug, name, primary_owner_id, settings, created_at, updated_at
		) VALUES ($1, $2, $3, $4, '{}'::jsonb, $5, $5)`,
		id, slug, name, ownerID, at,
	); err != nil {
		t.Fatalf("seed workspace %s: %v", id, err)
	}
	seedMember(t, id, ownerID, "owner", at)
}

func seedMember(t *testing.T, workspaceID, userID, role string, at time.Time) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_members (
			workspace_id, user_id, role, joined_at, updated_at, config
		) VALUES ($1, $2, $3, $4, $4, '{}'::jsonb)`,
		workspaceID, userID, role, at,
	); err != nil {
		t.Fatalf("seed member (%s, %s): %v", workspaceID, userID, err)
	}
}

func fixedClock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}

func mustCreateWorkspace(
	t *testing.T,
	ownerID string,
	id string,
	name string,
	slug string,
	at time.Time,
) *store.WorkspaceRecord {
	t.Helper()
	record, err := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(at),
	}).Create(context.Background(), store.CreateWorkspaceInput{
		ID:   id,
		Name: name,
		Slug: slug,
	})
	if err != nil {
		t.Fatalf("create workspace %s: %v", slug, err)
	}
	return record
}

func queryMembership(t *testing.T, workspaceID, userID string) (role string, deletedAt sql.NullTime, config string) {
	t.Helper()
	err := testDB.QueryRowContext(context.Background(), `
		SELECT role, deleted_at, config::text
		FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID,
		userID,
	).Scan(&role, &deletedAt, &config)
	if err != nil {
		t.Fatalf("query membership (%s, %s): %v", workspaceID, userID, err)
	}
	return role, deletedAt, config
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
