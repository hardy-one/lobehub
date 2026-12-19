package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func sortedStrings(values []string) []string {
	cloned := slices.Clone(values)
	slices.Sort(cloned)
	return cloned
}

func TestKnowledgeBaseStoreConcurrentIsolationAndPoolCleanup(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "alice_personal", UserID: "alice", UpdatedAt: timePtr(time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "alice_personal_private", UserID: "alice", Visibility: "private",
		UpdatedAt: timePtr(2 * time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "bob_personal", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"),
		UpdatedAt: timePtr(time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"),
		Visibility: "private", UpdatedAt: timePtr(2 * time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"),
		UpdatedAt: timePtr(3 * time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"),
		Visibility: "private", UpdatedAt: timePtr(4 * time.Hour),
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"),
	})

	insertFileRow(t, fileFixture{
		ID: "f_shared_link", UserID: "alice", WorkspaceID: ptr("ws_1"), Size: 12,
	})
	insertKnowledgeBaseFile(t, "ws1_alice_public", "f_shared_link", "alice", ptr("ws_1"))

	type worker struct {
		name      string
		s         *store.KnowledgeBaseStore
		visible   []string
		hidden    []string
		queryIDs  []string
		usageWant int64
		foreign   bool
		exclusive []string
		usageKB   string
	}
	workers := []worker{
		{
			name:      "alice personal",
			s:         store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"}),
			visible:   []string{"alice_personal", "alice_personal_private"},
			hidden:    []string{"bob_personal", "ws1_alice_public"},
			queryIDs:  []string{"alice_personal", "alice_personal_private"},
			usageKB:   "ws1_alice_public",
			usageWant: 0,
			foreign:   false,
			exclusive: nil,
		},
		{
			name:      "bob personal",
			s:         store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"}),
			visible:   []string{"bob_personal"},
			hidden:    []string{"alice_personal", "ws1_alice_public"},
			queryIDs:  []string{"bob_personal"},
			usageKB:   "ws1_alice_public",
			usageWant: 0,
			foreign:   true,
			exclusive: nil,
		},
		{
			name: "alice ws1",
			s: store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
			}),
			visible:   []string{"ws1_alice_public", "ws1_alice_private", "ws1_bob_public"},
			hidden:    []string{"ws1_bob_private", "ws2_carol_public", "alice_personal"},
			queryIDs:  []string{"ws1_alice_public", "ws1_alice_private", "ws1_bob_public"},
			usageKB:   "ws1_alice_public",
			usageWant: 12,
			foreign:   false,
			exclusive: []string{"f_shared_link"},
		},
		{
			name: "bob ws1",
			s: store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
				UserID: "bob", WorkspaceID: ptr("ws_1"),
			}),
			visible:   []string{"ws1_alice_public", "ws1_bob_public", "ws1_bob_private"},
			hidden:    []string{"ws1_alice_private", "ws2_carol_public", "alice_personal"},
			queryIDs:  []string{"ws1_alice_public", "ws1_bob_public", "ws1_bob_private"},
			usageKB:   "ws1_alice_public",
			usageWant: 12,
			foreign:   true,
			exclusive: []string{"f_shared_link"},
		},
		{
			name: "alice public agent ws1",
			s: store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPublic,
			}),
			visible:   []string{"ws1_alice_public", "ws1_bob_public"},
			hidden:    []string{"ws1_alice_private", "ws1_bob_private", "ws2_carol_public"},
			queryIDs:  []string{"ws1_alice_public", "ws1_bob_public"},
			usageKB:   "ws1_alice_public",
			usageWant: 12,
			foreign:   false,
			exclusive: []string{"f_shared_link"},
		},
		{
			name: "carol ws2",
			s: store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
				UserID: "carol", WorkspaceID: ptr("ws_2"),
			}),
			visible:   []string{"ws2_carol_public"},
			hidden:    []string{"ws1_alice_public", "alice_personal"},
			queryIDs:  []string{"ws2_carol_public"},
			usageKB:   "ws1_alice_public",
			usageWant: 0,
			foreign:   true,
			exclusive: nil,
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
				for _, id := range w.visible {
					rec, err := w.s.FindByID(ctx, id)
					if err != nil {
						errs <- fmt.Errorf("%s FindByID(%s): %w", w.name, id, err)
						return
					}
					if rec == nil || rec.ID != id {
						errs <- fmt.Errorf("%s FindByID(%s) = %+v", w.name, id, rec)
						return
					}
				}
				for _, id := range w.hidden {
					rec, err := w.s.FindByID(ctx, id)
					if err != nil {
						errs <- fmt.Errorf("%s hidden FindByID(%s): %w", w.name, id, err)
						return
					}
					if rec != nil {
						errs <- fmt.Errorf("%s leaked hidden %s: %+v", w.name, id, rec)
						return
					}
				}

				rows, err := w.s.Query(ctx, store.KnowledgeBaseQueryOptions{})
				if err != nil {
					errs <- fmt.Errorf("%s Query: %w", w.name, err)
					return
				}
				if got := sortedStrings(knowledgeBaseIDs(rows)); !slices.Equal(got, sortedStrings(w.queryIDs)) {
					errs <- fmt.Errorf("%s Query ids = %v, want %v", w.name, got, w.queryIDs)
					return
				}

				usage, err := w.s.CountFileUsage(ctx, w.usageKB)
				if err != nil {
					errs <- fmt.Errorf("%s CountFileUsage: %w", w.name, err)
					return
				}
				if usage != w.usageWant {
					errs <- fmt.Errorf("%s CountFileUsage = %d, want %d", w.name, usage, w.usageWant)
					return
				}
				foreign, err := w.s.HasForeignLinkedRows(ctx, w.usageKB)
				if err != nil {
					errs <- fmt.Errorf("%s HasForeignLinkedRows: %w", w.name, err)
					return
				}
				if foreign != w.foreign {
					errs <- fmt.Errorf("%s HasForeignLinkedRows = %v, want %v", w.name, foreign, w.foreign)
					return
				}
				exclusive, err := w.s.FindExclusiveFileIDs(ctx, w.usageKB)
				if err != nil {
					errs <- fmt.Errorf("%s FindExclusiveFileIDs: %w", w.name, err)
					return
				}
				if !slices.Equal(sortedStrings(exclusive), sortedStrings(w.exclusive)) {
					errs <- fmt.Errorf("%s FindExclusiveFileIDs = %v, want %v", w.name, exclusive, w.exclusive)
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

	shared := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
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
				rows, err := shared.Query(ctx, store.KnowledgeBaseQueryOptions{})
				if err != nil || len(rows) != 3 {
					sharedErrs <- fmt.Errorf("shared Query = (%d rows, %v)", len(rows), err)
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

	for i := 0; i < 200; i++ {
		if rec, err := shared.FindByID(ctx, "ws1_alice_public"); err != nil || rec == nil {
			t.Fatalf("repeat FindByID %d = (%+v, %v)", i, rec, err)
		}
		if _, err := shared.Query(ctx, store.KnowledgeBaseQueryOptions{}); err != nil {
			t.Fatalf("repeat Query %d: %v", i, err)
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

func TestKnowledgeBaseStorePreparedStatementReuse(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_prepared", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_prepared", UserID: "alice", Size: 5})
	insertKnowledgeBaseFile(t, "kb_prepared", "f_prepared", "alice", nil)

	pool, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatalf("open single-connection pool: %v", err)
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	defer func() { _ = pool.Close() }()

	ctx := testContext(t)
	s := store.NewKnowledgeBaseStore(pool, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	for i := 0; i < 3; i++ {
		rec, findErr := s.FindByID(ctx, "kb_prepared")
		if findErr != nil || rec == nil {
			t.Fatalf("FindByID attempt %d = (%+v, %v)", i, rec, findErr)
		}
		if _, queryErr := s.Query(ctx, store.KnowledgeBaseQueryOptions{}); queryErr != nil {
			t.Fatalf("Query attempt %d: %v", i, queryErr)
		}
		if _, usageErr := s.CountFileUsage(ctx, "kb_prepared"); usageErr != nil {
			t.Fatalf("CountFileUsage attempt %d: %v", i, usageErr)
		}
		if _, foreignErr := s.HasForeignLinkedRows(ctx, "kb_prepared"); foreignErr != nil {
			t.Fatalf("HasForeignLinkedRows attempt %d: %v", i, foreignErr)
		}
		if _, exclusiveErr := s.FindExclusiveFileIDs(ctx, "kb_prepared"); exclusiveErr != nil {
			t.Fatalf("FindExclusiveFileIDs attempt %d: %v", i, exclusiveErr)
		}
	}

	var prepared int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM pg_prepared_statements`).Scan(&prepared); err != nil {
		t.Fatalf("read pg_prepared_statements: %v", err)
	}
	if prepared == 0 {
		t.Fatalf("pg_prepared_statements = 0, want cached statements")
	}
}

func TestKnowledgeBaseStoreContextTimeoutUnblocksLockedQuery(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_locked", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_locked", UserID: "alice", Size: 12})
	insertKnowledgeBaseFile(t, "kb_locked", "f_locked", "alice", nil)
	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	lockCtx := testContext(t)
	tx, err := testDB.BeginTx(lockCtx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(lockCtx, `LOCK TABLE knowledge_bases IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock knowledge_bases: %v", err)
	}

	checkTimeout := func(name string, call func(context.Context) error) {
		t.Helper()
		queryCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := call(queryCtx)
		elapsed := time.Since(start)
		if !isCancellationError(err) {
			t.Fatalf("locked %s error = %v, want context deadline or query_canceled", name, err)
		}
		if elapsed > 5*time.Second {
			t.Fatalf("locked %s took %s to cancel", name, elapsed)
		}
	}

	checkTimeout("FindByID", func(ctx context.Context) error {
		_, err := s.FindByID(ctx, "kb_locked")
		return err
	})
	checkTimeout("Query", func(ctx context.Context) error {
		_, err := s.Query(ctx, store.KnowledgeBaseQueryOptions{})
		return err
	})

	if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback lock tx: %v", rollbackErr)
	}
	requireKnowledgeBase(t, s, "kb_locked")

	lockCtx2 := testContext(t)
	tx2, err := testDB.BeginTx(lockCtx2, nil)
	if err != nil {
		t.Fatalf("begin second lock tx: %v", err)
	}
	defer func() { _ = tx2.Rollback() }()
	if _, err := tx2.ExecContext(
		lockCtx2, `LOCK TABLE knowledge_base_files IN ACCESS EXCLUSIVE MODE`,
	); err != nil {
		t.Fatalf("lock knowledge_base_files: %v", err)
	}

	checkTimeout("CountFileUsage", func(ctx context.Context) error {
		_, err := s.CountFileUsage(ctx, "kb_locked")
		return err
	})
	checkTimeout("HasForeignLinkedRows", func(ctx context.Context) error {
		_, err := s.HasForeignLinkedRows(ctx, "kb_locked")
		return err
	})
	checkTimeout("FindExclusiveFileIDs", func(ctx context.Context) error {
		_, err := s.FindExclusiveFileIDs(ctx, "kb_locked")
		return err
	})

	if rollbackErr := tx2.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback second lock tx: %v", rollbackErr)
	}
	requireFileUsage(t, s, "kb_locked", 12)
	requireForeignLinkedRows(t, s, "kb_locked", false)
	requireExclusiveFileIDs(t, s, "kb_locked", []string{"f_locked"})
	if stats := testDB.Stats(); stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after cancellation, want 0", stats.InUse)
	}
}

func timePtr(value time.Duration) *time.Time {
	instant := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(value)
	return &instant
}
