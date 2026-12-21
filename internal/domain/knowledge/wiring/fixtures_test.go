package wiring_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

const validEditorJSON = `{"root":{"type":"root","children":[{"type":"paragraph","text":"x"}]}}`

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		fts_search_sync_outbox,
		document_histories,
		work_versions,
		works,
		agent_operations,
		topics,
		agent_documents,
		embeddings,
		document_chunks,
		file_chunks,
		chunks,
		knowledge_base_files,
		documents,
		files,
		async_tasks,
		knowledge_bases,
		agents,
		workspaces,
		resource_permissions,
		rbac_user_roles,
		rbac_role_permissions,
		rbac_roles,
		rbac_permissions,
		workspace_members,
		user_settings,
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
	valueCopy := value
	return &valueCopy
}

func boolPtr(value bool) *bool {
	valueCopy := value
	return &valueCopy
}

func jsonArg(t *testing.T, value any) any {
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

func nullableStringArg(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func insertUser(t *testing.T, id string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id) VALUES ($1)`, id)
}

func insertWorkspace(t *testing.T, id, primaryOwnerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, $2, $3, $4)`, id, id, id, primaryOwnerID)
}

type knowledgeBaseFixture struct {
	ID          string
	Name        string
	UserID      string
	WorkspaceID string
	Visibility  string
	IsDeleted   *bool
}

func insertKnowledgeBase(t *testing.T, fixture knowledgeBaseFixture) {
	t.Helper()
	name := fixture.Name
	if name == "" {
		name = fixture.ID
	}
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	var isDeleted any
	if fixture.IsDeleted != nil {
		isDeleted = *fixture.IsDeleted
	}
	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, user_id, workspace_id, visibility, is_deleted)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		fixture.ID,
		name,
		fixture.UserID,
		nullableStringArg(fixture.WorkspaceID),
		visibility,
		isDeleted,
	)
}

type documentFixture struct {
	ID              string
	UserID          string
	WorkspaceID     string
	KnowledgeBaseID string
	ParentID        string
	FileID          string
	FileType        string
	Title           string
	Filename        string
	Content         *string
	Slug            string
	Visibility      string
	Source          string
	SourceType      string
	TotalCharCount  int
	TotalLineCount  int
	Metadata        map[string]any
	EditorData      any
	IsDeleted       *bool
}

func insertDocument(t *testing.T, fixture documentFixture) {
	t.Helper()
	fileType := fixture.FileType
	if fileType == "" {
		fileType = core.CustomDocumentFileType
	}
	filename := fixture.Filename
	if filename == "" {
		filename = fixture.Title
	}
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	source := fixture.Source
	if source == "" {
		source = "document"
	}
	sourceType := fixture.SourceType
	if sourceType == "" {
		sourceType = "api"
	}

	var content any
	if fixture.Content != nil {
		content = *fixture.Content
	}
	var isDeleted any
	if fixture.IsDeleted != nil {
		isDeleted = *fixture.IsDeleted
	}

	execSQL(t, `INSERT INTO documents (
		id, user_id, workspace_id, knowledge_base_id, parent_id, file_id,
		file_type, title, filename, content, slug, visibility, source,
		source_type, total_char_count, total_line_count, metadata,
		editor_data, is_deleted
	) VALUES (
		$1, $2, $3, $4, $5, $6,
		$7, $8, $9, $10, $11, $12, $13,
		$14, $15, $16, $17,
		$18, $19
	)`,
		fixture.ID,
		fixture.UserID,
		nullableStringArg(fixture.WorkspaceID),
		nullableStringArg(fixture.KnowledgeBaseID),
		nullableStringArg(fixture.ParentID),
		nullableStringArg(fixture.FileID),
		fileType,
		nullableStringArg(fixture.Title),
		nullableStringArg(filename),
		content,
		nullableStringArg(fixture.Slug),
		visibility,
		source,
		sourceType,
		fixture.TotalCharCount,
		fixture.TotalLineCount,
		jsonArg(t, fixture.Metadata),
		jsonArg(t, fixture.EditorData),
		isDeleted,
	)
}

func insertFolder(
	t *testing.T,
	id string,
	userID string,
	workspaceID string,
	knowledgeBaseID string,
	parentID string,
	visibility string,
	slug string,
) {
	t.Helper()
	insertDocument(t, documentFixture{
		ID:              id,
		UserID:          userID,
		WorkspaceID:     workspaceID,
		KnowledgeBaseID: knowledgeBaseID,
		ParentID:        parentID,
		FileType:        core.CustomFolderFileType,
		Title:           id,
		Slug:            slug,
		Visibility:      visibility,
	})
}

