package store_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func countRows(t *testing.T, table string, where string, args ...any) int {
	t.Helper()
	query := `SELECT count(*) FROM ` + table
	if where != "" {
		query += ` WHERE ` + where
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func releasedFileIDs(result store.FileHardDeleteResult) []string {
	ids := make([]string, 0, len(result.Released))
	for _, file := range result.Released {
		ids = append(ids, file.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestFileWriteStoreHardDeleteCascadeAndGlobalFiles(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertKnowledgeBase(t, "kb_1", "alice", nil)
	insertGlobalFile(t, "hash_target", "alice")
	insertGlobalFile(t, "hash_shared", "alice")
	insertGlobalFile(t, "hash_emoji", "alice")

	chunkTaskID := uuid.NewString()
	embeddingTaskID := uuid.NewString()
	insertAsyncTaskRow(t, chunkTaskID, "alice", nil, map[string]any{}, nil)
	insertAsyncTaskRow(t, embeddingTaskID, "alice", nil, map[string]any{}, nil)

	insertFileRow(t, fileFixture{
		ID: "file_target", UserID: "alice", Name: "target.pdf",
		FileHash: "hash_target", ChunkTaskID: chunkTaskID, EmbeddingTaskID: embeddingTaskID,
	})
	insertKnowledgeBaseFile(t, "kb_1", "file_target", "alice", nil)
	insertFileRow(t, fileFixture{
		ID: "file_shared_1", UserID: "alice", Name: "shared-1.pdf", FileHash: "hash_shared",
	})
	insertFileRow(t, fileFixture{
		ID: "file_shared_2", UserID: "alice", Name: "shared-2.pdf", FileHash: "hash_shared",
	})
	insertFileRow(t, fileFixture{
		ID: "file_emoji", UserID: "alice", Name: "emoji.png", FileHash: "hash_emoji",
	})
	insertFileRow(t, fileFixture{
		ID: "file_no_hash", UserID: "alice", Name: "local.txt",
	})

	insertDocument(t, documentFixture{
		ID: "doc_mirror", UserID: "alice", FileID: "file_target", SourceType: "file",
	})
	insertDocument(t, documentFixture{
		ID: "doc_manual", UserID: "alice", FileID: "file_target", SourceType: "api",
	})

	chunkOne := uuid.NewString()
	chunkTwo := uuid.NewString()
	execSQL(t, `INSERT INTO chunks (id, text, user_id) VALUES
		($1::uuid, 'one', 'alice'), ($2::uuid, 'two', 'alice')`, chunkOne, chunkTwo)
	execSQL(t, `INSERT INTO file_chunks (file_id, chunk_id, user_id) VALUES
		('file_target', $1::uuid, 'alice'), ('file_target', $2::uuid, 'alice')`, chunkOne, chunkTwo)
	execSQL(t, `INSERT INTO embeddings (chunk_id, user_id) VALUES ($1::uuid, 'alice')`, chunkOne)
	execSQL(t, `INSERT INTO document_chunks (document_id, chunk_id, user_id) VALUES
		('doc_mirror', $1::uuid, 'alice')`, chunkOne)
	execSQL(t, `INSERT INTO file_uploads
		(id, user_id, pathname, size, status, file_id, expires_at)
		VALUES (gen_random_uuid(), 'alice', 'files/target.pdf', 42, 'settled',
		        'file_target', now() + interval '1 hour')`)
	execSQL(t, `INSERT INTO emoji_packs (id, scope, user_id, kind, title)
		VALUES ('pack_1', 'user', 'alice', 'custom', 'Pack')`)
	execSQL(t, `INSERT INTO custom_emojis (id, pack_id, file_hash, name)
		VALUES ('emoji_1', 'pack_1', 'hash_emoji', 'smile')`)

	// Soft deletion retains the row and its KB link.
	softStore := newFileWriteStore("alice", nil, nil)
	if affected, err := softStore.DeleteFile(testContext(t), "file_target"); err != nil || affected != 1 {
		t.Fatalf("soft DeleteFile = (%d, %v), want (1, nil)", affected, err)
	}
	if count := countRows(t, "files", "id = $1", "file_target"); count != 1 {
		t.Fatalf("soft-deleted target row count = %d, want 1", count)
	}
	if count := countRows(t, "knowledge_base_files", "file_id = $1", "file_target"); count != 1 {
		t.Fatalf("soft delete changed KB link count = %d, want 1", count)
	}
	execSQL(t, `UPDATE files SET is_deleted = NULL, deleted_at = NULL WHERE id = 'file_target'`)

	alice := newFileWriteStore("alice", nil, nil)
	ctx := testContext(t)
	result, err := alice.HardDeleteFile(ctx, "file_target")
	if err != nil {
		t.Fatalf("HardDeleteFile: %v", err)
	}
	if result.Deleted != 1 || result.GlobalFilesDeleted != 1 ||
		!slices.Equal(releasedFileIDs(result), []string{"file_target"}) {
		t.Fatalf("HardDeleteFile result = %+v, released=%v", result, releasedFileIDs(result))
	}

	for _, tc := range []struct {
		table string
		where string
		args  []any
	}{
		{"files", "id = $1", []any{"file_target"}},
		{"knowledge_base_files", "file_id = $1", []any{"file_target"}},
		{"chunks", "id IN ($1::uuid, $2::uuid)", []any{chunkOne, chunkTwo}},
		{"file_chunks", "file_id = $1", []any{"file_target"}},
		{"embeddings", "chunk_id = $1::uuid", []any{chunkOne}},
		{"document_chunks", "chunk_id = $1::uuid", []any{chunkOne}},
		{"documents", "id = $1", []any{"doc_mirror"}},
		{"async_tasks", "id IN ($1::uuid, $2::uuid)", []any{chunkTaskID, embeddingTaskID}},
		{"global_files", "hash_id = $1", []any{"hash_target"}},
	} {
		if count := countRows(t, tc.table, tc.where, tc.args...); count != 0 {
			t.Fatalf("%s still has %d matching rows", tc.table, count)
		}
	}
	if count := countRows(t, "documents", "id = $1 AND file_id IS NULL", "doc_manual"); count != 1 {
		t.Fatalf("manual document was deleted or kept file_id: count=%d", count)
	}
	if count := countRows(t, "file_uploads", "file_id IS NULL"); count != 1 {
		t.Fatalf("file_uploads file_id was not set NULL: count=%d", count)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_shared'"); count != 1 {
		t.Fatalf("shared global file count = %d, want 1", count)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_emoji'"); count != 1 {
		t.Fatalf("emoji-referenced global file count = %d, want 1", count)
	}

	repeated, err := alice.HardDeleteFile(ctx, "file_target")
	if err != nil || repeated.Deleted != 0 {
		t.Fatalf("repeated HardDeleteFile = (%+v, %v), want 0", repeated, err)
	}

	batch, err := alice.HardDeleteFiles(ctx, []string{
		"file_shared_1", "file_shared_2", "file_emoji", "file_shared_1", "missing",
	})
	if err != nil {
		t.Fatalf("HardDeleteFiles batch: %v", err)
	}
	if batch.Deleted != 3 || batch.GlobalFilesDeleted != 1 ||
		!slices.Equal(releasedFileIDs(batch), []string{"file_shared_1", "file_shared_2"}) {
		t.Fatalf("batch result = %+v, released=%v", batch, releasedFileIDs(batch))
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_shared'"); count != 0 {
		t.Fatalf("unreferenced shared global file count = %d, want 0", count)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_emoji'"); count != 1 {
		t.Fatalf("emoji-referenced global file was removed")
	}
	if count := countRows(t, "custom_emojis", "id = 'emoji_1'"); count != 1 {
		t.Fatalf("custom emoji row count = %d, want 1", count)
	}

	noHash, err := alice.HardDeleteFile(ctx, "file_no_hash")
	if err != nil {
		t.Fatalf("HardDeleteFile no hash: %v", err)
	}
	if noHash.Deleted != 1 || noHash.GlobalFilesDeleted != 0 || len(noHash.Released) != 0 {
		t.Fatalf("no-hash delete result = %+v", noHash)
	}
}

func TestFileWriteStoreHardDeleteScopeAndGlobalFileOption(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertGlobalFile(t, "hash_keep", "alice")
	insertGlobalFile(t, "hash_drop", "alice")

	insertFileRow(t, fileFixture{ID: "personal_alice", UserID: "alice", FileHash: "hash_keep"})
	insertFileRow(t, fileFixture{ID: "personal_bob", UserID: "bob"})
	insertFileRow(t, fileFixture{
		ID: "personal_deleted", UserID: "alice", IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{
		ID: "personal_agent_share", UserID: "alice",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_bob_private_2", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "ws1_agent_share", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
	})
	insertFileRow(t, fileFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "file_hash_drop", UserID: "alice", FileHash: "hash_drop"})

	ctx := testContext(t)
	alicePersonal := newFileWriteStore("alice", nil, nil)
	for _, id := range []string{
		"personal_bob", "personal_deleted", "personal_agent_share",
		"ws1_alice_public", "missing",
	} {
		result, err := alicePersonal.HardDeleteFile(ctx, id)
		if err != nil || result.Deleted != 0 {
			t.Fatalf("personal HardDeleteFile(%q) = (%+v, %v), want 0", id, result, err)
		}
	}
	if result, err := alicePersonal.HardDeleteFile(ctx, "personal_alice",
		store.FileHardDeleteOptions{RemoveGlobalFile: boolPtr(false)},
	); err != nil || result.Deleted != 1 || result.GlobalFilesDeleted != 0 ||
		len(result.Released) != 0 {
		t.Fatalf("KeepGlobalFiles delete = (%+v, %v)", result, err)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_keep'"); count != 1 {
		t.Fatalf("global file removed despite RemoveGlobalFile=false")
	}
	if result, err := alicePersonal.HardDeleteFile(ctx, "file_hash_drop"); err != nil ||
		result.Deleted != 1 || result.GlobalFilesDeleted != 1 ||
		!slices.Equal(releasedFileIDs(result), []string{"file_hash_drop"}) {
		t.Fatalf("RemoveGlobalFile=true delete = (%+v, %v)", result, err)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_drop'"); count != 0 {
		t.Fatalf("global file not removed with default option")
	}

	bobWS := newFileWriteStore("bob", ptr("ws_1"), nil)
	restricted, err := bobWS.HardDeleteFiles(ctx, []string{
		"ws1_alice_public", "ws1_bob_public", "ws1_alice_private", "ws1_bob_private",
		"ws1_agent_share", "personal_bob", "ws2_carol_public",
	}, store.FileHardDeleteOptions{RestrictToCreator: true})
	if err != nil || restricted.Deleted != 2 {
		t.Fatalf("restricted workspace delete = (%+v, %v), want 2", restricted, err)
	}
	if count := countRows(t, "files", "id = 'ws1_alice_public'"); count != 1 {
		t.Fatalf("restricted delete removed another creator's row")
	}

	unrestricted, err := bobWS.HardDeleteFiles(ctx, []string{
		"ws1_alice_public", "ws1_alice_private", "ws1_bob_public",
		"ws1_agent_share", "ws2_carol_public",
	})
	if err != nil || unrestricted.Deleted != 1 {
		t.Fatalf("unrestricted workspace delete = (%+v, %v), want 1", unrestricted, err)
	}
	for _, id := range []string{
		"ws1_alice_private", "ws1_bob_private_2", "ws1_agent_share", "ws2_carol_public",
	} {
		if count := countRows(t, "files", "id = $1", id); count != 1 {
			t.Fatalf("workspace delete removed out-of-scope row %q", id)
		}
	}

	aliceWS := newFileWriteStore("alice", ptr("ws_1"), nil)
	if result, err := aliceWS.HardDeleteFiles(ctx, []string{
		"ws1_alice_private", "ws1_bob_private_2", "ws1_agent_share",
	}); err != nil || result.Deleted != 1 {
		t.Fatalf("alice workspace delete = (%+v, %v), want 1", result, err)
	}
	if count := countRows(t, "files", "id = 'ws1_bob_private_2'"); count != 1 {
		t.Fatalf("alice deleted bob's private workspace row")
	}
	if count := countRows(t, "files", "id = 'ws1_agent_share'"); count != 1 {
		t.Fatalf("agentShare row was deleted")
	}
	if count := countRows(t, "files", "id = 'personal_bob'"); count != 1 {
		t.Fatalf("personal bob row was deleted")
	}
}

func TestFileWriteStoreHardDeleteNilDBAndContext(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFileRow(t, fileFixture{ID: "file_ctx", UserID: "alice"})

	ctx := testContext(t)
	nilStores := []*store.FileWriteStore{
		nil,
		store.NewFileWriteStore(nil, store.FileWriteStoreOptions{UserID: "alice"}),
	}
	for i, s := range nilStores {
		if _, err := s.HardDeleteFile(ctx, "file_ctx"); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] HardDeleteFile error = %v, want ErrNilDB", i, err)
		}
		if _, err := s.HardDeleteFiles(ctx, []string{"file_ctx"}); !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("store[%d] HardDeleteFiles error = %v, want ErrNilDB", i, err)
		}
	}

	closedDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open probe db: %v", err)
	}
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close probe db: %v", err)
	}
	closedStore := store.NewFileWriteStore(closedDB, store.FileWriteStoreOptions{UserID: "alice"})
	if result, err := closedStore.HardDeleteFiles(ctx, nil); err != nil || result.Deleted != 0 {
		t.Fatalf("empty HardDeleteFiles on closed pool = (%+v, %v)", result, err)
	}
	if _, err := closedStore.HardDeleteFiles(ctx, []string{"file_ctx"}); err == nil {
		t.Fatal("non-empty HardDeleteFiles on closed pool unexpectedly succeeded")
	}

	working := newFileWriteStore("alice", nil, nil)
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := working.HardDeleteFile(canceledCtx, "file_ctx"); !errors.Is(err, context.Canceled) ||
		result.Deleted != 0 {
		t.Fatalf("canceled HardDeleteFile = (%+v, %v), want context.Canceled", result, err)
	}
	if result, err := working.HardDeleteFiles(canceledCtx, nil); err != nil || result.Deleted != 0 {
		t.Fatalf("canceled empty HardDeleteFiles = (%+v, %v), want 0, nil", result, err)
	}
	if count := countRows(t, "files", "id = 'file_ctx'"); count != 1 {
		t.Fatalf("canceled hard delete removed the row")
	}
}

