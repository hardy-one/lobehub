package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentStoreConcurrentIsolationAndPoolCleanup(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertDocument(t, documentFixture{ID: "alice_personal", UserID: "alice"})
	insertDocument(t, documentFixture{ID: "bob_personal", UserID: "bob"})
	insertDocument(t, documentFixture{ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1")})
	insertDocument(t, documentFixture{ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private"})
	insertDocument(t, documentFixture{ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2")})

	type worker struct {
		name      string
		s         *store.DocumentStore
		visibleID string
		hiddenID  string
	}
	workers := []worker{
		{
			name:      "alice personal",
			s:         store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"}),
			visibleID: "alice_personal", hiddenID: "bob_personal",
		},
		{
			name:      "bob personal",
			s:         store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"}),
			visibleID: "bob_personal", hiddenID: "alice_personal",
		},
		{
			name:      "alice ws1",
			s:         store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")}),
			visibleID: "ws1_alice_private", hiddenID: "ws1_bob_private",
		},
		{
			name:      "bob ws1",
			s:         store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")}),
			visibleID: "ws1_bob_private", hiddenID: "ws1_alice_private",
		},
		{
			name: "alice public agent ws1",
			s: store.NewDocumentStore(testDB, store.DocumentStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPublic,
			}),
			visibleID: "ws1_bob_public", hiddenID: "ws1_alice_private",
		},
		{
			name:      "carol ws2",
			s:         store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")}),
			visibleID: "ws2_carol_public", hiddenID: "ws1_bob_public",
		},
	}

	const iterations = 25
	ctx := testContext(t)
	errs := make(chan error, len(workers)*iterations)
	var wg sync.WaitGroup

	for _, w := range workers {
		wg.Add(1)
		go func(w worker) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				rec, err := w.s.FindByID(ctx, w.visibleID)
				if err != nil {
					errs <- fmt.Errorf("%s FindByID visible: %w", w.name, err)
					return
				}
				if rec == nil || rec.ID != w.visibleID {
					errs <- fmt.Errorf("%s FindByID(%s) = %+v", w.name, w.visibleID, rec)
					return
				}
				hidden, err := w.s.FindByID(ctx, w.hiddenID)
				if err != nil {
					errs <- fmt.Errorf("%s FindByID hidden: %w", w.name, err)
					return
				}
				if hidden != nil {
					errs <- fmt.Errorf("%s leaked %s: %+v", w.name, w.hiddenID, hidden)
					return
				}
				rows, err := w.s.FindByIDs(ctx, []string{w.hiddenID, w.visibleID})
				if err != nil {
					errs <- fmt.Errorf("%s FindByIDs: %w", w.name, err)
					return
				}
				if len(rows) != 1 || rows[0].ID != w.visibleID {
					errs <- fmt.Errorf("%s FindByIDs = %+v", w.name, rows)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	// A single store is immutable and safe to share concurrently.
	shared := store.NewDocumentStore(testDB, store.DocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	var sharedWG sync.WaitGroup
	sharedErrs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		sharedWG.Add(1)
		go func() {
			defer sharedWG.Done()
			for j := 0; j < 20; j++ {
				rec, err := shared.FindByID(ctx, "ws1_alice_public")
				if err != nil || rec == nil {
					sharedErrs <- fmt.Errorf("shared FindByID = (%+v, %v)", rec, err)
					return
				}
			}
		}()
	}
	sharedWG.Wait()
	close(sharedErrs)
	for err := range sharedErrs {
		t.Error(err)
	}

	// Repeated queries do not leak connections; database/sql/pgx manage
	// prepared statements on the pool.
	for i := 0; i < 200; i++ {
		if _, err := shared.FindByID(ctx, "ws1_alice_public"); err != nil {
			t.Fatalf("repeat FindByID %d: %v", i, err)
		}
		if _, err := shared.IsAncestorOf(ctx, "ws1_alice_public", "ws1_alice_public"); err != nil {
			t.Fatalf("repeat IsAncestorOf %d: %v", i, err)
		}
	}
	stats := testDB.Stats()
	if stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after all queries, want 0", stats.InUse)
	}
	if stats.OpenConnections > 8 {
		t.Fatalf("OpenConnections = %d, want <= 8", stats.OpenConnections)
	}
}

func TestDocumentStoreContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_cancel", UserID: "alice"})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := s.FindByID(canceled, "doc_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByID canceled error = %v, want context.Canceled", err)
	}
	if _, err := s.FindByIDs(canceled, []string{"doc_cancel"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByIDs canceled error = %v, want context.Canceled", err)
	}
	if _, err := s.IsAncestorOf(canceled, "doc_cancel", "doc_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("IsAncestorOf canceled error = %v, want context.Canceled", err)
	}
	if _, err := s.IsFileOnParentChain(canceled, "f", "doc_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("IsFileOnParentChain canceled error = %v, want context.Canceled", err)
	}
}

func TestDocumentStorePreparedStatementReuse(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_prepared", UserID: "alice"})

	// One physical connection, so pg_prepared_statements reflects the same
	// session that served the repeated reads. pgx defaults to
	// QueryExecModeCacheStatement, so the second read reuses the cached
	// statement instead of parsing it again.
	pool, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open single-connection pool: %v", err)
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	defer func() { _ = pool.Close() }()

	ctx := testContext(t)
	s := store.NewDocumentStore(pool, store.DocumentStoreOptions{UserID: "alice"})
	for i := 0; i < 3; i++ {
		rec, findErr := s.FindByID(ctx, "doc_prepared")
		if findErr != nil || rec == nil {
			t.Fatalf("FindByID attempt %d = (%+v, %v)", i, rec, findErr)
		}
	}

	var prepared int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM pg_prepared_statements`).Scan(&prepared); err != nil {
		t.Fatalf("read pg_prepared_statements: %v", err)
	}
	if prepared == 0 {
		t.Fatalf("pg_prepared_statements = 0, want a cached statement")
	}
}

func TestDocumentStoreContextTimeoutUnblocksLockedQuery(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertDocument(t, documentFixture{ID: "doc_locked", UserID: "alice"})
	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})

	lockCtx := testContext(t)
	tx, err := testDB.BeginTx(lockCtx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(lockCtx, `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock documents: %v", err)
	}

	queryCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = s.FindByID(queryCtx, "doc_locked")
	elapsed := time.Since(start)
	if !isCancellationError(err) {
		t.Fatalf("locked FindByID error = %v, want context deadline or query_canceled", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("locked FindByID took %s to cancel", elapsed)
	}

	walkCtx, walkCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer walkCancel()
	walkStart := time.Now()
	_, err = s.IsAncestorOf(walkCtx, "doc_locked", "doc_locked")
	walkElapsed := time.Since(walkStart)
	if !isCancellationError(err) {
		t.Fatalf("locked IsAncestorOf error = %v, want context deadline or query_canceled", err)
	}
	if walkElapsed > 5*time.Second {
		t.Fatalf("locked IsAncestorOf took %s to cancel", walkElapsed)
	}

	if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback lock tx: %v", rollbackErr)
	}
	// The pool and the store are healthy once the lock is released.
	requireDocument(t, s, "doc_locked")
	if stats := testDB.Stats(); stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after cancellation, want 0", stats.InUse)
	}
}

func isCancellationError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "57014") ||
		strings.Contains(text, "query_canceled") ||
		strings.Contains(text, "canceling statement") ||
		strings.Contains(text, "context deadline exceeded")
}
