package queue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// riverUniqueOpts mirrors river.UniqueOpts without importing it so the test
// compares values structurally.
type riverUniqueOpts struct {
	ByArgs      bool
	ByPeriod    time.Duration
	ByQueue     bool
	ByState     []JobState
	ExcludeKind bool
}

type outboxRow struct {
	ID          string
	Entity      string
	DocumentID  string
	Priority    int16
	Attempts    int32
	Revision    int64
	AvailableAt time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Locked      bool
	Dead        bool
	LastError   string
}

func fetchOutboxRow(ctx context.Context, t *testing.T, entity, documentID string) outboxRow {
	t.Helper()
	var row outboxRow
	err := testPool.QueryRow(ctx, `
		SELECT id::text, entity, document_id, priority, attempts, revision,
		       available_at, created_at, updated_at,
		       locked_until IS NOT NULL, dead_at IS NOT NULL, COALESCE(last_error, '')
		FROM fts_search_sync_outbox
		WHERE entity = $1 AND document_id = $2`, entity, documentID).Scan(
		&row.ID, &row.Entity, &row.DocumentID, &row.Priority, &row.Attempts, &row.Revision,
		&row.AvailableAt, &row.CreatedAt, &row.UpdatedAt,
		&row.Locked, &row.Dead, &row.LastError,
	)
	if err != nil {
		t.Fatalf("fetch outbox row %s/%s: %v", entity, documentID, err)
	}
	return row
}

func countOutboxRows(ctx context.Context, t *testing.T) int {
	t.Helper()
	var count int
	if err := testPool.QueryRow(ctx, "SELECT count(*) FROM fts_search_sync_outbox").Scan(&count); err != nil {
		t.Fatalf("count outbox rows: %v", err)
	}
	return count
}

