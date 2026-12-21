package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func requireStoreErrorKind(t *testing.T, err, target error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %v, got nil", target)
	}
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want %v", err, target)
	}
}

func installFailOnUpdateTrigger(
	t *testing.T,
	table string,
	rowID string,
) {
	t.Helper()
	functionName := "kb_ops_fail_" + table
	triggerName := "kb_ops_fail_" + table + "_trigger"
	execSQL(t, `CREATE OR REPLACE FUNCTION `+functionName+`() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'forced failure for %', NEW.id;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER `+triggerName+`
		BEFORE UPDATE ON `+table+`
		FOR EACH ROW WHEN (NEW.id = '`+rowID+`')
		EXECUTE FUNCTION `+functionName+`()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS `+triggerName+` ON `+table)
		_, _ = testDB.ExecContext(context.Background(),
			`DROP FUNCTION IF EXISTS `+functionName+`()`)
	})
}

func installFailOnInsertTrigger(
	t *testing.T,
	table string,
) {
	t.Helper()
	functionName := "kb_ops_fail_insert_" + table
	triggerName := "kb_ops_fail_insert_" + table + "_trigger"
	execSQL(t, `CREATE OR REPLACE FUNCTION `+functionName+`() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'forced insert failure on %', TG_TABLE_NAME;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER `+triggerName+`
		BEFORE INSERT ON `+table+`
		FOR EACH ROW EXECUTE FUNCTION `+functionName+`()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS `+triggerName+` ON `+table)
		_, _ = testDB.ExecContext(context.Background(),
			`DROP FUNCTION IF EXISTS `+functionName+`()`)
	})
}

func TestKnowledgeBaseStoreSetVisibilityReconcilesCreatorContent(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_ws", Name: "Workspace KB", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "file_alice", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		Metadata: map[string]any{"k": "alice"},
	})
	insertFileRow(t, fileFixture{
		ID: "file_bob", UserID: "bob", WorkspaceID: ws1, Visibility: "public",
	})
	insertKnowledgeBaseFile(t, "kb_ws", "file_alice", "alice", ws1)
	insertKnowledgeBaseFile(t, "kb_ws", "file_bob", "bob", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_kb", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		KnowledgeBaseID: "kb_ws",
	})
	insertDocument(t, documentFixture{
		ID: "docs_foreign", UserID: "bob", WorkspaceID: ws1, Visibility: "public",
		KnowledgeBaseID: "kb_ws",
	})
	insertDocument(t, documentFixture{
		ID: "docs_via_file", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileID: "file_bob",
	})
	// A document owned by alice but outside this library and its files stays.
	insertDocument(t, documentFixture{
		ID: "docs_unrelated", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
	})
	truncateFtsOutbox(t)

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ws1,
	})

	changed, err := alice.SetVisibility(ctx, "kb_ws", "public")
	if err != nil {
		t.Fatalf("SetVisibility: %v", err)
	}
	if !changed {
		t.Fatal("SetVisibility changed = false, want true")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_ws' AND visibility = 'public'`); got != 1 {
		t.Fatal("knowledge base visibility was not updated")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files WHERE id = 'file_alice' AND visibility = 'public'`); got != 1 {
		t.Fatal("creator-linked file visibility was not synced")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files WHERE id = 'file_bob' AND visibility = 'public'`); got != 1 {
		t.Fatal("foreign file should remain public")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_kb' AND visibility = 'public'`); got != 1 {
		t.Fatal("creator document by knowledge_base_id was not synced")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_foreign' AND visibility = 'public'`); got != 1 {
		t.Fatal("foreign document should remain public")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_via_file' AND visibility = 'public'`); got != 1 {
		t.Fatal("creator document linked through a file was not synced")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_unrelated' AND visibility = 'private'`); got != 1 {
		t.Fatal("unrelated document must not be touched")
	}

	// Idempotent visibility flip: the KB timestamp stays put, but the content
	// reconciliation still repairs a drifted linked row.
	var updatedBefore time.Time
	if err := testDB.QueryRowContext(ctx,
		`SELECT updated_at FROM knowledge_bases WHERE id = 'kb_ws'`).Scan(&updatedBefore); err != nil {
		t.Fatalf("read updated_at: %v", err)
	}
	execSQL(t, `UPDATE files SET visibility = 'private' WHERE id = 'file_alice'`)
	changed, err = alice.SetVisibility(ctx, "kb_ws", "public")
	if err != nil {
		t.Fatalf("SetVisibility idempotent: %v", err)
	}
	if changed {
		t.Fatal("idempotent SetVisibility changed = true, want false")
	}
	var updatedAfter time.Time
	if err := testDB.QueryRowContext(ctx,
		`SELECT updated_at FROM knowledge_bases WHERE id = 'kb_ws'`).Scan(&updatedAfter); err != nil {
		t.Fatalf("read updated_at after: %v", err)
	}
	if !updatedBefore.Equal(updatedAfter) {
		t.Fatalf("knowledge base updated_at changed on idempotent call: %v -> %v", updatedBefore, updatedAfter)
	}
	if got := countDBRows(t, `SELECT count(*) FROM files WHERE id = 'file_alice' AND visibility = 'public'`); got != 1 {
		t.Fatal("idempotent call did not reconcile linked file visibility")
	}

	// Another user cannot flip the library even when it is visible to them.
	changed, err = bob.SetVisibility(ctx, "kb_ws", "private")
	if err != nil {
		t.Fatalf("bob SetVisibility: %v", err)
	}
	if changed {
		t.Fatal("non-creator changed visibility")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_ws' AND visibility = 'public'`); got != 1 {
		t.Fatal("non-creator call altered the knowledge base")
	}

	// Cross-workspace scope cannot reach the row at all.
	aliceOtherWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_2"),
	})
	changed, err = aliceOtherWS.SetVisibility(ctx, "kb_ws", "private")
	if err != nil {
		t.Fatalf("cross-workspace SetVisibility: %v", err)
	}
	if changed {
		t.Fatal("cross-workspace SetVisibility changed a row")
	}

	if _, err := alice.SetVisibility(ctx, "kb_ws", "bogus"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v, want ErrInvalidInput", err)
	}

	outbox := fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, outbox, store.KnowledgeBaseFtsOutboxEntity, "kb_ws", 0)
	requireFtsOutboxRow(t, outbox, store.FileFtsOutboxEntity, "file_alice", 0)
	requireFtsOutboxRow(t, outbox, store.DocumentFtsOutboxEntity, "docs_kb", 0)
	requireFtsOutboxRow(t, outbox, store.DocumentFtsOutboxEntity, "docs_via_file", 0)
}

