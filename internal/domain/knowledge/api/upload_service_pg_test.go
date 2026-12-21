package api_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

func uploadVisibilityPointer(value knowledgev1.FileVisibility) *knowledgev1.FileVisibility {
	return &value
}

func TestUploadServicePGSingleAndMultipartLifecycle(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertKnowledgeBaseFixture(t, "kb_1", "alice", "", "public", "", false)
	insertGlobalFileForService(t, "upload-hash", "alice")

	now := time.Date(2026, 9, 1, 8, 9, 10, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := wiring.NewInMemoryObjectStorage()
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
		api.WithUploadServiceObjectStorage(memory),
		api.WithUploadServiceURLAccessor(proxyAccessor),
	)
	server := startUploadServer(t, handler, browserActor(t, "alice", ""))
	fileHandler := api.NewFileServiceHandler(testDB,
		api.WithFileServiceClock(clock),
		api.WithFileServiceURLAccessor(proxyAccessor),
	)
	files := startFileServer(t, fileHandler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Single-object upload -> Complete -> FileService visibility.
	singlePath := "files/alice/note.txt"
	initResp, err := server.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: singlePath, Size: 5},
	))
	if err != nil {
		t.Fatalf("InitiateUpload single: %v", err)
	}
	singleUpload := initResp.Msg.GetUpload()
	if singleUpload.GetId() == "" ||
		singleUpload.GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE ||
		singleUpload.GetUserId() != "alice" || singleUpload.GetWorkspaceId() != "" ||
		singleUpload.GetPathname() != singlePath || singleUpload.GetSize() != 5 ||
		!strings.Contains(initResp.Msg.GetUploadUrl(), "memory.invalid") ||
		initResp.Msg.GetMultipartUploadId() != "" ||
		initResp.Msg.GetPartSize() != 0 || initResp.Msg.GetPartCount() != 0 {
		t.Fatalf("initiated single = %+v response=%+v", singleUpload, initResp.Msg)
	}
	if !singleUpload.GetExpiresAt().AsTime().Equal(now.Add(2*time.Hour)) ||
		!singleUpload.GetCreatedAt().AsTime().Equal(now) {
		t.Fatalf("single timestamps = %+v", singleUpload)
	}
	if err := memory.PutObject(
		ctx, singlePath, strings.NewReader("hello"),
		storage.PutOptions{ContentType: "text/plain"},
	); err != nil {
		t.Fatalf("simulate single upload: %v", err)
	}
	metadata, err := structpb.NewStruct(map[string]any{"mimeType": "text/plain"})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	completeReq := &knowledgev1.CompleteUploadRequest{
		Id:              singleUpload.GetId(),
		FileType:        "text/plain",
		Name:            "note.txt",
		Size:            int32Pointer(5),
		Url:             stringPointer(singlePath),
		FileHash:        stringPointer("upload-hash"),
		Source:          stringPointer("upload"),
		ClientId:        stringPointer("client-1"),
		Metadata:        metadata,
		Visibility:      uploadVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE),
		KnowledgeBaseId: stringPointer("kb_1"),
	}
	completeResp, err := server.client.CompleteUpload(ctx, connect.NewRequest(completeReq))
	if err != nil {
		t.Fatalf("CompleteUpload single: %v", err)
	}
	settled := completeResp.Msg.GetUpload()
	file := completeResp.Msg.GetFile()
	if settled.GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED ||
		settled.GetFileId() != file.GetId() ||
		settled.GetCompletedAt() == nil ||
		!settled.GetCompletedAt().AsTime().Equal(now) {
		t.Fatalf("settled upload = %+v", settled)
	}
	if file.GetId() == "" || file.GetUserId() != "alice" ||
		file.GetFileType() != "text/plain" || file.GetName() != "note.txt" ||
		file.GetSize() != 5 || file.GetUrl() != singlePath ||
		file.GetFileHash() != "upload-hash" || file.GetSource() != "upload" ||
		file.GetClientId() != "client-1" ||
		file.GetVisibility() != knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE {
		t.Fatalf("settled file = %+v", file)
	}
	if completeResp.Msg.GetAccessUrl() != "https://app.lobehub.com/f/"+file.GetId() {
		t.Fatalf("CompleteUpload access_url = %q", completeResp.Msg.GetAccessUrl())
	}

	fileGet, err := files.client.GetFile(ctx, connect.NewRequest(
		&knowledgev1.GetFileRequest{Id: file.GetId()},
	))
	if err != nil || fileGet.Msg.GetFile().GetId() != file.GetId() {
		t.Fatalf("FileService.GetFile settled upload = (%+v, %v)", fileGet, err)
	}
	accessResp, err := files.client.GetFileAccessURL(ctx, connect.NewRequest(
		&knowledgev1.GetFileAccessURLRequest{Id: file.GetId()},
	))
	if err != nil || accessResp.Msg.GetUrl() != completeResp.Msg.GetAccessUrl() {
		t.Fatalf("FileService.GetFileAccessURL = (%+v, %v)", accessResp, err)
	}
	if got := scalarCount(t, "file_uploads",
		"id::text = $1 AND status = 'settled' AND file_id = $2",
		singleUpload.GetId(), file.GetId()); got != 1 {
		t.Fatalf("settled file_uploads count = %d, want 1", got)
	}

	replayResp, err := server.client.CompleteUpload(ctx, connect.NewRequest(completeReq))
	if err != nil {
		t.Fatalf("CompleteUpload replay: %v", err)
	}
	if replayResp.Msg.GetFile().GetId() != file.GetId() ||
		replayResp.Msg.GetUpload().GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED {
		t.Fatalf("CompleteUpload replay = %+v", replayResp.Msg)
	}
	if got := scalarCount(t, "files", "url = $1", singlePath); got != 1 {
		t.Fatalf("file rows after Complete replay = %d, want 1", got)
	}
	if got := scalarCount(t, "knowledge_base_files", "file_id = $1", file.GetId()); got != 1 {
		t.Fatalf("KB link rows after Complete replay = %d, want 1", got)
	}
	gotUpload, err := server.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: singleUpload.GetId()},
	))
	if err != nil || gotUpload.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED {
		t.Fatalf("GetUpload settled = (%+v, %v)", gotUpload, err)
	}
	listed, err := server.client.ListUploads(ctx, connect.NewRequest(
		&knowledgev1.ListUploadsRequest{
			Statuses: []knowledgev1.UploadStatus{knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED},
		},
	))
	if err != nil || listed.Msg.GetTotal() != 1 ||
		len(listed.Msg.GetUploads()) != 1 ||
		listed.Msg.GetUploads()[0].GetId() != singleUpload.GetId() {
		t.Fatalf("ListUploads settled = (%+v, %v)", listed, err)
	}
	_, err = server.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: singleUpload.GetId()},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// Multipart upload: per-part presigning, server-side part validation and
	// completion.
	multipartPath := "files/alice/multi.bin"
	multiResp, err := server.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: multipartPath, Size: 10,
			Multipart: boolPointer(true), PartSize: int32Pointer(4),
			ContentType: stringPointer("application/octet-stream"),
		},
	))
	if err != nil {
		t.Fatalf("InitiateUpload multipart: %v", err)
	}
	multi := multiResp.Msg.GetUpload()
	if multi.GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE ||
		multiResp.Msg.GetMultipartUploadId() == "" ||
		multi.GetMultipartUploadId() != multiResp.Msg.GetMultipartUploadId() ||
		multiResp.Msg.GetPartSize() != 4 || multiResp.Msg.GetPartCount() != 3 {
		t.Fatalf("initiated multipart = %+v response=%+v", multi, multiResp.Msg)
	}
	part1, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(
		&knowledgev1.UpdateUploadPartRequest{
			Id: multi.GetId(), MultipartUploadId: multiResp.Msg.GetMultipartUploadId(),
			PartNumber: 1,
		},
	))
	if err != nil {
		t.Fatalf("UpdateUploadPart 1: %v", err)
	}
	if part1.Msg.GetContentLength() != 4 ||
		!strings.Contains(part1.Msg.GetUploadUrl(), "partNumber=1") ||
		!strings.Contains(part1.Msg.GetUploadUrl(), "uploadId=") ||
		part1.Msg.GetUpload().GetExpiresAt() == nil {
		t.Fatalf("UpdateUploadPart 1 = %+v", part1.Msg)
	}
	part3, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(
		&knowledgev1.UpdateUploadPartRequest{
			Id: multi.GetId(), MultipartUploadId: multiResp.Msg.GetMultipartUploadId(),
			PartNumber: 3,
		},
	))
	if err != nil || part3.Msg.GetContentLength() != 2 {
		t.Fatalf("UpdateUploadPart 3 = (%+v, %v)", part3, err)
	}
	_, err = server.client.UpdateUploadPart(ctx, connect.NewRequest(
		&knowledgev1.UpdateUploadPartRequest{
			Id: multi.GetId(), MultipartUploadId: multiResp.Msg.GetMultipartUploadId(),
			PartNumber: 4,
		},
	))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = server.client.UpdateUploadPart(ctx, connect.NewRequest(
		&knowledgev1.UpdateUploadPartRequest{
			Id: multi.GetId(), MultipartUploadId: "wrong-upload-id", PartNumber: 1,
		},
	))
	requireCode(t, err, connect.CodeAborted)

	for number, body := range map[int32]string{1: "abcd", 2: "efgh", 3: "ij"} {
		if _, err := memory.UploadPart(
			ctx, multipartPath, multiResp.Msg.GetMultipartUploadId(), number,
			strings.NewReader(body),
			storage.UploadPartOptions{ContentLength: int64(len(body))},
		); err != nil {
			t.Fatalf("simulate multipart part %d: %v", number, err)
		}
	}
	multipartComplete, err := server.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: multi.GetId(), FileType: "application/octet-stream",
			Name: "multi.bin", PartCount: int32Pointer(3),
		},
	))
	if err != nil {
		t.Fatalf("CompleteUpload multipart: %v", err)
	}
	if multipartComplete.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED ||
		multipartComplete.Msg.GetFile().GetSize() != 10 ||
		multipartComplete.Msg.GetFile().GetUrl() != multipartPath {
		t.Fatalf("multipart completion = %+v", multipartComplete.Msg)
	}
	multiInfo, err := memory.HeadObject(ctx, multipartPath)
	if err != nil || multiInfo.Size != 10 {
		t.Fatalf("completed multipart object = (%+v, %v)", multiInfo, err)
	}

	// A retry after S3 already completed the multipart object falls back to
	// HeadObject and still settles idempotently.
	precompletedPath := "files/alice/precompleted.bin"
	preResp, err := server.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: precompletedPath, Size: 4,
			Multipart: boolPointer(true), PartSize: int32Pointer(4),
		},
	))
	if err != nil {
		t.Fatalf("InitiateUpload precompleted: %v", err)
	}
	preUploadID := preResp.Msg.GetMultipartUploadId()
	if _, err := memory.UploadPart(
		ctx, precompletedPath, preUploadID, 1, strings.NewReader("done"),
		storage.UploadPartOptions{ContentLength: 4},
	); err != nil {
		t.Fatalf("precompleted UploadPart: %v", err)
	}
	preParts, err := memory.ListMultipartParts(ctx, precompletedPath, preUploadID)
	if err != nil {
		t.Fatalf("precompleted ListMultipartParts: %v", err)
	}
	if err := memory.CompleteMultipartUpload(
		ctx, precompletedPath, preUploadID, preParts,
	); err != nil {
		t.Fatalf("precompleted CompleteMultipartUpload: %v", err)
	}
	preComplete, err := server.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: preResp.Msg.GetUpload().GetId(), FileType: "application/octet-stream",
			Name: "precompleted.bin",
		},
	))
	if err != nil || preComplete.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED {
		t.Fatalf("CompleteUpload precompleted = (%+v, %v)", preComplete, err)
	}

	// Incomplete multipart completion fails and AbortUpload cleans it up.
	incompletePath := "files/alice/incomplete.bin"
	incompleteResp, err := server.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: incompletePath, Size: 8,
			Multipart: boolPointer(true), PartSize: int32Pointer(4),
		},
	))
	if err != nil {
		t.Fatalf("InitiateUpload incomplete: %v", err)
	}
	if _, err := memory.UploadPart(
		ctx, incompletePath, incompleteResp.Msg.GetMultipartUploadId(), 1,
		strings.NewReader("abcd"), storage.UploadPartOptions{ContentLength: 4},
	); err != nil {
		t.Fatalf("incomplete UploadPart: %v", err)
	}
	_, err = server.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: incompleteResp.Msg.GetUpload().GetId(), FileType: "application/octet-stream",
			Name: "incomplete.bin",
		},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
	aborted, err := server.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: incompleteResp.Msg.GetUpload().GetId()},
	))
	if err != nil || aborted.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_RELEASED {
		t.Fatalf("AbortUpload incomplete = (%+v, %v)", aborted, err)
	}
	if _, err := memory.ListMultipartParts(
		ctx, incompletePath, incompleteResp.Msg.GetMultipartUploadId(),
	); !errors.Is(err, storage.ErrMultipartUploadNotFound) {
		t.Fatalf("aborted multipart error = %v, want ErrMultipartUploadNotFound", err)
	}
}

