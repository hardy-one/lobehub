package store_test

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

type documentOutboxRow struct {
	ID         string
	Entity     string
	DocumentID string
	Priority   int16
	Attempts   int32
	Revision   int64
	Locked     bool
	Dead       bool
	LastError  string
}

func fetchDocumentOutboxRow(t *testing.T, documentID string) (documentOutboxRow, bool) {
	t.Helper()
	var row documentOutboxRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id::text, entity, document_id, priority, attempts, revision,
		       locked_until IS NOT NULL, dead_at IS NOT NULL, COALESCE(last_error, '')
		FROM fts_search_sync_outbox
		WHERE entity = 'documents' AND document_id = $1`, documentID).Scan(
		&row.ID,
		&row.Entity,
		&row.DocumentID,
		&row.Priority,
		&row.Attempts,
		&row.Revision,
		&row.Locked,
		&row.Dead,
		&row.LastError,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return documentOutboxRow{}, false
	}
	if err != nil {
		t.Fatalf("fetch outbox row for %q: %v", documentID, err)
	}
	return row, true
}

func listDocumentOutboxIDs(t *testing.T) []string {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `
		SELECT entity || ':' || document_id
		FROM fts_search_sync_outbox
		ORDER BY entity, document_id`)
	if err != nil {
		t.Fatalf("list outbox rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan outbox row: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read outbox rows: %v", err)
	}
	return ids
}

func requireDocumentOutboxRow(
	t *testing.T,
	documentID string,
	priority int16,
) documentOutboxRow {
	t.Helper()
	row, ok := fetchDocumentOutboxRow(t, documentID)
	if !ok {
		t.Fatalf("outbox row for document %q is missing", documentID)
	}
	if row.Entity != store.DocumentFtsOutboxEntity || row.DocumentID != documentID {
		t.Fatalf("outbox row identity = %q/%q", row.Entity, row.DocumentID)
	}
	if row.Priority != priority || row.Attempts != 0 || row.Locked || row.Dead || row.LastError != "" {
		t.Fatalf("outbox row for %q = %+v, want priority=%d clean", documentID, row, priority)
	}
	if row.Revision <= 0 {
		t.Fatalf("outbox row for %q revision = %d, want > 0", documentID, row.Revision)
	}
	return row
}

func TestDocumentStoreWriteEnqueuesFtsOutbox(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	content := "hello outbox"
	created, err := alice.Create(ctx, store.CreateDocumentRecord{
		Title:          ptr("Outbox Doc"),
		Content:        &content,
		FileType:       store.CustomDocumentFileType,
		SourceType:     "api",
		TotalCharCount: len(content),
		TotalLineCount: 1,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	createdRow := requireDocumentOutboxRow(t, created.ID, 10)
	if ids := listDocumentOutboxIDs(t); len(ids) != 1 || ids[0] != "documents:"+created.ID {
		t.Fatalf("outbox rows after create = %v", ids)
	}

	// Updates keep one coalesced row and advance its revision.
	nextContent := "updated outbox"
	updatedAt, err := alice.Update(ctx, created.ID, store.DocumentUpdate{
		Content: store.SetOptional(&nextContent),
	})
	if err != nil || updatedAt == nil {
		t.Fatalf("Update = (%v, %v)", updatedAt, err)
	}
	updatedRow := requireDocumentOutboxRow(t, created.ID, 10)
	if updatedRow.ID != createdRow.ID || updatedRow.Revision <= createdRow.Revision {
		t.Fatalf("outbox after update = %+v (created=%+v)", updatedRow, createdRow)
	}

	// A dirty dead-lettered row is revived by the next write.
	if _, err := testDB.ExecContext(ctx, `
		UPDATE fts_search_sync_outbox
		SET attempts = 5, dead_at = now(), last_error = 'stale', locked_until = now() + interval '1 hour'
		WHERE entity = 'documents' AND document_id = $1`, created.ID); err != nil {
		t.Fatalf("dirty outbox row: %v", err)
	}
	dirty, _ := fetchDocumentOutboxRow(t, created.ID)
	if _, err := alice.Update(ctx, created.ID, store.DocumentUpdate{
		Title: store.SetOptional(ptr("Revived")),
	}); err != nil {
		t.Fatalf("Update reviving outbox: %v", err)
	}
	revived := requireDocumentOutboxRow(t, created.ID, 10)
	if revived.ID != createdRow.ID || revived.Revision <= dirty.Revision {
		t.Fatalf("revived outbox row = %+v (dirty=%+v)", revived, dirty)
	}
	if ids := listDocumentOutboxIDs(t); len(ids) != 1 {
		t.Fatalf("outbox rows after revive = %v, want 1 coalesced row", ids)
	}

	deleted, err := alice.Delete(ctx, created.ID)
	if err != nil || deleted != 1 {
		t.Fatalf("Delete = (%d, %v), want (1, nil)", deleted, err)
	}
	deletedRow := requireDocumentOutboxRow(t, created.ID, 0)
	if deletedRow.ID != createdRow.ID || deletedRow.Revision <= revived.Revision {
		t.Fatalf("outbox after delete = %+v (revived=%+v)", deletedRow, revived)
	}
	if ids := listDocumentOutboxIDs(t); len(ids) != 1 {
		t.Fatalf("outbox rows after delete = %v, want 1 coalesced row", ids)
	}
	t.Logf("[store-fts-outbox] create/update/revive/delete coalesced on %s; revisions %d -> %d -> %d -> %d; final priority=%d",
		created.ID, createdRow.Revision, updatedRow.Revision, revived.Revision, deletedRow.Revision, deletedRow.Priority)
}

func TestDocumentStoreDeleteSubtreeEnqueuesDeletedIDs(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertDocument(t, documentFixture{
		ID: "outbox_folder", UserID: "alice", FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{ID: "outbox_child", UserID: "alice", ParentID: "outbox_folder"})
	insertDocument(t, documentFixture{
		ID: "outbox_subfolder", UserID: "alice", ParentID: "outbox_folder",
		FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "outbox_subchild", UserID: "alice", ParentID: "outbox_subfolder",
	})
	insertDocument(t, documentFixture{ID: "bob_outbox_doc", UserID: "bob"})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	deleted, err := alice.DeleteSubtree(ctx, "outbox_folder")
	if err != nil || deleted != 4 {
		t.Fatalf("DeleteSubtree = (%d, %v), want (4, nil)", deleted, err)
	}

	want := []string{
		"documents:outbox_child",
		"documents:outbox_folder",
		"documents:outbox_subchild",
		"documents:outbox_subfolder",
	}
	got := listDocumentOutboxIDs(t)
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("outbox rows after subtree delete = %v, want %v", got, want)
	}
	for _, id := range []string{"outbox_child", "outbox_folder", "outbox_subchild", "outbox_subfolder"} {
		row := requireDocumentOutboxRow(t, id, 0)
		if row.Revision <= 0 {
			t.Fatalf("outbox row %q revision = %d", id, row.Revision)
		}
	}
	if _, ok := fetchDocumentOutboxRow(t, "bob_outbox_doc"); ok {
		t.Fatal("outbound child from another scope was enqueued")
	}
	t.Logf("[store-fts-outbox] subtree delete enqueued %v with priority 0", got)
}

func TestDocumentStoreOutboxSkipsNoChangePaths(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertDocument(t, documentFixture{ID: "alice_doc", UserID: "alice", Title: "alice"})
	insertDocument(t, documentFixture{ID: "bob_doc", UserID: "bob", Title: "bob"})
	insertDocument(t, documentFixture{
		ID: "alice_existing_folder", UserID: "alice", Title: "existing",
		Filename: "existing", FileType: store.DocumentFolderFileType,
	})

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	carol := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol"})

	if updatedAt, err := alice.Update(ctx, "missing_doc", store.DocumentUpdate{
		Title: store.SetOptional(ptr("nope")),
	}); err != nil || updatedAt != nil {
		t.Fatalf("Update(missing) = (%v, %v), want (nil, nil)", updatedAt, err)
	}
	if updatedAt, err := alice.Update(ctx, "bob_doc", store.DocumentUpdate{
		Title: store.SetOptional(ptr("out of scope")),
	}); err != nil || updatedAt != nil {
		t.Fatalf("Update(out of scope) = (%v, %v), want (nil, nil)", updatedAt, err)
	}
	if deleted, err := alice.Delete(ctx, "missing_doc"); err != nil || deleted != 0 {
		t.Fatalf("Delete(missing) = (%d, %v), want (0, nil)", deleted, err)
	}
	if deleted, err := alice.Delete(ctx, "bob_doc"); err != nil || deleted != 0 {
		t.Fatalf("Delete(out of scope) = (%d, %v), want (0, nil)", deleted, err)
	}
	if deleted, err := alice.DeleteSubtree(ctx, "missing_folder"); err != nil || deleted != 0 {
		t.Fatalf("DeleteSubtree(missing) = (%d, %v), want (0, nil)", deleted, err)
	}
	if deleted, err := carol.DeleteAll(ctx); err != nil || deleted != 0 {
		t.Fatalf("DeleteAll(empty scope) = (%d, %v), want (0, nil)", deleted, err)
	}
	if _, err := alice.FindOrCreateFolder(ctx, "existing", nil); err != nil {
		t.Fatalf("FindOrCreateFolder(existing): %v", err)
	}
	if ids, err := alice.SyncFromFile(ctx, "missing_file", store.SyncFromFilePatch{
		Name: store.SetOptional("renamed"),
	}); err != nil || len(ids) != 0 {
		t.Fatalf("SyncFromFile(missing) = (%v, %v), want empty", ids, err)
	}
	if ids := listDocumentOutboxIDs(t); len(ids) != 0 {
		t.Fatalf("no-change paths enqueued outbox rows: %v", ids)
	}

	insertFile(t, "outbox_sync_file", "alice", nil)
	insertDocument(t, documentFixture{
		ID: "outbox_sync_doc", UserID: "alice", FileID: "outbox_sync_file", Title: "old",
	})
	ids, err := alice.SyncFromFile(ctx, "outbox_sync_file", store.SyncFromFilePatch{
		Name: store.SetOptional("new"),
	})
	if err != nil || len(ids) != 1 || ids[0] != "outbox_sync_doc" {
		t.Fatalf("SyncFromFile = (%v, %v), want [outbox_sync_doc]", ids, err)
	}
	requireDocumentOutboxRow(t, "outbox_sync_doc", 10)
	if got := listDocumentOutboxIDs(t); len(got) != 1 || got[0] != "documents:outbox_sync_doc" {
		t.Fatalf("outbox rows after SyncFromFile = %v", got)
	}
	t.Log("[store-fts-outbox] no-op/out-of-scope paths left 0 rows; SyncFromFile enqueued priority 10")
}

func TestDocumentStoreOutboxFailureRollsBackWrites(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	alice := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	// Seed rows that will participate in update/delete rollback checks before
	// installing the failing outbox trigger.
	content := "before"
	insertDocument(t, documentFixture{
		ID: "fail_outbox_update", UserID: "alice", Title: "update", Content: &content,
	})
	insertDocument(t, documentFixture{ID: "fail_outbox_delete", UserID: "alice", Title: "delete"})
	insertDocument(t, documentFixture{
		ID: "fail_outbox_folder", UserID: "alice", FileType: store.DocumentFolderFileType,
	})
	insertDocument(t, documentFixture{
		ID: "fail_outbox_child", UserID: "alice", ParentID: "fail_outbox_folder",
	})
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_outbox_enqueue() RETURNS trigger AS $$
		BEGIN
			IF NEW.document_id LIKE 'fail_outbox%' THEN
				RAISE EXCEPTION 'simulated outbox failure' USING ERRCODE = '55000';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_outbox_enqueue ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_outbox_enqueue
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_outbox_enqueue()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(), `DROP TRIGGER IF EXISTS test_fail_outbox_enqueue ON fts_search_sync_outbox`)
		_, _ = testDB.ExecContext(context.Background(), `DROP FUNCTION IF EXISTS test_fail_outbox_enqueue()`)
	})

	// Create rolls back the document when outbox enqueue fails.
	if _, err := alice.Create(ctx, store.CreateDocumentRecord{
		ID:         "fail_outbox_create",
		Title:      ptr("create"),
		FileType:   store.CustomDocumentFileType,
		SourceType: "api",
	}); err == nil {
		t.Fatal("Create succeeded despite outbox enqueue failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("Create error = %v, want ErrDatabase", err)
	}
	assertDocumentAbsent(t, "fail_outbox_create")

	// Update rolls back the document row when outbox enqueue fails.
	next := "after"
	if _, err := alice.Update(ctx, "fail_outbox_update", store.DocumentUpdate{
		Content: store.SetOptional(&next),
	}); err == nil {
		t.Fatal("Update succeeded despite outbox enqueue failure")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("Update error = %v, want ErrDatabase", err)
	}
	assertDocumentContent(t, "fail_outbox_update", "before")

	// Delete rolls back when outbox enqueue fails.
	if _, err := alice.Delete(ctx, "fail_outbox_delete"); err == nil {
		t.Fatal("Delete succeeded despite outbox enqueue failure")
	}
	assertDocumentPresent(t, "fail_outbox_delete")

	// Subtree delete rolls back the whole subtree.
	if _, err := alice.DeleteSubtree(ctx, "fail_outbox_folder"); err == nil {
		t.Fatal("DeleteSubtree succeeded despite outbox enqueue failure")
	}
	assertDocumentPresent(t, "fail_outbox_folder")
	assertDocumentPresent(t, "fail_outbox_child")

	// DeleteAll rolls back every delete in the scope.
	if _, err := alice.DeleteAll(ctx); err == nil {
		t.Fatal("DeleteAll succeeded despite outbox enqueue failure")
	}
	for _, id := range []string{"fail_outbox_update", "fail_outbox_delete", "fail_outbox_folder", "fail_outbox_child"} {
		assertDocumentPresent(t, id)
	}
	if ids := listDocumentOutboxIDs(t); len(ids) != 0 {
		t.Fatalf("failed writes left outbox rows: %v", ids)
	}
	t.Log("[store-fts-outbox] outbox enqueue failure rolled back create/update/delete/subtree/deleteAll")
}

func assertDocumentAbsent(t *testing.T, id string) {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM documents WHERE id = $1`, id).Scan(&count); err != nil {
		t.Fatalf("count document %q: %v", id, err)
	}
	if count != 0 {
		t.Fatalf("document %q exists after rollback", id)
	}
}

func assertDocumentPresent(t *testing.T, id string) {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM documents WHERE id = $1`, id).Scan(&count); err != nil {
		t.Fatalf("count document %q: %v", id, err)
	}
	if count != 1 {
		t.Fatalf("document %q count = %d after rollback, want 1", id, count)
	}
}

func assertDocumentContent(t *testing.T, id, want string) {
	t.Helper()
	var content sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT content FROM documents WHERE id = $1`, id).Scan(&content); err != nil {
		t.Fatalf("load content of %q: %v", id, err)
	}
	if !content.Valid || content.String != want {
		t.Fatalf("document %q content = %v, want %q after rollback", id, content, want)
	}
}
