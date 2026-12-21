package store_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type recordingObjectDeleter struct {
	mu     sync.Mutex
	calls  []string
	failOn map[string]error
}

func newRecordingObjectDeleter() *recordingObjectDeleter {
	return &recordingObjectDeleter{failOn: map[string]error{}}
}

func (d *recordingObjectDeleter) DeleteFileObject(_ context.Context, storedURL string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, storedURL)
	if err := d.failOn[storedURL]; err != nil {
		return err
	}
	return nil
}

func (d *recordingObjectDeleter) callsCopy() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

func (d *recordingObjectDeleter) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = nil
}

func TestDocumentStoreDeleteSubtreeCascadesFilesAndObjects(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	for _, hash := range []string{"h_doc1", "h_doc2", "h_folder", "h_soft", "h_bob"} {
		insertGlobalFile(t, hash, "alice")
	}
	insertFileRow(t, fileFixture{
		ID: "f_doc1", UserID: "alice", FileHash: "h_doc1", URL: "files/alice/doc1.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "f_doc2", UserID: "alice", FileHash: "h_doc2", URL: "files/alice/doc2.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "f_soft", UserID: "alice", FileHash: "h_soft", URL: "files/alice/soft.pdf",
		IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{
		ID: "f_bob", UserID: "bob", FileHash: "h_bob", URL: "files/bob/keep.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "f_no_hash", UserID: "alice", URL: "files/alice/no-hash.pdf",
	})
	insertDocument(t, documentFixture{
		ID: "folder", UserID: "alice", FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "doc1", UserID: "alice", ParentID: "folder", FileID: "f_doc1",
		SourceType: "file",
	})
	insertDocument(t, documentFixture{
		ID: "doc2", UserID: "alice", ParentID: "folder", FileID: "f_doc2",
	})
	insertDocument(t, documentFixture{
		ID: "doc_soft_file", UserID: "alice", ParentID: "folder", FileID: "f_soft",
	})
	insertDocument(t, documentFixture{
		ID: "doc_no_hash", UserID: "alice", ParentID: "folder", FileID: "f_no_hash",
	})
	insertDocument(t, documentFixture{
		ID: "doc_bob", UserID: "bob", FileID: "f_bob",
	})
	// The folder-anchored file is not referenced by any document.
	insertFileRow(t, fileFixture{
		ID: "f_folder_orphan", UserID: "alice", FileHash: "h_folder",
		URL: "files/alice/folder-orphan.pdf", ParentID: "folder",
	})
	// Make the folder-anchored file share h_folder with the unreferenced one
	// so the global file stays referenced and only the row cascade is tested
	// for the orphan; f_folder itself is deleted by the row cascade below.

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	affected, err := alice.DeleteSubtree(ctx, "folder", store.DocumentDeleteOptions{
		ObjectDeleter: deleter,
	})
	if err != nil {
		t.Fatalf("DeleteSubtree: %v", err)
	}
	if affected != 5 {
		t.Fatalf("DeleteSubtree affected = %d, want 5", affected)
	}
	for _, id := range []string{"folder", "doc1", "doc2", "doc_soft_file", "doc_no_hash"} {
		if existsInDB(t, id) {
			t.Fatalf("document %s survived delete", id)
		}
	}
	for _, id := range []string{"f_doc1", "f_doc2", "f_folder_orphan", "f_no_hash"} {
		if got := countRows(t, "files", "id = $1", id); got != 0 {
			t.Fatalf("file %s survived delete (count=%d)", id, got)
		}
	}
	if got := countRows(t, "files", "id = 'f_soft'"); got != 1 {
		t.Fatalf("soft-deleted file row count = %d, want 1 (not hard-deleted)", got)
	}
	if got := countRows(t, "files", "id = 'f_bob'"); got != 1 {
		t.Fatalf("bob file row count = %d, want 1", got)
	}
	for _, hash := range []string{"h_doc1", "h_doc2"} {
		if got := countRows(t, "global_files", "hash_id = $1", hash); got != 0 {
			t.Fatalf("global file %s survived delete", hash)
		}
	}
	for _, hash := range []string{"h_folder"} {
		if got := countRows(t, "global_files", "hash_id = $1", hash); got != 0 {
			t.Fatalf("global file %s survived delete", hash)
		}
	}
	if got := countRows(t, "global_files", "hash_id = 'h_soft'"); got != 1 {
		t.Fatalf("soft-deleted file global row count = %d, want 1", got)
	}
	if got := countRows(t, "global_files", "hash_id = 'h_bob'"); got != 1 {
		t.Fatalf("bob global row count = %d, want 1", got)
	}
	calls := deleter.callsCopy()
	slices.Sort(calls)
	wantCalls := []string{
		"files/alice/doc1.pdf",
		"files/alice/doc2.pdf",
		"files/alice/folder-orphan.pdf",
	}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("object delete calls = %v, want %v", calls, wantCalls)
	}
	// Deleting again is idempotent: no document/file/object work happens.
	deleter.reset()
	if affected, err := alice.DeleteSubtree(ctx, "folder", store.DocumentDeleteOptions{
		ObjectDeleter: deleter,
	}); err != nil || affected != 0 {
		t.Fatalf("repeat DeleteSubtree = (%d, %v), want (0, nil)", affected, err)
	}
	if calls := deleter.callsCopy(); len(calls) != 0 {
		t.Fatalf("repeat DeleteSubtree called object deleter: %v", calls)
	}
}