func TestKnowledgeBaseStoreSetVisibilityPersonalScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_personal", Name: "Personal", UserID: "alice", Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "file_personal", UserID: "alice", Visibility: "public"})
	insertKnowledgeBaseFile(t, "kb_personal", "file_personal", "alice", nil)
	insertDocument(t, documentFixture{
		ID: "docs_personal", UserID: "alice", KnowledgeBaseID: "kb_personal", Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_personal_other", UserID: "bob", KnowledgeBaseID: "kb_personal", Visibility: "public",
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	changed, err := alice.SetVisibility(ctx, "kb_personal", "private")
	if err != nil || !changed {
		t.Fatalf("SetVisibility personal = (%v, %v), want (true, nil)", changed, err)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_personal' AND visibility = 'private'`); got != 1 {
		t.Fatal("personal KB visibility not updated")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files WHERE id = 'file_personal' AND visibility = 'private'`); got != 1 {
		t.Fatal("personal linked file visibility not updated")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_personal' AND visibility = 'private'`); got != 1 {
		t.Fatal("personal document visibility not updated")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents WHERE id = 'docs_personal_other' AND visibility = 'public'`); got != 1 {
		t.Fatal("other user's document must not be updated")
	}
}

func TestKnowledgeBaseStoreTransferToScopeAndName(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "owen")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "owen")

	ws1 := ptr("ws_1")
	ws2 := ptr("ws_2")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_move", Name: "Docs", Description: "desc", Avatar: "avatar",
		UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		Settings: map[string]any{"cover": "c1"},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_existing", Name: "Docs", UserID: "owen", WorkspaceID: ws2, Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "file_move", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		Metadata: map[string]any{"cover": "c1"},
	})
	insertKnowledgeBaseFile(t, "kb_move", "file_move", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_direct", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		KnowledgeBaseID: "kb_move",
	})
	insertDocument(t, documentFixture{
		ID: "docs_file", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileID: "file_move",
	})
	insertDocument(t, documentFixture{
		ID: "docs_untouched", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	transferred, err := alice.TransferTo(ctx, "kb_move", ws2, "alice", ptr("public"))
	if err != nil {
		t.Fatalf("TransferTo: %v", err)
	}
	if transferred != "kb_move" {
		t.Fatalf("transferred id = %q, want kb_move", transferred)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_move' AND user_id = 'alice' AND workspace_id = 'ws_2'
			AND name = 'Docs (1)' AND visibility = 'public'`); got != 1 {
		t.Fatal("knowledge base row did not move with collision name and visibility")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_base_files
		WHERE knowledge_base_id = 'kb_move' AND user_id = 'alice' AND workspace_id = 'ws_2'`); got != 1 {
		t.Fatal("knowledge_base_files ownership did not move")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = 'file_move' AND user_id = 'alice' AND workspace_id = 'ws_2' AND visibility = 'public'`); got != 1 {
		t.Fatal("linked file did not move")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id IN ('docs_direct', 'docs_file') AND user_id = 'alice'
			AND workspace_id = 'ws_2' AND visibility = 'public'`); got != 2 {
		t.Fatal("linked documents did not move")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_untouched' AND workspace_id = 'ws_1' AND visibility = 'private'`); got != 1 {
		t.Fatal("unrelated document was moved")
	}

	// Moving to personal scope keeps visibility and resolves names against the
	// personal scope.
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_personal_collision", Name: "Docs (1)", UserID: "alice", WorkspaceID: nil, Visibility: "public",
	})
	execSQL(t, `UPDATE knowledge_bases SET visibility = 'private' WHERE id = 'kb_move'`)
	aliceWS2 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws2,
	})
	transferred, err = aliceWS2.TransferTo(ctx, "kb_move", nil, "alice", ptr("public"))
	if err != nil {
		t.Fatalf("TransferTo personal: %v", err)
	}
	if transferred != "kb_move" {
		t.Fatalf("personal transferred id = %q", transferred)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_move' AND workspace_id IS NULL AND name = 'Docs (1) (1)' AND visibility = 'private'`); got != 1 {
		t.Fatal("personal transfer did not keep visibility / resolve personal name")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id IN ('docs_direct', 'docs_file') AND workspace_id IS NULL`); got != 2 {
		t.Fatal("documents did not move to personal scope")
	}

	if _, err := alice.TransferTo(ctx, "kb_missing", nil, "alice", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing transfer error = %v, want ErrNotFound", err)
	}
	otherUser := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "owen"})
	if _, err := otherUser.TransferTo(ctx, "kb_existing", nil, "owen", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("out-of-scope transfer error = %v, want ErrNotFound", err)
	}
	if _, err := alice.TransferTo(ctx, "kb_move", nil, "alice", ptr("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid target visibility error = %v, want ErrInvalidInput", err)
	}
}

func TestKnowledgeBaseStoreTransferToRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")

	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_tx", Name: "Tx KB", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
	})
	insertFileRow(t, fileFixture{ID: "file_tx", UserID: "alice", WorkspaceID: ws1, Visibility: "private"})
	insertKnowledgeBaseFile(t, "kb_tx", "file_tx", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_tx", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		KnowledgeBaseID: "kb_tx",
	})
	installFailOnUpdateTrigger(t, "documents", "docs_tx")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	if _, err := alice.TransferTo(ctx, "kb_tx", ptr("ws_2"), "alice", ptr("public")); err == nil {
		t.Fatal("TransferTo succeeded despite forced document failure")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = 'kb_tx' AND user_id = 'alice' AND workspace_id = 'ws_1'
			AND visibility = 'private' AND name = 'Tx KB'`); got != 1 {
		t.Fatal("knowledge base row was not rolled back")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_base_files
		WHERE knowledge_base_id = 'kb_tx' AND workspace_id = 'ws_1'`); got != 1 {
		t.Fatal("knowledge_base_files rows were not rolled back")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = 'file_tx' AND workspace_id = 'ws_1' AND visibility = 'private'`); got != 1 {
		t.Fatal("file rows were not rolled back")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_tx' AND workspace_id = 'ws_1' AND visibility = 'private'`); got != 1 {
		t.Fatal("document rows were not rolled back")
	}
}