type documentRow struct {
	ID              string
	Title           sql.NullString
	Filename        sql.NullString
	Content         sql.NullString
	EditorData      []byte
	Metadata        []byte
	FileType        string
	TotalCharCount  int
	TotalLineCount  int
	Source          string
	SourceType      string
	FileID          sql.NullString
	KnowledgeBaseID sql.NullString
	ParentID        sql.NullString
	UserID          string
	WorkspaceID     sql.NullString
	Visibility      string
	Slug            sql.NullString
	IsDeleted       sql.NullBool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func loadDocumentRow(t *testing.T, id string) *documentRow {
	t.Helper()
	var row documentRow
	err := testDB.QueryRowContext(context.Background(), `SELECT
		id, title, filename, content, editor_data, metadata, file_type,
		total_char_count, total_line_count, source, source_type, file_id,
		knowledge_base_id, parent_id, user_id, workspace_id, visibility,
		slug, is_deleted, created_at, updated_at
		FROM documents WHERE id = $1`, id).Scan(
		&row.ID,
		&row.Title,
		&row.Filename,
		&row.Content,
		&row.EditorData,
		&row.Metadata,
		&row.FileType,
		&row.TotalCharCount,
		&row.TotalLineCount,
		&row.Source,
		&row.SourceType,
		&row.FileID,
		&row.KnowledgeBaseID,
		&row.ParentID,
		&row.UserID,
		&row.WorkspaceID,
		&row.Visibility,
		&row.Slug,
		&row.IsDeleted,
		&row.CreatedAt,
		&row.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatalf("load document row %q: %v", id, err)
	}
	return &row
}

func countDocuments(t *testing.T) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM documents`).Scan(&count); err != nil {
		t.Fatalf("count documents: %v", err)
	}
	return count
}

func requireStringValue(t *testing.T, value sql.NullString, want string) {
	t.Helper()
	if !value.Valid || value.String != want {
		t.Fatalf("string value = %#v, want %q", value, want)
	}
}

func requireNullString(t *testing.T, value sql.NullString) {
	t.Helper()
	if value.Valid {
		t.Fatalf("string value = %#v, want NULL", value)
	}
}

func decodeJSONObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode jsonb %q: %v", raw, err)
	}
	return value
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireAppErrorKind(
	t *testing.T,
	err error,
	kind app.ErrorKind,
	message string,
) *app.Error {
	t.Helper()
	appErr, ok := app.AsError(err)
	if !ok {
		t.Fatalf("error = %v (%T), want *app.Error", err, err)
	}
	if appErr.Kind() != kind {
		t.Fatalf("error kind = %q, want %q (message %q)", appErr.Kind(), kind, appErr.Message())
	}
	if message != "" && appErr.Message() != message {
		t.Fatalf("error message = %q, want %q", appErr.Message(), message)
	}
	return appErr
}

func newWriteContext(
	actor app.Actor,
	knowledgeBaseAccess app.KnowledgeBaseAccess,
	resourcePermissions app.ResourcePermissionWriter,
) *app.DocumentWriteContext {
	return &app.DocumentWriteContext{
		Actor:               actor,
		Documents:           wiring.NewDocumentLookup(testDB, actor),
		DocumentWriter:      wiring.NewDocumentWriter(testDB, actor),
		RoomWriter:          wiring.NewRoomWriter(testDB, actor),
		KnowledgeBaseAccess: knowledgeBaseAccess,
		ResourceMeta:        wiring.NewResourceMetaReader(testDB, actor),
		ResourcePermissions: resourcePermissions,
	}
}

type fakeKnowledgeBaseAccess struct {
	browsableCalls  []string
	restrictedCalls [][]string
	browsableErr    error
	restrictedErr   error
}

func (f *fakeKnowledgeBaseAccess) AssertKnowledgeBaseBrowsable(
	_ context.Context,
	_ app.Actor,
	knowledgeBaseID string,
) error {
	f.browsableCalls = append(f.browsableCalls, knowledgeBaseID)
	return f.browsableErr
}

func (f *fakeKnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBase(
	_ context.Context,
	_ app.Actor,
	ids []string,
) error {
	f.restrictedCalls = append(f.restrictedCalls, append([]string(nil), ids...))
	return f.restrictedErr
}

type fakeResourcePermissionWriter struct {
	calls []app.SetAccessLevelParams
}

func (f *fakeResourcePermissionWriter) SetAccessLevel(
	_ context.Context,
	params app.SetAccessLevelParams,
) error {
	f.calls = append(f.calls, params)
	return nil
}
