package wiring_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type chunkFileFixture struct {
	ID              string
	UserID          string
	WorkspaceID     string
	FileType        string
	Name            string
	Size            int
	Metadata        any
	ChunkTaskID     string
	EmbeddingTaskID string
	Visibility      string
	IsDeleted       *bool
	DeletedAt       *time.Time
}

func insertChunkTestFile(t *testing.T, fixture chunkFileFixture) {
	t.Helper()
	fileType := fixture.FileType
	if fileType == "" {
		fileType = "application/pdf"
	}
	name := fixture.Name
	if name == "" {
		name = fixture.ID + ".pdf"
	}
	size := fixture.Size
	if size == 0 {
		size = 1024
	}
	visibility := fixture.Visibility
	if visibility == "" {
		visibility = "public"
	}
	var isDeleted any
	if fixture.IsDeleted != nil {
		isDeleted = *fixture.IsDeleted
	}
	var deletedAt any
	if fixture.DeletedAt != nil {
		deletedAt = *fixture.DeletedAt
	}
	execSQL(t, `INSERT INTO files (
		id, user_id, workspace_id, file_type, name, size, url, metadata,
		chunk_task_id, embedding_task_id, visibility, is_deleted, deleted_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::uuid, $10::uuid, $11, $12, $13)`,
		fixture.ID,
		fixture.UserID,
		nullableStringArg(fixture.WorkspaceID),
		fileType,
		name,
		size,
		"https://files.example.invalid/"+fixture.ID,
		jsonArg(t, fixture.Metadata),
		nullableStringArg(fixture.ChunkTaskID),
		nullableStringArg(fixture.EmbeddingTaskID),
		visibility,
		isDeleted,
		deletedAt,
	)
}

type chunkTaskFixture struct {
	ID          string
	UserID      string
	WorkspaceID string
	Type        string
	Status      string
	Metadata    any
	Error       any
	ParentID    string
}

func insertChunkTestAsyncTask(t *testing.T, fixture chunkTaskFixture) {
	t.Helper()
	taskType := fixture.Type
	if taskType == "" {
		taskType = string(app.AsyncTaskTypeChunking)
	}
	status := fixture.Status
	if status == "" {
		status = string(app.AsyncTaskStatusPending)
	}
	metadata := fixture.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	execSQL(t, `INSERT INTO async_tasks (
		id, user_id, workspace_id, type, status, metadata, error, parent_id
	) VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::uuid)`,
		fixture.ID,
		fixture.UserID,
		nullableStringArg(fixture.WorkspaceID),
		taskType,
		status,
		jsonArg(t, metadata),
		jsonArg(t, fixture.Error),
		nullableStringArg(fixture.ParentID),
	)
}

type chunkTaskRow struct {
	ID          string
	UserID      string
	WorkspaceID string
	Type        string
	Status      string
	ErrorRaw    []byte
	MetadataRaw []byte
	ParentID    string
	Duration    sql.NullInt64
}

func loadChunkTestTask(t *testing.T, id string) *chunkTaskRow {
	t.Helper()
	var row chunkTaskRow
	err := testDB.QueryRowContext(context.Background(), `SELECT
		id::text, user_id, COALESCE(workspace_id, ''), COALESCE(type, ''),
		COALESCE(status, ''), error, metadata, COALESCE(parent_id::text, ''), duration
		FROM async_tasks WHERE id = $1`, id).Scan(
		&row.ID,
		&row.UserID,
		&row.WorkspaceID,
		&row.Type,
		&row.Status,
		&row.ErrorRaw,
		&row.MetadataRaw,
		&row.ParentID,
		&row.Duration,
	)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("load task %s: %v", id, err)
	}
	if err != nil {
		t.Fatalf("load task %s: %v", id, err)
	}
	return &row
}

