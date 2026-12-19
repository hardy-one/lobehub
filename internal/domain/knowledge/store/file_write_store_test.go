package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func newFileWriteStore(
	userID string,
	workspaceID *string,
	clock func() time.Time,
) *store.FileWriteStore {
	return store.NewFileWriteStore(testDB, store.FileWriteStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       clock,
	})
}

func generatedFileIDValid(id string) bool {
	if !strings.HasPrefix(id, "file_") || len(id) != len("file_")+12 {
		return false
	}
	for _, r := range id[len("file_"):] {
		if !strings.ContainsRune("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", r) {
			return false
		}
	}
	return true
}

func scalarFileCount(t *testing.T, id string) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM files WHERE id = $1`, id).Scan(&count); err != nil {
		t.Fatalf("count file %q: %v", id, err)
	}
	return count
}

func rawFileDeletionState(t *testing.T, id string) (sql.NullBool, sql.NullTime) {
	t.Helper()
	var (
		isDeleted sql.NullBool
		deletedAt sql.NullTime
	)
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT is_deleted, deleted_at FROM files WHERE id = $1`, id,
	).Scan(&isDeleted, &deletedAt); err != nil {
		t.Fatalf("read file %q deletion state: %v", id, err)
	}
	return isDeleted, deletedAt
}

func rawFileName(t *testing.T, id string) string {
	t.Helper()
	var name string
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT name FROM files WHERE id = $1`, id).Scan(&name); err != nil {
		t.Fatalf("read file %q name: %v", id, err)
	}
	return name
}

func rawFileJSONType(t *testing.T, id string) sql.NullString {
	t.Helper()
	var jsonType sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT jsonb_typeof(metadata) FROM files WHERE id = $1`, id,
	).Scan(&jsonType); err != nil {
		t.Fatalf("read file %q metadata type: %v", id, err)
	}
	return jsonType
}