func TestDocumentStoreDeleteSubtreeObjectFailureRollsBackAndRetries(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertGlobalFile(t, "h1", "alice")
	insertGlobalFile(t, "h2", "alice")
	insertFileRow(t, fileFixture{ID: "f1", UserID: "alice", FileHash: "h1", URL: "files/alice/one.pdf"})
	insertFileRow(t, fileFixture{ID: "f2", UserID: "alice", FileHash: "h2", URL: "files/alice/two.pdf"})
	insertDocument(t, documentFixture{ID: "folder", UserID: "alice", FileType: store.DocumentFolderFileType})
	insertDocument(t, documentFixture{ID: "doc1", UserID: "alice", ParentID: "folder", FileID: "f1"})
	insertDocument(t, documentFixture{ID: "doc2", UserID: "alice", ParentID: "folder", FileID: "f2"})

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	deleter.failOn["files/alice/two.pdf"] = errors.New("storage delete failed")
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	_, err := alice.DeleteSubtree(ctx, "folder", store.DocumentDeleteOptions{ObjectDeleter: deleter})
	var cleanupErr *store.ObjectCleanupError
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("DeleteSubtree failure = %v, want ObjectCleanupError", err)
	}
	for _, id := range []string{"folder", "doc1", "doc2"} {
		if !existsInDB(t, id) {
			t.Fatalf("document %s was deleted despite object cleanup failure", id)
		}
	}
	for _, id := range []string{"f1", "f2"} {
		if got := countRows(t, "files", "id = $1", id); got != 1 {
			t.Fatalf("file %s count after rollback = %d, want 1", id, got)
		}
	}
	for _, hash := range []string{"h1", "h2"} {
		if got := countRows(t, "global_files", "hash_id = $1", hash); got != 1 {
			t.Fatalf("global file %s count after rollback = %d, want 1", hash, got)
		}
	}

	deleter.failOn = map[string]error{}
	deleter.reset()
	affected, err := alice.DeleteSubtree(ctx, "folder", store.DocumentDeleteOptions{ObjectDeleter: deleter})
	if err != nil || affected != 3 {
		t.Fatalf("retry DeleteSubtree = (%d, %v), want (3, nil)", affected, err)
	}
	if existsInDB(t, "folder") || existsInDB(t, "doc1") || existsInDB(t, "doc2") ||
		countRows(t, "files", "id IN ('f1', 'f2')") != 0 {
		t.Fatal("retry did not delete documents and files")
	}
	calls := deleter.callsCopy()
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"files/alice/one.pdf", "files/alice/two.pdf"}) {
		t.Fatalf("retry object calls = %v", calls)
	}
}

