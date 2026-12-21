package api_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

func insertCleanupFile(
	t *testing.T,
	id, userID, workspaceID, visibility, fileType, url, hash string,
	deleted bool,
) {
	t.Helper()
	execSQL(t, `INSERT INTO files
		(id, user_id, workspace_id, visibility, file_type, name, size, url, file_hash,
		 is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $1, 7, $6, $7, $8,
		        CASE WHEN $8 THEN now() ELSE NULL END)`,
		id, userID, nullableText(workspaceID), visibility, fileType, url,
		nullableText(hash), deleted)
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func insertCleanupDocument(
	t *testing.T,
	id, userID, workspaceID, visibility, fileType, parentID, fileID, kbID string,
	deleted bool,
) {
	t.Helper()
	execSQL(t, `INSERT INTO documents
		(id, user_id, workspace_id, visibility, file_type, title, filename,
		 parent_id, file_id, knowledge_base_id, slug, source_type, source,
		 total_char_count, total_line_count, is_deleted, deleted_at)
		VALUES ($1::text, $2, $3, $4, $5, $1::text, $1::text, $6, $7, $8, $1::text, 'api', 'test',
		        0, 0, $9::boolean, CASE WHEN $9::boolean THEN now() ELSE NULL END)`,
		id, userID, nullableText(workspaceID), visibility, fileType,
		nullableText(parentID), nullableText(fileID), nullableText(kbID), deleted)
}

func insertCleanupKBFile(t *testing.T, kbID, fileID, userID, workspaceID string) {
	t.Helper()
	execSQL(t, `INSERT INTO knowledge_base_files
		(knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`,
		kbID, fileID, userID, nullableText(workspaceID))
}

func seedObject(t *testing.T, memory *wiring.InMemoryObjectStorage, key string) {
	t.Helper()
	if err := memory.PutObject(context.Background(), key, strings.NewReader("data"), storage.PutOptions{}); err != nil {
		t.Fatalf("seed object %s: %v", key, err)
	}
}

func objectExists(t *testing.T, memory *wiring.InMemoryObjectStorage, key string) bool {
	t.Helper()
	_, err := memory.HeadObject(context.Background(), key)
	if err == nil {
		return true
	}
	if errors.Is(err, storage.ErrObjectNotFound) {
		return false
	}
	t.Fatalf("HeadObject %s: %v", key, err)
	return false
}

func TestKnowledgeAPIDocumentDeleteCascadesObjects(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertGlobalFileForService(t, "hash_doc1", "alice")
	insertGlobalFileForService(t, "hash_doc2", "alice")
	insertGlobalFileForService(t, "hash_folder", "alice")
	insertGlobalFileForService(t, "hash_soft", "alice")
	insertGlobalFileForService(t, "hash_keep", "alice")
	insertGlobalFileForService(t, "hash_anchor", "alice")
	insertGlobalFileForService(t, "hash_bob", "bob")

	insertCleanupFile(t, "f_doc1", "alice", "", "public", "application/pdf", "files/alice/doc1.pdf", "hash_doc1", false)
	insertCleanupFile(t, "f_doc2", "alice", "", "public", "application/pdf", "files/alice/doc2.pdf", "hash_doc2", false)
	insertCleanupFile(t, "f_soft", "alice", "", "public", "application/pdf", "files/alice/soft.pdf", "hash_soft", true)
	insertCleanupFile(t, "f_keep", "alice", "", "public", "application/pdf", "files/alice/keep.pdf", "hash_keep", false)
	insertCleanupFile(t, "f_bob", "bob", "", "public", "application/pdf", "files/bob/keep.pdf", "hash_bob", false)
	insertCleanupFile(t, "f_no_hash", "alice", "", "public", "custom/document", "files/alice/no-hash.pdf", "", false)

	insertCleanupDocument(t, "folder", "alice", "", "public", "custom/folder", "", "", "", false)
	insertCleanupDocument(t, "doc1", "alice", "", "public", "application/pdf", "folder", "f_doc1", "", false)
	insertCleanupDocument(t, "doc2", "alice", "", "public", "text/plain", "folder", "f_doc2", "", false)
	insertCleanupDocument(t, "doc_soft", "alice", "", "public", "application/pdf", "folder", "f_soft", "", false)
	insertCleanupDocument(t, "doc_no_hash", "alice", "", "public", "custom/document", "folder", "f_no_hash", "", false)
	insertCleanupDocument(t, "doc_keep", "alice", "", "public", "application/pdf", "", "f_keep", "", false)
	insertCleanupDocument(t, "doc_bob", "bob", "", "public", "application/pdf", "", "f_bob", "", false)
	// Folder-anchored file not referenced by any document.
	insertCleanupFile(t, "f_anchor", "alice", "", "public", "application/pdf", "files/alice/anchor.pdf", "hash_anchor", false)
	execSQL(t, `UPDATE files SET parent_id = 'folder' WHERE id = 'f_anchor'`)

	memory := wiring.NewInMemoryObjectStorage()
	for _, key := range []string{
		"files/alice/doc1.pdf", "files/alice/doc2.pdf", "files/alice/anchor.pdf",
		"files/alice/soft.pdf", "files/alice/keep.pdf",
		"files/bob/keep.pdf", "files/alice/no-hash.pdf",
	} {
		seedObject(t, memory, key)
	}
	faults := &deleteFaultObjectStorage{InMemoryObjectStorage: memory}
	handler := api.NewKnowledgeBaseHandler(testDB,
		api.WithKnowledgeBaseObjectStorage(faults),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, handler, browserActor(t, "alice", ""))
	bob := startServer(t, handler, browserActor(t, "bob", ""))

	// Out-of-scope delete does nothing and leaves the object.
	_, err := bob.client.DeleteDocument(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentRequest{Id: "doc1"},
	))
	requireCode(t, err, connect.CodeNotFound)
	if !objectExists(t, memory, "files/alice/doc1.pdf") {
		t.Fatal("cross-user DeleteDocument removed the object")
	}

	// Folder delete cascades documents, document fileIds and folder-anchored
	// files, removing their stored objects.
	resp, err := alice.client.DeleteDocument(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentRequest{Id: "folder"},
	))
	if err != nil || resp.Msg.GetDeleted() != 5 {
		t.Fatalf("DeleteDocument folder = (%+v, %v), want deleted=5", resp, err)
	}
	for _, id := range []string{"doc1", "doc2", "doc_soft", "doc_no_hash"} {
		if got := scalarCount(t, "documents", "id = $1", id); got != 0 {
			t.Fatalf("document %s survived delete", id)
		}
	}
	for _, id := range []string{"f_doc1", "f_doc2", "f_anchor", "f_no_hash"} {
		if got := scalarCount(t, "files", "id = $1", id); got != 0 {
			t.Fatalf("file %s survived delete", id)
		}
	}
	for _, key := range []string{
		"files/alice/doc1.pdf", "files/alice/doc2.pdf", "files/alice/anchor.pdf",
	} {
		if objectExists(t, memory, key) {
			t.Fatalf("object %s survived document cascade", key)
		}
	}
	for _, key := range []string{
		"files/alice/soft.pdf", "files/alice/keep.pdf", "files/bob/keep.pdf",
		"files/alice/no-hash.pdf",
	} {
		if !objectExists(t, memory, key) {
			t.Fatalf("object %s was wrongly deleted", key)
		}
	}
	if scalarCount(t, "files", "id = 'f_soft'") != 1 ||
		scalarCount(t, "files", "id = 'f_bob'") != 1 ||
		scalarCount(t, "files", "id = 'f_keep'") != 1 {
		t.Fatal("soft/foreign/keep file rows changed")
	}
	if scalarCount(t, "global_files", "hash_id = 'hash_keep'") != 1 ||
		scalarCount(t, "global_files", "hash_id = 'hash_soft'") != 1 ||
		scalarCount(t, "global_files", "hash_id = 'hash_bob'") != 1 {
		t.Fatal("protected global_files rows changed")
	}
	if _, err := alice.client.DeleteDocument(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentRequest{Id: "folder"},
	)); err == nil {
		t.Fatal("repeat DeleteDocument unexpectedly succeeded")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Object failure rolls back the DB rows and returns Unavailable; retry
	// completes deletion without orphaning objects.
	insertGlobalFileForService(t, "hash_r1", "alice")
	insertGlobalFileForService(t, "hash_r2", "alice")
	insertCleanupFile(t, "f_r1", "alice", "", "public", "application/pdf", "files/alice/r1.pdf", "hash_r1", false)
	insertCleanupFile(t, "f_r2", "alice", "", "public", "application/pdf", "files/alice/r2.pdf", "hash_r2", false)
	insertCleanupDocument(t, "folder_r", "alice", "", "public", "custom/folder", "", "", "", false)
	insertCleanupDocument(t, "doc_r1", "alice", "", "public", "application/pdf", "folder_r", "f_r1", "", false)
	insertCleanupDocument(t, "doc_r2", "alice", "", "public", "application/pdf", "folder_r", "f_r2", "", false)
	seedObject(t, memory, "files/alice/r1.pdf")
	seedObject(t, memory, "files/alice/r2.pdf")
	faults.failKey = "files/alice/r2.pdf"
	faults.failErr = storage.ErrOperationFailed
	_, err = alice.client.DeleteDocument(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentRequest{Id: "folder_r"},
	))
	requireCode(t, err, connect.CodeUnavailable)
	if scalarCount(t, "documents", "id IN ('folder_r', 'doc_r1', 'doc_r2')") != 3 ||
		scalarCount(t, "files", "id IN ('f_r1', 'f_r2')") != 2 ||
		scalarCount(t, "global_files", "hash_id IN ('hash_r1', 'hash_r2')") != 2 ||
		!objectExists(t, memory, "files/alice/r2.pdf") {
		t.Fatal("failed object delete did not roll back document/file state")
	}
	faults.failKey = ""
	retryResp, err := alice.client.DeleteDocument(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentRequest{Id: "folder_r"},
	))
	if err != nil || retryResp.Msg.GetDeleted() != 3 {
		t.Fatalf("DeleteDocument retry = (%+v, %v)", retryResp, err)
	}
	if objectExists(t, memory, "files/alice/r1.pdf") || objectExists(t, memory, "files/alice/r2.pdf") {
		t.Fatal("retry left document objects")
	}

	// Batch delete deduplicates and cleans both documents in one request.
	insertGlobalFileForService(t, "hash_b1", "alice")
	insertGlobalFileForService(t, "hash_b2", "alice")
	insertCleanupFile(t, "f_b1", "alice", "", "public", "application/pdf", "files/alice/b1.pdf", "hash_b1", false)
	insertCleanupFile(t, "f_b2", "alice", "", "public", "application/pdf", "files/alice/b2.pdf", "hash_b2", false)
	insertCleanupDocument(t, "doc_b1", "alice", "", "public", "application/pdf", "", "f_b1", "", false)
	insertCleanupDocument(t, "doc_b2", "alice", "", "public", "application/pdf", "", "f_b2", "", false)
	seedObject(t, memory, "files/alice/b1.pdf")
	seedObject(t, memory, "files/alice/b2.pdf")
	batchResp, err := alice.client.DeleteDocuments(ctx, connect.NewRequest(
		&knowledgev1.DeleteDocumentsRequest{Ids: []string{"doc_b1", "doc_b2", "doc_b1"}},
	))
	if err != nil || batchResp.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteDocuments = (%+v, %v)", batchResp, err)
	}
	for _, key := range []string{"files/alice/b1.pdf", "files/alice/b2.pdf"} {
		if objectExists(t, memory, key) {
			t.Fatalf("batch delete left object %s", key)
		}
	}
}

