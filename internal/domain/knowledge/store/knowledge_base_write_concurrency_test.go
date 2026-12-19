package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestKnowledgeBaseStoreWriteConcurrentIsolationAndPoolCleanup(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_race", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_race", UserID: "alice"})

	alicePersonal := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})

	ctx := testContext(t)

	const racers = 8
	addResults := make(chan error, racers)
	var addWG sync.WaitGroup
	for i := 0; i < racers; i++ {
		addWG.Add(1)
		go func() {
			defer addWG.Done()
			_, err := alicePersonal.AddFilesToKnowledgeBase(ctx, "kb_race", []string{"f_race"})
			addResults <- err
		}()
	}
	addWG.Wait()
	close(addResults)
	var successes, conflicts int
	for err := range addResults {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, store.ErrConflict):
			conflicts++
		default:
			t.Fatalf("concurrent AddFiles error = %v, want nil or ErrConflict", err)
		}
	}
	if successes != 1 || conflicts != racers-1 {
		t.Fatalf("concurrent AddFiles = %d success / %d conflict, want 1 / %d",
			successes, conflicts, racers-1)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_race"); !slices.Equal(got, []string{"f_race"}) {
		t.Fatalf("race links = %v, want [f_race]", got)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_update_race", UserID: "alice"})
	const updaters = 8
	updateErrs := make(chan error, updaters)
	var updateWG sync.WaitGroup
	for i := 0; i < updaters; i++ {
		updateWG.Add(1)
		go func(i int) {
			defer updateWG.Done()
			affected, err := alicePersonal.Update(ctx, "kb_update_race", store.KnowledgeBaseUpdate{
				Name: store.SetOptional(fmt.Sprintf("name-%d", i)),
			})
			if err != nil {
				updateErrs <- err
				return
			}
			if affected != 1 {
				updateErrs <- fmt.Errorf("affected = %d, want 1", affected)
			}
		}(i)
	}
	updateWG.Wait()
	close(updateErrs)
	for err := range updateErrs {
		t.Errorf("concurrent Update: %v", err)
	}
	raced := requireKnowledgeBase(t, alicePersonal, "kb_update_race")
	if !strings.HasPrefix(raced.Name, "name-") {
		t.Fatalf("concurrent Update final name = %q", raced.Name)
	}

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "p_alice", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "p_bob", UserID: "bob"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_public", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_alice_private", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws1_bob_private", UserID: "bob", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "ws2_carol_public", UserID: "carol", WorkspaceID: ptr("ws_2"), Visibility: "public",
	})

	type worker struct {
		name     string
		s        *store.KnowledgeBaseStore
		visible  string
		hidden   []string
		createWS *string
	}
	aliceWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	bobWS1 := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws_1"),
	})
	workers := []worker{
		{
			name:    "alice personal",
			s:       alicePersonal,
			visible: "p_alice",
			hidden:  []string{"p_bob", "ws1_alice_public"},
		},
		{
			name:    "bob personal",
			s:       store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "bob"}),
			visible: "p_bob",
			hidden:  []string{"p_alice", "ws1_alice_public"},
		},
		{
			name:     "alice ws1",
			s:        aliceWS1,
			visible:  "ws1_alice_public",
			hidden:   []string{"ws1_bob_private", "ws2_carol_public", "p_alice"},
			createWS: ptr("ws_1"),
		},
		{
			name:     "bob ws1",
			s:        bobWS1,
			visible:  "ws1_alice_public",
			hidden:   []string{"ws1_alice_private", "ws2_carol_public", "p_bob"},
			createWS: ptr("ws_1"),
		},
		{
			name: "carol ws2",
			s: store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
				UserID: "carol", WorkspaceID: ptr("ws_2"),
			}),
			visible:  "ws2_carol_public",
			hidden:   []string{"ws1_alice_public", "p_alice"},
			createWS: ptr("ws_2"),
		},
	}

	const iterations = 10
	errs := make(chan error, len(workers)*iterations)
	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Add(1)
		go func(w worker) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				affected, err := w.s.Update(ctx, w.visible, store.KnowledgeBaseUpdate{
					Name: store.SetOptional(fmt.Sprintf("%s-%d", w.name, i)),
				})
				if err != nil || affected != 1 {
					errs <- fmt.Errorf("%s update visible = (%d, %v)", w.name, affected, err)
					return
				}
				for _, hidden := range w.hidden {
					affected, err := w.s.Update(ctx, hidden, store.KnowledgeBaseUpdate{
						Name: store.SetOptional("hijacked"),
					})
					if err != nil || affected != 0 {
						errs <- fmt.Errorf("%s update hidden %s = (%d, %v)",
							w.name, hidden, affected, err)
						return
					}
				}
				created, err := w.s.Create(ctx, store.CreateKnowledgeBaseInput{
					Name: fmt.Sprintf("temp-%s-%d", w.name, i),
				})
				if err != nil || created == nil {
					errs <- fmt.Errorf("%s create = (%+v, %v)", w.name, created, err)
					return
				}
				if (created.WorkspaceID == "") != (w.createWS == nil) ||
					(created.WorkspaceID != "" && created.WorkspaceID != *w.createWS) {
					errs <- fmt.Errorf("%s created workspace = %q", w.name, created.WorkspaceID)
					return
				}
				deleted, err := w.s.Delete(ctx, created.ID)
				if err != nil || deleted != 1 {
					errs <- fmt.Errorf("%s delete temp = (%d, %v)", w.name, deleted, err)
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

	if rec := requireKnowledgeBase(t, aliceWS1, "ws1_alice_private"); rec.Name == "hijacked" {
		t.Fatalf("hidden KB ws1_alice_private was hijacked")
	}
	if rec := requireKnowledgeBase(t, bobWS1, "ws1_bob_private"); rec.Name == "hijacked" {
		t.Fatalf("hidden KB ws1_bob_private was hijacked")
	}
	var hijacked int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM knowledge_bases WHERE name = 'hijacked'`,
	).Scan(&hijacked); err != nil || hijacked != 0 {
		t.Fatalf("hijacked KB count = %d, err=%v", hijacked, err)
	}

	const sharedWorkers = 8
	sharedErrs := make(chan error, sharedWorkers)
	var sharedWG sync.WaitGroup
	for i := 0; i < sharedWorkers; i++ {
		sharedWG.Add(1)
		go func(i int) {
			defer sharedWG.Done()
			created, err := alicePersonal.Create(ctx, store.CreateKnowledgeBaseInput{
				Name: fmt.Sprintf("shared-%d", i),
			})
			if err != nil || created == nil {
				sharedErrs <- fmt.Errorf("shared create %d = (%+v, %v)", i, created, err)
				return
			}
			affected, err := alicePersonal.Update(ctx, created.ID, store.KnowledgeBaseUpdate{
				Name: store.SetOptional(fmt.Sprintf("shared-updated-%d", i)),
			})
			if err != nil || affected != 1 {
				sharedErrs <- fmt.Errorf("shared update %d = (%d, %v)", i, affected, err)
			}
		}(i)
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

func TestKnowledgeBaseStoreWriteContextCancellation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_cancel", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_cancel", UserID: "alice"})
	insertKnowledgeBaseFile(t, "kb_cancel", "f_cancel", "alice", nil)

	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := s.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Canceled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create canceled error = %v", err)
	}
	if _, err := s.Update(ctx, "kb_cancel", store.KnowledgeBaseUpdate{
		Name: store.SetOptional("Canceled"),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Update canceled error = %v", err)
	}
	if _, err := s.Delete(ctx, "kb_cancel"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Delete canceled error = %v", err)
	}
	if _, err := s.DeleteAll(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteAll canceled error = %v", err)
	}
	if _, err := s.AddFilesToKnowledgeBase(ctx, "kb_cancel", []string{"f_cancel"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("AddFiles canceled error = %v", err)
	}
	if _, err := s.RemoveFilesFromKnowledgeBase(ctx, "kb_cancel", []string{"f_cancel"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("RemoveFiles canceled error = %v", err)
	}
	if affected, err := s.RemoveFilesFromKnowledgeBase(ctx, "kb_cancel", nil); err != nil || affected != 0 {
		t.Fatalf("RemoveFiles empty with canceled ctx = (%d, %v), want (0, nil)", affected, err)
	}

	if got := countDBRows(t, `SELECT count(*) FROM knowledge_bases WHERE id = 'kb_cancel'`); got != 1 {
		t.Fatalf("canceled Delete removed KB: %d", got)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_cancel"); !slices.Equal(got, []string{"f_cancel"}) {
		t.Fatalf("canceled writes changed links: %v", got)
	}
}

func TestKnowledgeBaseStoreWriteContextTimeoutUnblocksLockedTable(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_locked", UserID: "alice"})
	insertKnowledgeBaseRow(t, knowledgeBaseFixture{
		ID: "kb_locked_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "public",
	})
	insertFileRow(t, fileFixture{ID: "f_locked", UserID: "alice"})
	insertFileRow(t, fileFixture{
		ID: "f_locked_ws", UserID: "alice", WorkspaceID: ptr("ws_1"), Visibility: "private",
	})
	insertKnowledgeBaseFile(t, "kb_locked", "f_locked", "alice", nil)

	s := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{UserID: "alice"})
	sWS := store.NewKnowledgeBaseStore(testDB, store.KnowledgeBaseStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})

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

	lockCtx := testContext(t)
	tx, err := testDB.BeginTx(lockCtx, nil)
	if err != nil {
		t.Fatalf("begin KB lock tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(lockCtx, `LOCK TABLE knowledge_bases IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock knowledge_bases: %v", err)
	}

	checkTimeout("Create", func(ctx context.Context) error {
		_, err := s.Create(ctx, store.CreateKnowledgeBaseInput{Name: "Blocked"})
		return err
	})
	checkTimeout("Update", func(ctx context.Context) error {
		_, err := s.Update(ctx, "kb_locked", store.KnowledgeBaseUpdate{
			Name: store.SetOptional("Blocked"),
		})
		return err
	})
	checkTimeout("Delete", func(ctx context.Context) error {
		_, err := s.Delete(ctx, "kb_locked")
		return err
	})
	checkTimeout("DeleteAll", func(ctx context.Context) error {
		_, err := s.DeleteAll(ctx)
		return err
	})
	checkTimeout("AddFiles lookup", func(ctx context.Context) error {
		_, err := s.AddFilesToKnowledgeBase(ctx, "kb_locked", []string{"f_locked"})
		return err
	})

	if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback KB lock tx: %v", rollbackErr)
	}
	requireKnowledgeBase(t, s, "kb_locked")

	insertKnowledgeBaseRow(t, knowledgeBaseFixture{ID: "kb_lock_links", UserID: "alice"})
	insertFileRow(t, fileFixture{ID: "f_lock_links", UserID: "alice"})
	lockCtx2 := testContext(t)
	tx2, err := testDB.BeginTx(lockCtx2, nil)
	if err != nil {
		t.Fatalf("begin links lock tx: %v", err)
	}
	defer func() { _ = tx2.Rollback() }()
	if _, err := tx2.ExecContext(
		lockCtx2, `LOCK TABLE knowledge_base_files IN ACCESS EXCLUSIVE MODE`,
	); err != nil {
		t.Fatalf("lock knowledge_base_files: %v", err)
	}

	checkTimeout("AddFiles insert", func(ctx context.Context) error {
		_, err := s.AddFilesToKnowledgeBase(ctx, "kb_lock_links", []string{"f_lock_links"})
		return err
	})
	checkTimeout("RemoveFiles", func(ctx context.Context) error {
		_, err := s.RemoveFilesFromKnowledgeBase(ctx, "kb_locked", []string{"f_locked"})
		return err
	})

	if rollbackErr := tx2.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback links lock tx: %v", rollbackErr)
	}
	if links, err := s.AddFilesToKnowledgeBase(testContext(t), "kb_lock_links",
		[]string{"f_lock_links"}); err != nil || len(links) != 1 {
		t.Fatalf("recovered AddFiles = (%+v, %v)", links, err)
	}
	if got := knowledgeBaseLinkFileIDs(t, "kb_locked"); !slices.Equal(got, []string{"f_locked"}) {
		t.Fatalf("failed RemoveFiles changed links: %v", got)
	}

	lockCtx3 := testContext(t)
	tx3, err := testDB.BeginTx(lockCtx3, nil)
	if err != nil {
		t.Fatalf("begin files lock tx: %v", err)
	}
	defer func() { _ = tx3.Rollback() }()
	if _, err := tx3.ExecContext(lockCtx3, `LOCK TABLE files IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock files: %v", err)
	}
	checkTimeout("workspace AddFiles visibility sync", func(ctx context.Context) error {
		_, err := sWS.AddFilesToKnowledgeBase(ctx, "kb_locked_ws", []string{"f_locked_ws"})
		return err
	})
	if rollbackErr := tx3.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
		t.Fatalf("rollback files lock tx: %v", rollbackErr)
	}
	if links, err := sWS.AddFilesToKnowledgeBase(testContext(t), "kb_locked_ws",
		[]string{"f_locked_ws"}); err != nil || len(links) != 1 {
		t.Fatalf("recovered workspace AddFiles = (%+v, %v)", links, err)
	}
	if vis, _ := fileVisibilityAndUpdatedAt(t, "f_locked_ws"); vis != "public" {
		t.Fatalf("recovered workspace file visibility = %q, want public", vis)
	}

	stats := testDB.Stats()
	if stats.InUse != 0 {
		t.Fatalf("pool InUse = %d after write timeouts, want 0", stats.InUse)
	}
}
