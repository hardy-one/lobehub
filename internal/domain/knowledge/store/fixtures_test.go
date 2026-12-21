package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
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
		fts_search_sync_outbox,
		custom_emojis,
		file_uploads,
		async_tasks,
		unstructured_chunks,
		embeddings,
		document_chunks,
		file_chunks,
		chunks,
		agent_documents,
		knowledge_base_files,
		documents,
		files,
		global_files,
		knowledge_bases,
		agents,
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

func insertAgent(t *testing.T, id, ownerID string) {
	t.Helper()
	execSQL(t, `INSERT INTO agents (id, user_id, title, slug) VALUES ($1, $2, $3, $4)`,
		id, ownerID, id, id)
}

func insertAgentDocument(
	t *testing.T,
	agentID string,
	documentID string,
	ownerID string,
	createdAt time.Time,
) {
	t.Helper()
	execSQL(t, `INSERT INTO agent_documents
		(user_id, agent_id, document_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`,
		ownerID, agentID, documentID, createdAt)
}

func insertKnowledgeBase(t *testing.T, id, ownerID string, workspaceID *string) {
	t.Helper()
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID:          id,
		UserID:      ownerID,
		WorkspaceID: workspaceID,
	})
}

type knowledgeBaseFixture struct {
	ID          string
	Name        string
	Description string
	Avatar      string
	Type        string
	UserID      string
	ClientID    string
	IsPublic    *bool
	Settings    any
	WorkspaceID *string
	Visibility  string
	IsDeleted   *bool
	DeletedAt   *time.Time
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
	AccessedAt  *time.Time
}

