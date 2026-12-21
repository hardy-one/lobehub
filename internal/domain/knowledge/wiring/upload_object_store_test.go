package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

func TestStoredObjectKeyAndS3ResolveObjectKey(t *testing.T) {
	for _, tc := range []struct {
		name      string
		storedURL string
		wantKey   string
		wantOK    bool
	}{
		{name: "raw key", storedURL: "files/alice/note.txt", wantKey: "files/alice/note.txt", wantOK: true},
		{name: "leading slash key", storedURL: "/files/alice/note.txt", wantKey: "files/alice/note.txt", wantOK: true},
		{name: "empty", storedURL: "", wantOK: false},
		{name: "internal", storedURL: "internal://doc_1", wantOK: false},
		{name: "proxy path", storedURL: "/f/file_1", wantOK: false},
		{name: "proxy full url", storedURL: "https://app.lobehub.com/f/file_1", wantOK: false},
		{
			name:      "full storage url",
			storedURL: "https://s3.example.com/bucket/files/alice/note.txt",
			wantKey:   "bucket/files/alice/note.txt",
			wantOK:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, ok := wiring.StoredObjectKey(tc.storedURL)
			if key != tc.wantKey || ok != tc.wantOK {
				t.Fatalf("StoredObjectKey(%q) = (%q, %v), want (%q, %v)",
					tc.storedURL, key, ok, tc.wantKey, tc.wantOK)
			}
		})
	}

	pathStyle, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage: storage.Config{
			Endpoint:       "https://s3.example.com",
			Bucket:         "bucket",
			ForcePathStyle: true,
		},
		Disabled: true,
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage path-style: %v", err)
	}
	for _, tc := range []struct {
		name      string
		storedURL string
		wantKey   string
		wantOK    bool
	}{
		{name: "raw key", storedURL: "files/a.txt", wantKey: "files/a.txt", wantOK: true},
		{name: "bucket path", storedURL: "https://s3.example.com/bucket/files/a.txt", wantKey: "files/a.txt", wantOK: true},
		{name: "endpoint host without bucket", storedURL: "https://s3.example.com/files/a.txt", wantKey: "files/a.txt", wantOK: true},
		{name: "foreign host", storedURL: "https://other.example.com/files/a.txt", wantOK: false},
		{name: "proxy url", storedURL: "https://app.lobehub.com/f/file_1", wantOK: false},
		{name: "internal url", storedURL: "internal://doc_1", wantOK: false},
	} {
		t.Run("path-style/"+tc.name, func(t *testing.T) {
			key, ok := pathStyle.ResolveObjectKey(tc.storedURL)
			if key != tc.wantKey || ok != tc.wantOK {
				t.Fatalf("ResolveObjectKey(%q) = (%q, %v), want (%q, %v)",
					tc.storedURL, key, ok, tc.wantKey, tc.wantOK)
			}
		})
	}

	virtualHost, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage: storage.Config{
			Endpoint: "https://s3.example.com",
			Bucket:   "bucket",
		},
		Disabled: true,
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage virtual-host: %v", err)
	}
	if key, ok := virtualHost.ResolveObjectKey(
		"https://bucket.s3.example.com/files/a.txt",
	); !ok || key != "files/a.txt" {
		t.Fatalf("virtual-host ResolveObjectKey = (%q, %v)", key, ok)
	}
	if _, ok := virtualHost.ResolveObjectKey(
		"https://s3.example.com/files/a.txt",
	); ok {
		t.Fatal("virtual-host resolver accepted an unbucketed host")
	}
}

type failingDeleteObjectStorage struct {
	*wiring.InMemoryObjectStorage
	failKey string
	failErr error
}

func (f *failingDeleteObjectStorage) DeleteObject(ctx context.Context, key string) error {
	if f.failKey == "" || f.failKey == key {
		return f.failErr
	}
	return f.InMemoryObjectStorage.DeleteObject(ctx, key)
}

