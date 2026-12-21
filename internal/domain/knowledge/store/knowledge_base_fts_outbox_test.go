package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type ftsOutboxRow struct {
	Entity     string
	DocumentID string
	Priority   int16
	Revision   int64
	Attempts   int32
	Locked     bool
	Dead       bool
	LastError  string
}

func ftsOutboxKey(entity, documentID string) string {
	return entity + ":" + documentID
}

func fetchAllFtsOutboxRows(t *testing.T) map[string]ftsOutboxRow {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `
		SELECT entity, document_id, priority, revision, attempts,
		       locked_until IS NOT NULL, dead_at IS NOT NULL, COALESCE(last_error, '')
		FROM fts_search_sync_outbox
		ORDER BY entity, document_id`)
	if err != nil {
		t.Fatalf("query fts outbox rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]ftsOutboxRow)
	for rows.Next() {
		var row ftsOutboxRow
		if scanErr := rows.Scan(
			&row.Entity, &row.DocumentID, &row.Priority, &row.Revision, &row.Attempts,
			&row.Locked, &row.Dead, &row.LastError,
		); scanErr != nil {
			t.Fatalf("scan fts outbox row: %v", scanErr)
		}
		result[ftsOutboxKey(row.Entity, row.DocumentID)] = row
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate fts outbox rows: %v", err)
	}
	return result
}

func truncateFtsOutbox(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
}

func requireFtsOutboxRow(
	t *testing.T,
	rows map[string]ftsOutboxRow,
	entity, documentID string,
	priority int16,
) ftsOutboxRow {
	t.Helper()
	key := ftsOutboxKey(entity, documentID)
	row, ok := rows[key]
	if !ok {
		t.Fatalf("outbox row %s is missing (have %v)", key, outboxKeys(rows))
	}
	if row.Priority != priority || row.Attempts != 0 || row.Locked || row.Dead || row.LastError != "" {
		t.Fatalf("outbox row %s = %+v, want priority=%d clean", key, row, priority)
	}
	if row.Revision <= 0 {
		t.Fatalf("outbox row %s revision = %d, want > 0", key, row.Revision)
	}
	return row
}

func outboxKeys(rows map[string]ftsOutboxRow) []string {
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	return keys
}

func requireFtsOutboxOnly(t *testing.T, rows map[string]ftsOutboxRow, wantKeys ...string) {
	t.Helper()
	if len(rows) != len(wantKeys) {
		t.Fatalf("outbox keys = %v, want %v", outboxKeys(rows), wantKeys)
	}
	for _, key := range wantKeys {
		if _, ok := rows[key]; !ok {
			t.Fatalf("outbox missing %s (have %v)", key, outboxKeys(rows))
		}
	}
}

func TestKnowledgeBaseStoreFtsOutboxLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	bob := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"})

	kb, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{ID: "kb_life", Name: "Life"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	created := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.KnowledgeBaseFtsOutboxEntity, kb.ID, 10,
	)
	requireFtsOutboxOnly(t, fetchAllFtsOutboxRows(t), "knowledgeBases:"+kb.ID)

	if affected, err := alice.Update(ctx, kb.ID, store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Renamed"),
	}); err != nil || affected != 1 {
		t.Fatalf("Update name = (%d, %v)", affected, err)
	}
	updated := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.KnowledgeBaseFtsOutboxEntity, kb.ID, 10,
	)
	if updated.Revision <= created.Revision {
		t.Fatalf("revision after update = %d (created %d)", updated.Revision, created.Revision)
	}

	// Changing is_public is a baseline priority-column change (priority 0).
	if affected, err := alice.Update(ctx, kb.ID, store.KnowledgeBaseUpdate{
		IsPublic: store.SetOptional(boolPtr(true)),
	}); err != nil || affected != 1 {
		t.Fatalf("Update is_public = (%d, %v)", affected, err)
	}
	publicChanged := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.KnowledgeBaseFtsOutboxEntity, kb.ID, 0,
	)
	if publicChanged.Revision <= updated.Revision {
		t.Fatalf("revision after is_public = %d (updated %d)", publicChanged.Revision, updated.Revision)
	}

	// A second KB writing the same is_public value keeps priority 10.
	kbSame, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{ID: "kb_same", Name: "Same"})
	if err != nil {
		t.Fatalf("Create same: %v", err)
	}
	truncateFtsOutbox(t)
	if affected, err := alice.Update(ctx, kbSame.ID, store.KnowledgeBaseUpdate{
		IsPublic: store.SetOptional(boolPtr(false)),
	}); err != nil || affected != 1 {
		t.Fatalf("Update same is_public = (%d, %v)", affected, err)
	}
	requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.KnowledgeBaseFtsOutboxEntity, kbSame.ID, 10,
	)

	// Out-of-scope update and delete leave the outbox untouched.
	truncateFtsOutbox(t)
	if affected, err := bob.Update(ctx, kb.ID, store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Bob edit"),
	}); err != nil || affected != 0 {
		t.Fatalf("bob Update = (%d, %v), want (0, nil)", affected, err)
	}
	if deleted, err := bob.Delete(ctx, kb.ID); err != nil || deleted != 0 {
		t.Fatalf("bob Delete = (%d, %v), want (0, nil)", deleted, err)
	}
	if rows := fetchAllFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("out-of-scope writes enqueued outbox rows: %v", outboxKeys(rows))
	}

	if deleted, err := alice.Delete(ctx, kb.ID); err != nil || deleted != 1 {
		t.Fatalf("Delete = (%d, %v)", deleted, err)
	}
	deletedRow := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.KnowledgeBaseFtsOutboxEntity, kb.ID, 0,
	)
	if deletedRow.Revision <= publicChanged.Revision {
		t.Fatalf("revision after delete = %d (public changed %d)", deletedRow.Revision, publicChanged.Revision)
	}

	// DeleteAll enqueues every deleted knowledge base at priority 0.
	if _, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{ID: "kb_all_1", Name: "All 1"}); err != nil {
		t.Fatalf("Create all 1: %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{ID: "kb_all_2", Name: "All 2"}); err != nil {
		t.Fatalf("Create all 2: %v", err)
	}
	truncateFtsOutbox(t)
	if deleted, err := alice.DeleteAll(ctx); err != nil || deleted != 3 {
		t.Fatalf("DeleteAll = (%d, %v), want (3, nil)", deleted, err)
	}
	rows := fetchAllFtsOutboxRows(t)
	for _, id := range []string{"kb_same", "kb_all_1", "kb_all_2"} {
		requireFtsOutboxRow(t, rows, store.KnowledgeBaseFtsOutboxEntity, id, 0)
	}
	requireFtsOutboxOnly(t, rows,
		"knowledgeBases:kb_same", "knowledgeBases:kb_all_1", "knowledgeBases:kb_all_2",
	)
	t.Log("[store-fts-outbox] knowledgeBases lifecycle enqueued create/update/is_public/delete/deleteAll")
}

