package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentStoreWriteConcurrentIsolationAndPoolCleanup(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	insertFileRow(t, fileFixture{ID: "file_shared_conc", UserID: "alice"})

	base := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	at := func(minutes int) *time.Time {
		value := base.Add(time.Duration(minutes) * time.Minute)
		return &value
	}

	insertDocument(t, documentFixture{
		ID: "alice_personal_doc", UserID: "alice", FileID: "file_shared_conc",
		SourceType: "web", Source: "src-alice-personal", Slug: "slug-alice-personal",
		Title: "alice-personal", Content: ptr("a"), CreatedAt: at(0),
	})
	insertDocument(t, documentFixture{
		ID: "bob_personal_doc", UserID: "bob", FileID: "file_shared_conc",
		SourceType: "web", Source: "src-bob-personal", Slug: "slug-bob-personal",
		Title: "bob-personal", Content: ptr("b"), CreatedAt: at(1),
	})
	insertDocument(t, documentFixture{
		ID: "ws1_bob_public", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "public",
		FileID: "file_shared_conc", SourceType: "web", Source: "src-ws1-bob-public",
		Slug: "slug-ws1-bob-public", Title: "ws1-bob-public", Content: ptr("c"), CreatedAt: at(2),
	})
	insertDocument(t, documentFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_shared_conc", SourceType: "web", Source: "src-ws1-alice-private",
		Slug: "slug-ws1-alice-private", Title: "ws1-alice-private", Content: ptr("d"), CreatedAt: at(3),
	})
	insertDocument(t, documentFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
		FileID: "file_shared_conc", SourceType: "web", Source: "src-ws1-bob-private",
		Slug: "slug-ws1-bob-private", Title: "ws1-bob-private", Content: ptr("e"), CreatedAt: at(4),
	})
	insertDocument(t, documentFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
		FileID: "file_shared_conc", SourceType: "web", Source: "src-ws2-carol-public",
		Slug: "slug-ws2-carol-public", Title: "ws2-carol-public", Content: ptr("f"), CreatedAt: at(5),
	})

	type worker struct {
		name          string
		s             *store.DocumentStore
		updateID      string
		visibleFileID string
		visibleSource string
		visibleSlug   string
		hiddenID      string
		hiddenSource  string
		hiddenSlug    string
	}
	workers := []worker{
		{
			name:          "alice personal",
			s:             store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"}),
			updateID:      "alice_personal_doc",
			visibleFileID: "alice_personal_doc",
			visibleSource: "src-alice-personal",
			visibleSlug:   "slug-alice-personal",
			hiddenID:      "bob_personal_doc",
			hiddenSource:  "src-bob-personal",
			hiddenSlug:    "slug-bob-personal",
		},
		{
			name:          "bob personal",
			s:             store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob"}),
			updateID:      "bob_personal_doc",
			visibleFileID: "bob_personal_doc",
			visibleSource: "src-bob-personal",
			visibleSlug:   "slug-bob-personal",
			hiddenID:      "alice_personal_doc",
			hiddenSource:  "src-alice-personal",
			hiddenSlug:    "slug-alice-personal",
		},
		{
			name:          "alice ws1",
			s:             store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws_1")}),
			updateID:      "ws1_alice_private",
			visibleFileID: "ws1_bob_public",
			visibleSource: "src-ws1-alice-private",
			visibleSlug:   "slug-ws1-alice-private",
			hiddenID:      "ws1_bob_private",
			hiddenSource:  "src-ws1-bob-private",
			hiddenSlug:    "slug-ws1-bob-private",
		},
		{
			name:          "bob ws1",
			s:             store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "bob", WorkspaceID: ptr("ws_1")}),
			updateID:      "ws1_bob_private",
			visibleFileID: "ws1_bob_public",
			visibleSource: "src-ws1-bob-private",
			visibleSlug:   "slug-ws1-bob-private",
			hiddenID:      "ws1_alice_private",
			hiddenSource:  "src-ws1-alice-private",
			hiddenSlug:    "slug-ws1-alice-private",
		},
		{
			name: "alice public agent ws1",
			s: store.NewDocumentStore(testDB, store.DocumentStoreOptions{
				UserID: "alice", WorkspaceID: ptr("ws_1"),
				CallerAgentVisibility: store.CallerAgentVisibilityPublic,
			}),
			updateID:      "ws1_bob_public",
			visibleFileID: "ws1_bob_public",
			visibleSource: "src-ws1-bob-public",
			visibleSlug:   "slug-ws1-bob-public",
			hiddenID:      "ws1_alice_private",
			hiddenSource:  "src-ws1-alice-private",
			hiddenSlug:    "slug-ws1-alice-private",
		},
		{
			name:          "carol ws2",
			s:             store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws_2")}),
			updateID:      "ws2_carol_public",
			visibleFileID: "ws2_carol_public",
			visibleSource: "src-ws2-carol-public",
			visibleSlug:   "slug-ws2-carol-public",
			hiddenID:      "ws1_bob_public",
			hiddenSource:  "src-ws1-bob-public",
			hiddenSlug:    "slug-ws1-bob-public",
		},
	}

	const iterations = 15
	ctx := testContext(t)
	errs := make(chan error, len(workers)*iterations)
	var wg sync.WaitGroup

	for _, w := range workers {
		wg.Add(1)
		go func(w worker) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				source := fmt.Sprintf("%s-create-%d", w.name, i)
				created, err := w.s.Create(ctx, store.CreateDocumentRecord{
					FileType: "article", Title: ptr(fmt.Sprintf("%s new %d", w.name, i)),
					Content: ptr("body"), Source: source, SourceType: "web",
				})
				if err != nil {
					errs <- fmt.Errorf("%s Create: %w", w.name, err)
					return
				}
				if created.ID == "" || created.Slug == "" {
					errs <- fmt.Errorf("%s Create returned empty id/slug: %+v", w.name, created)
					return
				}
				if found, findErr := w.s.FindBySlug(ctx, created.Slug); findErr != nil || found == nil || found.ID != created.ID {
					errs <- fmt.Errorf("%s FindBySlug(created) = (%+v, %v)", w.name, found, findErr)
					return
				}
				if found, findErr := w.s.FindBySource(ctx, source, "web"); findErr != nil || found == nil || found.ID != created.ID {
					errs <- fmt.Errorf("%s FindBySource(created) = (%+v, %v)", w.name, found, findErr)
					return
				}

				ts, updateErr := w.s.Update(ctx, w.updateID, store.DocumentUpdate{
					Title: store.SetOptional(ptr(fmt.Sprintf("%s title %d", w.name, i))),
				})
				if updateErr != nil || ts == nil {
					errs <- fmt.Errorf("%s Update(visible) = (%v, %v)", w.name, ts, updateErr)
					return
				}
				if hiddenTS, hiddenErr := w.s.Update(ctx, w.hiddenID, store.DocumentUpdate{
					Title: store.SetOptional(ptr("hijacked")),
				}); hiddenErr != nil || hiddenTS != nil {
					errs <- fmt.Errorf("%s Update(hidden) = (%v, %v), want nil/nil", w.name, hiddenTS, hiddenErr)
					return
				}

				if found, findErr := w.s.FindBySlug(ctx, w.visibleSlug); findErr != nil || found == nil {
					errs <- fmt.Errorf("%s FindBySlug(visible) = (%+v, %v)", w.name, found, findErr)
					return
				}
				if found, findErr := w.s.FindBySlug(ctx, w.hiddenSlug); findErr != nil || found != nil {
					errs <- fmt.Errorf("%s FindBySlug(hidden) = (%+v, %v), want nil", w.name, found, findErr)
					return
				}
				if found, findErr := w.s.FindBySource(ctx, w.visibleSource, "web"); findErr != nil || found == nil {
					errs <- fmt.Errorf("%s FindBySource(visible) = (%+v, %v)", w.name, found, findErr)
					return
				}
				if found, findErr := w.s.FindBySource(ctx, w.hiddenSource, "web"); findErr != nil || found != nil {
					errs <- fmt.Errorf("%s FindBySource(hidden) = (%+v, %v), want nil", w.name, found, findErr)
					return
				}
				if found, findErr := w.s.FindByFileID(ctx, "file_shared_conc"); findErr != nil || found == nil || found.ID != w.visibleFileID {
					errs <- fmt.Errorf("%s FindByFileID = (%+v, %v), want %s", w.name, found, findErr, w.visibleFileID)
					return
				}
				if found, findErr := w.s.FindByID(ctx, w.hiddenID); findErr != nil || found != nil {
					errs <- fmt.Errorf("%s FindByID(hidden) = (%+v, %v), want nil", w.name, found, findErr)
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

	// One shared store is safe for concurrent creates and updates.
	shared := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "carol"})
	var sharedWG sync.WaitGroup
	sharedErrs := make(chan error, 8)
	for g := 0; g < 8; g++ {
		sharedWG.Add(1)
		go func(group int) {
			defer sharedWG.Done()
			for j := 0; j < 8; j++ {
				source := fmt.Sprintf("shared-%d-%d", group, j)
				rec, err := shared.Create(ctx, store.CreateDocumentRecord{
					FileType: "article", Source: source, SourceType: "web", Content: ptr("shared"),
				})
				if err != nil {
					sharedErrs <- fmt.Errorf("shared Create: %w", err)
					return
				}
				if _, err := shared.Update(ctx, rec.ID, store.DocumentUpdate{
					Content: store.SetOptional(ptr("updated")),
				}); err != nil {
					sharedErrs <- fmt.Errorf("shared Update: %w", err)
					return
				}
			}
		}(g)
	}
	sharedWG.Wait()
	close(sharedErrs)
	for err := range sharedErrs {
		t.Error(err)
	}

	stats := testDB.Stats()
	if stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after concurrent writes, want 0", stats.InUse)
	}
	if stats.OpenConnections > 8 {
		t.Fatalf("OpenConnections = %d, want <= 8", stats.OpenConnections)
	}
}

func TestDocumentStoreWriteContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFileRow(t, fileFixture{ID: "file_cancel", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "doc_cancel", UserID: "alice", FileID: "file_cancel", Source: "src-cancel",
		SourceType: "web", Slug: "slug-cancel",
	})

	s := store.NewDocumentStore(testDB, store.DocumentStoreOptions{UserID: "alice"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := s.Create(ctx, store.CreateDocumentRecord{FileType: "article", Source: "x", SourceType: "web"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create canceled error = %v", err)
	}
	if _, err := s.FindOrCreateFolder(ctx, "canceled-folder", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindOrCreateFolder canceled error = %v", err)
	}
	if _, err := s.Update(ctx, "doc_cancel", store.DocumentUpdate{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Update canceled error = %v", err)
	}
	if _, err := s.SyncFromFile(ctx, "file_cancel", store.SyncFromFilePatch{
		Name: store.SetOptional("renamed"),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("SyncFromFile canceled error = %v", err)
	}
	// An empty sync patch returns before touching the database, matching the
	// baseline short-circuit.
	if ids, err := s.SyncFromFile(ctx, "file_cancel", store.SyncFromFilePatch{}); err != nil || len(ids) != 0 {
		t.Fatalf("empty SyncFromFile with canceled context = (%v, %v)", ids, err)
	}
	if _, err := s.Delete(ctx, "doc_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete canceled error = %v", err)
	}
	if _, err := s.DeleteAll(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteAll canceled error = %v", err)
	}
	if _, err := s.FindBySlug(ctx, "slug-cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindBySlug canceled error = %v", err)
	}
	if _, err := s.FindBySource(ctx, "src-cancel", "web"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindBySource canceled error = %v", err)
	}
	if _, err := s.FindByFileID(ctx, "file_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("FindByFileID canceled error = %v", err)
	}
}

func TestDocumentStoreWriteContextTimeoutUnblocksLockedTable(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertFileRow(t, fileFixture{ID: "file_locked_write", UserID: "alice"})
	insertDocument(t, documentFixture{
		ID: "doc_locked_write", UserID: "alice", FileID: "file_locked_write",
		Source: "src-locked-write", SourceType: "web", Slug: "slug-locked-write",
	})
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

	checkTimeout("Create", func(ctx context.Context) error {
		_, err := s.Create(ctx, store.CreateDocumentRecord{
			FileType: "article", Source: "locked-create", SourceType: "web",
		})
		return err
	})
	checkTimeout("FindOrCreateFolder", func(ctx context.Context) error {
		_, err := s.FindOrCreateFolder(ctx, "locked-folder", nil)
		return err
	})
	checkTimeout("Update", func(ctx context.Context) error {
		_, err := s.Update(ctx, "doc_locked_write", store.DocumentUpdate{Title: store.SetOptional(ptr("x"))})
		return err
	})
	checkTimeout("SyncFromFile", func(ctx context.Context) error {
		_, err := s.SyncFromFile(ctx, "file_locked_write", store.SyncFromFilePatch{
			Name: store.SetOptional("locked.md"),
		})
		return err
	})
	checkTimeout("Delete", func(ctx context.Context) error {
		_, err := s.Delete(ctx, "doc_locked_write")
		return err
	})
	checkTimeout("DeleteAll", func(ctx context.Context) error {
		_, err := s.DeleteAll(ctx)
		return err
	})
	checkTimeout("FindBySlug", func(ctx context.Context) error {
		_, err := s.FindBySlug(ctx, "slug-locked-write")
		return err
	})
	checkTimeout("FindBySource", func(ctx context.Context) error {
		_, err := s.FindBySource(ctx, "src-locked-write", "web")
		return err
	})
	checkTimeout("FindByFileID", func(ctx context.Context) error {
		_, err := s.FindByFileID(ctx, "file_locked_write")
		return err
	})

	if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback lock tx: %v", rollbackErr)
	}

	if rec, err := s.FindBySlug(lockCtx, "slug-locked-write"); err != nil || rec == nil {
		t.Fatalf("FindBySlug after unlock = (%+v, %v)", rec, err)
	}
	created, err := s.Create(lockCtx, store.CreateDocumentRecord{
		FileType: "article", Source: "after-lock", SourceType: "web",
	})
	if err != nil || created == nil {
		t.Fatalf("Create after unlock = (%+v, %v)", created, err)
	}
	if affected, err := s.Delete(lockCtx, created.ID); err != nil || affected != 1 {
		t.Fatalf("Delete after unlock = (%d, %v)", affected, err)
	}
	if stats := testDB.Stats(); stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after cancellation, want 0", stats.InUse)
	}
}
