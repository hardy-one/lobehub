package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

func seedUploadObject(t *testing.T, memory *wiring.InMemoryObjectStorage, key string) {
	t.Helper()
	if err := memory.PutObject(context.Background(), key, strings.NewReader("data"), storage.PutOptions{}); err != nil {
		t.Fatalf("seed object %s: %v", key, err)
	}
}

func TestUploadCleanupRunnerTickAllScopesAndIdempotent(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE file_uploads RESTART IDENTITY CASCADE`)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	t0 := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	ctx := context.Background()
	memory := wiring.NewInMemoryObjectStorage()

	personal := func(userID string) *store.FileUploadStore {
		return store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
			UserID: userID, Clock: func() time.Time { return t0 },
		})
	}
	wsAlice := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"), Clock: func() time.Time { return t0 },
	})
	createUpload := func(s *store.FileUploadStore, pathname string, size int, multipart bool) *store.FileUploadRecord {
		t.Helper()
		input := store.InitiateUploadInput{Pathname: pathname, Size: size}
		if multipart {
			input.MultipartPartSize = intPointer(4)
		}
		rec, err := s.Initiate(ctx, input)
		if err != nil {
			t.Fatalf("initiate %s: %v", pathname, err)
		}
		return rec
	}

	expiredSingle := createUpload(personal("alice"), "files/alice/expired.txt", 5, false)
	seedUploadObject(t, memory, expiredSingle.Pathname)
	expiredMulti := createUpload(personal("alice"), "files/alice/expired-multi.bin", 4, true)
	uploadID, err := memory.CreateMultipartUpload(ctx, expiredMulti.Pathname, storage.CreateMultipartOptions{})
	if err != nil {
		t.Fatalf("create multipart: %v", err)
	}
	if _, err := personal("alice").AttachMultipartUpload(ctx, expiredMulti.ID, uploadID); err != nil {
		t.Fatalf("attach multipart: %v", err)
	}
	if _, err := memory.UploadPart(ctx, expiredMulti.Pathname, uploadID, 1, strings.NewReader("data"), storage.UploadPartOptions{ContentLength: 4}); err != nil {
		t.Fatalf("upload part: %v", err)
	}
	staleCleaning := createUpload(personal("alice"), "files/alice/stale.txt", 3, false)
	seedUploadObject(t, memory, staleCleaning.Pathname)
	if _, err := personal("alice").Fail(ctx, staleCleaning.ID); err != nil {
		t.Fatalf("fail stale: %v", err)
	}
	execSQL(t, `UPDATE file_uploads SET updated_at = $1 WHERE id::text = $2`, t0.Add(-time.Hour), staleCleaning.ID)

	wsExpired := createUpload(wsAlice, "files/ws1/expired.txt", 4, false)
	seedUploadObject(t, memory, wsExpired.Pathname)
	bobExpired := createUpload(personal("bob"), "files/bob/expired.txt", 4, false)
	seedUploadObject(t, memory, bobExpired.Pathname)

	// Non-expired upload survives the tick.
	liveStore := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "bob", Clock: func() time.Time { return t0.Add(2 * time.Hour) },
	})
	live, err := liveStore.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/bob/live.txt", Size: 4,
	})
	if err != nil {
		t.Fatalf("initiate live: %v", err)
	}
	seedUploadObject(t, memory, live.Pathname)

	// Old terminal row is pruned by the same tick.
	execSQL(t, `INSERT INTO file_uploads
		(id, user_id, pathname, size, status, expires_at, created_at, updated_at)
		VALUES (gen_random_uuid(), 'bob', 'files/bob/terminal.txt', 1, 'released',
			$1, $2, $3)`,
		t0, t0.Add(-8*24*time.Hour), t0.Add(-8*24*time.Hour))

	now := t0.Add(3 * time.Hour)
	runner := wiring.NewUploadCleanupRunner(
		testDB, memory,
		wiring.WithUploadCleanupClock(func() time.Time { return now }),
	)
	result, err := runner.Tick(ctx)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if result.Scopes != 3 || result.Claimed != 5 || result.Expired != 5 ||
		result.Failed != 0 || result.Deleted != 1 {
		t.Fatalf("tick result = %+v, want scopes=3 claimed=5 expired=5 failed=0 deleted=1", result)
	}
	for _, key := range []string{
		expiredSingle.Pathname, expiredMulti.Pathname, staleCleaning.Pathname,
		wsExpired.Pathname, bobExpired.Pathname,
	} {
		if _, err := memory.HeadObject(ctx, key); !errors.Is(err, storage.ErrObjectNotFound) {
			t.Fatalf("expired object %s still present: %v", key, err)
		}
	}
	if _, err := memory.HeadObject(ctx, live.Pathname); err != nil {
		t.Fatalf("non-expired object was removed: %v", err)
	}
	if _, err := memory.ListMultipartParts(ctx, expiredMulti.Pathname, uploadID); !errors.Is(err, storage.ErrMultipartUploadNotFound) {
		t.Fatalf("expired multipart was not aborted: %v", err)
	}
	liveRow, err := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "bob", Clock: func() time.Time { return now },
	}).FindByID(ctx, live.ID)
	if err != nil || liveRow == nil || liveRow.Status != store.FileUploadStatusActive {
		t.Fatalf("live row after tick = (%+v, %v)", liveRow, err)
	}

	// Repeating the same tick is idempotent: nothing is claimed or deleted.
	again, err := runner.RunOnce(ctx)
	if err != nil {
		t.Fatalf("repeat Tick: %v", err)
	}
	if again.Scopes != 0 || again.Claimed != 0 || again.Expired != 0 ||
		again.Failed != 0 || again.Deleted != 0 {
		t.Fatalf("repeat tick result = %+v, want all zero", again)
	}
}

func TestUploadCleanupRunnerFailureRetriesAndReports(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE file_uploads RESTART IDENTITY CASCADE`)
	insertUser(t, "alice")
	t0 := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	ctx := context.Background()
	memory := wiring.NewInMemoryObjectStorage()
	t0Store := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", Clock: func() time.Time { return t0 },
	})
	failUpload, err := t0Store.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/fail.txt", Size: 5,
	})
	if err != nil {
		t.Fatalf("initiate fail: %v", err)
	}
	seedUploadObject(t, memory, failUpload.Pathname)
	okUpload, err := t0Store.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/ok.txt", Size: 5,
	})
	if err != nil {
		t.Fatalf("initiate ok: %v", err)
	}
	seedUploadObject(t, memory, okUpload.Pathname)

	failing := &failingDeleteObjectStorage{
		InMemoryObjectStorage: memory,
		failKey:               failUpload.Pathname,
		failErr:               storage.ErrOperationFailed,
	}
	now := t0.Add(3 * time.Hour)
	var failedIDs []string
	var failedErr error
	runner := wiring.NewUploadCleanupRunner(
		testDB, failing,
		wiring.WithUploadCleanupClock(func() time.Time { return now }),
		wiring.WithUploadCleanupFailureHandler(func(upload *store.FileUploadRecord, err error) {
			if upload != nil {
				failedIDs = append(failedIDs, upload.ID)
			}
			failedErr = err
		}),
	)
	result, err := runner.Tick(ctx)
	if err != nil {
		t.Fatalf("Tick failure pass: %v", err)
	}
	if result.Claimed != 2 || result.Expired != 1 || result.Failed != 1 {
		t.Fatalf("failure pass result = %+v, want claimed=2 expired=1 failed=1", result)
	}
	if len(failedIDs) != 1 || failedIDs[0] != failUpload.ID || failedErr == nil {
		t.Fatalf("failure handler got ids=%v err=%v", failedIDs, failedErr)
	}
	if _, err := memory.HeadObject(ctx, failUpload.Pathname); err != nil {
		t.Fatalf("failed object was dropped: %v", err)
	}
	cleaning, err := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", Clock: func() time.Time { return now },
	}).FindByID(ctx, failUpload.ID)
	if err != nil || cleaning == nil || cleaning.Status != store.FileUploadStatusCleaning {
		t.Fatalf("failed upload status = (%+v, %v), want cleaning", cleaning, err)
	}
	expiredOK, err := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice", Clock: func() time.Time { return now },
	}).FindByID(ctx, okUpload.ID)
	if err != nil || expiredOK == nil || expiredOK.Status != store.FileUploadStatusExpired {
		t.Fatalf("successful upload status = (%+v, %v), want expired", expiredOK, err)
	}
	if _, err := memory.HeadObject(ctx, okUpload.Pathname); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("successful object was not deleted: %v", err)
	}

	// A second tick before the cleanup lease elapses does not claim the row.
	beforeLease, err := runner.Tick(ctx)
	if err != nil || beforeLease.Claimed != 0 || beforeLease.Failed != 0 {
		t.Fatalf("tick before lease = (%+v, %v), want no claim", beforeLease, err)
	}
	// After the lease, a healthy retry completes cleanup.
	healthy := wiring.NewUploadCleanupRunner(
		testDB, memory,
		wiring.WithUploadCleanupClock(func() time.Time {
			return now.Add(store.DefaultFileUploadCleanupLease + time.Minute)
		}),
	)
	retry, err := healthy.Tick(ctx)
	if err != nil || retry.Claimed != 1 || retry.Expired != 1 || retry.Failed != 0 {
		t.Fatalf("retry tick = (%+v, %v), want claimed=1 expired=1", retry, err)
	}
	if _, err := memory.HeadObject(ctx, failUpload.Pathname); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("recovered object was not deleted: %v", err)
	}
}

func TestUploadCleanupRunnerValidation(t *testing.T) {
	ctx := context.Background()
	runner := wiring.NewUploadCleanupRunner(nil, wiring.NewInMemoryObjectStorage())
	if _, err := runner.RunOnce(ctx); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}
	runner = wiring.NewUploadCleanupRunner(testDB, nil)
	if _, err := runner.Tick(ctx); !errors.Is(err, wiring.ErrObjectStorageDisabled) {
		t.Fatalf("nil storage error = %v, want ErrObjectStorageDisabled", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	runner = wiring.NewUploadCleanupRunner(testDB, wiring.NewInMemoryObjectStorage())
	if _, err := runner.Tick(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled runner error = %v, want context.Canceled", err)
	}
}
