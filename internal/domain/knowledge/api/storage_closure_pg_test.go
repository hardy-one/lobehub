package api_test

import (
	"context"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type putFaultObjectStorage struct {
	*wiring.InMemoryObjectStorage
	failPut bool
}

func (f *putFaultObjectStorage) PutObject(
	ctx context.Context,
	key string,
	body io.Reader,
	opts storage.PutOptions,
) error {
	if f.failPut {
		return storage.ErrOperationFailed
	}
	return f.InMemoryObjectStorage.PutObject(ctx, key, body, opts)
}

type deleteFaultObjectStorage struct {
	*wiring.InMemoryObjectStorage
	failKey string
	failErr error
}

func (f *deleteFaultObjectStorage) DeleteObject(ctx context.Context, key string) error {
	if f.failKey != "" && f.failKey == key {
		return f.failErr
	}
	return f.InMemoryObjectStorage.DeleteObject(ctx, key)
}

func TestUploadServicePGCompleteWritesObjectContent(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")

	now := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := wiring.NewInMemoryObjectStorage()
	faults := &putFaultObjectStorage{InMemoryObjectStorage: memory}
	proxyAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
		Clock:        clock,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	handler := api.NewUploadServiceHandler(testDB,
		api.WithUploadServiceClock(clock),
		api.WithUploadServiceObjectStorage(faults),
		api.WithUploadServiceURLAccessor(proxyAccessor),
		api.WithUploadServiceIngest(nil),
	)
	uploads := startUploadServer(t, handler, browserActor(t, "alice", ""))
	fileHandler := api.NewFileServiceHandler(testDB,
		api.WithFileServiceClock(clock),
		api.WithFileServiceURLAccessor(proxyAccessor),
		api.WithFileServiceObjectStorage(faults),
	)
	files := startFileServer(t, fileHandler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// CompleteUpload writes server-supplied bytes through the object storage
	// port and settles visible file metadata.
	path := "files/alice/content.txt"
	initResp, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: path, Size: 5},
	))
	if err != nil {
		t.Fatalf("InitiateUpload content: %v", err)
	}
	uploadID := initResp.Msg.GetUpload().GetId()
	completeReq := &knowledgev1.CompleteUploadRequest{
		Id:          uploadID,
		FileType:    "text/plain",
		Name:        "content.txt",
		Content:     []byte("hello"),
		ContentType: stringPointer("text/plain"),
	}
	completeResp, err := uploads.client.CompleteUpload(ctx, connect.NewRequest(completeReq))
	if err != nil {
		t.Fatalf("CompleteUpload content: %v", err)
	}
	file := completeResp.Msg.GetFile()
	if completeResp.Msg.GetUpload().GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED ||
		file.GetId() == "" || file.GetName() != "content.txt" ||
		file.GetSize() != 5 || file.GetUrl() != path {
		t.Fatalf("CompleteUpload content response = %+v", completeResp.Msg)
	}
	info, err := memory.HeadObject(ctx, path)
	if err != nil || info.Size != 5 || info.ContentType != "text/plain" {
		t.Fatalf("written object = (%+v, %v)", info, err)
	}
	getFile, err := files.client.GetFile(ctx, connect.NewRequest(
		&knowledgev1.GetFileRequest{Id: file.GetId()},
	))
	if err != nil || getFile.Msg.GetFile().GetId() != file.GetId() ||
		getFile.Msg.GetFile().GetUrl() != path {
		t.Fatalf("GetFile after content write = (%+v, %v)", getFile, err)
	}

	// Replaying CompleteUpload is idempotent and does not duplicate metadata.
	replayResp, err := uploads.client.CompleteUpload(ctx, connect.NewRequest(completeReq))
	if err != nil || replayResp.Msg.GetFile().GetId() != file.GetId() {
		t.Fatalf("CompleteUpload replay = (%+v, %v)", replayResp, err)
	}
	if got := scalarCount(t, "files", "url = $1", path); got != 1 {
		t.Fatalf("file rows after replay = %d, want 1", got)
	}

	// Content size mismatch is rejected before any object or metadata write.
	mismatchPath := "files/alice/mismatch-content.txt"
	mismatchInit, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: mismatchPath, Size: 5},
	))
	if err != nil {
		t.Fatalf("InitiateUpload mismatch: %v", err)
	}
	_, err = uploads.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       mismatchInit.Msg.GetUpload().GetId(),
			FileType: "text/plain",
			Name:     "mismatch-content.txt",
			Content:  []byte("abc"),
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)
	if _, headErr := memory.HeadObject(ctx, mismatchPath); headErr == nil {
		t.Fatal("mismatched content wrote an object")
	}
	if got := scalarCount(t, "files", "url = $1", mismatchPath); got != 0 {
		t.Fatalf("mismatched content wrote %d file rows, want 0", got)
	}

	// A PutObject failure leaves the reservation active with no metadata;
	// retrying after storage recovers succeeds.
	retryPath := "files/alice/retry-content.txt"
	retryInit, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: retryPath, Size: 5},
	))
	if err != nil {
		t.Fatalf("InitiateUpload retry: %v", err)
	}
	retryID := retryInit.Msg.GetUpload().GetId()
	faults.failPut = true
	_, err = uploads.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       retryID,
			FileType: "text/plain",
			Name:     "retry-content.txt",
			Content:  []byte("retry"),
		},
	))
	requireCode(t, err, connect.CodeUnavailable)
	afterFailure, err := uploads.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: retryID},
	))
	if err != nil ||
		afterFailure.Msg.GetUpload().GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE {
		t.Fatalf("upload after failed PutObject = (%+v, %v)", afterFailure, err)
	}
	if got := scalarCount(t, "files", "url = $1", retryPath); got != 0 {
		t.Fatalf("failed PutObject wrote %d file rows, want 0", got)
	}
	faults.failPut = false
	retryResp, err := uploads.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       retryID,
			FileType: "text/plain",
			Name:     "retry-content.txt",
			Content:  []byte("retry"),
		},
	))
	if err != nil || retryResp.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED {
		t.Fatalf("CompleteUpload retry = (%+v, %v)", retryResp, err)
	}
	if info, headErr := memory.HeadObject(ctx, retryPath); headErr != nil || info.Size != 5 {
		t.Fatalf("retried object = (%+v, %v)", info, headErr)
	}

	// Content is rejected for multipart reservations.
	multiPath := "files/alice/multi-content.bin"
	multiInit, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: multiPath, Size: 8,
			Multipart: boolPointer(true), PartSize: int32Pointer(4),
		},
	))
	if err != nil {
		t.Fatalf("InitiateUpload multipart: %v", err)
	}
	_, err = uploads.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       multiInit.Msg.GetUpload().GetId(),
			FileType: "application/octet-stream",
			Name:     "multi-content.bin",
			Content:  []byte("12345678"),
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)

	// A zero-byte content write is distinct from an absent content field.
	emptyPath := "files/alice/empty.txt"
	emptyInit, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: emptyPath, Size: 0},
	))
	if err != nil {
		t.Fatalf("InitiateUpload empty: %v", err)
	}
	emptyResp, err := uploads.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       emptyInit.Msg.GetUpload().GetId(),
			FileType: "text/plain",
			Name:     "empty.txt",
			Content:  []byte{},
		},
	))
	if err != nil || emptyResp.Msg.GetFile().GetSize() != 0 {
		t.Fatalf("CompleteUpload empty content = (%+v, %v)", emptyResp, err)
	}
	if info, headErr := memory.HeadObject(ctx, emptyPath); headErr != nil || info.Size != 0 {
		t.Fatalf("empty object = (%+v, %v)", info, headErr)
	}

	// Missing object storage fails closed for a content write.
	noStorage := api.NewUploadServiceHandler(testDB,
		api.WithUploadServiceClock(clock),
		api.WithUploadServiceObjectStorage(nil),
		api.WithUploadServiceIngest(nil),
	)
	noStorageServer := startUploadServer(t, noStorage, browserActor(t, "alice", ""))
	noStoragePath := "files/alice/no-storage-content.txt"
	noStorageInit, err := uploads.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: noStoragePath, Size: 2},
	))
	if err != nil {
		t.Fatalf("InitiateUpload no storage: %v", err)
	}
	_, err = noStorageServer.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id:       noStorageInit.Msg.GetUpload().GetId(),
			FileType: "text/plain",
			Name:     "no-storage-content.txt",
			Content:  []byte("no"),
		},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
}

