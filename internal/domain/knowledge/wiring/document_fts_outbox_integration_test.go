package wiring_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type wiringOutboxRow struct {
	Priority  int16
	Attempts  int32
	Revision  int64
	Locked    bool
	Dead      bool
	LastError string
}

func fetchWiringOutboxRow(t *testing.T, documentID string) (wiringOutboxRow, bool) {
	t.Helper()
	var row wiringOutboxRow
	err := testDB.QueryRowContext(context.Background(), `
		SELECT priority, attempts, revision,
		       locked_until IS NOT NULL, dead_at IS NOT NULL, COALESCE(last_error, '')
		FROM fts_search_sync_outbox
		WHERE entity = $1 AND document_id = $2`,
		store.DocumentFtsOutboxEntity, documentID,
	).Scan(&row.Priority, &row.Attempts, &row.Revision, &row.Locked, &row.Dead, &row.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return wiringOutboxRow{}, false
	}
	if err != nil {
		t.Fatalf("fetch wiring outbox row %q: %v", documentID, err)
	}
	return row, true
}

func countWiringOutboxRows(t *testing.T) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM fts_search_sync_outbox`).Scan(&count); err != nil {
		t.Fatalf("count wiring outbox rows: %v", err)
	}
	return count
}

func requireWiringOutboxRow(t *testing.T, documentID string) wiringOutboxRow {
	t.Helper()
	row, ok := fetchWiringOutboxRow(t, documentID)
	if !ok {
		t.Fatalf("missing outbox row for document %q", documentID)
	}
	if row.Attempts != 0 || row.Locked || row.Dead || row.LastError != "" || row.Revision <= 0 {
		t.Fatalf("outbox row for %q = %+v, want clean live row", documentID, row)
	}
	return row
}

func TestWiringDocumentAdaptersEnqueueFtsOutbox(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewDocumentWriter(testDB, actor)
	roomWriter := wiring.NewRoomWriter(testDB, actor)
	deleter := wiring.NewDocumentDeleter(testDB, actor)

	content := "created through wiring"
	created, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		Title:   "Wiring Doc",
		Content: &content,
	})
	if err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}
	createdRow := requireWiringOutboxRow(t, created.ID)
	if createdRow.Priority != 10 || countWiringOutboxRows(t) != 1 {
		t.Fatalf("outbox after CreateDocument = %+v rows=%d", createdRow, countWiringOutboxRows(t))
	}

	nextTitle := "Wiring Doc Updated"
	nextContent := "updated through room writer"
	updated, err := roomWriter.UpdateDocumentThroughRoom(ctx, created.ID, app.UpdateDocumentParams{
		Title:   &nextTitle,
		Content: &nextContent,
	}, actor)
	if err != nil {
		t.Fatalf("UpdateDocumentThroughRoom: %v", err)
	}
	updatedRow := requireWiringOutboxRow(t, created.ID)
	if updatedRow.Priority != 10 || updatedRow.Revision <= createdRow.Revision || countWiringOutboxRows(t) != 1 {
		t.Fatalf("outbox after update = %+v rows=%d (created=%+v)",
			updatedRow, countWiringOutboxRows(t), createdRow)
	}

	// Empty update params produce no row change and must not enqueue.
	beforeNoopUpdatedAt := updated.UpdatedAt
	noop, err := roomWriter.UpdateDocumentThroughRoom(ctx, created.ID, app.UpdateDocumentParams{}, actor)
	if err != nil {
		t.Fatalf("no-op UpdateDocumentThroughRoom: %v", err)
	}
	if !noop.UpdatedAt.Equal(beforeNoopUpdatedAt) {
		t.Fatalf("no-op update changed updated_at from %s to %s", beforeNoopUpdatedAt, noop.UpdatedAt)
	}
	afterNoopRow := requireWiringOutboxRow(t, created.ID)
	if afterNoopRow.Revision != updatedRow.Revision || countWiringOutboxRows(t) != 1 {
		t.Fatalf("no-op update changed outbox: before=%+v after=%+v rows=%d",
			updatedRow, afterNoopRow, countWiringOutboxRows(t))
	}

	// Validation failures and conflicts must not enqueue.
	if _, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		Title:           "Bad KB",
		KnowledgeBaseID: "missing_knowledge_base",
	}); err == nil {
		t.Fatal("CreateDocument with missing knowledge base succeeded")
	}
	stale := time.Now().Add(-time.Hour)
	if _, err := roomWriter.UpdateDocumentThroughRoom(ctx, created.ID, app.UpdateDocumentParams{
		Title:             &nextTitle,
		ExpectedUpdatedAt: &stale,
	}, actor); err == nil {
		t.Fatal("UpdateDocumentThroughRoom with stale expectedUpdatedAt succeeded")
	}
	if countWiringOutboxRows(t) != 1 {
		t.Fatalf("failed writes changed outbox rows: %d", countWiringOutboxRows(t))
	}
	if row := requireWiringOutboxRow(t, created.ID); row.Revision != updatedRow.Revision {
		t.Fatalf("failed writes advanced outbox revision: before=%d after=%d",
			updatedRow.Revision, row.Revision)
	}

	deleted, err := deleter.DeleteDocument(ctx, created.ID)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteDocument = (%d, %v), want (1, nil)", deleted, err)
	}
	deletedRow := requireWiringOutboxRow(t, created.ID)
	if deletedRow.Priority != 0 || deletedRow.Revision <= updatedRow.Revision || countWiringOutboxRows(t) != 1 {
		t.Fatalf("outbox after delete = %+v rows=%d (updated=%+v)",
			deletedRow, countWiringOutboxRows(t), updatedRow)
	}
	if deleted, err := deleter.DeleteDocument(ctx, created.ID); err != nil || deleted != 0 {
		t.Fatalf("repeat DeleteDocument = (%d, %v), want (0, nil)", deleted, err)
	}
	if countWiringOutboxRows(t) != 1 {
		t.Fatalf("repeat delete changed outbox rows: %d", countWiringOutboxRows(t))
	}
	t.Logf("[wiring-fts-outbox] create/update/delete coalesced priority 10->10->0 revisions %d->%d->%d",
		createdRow.Revision, updatedRow.Revision, deletedRow.Revision)
}

func TestWiringDocumentAdaptersRollBackOnOutboxFailure(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	ctx := testContext(t)
	actor := app.Actor{UserID: "alice"}
	writer := wiring.NewDocumentWriter(testDB, actor)
	roomWriter := wiring.NewRoomWriter(testDB, actor)
	deleter := wiring.NewDocumentDeleter(testDB, actor)

	content := "original"
	created, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		Title:   "Rollback Doc",
		Content: &content,
	})
	if err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}

	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_wiring_outbox_enqueue() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'simulated wiring outbox failure' USING ERRCODE = '55000';
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_wiring_outbox_enqueue ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_wiring_outbox_enqueue
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_wiring_outbox_enqueue()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(), `DROP TRIGGER IF EXISTS test_fail_wiring_outbox_enqueue ON fts_search_sync_outbox`)
		_, _ = testDB.ExecContext(context.Background(), `DROP FUNCTION IF EXISTS test_fail_wiring_outbox_enqueue()`)
	})

	beforeDocs := countDocuments(t)
	if _, err := writer.CreateDocument(ctx, app.CreateDocumentParams{
		Title:   "Should Roll Back",
		Content: &content,
	}); err == nil {
		t.Fatal("CreateDocument succeeded despite outbox failure")
	}
	if got := countDocuments(t); got != beforeDocs {
		t.Fatalf("documents after failed create = %d, want %d", got, beforeDocs)
	}

	next := "changed"
	if _, err := roomWriter.UpdateDocumentThroughRoom(ctx, created.ID, app.UpdateDocumentParams{
		Content: &next,
	}, actor); err == nil {
		t.Fatal("UpdateDocumentThroughRoom succeeded despite outbox failure")
	}
	var storedContent sql.NullString
	if err := testDB.QueryRowContext(ctx,
		`SELECT content FROM documents WHERE id = $1`, created.ID).Scan(&storedContent); err != nil {
		t.Fatalf("load document content: %v", err)
	}
	if !storedContent.Valid || storedContent.String != "original" {
		t.Fatalf("content after failed update = %v, want original", storedContent)
	}

	if _, err := deleter.DeleteDocument(ctx, created.ID); err == nil {
		t.Fatal("DeleteDocument succeeded despite outbox failure")
	}
	if row := loadDocumentRow(t, created.ID); row == nil {
		t.Fatal("document missing after failed delete")
	}
	t.Log("[wiring-fts-outbox] outbox failure rolled back create/update/delete through wiring adapters")
}