type recordingFileObjectDeleter struct {
	urls    []string
	failURL string
	failErr error
}

func (d *recordingFileObjectDeleter) DeleteFileObject(
	_ context.Context,
	storedURL string,
) error {
	if d.failURL != "" && storedURL == d.failURL {
		return d.failErr
	}
	d.urls = append(d.urls, storedURL)
	return nil
}

func TestFileWriteStoreHardDeleteObjectDeleterTransactionBoundary(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertGlobalFile(t, "hash_obj_a", "alice")
	insertGlobalFile(t, "hash_obj_b", "alice")
	insertGlobalFile(t, "hash_obj_shared", "alice")
	insertGlobalFile(t, "hash_obj_internal", "alice")
	insertFileRow(t, fileFixture{
		ID: "file_obj_a", UserID: "alice", FileHash: "hash_obj_a", URL: "files/a.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "file_obj_b", UserID: "alice", FileHash: "hash_obj_b", URL: "files/b.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "file_obj_shared_1", UserID: "alice", FileHash: "hash_obj_shared", URL: "files/shared.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "file_obj_shared_2", UserID: "alice", FileHash: "hash_obj_shared", URL: "files/shared.txt",
	})
	insertFileRow(t, fileFixture{
		ID: "file_obj_internal", UserID: "alice", FileHash: "hash_obj_internal", URL: "internal://doc_1",
	})

	ctx := testContext(t)
	alice := newFileWriteStore("alice", nil, nil)
	deleter := &recordingFileObjectDeleter{
		failURL: "files/a.txt",
		failErr: errors.New("storage unavailable"),
	}
	_, err := alice.HardDeleteFile(ctx, "file_obj_a", store.FileHardDeleteOptions{
		ObjectDeleter: deleter,
	})
	var cleanupErr *store.ObjectCleanupError
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("HardDeleteFile object failure = %v, want ObjectCleanupError", err)
	}
	if cleanupErr.Error() != "knowledge/store: delete released file object" {
		t.Fatalf("ObjectCleanupError message = %q", cleanupErr.Error())
	}
	if count := countRows(t, "files", "id = 'file_obj_a'"); count != 1 {
		t.Fatalf("failed object cleanup left %d file rows, want 1", count)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_obj_a'"); count != 1 {
		t.Fatalf("failed object cleanup left %d global rows, want 1", count)
	}

	deleter.failURL = ""
	result, err := alice.HardDeleteFile(ctx, "file_obj_a", store.FileHardDeleteOptions{
		ObjectDeleter: deleter,
	})
	if err != nil || result.Deleted != 1 ||
		!slices.Equal(deleter.urls, []string{"files/a.txt"}) {
		t.Fatalf("HardDeleteFile retry = (%+v, %v), deleted urls=%v", result, err, deleter.urls)
	}

	// Batch release deduplicates identical object URLs and passes internal
	// document sources through for the adapter to skip.
	deleter.urls = nil
	batch, err := alice.HardDeleteFiles(ctx, []string{
		"file_obj_b", "file_obj_shared_1", "file_obj_shared_2",
	}, store.FileHardDeleteOptions{ObjectDeleter: deleter})
	if err != nil || batch.Deleted != 3 || len(batch.Released) != 3 {
		t.Fatalf("HardDeleteFiles batch = (%+v, %v)", batch, err)
	}
	slices.Sort(deleter.urls)
	if !slices.Equal(deleter.urls, []string{"files/b.txt", "files/shared.txt"}) {
		t.Fatalf("deleted object urls = %v", deleter.urls)
	}

	deleter.urls = nil
	removeFalse := false
	internalResult, err := alice.HardDeleteFile(ctx, "file_obj_internal", store.FileHardDeleteOptions{
		RemoveGlobalFile: &removeFalse,
		ObjectDeleter:    deleter,
	})
	if err != nil || internalResult.Deleted != 1 || len(internalResult.Released) != 0 ||
		len(deleter.urls) != 0 {
		t.Fatalf("RemoveGlobalFile=false = (%+v, %v), deleted urls=%v",
			internalResult, err, deleter.urls)
	}
	if count := countRows(t, "global_files", "hash_id = 'hash_obj_internal'"); count != 1 {
		t.Fatalf("RemoveGlobalFile=false global rows = %d, want 1", count)
	}
}