func TestFileServicePGHardDeleteObjectCleanup(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")

	now := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := wiring.NewInMemoryObjectStorage()
	faults := &deleteFaultObjectStorage{InMemoryObjectStorage: memory}
	proxyAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
		Clock:        clock,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	handler := api.NewFileServiceHandler(testDB,
		api.WithFileServiceClock(clock),
		api.WithFileServiceURLAccessor(proxyAccessor),
		api.WithFileServiceObjectStorage(faults),
	)
	server := startFileServer(t, handler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	createFile := func(hash, name, storedURL string) *knowledgev1.File {
		t.Helper()
		insertGlobalFileForService(t, hash, "alice")
		if storedURL != "" && !strings.HasPrefix(storedURL, "internal://") {
			if err := memory.PutObject(
				ctx, storedURL, strings.NewReader("content"), storage.PutOptions{},
			); err != nil {
				t.Fatalf("seed object %s: %v", storedURL, err)
			}
		}
		resp, err := server.client.CreateFile(ctx, connect.NewRequest(
			&knowledgev1.CreateFileRequest{
				FileType: "text/plain",
				Name:     name,
				Size:     7,
				Url:      storedURL,
				FileHash: stringPointer(hash),
			},
		))
		if err != nil {
			t.Fatalf("CreateFile %s: %v", name, err)
		}
		return resp.Msg.GetFile()
	}

	// Single hard delete removes the released object.
	one := createFile("hash1", "one.txt", "files/alice/one.txt")
	oneResp, err := server.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: one.GetId()},
	))
	if err != nil || oneResp.Msg.GetDeleted() != 1 ||
		oneResp.Msg.GetGlobalFilesDeleted() != 1 ||
		len(oneResp.Msg.GetReleasedObjects()) != 1 {
		t.Fatalf("hard DeleteFile = (%+v, %v)", oneResp, err)
	}
	if _, headErr := memory.HeadObject(ctx, "files/alice/one.txt"); headErr == nil {
		t.Fatal("hard DeleteFile left the object in storage")
	}

	// Batch hard delete removes every released object.
	two := createFile("hash2", "two.txt", "files/alice/two.txt")
	three := createFile("hash3", "three.txt", "files/alice/three.txt")
	batchResp, err := server.client.DeleteFiles(ctx, connect.NewRequest(
		&knowledgev1.DeleteFilesRequest{Ids: []string{two.GetId(), three.GetId()}},
	))
	if err != nil || batchResp.Msg.GetDeleted() != 2 ||
		batchResp.Msg.GetGlobalFilesDeleted() != 2 ||
		len(batchResp.Msg.GetReleasedObjects()) != 2 {
		t.Fatalf("hard DeleteFiles = (%+v, %v)", batchResp, err)
	}
	for _, key := range []string{"files/alice/two.txt", "files/alice/three.txt"} {
		if _, headErr := memory.HeadObject(ctx, key); headErr == nil {
			t.Fatalf("hard DeleteFiles left object %s", key)
		}
	}

	// Object deletion failure rolls the DB transaction back and is retryable.
	four := createFile("hash4", "four.txt", "files/alice/four.txt")
	faults.failKey = "files/alice/four.txt"
	faults.failErr = storage.ErrOperationFailed
	_, err = server.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: four.GetId()},
	))
	requireCode(t, err, connect.CodeUnavailable)
	if got := scalarCount(t, "files", "id = $1", four.GetId()); got != 1 {
		t.Fatalf("file row after failed object delete = %d, want 1", got)
	}
	if got := scalarCount(t, "global_files", "hash_id = 'hash4'"); got != 1 {
		t.Fatalf("global file after failed object delete = %d, want 1", got)
	}
	if _, headErr := memory.HeadObject(ctx, "files/alice/four.txt"); headErr != nil {
		t.Fatalf("object after failed delete = %v, want present", headErr)
	}
	faults.failKey = ""
	retryResp, err := server.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: four.GetId()},
	))
	if err != nil || retryResp.Msg.GetDeleted() != 1 {
		t.Fatalf("hard DeleteFile retry = (%+v, %v)", retryResp, err)
	}
	if _, headErr := memory.HeadObject(ctx, "files/alice/four.txt"); headErr == nil {
		t.Fatal("retried hard DeleteFile left the object")
	}

	// A partial batch failure rolls all rows back; retry completes both.
	p1 := createFile("hash5", "p1.txt", "files/alice/p1.txt")
	p2 := createFile("hash6", "p2.txt", "files/alice/p2.txt")
	faults.failKey = "files/alice/p2.txt"
	faults.failErr = storage.ErrOperationFailed
	_, err = server.client.DeleteFiles(ctx, connect.NewRequest(
		&knowledgev1.DeleteFilesRequest{Ids: []string{p1.GetId(), p2.GetId()}},
	))
	requireCode(t, err, connect.CodeUnavailable)
	if got := scalarCount(t, "files", "id IN ($1, $2)", p1.GetId(), p2.GetId()); got != 2 {
		t.Fatalf("file rows after failed batch = %d, want 2", got)
	}
	faults.failKey = ""
	partialRetry, err := server.client.DeleteFiles(ctx, connect.NewRequest(
		&knowledgev1.DeleteFilesRequest{Ids: []string{p1.GetId(), p2.GetId()}},
	))
	if err != nil || partialRetry.Msg.GetDeleted() != 2 {
		t.Fatalf("hard DeleteFiles retry = (%+v, %v)", partialRetry, err)
	}
	for _, key := range []string{"files/alice/p1.txt", "files/alice/p2.txt"} {
		if _, headErr := memory.HeadObject(ctx, key); headErr == nil {
			t.Fatalf("retried batch left object %s", key)
		}
	}

	// RemoveGlobalFile=false keeps the object and returns no released rows.
	kept := createFile("hash7", "kept.txt", "files/alice/kept.txt")
	removeFalse := false
	keptResp, err := server.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: kept.GetId(), RemoveGlobalFile: &removeFalse},
	))
	if err != nil || keptResp.Msg.GetDeleted() != 1 ||
		len(keptResp.Msg.GetReleasedObjects()) != 0 {
		t.Fatalf("DeleteFile remove_global_file=false = (%+v, %v)", keptResp, err)
	}
	if _, headErr := memory.HeadObject(ctx, "files/alice/kept.txt"); headErr != nil {
		t.Fatalf("remove_global_file=false deleted the object: %v", headErr)
	}

	// Internal document sources are not object storage keys.
	internal := createFile("hash8", "internal.txt", "internal://doc_1")
	internalResp, err := server.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: internal.GetId()},
	))
	if err != nil || internalResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteFile internal = (%+v, %v)", internalResp, err)
	}

	// Disabled object storage preserves the DB-only delete behavior.
	disabledS3, err := wiring.NewS3ObjectStorage(wiring.S3ObjectStorageOptions{Disabled: true})
	if err != nil {
		t.Fatalf("NewS3ObjectStorage disabled: %v", err)
	}
	disabledHandler := api.NewFileServiceHandler(testDB,
		api.WithFileServiceClock(clock),
		api.WithFileServiceURLAccessor(proxyAccessor),
		api.WithFileServiceObjectStorage(disabledS3),
	)
	disabledServer := startFileServer(t, disabledHandler, browserActor(t, "alice", ""))
	disabledFile := createFile("hash9", "disabled.txt", "files/alice/disabled.txt")
	disabledResp, err := disabledServer.client.DeleteFile(ctx, connect.NewRequest(
		&knowledgev1.DeleteFileRequest{Id: disabledFile.GetId()},
	))
	if err != nil || disabledResp.Msg.GetDeleted() != 1 ||
		len(disabledResp.Msg.GetReleasedObjects()) != 1 {
		t.Fatalf("DeleteFile disabled storage = (%+v, %v)", disabledResp, err)
	}
	if _, headErr := memory.HeadObject(ctx, "files/alice/disabled.txt"); headErr != nil {
		t.Fatalf("disabled storage unexpectedly deleted the object: %v", headErr)
	}
}