func TestDocumentStoreDeleteSubtreeScopeSoftDeleteAndPurge(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertGlobalFile(t, "h_alice", "alice")
	insertGlobalFile(t, "h_bob", "bob")
	insertGlobalFile(t, "h_ws_private", "bob")
	insertGlobalFile(t, "h_purge", "alice")
	insertFileRow(t, fileFixture{ID: "f_alice", UserID: "alice", FileHash: "h_alice", URL: "files/alice/a.pdf"})
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", FileHash: "h_bob", URL: "files/bob/b.pdf"})
	insertFileRow(t, fileFixture{
		ID: "f_ws_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileHash: "h_ws_private", URL: "files/ws1/bob-private.pdf",
	})
	insertFileRow(t, fileFixture{
		ID: "f_purge", UserID: "alice", FileHash: "h_purge", URL: "files/alice/purge.pdf",
		IsDeleted: boolPtr(true), DeletedAt: timePtr(-1),
	})
	insertDocument(t, documentFixture{ID: "doc_alice", UserID: "alice", FileID: "f_alice"})
	insertDocument(t, documentFixture{ID: "doc_bob", UserID: "bob", FileID: "f_bob"})
	insertDocument(t, documentFixture{
		ID: "doc_ws_priv", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "f_ws_private",
	})
	insertDocument(t, documentFixture{
		ID: "doc_purge", UserID: "alice", FileID: "f_purge",
		IsDeleted: boolPtr(true), DeletedAt: timePtr(-1),
	})
	insertDocument(t, documentFixture{ID: "doc_ws2", UserID: "carol", WorkspaceID: ptr("ws_2")})

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	aliceWS := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

	for _, id := range []string{"doc_bob", "doc_ws_priv", "doc_ws2", "doc_purge"} {
		if affected, err := alice.DeleteSubtree(ctx, id, store.DocumentDeleteOptions{
			ObjectDeleter: deleter,
		}); err != nil || affected != 0 {
			t.Fatalf("DeleteSubtree(%s) = (%d, %v), want (0, nil)", id, affected, err)
		}
	}
	if affected, err := aliceWS.DeleteSubtree(ctx, "doc_ws_priv", store.DocumentDeleteOptions{
		ObjectDeleter: deleter,
	}); err != nil || affected != 0 {
		t.Fatalf("workspace DeleteSubtree(private other) = (%d, %v), want (0, nil)", affected, err)
	}
	if calls := deleter.callsCopy(); len(calls) != 0 {
		t.Fatalf("out-of-scope/soft-deleted delete called object deleter: %v", calls)
	}
	if !existsInDB(t, "doc_bob") || countRows(t, "files", "id = 'f_bob'") != 1 ||
		!existsInDB(t, "doc_ws_priv") || countRows(t, "files", "id = 'f_ws_private'") != 1 ||
		!existsInDB(t, "doc_purge") {
		t.Fatal("scoped or soft-deleted rows were touched")
	}

	// Recycle-bin purge includes the soft-deleted document and file row and
	// removes the object.
	affected, err := alice.PurgeSubtree(ctx, "doc_purge", store.DocumentDeleteOptions{
		ObjectDeleter: deleter,
	})
	if err != nil || affected != 1 {
		t.Fatalf("PurgeSubtree = (%d, %v), want (1, nil)", affected, err)
	}
	if existsInDB(t, "doc_purge") || countRows(t, "files", "id = 'f_purge'") != 0 ||
		countRows(t, "global_files", "hash_id = 'h_purge'") != 0 {
		t.Fatal("PurgeSubtree left soft-deleted rows behind")
	}
	if calls := deleter.callsCopy(); !slices.Equal(calls, []string{"files/alice/purge.pdf"}) {
		t.Fatalf("PurgeSubtree object calls = %v", calls)
	}

	// A live document whose file is soft-deleted removes the document only;
	// the soft-deleted file row/object stay for the file recycle bin.
	if affected, err := alice.DeleteSubtree(ctx, "doc_alice", store.DocumentDeleteOptions{
		ObjectDeleter: deleter,
	}); err != nil || affected != 1 {
		t.Fatalf("DeleteSubtree(doc_alice) = (%d, %v)", affected, err)
	}
	if countRows(t, "files", "id = 'f_alice'") != 0 {
		t.Fatal("live file row survived document delete")
	}
	if !strings.Contains(strings.Join(deleter.callsCopy(), ","), "files/alice/a.pdf") {
		t.Fatal("live file object was not deleted")
	}
}