func TestKnowledgeBaseStoreCopyToWorkspaceGraph(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "alice")

	ws1 := ptr("ws_1")
	ws2 := ptr("ws_2")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_other", Name: "Other", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_src", Name: "Source", Description: "source desc", Avatar: "avatar",
		UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		Settings: map[string]any{"cover": "cover-1"},
	})
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url, creator)
		VALUES ('hash-1', 'text/plain', 42, 'https://example.test/global/hash-1', 'alice')`)
	insertDocument(t, documentFixture{
		ID: "docs_folder", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileType: "custom/folder", Title: "Folder", KnowledgeBaseID: "kb_src",
	})
	insertFileRow(t, fileFixture{
		ID: "file_src", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileType: "text/plain", Name: "source.txt", Size: 42,
		URL: "https://example.test/file_src", FileHash: "hash-1",
		Source: "upload", ParentID: "docs_folder", Metadata: map[string]any{"a": 1},
	})
	insertKnowledgeBaseFile(t, "kb_src", "file_src", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_child", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileType: "custom/document", Title: "Child", ParentID: "docs_folder",
		KnowledgeBaseID: "kb_src", Content: ptr("child body"),
		Metadata: map[string]any{"a": 1},
	})
	insertDocument(t, documentFixture{
		ID: "docs_file_page", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileType: "custom/document", FileID: "file_src", ParentID: "docs_folder",
		KnowledgeBaseID: "kb_src",
	})
	insertDocument(t, documentFixture{
		ID: "docs_other_kb", UserID: "alice", WorkspaceID: ws1, Visibility: "private",
		FileType: "custom/document", FileID: "file_src", ParentID: "docs_child",
		KnowledgeBaseID: "kb_other",
	})

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	before := map[string]int{
		"kb":    countDBRows(t, `SELECT count(*) FROM knowledge_bases`),
		"files": countDBRows(t, `SELECT count(*) FROM files`),
		"docs":  countDBRows(t, `SELECT count(*) FROM documents`),
	}
	copiedID, err := alice.CopyToWorkspace(ctx, "kb_src", ws2, "alice", ptr("private"))
	if err != nil {
		t.Fatalf("CopyToWorkspace: %v", err)
	}
	if copiedID == "" || copiedID == "kb_src" {
		t.Fatalf("copied id = %q", copiedID)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND name = 'Source' AND user_id = 'alice' AND workspace_id = 'ws_2'
			AND visibility = 'private' AND description = 'source desc'
			AND avatar = 'avatar' AND settings ->> 'cover' = 'cover-1'`, copiedID); got != 1 {
		t.Fatal("copied knowledge base row mismatch")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != before["kb"]+1 {
		t.Fatalf("knowledge_bases count = %d, want %d", got, before["kb"]+1)
	}
	if got := countDBRows(t, `SELECT count(*) FROM files`); got != before["files"]+1 {
		t.Fatalf("files count = %d, want %d", got, before["files"]+1)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents`); got != before["docs"]+4 {
		t.Fatalf("documents count = %d, want %d", got, before["docs"]+4)
	}

	if got := countDBRows(t, `SELECT count(*) FROM knowledge_base_files
		WHERE knowledge_base_id = $1 AND user_id = 'alice' AND workspace_id = 'ws_2'`, copiedID); got != 1 {
		t.Fatal("copied knowledge_base_files link missing")
	}
	var copiedFileID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT file_id FROM knowledge_base_files WHERE knowledge_base_id = $1`, copiedID,
	).Scan(&copiedFileID); err != nil {
		t.Fatalf("read copied file id: %v", err)
	}
	if copiedFileID == "" || copiedFileID == "file_src" {
		t.Fatalf("copied file id = %q", copiedFileID)
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = $1 AND user_id = 'alice' AND workspace_id = 'ws_2' AND visibility = 'private'
			AND name = 'source.txt' AND size = 42 AND file_hash = 'hash-1' AND source = 'upload'
			AND metadata ->> 'duplicatedFrom' = 'file_src'`, copiedFileID); got != 1 {
		t.Fatal("copied file row mismatch")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = $1 AND parent_id =
			(SELECT id FROM documents WHERE knowledge_base_id = $2 AND title = 'Folder')`,
		copiedFileID, copiedID); got != 1 {
		t.Fatal("copied file parent was not remapped to the copied folder")
	}

	// Parent and file links are remapped; documents keep their original KB
	// when it was not the copied library.
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE parent_id IS NULL AND title = 'Folder' AND knowledge_base_id = $1
			AND workspace_id = 'ws_2' AND visibility = 'private'
			AND metadata ->> 'duplicatedFrom' = 'docs_folder'`, copiedID); got != 1 {
		t.Fatal("copied folder row mismatch")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE title = 'Child' AND knowledge_base_id = $1 AND content = 'child body'
			AND parent_id = (SELECT id FROM documents WHERE knowledge_base_id = $1 AND title = 'Folder')
			AND metadata ->> 'duplicatedFrom' = 'docs_child'`, copiedID); got != 1 {
		t.Fatal("copied child document parent/KB remap mismatch")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE file_id = $1 AND knowledge_base_id = $2 AND parent_id =
			(SELECT id FROM documents WHERE knowledge_base_id = $2 AND title = 'Folder')`, copiedFileID, copiedID); got != 1 {
		t.Fatal("copied file-backed document did not remap file_id/parent_id")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE knowledge_base_id = 'kb_other' AND file_id = $1
			AND parent_id = (SELECT id FROM documents WHERE knowledge_base_id = $2 AND title = 'Child')`,
		copiedFileID, copiedID); got != 1 {
		t.Fatal("copied document from another library lost its library or parent remap")
	}

	// Copy to personal scope defaults visibility to public.
	personalCopyID, err := alice.CopyToWorkspace(ctx, "kb_src", nil, "alice", nil)
	if err != nil {
		t.Fatalf("CopyToWorkspace personal: %v", err)
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases
		WHERE id = $1 AND workspace_id IS NULL AND visibility = 'public' AND name = 'Source'`, personalCopyID); got != 1 {
		t.Fatal("personal copy row mismatch")
	}

	if _, err := alice.CopyToWorkspace(ctx, "kb_missing", nil, "alice", nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing copy error = %v, want ErrNotFound", err)
	}
	if _, err := alice.CopyToWorkspace(ctx, "kb_src", nil, "alice", ptr("bogus")); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid copy visibility error = %v, want ErrInvalidInput", err)
	}
}

func TestKnowledgeBaseStoreCopyToWorkspaceRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_tx_copy", Name: "Tx Copy", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "file_tx_copy", UserID: "alice", WorkspaceID: ws1})
	insertKnowledgeBaseFile(t, "kb_tx_copy", "file_tx_copy", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_tx_copy", UserID: "alice", WorkspaceID: ws1, KnowledgeBaseID: "kb_tx_copy",
	})
	installFailOnInsertTrigger(t, "knowledge_base_files")

	before := map[string]int{
		"kb":    countDBRows(t, `SELECT count(*) FROM knowledge_bases`),
		"files": countDBRows(t, `SELECT count(*) FROM files`),
		"docs":  countDBRows(t, `SELECT count(*) FROM documents`),
		"links": countDBRows(t, `SELECT count(*) FROM knowledge_base_files`),
	}
	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	if _, err := alice.CopyToWorkspace(ctx, "kb_tx_copy", nil, "alice", nil); err == nil {
		t.Fatal("CopyToWorkspace succeeded despite forced link failure")
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases`); got != before["kb"] {
		t.Fatalf("knowledge_bases count = %d, want %d", got, before["kb"])
	}
	if got := countDBRows(t, `SELECT count(*) FROM files`); got != before["files"] {
		t.Fatalf("files count = %d, want %d", got, before["files"])
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents`); got != before["docs"] {
		t.Fatalf("documents count = %d, want %d", got, before["docs"])
	}
	if got := countDBRows(t, `SELECT count(*) FROM knowledge_base_files`); got != before["links"] {
		t.Fatalf("knowledge_base_files count = %d, want %d", got, before["links"])
	}
}

func TestKnowledgeBaseStoreReorderItemsCustomAndBoundary(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_order", Name: "Order", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_other", Name: "Other", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "file_a", UserID: "alice", WorkspaceID: ws1, Name: "File A", Size: 1})
	insertFileRow(t, fileFixture{ID: "file_b", UserID: "alice", WorkspaceID: ws1, Name: "File B", Size: 2})
	insertKnowledgeBaseFile(t, "kb_order", "file_a", "alice", ws1)
	insertKnowledgeBaseFile(t, "kb_order", "file_b", "alice", ws1)
	insertDocument(t, documentFixture{
		ID: "docs_folder_a", UserID: "alice", WorkspaceID: ws1, FileType: "custom/folder",
		Title: "Folder A", KnowledgeBaseID: "kb_order", Metadata: map[string]any{"keep": "yes"},
	})
	insertDocument(t, documentFixture{
		ID: "docs_folder_b", UserID: "alice", WorkspaceID: ws1, FileType: "custom/folder",
		Title: "Folder B", KnowledgeBaseID: "kb_order",
	})
	insertDocument(t, documentFixture{
		ID: "docs_note", UserID: "alice", WorkspaceID: ws1, FileType: "custom/document",
		Title: "Doc 1", KnowledgeBaseID: "kb_order",
	})
	insertDocument(t, documentFixture{
		ID: "docs_page_a", UserID: "alice", WorkspaceID: ws1, FileType: "custom/document",
		Title: "Page for File A", FileID: "file_a",
	})
	insertDocument(t, documentFixture{
		ID: "docs_other_item", UserID: "alice", WorkspaceID: ws1, FileType: "custom/document",
		Title: "Other", KnowledgeBaseID: "kb_other",
	})

	var noteUpdatedBefore time.Time
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT updated_at FROM documents WHERE id = 'docs_note'`).Scan(&noteUpdatedBefore); err != nil {
		t.Fatalf("read note updated_at: %v", err)
	}

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	// Move File B before Doc 1 in the file group. Initial natural order is
	// folder A, folder B, Doc 1, File A, File B.
	success, err := alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         []string{"file_b"},
		TargetID:        "docs_note",
		Position:        "before",
		ParentID:        nil,
		Sorter:          "custom",
		SortType:        "asc",
	})
	if err != nil || !success {
		t.Fatalf("ReorderItems = (%v, %v), want (true, nil)", success, err)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_folder_a' AND metadata ->> 'keep' = 'yes'`); got != 1000 {
		t.Fatalf("folder A sortOrder = %d, want 1000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_folder_b'`); got != 2000 {
		t.Fatalf("folder B sortOrder = %d, want 2000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM files
		WHERE id = 'file_b'`); got != 3000 {
		t.Fatalf("file B sortOrder = %d, want 3000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_note'`); got != 4000 {
		t.Fatalf("note sortOrder = %d, want 4000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM files
		WHERE id = 'file_a'`); got != 5000 {
		t.Fatalf("file A sortOrder = %d, want 5000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_page_a'`); got != 5000 {
		t.Fatalf("derived page sortOrder = %d, want 5000", got)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_other_item' AND metadata ? 'sortOrder'`); got != 0 {
		t.Fatal("item from another library was reordered")
	}
	var noteUpdatedAfter time.Time
	if err := testDB.QueryRowContext(ctx,
		`SELECT updated_at FROM documents WHERE id = 'docs_note'`).Scan(&noteUpdatedAfter); err != nil {
		t.Fatalf("read note updated_at after: %v", err)
	}
	if !noteUpdatedBefore.Equal(noteUpdatedAfter) {
		t.Fatalf("reorder changed updated_at: %v -> %v", noteUpdatedBefore, noteUpdatedAfter)
	}

	// Boundary move: dragging a folder before the first file appends it to the
	// folder group. Current sorted order (custom asc): folder A(1000),
	// folder B(2000), file B(3000), Doc 1(4000), File A(5000).
	success, err = alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         []string{"docs_folder_a"},
		TargetID:        "file_b",
		Position:        "before",
		ParentID:        nil,
		Sorter:          "custom",
		SortType:        "asc",
	})
	if err != nil || !success {
		t.Fatalf("ReorderItems boundary = (%v, %v), want (true, nil)", success, err)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_folder_b'`); got != 1000 {
		t.Fatalf("boundary folder B sortOrder = %d, want 1000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM documents
		WHERE id = 'docs_folder_a'`); got != 2000 {
		t.Fatalf("boundary folder A sortOrder = %d, want 2000", got)
	}
	if got := countDBRows(t, `SELECT (metadata ->> 'sortOrder')::int FROM files
		WHERE id = 'file_b'`); got != 3000 {
		t.Fatalf("boundary file B sortOrder = %d, want 3000", got)
	}

	// Unknown target is a silent success.
	success, err = alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         []string{"file_b"},
		TargetID:        "missing",
		Position:        "before",
		Sorter:          "custom",
	})
	if err != nil || !success {
		t.Fatalf("ReorderItems missing target = (%v, %v), want (true, nil)", success, err)
	}
	// Cross-workspace library reports success=false.
	otherWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_2"),
	})
	success, err = otherWS.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         []string{"file_b"},
		TargetID:        "docs_note",
		Position:        "before",
	})
	if err != nil || success {
		t.Fatalf("cross-workspace ReorderItems = (%v, %v), want (false, nil)", success, err)
	}
	if _, err := alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         []string{"file_b"},
		TargetID:        "docs_note",
		Position:        "sideways",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid position error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_order",
		DragIDs:         nil,
		TargetID:        "docs_note",
		Position:        "before",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty drag ids error = %v, want ErrInvalidInput", err)
	}
}

func TestKnowledgeBaseStoreReorderItemsRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	ws1 := ptr("ws_1")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_tx_order", Name: "Tx Order", UserID: "alice", WorkspaceID: ws1, Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_first", UserID: "alice", WorkspaceID: ws1, Title: "First",
		KnowledgeBaseID: "kb_tx_order",
	})
	insertDocument(t, documentFixture{
		ID: "docs_second", UserID: "alice", WorkspaceID: ws1, Title: "Second",
		KnowledgeBaseID: "kb_tx_order",
	})
	installFailOnUpdateTrigger(t, "documents", "docs_second")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	if _, err := alice.ReorderItems(ctx, store.ReorderKnowledgeItemsParams{
		KnowledgeBaseID: "kb_tx_order",
		DragIDs:         []string{"docs_second"},
		TargetID:        "docs_first",
		Position:        "before",
	}); err == nil {
		t.Fatal("ReorderItems succeeded despite forced document failure")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE knowledge_base_id = 'kb_tx_order' AND metadata ? 'sortOrder'`); got != 0 {
		t.Fatal("reorder metadata was not rolled back")
	}
}

func TestKnowledgeBaseStoreTreeHealthAndRepair(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_tree", Name: "Tree", UserID: "alice", Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_other", Name: "Other", UserID: "alice", Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "file_tree", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "file_shared", UserID: "alice"})
	insertKnowledgeBaseFile(t, "kb_tree", "file_shared", "alice", nil)
	insertKnowledgeBaseFile(t, "kb_other", "file_shared", "alice", nil)
	insertDocument(t, documentFixture{
		ID: "docs_root", UserID: "alice", Title: "Root", KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_child_ok", UserID: "alice", Title: "OK Child", KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_foreign_folder", UserID: "alice", Title: "Foreign folder",
		KnowledgeBaseID: "kb_other",
	})
	insertDocument(t, documentFixture{
		ID: "docs_orphan", UserID: "alice", Title: "Orphan",
		KnowledgeBaseID: "kb_tree", FileID: "file_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_orphan_child", UserID: "alice", Title: "Orphan child",
		KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_self_cycle", UserID: "alice", Title: "Self", KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_cycle_a", UserID: "alice", Title: "Cycle A", KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_cycle_b", UserID: "alice", Title: "Cycle B", KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_cycle_child", UserID: "alice", Title: "Cycle child",
		KnowledgeBaseID: "kb_tree",
	})
	insertDocument(t, documentFixture{
		ID: "docs_trashed_orphan", UserID: "alice", Title: "Trashed",
		KnowledgeBaseID: "kb_tree", IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "docs_bob_orphan", UserID: "bob", Title: "Bob", KnowledgeBaseID: "kb_tree",
	})

	// A page whose parent lives in another library and shares its file is
	// intentionally filed there, not stranded here.
	insertDocument(t, documentFixture{
		ID: "docs_filed_elsewhere", UserID: "alice", Title: "Filed elsewhere",
		FileID: "file_shared",
	})
	// Close the self-loop and two-row loop after the rows exist, and point the
	// orphans at a parent that belongs to another library.
	execSQL(t, `UPDATE documents SET parent_id = 'docs_root' WHERE id = 'docs_child_ok'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_self_cycle' WHERE id = 'docs_self_cycle'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_cycle_b' WHERE id = 'docs_cycle_a'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_cycle_a' WHERE id = 'docs_cycle_b'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_cycle_a' WHERE id = 'docs_cycle_child'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_foreign_folder' WHERE id = 'docs_orphan'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_orphan' WHERE id = 'docs_orphan_child'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_foreign_folder' WHERE id = 'docs_trashed_orphan'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_foreign_folder' WHERE id = 'docs_bob_orphan'`)
	execSQL(t, `UPDATE documents SET parent_id = 'docs_foreign_folder' WHERE id = 'docs_filed_elsewhere'`)
	execSQL(t, `UPDATE files SET parent_id = 'docs_foreign_folder' WHERE id = 'file_tree'`)

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	health, err := alice.InspectDocumentTree(ctx, "kb_tree")
	if err != nil {
		t.Fatalf("InspectDocumentTree: %v", err)
	}
	cycleIDs := map[string]bool{}
	for _, issue := range health.Cycle {
		cycleIDs[issue.ID] = true
	}
	if len(health.Cycle) != 3 || !cycleIDs["docs_self_cycle"] ||
		!cycleIDs["docs_cycle_a"] || !cycleIDs["docs_cycle_b"] {
		t.Fatalf("cycle issues = %+v", health.Cycle)
	}
	orphanIDs := map[string]string{}
	for _, issue := range health.Orphan {
		orphanIDs[issue.ID] = issue.ParentID
	}
	if len(health.Orphan) != 1 || orphanIDs["docs_orphan"] != "docs_foreign_folder" {
		t.Fatalf("orphan issues = %+v", health.Orphan)
	}
	// unreachable counts the roots plus their unreachable descendants:
	// docs_orphan, docs_orphan_child, docs_self_cycle, docs_cycle_a,
	// docs_cycle_b, docs_cycle_child. docs_filed_elsewhere is reachable
	// through its parent in another library and is excluded from the report.
	if health.Unreachable != 6 {
		t.Fatalf("unreachable = %d, want 6", health.Unreachable)
	}

	repaired, err := alice.ReRootUnreachableDocuments(ctx, "kb_tree")
	if err != nil {
		t.Fatalf("ReRootUnreachableDocuments: %v", err)
	}
	if repaired != 4 {
		t.Fatalf("repaired = %d, want 4", repaired)
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id IN ('docs_orphan', 'docs_self_cycle', 'docs_cycle_a', 'docs_cycle_b')
			AND parent_id IS NULL`); got != 4 {
		t.Fatal("unreachable tops were not detached")
	}
	if got := countDBRows(t, `SELECT count(*) FROM files
		WHERE id = 'file_tree' AND parent_id IS NULL`); got != 1 {
		t.Fatal("mirror file parent was not cleared")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_trashed_orphan' AND parent_id = 'docs_foreign_folder'`); got != 1 {
		t.Fatal("trashed document was modified")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_bob_orphan' AND parent_id = 'docs_foreign_folder'`); got != 1 {
		t.Fatal("another user's document was modified")
	}
	if got := countDBRows(t, `SELECT count(*) FROM documents
		WHERE id = 'docs_filed_elsewhere' AND parent_id = 'docs_foreign_folder'`); got != 1 {
		t.Fatal("document filed in another library was re-rooted")
	}
	health, err = alice.InspectDocumentTree(ctx, "kb_tree")
	if err != nil {
		t.Fatalf("InspectDocumentTree after repair: %v", err)
	}
	if health.Unreachable != 0 || len(health.Cycle) != 0 || len(health.Orphan) != 0 {
		t.Fatalf("health after repair = %+v, want empty", health)
	}
}

