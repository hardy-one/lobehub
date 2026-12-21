package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func TestDocumentLikeStoreIdempotencyCountsScopeAndCascade(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES
		('alice', 'alice_u', 'Alice', 'alice.png'),
		('bob', 'bob_u', 'Bob', 'bob.png'),
		('carol', 'carol_u', 'Carol', 'carol.png')`)
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertDocument(t, documentFixture{ID: "doc_pub", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_ws2", UserID: "carol", WorkspaceID: ptr("ws2"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_trashed", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", IsDeleted: boolPtr(true)})
	insertDocument(t, documentFixture{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertDocument(t, documentFixture{ID: "doc_cascade", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertFileRow(t, fileFixture{
		ID: "file_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertDocument(t, documentFixture{
		ID: "doc_agentshare_file", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		FileID: "file_agentshare",
	})

	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := store.NewDocumentLikeStore(testDB, store.DocumentLikeStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: clock,
	})
	bob := store.NewDocumentLikeStore(testDB, store.DocumentLikeStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"), Clock: clock,
	})
	carol := store.NewDocumentLikeStore(testDB, store.DocumentLikeStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws2"), Clock: clock,
	})
	if _, err := store.NewDocumentLikeStore(nil, store.DocumentLikeStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"),
	}).Summary(ctx, "doc_pub"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentLikeStore(testDB, store.DocumentLikeStoreOptions{
		UserID: "alice",
	}).Like(ctx, "doc_pub"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing workspace error = %v, want ErrInvalidInput", err)
	}

	empty, err := alice.Summary(ctx, "doc_pub")
	if err != nil || empty.Total != 0 || empty.Liked || len(empty.Likers) != 0 {
		t.Fatalf("initial summary = (%#v, %v)", empty, err)
	}
	likeAlice, err := alice.Like(ctx, "doc_pub")
	if err != nil || !likeAlice.Created || likeAlice.DocumentAuthorUserID != "alice" ||
		likeAlice.Summary.Total != 1 || !likeAlice.Summary.Liked ||
		len(likeAlice.Summary.Likers) != 1 || likeAlice.Summary.Likers[0].ID != "alice" ||
		likeAlice.Summary.Likers[0].Username == nil || *likeAlice.Summary.Likers[0].Username != "alice_u" ||
		likeAlice.Summary.Likers[0].FullName == nil || *likeAlice.Summary.Likers[0].FullName != "Alice" ||
		likeAlice.Summary.Likers[0].Avatar == nil || *likeAlice.Summary.Likers[0].Avatar != "alice.png" {
		t.Fatalf("alice like = (%#v, %v)", likeAlice, err)
	}
	likeAgain, err := alice.Like(ctx, "doc_pub")
	if err != nil || likeAgain.Created || likeAgain.Summary.Total != 1 || !likeAgain.Summary.Liked {
		t.Fatalf("duplicate like = (%#v, %v)", likeAgain, err)
	}
	now = now.Add(time.Minute)
	likeBob, err := bob.Like(ctx, "doc_pub")
	if err != nil || !likeBob.Created || likeBob.Summary.Total != 2 || !likeBob.Summary.Liked ||
		len(likeBob.Summary.Likers) != 2 || likeBob.Summary.Likers[0].ID != "bob" ||
		likeBob.Summary.Likers[1].ID != "alice" {
		t.Fatalf("bob like = (%#v, %v)", likeBob, err)
	}
	aliceSummary, err := alice.Summary(ctx, "doc_pub")
	if err != nil || aliceSummary.Total != 2 || !aliceSummary.Liked || len(aliceSummary.Likers) != 2 {
		t.Fatalf("alice summary = (%#v, %v)", aliceSummary, err)
	}
	unlikeBob, err := bob.Unlike(ctx, "doc_pub")
	if err != nil || !unlikeBob.Removed || unlikeBob.Summary.Total != 1 || unlikeBob.Summary.Liked ||
		len(unlikeBob.Summary.Likers) != 1 || unlikeBob.Summary.Likers[0].ID != "alice" {
		t.Fatalf("unlike bob = (%#v, %v)", unlikeBob, err)
	}
	unlikeBobAgain, err := bob.Unlike(ctx, "doc_pub")
	if err != nil || unlikeBobAgain.Removed || unlikeBobAgain.Summary.Total != 1 {
		t.Fatalf("unlike bob again = (%#v, %v)", unlikeBobAgain, err)
	}
	unlikeAlice, err := alice.Unlike(ctx, "doc_pub")
	if err != nil || !unlikeAlice.Removed || unlikeAlice.Summary.Total != 0 || unlikeAlice.Summary.Liked {
		t.Fatalf("unlike alice = (%#v, %v)", unlikeAlice, err)
	}

	for _, docID := range []string{"missing", "doc_ws2", "doc_trashed", "doc_agentshare", "doc_agentshare_file"} {
		if _, err := alice.Like(ctx, docID); !errors.Is(err, store.ErrDocumentNotFound) {
			t.Fatalf("Like(%s) error = %v, want ErrDocumentNotFound", docID, err)
		}
		if _, err := alice.Summary(ctx, docID); !errors.Is(err, store.ErrDocumentNotFound) {
			t.Fatalf("Summary(%s) error = %v, want ErrDocumentNotFound", docID, err)
		}
	}
	if _, err := carol.Like(ctx, "doc_pub"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("carol cross-workspace like error = %v, want ErrDocumentNotFound", err)
	}

	// Concurrent likes collapse onto the unique (document_id, user_id) row.
	concurrentStore := store.NewDocumentLikeStore(testDB, store.DocumentLikeStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return now },
	})
	const workers = 8
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		created int
		errorsC = make(chan error, workers)
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, callErr := concurrentStore.Like(ctx, "doc_pub")
			if callErr != nil {
				errorsC <- callErr
				return
			}
			if result.Created {
				mu.Lock()
				created++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	close(errorsC)
	for err := range errorsC {
		t.Fatalf("concurrent Like error: %v", err)
	}
	if created != 1 {
		t.Fatalf("concurrent created = %d, want 1", created)
	}
	if final, err := alice.Summary(ctx, "doc_pub"); err != nil || final.Total != 1 || !final.Liked {
		t.Fatalf("final summary = (%#v, %v)", final, err)
	}

	if _, err := alice.Like(ctx, "doc_cascade"); err != nil {
		t.Fatalf("like cascade doc: %v", err)
	}
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_cascade'`)
	if count := socialCount(t, `SELECT count(*) FROM document_likes WHERE document_id = 'doc_cascade'`); count != 0 {
		t.Fatalf("likes after document delete = %d, want 0", count)
	}
}