func TestKnowledgeBaseStoreDeleteCascadesExclusiveFilesAndObjects(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb1", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb2", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_bob", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws2", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	for _, hash := range []string{"h1", "h2", "h_shared", "h_soft", "h_bob", "h_ws"} {
		insertGlobalFile(t, hash, "alice")
	}
	insertFileRow(t, fileFixture{ID: "f1", UserID: "alice", FileHash: "h1", URL: "files/alice/kb1.pdf"})
	insertFileRow(t, fileFixture{ID: "f2", UserID: "alice", FileHash: "h2", URL: "files/alice/kb2.pdf"})
	insertFileRow(t, fileFixture{ID: "f_shared", UserID: "alice", FileHash: "h_shared", URL: "files/alice/shared.pdf"})
	insertFileRow(t, fileFixture{
		ID: "f_soft", UserID: "alice", FileHash: "h_soft", URL: "files/alice/soft.pdf",
		IsDeleted: boolPtr(true),
	})
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", FileHash: "h_bob", URL: "files/bob/b.pdf"})
	insertFileRow(t, fileFixture{ID: "f_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public", FileHash: "h_ws", URL: "files/alice/ws.pdf"})
	insertKnowledgeBaseFile(t, "kb1", "f1", "alice", nil)
	insertKnowledgeBaseFile(t, "kb1", "f2", "alice", nil)
	insertKnowledgeBaseFile(t, "kb1", "f_shared", "alice", nil)
	insertKnowledgeBaseFile(t, "kb2", "f_shared", "alice", nil)
	insertKnowledgeBaseFile(t, "kb1", "f_soft", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_bob", "f_bob", "bob", nil)
	insertKnowledgeBaseFile(t, "kb_ws", "f_ws", "alice", ptr("ws_1"))
	insertDocument(t, documentFixture{ID: "doc_kb1", UserID: "alice", KnowledgeBaseID: "kb1"})

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", DeleteOptions: store.KnowledgeBaseDeleteOptions{ObjectDeleter: deleter},
	})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", DeleteOptions: store.KnowledgeBaseDeleteOptions{ObjectDeleter: deleter},
	})
	carolWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws_2"), DeleteOptions: store.KnowledgeBaseDeleteOptions{ObjectDeleter: deleter},
	})

	// Cross-user and cross-workspace deletes touch nothing.
	if affected, err := bob.Delete(ctx, "kb1"); err != nil || affected != 0 {
		t.Fatalf("bob Delete(kb1) = (%d, %v)", affected, err)
	}
	if affected, err := carolWS2.Delete(ctx, "kb_ws"); err != nil || affected != 0 {
		t.Fatalf("carol Delete(kb_ws) = (%d, %v)", affected, err)
	}
	if calls := deleter.callsCopy(); len(calls) != 0 {
		t.Fatalf("out-of-scope KB delete called object deleter: %v", calls)
	}

	affected, err := alice.Delete(ctx, "kb1")
	if err != nil || affected != 1 {
		t.Fatalf("alice Delete(kb1) = (%d, %v)", affected, err)
	}
	if countRows(t, "knowledge_bases", "id = 'kb1'") != 0 {
		t.Fatal("kb1 survived delete")
	}
	for _, id := range []string{"f1", "f2"} {
		if countRows(t, "files", "id = $1", id) != 0 {
			t.Fatalf("exclusive file %s survived KB delete", id)
		}
	}
	for _, hash := range []string{"h1", "h2"} {
		if countRows(t, "global_files", "hash_id = $1", hash) != 0 {
			t.Fatalf("global file %s survived KB delete", hash)
		}
	}
	if countRows(t, "files", "id = 'f_shared'") != 1 ||
		countRows(t, "global_files", "hash_id = 'h_shared'") != 1 ||
		countRows(t, "knowledge_base_files", "file_id = 'f_shared'") != 1 {
		t.Fatal("shared file was removed by deleting one KB")
	}
	if countRows(t, "files", "id = 'f_soft'") != 1 ||
		countRows(t, "global_files", "hash_id = 'h_soft'") != 1 {
		t.Fatal("soft-deleted file was hard-deleted by KB delete")
	}
	if countRows(t, "files", "id = 'f_bob'") != 1 {
		t.Fatal("bob file was deleted")
	}
	var docKB string
	if err := testDB.QueryRowContext(ctx, `SELECT COALESCE(knowledge_base_id, '') FROM documents WHERE id = 'doc_kb1'`).Scan(&docKB); err != nil {
		t.Fatalf("query detached document: %v", err)
	}
	if docKB != "" {
		t.Fatalf("document knowledge_base_id = %q, want empty", docKB)
	}
	calls := deleter.callsCopy()
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"files/alice/kb1.pdf", "files/alice/kb2.pdf"}) {
		t.Fatalf("KB delete object calls = %v", calls)
	}
	deleter.reset()
	if affected, err := alice.Delete(ctx, "kb1"); err != nil || affected != 0 {
		t.Fatalf("repeat KB delete = (%d, %v), want (0, nil)", affected, err)
	}
	if calls := deleter.callsCopy(); len(calls) != 0 {
		t.Fatalf("repeat KB delete called object deleter: %v", calls)
	}

	// DeleteAll removes files exclusively linked to the deleted KBs while
	// leaving files linked to a trashed KB or another scope untouched.
	if affected, err := alice.Delete(ctx, "kb2"); err != nil || affected != 1 {
		t.Fatalf("alice Delete(kb2) = (%d, %v)", affected, err)
	}
	// Deleting kb2 re-evaluated f_shared after kb1 was gone, so it is now
	// exclusive and removed with its object.
	if countRows(t, "files", "id = 'f_shared'") != 0 ||
		countRows(t, "global_files", "hash_id = 'h_shared'") != 0 {
		t.Fatal("f_shared was not removed after its last KB link was deleted")
	}
}

