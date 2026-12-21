package store_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestKnowledgeBaseStoreTargetWorkspaceNotFound(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws", Name: "Workspace KB", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_ws", UserID: "alice", WorkspaceID: ws1, Size: 42, Visibility: "public",
	})
	insertKnowledgeBaseFile(t, "kb_ws", "file_ws", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_ws", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_ws",
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	missing := "ws_missing"

	if _, err := alice.TransferTo(ctx, "kb_ws", &missing, "alice", nil); err == nil {
		t.Fatal("TransferTo to missing workspace succeeded")
	} else {
		requireStoreErrorKind(t, err, store.ErrTargetWorkspaceNotFound)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_ws' AND user_id = 'alice' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("rejected transfer changed the knowledge base row")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = 'file_ws' AND user_id = 'alice' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("rejected transfer changed the file row")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_ws' AND user_id = 'alice' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("rejected transfer changed the document row")
	}

	if _, err := alice.CopyToWorkspace(ctx, "kb_ws", &missing, "alice", nil); err == nil {
		t.Fatal("CopyToWorkspace to missing workspace succeeded")
	} else {
		requireStoreErrorKind(t, err, store.ErrTargetWorkspaceNotFound)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != 1 {
		t.Fatalf("rejected copy created knowledge bases: %d", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM files`); got != 1 {
		t.Fatalf("rejected copy created files: %d", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents`); got != 1 {
		t.Fatalf("rejected copy created documents: %d", got)
	}
}

func TestKnowledgeBaseStoreCopyAndTransferSoftDeletedDocuments(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")
	ws1 := ptr("ws_1")
	ws2 := ptr("ws_2")
	now := time.Now().UTC()

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_src", Name: "Source KB", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_src", UserID: "alice", WorkspaceID: ws1, Size: 100, Visibility: "public",
	})
	insertKnowledgeBaseFile(t, "kb_src", "file_src", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_live", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_src",
	})
	insertDocument(t, documentFixture{
		ID: "docs_deleted", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_src",
		IsDeleted: boolPtr(true), DeletedAt: &now,
	})
	insertDocument(t, documentFixture{
		ID: "docs_deleted_file", UserID: "alice", WorkspaceID: ws1, FileID: "file_src",
		IsDeleted: boolPtr(true), DeletedAt: &now,
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	visibility := "public"
	copiedID, err := alice.CopyToWorkspace(ctx, "kb_src", ws2, "alice", &visibility)
	if err != nil {
		t.Fatalf("CopyToWorkspace: %v", err)
	}

	// Baseline copyToWorkspace selects by knowledge_base_id/file_id with no
	// is_deleted filter: all three source documents are copied and the copies
	// are created live with duplicatedFrom metadata.
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE metadata ->> 'duplicatedFrom' IN ('docs_live', 'docs_deleted', 'docs_deleted_file')
			AND is_deleted IS NOT TRUE`); got != 3 {
		t.Fatalf("copied documents = %d, want 3 live copies", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE metadata ->> 'duplicatedFrom' = 'docs_deleted' AND is_deleted IS NOT TRUE`); got != 1 {
		t.Fatal("soft-deleted source document was not copied as a live row")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE metadata ->> 'duplicatedFrom' = 'docs_deleted_file' AND is_deleted IS NOT TRUE`); got != 1 {
		t.Fatal("soft-deleted file-backed document was not copied")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE metadata ->> 'duplicatedFrom' = 'file_src'`); got != 1 {
		t.Fatalf("copied file rows = %d, want 1", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND workspace_id = 'ws_2' AND visibility = 'public'`, copiedID); got != 1 {
		t.Fatalf("copied knowledge base rows = %d, want 1", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_deleted' AND is_deleted IS TRUE AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("source soft-deleted document was mutated")
	}

	// TransferTo also carries every matching row, soft-deleted ones included.
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_move", Name: "Move KB", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_move_deleted", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_move",
		IsDeleted: boolPtr(true), DeletedAt: &now,
	})
	if _, err := alice.TransferTo(ctx, "kb_move", ws2, "alice", nil); err != nil {
		t.Fatalf("TransferTo: %v", err)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_move_deleted' AND workspace_id = 'ws_2' AND is_deleted IS TRUE`); got != 1 {
		t.Fatal("soft-deleted document was not moved with the transferred library")
	}
}