func fileOwnershipAndProvenanceForTest(t *testing.T, id string) (
	workspaceID sql.NullString,
	visibility string,
	agentShare bool,
) {
	t.Helper()
	var (
		ws            sql.NullString
		vis           string
		hasAgentShare bool
	)
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT workspace_id, visibility, COALESCE(metadata ? 'agentShare', false)
		 FROM files WHERE id = $1`, id,
	).Scan(&ws, &vis, &hasAgentShare); err != nil {
		t.Fatalf("read file %q columns: %v", id, err)
	}
	return ws, vis, hasAgentShare
}

func requireWriteErrorKind(t *testing.T, err error, kind store.WriteErrorKind) *store.WriteError {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want *store.WriteError with kind %q", kind)
	}
	var writeErr *store.WriteError
	if !errors.As(err, &writeErr) {
		t.Fatalf("error = %T %v, want *store.WriteError", err, err)
	}
	if writeErr.Kind != kind {
		t.Fatalf("WriteError.Kind = %q, want %q (err=%v)", writeErr.Kind, kind, err)
	}
	if writeErr.Cause() == nil {
		t.Fatalf("WriteError.Cause() = nil for %v", err)
	}
	return writeErr
}

func TestFileWriteStoreCreateReadAndFieldMapping(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertDocument(t, documentFixture{ID: "parent_doc", UserID: "alice"})
	insertGlobalFile(t, "hash_create", "alice")
	insertKnowledgeBase(t, "kb_1", "alice", nil)
	taskChunk := uuid.NewString()
	taskEmbedding := uuid.NewString()
	insertAsyncTaskRow(t, taskChunk, "alice", nil, map[string]any{}, nil)
	insertAsyncTaskRow(t, taskEmbedding, "alice", nil, map[string]any{}, nil)

	clockTime := time.Date(2026, 6, 7, 8, 9, 10, 123456000, time.UTC)
	clock := func() time.Time { return clockTime }
	alice := newFileWriteStore("alice", nil, clock)
	ctx := testContext(t)
	reader := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})

	minimal, err := alice.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain",
		Name:     "minimal.txt",
		Size:     42,
		URL:      "files/minimal.txt",
	})
	if err != nil {
		t.Fatalf("CreateFile minimal: %v", err)
	}
	if !generatedFileIDValid(minimal.ID) {
		t.Fatalf("generated id = %q, want file_<12>", minimal.ID)
	}
	if minimal.UserID != "alice" || minimal.WorkspaceID != "" {
		t.Fatalf("ownership = %q/%q, want alice/personal", minimal.UserID, minimal.WorkspaceID)
	}
	if minimal.FileType != "text/plain" || minimal.Name != "minimal.txt" ||
		minimal.Size != 42 || minimal.URL != "files/minimal.txt" {
		t.Fatalf("minimal fields = %+v", minimal)
	}
	if minimal.Visibility != "public" {
		t.Fatalf("default visibility = %q, want public", minimal.Visibility)
	}
	if minimal.Metadata != nil || minimal.SoftDeleted || minimal.DeletedAt != nil {
		t.Fatalf("minimal defaults = %+v", minimal)
	}
	if !minimal.CreatedAt.Equal(clockTime) || !minimal.UpdatedAt.Equal(clockTime) ||
		!minimal.AccessedAt.Equal(clockTime) {
		t.Fatalf("timestamps = %v/%v/%v, want %v",
			minimal.CreatedAt, minimal.UpdatedAt, minimal.AccessedAt, clockTime)
	}
	if rawType := rawFileJSONType(t, minimal.ID); rawType.Valid {
		t.Fatalf("minimal metadata jsonb type = %v, want SQL NULL", rawType)
	}
	readBack := requireFile(t, reader, minimal.ID)
	if !readBack.CreatedAt.Equal(clockTime) || !readBack.UpdatedAt.Equal(clockTime) ||
		readBack.AccessedAt.Equal(time.Time{}) {
		t.Fatalf("read-back timestamps = %+v", readBack)
	}

	createdAt := clockTime.Add(-2 * time.Hour)
	updatedAt := clockTime.Add(-time.Hour)
	accessedAt := clockTime.Add(-30 * time.Minute)
	full, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID:              "file_full_1",
		FileType:        "application/pdf",
		Name:            "Report.pdf",
		Size:            1234,
		URL:             "https://files.test/report.pdf",
		FileHash:        ptr("hash_create"),
		Source:          ptr("upload"),
		ParentID:        ptr("parent_doc"),
		ClientID:        ptr("client_1"),
		Metadata:        map[string]any{"mimeType": "application/pdf", "nested": map[string]any{"k": "v"}, "agentShare": map[string]any{"shareId": "s1"}},
		ChunkTaskID:     &taskChunk,
		EmbeddingTaskID: &taskEmbedding,
		Visibility:      ptr("private"),
		KnowledgeBaseID: ptr("kb_1"),
		AccessedAt:      &accessedAt,
		CreatedAt:       &createdAt,
		UpdatedAt:       &updatedAt,
		IsDeleted:       boolPtr(false),
	})
	if err != nil {
		t.Fatalf("CreateFile full: %v", err)
	}
	if full.ID != "file_full_1" || full.UserID != "alice" || full.WorkspaceID != "" {
		t.Fatalf("full identity = %+v", full)
	}
	if full.FileType != "application/pdf" || full.Name != "Report.pdf" ||
		full.Size != 1234 || full.URL != "https://files.test/report.pdf" {
		t.Fatalf("full fields = %+v", full)
	}
	if full.FileHash != "hash_create" || full.Source != "upload" ||
		full.ParentID != "parent_doc" || full.ClientID != "client_1" {
		t.Fatalf("full nullable fields = %+v", full)
	}
	if full.ChunkTaskID != taskChunk || full.EmbeddingTaskID != taskEmbedding {
		t.Fatalf("full task ids = %q/%q", full.ChunkTaskID, full.EmbeddingTaskID)
	}
	if full.Visibility != "private" {
		t.Fatalf("full visibility = %q", full.Visibility)
	}
	if !full.CreatedAt.Equal(createdAt) || !full.UpdatedAt.Equal(updatedAt) ||
		!full.AccessedAt.Equal(accessedAt) {
		t.Fatalf("full timestamps = %v/%v/%v", full.CreatedAt, full.UpdatedAt, full.AccessedAt)
	}
	if _, hasAgentShare := full.Metadata["agentShare"]; hasAgentShare {
		t.Fatalf("agentShare provenance leaked into created metadata: %#v", full.Metadata)
	}
	if full.Metadata["mimeType"] != "application/pdf" {
		t.Fatalf("full metadata = %#v", full.Metadata)
	}
	nested, ok := full.Metadata["nested"].(map[string]any)
	if !ok || nested["k"] != "v" {
		t.Fatalf("full nested metadata = %#v", full.Metadata["nested"])
	}
	if _, _, agentShare := fileOwnershipAndProvenanceForTest(t, "file_full_1"); agentShare {
		t.Fatalf("created row still stores agentShare provenance")
	}
	var kbLinkCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_base_files
		 WHERE knowledge_base_id = 'kb_1' AND file_id = 'file_full_1' AND user_id = 'alice'`,
	).Scan(&kbLinkCount); err != nil {
		t.Fatalf("count kb link: %v", err)
	}
	if kbLinkCount != 1 {
		t.Fatalf("kb link count = %d, want 1", kbLinkCount)
	}

	arrayFile, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID:       "file_array_meta",
		FileType: "application/json",
		Name:     "array.json",
		Size:     2,
		URL:      "files/array.json",
		Metadata: []any{"x", 1},
	})
	if err != nil {
		t.Fatalf("CreateFile array metadata: %v", err)
	}
	if arrayFile.Metadata != nil {
		t.Fatalf("array metadata should decode to nil map, got %#v", arrayFile.Metadata)
	}
	if rawType := rawFileJSONType(t, "file_array_meta"); rawType.String != "array" {
		t.Fatalf("array metadata jsonb type = %v, want array", rawType)
	}

	nilMapFile, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID:       "file_nil_map_meta",
		FileType: "text/plain",
		Name:     "nil-map.txt",
		Size:     0,
		URL:      "files/nil-map.txt",
		Metadata: map[string]any(nil),
	})
	if err != nil {
		t.Fatalf("CreateFile typed-nil metadata: %v", err)
	}
	if nilMapFile.Metadata != nil {
		t.Fatalf("typed-nil metadata = %#v", nilMapFile.Metadata)
	}
	if rawType := rawFileJSONType(t, "file_nil_map_meta"); rawType.Valid {
		t.Fatalf("typed-nil metadata jsonb type = %v, want SQL NULL", rawType)
	}

	one, err := alice.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "one.txt", Size: 1, URL: "files/one.txt",
	})
	if err != nil {
		t.Fatalf("CreateFile generated id #1: %v", err)
	}
	two, err := alice.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "two.txt", Size: 1, URL: "files/two.txt",
	})
	if err != nil {
		t.Fatalf("CreateFile generated id #2: %v", err)
	}
	if one.ID == two.ID || !generatedFileIDValid(one.ID) || !generatedFileIDValid(two.ID) {
		t.Fatalf("generated ids = %q/%q", one.ID, two.ID)
	}

	workspaceID := "ws_1"
	wsStore := newFileWriteStore("alice", &workspaceID, clock)
	wsFile, err := wsStore.CreateFile(ctx, store.CreateFileInput{
		FileType: "application/pdf",
		Name:     "team.pdf",
		Size:     9,
		URL:      "files/team.pdf",
	})
	if err != nil {
		t.Fatalf("CreateFile workspace: %v", err)
	}
	if wsFile.WorkspaceID != "ws_1" || wsFile.Visibility != "public" || wsFile.UserID != "alice" {
		t.Fatalf("workspace file = %+v", wsFile)
	}
	wsReader := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: &workspaceID,
	})
	requireFile(t, wsReader, wsFile.ID)

	blankWorkspace := "   "
	blankStore := newFileWriteStore("alice", &blankWorkspace, clock)
	blankFile, err := blankStore.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "blank-ws.txt", Size: 1, URL: "files/blank-ws.txt",
	})
	if err != nil {
		t.Fatalf("CreateFile blank workspace: %v", err)
	}
	if blankFile.WorkspaceID != "" {
		t.Fatalf("blank workspace stored %q, want personal", blankFile.WorkspaceID)
	}
	paddedWorkspace := "  ws_1  "
	paddedStore := newFileWriteStore("alice", &paddedWorkspace, clock)
	paddedFile, err := paddedStore.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "padded-ws.txt", Size: 1, URL: "files/padded-ws.txt",
	})
	if err != nil {
		t.Fatalf("CreateFile padded workspace: %v", err)
	}
	if paddedFile.WorkspaceID != "ws_1" {
		t.Fatalf("padded workspace stored %q, want trimmed ws_1", paddedFile.WorkspaceID)
	}

	// A failing knowledge_base_files link rolls the file insert back.
	_, err = alice.CreateFile(ctx, store.CreateFileInput{
		ID:              "file_kb_rollback",
		FileType:        "text/plain",
		Name:            "rollback.txt",
		Size:            1,
		URL:             "files/rollback.txt",
		KnowledgeBaseID: ptr("kb_missing"),
	})
	requireWriteErrorKind(t, err, store.WriteErrorReference)
	if count := scalarFileCount(t, "file_kb_rollback"); count != 0 {
		t.Fatalf("rolled-back file row count = %d, want 0", count)
	}
}

func TestFileWriteStoreCreateConstraintErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertGlobalFile(t, "hash_1", "alice")

	clockTime := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return clockTime }
	alice := newFileWriteStore("alice", nil, clock)
	ctx := testContext(t)

	if _, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_existing", FileType: "text/plain", Name: "a.txt", Size: 1, URL: "files/a.txt",
	}); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	_, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_existing", FileType: "text/plain", Name: "dup-id.txt", Size: 1, URL: "files/dup-id.txt",
	})
	writeErr := requireWriteErrorKind(t, err, store.WriteErrorConflict)
	if writeErr.SQLState != "23505" || writeErr.Constraint != "files_pkey" {
		t.Fatalf("duplicate id error = SQLSTATE %q constraint %q", writeErr.SQLState, writeErr.Constraint)
	}

	if _, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_client_a", FileType: "text/plain", Name: "client-a.txt", Size: 1,
		URL: "files/client-a.txt", ClientID: ptr("client_dup_value"),
	}); err != nil {
		t.Fatalf("seed client id #1: %v", err)
	}
	_, err = alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_client_b", FileType: "text/plain", Name: "client-b.txt", Size: 1,
		URL: "files/client-b.txt", ClientID: ptr("client_dup_value"),
	})
	writeErr = requireWriteErrorKind(t, err, store.WriteErrorConflict)
	if writeErr.SQLState != "23505" || writeErr.Constraint != "files_client_id_user_id_unique" {
		t.Fatalf("duplicate client id error = SQLSTATE %q constraint %q",
			writeErr.SQLState, writeErr.Constraint)
	}
	if strings.Contains(err.Error(), "INSERT INTO") ||
		strings.Contains(err.Error(), "client_dup_value") {
		t.Fatalf("WriteError leaks SQL or bound values: %q", err.Error())
	}

	ghost := newFileWriteStore("ghost", nil, clock)
	_, err = ghost.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "ghost.txt", Size: 1, URL: "files/ghost.txt",
	})
	requireWriteErrorKind(t, err, store.WriteErrorReference)

	missingWorkspace := "ws_missing"
	wsMissing := newFileWriteStore("alice", &missingWorkspace, clock)
	_, err = wsMissing.CreateFile(ctx, store.CreateFileInput{
		FileType: "text/plain", Name: "missing-ws.txt", Size: 1, URL: "files/missing-ws.txt",
	})
	requireWriteErrorKind(t, err, store.WriteErrorReference)

	referenceCases := []struct {
		name  string
		input store.CreateFileInput
	}{
		{
			name: "missing file hash",
			input: store.CreateFileInput{
				ID: "file_bad_hash", FileType: "text/plain", Name: "h.txt", Size: 1,
				URL: "files/h.txt", FileHash: ptr("missing_hash"),
			},
		},
		{
			name: "missing parent document",
			input: store.CreateFileInput{
				ID: "file_bad_parent", FileType: "text/plain", Name: "p.txt", Size: 1,
				URL: "files/p.txt", ParentID: ptr("missing_doc"),
			},
		},
		{
			name: "missing chunk task",
			input: store.CreateFileInput{
				ID: "file_bad_task", FileType: "text/plain", Name: "t.txt", Size: 1,
				URL: "files/t.txt", ChunkTaskID: ptr(uuid.NewString()),
			},
		},
	}
	for _, tc := range referenceCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := alice.CreateFile(ctx, tc.input)
			requireWriteErrorKind(t, err, store.WriteErrorReference)
			if count := scalarFileCount(t, tc.input.ID); count != 0 {
				t.Fatalf("failed insert left %d rows", count)
			}
		})
	}

	invalidCases := []struct {
		name  string
		input store.CreateFileInput
	}{
		{
			name: "invalid task uuid",
			input: store.CreateFileInput{
				ID: "file_bad_uuid", FileType: "text/plain", Name: "u.txt", Size: 1,
				URL: "files/u.txt", ChunkTaskID: ptr("not-a-uuid"),
			},
		},
		{
			name: "file type too long",
			input: store.CreateFileInput{
				ID: "file_long_type", FileType: strings.Repeat("a", 256), Name: "l.txt", Size: 1,
				URL: "files/l.txt",
			},
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := alice.CreateFile(ctx, tc.input)
			requireWriteErrorKind(t, err, store.WriteErrorInvalidInput)
			if count := scalarFileCount(t, tc.input.ID); count != 0 {
				t.Fatalf("failed insert left %d rows", count)
			}
		})
	}

	_, err = alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_bad_json", FileType: "text/plain", Name: "j.txt", Size: 1,
		URL: "files/j.txt", Metadata: map[string]any{"chan": make(chan int)},
	})
	if err == nil || !strings.Contains(err.Error(), "encode metadata") {
		t.Fatalf("unmarshalable metadata error = %v", err)
	}
	if count := scalarFileCount(t, "file_bad_json"); count != 0 {
		t.Fatalf("unmarshalable metadata insert left %d rows", count)
	}
}

func TestFileWriteStoreUpdatePatchAndScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertDocument(t, documentFixture{ID: "doc_parent", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "doc_parent_2", UserID: "alice"})
	insertGlobalFile(t, "hash_1", "alice")
	insertGlobalFile(t, "hash_2", "alice")
	taskOne := uuid.NewString()
	taskTwo := uuid.NewString()
	insertAsyncTaskRow(t, taskOne, "alice", nil, map[string]any{}, nil)
	insertAsyncTaskRow(t, taskTwo, "alice", nil, map[string]any{}, nil)

	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	alice := newFileWriteStore("alice", nil, clock)
	bob := newFileWriteStore("bob", nil, clock)
	ctx := testContext(t)

	created, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID:       "file_patch",
		FileType: "text/plain",
		Name:     "before.txt",
		Size:     10,
		URL:      "files/before.txt",
		Metadata: map[string]any{"version": 1},
	})
	if err != nil {
		t.Fatalf("create patch target: %v", err)
	}
	createdAt := created.CreatedAt
	accessedAt := created.AccessedAt

	now = now.Add(time.Hour)
	updated, err := alice.UpdateFile(ctx, "file_patch", store.FileUpdate{
		FileType:        store.SetOptional("application/pdf"),
		Name:            store.SetOptional("after.pdf"),
		Size:            store.SetOptional(99),
		URL:             store.SetOptional("files/after.pdf"),
		Metadata:        store.SetOptionalAny(map[string]any{"version": 2, "agentShare": map[string]any{"shareId": "s1"}}),
		FileHash:        store.SetOptional(ptr("hash_1")),
		Source:          store.SetOptional(ptr("upload")),
		ParentID:        store.SetOptional(ptr("doc_parent")),
		ClientID:        store.SetOptional(ptr("client_patch")),
		ChunkTaskID:     store.SetOptional(&taskOne),
		EmbeddingTaskID: store.SetOptional(&taskTwo),
		Visibility:      store.SetOptional("private"),
	})
	if err != nil {
		t.Fatalf("UpdateFile full patch: %v", err)
	}
	if updated == nil {
		t.Fatalf("UpdateFile returned nil record")
	}
	if updated.FileType != "application/pdf" || updated.Name != "after.pdf" ||
		updated.Size != 99 || updated.URL != "files/after.pdf" {
		t.Fatalf("updated fields = %+v", updated)
	}
	if updated.FileHash != "hash_1" || updated.Source != "upload" ||
		updated.ParentID != "doc_parent" || updated.ClientID != "client_patch" {
		t.Fatalf("updated nullable fields = %+v", updated)
	}
	if updated.ChunkTaskID != taskOne || updated.EmbeddingTaskID != taskTwo {
		t.Fatalf("updated task ids = %q/%q", updated.ChunkTaskID, updated.EmbeddingTaskID)
	}
	if updated.Visibility != "private" {
		t.Fatalf("updated visibility = %q", updated.Visibility)
	}
	if updated.Metadata["version"] != float64(2) {
		t.Fatalf("updated metadata = %#v", updated.Metadata)
	}
	if _, has := updated.Metadata["agentShare"]; has {
		t.Fatalf("agentShare leaked through update: %#v", updated.Metadata)
	}
	if !updated.CreatedAt.Equal(createdAt) || !updated.AccessedAt.Equal(accessedAt) {
		t.Fatalf("created/accessed changed: %v/%v", updated.CreatedAt, updated.AccessedAt)
	}
	if !updated.UpdatedAt.Equal(now) {
		t.Fatalf("UpdatedAt = %v, want %v", updated.UpdatedAt, now)
	}

	// Clear every nullable field and switch metadata to non-object JSON.
	now = now.Add(time.Hour)
	cleared, err := alice.UpdateFile(ctx, "file_patch", store.FileUpdate{
		Metadata:        store.ClearOptionalAny(),
		FileHash:        store.ClearOptional[*string](),
		Source:          store.ClearOptional[*string](),
		ParentID:        store.ClearOptional[*string](),
		ClientID:        store.ClearOptional[*string](),
		ChunkTaskID:     store.ClearOptional[*string](),
		EmbeddingTaskID: store.ClearOptional[*string](),
		Visibility:      store.SetOptional("public"),
	})
	if err != nil {
		t.Fatalf("UpdateFile clear patch: %v", err)
	}
	if cleared == nil {
		t.Fatalf("UpdateFile clear returned nil record")
	}
	if cleared.Metadata != nil || cleared.FileHash != "" || cleared.Source != "" ||
		cleared.ParentID != "" || cleared.ClientID != "" || cleared.ChunkTaskID != "" ||
		cleared.EmbeddingTaskID != "" {
		t.Fatalf("cleared fields = %+v", cleared)
	}
	if cleared.Visibility != "public" || !cleared.UpdatedAt.Equal(now) {
		t.Fatalf("cleared visibility/updated_at = %q/%v", cleared.Visibility, cleared.UpdatedAt)
	}
	if rawType := rawFileJSONType(t, "file_patch"); rawType.Valid {
		t.Fatalf("cleared metadata jsonb type = %v, want SQL NULL", rawType)
	}

	now = now.Add(time.Hour)
	arrayUpdated, err := alice.UpdateFile(ctx, "file_patch", store.FileUpdate{
		Metadata: store.SetOptionalAny([]any{"a", "b"}),
	})
	if err != nil {
		t.Fatalf("UpdateFile array metadata: %v", err)
	}
	if arrayUpdated == nil || arrayUpdated.Metadata != nil {
		t.Fatalf("array metadata update = %+v", arrayUpdated)
	}
	if rawType := rawFileJSONType(t, "file_patch"); rawType.String != "array" {
		t.Fatalf("array metadata jsonb type = %v, want array", rawType)
	}

	// An empty patch still advances updated_at, matching FileModel.update.
	now = now.Add(time.Hour)
	emptyPatched, err := alice.UpdateFile(ctx, "file_patch", store.FileUpdate{})
	if err != nil {
		t.Fatalf("UpdateFile empty patch: %v", err)
	}
	if emptyPatched == nil || !emptyPatched.UpdatedAt.Equal(now) {
		t.Fatalf("empty patch updated_at = %+v, want %v", emptyPatched, now)
	}
	if rawType := rawFileJSONType(t, "file_patch"); rawType.String != "array" {
		t.Fatalf("empty patch changed metadata type to %v", rawType)
	}

	// Missing / out-of-scope / soft-deleted / agentShare rows are not updated.
	requireNoUpdate := func(name string, s *store.FileWriteStore, id string) {
		t.Helper()
		rec, err := s.UpdateFile(ctx, id, store.FileUpdate{Name: store.SetOptional("hijacked")})
		if err != nil {
			t.Fatalf("%s UpdateFile error: %v", name, err)
		}
		if rec != nil {
			t.Fatalf("%s UpdateFile = %+v, want nil", name, rec)
		}
	}
	requireNoUpdate("missing", alice, "file_missing")
	requireNoUpdate("other user", bob, "file_patch")

	insertFileRow(t, fileFixture{
		ID: "file_agent_share", UserID: "alice", Name: "share.txt",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})
	requireNoUpdate("agentShare provenance", alice, "file_agent_share")
	if name := rawFileName(t, "file_agent_share"); name != "share.txt" {
		t.Fatalf("agentShare row was modified: name=%q", name)
	}

	if _, err := alice.DeleteFile(ctx, "file_patch"); err != nil {
		t.Fatalf("delete patch target: %v", err)
	}
	requireNoUpdate("soft-deleted", alice, "file_patch")
	trashed := requireFile(t, store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	}), "file_patch")
	if trashed.Name != "after.pdf" {
		t.Fatalf("soft-deleted row was modified: %+v", trashed)
	}

	// Workspace visibility: a member may update public rows and their own
	// private rows, never another member's private row or a foreign workspace.
	wsOne := "ws_1"
	wsTwo := "ws_2"
	aliceWS1 := newFileWriteStore("alice", &wsOne, clock)
	bobWS1 := newFileWriteStore("bob", &wsOne, clock)
	carolWS2 := newFileWriteStore("carol", &wsTwo, clock)
	insertFileRow(t, fileFixture{
		ID: "ws_alice_public", UserID: "alice", WorkspaceID: &wsOne,
		Visibility: "public", Name: "alice-public.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws_alice_private", UserID: "alice", WorkspaceID: &wsOne,
		Visibility: "private", Name: "alice-private.txt",
	})
	now = now.Add(time.Hour)
	if rec, err := bobWS1.UpdateFile(ctx, "ws_alice_public", store.FileUpdate{
		Name: store.SetOptional("bob-renamed.txt"),
	}); err != nil || rec == nil || rec.Name != "bob-renamed.txt" {
		t.Fatalf("bob update workspace public = %+v, %v", rec, err)
	}
	if rec, err := bobWS1.UpdateFile(ctx, "ws_alice_private", store.FileUpdate{
		Name: store.SetOptional("hijacked"),
	}); err != nil || rec != nil {
		t.Fatalf("bob update alice private = %+v, %v, want nil,nil", rec, err)
	}
	if rec, err := aliceWS1.UpdateFile(ctx, "ws_alice_private", store.FileUpdate{
		Name: store.SetOptional("owner-renamed.txt"),
	}); err != nil || rec == nil || rec.Name != "owner-renamed.txt" {
		t.Fatalf("alice update own private = %+v, %v", rec, err)
	}
	if rec, err := carolWS2.UpdateFile(ctx, "ws_alice_public", store.FileUpdate{
		Name: store.SetOptional("hijacked"),
	}); err != nil || rec != nil {
		t.Fatalf("cross-workspace update = %+v, %v, want nil,nil", rec, err)
	}
	if rec, err := alice.UpdateFile(ctx, "ws_alice_public", store.FileUpdate{
		Name: store.SetOptional("hijacked"),
	}); err != nil || rec != nil {
		t.Fatalf("personal update of workspace row = %+v, %v, want nil,nil", rec, err)
	}

	// Constraint failures map to WriteError and leave the row untouched.
	if _, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_other_client", FileType: "text/plain", Name: "c.txt", Size: 1,
		URL: "files/c.txt", ClientID: ptr("taken_client"),
	}); err != nil {
		t.Fatalf("seed client conflict target: %v", err)
	}
	if _, err := alice.CreateFile(ctx, store.CreateFileInput{
		ID: "file_conflict_target", FileType: "text/plain", Name: "d.txt", Size: 1,
		URL: "files/d.txt", ClientID: ptr("free_client"),
	}); err != nil {
		t.Fatalf("seed second client target: %v", err)
	}
	_, err = alice.UpdateFile(ctx, "file_conflict_target", store.FileUpdate{
		ClientID: store.SetOptional(ptr("taken_client")),
	})
	writeErr := requireWriteErrorKind(t, err, store.WriteErrorConflict)
	if writeErr.Constraint != "files_client_id_user_id_unique" {
		t.Fatalf("update conflict constraint = %q", writeErr.Constraint)
	}
	_, err = alice.UpdateFile(ctx, "file_conflict_target", store.FileUpdate{
		ParentID: store.SetOptional(ptr("missing_doc")),
	})
	requireWriteErrorKind(t, err, store.WriteErrorReference)
	_, err = alice.UpdateFile(ctx, "file_conflict_target", store.FileUpdate{
		ChunkTaskID: store.SetOptional(ptr("not-a-uuid")),
	})
	requireWriteErrorKind(t, err, store.WriteErrorInvalidInput)
	_, err = alice.UpdateFile(ctx, "file_conflict_target", store.FileUpdate{
		FileType: store.SetOptional(strings.Repeat("b", 256)),
	})
	requireWriteErrorKind(t, err, store.WriteErrorInvalidInput)
	_, err = alice.UpdateFile(ctx, "file_conflict_target", store.FileUpdate{
		Metadata: store.SetOptionalAny(make(chan int)),
	})
	if err == nil || !strings.Contains(err.Error(), "encode metadata") {
		t.Fatalf("update unmarshalable metadata error = %v", err)
	}
	unchanged := requireFile(t, store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"}),
		"file_conflict_target")
	if unchanged.ClientID != "free_client" || unchanged.ParentID != "" ||
		unchanged.FileType != "text/plain" || unchanged.ChunkTaskID != "" {
		t.Fatalf("failed updates modified row: %+v", unchanged)
	}
}

