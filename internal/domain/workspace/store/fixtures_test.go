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
		DELETE FROM workspace_team_members;
		DELETE FROM workspace_teams;
		DELETE FROM workspace_members;
		DELETE FROM workspaces;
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