func TestKnowledgeAPIKnowledgeBaseDeleteCascadesObjects(t *testing.T) {
	resetFileServiceDB(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")
	insertKnowledgeBaseFixture(t, "kb1", "alice", "", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb2", "alice", "", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_bob", "bob", "", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_ws", "alice", "ws_1", "public", "", false)

	insertGlobalFileForService(t, "hash_k1", "alice")
	insertGlobalFileForService(t, "hash_k2", "alice")
	insertGlobalFileForService(t, "hash_shared", "alice")
	insertGlobalFileForService(t, "hash_soft", "alice")
	insertGlobalFileForService(t, "hash_other", "bob")
	insertGlobalFileForService(t, "hash_ws", "alice")
	insertCleanupFile(t, "f_k1", "alice", "", "public", "application/pdf", "files/alice/k1.pdf", "hash_k1", false)
	insertCleanupFile(t, "f_k2", "alice", "", "public", "application/pdf", "files/alice/k2.pdf", "hash_k2", false)
	insertCleanupFile(t, "f_shared", "alice", "", "public", "application/pdf", "files/alice/shared.pdf", "hash_shared", false)
	insertCleanupFile(t, "f_soft", "alice", "", "public", "application/pdf", "files/alice/soft.pdf", "hash_soft", true)
	insertCleanupFile(t, "f_other", "bob", "", "public", "application/pdf", "files/bob/other.pdf", "hash_other", false)
	insertCleanupFile(t, "f_ws", "alice", "ws_1", "public", "application/pdf", "files/alice/ws.pdf", "hash_ws", false)
	insertCleanupKBFile(t, "kb1", "f_k1", "alice", "")
	insertCleanupKBFile(t, "kb1", "f_k2", "alice", "")
	insertCleanupKBFile(t, "kb1", "f_shared", "alice", "")
	insertCleanupKBFile(t, "kb2", "f_shared", "alice", "")
	insertCleanupKBFile(t, "kb1", "f_soft", "alice", "")
	insertCleanupKBFile(t, "kb_bob", "f_other", "bob", "")
	insertCleanupKBFile(t, "kb_ws", "f_ws", "alice", "ws_1")
	insertCleanupDocument(t, "doc_kb1", "alice", "", "public", "custom/folder", "", "", "kb1", false)

	memory := wiring.NewInMemoryObjectStorage()
	for _, key := range []string{
		"files/alice/k1.pdf", "files/alice/k2.pdf", "files/alice/shared.pdf",
		"files/alice/soft.pdf", "files/bob/other.pdf", "files/alice/ws.pdf",
	} {
		seedObject(t, memory, key)
	}
	faults := &deleteFaultObjectStorage{InMemoryObjectStorage: memory}
	handler := api.NewKnowledgeBaseHandler(testDB,
		api.WithKnowledgeBaseObjectStorage(faults),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, handler, browserActor(t, "alice", ""))
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bob := startServer(t, handler, browserActor(t, "bob", ""))
	carolWS2 := startServer(t, handler, browserActor(t, "carol", "ws_2"))

	// Cross-user/cross-workspace delete is rejected and touches no object.
	_, err := bob.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb1"},
	))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carolWS2.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_ws"},
	))
	requireCode(t, err, connect.CodeNotFound)
	if !objectExists(t, memory, "files/alice/k1.pdf") {
		t.Fatal("cross-scope KB delete removed object")
	}

	resp, err := alice.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb1"},
	))
	if err != nil || resp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteKnowledgeBase kb1 = (%+v, %v)", resp, err)
	}
	for _, id := range []string{"f_k1", "f_k2"} {
		if scalarCount(t, "files", "id = $1", id) != 0 {
			t.Fatalf("exclusive file %s survived KB delete", id)
		}
	}
	if objectExists(t, memory, "files/alice/k1.pdf") || objectExists(t, memory, "files/alice/k2.pdf") {
		t.Fatal("exclusive object survived KB delete")
	}
	for _, key := range []string{
		"files/alice/shared.pdf", "files/alice/soft.pdf", "files/bob/other.pdf",
	} {
		if !objectExists(t, memory, key) {
			t.Fatalf("protected object %s was removed", key)
		}
	}
	if scalarCount(t, "files", "id = 'f_shared'") != 1 ||
		scalarCount(t, "files", "id = 'f_soft'") != 1 ||
		scalarCount(t, "files", "id = 'f_other'") != 1 {
		t.Fatal("shared/soft/foreign file rows changed")
	}
	var detachedKB string
	if err := testDB.QueryRowContext(ctx,
		`SELECT COALESCE(knowledge_base_id, '') FROM documents WHERE id = 'doc_kb1'`,
	).Scan(&detachedKB); err != nil || detachedKB != "" {
		t.Fatalf("document detached KB = %q, err=%v", detachedKB, err)
	}
	_, err = alice.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb1"},
	))
	requireCode(t, err, connect.CodeNotFound)

	// Failure rollback and retry for KB delete.
	insertKnowledgeBaseFixture(t, "kb_retry", "alice", "", "public", "", false)
	insertGlobalFileForService(t, "hash_retry1", "alice")
	insertGlobalFileForService(t, "hash_retry2", "alice")
	insertCleanupFile(t, "f_retry1", "alice", "", "public", "application/pdf", "files/alice/retry1.pdf", "hash_retry1", false)
	insertCleanupFile(t, "f_retry2", "alice", "", "public", "application/pdf", "files/alice/retry2.pdf", "hash_retry2", false)
	insertCleanupKBFile(t, "kb_retry", "f_retry1", "alice", "")
	insertCleanupKBFile(t, "kb_retry", "f_retry2", "alice", "")
	seedObject(t, memory, "files/alice/retry1.pdf")
	seedObject(t, memory, "files/alice/retry2.pdf")
	faults.failKey = "files/alice/retry2.pdf"
	faults.failErr = storage.ErrOperationFailed
	_, err = alice.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_retry"},
	))
	requireCode(t, err, connect.CodeUnavailable)
	if scalarCount(t, "knowledge_bases", "id = 'kb_retry'") != 1 ||
		scalarCount(t, "files", "id IN ('f_retry1', 'f_retry2')") != 2 ||
		scalarCount(t, "global_files", "hash_id IN ('hash_retry1', 'hash_retry2')") != 2 {
		t.Fatal("failed KB delete did not roll back")
	}
	faults.failKey = ""
	retryResp, err := alice.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_retry"},
	))
	if err != nil || retryResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteKnowledgeBase retry = (%+v, %v)", retryResp, err)
	}
	if objectExists(t, memory, "files/alice/retry1.pdf") ||
		objectExists(t, memory, "files/alice/retry2.pdf") {
		t.Fatal("retried KB delete left objects")
	}

	// DeleteAll sweeps exclusive files across personal KBs; shared file with
	// kb2 becomes exclusive after both are deleted, and bob's rows stay.
	_ = aliceWS
	allResp, err := alice.client.DeleteAllKnowledgeBases(ctx, connect.NewRequest(
		&knowledgev1.DeleteAllKnowledgeBasesRequest{},
	))
	if err != nil {
		t.Fatalf("DeleteAllKnowledgeBases: %v", err)
	}
	if allResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteAllKnowledgeBases deleted = %d, want 1 (kb2)", allResp.Msg.GetDeleted())
	}
	if scalarCount(t, "files", "id = 'f_shared'") != 0 ||
		objectExists(t, memory, "files/alice/shared.pdf") {
		t.Fatal("DeleteAll left shared file/object after last KB was deleted")
	}
	if scalarCount(t, "knowledge_bases", "id = 'kb_bob'") != 1 ||
		scalarCount(t, "files", "id = 'f_other'") != 1 ||
		!objectExists(t, memory, "files/bob/other.pdf") {
		t.Fatal("DeleteAll touched another user's KB/file")
	}

	// Workspace KB delete removes its own exclusive file when called by a
	// member allowed to delete.
	wsResp, err := aliceWS.client.DeleteKnowledgeBase(ctx, connect.NewRequest(
		&knowledgev1.DeleteKnowledgeBaseRequest{Id: "kb_ws"},
	))
	if err != nil || wsResp.Msg.GetDeleted() != 1 {
		t.Fatalf("workspace DeleteKnowledgeBase = (%+v, %v)", wsResp, err)
	}
	if scalarCount(t, "files", "id = 'f_ws'") != 0 ||
		objectExists(t, memory, "files/alice/ws.pdf") {
		t.Fatal("workspace KB delete left file/object")
	}
}
