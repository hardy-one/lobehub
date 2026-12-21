package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func resetTaskTestTables(t *testing.T) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		DELETE FROM task_labels;
		DELETE FROM documents;
		DELETE FROM topics;`); err != nil {
		t.Fatalf("reset task fixture tables: %v", err)
	}
	resetWorkspaceTables(t)
}

// seedTaskProject inserts a project row. An empty workspaceID creates a
// personal project; an empty identifier leaves projects.identifier NULL.
func seedTaskProject(
	t *testing.T,
	id string,
	workspaceID string,
	userID string,
	visibility string,
	identifier string,
) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO projects (id, name, user_id, workspace_id, visibility, identifier)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, NULLIF($6, ''))`,
		id, "Project "+id, userID, workspaceID, visibility, identifier,
	); err != nil {
		t.Fatalf("seed project %s: %v", id, err)
	}
}

func addTaskProjectMember(t *testing.T, projectID, workspaceID, userID, role string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, $2, $3, $4)`,
		projectID, workspaceID, userID, role,
	); err != nil {
		t.Fatalf("seed project member (%s, %s): %v", projectID, userID, err)
	}
}

func seedTaskDocument(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO documents (
			id, file_type, total_char_count, total_line_count, source_type,
			source, user_id, workspace_id, visibility
		) VALUES ($1, 'markdown', 0, 0, 'agent', 'agent', $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility,
	); err != nil {
		t.Fatalf("seed document %s: %v", id, err)
	}
}

func seedTaskTopic(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO topics (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility,
	); err != nil {
		t.Fatalf("seed topic %s: %v", id, err)
	}
}

func mustCreateTask(
	t *testing.T,
	tasks *store.TaskStore,
	input store.CreateTaskInput,
) *store.TaskRecord {
	t.Helper()
	rec, err := tasks.Create(context.Background(), input)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return rec
}

func stringPtr(value string) *string {
	return &value
}

func int32Ptr(value int32) *int32 {
	return &value
}

func advancingClock(start time.Time) func() time.Time {
	current := start
	return func() time.Time {
		current = current.Add(time.Second)
		return current
	}
}