type faultInjectingObjectStorage struct {
	*wiring.InMemoryObjectStorage
	failAbort bool
}

func (f *faultInjectingObjectStorage) AbortMultipartUpload(
	ctx context.Context,
	key string,
	uploadID string,
) error {
	if f.failAbort {
		return storage.ErrOperationFailed
	}
	return f.InMemoryObjectStorage.AbortMultipartUpload(ctx, key, uploadID)
}

func TestUploadServicePGErrorsRollbackExpiryAndScope(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")

	now := time.Date(2026, 9, 2, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := wiring.NewInMemoryObjectStorage()
	objectStorage := &faultInjectingObjectStorage{InMemoryObjectStorage: memory}
	proxyAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	handler := api.NewUploadServiceHandler(testDB,
		api.WithUploadServiceClock(clock),
		api.WithUploadServiceObjectStorage(objectStorage),
		api.WithUploadServiceURLAccessor(proxyAccessor),
	)
	alice := startUploadServer(t, handler, browserActor(t, "alice", ""))
	bob := startUploadServer(t, handler, browserActor(t, "bob", ""))
	aliceWS := startUploadServer(t, handler, browserActor(t, "alice", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Reservation conflicts: size mismatch, cross-user pathname, existing object.
	_, err = alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/c.txt", Size: 2},
	))
	if err != nil {
		t.Fatalf("Initiate conflict base: %v", err)
	}
	_, err = alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/c.txt", Size: 3},
	))
	requireCode(t, err, connect.CodeAborted)
	_, err = bob.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/c.txt", Size: 2},
	))
	requireCode(t, err, connect.CodeAborted)
	if err := memory.PutObject(
		ctx, "files/alice/occupied.txt", strings.NewReader("occupied"),
		storage.PutOptions{},
	); err != nil {
		t.Fatalf("seed occupied object: %v", err)
	}
	_, err = alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/occupied.txt", Size: 8},
	))
	requireCode(t, err, connect.CodeAborted)

	// Missing and mismatched objects are rejected without settling.
	missingResp, err := alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/missing.txt", Size: 3},
	))
	if err != nil {
		t.Fatalf("Initiate missing: %v", err)
	}
	_, err = alice.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: missingResp.Msg.GetUpload().GetId(), FileType: "text/plain", Name: "missing.txt",
		},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
	mismatchResp, err := alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/mismatch.txt", Size: 5},
	))
	if err != nil {
		t.Fatalf("Initiate mismatch: %v", err)
	}
	if err := memory.PutObject(
		ctx, "files/alice/mismatch.txt", strings.NewReader("abc"),
		storage.PutOptions{},
	); err != nil {
		t.Fatalf("seed mismatch object: %v", err)
	}
	_, err = alice.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: mismatchResp.Msg.GetUpload().GetId(), FileType: "text/plain", Name: "mismatch.txt",
		},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)

	// File metadata failure rolls the settlement transaction back; retry works.
	rollbackResp, err := alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/rollback.txt", Size: 4},
	))
	if err != nil {
		t.Fatalf("Initiate rollback: %v", err)
	}
	if err := memory.PutObject(
		ctx, "files/alice/rollback.txt", strings.NewReader("data"),
		storage.PutOptions{},
	); err != nil {
		t.Fatalf("seed rollback object: %v", err)
	}
	rollbackID := rollbackResp.Msg.GetUpload().GetId()
	_, err = alice.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: rollbackID, FileType: "text/plain", Name: "rollback.txt",
			KnowledgeBaseId: stringPointer("missing-kb"),
		},
	))
	requireCode(t, err, connect.CodeNotFound)
	afterRollback, err := alice.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: rollbackID},
	))
	if err != nil ||
		afterRollback.Msg.GetUpload().GetStatus() != knowledgev1.UploadStatus_UPLOAD_STATUS_ACTIVE {
		t.Fatalf("upload after rollback = (%+v, %v)", afterRollback, err)
	}
	if got := scalarCount(t, "files", "url = $1", "files/alice/rollback.txt"); got != 0 {
		t.Fatalf("rolled-back file rows = %d, want 0", got)
	}
	if _, err := alice.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: rollbackID, FileType: "text/plain", Name: "rollback.txt",
		},
	)); err != nil {
		t.Fatalf("CompleteUpload after rollback retry: %v", err)
	}

	// Expiry rejects mutations and AbortUpload marks an elapsed reservation expired.
	expireResp, err := alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/expired.txt", Size: 1},
	))
	if err != nil {
		t.Fatalf("Initiate expired: %v", err)
	}
	now = now.Add(3 * time.Hour)
	_, err = alice.client.CompleteUpload(ctx, connect.NewRequest(
		&knowledgev1.CompleteUploadRequest{
			Id: expireResp.Msg.GetUpload().GetId(), FileType: "text/plain", Name: "expired.txt",
		},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
	expiredAbort, err := alice.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: expireResp.Msg.GetUpload().GetId()},
	))
	if err != nil || expiredAbort.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_EXPIRED {
		t.Fatalf("Abort expired = (%+v, %v)", expiredAbort, err)
	}

	// Scope isolation: personal vs workspace and cross-user.
	workspaceResp, err := aliceWS.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/ws/secret.bin", Size: 2},
	))
	if err != nil {
		t.Fatalf("Initiate workspace: %v", err)
	}
	workspaceID := workspaceResp.Msg.GetUpload().GetId()
	if workspaceResp.Msg.GetUpload().GetWorkspaceId() != "ws_1" {
		t.Fatalf("workspace upload = %+v", workspaceResp.Msg.GetUpload())
	}
	if _, err := alice.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: workspaceID},
	)); err == nil {
		t.Fatal("personal alice read workspace upload")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: workspaceID},
	)); err == nil {
		t.Fatal("bob read alice workspace upload")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: workspaceID},
	)); err == nil {
		t.Fatal("bob aborted alice workspace upload")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	_, err = bob.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/ws/secret.bin", Size: 2},
	))
	requireCode(t, err, connect.CodeAborted)
	personalList, err := alice.client.ListUploads(ctx, connect.NewRequest(
		&knowledgev1.ListUploadsRequest{},
	))
	if err != nil {
		t.Fatalf("personal ListUploads: %v", err)
	}
	for _, item := range personalList.Msg.GetUploads() {
		if item.GetId() == workspaceID {
			t.Fatalf("workspace upload leaked into personal list: %+v", item)
		}
	}
	workspaceList, err := aliceWS.client.ListUploads(ctx, connect.NewRequest(
		&knowledgev1.ListUploadsRequest{PathnamePrefix: stringPointer("files/ws/")},
	))
	if err != nil || workspaceList.Msg.GetTotal() != 1 ||
		workspaceList.Msg.GetUploads()[0].GetId() != workspaceID {
		t.Fatalf("workspace ListUploads = (%+v, %v)", workspaceList, err)
	}

	// Cleanup failure leaves the row cleaning; retrying AbortUpload completes it.
	cleanupResp, err := alice.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: "files/alice/cleanup.bin", Size: 4,
			Multipart: boolPointer(true), PartSize: int32Pointer(4),
		},
	))
	if err != nil {
		t.Fatalf("Initiate cleanup: %v", err)
	}
	cleanupUploadID := cleanupResp.Msg.GetUpload().GetId()
	objectStorage.failAbort = true
	_, err = alice.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: cleanupUploadID},
	))
	requireCode(t, err, connect.CodeUnavailable)
	cleaning, err := alice.client.GetUpload(ctx, connect.NewRequest(
		&knowledgev1.GetUploadRequest{Id: cleanupUploadID},
	))
	if err != nil || cleaning.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_CLEANING {
		t.Fatalf("upload after failed cleanup = (%+v, %v)", cleaning, err)
	}
	objectStorage.failAbort = false
	released, err := alice.client.AbortUpload(ctx, connect.NewRequest(
		&knowledgev1.AbortUploadRequest{Id: cleanupUploadID},
	))
	if err != nil || released.Msg.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_RELEASED {
		t.Fatalf("AbortUpload cleanup retry = (%+v, %v)", released, err)
	}

	// Missing object storage fails closed for operations that need it.
	noStorage := api.NewUploadServiceHandler(testDB,
		api.WithUploadServiceClock(clock),
		api.WithUploadServiceObjectStorage(nil),
	)
	noStorageServer := startUploadServer(t, noStorage, browserActor(t, "alice", ""))
	_, err = noStorageServer.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{Pathname: "files/alice/no-storage.txt", Size: 1},
	))
	requireCode(t, err, connect.CodeFailedPrecondition)
}