func TestKnowledgeBaseStoreAgentSpacesScopeAndOrdering(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "bob")

	older := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Microsecond)
	newer := time.Now().UTC().Add(-1 * time.Hour).Truncate(time.Microsecond)
	ws1 := ptr("ws_1")

	insertAgentRow := func(id, owner string, workspaceID *string, visibility string, deleted bool, updatedAt time.Time) {
		t.Helper()
		var ws any
		if workspaceID != nil {
			ws = *workspaceID
		}
		var isDeleted any
		if deleted {
			isDeleted = true
		}
		execSQL(t, `INSERT INTO agents
			(id, user_id, title, slug, avatar, description, background_color,
			 workspace_id, visibility, is_deleted, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, owner, "Agent "+id, id, "avatar-"+id, "desc-"+id, "bg-"+id,
			ws, visibility, isDeleted, updatedAt)
	}
	insertAgentRow("agt_old", "alice", nil, "public", false, older)
	insertAgentRow("agt_new", "alice", nil, "public", false, newer)
	insertAgentRow("agt_ws", "alice", ws1, "public", false, older)
	insertAgentRow("agt_ws_private", "alice", ws1, "private", false, newer)
	insertAgentRow("agt_trashed", "alice", nil, "public", true, newer)
	insertAgentRow("agt_bob", "bob", nil, "public", false, newer)

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_old", Name: "Space old", Type: "agent", UserID: "alice",
		WorkspaceID: nil, Visibility: "public",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_old", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_new", Name: "Space new", Type: "agent", UserID: "alice",
		WorkspaceID: nil, Visibility: "public",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_new", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_ws", Name: "Space ws", Type: "agent", UserID: "alice",
		WorkspaceID: ws1, Visibility: "public",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_ws", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_ws_private", Name: "Space ws private", Type: "agent", UserID: "alice",
		WorkspaceID: ws1, Visibility: "private",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_ws_private", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_trashed", Name: "Space trashed", Type: "agent", UserID: "alice",
		Visibility: "public", IsDeleted: boolPtr(true),
		Settings: map[string]any{"owner": map[string]any{"id": "agt_trashed", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_wrong_owner", Name: "Wrong owner", Type: "agent", UserID: "alice",
		Visibility: "public",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_missing", "type": "agent"}},
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_space_bob", Name: "Bob space", Type: "agent", UserID: "bob",
		Visibility: "public",
		Settings: map[string]any{"owner": map[string]any{"id": "agt_bob", "type": "agent"}},
	})

	insertMount := func(agentID, kbID, owner string, workspaceID *string) {
		t.Helper()
		var ws any
		if workspaceID != nil {
			ws = *workspaceID
		}
		execSQL(t, `INSERT INTO agents_knowledge_bases
			(agent_id, knowledge_base_id, user_id, workspace_id, enabled)
			VALUES ($1, $2, $3, $4, false)`,
			agentID, kbID, owner, ws)
	}
	insertMount("agt_old", "kb_space_old", "alice", nil)
	insertMount("agt_new", "kb_space_new", "alice", nil)
	insertMount("agt_ws", "kb_space_ws", "alice", ws1)
	insertMount("agt_ws_private", "kb_space_ws_private", "alice", ws1)
	insertMount("agt_trashed", "kb_space_trashed", "alice", nil)
	insertMount("agt_old", "kb_space_wrong_owner", "alice", nil)
	insertMount("agt_bob", "kb_space_bob", "bob", nil)

	ctx := testContext(t)
	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	spaces, err := alicePersonal.AgentSpaces(ctx)
	if err != nil {
		t.Fatalf("AgentSpaces personal: %v", err)
	}
	if len(spaces) != 2 || spaces[0].ID != "kb_space_new" || spaces[1].ID != "kb_space_old" {
		t.Fatalf("alice personal spaces = %+v", spaces)
	}
	if spaces[0].AgentID != "agt_new" || spaces[0].Title != "Agent agt_new" ||
		spaces[0].Avatar != "avatar-agt_new" || spaces[0].Description != "desc-agt_new" ||
		spaces[0].BackgroundColor != "bg-agt_new" {
		t.Fatalf("agent space fields = %+v", spaces[0])
	}

	aliceWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ws1,
	})
	spaces, err = aliceWorkspace.AgentSpaces(ctx)
	if err != nil {
		t.Fatalf("AgentSpaces workspace: %v", err)
	}
	if len(spaces) != 2 || spaces[0].ID != "kb_space_ws_private" || spaces[1].ID != "kb_space_ws" {
		t.Fatalf("alice workspace spaces = %+v", spaces)
	}

	bobWorkspace := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ws1,
	})
	spaces, err = bobWorkspace.AgentSpaces(ctx)
	if err != nil {
		t.Fatalf("AgentSpaces bob workspace: %v", err)
	}
	if len(spaces) != 1 || spaces[0].ID != "kb_space_ws" {
		t.Fatalf("bob workspace spaces = %+v, want only public kb_space_ws", spaces)
	}

	bobPersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})
	spaces, err = bobPersonal.AgentSpaces(ctx)
	if err != nil {
		t.Fatalf("AgentSpaces bob personal: %v", err)
	}
	if len(spaces) != 1 || spaces[0].ID != "kb_space_bob" {
		t.Fatalf("bob personal spaces = %+v", spaces)
	}
}