func TestDocumentServicePGSourceURLResolution(t *testing.T) {
	resetDocumentServiceDB(t)
	insertUser(t, "alice")
	insertFileFixture(t, "file_1", "alice", "", "private", false)

	insertDocumentRow(t, documentRowSeed{
		ID: "doc_file", UserID: "alice", Visibility: "private",
		Title: "File doc", FileID: "file_1", SourceType: "file",
		Source: "files/alice/report.pdf",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_file_no_id", UserID: "alice", Visibility: "private",
		Title: "File doc without id", SourceType: "file",
		Source: "files/alice/no-id.pdf",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_absolute", UserID: "alice", Visibility: "private",
		Title: "Absolute source", FileID: "file_1", SourceType: "file",
		Source: "https://example.com/external.pdf",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_web", UserID: "alice", Visibility: "private",
		Title: "Web source", SourceType: "web",
		Source: "files/alice/ignored.pdf",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_api", UserID: "alice", Visibility: "private",
		Title: "API source", SourceType: "api",
		Source: "files/alice/ignored.pdf",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Production proxy mode resolves file-backed sources to /f/{fileId||docId}.
	proxyAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor proxy: %v", err)
	}
	proxyServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(proxyAccessor),
	), browserActor(t, "alice", ""))
	for _, tc := range []struct {
		id   string
		want string
	}{
		{id: "doc_file", want: "https://app.lobehub.com/f/file_1"},
		{id: "doc_file_no_id", want: "https://app.lobehub.com/f/doc_file_no_id"},
		{id: "doc_absolute", want: "https://example.com/external.pdf"},
		{id: "doc_web", want: "files/alice/ignored.pdf"},
		{id: "doc_api", want: "files/alice/ignored.pdf"},
	} {
		resp, getErr := proxyServer.client.GetDocument(ctx, connect.NewRequest(
			&knowledgev1.GetDocumentRequest{Id: tc.id},
		))
		if getErr != nil {
			t.Fatalf("GetDocument(%s): %v", tc.id, getErr)
		}
		if got := resp.Msg.GetDocument().GetSource(); got != tc.want {
			t.Fatalf("GetDocument(%s) source = %q, want %q", tc.id, got, tc.want)
		}
	}

	// Development/signing mode returns a SigV4 URL with the configured expiry.
	signingTime := time.Date(2026, 11, 3, 4, 5, 6, 0, time.UTC)
	signedAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: storage.Config{
			AccessKeyID:        "AKIASTAGE",
			SecretAccessKey:    "stage-secret-value",
			Endpoint:           "https://s3.example.com",
			Bucket:             "bucket",
			Region:             "us-east-1",
			ForcePathStyle:     true,
			PreviewURLExpireIn: 15 * time.Minute,
		},
		Dev:   true,
		Clock: func() time.Time { return signingTime },
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor signed: %v", err)
	}
	signedServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(signedAccessor),
	), browserActor(t, "alice", ""))
	signedResp, err := signedServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	if err != nil {
		t.Fatalf("GetDocument signed: %v", err)
	}
	signedSource := signedResp.Msg.GetDocument().GetSource()
	parsed, err := url.Parse(signedSource)
	if err != nil {
		t.Fatalf("parse signed source: %v", err)
	}
	if parsed.Host != "s3.example.com" || parsed.Path != "/bucket/files/alice/report.pdf" ||
		parsed.Query().Get("X-Amz-Expires") != "900" ||
		parsed.Query().Get("X-Amz-Signature") == "" ||
		parsed.Query().Get("X-Amz-Date") != "20261103T040506Z" {
		t.Fatalf("signed source = %s", signedSource)
	}
	if strings.Contains(signedSource, "stage-secret-value") {
		t.Fatal("signed document source leaked the secret access key")
	}

	// Disabled signing fails closed.
	disabledAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled: true,
		Dev:      true,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor disabled: %v", err)
	}
	disabledServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(disabledAccessor),
	), browserActor(t, "alice", ""))
	_, err = disabledServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Missing credentials fail closed.
	noCredsAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Storage: storage.Config{
			Endpoint:           "https://s3.example.com",
			Bucket:             "bucket",
			ForcePathStyle:     true,
			PreviewURLExpireIn: time.Hour,
		},
		Dev: true,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor no credentials: %v", err)
	}
	noCredsServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(noCredsAccessor),
	), browserActor(t, "alice", ""))
	_, err = noCredsServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Missing S3 configuration degrades to disabled: dev fails closed, while
	// production proxy mode still resolves /f/{id} without S3 credentials.
	for _, key := range []string{
		storage.EnvAccessKeyID,
		storage.EnvSecretAccessKey,
		storage.EnvSessionToken,
		storage.EnvEndpoint,
		storage.EnvBucket,
		storage.EnvEnablePathStyle,
		storage.EnvPreviewURLExpire,
		storage.EnvPublicDomain,
		storage.EnvLegacyPublicDomain,
		"LOBEHUB_URL",
		"APP_URL",
		"NODE_ENV",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("LOBEHUB_URL", "https://app.lobehub.com")
	t.Setenv("NODE_ENV", "development")
	envDevAccessor, err := wiring.NewS3FileURLAccessorFromEnv(testDB)
	if err != nil {
		t.Fatalf("NewS3FileURLAccessorFromEnv dev: %v", err)
	}
	envDevServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(envDevAccessor),
	), browserActor(t, "alice", ""))
	_, err = envDevServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)

	t.Setenv("NODE_ENV", "")
	envProdAccessor, err := wiring.NewS3FileURLAccessorFromEnv(testDB)
	if err != nil {
		t.Fatalf("NewS3FileURLAccessorFromEnv prod: %v", err)
	}
	envProdServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(envProdAccessor),
	), browserActor(t, "alice", ""))
	envProdResp, err := envProdServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	if err != nil || envProdResp.Msg.GetDocument().GetSource() !=
		"https://app.lobehub.com/f/file_1" {
		t.Fatalf("env prod GetDocument = (%+v, %v)", envProdResp, err)
	}

	// No accessor fails closed only when resolution is needed.
	nilAccessorServer := startServer(t, api.NewKnowledgeBaseHandler(
		testDB, api.WithKnowledgeBaseURLAccessor(nil),
	), browserActor(t, "alice", ""))
	_, err = nilAccessorServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_file"},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if _, err := nilAccessorServer.client.GetDocument(ctx, connect.NewRequest(
		&knowledgev1.GetDocumentRequest{Id: "doc_web"},
	)); err != nil {
		t.Fatalf("GetDocument non-file with nil accessor: %v", err)
	}
}