func TestOutboxSchemaMatchesBaseline(t *testing.T) {
	ctx := testContext(t)
	rows, err := testPool.Query(ctx, `
		SELECT column_name || ':' || data_type || ':' || is_nullable || ':' || COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'fts_search_sync_outbox'
		ORDER BY ordinal_position`)
	if err != nil {
		t.Fatalf("query outbox columns: %v", err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatalf("scan outbox column: %v", err)
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read outbox columns: %v", err)
	}
	want := []string{
		"attempts:integer:NO:0",
		"available_at:timestamp with time zone:NO:now()",
		"created_at:timestamp with time zone:NO:now()",
		"dead_at:timestamp with time zone:YES:",
		"document_id:text:NO:",
		"entity:text:NO:",
		"id:uuid:NO:gen_random_uuid()",
		"last_error:text:YES:",
		"locked_until:timestamp with time zone:YES:",
		"priority:smallint:NO:10",
		"revision:bigint:NO:nextval('fts_search_sync_revision_seq'::regclass)",
		"updated_at:timestamp with time zone:NO:now()",
	}
	if strings.Join(columns, "\n") != strings.Join(want, "\n") {
		t.Fatalf("outbox columns:\n%s\nwant:\n%s", strings.Join(columns, "\n"), strings.Join(want, "\n"))
	}

	indexRows, err := testPool.Query(ctx, `
		SELECT indexname
		FROM pg_indexes
		WHERE schemaname = 'public' AND tablename = 'fts_search_sync_outbox'
		ORDER BY indexname`)
	if err != nil {
		t.Fatalf("query outbox indexes: %v", err)
	}
	defer indexRows.Close()
	var indexes []string
	for indexRows.Next() {
		var name string
		if err := indexRows.Scan(&name); err != nil {
			t.Fatalf("scan outbox index: %v", err)
		}
		indexes = append(indexes, name)
	}
	wantIndexes := []string{
		"fts_search_sync_outbox_claim_idx",
		"fts_search_sync_outbox_dead_idx",
		"fts_search_sync_outbox_entity_document_id_unique",
		"fts_search_sync_outbox_lease_idx",
		"fts_search_sync_outbox_pkey",
	}
	if strings.Join(indexes, ",") != strings.Join(wantIndexes, ",") {
		t.Fatalf("outbox indexes = %v, want %v", indexes, wantIndexes)
	}
	t.Logf("[outbox-schema] 12 baseline columns and %d indexes confirmed", len(indexes))
}

func TestOutboxConfigAndValidation(t *testing.T) {
	if _, err := NewOutbox(nil, OutboxConfig{}); !errors.Is(err, ErrNilOutboxDB) {
		t.Fatalf("NewOutbox(nil) error = %v, want ErrNilOutboxDB", err)
	}
	ob, err := NewOutbox(testPool, OutboxConfig{})
	if err != nil {
		t.Fatalf("NewOutbox defaults: %v", err)
	}
	if ob.cfg.LeaseDuration != OutboxDefaultLeaseDuration || ob.cfg.MaxAttempts != OutboxDefaultMaxAttempts ||
		ob.cfg.BackoffBase != OutboxDefaultBackoffBase || ob.cfg.BackoffCap != OutboxDefaultBackoffCap {
		t.Fatalf("default config = %+v", ob.cfg)
	}
	invalid := []OutboxConfig{
		{LeaseDuration: -time.Second},
		{MaxAttempts: -1},
		{BackoffBase: -time.Second},
		{BackoffCap: -time.Second},
		{BackoffBase: time.Hour, BackoffCap: time.Minute},
	}
	for _, cfg := range invalid {
		if _, err := NewOutbox(testPool, cfg); !errors.Is(err, ErrInvalidOutboxConfig) {
			t.Errorf("NewOutbox(%+v) error = %v, want ErrInvalidOutboxConfig", cfg, err)
		}
	}

	ctx := testContext(t)
	if _, err := ob.EnqueueTx(ctx, nil, []OutboxItem{{Entity: "messages", DocumentID: "x", Priority: 10}}); !errors.Is(err, ErrNilTx) {
		t.Fatalf("EnqueueTx nil tx error = %v, want ErrNilTx", err)
	}
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "", DocumentID: "x"}}); !errors.Is(err, ErrInvalidOutboxItem) {
		t.Fatalf("Enqueue empty entity error = %v, want ErrInvalidOutboxItem", err)
	}
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: ""}}); !errors.Is(err, ErrInvalidOutboxItem) {
		t.Fatalf("Enqueue empty document error = %v, want ErrInvalidOutboxItem", err)
	}
	if _, err := ob.Acknowledge(ctx, []OutboxEntry{{Entity: "messages", DocumentID: "x", Revision: 1}}); !errors.Is(err, ErrInvalidOutboxEntry) {
		t.Fatalf("Acknowledge missing token error = %v, want ErrInvalidOutboxEntry", err)
	}
	if _, err := ob.Fail(ctx, []OutboxFailure{{OutboxEntry: OutboxEntry{Entity: "messages", DocumentID: "x", Revision: 1, LeaseToken: "1"}}}); err != nil {
		// Unmatched tokens simply update nothing.
		t.Fatalf("Fail unmatched token error = %v", err)
	}

	long := strings.Repeat("错", OutboxMaxErrorLength+25)
	if got := []rune(formatOutboxError(errors.New(long))); len(got) != OutboxMaxErrorLength {
		t.Fatalf("formatOutboxError rune length = %d, want %d", len(got), OutboxMaxErrorLength)
	}
	if got := formatOutboxError(nil); got != "unknown error" {
		t.Fatalf("formatOutboxError(nil) = %q", got)
	}
}