func TestKnowledgeBaseStoreAddRemoveFilesFtsOutbox(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")

	ctx := testContext(t)
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	insertFileRow(t, fileFixture{ID: "f_1", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_2", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "docs_doc1", UserID: "alice", FileID: "f_1", Title: "Doc 1",
	})
	insertDocument(t, documentFixture{
		ID: "docs_null", UserID: "alice", Title: "Doc Null",
	})

	kb, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{ID: "kb_add", Name: "Add"})
	if err != nil {
		t.Fatalf("Create KB: %v", err)
	}
	truncateFtsOutbox(t)

	links, err := alice.AddFilesToKnowledgeBase(ctx, kb.ID, []string{"f_1", "f_2", "docs_null"})
	if err != nil || len(links) != 2 {
		t.Fatalf("AddFiles = (%d links, %v), want 2", len(links), err)
	}
	rows := fetchAllFtsOutboxRows(t)
	// Link inserts fan out files + mirror documents at priority 0.
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_1", 0)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_2", 0)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_doc1", 0)
	// documents.knowledge_base_id update is priority 10 (no priority column changed).
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_null", 10)
	requireFtsOutboxOnly(t, rows,
		"files:f_1", "files:f_2", "documents:docs_doc1", "documents:docs_null",
	)

	// Removing one link deletes the row and fans out file + mirror document.
	truncateFtsOutbox(t)
	affected, err := alice.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"f_1"})
	if err != nil || affected != 1 {
		t.Fatalf("Remove f_1 = (%d, %v), want (1, nil)", affected, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_1", 0)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_doc1", 0)
	requireFtsOutboxOnly(t, rows, "files:f_1", "documents:docs_doc1")

	// Removing a document without a mirror file only enqueues the detached
	// document at priority 10 (resolvedFileIDs empty, affected 0).
	truncateFtsOutbox(t)
	affected, err = alice.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"docs_null"})
	if err != nil || affected != 0 {
		t.Fatalf("Remove docs_null = (%d, %v), want (0, nil)", affected, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_null", 10)
	requireFtsOutboxOnly(t, rows, "documents:docs_null")

	// No-op removals do not enqueue.
	truncateFtsOutbox(t)
	if affected, err := alice.RemoveFilesFromKnowledgeBase(ctx, kb.ID, []string{"f_missing"}); err != nil || affected != 0 {
		t.Fatalf("Remove missing = (%d, %v), want (0, nil)", affected, err)
	}
	if rows := fetchAllFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("no-op remove enqueued %v", outboxKeys(rows))
	}

	// Workspace visibility sync: changed visibility is priority 0, unchanged
	// visibility stays priority 10.
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertFileRow(t, fileFixture{
		ID: "f_ws_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", FileID: "f_ws_private",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public", FileID: "f_ws_public",
	})
	insertDocument(t, documentFixture{
		ID: "docs_ws_null", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "public",
	})
	wsKB, err := aliceWS.Create(ctx, store.CreateKnowledgeBaseInput{
		ID: "kb_ws", Name: "WS", Visibility: ptr("public"),
	})
	if err != nil {
		t.Fatalf("Create workspace KB: %v", err)
	}
	truncateFtsOutbox(t)
	if _, err := aliceWS.AddFilesToKnowledgeBase(ctx, wsKB.ID,
		[]string{"f_ws_private", "f_ws_public", "docs_ws_null"}); err != nil {
		t.Fatalf("workspace AddFiles: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_ws_private", 0)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_ws_private", 0)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_ws_public", 0)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_ws_public", 0)
	// Unlinked document without visibility change keeps priority 10.
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_ws_null", 10)

	// Deleting a KB cascades links (files + mirror documents at priority 0)
	// and detaches documents.knowledge_base_id (priority 10).
	insertDocument(t, documentFixture{
		ID: "docs_kb_only", UserID: "alice", KnowledgeBaseID: kb.ID, Title: "KB only",
	})
	truncateFtsOutbox(t)
	if deleted, err := alice.Delete(ctx, kb.ID); err != nil || deleted != 1 {
		t.Fatalf("Delete KB = (%d, %v)", deleted, err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.KnowledgeBaseFtsOutboxEntity, kb.ID, 0)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_2", 0)
	requireFtsOutboxRow(t, rows, store.DocumentFtsOutboxEntity, "docs_kb_only", 10)
	t.Log("[store-fts-outbox] KB/file association add/remove/workspace/delete enqueued expected entities and priorities")
}

func installFailingOutboxTrigger(t *testing.T, prefix string) {
	t.Helper()
	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_kb_outbox_enqueue() RETURNS trigger AS $$
		BEGIN
			IF NEW.document_id LIKE '`+prefix+`%' THEN
				RAISE EXCEPTION 'simulated outbox failure' USING ERRCODE = '55000';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_kb_outbox_enqueue ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_kb_outbox_enqueue
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_kb_outbox_enqueue()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(), `DROP TRIGGER IF EXISTS test_fail_kb_outbox_enqueue ON fts_search_sync_outbox`)
		_, _ = testDB.ExecContext(context.Background(), `DROP FUNCTION IF EXISTS test_fail_kb_outbox_enqueue()`)
	})
}

