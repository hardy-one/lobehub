package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"
)

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		documents,
		files,
		knowledge_bases,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec fixture query: %v\nquery: %s\nargs: %#v", err, query, args)
	}
}

func ptr(value string) *string {
	return &value
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func nullStringPtr(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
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

func insertKnowledgeBase(t *testing.T, id, ownerID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id)
		VALUES ($1, $1, $2, $3)`, id, ownerID, nullStringPtr(workspaceID))
}

func jsonbArg(t *testing.T, value any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal jsonb fixture: %v", err)
	}
	return string(encoded)
}

func insertFile(t *testing.T, id, ownerID string, metadata any) {
	t.Helper()
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url, metadata)
		VALUES ($1, $2, 'text/plain', $1, 0, 'https://example.test/' || $1, $3)`,
		id, ownerID, jsonbArg(t, metadata))
}

type documentFixture struct {
	ID              string
	UserID          string
	WorkspaceID     *string
	Visibility      string
	FileType        string
	Title           string
	Filename        string
	ParentID        string
	FileID          string
	KnowledgeBaseID string
	Metadata        any
	IsDeleted       *bool
	DeletedAt       *time.Time
}

func insertDocument(t *testing.T, fixture documentFixture) {
	t.Helper()
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	fileType := fixture.FileType
	if fileType == "" {
		fileType = "text/plain"
	}

	deletedAt := sql.NullTime{}
	if fixture.DeletedAt != nil {
		deletedAt = sql.NullTime{Time: *fixture.DeletedAt, Valid: true}
	}
	isDeleted := sql.NullBool{}
	if fixture.IsDeleted != nil {
		isDeleted = sql.NullBool{Bool: *fixture.IsDeleted, Valid: true}
	}

	execSQL(t, `INSERT INTO documents
		(id, user_id, workspace_id, visibility, file_type, title, filename,
		 parent_id, file_id, knowledge_base_id, metadata,
		 total_char_count, total_line_count, source_type, source,
		 is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 0, 0, 'api', 'test', $12, $13)`,
		fixture.ID,
		fixture.UserID,
		nullStringPtr(fixture.WorkspaceID),
		visibility,
		fileType,
		nullString(fixture.Title),
		nullString(fixture.Filename),
		nullString(fixture.ParentID),
		nullString(fixture.FileID),
		nullString(fixture.KnowledgeBaseID),
		jsonbArg(t, fixture.Metadata),
		isDeleted,
		deletedAt,
	)
}

func setDocumentParent(t *testing.T, documentID, parentID string) {
	t.Helper()
	execSQL(t, `UPDATE documents SET parent_id = $2 WHERE id = $1`,
		documentID, nullString(parentID))
}

func boolPtr(value bool) *bool {
	return &value
}