func TestFileWriteStoreSoftDeleteAndBatch(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	alice := newFileWriteStore("alice", nil, clock)
	ctx := testContext(t)

	created := make(map[string]*store.FileRecord)
	for _, id := range []string{"file_one", "file_two", "file_three"} {
		rec, err := alice.CreateFile(ctx, store.CreateFileInput{
			ID: id, FileType: "text/plain", Name: id + ".txt", Size: 1, URL: "files/" + id,
		})
		if err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		created[id] = rec
	}
	insertFileRow(t, fileFixture{ID: "file_bob", UserID: "bob", Name: "bob.txt"})
	insertFileRow(t, fileFixture{
		ID: "file_alice_agent_share", UserID: "alice", Name: "share.txt",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})

	reader := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "alice"})
	trashedReader := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", IncludeTrashed: true,
	})

	now = now.Add(time.Hour)
	deletedAt := now
	affected, err := alice.DeleteFile(ctx, "file_one")
	if err != nil || affected != 1 {
		t.Fatalf("DeleteFile(file_one) = %d, %v, want 1, nil", affected, err)
	}
	requireNoFile(t, reader, "file_one")
	trashed := requireFile(t, trashedReader, "file_one")
	if !trashed.SoftDeleted || trashed.DeletedAt == nil || !trashed.DeletedAt.Equal(deletedAt) {
		t.Fatalf("trashed row = %+v, want soft-deleted at %v", trashed, deletedAt)
	}
	if !trashed.UpdatedAt.Equal(created["file_one"].UpdatedAt) {
		t.Fatalf("soft delete changed updated_at from %v to %v",
			created["file_one"].UpdatedAt, trashed.UpdatedAt)
	}
	isDeleted, rawDeletedAt := rawFileDeletionState(t, "file_one")
	if !isDeleted.Valid || !isDeleted.Bool || !rawDeletedAt.Valid ||
		!rawDeletedAt.Time.Equal(deletedAt) {
		t.Fatalf("raw deletion state = %v/%v, want true/%v", isDeleted, rawDeletedAt, deletedAt)
	}

	// Deleting again is a no-op and keeps the original deleted_at.
	now = now.Add(time.Hour)
	affected, err = alice.DeleteFile(ctx, "file_one")
	if err != nil || affected != 0 {
		t.Fatalf("second DeleteFile = %d, %v, want 0, nil", affected, err)
	}
	_, rawDeletedAt = rawFileDeletionState(t, "file_one")
	if !rawDeletedAt.Valid || !rawDeletedAt.Time.Equal(deletedAt) {
		t.Fatalf("second delete moved deleted_at to %v, want %v", rawDeletedAt, deletedAt)
	}

	affected, err = alice.DeleteFile(ctx, "file_missing")
	if err != nil || affected != 0 {
		t.Fatalf("DeleteFile(missing) = %d, %v, want 0, nil", affected, err)
	}
	affected, err = alice.DeleteFile(ctx, "file_bob")
	if err != nil || affected != 0 {
		t.Fatalf("DeleteFile(bob) = %d, %v, want 0, nil", affected, err)
	}
	affected, err = alice.DeleteFile(ctx, "file_alice_agent_share")
	if err != nil || affected != 0 {
		t.Fatalf("DeleteFile(agentShare) = %d, %v, want 0, nil", affected, err)
	}
	bobReader := store.NewFileStore(testDB, store.FileStoreOptions{UserID: "bob"})
	requireFile(t, bobReader, "file_bob")
	if name := rawFileName(t, "file_alice_agent_share"); name != "share.txt" {
		t.Fatalf("agentShare row changed: name=%q", name)
	}
	if isDeleted, _ := rawFileDeletionState(t, "file_alice_agent_share"); isDeleted.Bool {
		t.Fatalf("agentShare row was soft-deleted")
	}

	// Empty batch inputs do not query the database.
	affected, err = alice.DeleteFiles(ctx, nil)
	if err != nil || affected != 0 {
		t.Fatalf("DeleteFiles(nil) = %d, %v, want 0, nil", affected, err)
	}
	affected, err = alice.DeleteFiles(ctx, []string{})
	if err != nil || affected != 0 {
		t.Fatalf("DeleteFiles(empty) = %d, %v, want 0, nil", affected, err)
	}
	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open throwaway pool: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close throwaway pool: %v", err)
	}
	closedStore := store.NewFileWriteStore(closedDB, store.FileWriteStoreOptions{UserID: "alice"})
	if affected, err := closedStore.DeleteFiles(ctx, nil); err != nil || affected != 0 {
		t.Fatalf("empty DeleteFiles on closed pool = %d, %v, want 0, nil", affected, err)
	}

	now = now.Add(time.Hour)
	batchDeletedAt := now
	affected, err = alice.DeleteFiles(ctx, []string{
		"file_two", "file_two", "file_three", "file_missing", "file_bob",
	})
	if err != nil || affected != 2 {
		t.Fatalf("DeleteFiles batch = %d, %v, want 2, nil", affected, err)
	}
	for _, id := range []string{"file_two", "file_three"} {
		requireNoFile(t, reader, id)
		rec := requireFile(t, trashedReader, id)
		if !rec.SoftDeleted || rec.DeletedAt == nil || !rec.DeletedAt.Equal(batchDeletedAt) {
			t.Fatalf("%s soft delete = %+v", id, rec)
		}
	}
	requireFile(t, bobReader, "file_bob")
	if isDeleted, _ := rawFileDeletionState(t, "file_bob"); isDeleted.Bool {
		t.Fatalf("bob's row was deleted by alice's batch")
	}

	// Soft-deleted rows keep their data and can be restored by clearing the
	// recycle-bin stamp (the recovery contract this store's stamp supports).
	execSQL(t, `UPDATE files SET is_deleted = NULL, deleted_at = NULL WHERE id = $1`, "file_two")
	restored := requireFile(t, reader, "file_two")
	if restored.Name != "file_two.txt" || restored.SoftDeleted || restored.DeletedAt != nil {
		t.Fatalf("restored row = %+v", restored)
	}

	// Workspace scope and restrictToCreator follow the baseline bulk delete.
	wsOne := "ws_1"
	aliceWS1 := newFileWriteStore("alice", &wsOne, clock)
	bobWS1 := newFileWriteStore("bob", &wsOne, clock)
	insertFileRow(t, fileFixture{
		ID: "ws_alice_public", UserID: "alice", WorkspaceID: &wsOne,
		Visibility: "public", Name: "alice-public.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws_bob_public", UserID: "bob", WorkspaceID: &wsOne,
		Visibility: "public", Name: "bob-public.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws_alice_private", UserID: "alice", WorkspaceID: &wsOne,
		Visibility: "private", Name: "alice-private.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "ws_alice_agent_share", UserID: "alice", WorkspaceID: &wsOne,
		Visibility: "public", Name: "alice-share.txt",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})

	if affected, err := alice.DeleteFile(ctx, "ws_alice_public"); err != nil || affected != 0 {
		t.Fatalf("personal DeleteFile(ws row) = %d, %v, want 0, nil", affected, err)
	}
	if affected, err := bobWS1.DeleteFiles(ctx, []string{
		"ws_alice_public", "ws_bob_public", "ws_alice_private", "ws_alice_agent_share",
	}, store.FileDeleteOptions{RestrictToCreator: true}); err != nil || affected != 1 {
		t.Fatalf("restricted workspace DeleteFiles = %d, %v, want 1, nil", affected, err)
	}
	aliceWSReader := store.NewFileStore(testDB, store.FileStoreOptions{
		UserID: "alice", WorkspaceID: &wsOne,
	})
	requireFile(t, aliceWSReader, "ws_alice_public")
	requireNoFile(t, aliceWSReader, "ws_bob_public")
	requireFile(t, aliceWSReader, "ws_alice_private")
	if name := rawFileName(t, "ws_alice_agent_share"); name != "alice-share.txt" {
		t.Fatalf("workspace agentShare row changed: name=%q", name)
	}

	// Without restrictToCreator a workspace member may delete a visible public
	// row another member created, matching deleteMany.
	if affected, err := bobWS1.DeleteFiles(ctx, []string{
		"ws_alice_public", "ws_alice_private", "ws_alice_agent_share",
	}); err != nil || affected != 1 {
		t.Fatalf("unrestricted workspace DeleteFiles = %d, %v, want 1, nil", affected, err)
	}
	requireNoFile(t, aliceWSReader, "ws_alice_public")
	requireFile(t, aliceWSReader, "ws_alice_private")
	if affected, err := aliceWS1.DeleteFile(ctx, "ws_alice_private"); err != nil || affected != 1 {
		t.Fatalf("owner DeleteFile(private) = %d, %v, want 1, nil", affected, err)
	}
	if isDeleted, _ := rawFileDeletionState(t, "ws_alice_agent_share"); isDeleted.Bool {
		t.Fatalf("agentShare workspace row was deleted")
	}
}

func TestFileWriteStoreNilDBAndContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	nilDBStores := []*store.FileWriteStore{
		nil,
		store.NewFileWriteStore(nil, store.FileWriteStoreOptions{UserID: "alice"}),
	}
	for i, s := range nilDBStores {
		if _, err := s.CreateFile(ctx, store.CreateFileInput{
			FileType: "text/plain", Name: "x.txt", Size: 1, URL: "files/x.txt",
		}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] CreateFile error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.UpdateFile(ctx, "file_1", store.FileUpdate{}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] UpdateFile error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.DeleteFile(ctx, "file_1"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] DeleteFile error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.DeleteFiles(ctx, []string{"file_1"}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] DeleteFiles error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.QueryFiles(ctx, store.QueryFilesParams{}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] QueryFiles error = %v, want ErrNilDB", i, err)
		}
	}

	working := newFileWriteStore("alice", nil, func() time.Time {
		return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	})
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := working.CreateFile(canceledCtx, store.CreateFileInput{
		FileType: "text/plain", Name: "canceled.txt", Size: 1, URL: "files/canceled.txt",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled CreateFile error = %v, want context.Canceled", err)
	}
	if _, err := working.UpdateFile(canceledCtx, "file_1", store.FileUpdate{
		Name: store.SetOptional("x"),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateFile error = %v, want context.Canceled", err)
	}
	if _, err := working.DeleteFile(canceledCtx, "file_1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteFile error = %v, want context.Canceled", err)
	}
	if _, err := working.DeleteFiles(canceledCtx, []string{"file_1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DeleteFiles error = %v, want context.Canceled", err)
	}
	if _, err := working.QueryFiles(canceledCtx, store.QueryFilesParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled QueryFiles error = %v, want context.Canceled", err)
	}
	// Empty batches short-circuit without touching the database.
	if affected, err := working.DeleteFiles(canceledCtx, nil); err != nil || affected != 0 {
		t.Fatalf("canceled empty DeleteFiles = %d, %v, want 0, nil", affected, err)
	}

	expiredCtx, expireCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer expireCancel()
	if _, err := working.CreateFile(expiredCtx, store.CreateFileInput{
		FileType: "text/plain", Name: "expired.txt", Size: 1, URL: "files/expired.txt",
		KnowledgeBaseID: ptr("kb_missing"),
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired CreateFile error = %v, want context.DeadlineExceeded", err)
	}
	if _, err := working.QueryFiles(expiredCtx, store.QueryFilesParams{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired QueryFiles error = %v, want context.DeadlineExceeded", err)
	}

	live, err := working.CreateFile(ctx, store.CreateFileInput{
		ID: "file_live", FileType: "text/plain", Name: "live.txt", Size: 1, URL: "files/live.txt",
		Metadata: map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatalf("CreateFile live: %v", err)
	}
	if live.Metadata["k"] != "v" {
		t.Fatalf("live metadata = %#v", live.Metadata)
	}
}