func insertKnowledgeBaseRow(t *testing.T, fixture knowledgeBaseFixture) {
	t.Helper()
	name := fixture.Name
	if name == "" {
		name = fixture.ID
	}
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	isPublic := sql.NullBool{}
	if fixture.IsPublic != nil {
		isPublic = sql.NullBool{Bool: *fixture.IsPublic, Valid: true}
	}
	isDeleted := sql.NullBool{}
	if fixture.IsDeleted != nil {
		isDeleted = sql.NullBool{Bool: *fixture.IsDeleted, Valid: true}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	createdAt := now
	if fixture.CreatedAt != nil {
		createdAt = *fixture.CreatedAt
	}
	updatedAt := createdAt
	if fixture.UpdatedAt != nil {
		updatedAt = *fixture.UpdatedAt
	}
	accessedAt := createdAt
	if fixture.AccessedAt != nil {
		accessedAt = *fixture.AccessedAt
	}

	execSQL(t, `INSERT INTO knowledge_bases
		(id, name, description, avatar, type, user_id, client_id, is_public, settings,
		 workspace_id, visibility, is_deleted, deleted_at, accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		fixture.ID,
		name,
		nullString(fixture.Description),
		nullString(fixture.Avatar),
		nullString(fixture.Type),
		fixture.UserID,
		nullString(fixture.ClientID),
		isPublic,
		jsonbArg(t, fixture.Settings),
		nullStringPtr(fixture.WorkspaceID),
		visibility,
		isDeleted,
		nullTime(fixture.DeletedAt),
		accessedAt,
		createdAt,
		updatedAt,
	)
}

func insertKnowledgeBaseFile(
	t *testing.T,
	knowledgeBaseID string,
	fileID string,
	ownerID string,
	workspaceID *string,
) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_base_files
		(knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		knowledgeBaseID, fileID, ownerID, nullStringPtr(workspaceID))
}

type fileFixture struct {
	ID              string
	UserID          string
	WorkspaceID     *string
	FileType        string
	Name            string
	Size            int
	URL             string
	Metadata        any
	Visibility      string
	FileHash        string
	ChunkTaskID     string
	EmbeddingTaskID string
	ClientID        string
	Source          string
	ParentID        string
	AccessedAt      *time.Time
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
	IsDeleted       *bool
	DeletedAt       *time.Time
}

func insertFileRow(t *testing.T, fixture fileFixture) {
	t.Helper()
	fileType := fixture.FileType
	if fileType == "" {
		fileType = "application/pdf"
	}
	name := fixture.Name
	if name == "" {
		name = fixture.ID
	}
	url := fixture.URL
	if url == "" {
		url = "https://example.test/" + fixture.ID
	}
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	isDeleted := sql.NullBool{}
	if fixture.IsDeleted != nil {
		isDeleted = sql.NullBool{Bool: *fixture.IsDeleted, Valid: true}
	}

	execSQL(t, `INSERT INTO files
		(id, user_id, file_type, name, size, url, metadata,
		 created_at, updated_at, file_hash, chunk_task_id, embedding_task_id,
		 accessed_at, client_id, source, parent_id, workspace_id, visibility,
		 deleted_at, is_deleted)
		VALUES ($1, $2, $3, $4, $5, $6, $7,
		 COALESCE($8::timestamptz, now()), COALESCE($9::timestamptz, now()),
		 $10, $11::uuid, $12::uuid,
		 COALESCE($13::timestamptz, now()), $14, $15, $16, $17, $18,
		 $19, $20)`,
		fixture.ID,
		fixture.UserID,
		fileType,
		name,
		fixture.Size,
		url,
		jsonbArg(t, fixture.Metadata),
		nullableTimestamp(fixture.CreatedAt),
		nullableTimestamp(fixture.UpdatedAt),
		nullString(fixture.FileHash),
		nullString(fixture.ChunkTaskID),
		nullString(fixture.EmbeddingTaskID),
		nullableTimestamp(fixture.AccessedAt),
		nullString(fixture.ClientID),
		nullString(fixture.Source),
		nullString(fixture.ParentID),
		nullStringPtr(fixture.WorkspaceID),
		visibility,
		nullTime(fixture.DeletedAt),
		isDeleted,
	)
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
	ID               string
	UserID           string
	WorkspaceID      *string
	Visibility       string
	FileType         string
	Title            string
	Description      string
	Content          *string
	Filename         string
	ParentID         string
	FileID           string
	KnowledgeBaseID  string
	Slug             string
	Source           string
	SourceType       string
	ClientID         string
	CreatedByAgentID string
	Metadata         any
	EditorData       any
	Pages            any
	TotalCharCount   int
	TotalLineCount   int
	IsDeleted        *bool
	DeletedAt        *time.Time
	AccessedAt       *time.Time
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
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
	source := fixture.Source
	if source == "" {
		source = "test"
	}
	sourceType := fixture.SourceType
	if sourceType == "" {
		sourceType = "api"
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
		 description, content, parent_id, file_id, knowledge_base_id, slug, source_type, source,
		 client_id, created_by_agent_id, metadata, editor_data, pages,
		 total_char_count, total_line_count, is_deleted, deleted_at,
		 accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7,
		 $8, $9, $10, $11, $12, $13, $14, $15,
		 $16, $17, $18, $19, $20,
		 $21, $22, $23, $24,
		 COALESCE($25::timestamptz, now()), COALESCE($26::timestamptz, now()),
		 COALESCE($27::timestamptz, now()))`,
		fixture.ID,
		fixture.UserID,
		nullStringPtr(fixture.WorkspaceID),
		visibility,
		fileType,
		nullString(fixture.Title),
		nullString(fixture.Filename),
		nullString(fixture.Description),
		nullStringPtr(fixture.Content),
		nullString(fixture.ParentID),
		nullString(fixture.FileID),
		nullString(fixture.KnowledgeBaseID),
		nullString(fixture.Slug),
		sourceType,
		source,
		nullString(fixture.ClientID),
		nullString(fixture.CreatedByAgentID),
		jsonbArg(t, fixture.Metadata),
		jsonbArg(t, fixture.EditorData),
		jsonbArg(t, fixture.Pages),
		fixture.TotalCharCount,
		fixture.TotalLineCount,
		isDeleted,
		deletedAt,
		nullableTimestamp(fixture.AccessedAt),
		nullableTimestamp(fixture.CreatedAt),
		nullableTimestamp(fixture.UpdatedAt),
	)
}

func nullableTimestamp(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

func setDocumentParent(t *testing.T, documentID, parentID string) {
	t.Helper()
	execSQL(t, `UPDATE documents SET parent_id = $2 WHERE id = $1`,
		documentID, nullString(parentID))
}

func boolPtr(value bool) *bool {
	return &value
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

func existsInDB(t *testing.T, id string) bool {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM documents WHERE id = $1`, id).Scan(&count); err != nil {
		t.Fatalf("check document %q existence: %v", id, err)
	}
	return count > 0
}

func queryDocumentDirect(t *testing.T, ctx context.Context, id string) *store.DocumentRecord {
	t.Helper()
	const query = `SELECT id, knowledge_base_id, parent_id, file_id, file_type, user_id,
		workspace_id, visibility, title, filename, description, slug, source, source_type,
		client_id, created_by_agent_id, metadata, total_char_count, total_line_count,
		is_deleted, deleted_at, accessed_at, created_at, updated_at,
		content, editor_data, pages
		FROM documents WHERE id = $1`
	var (
		rec                                             store.DocumentRecord
		kb, parent, file, ws, vis, title, filename      sql.NullString
		desc, slug, source, sourceType, clientID, agent sql.NullString
		metaRaw, editorRaw, pagesRaw                    []byte
		isDeleted                                       sql.NullBool
		deletedAt                                       sql.NullTime
		content                                         sql.NullString
		accessedAt, createdAt, updatedAt                time.Time
	)
	err := testDB.QueryRowContext(ctx, query, id).Scan(
		&rec.ID, &kb, &parent, &file, &rec.FileType, &rec.UserID, &ws,
		&vis, &title, &filename, &desc, &slug, &source, &sourceType,
		&clientID, &agent, &metaRaw, &rec.TotalCharCount, &rec.TotalLineCount,
		&isDeleted, &deletedAt, &accessedAt, &createdAt, &updatedAt,
		&content, &editorRaw, &pagesRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("document %q not found", id)
	}
	if err != nil {
		t.Fatalf("query document %q: %v", id, err)
	}
	rec.KnowledgeBaseID = kb.String
	rec.ParentID = parent.String
	rec.FileID = file.String
	rec.WorkspaceID = ws.String
	rec.Visibility = vis.String
	rec.Title = title.String
	rec.Filename = filename.String
	rec.Description = desc.String
	rec.Slug = slug.String
	rec.Source = source.String
	rec.SourceType = sourceType.String
	rec.ClientID = clientID.String
	rec.CreatedByAgentID = agent.String
	if len(metaRaw) > 0 {
		_ = json.Unmarshal(metaRaw, &rec.Metadata)
	}
	rec.SoftDeleted = isDeleted.Valid && isDeleted.Bool
	if deletedAt.Valid {
		value := deletedAt.Time
		rec.DeletedAt = &value
	}
	rec.AccessedAt = accessedAt
	rec.CreatedAt = createdAt
	rec.UpdatedAt = updatedAt
	if content.Valid {
		value := content.String
		rec.Content = &value
	}
	if len(editorRaw) > 0 {
		_ = json.Unmarshal(editorRaw, &rec.EditorData)
	}
	if len(pagesRaw) > 0 {
		_ = json.Unmarshal(pagesRaw, &rec.Pages)
	}
	return &rec
}