func TestFileObjectDeleter(t *testing.T) {
	ctx := context.Background()
	memory := wiring.NewInMemoryObjectStorage()
	for _, key := range []string{"files/a.txt", "files/b.txt", "files/c.txt"} {
		if err := memory.PutObject(ctx, key, strings.NewReader(key), storage.PutOptions{}); err != nil {
			t.Fatalf("seed %s: %v", key, err)
		}
	}
	deleter := wiring.NewFileObjectDeleter(memory)
	if err := deleter.DeleteFileObject(ctx, "files/a.txt"); err != nil {
		t.Fatalf("DeleteFileObject raw key: %v", err)
	}
	if _, err := memory.HeadObject(ctx, "files/a.txt"); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("raw key object still present: %v", err)
	}
	if err := deleter.DeleteFileObject(ctx, "/files/b.txt"); err != nil {
		t.Fatalf("DeleteFileObject leading slash: %v", err)
	}
	if _, err := memory.HeadObject(ctx, "files/b.txt"); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("leading slash object still present: %v", err)
	}
	for _, stored := range []string{"", "internal://doc_1", "https://app.lobehub.com/f/file_1"} {
		if err := deleter.DeleteFileObject(ctx, stored); err != nil {
			t.Fatalf("DeleteFileObject(%q) = %v", stored, err)
		}
	}
	if _, err := memory.HeadObject(ctx, "files/c.txt"); err != nil {
		t.Fatalf("skip URL deleted files/c.txt: %v", err)
	}
	if err := deleter.DeleteFileObject(ctx, "files/missing.txt"); err != nil {
		t.Fatalf("missing object = %v, want nil", err)
	}

	failing := &failingDeleteObjectStorage{
		InMemoryObjectStorage: memory,
		failKey:               "files/c.txt",
		failErr:               storage.ErrOperationFailed,
	}
	if err := wiring.NewFileObjectDeleter(failing).DeleteFileObject(
		ctx, "files/c.txt",
	); !errors.Is(err, storage.ErrOperationFailed) {
		t.Fatalf("failing deleter error = %v, want ErrOperationFailed", err)
	}

	disabled, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{Disabled: true})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage disabled: %v", err)
	}
	if err := wiring.NewFileObjectDeleter(disabled).DeleteFileObject(
		ctx, "files/a.txt",
	); err != nil {
		t.Fatalf("disabled storage delete = %v, want nil", err)
	}
	if err := wiring.NewFileObjectDeleter(nil).DeleteFileObject(
		ctx, "files/a.txt",
	); err != nil {
		t.Fatalf("nil deleter = %v, want nil", err)
	}
}