func countChunkTestTasks(t *testing.T) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM async_tasks`).Scan(&count); err != nil {
		t.Fatalf("count async_tasks: %v", err)
	}
	return count
}

type chunkFileRow struct {
	ChunkTaskID     string
	EmbeddingTaskID string
}

func loadChunkTestFileTaskIDs(t *testing.T, id string) chunkFileRow {
	t.Helper()
	var row chunkFileRow
	err := testDB.QueryRowContext(context.Background(), `SELECT
		COALESCE(chunk_task_id::text, ''), COALESCE(embedding_task_id::text, '')
		FROM files WHERE id = $1`, id).Scan(&row.ChunkTaskID, &row.EmbeddingTaskID)
	if err != nil {
		t.Fatalf("load file task ids %s: %v", id, err)
	}
	return row
}

func requireChunkFileNotFound(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, store.ErrFileNotFound) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v, want ErrFileNotFound/ErrNotFound", err)
	}
}

func TestChunkFileStoreAdapterWithRealPG(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	taskOne := uuid.NewString()
	taskTwo := uuid.NewString()
	taskThree := uuid.NewString()
	insertChunkTestAsyncTask(t, chunkTaskFixture{
		ID: taskOne, UserID: "alice", WorkspaceID: "", Type: "chunk", Status: "processing",
	})
	insertChunkTestAsyncTask(t, chunkTaskFixture{
		ID: taskTwo, UserID: "alice", WorkspaceID: "ws_1", Type: "embedding", Status: "pending",
	})
	insertChunkTestAsyncTask(t, chunkTaskFixture{
		ID: taskThree, UserID: "alice", WorkspaceID: "", Type: "embedding", Status: "pending",
	})

	deletedAt := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_personal", UserID: "alice", Name: "Personal.pdf", Size: 1234,
		Metadata: map[string]any{"source": "upload"},
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws_public", UserID: "alice", WorkspaceID: "ws_1", Name: "Public.pdf",
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws_private_alice", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws_private_bob", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws2_carol", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_deleted", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: &deletedAt,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_agent_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx := testContext(t)
	personal := wiring.NewChunkFileStore(testDB, app.Actor{UserID: "alice"})

	record, err := personal.FindByID(ctx, "file_personal")
	requireNoError(t, err)
	if record == nil {
		t.Fatal("FindByID(file_personal) = nil")
	}
	if record.ID != "file_personal" || record.Name != "Personal.pdf" ||
		record.Size != 1234 || record.ChunkTaskID != "" || record.EmbeddingTaskID != "" {
		t.Fatalf("find record = %+v", record)
	}

	// Partial updates write only the provided field and preserve the other.
	requireNoError(t, personal.Update(ctx, "file_personal", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	record, err = personal.FindByID(ctx, "file_personal")
	requireNoError(t, err)
	if record.ChunkTaskID != taskOne || record.EmbeddingTaskID != "" {
		t.Fatalf("after chunk update = %+v", record)
	}
	requireNoError(t, personal.Update(ctx, "file_personal", app.ChunkFileUpdate{
		EmbeddingTaskID: ptr(taskTwo),
	}))
	record, err = personal.FindByID(ctx, "file_personal")
	requireNoError(t, err)
	if record.ChunkTaskID != taskOne || record.EmbeddingTaskID != taskTwo {
		t.Fatalf("after embedding update = %+v", record)
	}
	row := loadChunkTestFileTaskIDs(t, "file_personal")
	if row.ChunkTaskID != taskOne || row.EmbeddingTaskID != taskTwo {
		t.Fatalf("db task ids = %+v", row)
	}

	for _, hiddenID := range []string{
		"file_ws_public", "file_ws_private_alice", "file_ws_private_bob",
		"file_ws2_carol", "file_deleted", "file_agent_share", "missing",
	} {
		rec, err := personal.FindByID(ctx, hiddenID)
		requireNoError(t, err)
		if rec != nil {
			t.Fatalf("personal FindByID(%q) = %+v, want nil", hiddenID, rec)
		}
	}

	requireChunkFileNotFound(t, personal.Update(ctx, "file_deleted", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	requireChunkFileNotFound(t, personal.Update(ctx, "file_agent_share", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	requireChunkFileNotFound(t, personal.Update(ctx, "file_ws_public", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	requireChunkFileNotFound(t, personal.Update(ctx, "missing", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	if row := loadChunkTestFileTaskIDs(t, "file_ws_public"); row.ChunkTaskID != "" {
		t.Fatalf("out-of-scope update changed file: %+v", row)
	}

	// Foreign-key and malformed UUID failures stay typed store write errors.
	err = personal.Update(ctx, "file_personal", app.ChunkFileUpdate{
		ChunkTaskID: ptr(uuid.NewString()),
	})
	var writeErr *store.WriteError
	if !errors.As(err, &writeErr) || writeErr.Kind != store.WriteErrorReference {
		t.Fatalf("missing task error = %v, want reference WriteError", err)
	}
	err = personal.Update(ctx, "file_personal", app.ChunkFileUpdate{
		ChunkTaskID: ptr("not-a-uuid"),
	})
	if !errors.As(err, &writeErr) || writeErr.Kind != store.WriteErrorInvalidInput {
		t.Fatalf("bad uuid error = %v, want invalid-input WriteError", err)
	}

	workspace := wiring.NewChunkFileStore(testDB, app.Actor{UserID: "alice", WorkspaceID: "ws_1"})
	for _, visibleID := range []string{
		"file_ws_public", "file_ws_private_alice",
	} {
		rec, err := workspace.FindByID(ctx, visibleID)
		requireNoError(t, err)
		if rec == nil || rec.ID != visibleID {
			t.Fatalf("workspace FindByID(%q) = %+v, want visible", visibleID, rec)
		}
	}
	// Bob's private row is visible to alice only if it were public; workspace
	// visibility hides another member's private row.
	if rec, err := (wiring.NewChunkFileStore(
		testDB, app.Actor{UserID: "bob", WorkspaceID: "ws_1"},
	)).FindByID(ctx, "file_ws_private_alice"); err != nil || rec != nil {
		t.Fatalf("bob sees alice private: rec=%+v err=%v", rec, err)
	}
	for _, hiddenID := range []string{"file_personal", "file_ws2_carol"} {
		rec, err := workspace.FindByID(ctx, hiddenID)
		requireNoError(t, err)
		if rec != nil {
			t.Fatalf("workspace FindByID(%q) = %+v, want nil", hiddenID, rec)
		}
	}
	requireNoError(t, workspace.Update(ctx, "file_ws_private_alice", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}))
	requireChunkFileNotFound(t, workspace.Update(ctx, "file_ws_private_bob", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskTwo),
	}))
	requireChunkFileNotFound(t, workspace.Update(ctx, "file_personal", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskThree),
	}))
	if row := loadChunkTestFileTaskIDs(t, "file_ws_private_bob"); row.ChunkTaskID != "" {
		t.Fatalf("private bob row modified: %+v", row)
	}

	var nilStore *wiring.ChunkFileStore
	if _, err := nilStore.FindByID(ctx, "file_personal"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByID error = %v", err)
	}
	if err := nilStore.Update(ctx, "file_personal", app.ChunkFileUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Update error = %v", err)
	}
	nilDB := wiring.NewChunkFileStore(nil, app.Actor{UserID: "alice"})
	if _, err := nilDB.FindByID(ctx, "file_personal"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByID error = %v", err)
	}
	if err := nilDB.Update(ctx, "file_personal", app.ChunkFileUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Update error = %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := personal.FindByID(canceled, "file_personal"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID error = %v", err)
	}
	if err := personal.Update(canceled, "file_personal", app.ChunkFileUpdate{
		ChunkTaskID: ptr(taskOne),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Update error = %v", err)
	}
}

func TestChunkAsyncTaskStoreAdapterWithRealPG(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	ctx := testContext(t)
	personal := wiring.NewAsyncTaskStore(testDB, app.Actor{UserID: "alice"})
	parentID := uuid.NewString()
	taskID, err := personal.Create(ctx, app.AsyncTaskCreateParams{
		Status:   app.AsyncTaskStatusPending,
		Type:     app.AsyncTaskTypeEmbedding,
		Metadata: map[string]any{"source": "upload", "nested": map[string]any{"n": 2}},
		ParentID: &parentID,
	})
	requireNoError(t, err)
	if _, parseErr := uuid.Parse(taskID); parseErr != nil {
		t.Fatalf("created task id %q is not a uuid: %v", taskID, parseErr)
	}
	record, err := personal.FindByID(ctx, taskID)
	requireNoError(t, err)
	if record == nil {
		t.Fatal("FindByID(created) = nil")
	}
	if record.ID != taskID || record.Status != app.AsyncTaskStatusPending ||
		record.Type != app.AsyncTaskTypeEmbedding || record.Error != nil {
		t.Fatalf("created record = %+v", record)
	}
	rawTask := loadChunkTestTask(t, taskID)
	if rawTask.UserID != "alice" || rawTask.WorkspaceID != "" ||
		rawTask.Type != "embedding" || rawTask.Status != "pending" ||
		rawTask.ParentID != parentID {
		t.Fatalf("raw task row = %+v", rawTask)
	}
	var metadata map[string]any
	if err := json.Unmarshal(rawTask.MetadataRaw, &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata["source"] != "upload" {
		t.Fatalf("stored metadata = %#v", metadata)
	}

	// Status + structured error update round-trips as baseline JSON.
	errorStatus := app.AsyncTaskStatusError
	businessErr := app.NewAsyncTaskError(
		app.AsyncTaskErrorTypeEmbeddingQuotaExceeded,
		"vector storage full",
	)
	requireNoError(t, personal.Update(ctx, taskID, app.AsyncTaskUpdateParams{
		Status: &errorStatus,
		Error:  businessErr,
	}))
	record, err = personal.FindByID(ctx, taskID)
	requireNoError(t, err)
	if record.Status != app.AsyncTaskStatusError || record.Error == nil {
		t.Fatalf("updated record = %+v", record)
	}
	if record.Error.Name != string(app.AsyncTaskErrorTypeEmbeddingQuotaExceeded) ||
		record.Error.Body.Detail != "vector storage full" {
		t.Fatalf("decoded error = %+v", *record.Error)
	}
	var storedError map[string]any
	if err := json.Unmarshal(loadChunkTestTask(t, taskID).ErrorRaw, &storedError); err != nil {
		t.Fatalf("decode stored error: %v", err)
	}
	if storedError["name"] != "EmbeddingQuotaExceeded" {
		t.Fatalf("stored error json = %#v", storedError)
	}
	body, ok := storedError["body"].(map[string]any)
	if !ok || body["detail"] != "vector storage full" {
		t.Fatalf("stored error body = %#v", storedError["body"])
	}

	// Legacy string body decodes into Body.Detail too.
	execSQL(t, `UPDATE async_tasks SET error = $2::jsonb WHERE id = $1`,
		taskID, `{"name":"EmbeddingError","body":"legacy detail"}`)
	record, err = personal.FindByID(ctx, taskID)
	requireNoError(t, err)
	if record.Error == nil || record.Error.Name != "EmbeddingError" ||
		record.Error.Body.Detail != "legacy detail" {
		t.Fatalf("legacy string body error = %+v", record.Error)
	}

	// NULL, JSON null and non-object error values map to nil.
	for _, raw := range []string{`NULL`, `'null'::jsonb`, `'"plain"'::jsonb`, `'[1,2]'::jsonb`} {
		execSQL(t, `UPDATE async_tasks SET error = `+raw+` WHERE id = $1`, taskID)
		record, err = personal.FindByID(ctx, taskID)
		requireNoError(t, err)
		if record.Error != nil {
			t.Fatalf("non-object error (%s) decoded to %+v, want nil", raw, record.Error)
		}
	}

	// Create without metadata follows schema default {}.
	defaultMetaID, err := personal.Create(ctx, app.AsyncTaskCreateParams{
		Status: app.AsyncTaskStatusProcessing,
		Type:   app.AsyncTaskTypeChunking,
	})
	requireNoError(t, err)
	var defaultMeta map[string]any
	if err := json.Unmarshal(loadChunkTestTask(t, defaultMetaID).MetadataRaw, &defaultMeta); err != nil {
		t.Fatalf("decode default metadata: %v", err)
	}
	if defaultMeta == nil || len(defaultMeta) != 0 {
		t.Fatalf("default metadata = %#v, want empty object", defaultMeta)
	}

	// Workspace scope: tasks are visible to the workspace, isolated from
	// personal and other workspaces.
	ws1 := wiring.NewAsyncTaskStore(testDB, app.Actor{UserID: "alice", WorkspaceID: "ws_1"})
	workspaceTaskID, err := ws1.Create(ctx, app.AsyncTaskCreateParams{
		Status: app.AsyncTaskStatusProcessing,
		Type:   app.AsyncTaskTypeChunking,
	})
	requireNoError(t, err)
	if raw := loadChunkTestTask(t, workspaceTaskID); raw.WorkspaceID != "ws_1" || raw.UserID != "alice" {
		t.Fatalf("workspace task row = %+v", raw)
	}
	if rec, err := personal.FindByID(ctx, workspaceTaskID); err != nil || rec != nil {
		t.Fatalf("personal FindByID(workspace task) = (%+v, %v), want nil", rec, err)
	}
	carolWS2 := wiring.NewAsyncTaskStore(testDB, app.Actor{UserID: "carol", WorkspaceID: "ws_2"})
	if rec, err := carolWS2.FindByID(ctx, workspaceTaskID); err != nil || rec != nil {
		t.Fatalf("ws2 FindByID(ws1 task) = (%+v, %v), want nil", rec, err)
	}
	bobWS1 := wiring.NewAsyncTaskStore(testDB, app.Actor{UserID: "bob", WorkspaceID: "ws_1"})
	if rec, err := bobWS1.FindByID(ctx, workspaceTaskID); err != nil || rec == nil {
		t.Fatalf("same-ws FindByID = (%+v, %v), want visible", rec, err)
	}
	successStatus := app.AsyncTaskStatusSuccess
	requireNoError(t, bobWS1.Update(ctx, workspaceTaskID, app.AsyncTaskUpdateParams{
		Status: &successStatus,
	}))
	if raw := loadChunkTestTask(t, workspaceTaskID); raw.Status != "success" {
		t.Fatalf("workspace update status = %q, want success", raw.Status)
	}
	err = personal.Update(ctx, workspaceTaskID, app.AsyncTaskUpdateParams{
		Status: &successStatus,
	})
	if !errors.Is(err, store.ErrAsyncTaskNotFound) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("out-of-scope Update error = %v, want ErrAsyncTaskNotFound", err)
	}

	// Blank workspace normalizes to personal.
	blank := wiring.NewAsyncTaskStore(testDB, app.Actor{UserID: "alice", WorkspaceID: "   "})
	if rec, err := blank.FindByID(ctx, taskID); err != nil || rec == nil {
		t.Fatalf("blank workspace FindByID = (%+v, %v), want personal task", rec, err)
	}

	// Missing task reads return (nil, nil); updates report not-found.
	if rec, err := personal.FindByID(ctx, uuid.NewString()); err != nil || rec != nil {
		t.Fatalf("missing FindByID = (%+v, %v), want nil", rec, err)
	}
	if err := personal.Update(ctx, uuid.NewString(), app.AsyncTaskUpdateParams{
		Status: &successStatus,
	}); !errors.Is(err, store.ErrAsyncTaskNotFound) {
		t.Fatalf("missing Update error = %v", err)
	}

	// Nil receiver/db and canceled contexts.
	var nilStore *wiring.AsyncTaskStore
	if _, err := nilStore.Create(ctx, app.AsyncTaskCreateParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Create error = %v", err)
	}
	if _, err := nilStore.FindByID(ctx, taskID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store FindByID error = %v", err)
	}
	if err := nilStore.Update(ctx, taskID, app.AsyncTaskUpdateParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store Update error = %v", err)
	}
	nilDB := wiring.NewAsyncTaskStore(nil, app.Actor{UserID: "alice"})
	if _, err := nilDB.Create(ctx, app.AsyncTaskCreateParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Create error = %v", err)
	}
	if _, err := nilDB.FindByID(ctx, taskID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db FindByID error = %v", err)
	}
	if err := nilDB.Update(ctx, taskID, app.AsyncTaskUpdateParams{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db Update error = %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := personal.Create(canceled, app.AsyncTaskCreateParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Create error = %v", err)
	}
	if _, err := personal.FindByID(canceled, taskID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindByID error = %v", err)
	}
	if err := personal.Update(canceled, taskID, app.AsyncTaskUpdateParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Update error = %v", err)
	}
}