func TestOutboxEnqueueAndCoalesce(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}

	count, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "msg_1", Priority: OutboxPriorityDefault}})
	if err != nil || count != 1 {
		t.Fatalf("initial enqueue count=%d err=%v", count, err)
	}
	row := fetchOutboxRow(ctx, t, "messages", "msg_1")
	if row.Attempts != 0 || row.Dead || row.Locked || row.LastError != "" || row.Priority != OutboxPriorityDefault || row.Revision <= 0 {
		t.Fatalf("initial row = %+v", row)
	}
	if delta := time.Since(row.AvailableAt); delta < -time.Second || delta > 5*time.Second {
		t.Fatalf("initial available_at = %s (delta %s)", row.AvailableAt, delta)
	}

	// Duplicate items in one batch coalesce and keep the lowest priority.
	count, err = ob.Enqueue(ctx, []OutboxItem{
		{Entity: "messages", DocumentID: "msg_2", Priority: 7},
		{Entity: "messages", DocumentID: "msg_2", Priority: 3},
	})
	if err != nil || count != 1 {
		t.Fatalf("batch coalesce count=%d err=%v", count, err)
	}
	row2 := fetchOutboxRow(ctx, t, "messages", "msg_2")
	if row2.Priority != 3 {
		t.Fatalf("coalesced priority = %d, want 3", row2.Priority)
	}

	// Dirty row (attempts, dead, error, lease) is revived by a newer change.
	if _, err := testPool.Exec(ctx, `
		UPDATE fts_search_sync_outbox
		SET attempts = 5, dead_at = now(), last_error = 'stale error', locked_until = now() + interval '1 hour'
		WHERE entity = 'messages' AND document_id = 'msg_1'`); err != nil {
		t.Fatalf("dirty outbox row: %v", err)
	}
	before := fetchOutboxRow(ctx, t, "messages", "msg_1")
	count, err = ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "msg_1", Priority: OutboxPriorityDestructive}})
	if err != nil || count != 1 {
		t.Fatalf("revive enqueue count=%d err=%v", count, err)
	}
	revived := fetchOutboxRow(ctx, t, "messages", "msg_1")
	if revived.Attempts != 0 || revived.Dead || revived.Locked || revived.LastError != "" {
		t.Fatalf("revived row = %+v", revived)
	}
	if revived.Priority != OutboxPriorityDestructive || revived.Revision <= before.Revision {
		t.Fatalf("revived priority=%d revision=%d (was %d)", revived.Priority, revived.Revision, before.Revision)
	}
	if !revived.CreatedAt.Equal(before.CreatedAt) {
		t.Fatalf("revive changed created_at from %s to %s", before.CreatedAt, revived.CreatedAt)
	}
	t.Logf("[outbox-enqueue] coalesced msg_2 priority=3; revived msg_1 revision %d->%d priority=%d attempts=%d",
		before.Revision, revived.Revision, revived.Priority, revived.Attempts)
}