func TestSweepExpiredUploadsPG(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE file_uploads RESTART IDENTITY CASCADE`)
	insertUser(t, "alice")
	insertWorkspace(t, "ws_1", "alice")

	t0 := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	ctx := context.Background()
	memory := wiring.NewInMemoryObjectStorage()
	actor := app.Actor{UserID: "alice"}
	storeAt := func(clock time.Time) *store.FileUploadStore {
		return store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
			UserID: "alice",
			Clock:  func() time.Time { return clock },
		})
	}
	createAt := storeAt(t0)

	// Expired single upload with an object to remove.
	expiredSingle, err := createAt.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/expired-single.txt", Size: 5,
	})
	if err != nil {
		t.Fatalf("initiate expired single: %v", err)
	}
	if err := memory.PutObject(ctx, expiredSingle.Pathname, strings.NewReader("hello"), storage.PutOptions{}); err != nil {
		t.Fatalf("seed expired single object: %v", err)
	}

	// Expired multipart upload with a live multipart upload and object.
	expiredMultipart, err := createAt.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/expired-multi.bin", Size: 4, MultipartPartSize: intPointer(4),
	})
	if err != nil {
		t.Fatalf("initiate expired multipart: %v", err)
	}
	uploadID, err := memory.CreateMultipartUpload(ctx, expiredMultipart.Pathname, storage.CreateMultipartOptions{})
	if err != nil {
		t.Fatalf("create multipart: %v", err)
	}
	if _, err := createAt.AttachMultipartUpload(ctx, expiredMultipart.ID, uploadID); err != nil {
		t.Fatalf("attach multipart: %v", err)
	}
	if _, err := memory.UploadPart(ctx, expiredMultipart.Pathname, uploadID, 1, strings.NewReader("data"), storage.UploadPartOptions{ContentLength: 4}); err != nil {
		t.Fatalf("upload part: %v", err)
	}

	// Non-expired upload must remain active.
	live, err := storeAt(t0.Add(2*time.Hour)).Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/live.txt", Size: 4,
	})
	if err != nil {
		t.Fatalf("initiate live: %v", err)
	}

	// Stale cleaning row (lease elapsed) with an object to remove.
	staleCleaning, err := createAt.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/stale-cleaning.txt", Size: 3,
	})
	if err != nil {
		t.Fatalf("initiate stale cleaning: %v", err)
	}
	if err := memory.PutObject(ctx, staleCleaning.Pathname, strings.NewReader("old"), storage.PutOptions{}); err != nil {
		t.Fatalf("seed stale cleaning object: %v", err)
	}
	if _, err := createAt.Fail(ctx, staleCleaning.ID); err != nil {
		t.Fatalf("fail stale cleaning: %v", err)
	}
	execSQL(t, `UPDATE file_uploads SET updated_at = $1 WHERE id::text = $2`,
		t0.Add(-time.Hour), staleCleaning.ID)

	// Terminal released row older than retention must be pruned.
	execSQL(t, `INSERT INTO file_uploads
		(id, user_id, pathname, size, status, expires_at, created_at, updated_at)
		VALUES (gen_random_uuid(), 'alice', 'files/alice/terminal.txt', 1, 'released',
			$1, $2, $3)`,
		t0, t0.Add(-8*24*time.Hour), t0.Add(-8*24*time.Hour))

	sweepNow := t0.Add(3 * time.Hour)
	result, err := wiring.SweepExpiredUploads(
		ctx,
		testDB,
		actor,
		memory,
		wiring.WithUploadSweepClock(func() time.Time { return sweepNow }),
	)
	if err != nil {
		t.Fatalf("SweepExpiredUploads: %v", err)
	}
	if result.Claimed != 3 || result.Expired != 3 || result.Failed != 0 || result.Deleted != 1 {
		t.Fatalf("SweepExpiredUploads result = %+v, want claimed=3 expired=3 failed=0 deleted=1", result)
	}
	for _, key := range []string{
		expiredSingle.Pathname, expiredMultipart.Pathname, staleCleaning.Pathname,
	} {
		if _, err := memory.HeadObject(ctx, key); !errors.Is(err, storage.ErrObjectNotFound) {
			t.Fatalf("swept object %s still present: %v", key, err)
		}
	}
	if _, err := memory.ListMultipartParts(ctx, expiredMultipart.Pathname, uploadID); !errors.Is(err, storage.ErrMultipartUploadNotFound) {
		t.Fatalf("aborted multipart error = %v, want ErrMultipartUploadNotFound", err)
	}
	expiredRows, err := storeAt(sweepNow).List(ctx, store.FileUploadListParams{
		Statuses: []store.FileUploadStatus{store.FileUploadStatusExpired},
	})
	if err != nil || expiredRows.Total != 3 {
		t.Fatalf("expired upload rows = (%+v, %v), want 3", expiredRows, err)
	}
	liveRow, err := storeAt(sweepNow).FindByID(ctx, live.ID)
	if err != nil || liveRow == nil || liveRow.Status != store.FileUploadStatusActive {
		t.Fatalf("live upload after sweep = (%+v, %v)", liveRow, err)
	}
	terminalRows, err := storeAt(sweepNow).List(ctx, store.FileUploadListParams{
		Statuses: []store.FileUploadStatus{store.FileUploadStatusReleased},
	})
	if err != nil || terminalRows.Total != 0 {
		t.Fatalf("terminal released rows = (%+v, %v), want 0", terminalRows, err)
	}

	// Cleanup failure leaves the row cleaning for a later sweep; retry works.
	failingKey := "files/alice/retry.txt"
	retryUpload, err := storeAt(sweepNow).Initiate(ctx, store.InitiateUploadInput{
		Pathname: failingKey, Size: 5,
	})
	if err != nil {
		t.Fatalf("initiate retry upload: %v", err)
	}
	if err := memory.PutObject(ctx, failingKey, strings.NewReader("retry"), storage.PutOptions{}); err != nil {
		t.Fatalf("seed retry object: %v", err)
	}
	failing := &failingDeleteObjectStorage{
		InMemoryObjectStorage: memory,
		failKey:               failingKey,
		failErr:               storage.ErrOperationFailed,
	}
	retryNow := sweepNow.Add(3 * time.Hour)
	execSQL(t, `UPDATE file_uploads SET expires_at = $1 WHERE id::text = $2`,
		retryNow.Add(2*time.Hour), live.ID)
	failedResult, err := wiring.SweepExpiredUploads(
		ctx, testDB, actor, failing,
		wiring.WithUploadSweepClock(func() time.Time { return retryNow }),
	)
	if err != nil {
		t.Fatalf("SweepExpiredUploads failure pass: %v", err)
	}
	if failedResult.Claimed != 1 || failedResult.Expired != 0 ||
		failedResult.Failed != 1 || failedResult.Deleted != 0 {
		t.Fatalf("failed sweep result = %+v", failedResult)
	}
	cleaning, err := storeAt(retryNow).FindByID(ctx, retryUpload.ID)
	if err != nil || cleaning == nil || cleaning.Status != store.FileUploadStatusCleaning {
		t.Fatalf("row after failed cleanup = (%+v, %v), want cleaning", cleaning, err)
	}
	if _, err := memory.HeadObject(ctx, failingKey); err != nil {
		t.Fatalf("object after failed cleanup = %v, want present", err)
	}
	// The cleaning lease must elapse before the retry claims the row again.
	retryAgain := retryNow.Add(16 * time.Minute)
	successResult, err := wiring.SweepExpiredUploads(
		ctx, testDB, actor, memory,
		wiring.WithUploadSweepClock(func() time.Time { return retryAgain }),
	)
	if err != nil {
		t.Fatalf("SweepExpiredUploads retry: %v", err)
	}
	if successResult.Claimed != 1 || successResult.Expired != 1 || successResult.Failed != 0 {
		t.Fatalf("retry sweep result = %+v", successResult)
	}
	if _, err := memory.HeadObject(ctx, failingKey); !errors.Is(err, storage.ErrObjectNotFound) {
		t.Fatalf("retry object still present: %v", err)
	}

	// Fail closed without object storage and propagate cancellation.
	if _, err := wiring.SweepExpiredUploads(ctx, testDB, actor, nil); !errors.Is(
		err, wiring.ErrObjectStorageDisabled,
	) {
		t.Fatalf("nil storage error = %v, want ErrObjectStorageDisabled", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := wiring.SweepExpiredUploads(canceled, testDB, actor, memory); !errors.Is(
		err, context.Canceled,
	) {
		t.Fatalf("canceled sweep error = %v, want context.Canceled", err)
	}
}

func TestSweepExpiredUploadsWithFakeS3HTTP(t *testing.T) {
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE file_uploads RESTART IDENTITY CASCADE`)
	insertUser(t, "alice")

	fake := newFakeS3Server(t)
	adapter, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{
		Storage:    objectStorageTestConfig(fake.server.URL),
		HTTPClient: fake.server.Client(),
	})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage: %v", err)
	}
	ctx := context.Background()
	t0 := time.Date(2026, 10, 2, 8, 0, 0, 0, time.UTC)
	uploads := store.NewFileUploadStore(testDB, store.FileUploadStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return t0 },
	})
	upload, err := uploads.Initiate(ctx, store.InitiateUploadInput{
		Pathname: "files/alice/fake-s3.txt", Size: 5,
	})
	if err != nil {
		t.Fatalf("initiate upload: %v", err)
	}
	if err := adapter.PutObject(ctx, upload.Pathname, strings.NewReader("hello"), storage.PutOptions{}); err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if _, ok := fake.object(upload.Pathname); !ok {
		t.Fatal("fake S3 object missing after PutObject")
	}
	result, err := wiring.SweepExpiredUploads(
		ctx,
		testDB,
		app.Actor{UserID: "alice"},
		adapter,
		wiring.WithUploadSweepClock(func() time.Time { return t0.Add(3 * time.Hour) }),
	)
	if err != nil {
		t.Fatalf("SweepExpiredUploads fake S3: %v", err)
	}
	if result.Claimed != 1 || result.Expired != 1 || result.Failed != 0 {
		t.Fatalf("fake S3 sweep result = %+v", result)
	}
	if _, ok := fake.object(upload.Pathname); ok {
		t.Fatal("fake S3 object still present after sweep")
	}
	foundDelete := false
	for _, request := range fake.requests {
		if request.Method == "DELETE" && strings.HasSuffix(request.Path, "/files/alice/fake-s3.txt") {
			foundDelete = true
			break
		}
	}
	if !foundDelete {
		t.Fatal("fake S3 did not receive a DELETE request for the expired upload")
	}
}

func intPointer(value int) *int {
	copied := value
	return &copied
}
