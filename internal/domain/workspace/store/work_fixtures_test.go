package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func resetWorkTestTables(t *testing.T) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), `
		DELETE FROM project_knowledge_bases;
		DELETE FROM project_works;
		DELETE FROM work_versions;
		DELETE FROM works;
		DELETE FROM knowledge_bases;
		DELETE FROM messages;
		DELETE FROM threads;
		DELETE FROM topics;`); err != nil {
		t.Fatalf("reset work fixture tables: %v", err)
	}
	resetWorkspaceTables(t)
}

func seedWorkProject(
	t *testing.T,
	id string,
	workspaceID string,
	userID string,
	visibility string,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO projects (id, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5)`,
		id, "Work Project "+id, userID, workspaceID, visibility,
	)
}

func seedWorkKnowledgeBase(
	t *testing.T,
	id string,
	workspaceID string,
	userID string,
	visibility string,
	kbType *string,
	trashed bool,
) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO knowledge_bases (
			id, name, user_id, workspace_id, visibility, type, is_deleted
		) VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7)`,
		id, "KB "+id, userID, workspaceID, visibility, nullablePtr(kbType), trashed,
	)
}

func seedWorkTopic(t *testing.T, id, workspaceID, userID string) {
	t.Helper()
	mustExecProjectSQL(t, `
		INSERT INTO topics (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), 'public')`,
		id, userID, workspaceID,
	)
}

func seedWorkDocument(t *testing.T, id, workspaceID, userID string) {
	t.Helper()
	_, err := testDB.ExecContext(context.Background(), `
		INSERT INTO documents (
			id, file_type, total_char_count, total_line_count, source_type,
			source, user_id, workspace_id, visibility
		) VALUES ($1, 'markdown', 0, 0, 'agent', 'agent', $2, NULLIF($3, ''), 'public')
		ON CONFLICT (id) DO NOTHING`,
		id, userID, workspaceID,
	)
	if err != nil {
		t.Fatalf("seed work document %s: %v", id, err)
	}
}

func mustCreateWork(
	t *testing.T,
	works *store.WorkStore,
	input store.CreateWorkInput,
) *store.WorkRecord {
	t.Helper()
	record, err := works.Create(context.Background(), input)
	if err != nil {
		t.Fatalf("create work: %v", err)
	}
	return record
}

func mustCreateWorkVersion(
	t *testing.T,
	works *store.WorkStore,
	input store.CreateWorkVersionInput,
) *store.CreateWorkVersionResult {
	t.Helper()
	result, err := works.CreateVersion(context.Background(), input)
	if err != nil {
		t.Fatalf("create work version: %v", err)
	}
	return result
}

func workBaseInput(resourceID string) store.CreateWorkInput {
	return store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr(resourceID),
		Title:          stringPtr("Base " + resourceID),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
		Visibility:     "public",
	}
}