func TestKnowledgeBaseStoreDeleteObjectFailureRollsBackAndRetries(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb1", UserID: "alice"})
	insertGlobalFile(t, "h1", "alice")
	insertGlobalFile(t, "h2", "alice")
	insertFileRow(t, fileFixture{ID: "f1", UserID: "alice", FileHash: "h1", URL: "files/alice/one.pdf"})
	insertFileRow(t, fileFixture{ID: "f2", UserID: "alice", FileHash: "h2", URL: "files/alice/two.pdf"})
	insertKnowledgeBaseFile(t, "kb1", "f1", "alice", nil)
	insertKnowledgeBaseFile(t, "kb1", "f2", "alice", nil)

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	deleter.failOn["files/alice/two.pdf"] = errors.New("storage failed")
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", DeleteOptions: store.KnowledgeBaseDeleteOptions{ObjectDeleter: deleter},
	})
	_, err := alice.Delete(ctx, "kb1")
	var cleanupErr *store.ObjectCleanupError
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("Delete failure = %v, want ObjectCleanupError", err)
	}
	if countRows(t, "knowledge_bases", "id = 'kb1'") != 1 {
		t.Fatal("KB row was deleted despite object failure")
	}
	for _, id := range []string{"f1", "f2"} {
		if countRows(t, "files", "id = $1", id) != 1 {
			t.Fatalf("file %s row rollback failed", id)
		}
	}
	for _, hash := range []string{"h1", "h2"} {
		if countRows(t, "global_files", "hash_id = $1", hash) != 1 {
			t.Fatalf("global file %s rollback failed", hash)
		}
	}
	if countRows(t, "knowledge_base_files", "knowledge_base_id = 'kb1'") != 2 {
		t.Fatal("KB links rollback failed")
	}

	deleter.failOn = map[string]error{}
	deleter.reset()
	affected, err := alice.Delete(ctx, "kb1")
	if err != nil || affected != 1 {
		t.Fatalf("retry Delete = (%d, %v), want (1, nil)", affected, err)
	}
	if countRows(t, "knowledge_bases", "id = 'kb1'") != 0 ||
		countRows(t, "files", "id IN ('f1', 'f2')") != 0 {
		t.Fatal("retry did not delete KB and files")
	}
	calls := deleter.callsCopy()
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"files/alice/one.pdf", "files/alice/two.pdf"}) {
		t.Fatalf("retry KB object calls = %v", calls)
	}
}

