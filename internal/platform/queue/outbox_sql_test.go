package queue

import (
	"database/sql"
	"errors"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func openSQLTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close sql test db: %v", err)
		}
	})
	return db
}

func TestEnqueueSQLTxCoalescesAndRollsBack(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	db := openSQLTestDB(t)

	if _, err := EnqueueSQLTx(ctx, nil, []OutboxItem{{Entity: "documents", DocumentID: "doc_1"}}); !errors.Is(err, ErrNilTx) {
		t.Fatalf("nil tx error = %v, want ErrNilTx", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin rollback tx: %v", err)
	}
	if _, err := EnqueueSQLTx(ctx, tx, nil); err != nil {
		t.Fatalf("empty items error = %v", err)
	}
	if _, err := EnqueueSQLTx(ctx, tx, []OutboxItem{{Entity: "", DocumentID: "doc_1"}}); !errors.Is(err, ErrInvalidOutboxItem) {
		t.Fatalf("invalid item error = %v, want ErrInvalidOutboxItem", err)
	}
	count, err := EnqueueSQLTx(ctx, tx, []OutboxItem{
		{Entity: "documents", DocumentID: "doc_rollback", Priority: 10},
		{Entity: "documents", DocumentID: "doc_rollback", Priority: 0},
	})
	if err != nil || count != 1 {
		t.Fatalf("EnqueueSQLTx inside tx count=%d err=%v, want 1/nil", count, err)
	}
	var inTx int
	if err := tx.QueryRowContext(ctx,
		"SELECT count(*) FROM fts_search_sync_outbox WHERE entity = 'documents' AND document_id = 'doc_rollback'",
	).Scan(&inTx); err != nil {
		t.Fatalf("count in tx: %v", err)
	}
	if inTx != 1 {
		t.Fatalf("rows visible in tx = %d, want 1", inTx)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := countOutboxRows(ctx, t); got != 0 {
		t.Fatalf("outbox rows after rollback = %d, want 0", got)
	}

	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin commit tx: %v", err)
	}
	t.Cleanup(func() { _ = tx2.Rollback() })
	if _, err := EnqueueSQLTx(ctx, tx2, []OutboxItem{
		{Entity: "documents", DocumentID: "doc_commit", Priority: 7},
		{Entity: "documents", DocumentID: "doc_commit", Priority: 3},
	}); err != nil {
		t.Fatalf("EnqueueSQLTx commit: %v", err)
	}
	// Wait for the SQL statement to finish before committing; EnqueueSQLTx is
	// synchronous, so there is no background work.
	if err := tx2.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	before := fetchOutboxRow(ctx, t, "documents", "doc_commit")
	if before.Priority != 3 || before.Attempts != 0 || before.Dead || before.Revision <= 0 {
		t.Fatalf("committed row = %+v", before)
	}

	if _, err := testPool.Exec(ctx, `
		UPDATE fts_search_sync_outbox
		SET attempts = 4, dead_at = now(), last_error = 'stale', locked_until = now() + interval '1 hour'
		WHERE entity = 'documents' AND document_id = 'doc_commit'`); err != nil {
		t.Fatalf("dirty outbox row: %v", err)
	}
	tx3, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin revive tx: %v", err)
	}
	t.Cleanup(func() { _ = tx3.Rollback() })
	if _, err := EnqueueSQLTx(ctx, tx3, []OutboxItem{
		{Entity: "documents", DocumentID: "doc_commit", Priority: OutboxPriorityDestructive},
	}); err != nil {
		t.Fatalf("EnqueueSQLTx destructive: %v", err)
	}
	if err := tx3.Commit(); err != nil {
		t.Fatalf("commit revive: %v", err)
	}
	after := fetchOutboxRow(ctx, t, "documents", "doc_commit")
	if after.ID != before.ID || after.Priority != OutboxPriorityDestructive ||
		after.Attempts != 0 || after.Dead || after.Locked || after.LastError != "" ||
		after.Revision <= before.Revision {
		t.Fatalf("revived row = %+v (before=%+v)", after, before)
	}
	if got := countOutboxRows(ctx, t); got != 1 {
		t.Fatalf("outbox row count = %d, want 1 (coalesced)", got)
	}
	t.Logf("[outbox-sql-tx] rollback left 0 rows; coalesced priority=%d revision=%d; destructive revive priority=%d revision=%d rows=1",
		before.Priority, before.Revision, after.Priority, after.Revision)
}