func TestKnowledgeBaseStoreOutboxFailureRollsBackWrites(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_fail", Name: "Fail KB", UserID: "alice",
		WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{
		ID: "fail_kb_file", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertDocument(t, documentFixture{
		ID: "fail_kb_doc", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", FileID: "fail_kb_file",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "fail_kb_existing", Name: "Existing", UserID: "alice",
	})
	insertFileRow(t, fileFixture{ID: "fail_kb_link", UserID: "alice"})
	insertKnowledgeBaseFile(t, "fail_kb_existing", "fail_kb_link", "alice", nil)
	truncateFtsOutbox(t)

	installFailingOutboxTrigger(t, "fail_kb")

	ctx := testContext(t)
	aliceWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	alice := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	// AddFiles rolls back document attachment, visibility sync, link insert and outbox.
	if _, err := aliceWS.AddFilesToKnowledgeBase(ctx, "kb_fail",
		[]string{"fail_kb_file", "fail_kb_doc"}); err == nil {
		t.Fatal("AddFiles succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("AddFiles error = %v, want ErrDatabase", err)
	}
	if got := documentKnowledgeBaseID(t, "fail_kb_doc"); got.Valid {
		t.Fatalf("docs knowledge_base_id = %q after rollback, want NULL", got.String)
	}
	if vis := documentVisibility(t, "fail_kb_doc"); vis != "private" {
		t.Fatalf("document visibility = %q after rollback, want private", vis)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "fail_kb_file"); vis != "private" {
		t.Fatalf("file visibility = %q after rollback, want private", vis)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_fail"); len(got) != 0 {
		t.Fatalf("links after rollback = %v, want none", got)
	}

	// RemoveFiles rolls back both the document detach and the link delete.
	execSQL(t, `UPDATE documents SET knowledge_base_id = 'fail_kb_existing' WHERE id = 'fail_kb_doc'`)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('fail_kb_existing', 'fail_kb_file', 'alice', NULL)`)
	if affected, err := alice.RemoveFilesFromKnowledgeBase(ctx, "fail_kb_existing",
		[]string{"fail_kb_doc", "fail_kb_link"}); err == nil {
		t.Fatal("RemoveFiles succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("RemoveFiles error = %v, want ErrDatabase", err)
	} else if affected != 0 {
		t.Fatalf("RemoveFiles affected = %d, want 0 on error", affected)
	}
	if got := documentKnowledgeBaseID(t, "fail_kb_doc"); !got.Valid || got.String != "fail_kb_existing" {
		t.Fatalf("document knowledge_base_id after rollback = %+v, want fail_kb_existing", got)
	}
	if got := knowledgeBaseLinkFileIDs(t, "fail_kb_existing"); len(got) != 2 ||
		got[0] != "fail_kb_file" || got[1] != "fail_kb_link" {
		t.Fatalf("links after rollback = %v, want [fail_kb_file fail_kb_link]", got)
	}

	// KB create rolls back when the outbox enqueue fails.
	if _, err := alice.Create(ctx, store.CreateKnowledgeBaseInput{
		ID: "fail_kb_new", Name: "New",
	}); err == nil {
		t.Fatal("Create succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("Create error = %v, want ErrDatabase", err)
	}
	var kbCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_bases WHERE id = 'fail_kb_new'`).Scan(&kbCount); err != nil || kbCount != 0 {
		t.Fatalf("fail_kb_new count = %d, err=%v", kbCount, err)
	}

	// KB update rolls back the name change.
	if affected, err := alice.Update(ctx, "fail_kb_existing", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Changed"),
	}); err == nil {
		t.Fatal("Update succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("Update error = %v, want ErrDatabase", err)
	} else if affected != 0 {
		t.Fatalf("Update affected = %d, want 0 on error", affected)
	}
	var name string
	if err := testDB.QueryRowContext(ctx,
		`SELECT name FROM knowledge_bases WHERE id = 'fail_kb_existing'`).Scan(&name); err != nil || name != "Existing" {
		t.Fatalf("KB name = %q, err=%v, want Existing", name, err)
	}

	// KB delete rolls back the KB and its cascaded links.
	if affected, err := alice.Delete(ctx, "fail_kb_existing"); err == nil {
		t.Fatal("Delete succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("Delete error = %v, want ErrDatabase", err)
	} else if affected != 0 {
		t.Fatalf("Delete affected = %d, want 0 on error", affected)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_bases WHERE id = 'fail_kb_existing'`).Scan(&kbCount); err != nil || kbCount != 1 {
		t.Fatalf("fail_kb_existing count = %d, err=%v, want 1", kbCount, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, "fail_kb_existing"); len(got) != 2 ||
		got[0] != "fail_kb_file" || got[1] != "fail_kb_link" {
		t.Fatalf("links after failed delete = %v, want [fail_kb_file fail_kb_link]", got)
	}
	if rows := fetchAllFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("failed writes left outbox rows: %v", outboxKeys(rows))
	}
	t.Log("[store-fts-outbox] KB/association outbox failure rolled back add/remove/create/update/delete")
}

func TestFileWriteStoreFtsOutbox(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_files", Name: "Files KB", UserID: "alice"})
	truncateFtsOutbox(t)

	ctx := testContext(t)
	files := store.NewFileWriteStore(testDB, store.FileWriteStoreOptions{UserID: "alice"})

	plain, err := files.CreateFile(ctx, store.CreateFileInput{
		ID: "f_plain", FileType: "text/plain", Name: "plain.txt",
	})
	if err != nil || plain == nil {
		t.Fatalf("CreateFile plain = (%+v, %v)", plain, err)
	}
	rows := fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_plain", 10)
	requireFtsOutboxOnly(t, rows, "files:f_plain")

	truncateFtsOutbox(t)
	kbID := "kb_files"
	if _, err := files.CreateFile(ctx, store.CreateFileInput{
		ID: "f_linked", FileType: "text/plain", Name: "linked.txt", KnowledgeBaseID: &kbID,
	}); err != nil {
		t.Fatalf("CreateFile linked: %v", err)
	}
	rows = fetchAllFtsOutboxRows(t)
	requireFtsOutboxRow(t, rows, store.FileFtsOutboxEntity, "f_linked", 0)
	requireFtsOutboxOnly(t, rows, "files:f_linked")
	// UpdateFile enqueues priority 10; a visibility change is priority 0.
	truncateFtsOutbox(t)
	if _, err := files.UpdateFile(ctx, "f_plain", store.FileUpdate{
		Name: store.SetOptional("renamed.txt"),
	}); err != nil {
		t.Fatalf("UpdateFile name: %v", err)
	}
	updated := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.FileFtsOutboxEntity, "f_plain", 10,
	)
	truncateFtsOutbox(t)
	if _, err := files.UpdateFile(ctx, "f_plain", store.FileUpdate{
		Visibility: store.SetOptional("private"),
	}); err != nil {
		t.Fatalf("UpdateFile visibility: %v", err)
	}
	changed := requireFtsOutboxRow(
		t, fetchAllFtsOutboxRows(t), store.FileFtsOutboxEntity, "f_plain", 0,
	)
	if changed.Revision <= 0 {
		t.Fatalf("visibility change revision = %d", changed.Revision)
	}

	// Outbox failure rolls back file create + link and file update.
	installFailingOutboxTrigger(t, "fail_fw")
	truncateFtsOutbox(t)
	if _, err := files.CreateFile(ctx, store.CreateFileInput{
		ID: "fail_fw_file", FileType: "text/plain", Name: "fail.txt", KnowledgeBaseID: &kbID,
	}); err == nil {
		t.Fatal("CreateFile succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("CreateFile error = %v, want ErrDatabase", err)
	}
	var count int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM files WHERE id = 'fail_fw_file'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed file count = %d, err=%v", count, err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_base_files WHERE file_id = 'fail_fw_file'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed file link count = %d, err=%v", count, err)
	}
	if _, err := files.CreateFile(ctx, store.CreateFileInput{
		ID: "fail_fw_update", FileType: "text/plain", Name: "before.txt",
	}); err == nil {
		// Insert fails on outbox enqueue too, so seed via fixture instead.
		t.Fatal("CreateFile fail_fw_update unexpectedly succeeded")
	}
	insertFileRow(t, fileFixture{ID: "fail_fw_update", UserID: "alice", Name: "before.txt"})
	if _, err := files.UpdateFile(ctx, "fail_fw_update", store.FileUpdate{
		Name: store.SetOptional("after.txt"),
	}); err == nil {
		t.Fatal("UpdateFile succeeded despite outbox failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("UpdateFile error = %v, want ErrDatabase", err)
	}
	var fileName string
	if err := testDB.QueryRowContext(ctx,
		`SELECT name FROM files WHERE id = 'fail_fw_update'`).Scan(&fileName); err != nil || fileName != "before.txt" {
		t.Fatalf("file name = %q, err=%v, want before.txt", fileName, err)
	}
	if rows := fetchAllFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("failed file writes left outbox rows: %v", outboxKeys(rows))
	}
	_ = updated
	t.Log("[store-fts-outbox] FileWriteStore create/update/link enqueue and failure rollback verified")
}