func TestKnowledgeBaseStoreDeleteAllAndPurgeScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_a", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_b", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_c", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_trashed", UserID: "alice", IsDeleted: boolPtr(true), DeletedAt: timePtr(-1),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_bob", UserID: "bob"})
	for _, hash := range []string{"h_ab", "h_c", "h_trashed", "h_bob"} {
		insertGlobalFile(t, hash, "alice")
	}
	insertFileRow(t, fileFixture{ID: "f_ab", UserID: "alice", FileHash: "h_ab", URL: "files/alice/ab.pdf"})
	insertFileRow(t, fileFixture{ID: "f_c", UserID: "alice", FileHash: "h_c", URL: "files/alice/c.pdf"})
	insertFileRow(t, fileFixture{ID: "f_trashed", UserID: "alice", FileHash: "h_trashed", URL: "files/alice/trashed.pdf"})
	insertFileRow(t, fileFixture{ID: "f_bob", UserID: "bob", FileHash: "h_bob", URL: "files/bob/b.pdf"})
	insertKnowledgeBaseFile(t, "kb_a", "f_ab", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_b", "f_ab", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_c", "f_c", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_trashed", "f_trashed", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_bob", "f_bob", "bob", nil)

	ctx := testContext(t)
	deleter := newRecordingObjectDeleter()
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", DeleteOptions: store.KnowledgeBaseDeleteOptions{ObjectDeleter: deleter},
	})
	affected, err := alice.DeleteAll(ctx)
	if err != nil || affected != 3 {
		t.Fatalf("DeleteAll = (%d, %v), want (3, nil)", affected, err)
	}
	if countRows(t, "files", "id IN ('f_ab', 'f_c')") != 0 {
		t.Fatal("DeleteAll left files exclusively linked to deleted KBs")
	}
	if countRows(t, "files", "id = 'f_trashed'") != 1 ||
		countRows(t, "global_files", "hash_id = 'h_trashed'") != 1 ||
		countRows(t, "knowledge_bases", "id = 'kb_trashed'") != 1 {
		t.Fatal("DeleteAll touched a trashed KB's file or the trashed KB")
	}
	if countRows(t, "files", "id = 'f_bob'") != 1 ||
		countRows(t, "global_files", "hash_id = 'h_bob'") != 1 ||
		countRows(t, "knowledge_bases", "id = 'kb_bob'") != 1 {
		t.Fatal("DeleteAll touched another user's rows")
	}
	calls := deleter.callsCopy()
	slices.Sort(calls)
	if !slices.Equal(calls, []string{"files/alice/ab.pdf", "files/alice/c.pdf"}) {
		t.Fatalf("DeleteAll object calls = %v", calls)
	}

	deleter.reset()
	purged, err := alice.Purge(ctx, "kb_trashed")
	if err != nil || purged != 1 {
		t.Fatalf("Purge = (%d, %v), want (1, nil)", purged, err)
	}
	if countRows(t, "knowledge_bases", "id = 'kb_trashed'") != 0 ||
		countRows(t, "files", "id = 'f_trashed'") != 0 ||
		countRows(t, "global_files", "hash_id = 'h_trashed'") != 0 {
		t.Fatal("Purge left trashed KB/file rows")
	}
	if calls := deleter.callsCopy(); !slices.Equal(calls, []string{"files/alice/trashed.pdf"}) {
		t.Fatalf("Purge object calls = %v", calls)
	}
}