func TestOutboxEnqueueTxRollbackAndCommit(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	count, err := ob.EnqueueTx(ctx, tx, []OutboxItem{{Entity: "messages", DocumentID: "tx_rollback", Priority: 10}})
	if err != nil || count != 1 {
		t.Fatalf("EnqueueTx count=%d err=%v", count, err)
	}
	var inTx int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM fts_search_sync_outbox WHERE document_id = 'tx_rollback'").Scan(&inTx); err != nil {
		t.Fatalf("count inside tx: %v", err)
	}
	if inTx != 1 {
		t.Fatalf("row count inside tx = %d, want 1", inTx)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := countOutboxRows(ctx, t); got != 0 {
		t.Fatalf("outbox rows after rollback = %d, want 0", got)
	}

	tx2, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}
	t.Cleanup(func() { _ = tx2.Rollback(context.Background()) })
	count, err = ob.EnqueueTx(ctx, tx2, []OutboxItem{{Entity: "messages", DocumentID: "tx_commit", Priority: 4}})
	if err != nil || count != 1 {
		t.Fatalf("EnqueueTx commit count=%d err=%v", count, err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	row := fetchOutboxRow(ctx, t, "messages", "tx_commit")
	if row.Priority != 4 || row.Attempts != 0 || row.Dead {
		t.Fatalf("committed row = %+v", row)
	}
	if got := countOutboxRows(ctx, t); got != 1 {
		t.Fatalf("outbox rows after commit = %d, want 1", got)
	}
	t.Logf("[outbox-enqueue-tx] rolled-back item left 0 rows; committed item row id=%s priority=%d", row.ID, row.Priority)
}

func TestOutboxClaimFencingAcknowledgeRelease(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{LeaseDuration: time.Minute})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}
	if _, err := ob.Enqueue(ctx, []OutboxItem{
		{Entity: "messages", DocumentID: "doc_b", Priority: OutboxPriorityDefault},
		{Entity: "messages", DocumentID: "doc_a", Priority: OutboxPriorityDestructive},
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	claimed, err := ob.Claim(ctx, 10)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("Claim len=%d err=%v", len(claimed), err)
	}
	if claimed[0].DocumentID != "doc_a" || claimed[1].DocumentID != "doc_b" {
		t.Fatalf("claim order = %s,%s, want priority order doc_a,doc_b", claimed[0].DocumentID, claimed[1].DocumentID)
	}
	for _, entry := range claimed {
		if entry.LeaseToken == "" || entry.ID == "" || entry.Revision <= 0 || entry.Attempts != 0 {
			t.Fatalf("claimed entry = %+v", entry)
		}
		row := fetchOutboxRow(ctx, t, entry.Entity, entry.DocumentID)
		if !row.Locked {
			t.Fatalf("claimed row not locked: %+v", row)
		}
	}
	if again, err := ob.Claim(ctx, 10); err != nil || len(again) != 0 {
		t.Fatalf("second claim len=%d err=%v, want 0 (all leased)", len(again), err)
	}

	stale := claimed[0]
	stale.LeaseToken = "0"
	if n, err := ob.Acknowledge(ctx, []OutboxEntry{stale}); err != nil || n != 0 {
		t.Fatalf("stale acknowledge n=%d err=%v, want 0", n, err)
	}
	if n, err := ob.Release(ctx, []OutboxEntry{stale}); err != nil || n != 0 {
		t.Fatalf("stale release n=%d err=%v, want 0", n, err)
	}
	if n, err := ob.Release(ctx, []OutboxEntry{claimed[0]}); err != nil || n != 1 {
		t.Fatalf("release doc_a n=%d err=%v, want 1", n, err)
	}
	reclaimed, err := ob.Claim(ctx, 10)
	if err != nil || len(reclaimed) != 1 || reclaimed[0].DocumentID != "doc_a" {
		t.Fatalf("reclaim = %+v err=%v, want doc_a", reclaimed, err)
	}
	if n, err := ob.Acknowledge(ctx, []OutboxEntry{reclaimed[0], claimed[1]}); err != nil || n != 2 {
		t.Fatalf("acknowledge both n=%d err=%v, want 2", n, err)
	}
	if got := countOutboxRows(ctx, t); got != 0 {
		t.Fatalf("outbox rows after acknowledge = %d, want 0", got)
	}

	// Revision fencing: bumping revision invalidates settlement with the old entry.
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "doc_rev", Priority: OutboxPriorityDefault}}); err != nil {
		t.Fatalf("enqueue doc_rev: %v", err)
	}
	revClaimed, err := ob.Claim(ctx, 10)
	if err != nil || len(revClaimed) != 1 {
		t.Fatalf("claim doc_rev = %+v err=%v", revClaimed, err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE fts_search_sync_outbox SET revision = nextval('fts_search_sync_revision_seq') WHERE entity = 'messages' AND document_id = 'doc_rev'`); err != nil {
		t.Fatalf("bump revision: %v", err)
	}
	if n, err := ob.Acknowledge(ctx, revClaimed); err != nil || n != 0 {
		t.Fatalf("revision-fenced acknowledge n=%d err=%v, want 0", n, err)
	}
	if n, err := ob.Release(ctx, revClaimed); err != nil || n != 0 {
		t.Fatalf("revision-fenced release n=%d err=%v, want 0", n, err)
	}
	t.Logf("[outbox-claim] priority order doc_a,doc_b; stale lease and bumped revision were fenced; ack removed %d rows", 2)
}

func TestOutboxLeaseExpiryRequeuesWithBackoff(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{
		LeaseDuration: time.Minute,
		MaxAttempts:   3,
		BackoffBase:   300 * time.Millisecond,
		BackoffCap:    time.Second,
	})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "doc_expire", Priority: OutboxPriorityDefault}}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := ob.Claim(ctx, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %+v err=%v", claimed, err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE fts_search_sync_outbox
		SET locked_until = now() - interval '1 second', available_at = now() - interval '1 second'
		WHERE entity = 'messages' AND document_id = 'doc_expire'`); err != nil {
		t.Fatalf("expire lease: %v", err)
	}

	expiryPass, err := ob.Claim(ctx, 10)
	if err != nil || len(expiryPass) != 0 {
		t.Fatalf("claim after expiry len=%d err=%v, want 0 (requeued with backoff)", len(expiryPass), err)
	}
	row := fetchOutboxRow(ctx, t, "messages", "doc_expire")
	if row.Attempts != 1 || row.Dead || row.Locked {
		t.Fatalf("row after lease expiry = %+v", row)
	}
	if row.LastError != leaseExpiredLastError {
		t.Fatalf("last_error = %q, want %q", row.LastError, leaseExpiredLastError)
	}
	retryWait := time.Until(row.AvailableAt)
	if retryWait <= 0 || retryWait > 2*time.Second {
		t.Fatalf("backoff wait = %s, want ~300ms in the future", retryWait)
	}
	if immediate, err := ob.Claim(ctx, 10); err != nil || len(immediate) != 0 {
		t.Fatalf("claim during backoff len=%d err=%v, want 0", len(immediate), err)
	}

	var reclaimed []OutboxEntry
	deadline := time.Now().Add(5 * time.Second)
	for len(reclaimed) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for retried claim; row=%+v", fetchOutboxRow(ctx, t, "messages", "doc_expire"))
		}
		reclaimed, err = ob.Claim(ctx, 10)
		if err != nil {
			t.Fatalf("claim during backoff poll: %v", err)
		}
		if len(reclaimed) == 0 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if reclaimed[0].Attempts != 1 {
		t.Fatalf("reclaimed attempts = %d, want 1", reclaimed[0].Attempts)
	}
	if _, err := ob.Acknowledge(ctx, reclaimed); err != nil {
		t.Fatalf("acknowledge reclaimed: %v", err)
	}

	// Expiring a lease on the last allowed attempt dead-letters the row.
	deadlineOb, err := NewOutbox(testPool, OutboxConfig{
		LeaseDuration: time.Minute,
		MaxAttempts:   1,
		BackoffBase:   100 * time.Millisecond,
		BackoffCap:    time.Second,
	})
	if err != nil {
		t.Fatalf("NewOutbox maxAttempts=1: %v", err)
	}
	if _, err := deadlineOb.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "doc_expire_dead", Priority: OutboxPriorityDefault}}); err != nil {
		t.Fatalf("enqueue dead: %v", err)
	}
	if claimed, err := deadlineOb.Claim(ctx, 10); err != nil || len(claimed) != 1 {
		t.Fatalf("claim dead candidate = %+v err=%v", claimed, err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE fts_search_sync_outbox
		SET locked_until = now() - interval '1 second'
		WHERE entity = 'messages' AND document_id = 'doc_expire_dead'`); err != nil {
		t.Fatalf("expire lease dead: %v", err)
	}
	if pass, err := deadlineOb.Claim(ctx, 10); err != nil || len(pass) != 0 {
		t.Fatalf("expiry claim (dead) len=%d err=%v, want 0", len(pass), err)
	}
	deadRow := fetchOutboxRow(ctx, t, "messages", "doc_expire_dead")
	if !deadRow.Dead || deadRow.Attempts != 1 || deadRow.Locked || deadRow.LastError != leaseExpiredLastError {
		t.Fatalf("dead row after lease expiry = %+v", deadRow)
	}
	t.Logf("[outbox-lease-expiry] attempts=1 backoff~%s; maxAttempts=1 expiry dead-lettered attempts=%d",
		retryWait.Round(time.Millisecond), deadRow.Attempts)
}

func TestOutboxFailRetryAndDeadLetter(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{
		LeaseDuration: time.Minute,
		MaxAttempts:   2,
		BackoffBase:   200 * time.Millisecond,
		BackoffCap:    time.Second,
	})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "doc_retry", Priority: OutboxPriorityDefault}}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	firstClaim, err := ob.Claim(ctx, 10)
	if err != nil || len(firstClaim) != 1 {
		t.Fatalf("first claim = %+v err=%v", firstClaim, err)
	}
	first := firstClaim[0]
	failResult, err := ob.Fail(ctx, []OutboxFailure{{OutboxEntry: first, Err: errors.New("transient failure")}})
	if err != nil || failResult.Updated != 1 || failResult.Dead != 0 {
		t.Fatalf("first fail = %+v err=%v", failResult, err)
	}
	row := fetchOutboxRow(ctx, t, "messages", "doc_retry")
	if row.Attempts != 1 || row.Dead || row.Locked || row.LastError != "transient failure" {
		t.Fatalf("row after first failure = %+v", row)
	}
	if wait := time.Until(row.AvailableAt); wait <= 0 || wait > 2*time.Second {
		t.Fatalf("first retry wait = %s, want ~200ms", wait)
	}
	// Stale lease tokens cannot fail, release or acknowledge the row again.
	if stale, err := ob.Fail(ctx, []OutboxFailure{{OutboxEntry: first, Err: errors.New("stale")}}); err != nil || stale.Updated != 0 {
		t.Fatalf("stale fail = %+v err=%v, want 0 updated", stale, err)
	}

	// Wait for the backoff and claim again; the second failure exhausts attempts.
	var secondClaim []OutboxEntry
	deadline := time.Now().Add(5 * time.Second)
	for len(secondClaim) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for retry claim; row=%+v", fetchOutboxRow(ctx, t, "messages", "doc_retry"))
		}
		secondClaim, err = ob.Claim(ctx, 10)
		if err != nil {
			t.Fatalf("second claim: %v", err)
		}
		if len(secondClaim) == 0 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	second := secondClaim[0]
	longMessage := strings.Repeat("x", OutboxMaxErrorLength+100) + "tail-must-be-truncated"
	failResult, err = ob.Fail(ctx, []OutboxFailure{{OutboxEntry: second, Err: errors.New(longMessage)}})
	if err != nil || failResult.Updated != 1 || failResult.Dead != 1 {
		t.Fatalf("second fail = %+v err=%v", failResult, err)
	}
	row = fetchOutboxRow(ctx, t, "messages", "doc_retry")
	if row.Attempts != 2 || !row.Dead || row.Locked {
		t.Fatalf("dead-lettered row = %+v", row)
	}
	if len([]rune(row.LastError)) != OutboxMaxErrorLength || strings.Contains(row.LastError, "tail-must-be-truncated") {
		t.Fatalf("last_error length = %d (want %d) and tail truncation checked", len([]rune(row.LastError)), OutboxMaxErrorLength)
	}

	hasDead, err := ob.HasDeadLetters(ctx)
	if err != nil || !hasDead {
		t.Fatalf("HasDeadLetters = %v err=%v, want true", hasDead, err)
	}
	letters, err := ob.DeadLetters(ctx, 10)
	if err != nil || len(letters) != 1 {
		t.Fatalf("DeadLetters len=%d err=%v", len(letters), err)
	}
	if letters[0].DocumentID != "doc_retry" || letters[0].Attempts != 2 || letters[0].DeadAt.IsZero() ||
		len([]rune(letters[0].LastError)) != OutboxMaxErrorLength {
		t.Fatalf("dead letter = %+v", letters[0])
	}

	// Permanent failures dead-letter immediately without consuming the rest of
	// the attempt budget and leave available_at untouched.
	if _, err := ob.Enqueue(ctx, []OutboxItem{{Entity: "messages", DocumentID: "doc_permanent", Priority: OutboxPriorityDefault}}); err != nil {
		t.Fatalf("enqueue permanent: %v", err)
	}
	beforePermanent := fetchOutboxRow(ctx, t, "messages", "doc_permanent")
	permClaim, err := ob.Claim(ctx, 10)
	if err != nil || len(permClaim) != 1 || permClaim[0].DocumentID != "doc_permanent" {
		t.Fatalf("claim permanent = %+v err=%v", permClaim, err)
	}
	failResult, err = ob.Fail(ctx, []OutboxFailure{{OutboxEntry: permClaim[0], Err: errors.New("bad request"), Permanent: true}})
	if err != nil || failResult.Updated != 1 || failResult.Dead != 1 {
		t.Fatalf("permanent fail = %+v err=%v", failResult, err)
	}
	permRow := fetchOutboxRow(ctx, t, "messages", "doc_permanent")
	if permRow.Attempts != 1 || !permRow.Dead || permRow.LastError != "bad request" || permRow.Locked {
		t.Fatalf("permanent row = %+v", permRow)
	}
	if !permRow.AvailableAt.Equal(beforePermanent.AvailableAt) {
		t.Fatalf("permanent failure changed available_at from %s to %s", beforePermanent.AvailableAt, permRow.AvailableAt)
	}
	letters, err = ob.DeadLetters(ctx, 10)
	if err != nil || len(letters) != 2 {
		t.Fatalf("DeadLetters after permanent len=%d err=%v", len(letters), err)
	}

	// A newer change revives dead rows via the enqueue upsert.
	if _, err := ob.Enqueue(ctx, []OutboxItem{
		{Entity: "messages", DocumentID: "doc_retry", Priority: OutboxPriorityDefault},
		{Entity: "messages", DocumentID: "doc_permanent", Priority: OutboxPriorityDefault},
	}); err != nil {
		t.Fatalf("revive dead letters: %v", err)
	}
	for _, doc := range []string{"doc_retry", "doc_permanent"} {
		revived := fetchOutboxRow(ctx, t, "messages", doc)
		if revived.Dead || revived.Attempts != 0 || revived.LastError != "" || revived.Locked {
			t.Fatalf("revived %s = %+v", doc, revived)
		}
	}
	hasDead, err = ob.HasDeadLetters(ctx)
	if err != nil || hasDead {
		t.Fatalf("HasDeadLetters after revive = %v err=%v, want false", hasDead, err)
	}
	letters, err = ob.DeadLetters(ctx, 10)
	if err != nil || len(letters) != 0 {
		t.Fatalf("DeadLetters after revive len=%d err=%v, want 0", len(letters), err)
	}
	t.Logf("[outbox-fail] transient attempt 1 backed off; attempt 2 dead-lettered with %d-rune truncated error; permanent dead-lettered at attempt 1; revival cleared dead rows",
		OutboxMaxErrorLength)
}

func TestOutboxConcurrentClaimNoOverlap(t *testing.T) {
	ctx := testContext(t)
	resetOutbox(t)
	ob, err := NewOutbox(testPool, OutboxConfig{LeaseDuration: time.Minute})
	if err != nil {
		t.Fatalf("NewOutbox: %v", err)
	}
	const total = 24
	items := make([]OutboxItem, 0, total)
	for i := 0; i < total; i++ {
		items = append(items, OutboxItem{
			Entity:     "messages",
			DocumentID: fmt.Sprintf("doc_%02d", i),
			Priority:   OutboxPriorityDefault,
		})
	}
	if _, err := ob.Enqueue(ctx, items); err != nil {
		t.Fatalf("enqueue batch: %v", err)
	}

	const workers = 4
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []OutboxEntry
		errs    []error
	)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			entries, claimErr := ob.Claim(ctx, 6)
			mu.Lock()
			defer mu.Unlock()
			if claimErr != nil {
				errs = append(errs, claimErr)
				return
			}
			results = append(results, entries...)
		}()
	}
	close(start)
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent claim errors: %v", errs)
	}
	if len(results) != total {
		t.Fatalf("concurrent claims returned %d entries, want %d", len(results), total)
	}
	seen := make(map[string]struct{}, total)
	for _, entry := range results {
		key := entry.Entity + "/" + entry.DocumentID
		if _, dup := seen[key]; dup {
			t.Fatalf("entry claimed twice: %s", key)
		}
		seen[key] = struct{}{}
		if entry.LeaseToken == "" {
			t.Fatalf("claimed entry without lease token: %+v", entry)
		}
	}
	acknowledged, err := ob.Acknowledge(ctx, results)
	if err != nil || acknowledged != total {
		t.Fatalf("acknowledge concurrent entries = %d err=%v, want %d", acknowledged, err, total)
	}
	if got := countOutboxRows(ctx, t); got != 0 {
		t.Fatalf("outbox rows after concurrent drain = %d, want 0", got)
	}
	t.Logf("[outbox-concurrent] %d workers claimed %d unique rows with SKIP LOCKED and acknowledged all", workers, total)
}
