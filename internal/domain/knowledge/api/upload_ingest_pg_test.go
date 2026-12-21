package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

type uploadIngestWorker struct {
	internalv1.UnimplementedWorkerServiceServer

	mu         sync.Mutex
	chunkCalls int
	parseCalls int
	chunkReq   *internalv1.ChunkDocumentRequest
	parseReq   *internalv1.ParseDocumentRequest
	chunkResp  *internalv1.ChunkDocumentResponse
	chunkErr   error
	parseResp  *internalv1.ParseDocumentResponse
	parseErr   error
	chunkHook  func(context.Context, *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error)
	parseHook  func(context.Context, *internalv1.ParseDocumentRequest) (*internalv1.ParseDocumentResponse, error)
}

func (w *uploadIngestWorker) ChunkDocument(
	ctx context.Context,
	req *internalv1.ChunkDocumentRequest,
) (*internalv1.ChunkDocumentResponse, error) {
	w.mu.Lock()
	w.chunkCalls++
	if req != nil {
		w.chunkReq = proto.Clone(req).(*internalv1.ChunkDocumentRequest)
	}
	hook, response, err := w.chunkHook, w.chunkResp, w.chunkErr
	w.mu.Unlock()
	if hook != nil {
		return hook(ctx, req)
	}
	return response, err
}

func (w *uploadIngestWorker) ParseDocument(
	ctx context.Context,
	req *internalv1.ParseDocumentRequest,
) (*internalv1.ParseDocumentResponse, error) {
	w.mu.Lock()
	w.parseCalls++
	if req != nil {
		w.parseReq = proto.Clone(req).(*internalv1.ParseDocumentRequest)
	}
	hook, response, err := w.parseHook, w.parseResp, w.parseErr
	w.mu.Unlock()
	if hook != nil {
		return hook(ctx, req)
	}
	return response, err
}

func (w *uploadIngestWorker) setChunk(
	response *internalv1.ChunkDocumentResponse,
	err error,
) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.chunkResp, w.chunkErr, w.chunkHook = response, err, nil
}

func (w *uploadIngestWorker) setChunkHook(
	hook func(context.Context, *internalv1.ChunkDocumentRequest) (*internalv1.ChunkDocumentResponse, error),
) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.chunkHook = hook
}

func (w *uploadIngestWorker) setParse(
	response *internalv1.ParseDocumentResponse,
	err error,
) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.parseResp, w.parseErr, w.parseHook = response, err, nil
}

func (w *uploadIngestWorker) calls() (chunkCalls, parseCalls int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chunkCalls, w.parseCalls
}

func (w *uploadIngestWorker) lastChunkRequest() *internalv1.ChunkDocumentRequest {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chunkReq
}

func startUploadIngestWorker(t *testing.T) (*uploadIngestWorker, *workerclient.Client) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	fake := &uploadIngestWorker{}
	server := grpc.NewServer()
	internalv1.RegisterWorkerServiceServer(server, fake)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		<-done
	})
	client, err := workerclient.New(workerclient.Config{Addr: listener.Addr().String()})
	if err != nil {
		t.Fatalf("workerclient.New: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Errorf("workerclient close: %v", closeErr)
		}
	})
	return fake, client
}

type uploadIngestHarness struct {
	server uploadTestServer
	ingest *wiring.KnowledgeIngestService
	memory *wiring.InMemoryObjectStorage
}

func newUploadIngestHarness(
	t *testing.T,
	client *workerclient.Client,
	contents map[string][]byte,
) *uploadIngestHarness {
	t.Helper()
	now := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := wiring.NewInMemoryObjectStorage()
	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
		Clock:        clock,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	ingest := wiring.NewKnowledgeIngestService(
		testDB,
		wiring.WithIngestWorkerClient(client),
		wiring.WithIngestDocumentParser(wiring.NewDocumentParseWorker(client)),
		wiring.WithIngestFileContentReader(wiring.FileContentReaderFunc(
			func(_ context.Context, file *store.FileRecord) ([]byte, error) {
				content, ok := contents[file.URL]
				if !ok {
					return nil, fmt.Errorf("missing object %q: %w", file.URL, storage.ErrObjectNotFound)
				}
				return append([]byte(nil), content...), nil
			},
		)),
		wiring.WithIngestClock(clock),
	)
	handler := api.NewUploadServiceHandler(
		testDB,
		api.WithUploadServiceClock(clock),
		api.WithUploadServiceObjectStorage(memory),
		api.WithUploadServiceURLAccessor(accessor),
		api.WithUploadServiceIngest(ingest),
	)
	return &uploadIngestHarness{
		server: startUploadServer(t, handler, browserActor(t, "alice", "")),
		ingest: ingest,
		memory: memory,
	}
}

func (h *uploadIngestHarness) initiateAndStage(
	t *testing.T,
	ctx context.Context,
	pathname string,
	content []byte,
	contentType string,
) (*knowledgev1.Upload, *knowledgev1.CompleteUploadRequest) {
	t.Helper()
	initResp, err := h.server.client.InitiateUpload(ctx, connect.NewRequest(
		&knowledgev1.InitiateUploadRequest{
			Pathname: pathname,
			Size:     int32(len(content)),
		},
	))
	if err != nil {
		t.Fatalf("InitiateUpload(%s): %v", pathname, err)
	}
	if err := h.memory.PutObject(
		ctx, pathname, bytes.NewReader(content), storage.PutOptions{ContentType: contentType},
	); err != nil {
		t.Fatalf("PutObject(%s): %v", pathname, err)
	}
	size := int32(len(content))
	return initResp.Msg.GetUpload(), &knowledgev1.CompleteUploadRequest{
		Id:       initResp.Msg.GetUpload().GetId(),
		FileType: contentType,
		Name:     pathname[strings.LastIndex(pathname, "/")+1:],
		Size:     &size,
		Url:      stringPointer(pathname),
	}
}

func (h *uploadIngestHarness) upload(
	t *testing.T,
	ctx context.Context,
	pathname string,
	name string,
	fileType string,
	content []byte,
) (*knowledgev1.Upload, *knowledgev1.CompleteUploadRequest, *knowledgev1.CompleteUploadResponse, error) {
	t.Helper()
	upload, req := h.initiateAndStage(t, ctx, pathname, content, fileType)
	req.Name = name
	resp, err := h.server.client.CompleteUpload(ctx, connect.NewRequest(req))
	if err != nil {
		return upload, req, nil, err
	}
	return upload, req, resp.Msg, nil
}

func ingestParseResponse() *internalv1.ParseDocumentResponse {
	return &internalv1.ParseDocumentResponse{
		Document: &internalv1.Document{
			Format: internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
			Blocks: []*internalv1.DocumentBlock{
				{Text: "# Guide"},
				{Text: "alpha chunk\nbeta chunk"},
			},
			Metadata: &internalv1.DocumentMetadata{
				Format:     internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
				BlockCount: 2,
				CharCount:  32,
				ByteCount:  32,
			},
		},
	}
}

func ingestChunkResponse() *internalv1.ChunkDocumentResponse {
	return &internalv1.ChunkDocumentResponse{
		Chunks: []*internalv1.DocumentChunk{
			{
				Index:       0,
				Text:        "alpha chunk",
				CharCount:   11,
				ByteCount:   11,
				HeadingPath: []string{"Guide", "Intro"},
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_PdfPage{
						PdfPage: &internalv1.PdfPageLocation{Page: 1},
					},
				},
			},
			{
				Index:     1,
				Text:      "beta chunk",
				CharCount: 10,
				ByteCount: 10,
				Location: &internalv1.DocumentLocation{
					Kind: &internalv1.DocumentLocation_PdfPage{
						PdfPage: &internalv1.PdfPageLocation{Page: 2},
					},
				},
			},
		},
		Metadata: &internalv1.ChunkMetadata{
			Format:         internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
			ChunkCount:     2,
			TotalCharCount: 21,
			TotalByteCount: 21,
		},
	}
}

type uploadIngestDocument struct {
	ID             string
	FileType       string
	SourceType     string
	Source         string
	Title          string
	Filename       string
	UserID         string
	WorkspaceID    string
	Content        string
	TotalCharCount int
	TotalLineCount int
	Metadata       map[string]any
}

func loadUploadIngestDocument(t *testing.T, fileID string) uploadIngestDocument {
	t.Helper()
	var (
		doc       uploadIngestDocument
		metadata  sql.NullString
		workspace sql.NullString
	)
	err := testDB.QueryRowContext(context.Background(), `
		SELECT id, file_type, source_type, source, title, filename, user_id,
		       workspace_id, COALESCE(content, ''), total_char_count,
		       total_line_count, metadata::text
		FROM documents
		WHERE file_id = $1`, fileID).Scan(
		&doc.ID,
		&doc.FileType,
		&doc.SourceType,
		&doc.Source,
		&doc.Title,
		&doc.Filename,
		&doc.UserID,
		&workspace,
		&doc.Content,
		&doc.TotalCharCount,
		&doc.TotalLineCount,
		&metadata,
	)
	if err != nil {
		t.Fatalf("load document for file %s: %v", fileID, err)
	}
	if workspace.Valid {
		doc.WorkspaceID = workspace.String
	}
	if metadata.Valid {
		if err := json.Unmarshal([]byte(metadata.String), &doc.Metadata); err != nil {
			t.Fatalf("decode document metadata: %v", err)
		}
	}
	return doc
}

type uploadIngestChunk struct {
	Text        string
	Index       int
	Type        string
	UserID      string
	WorkspaceID string
	Metadata    map[string]any
	PageIndex   *int
}

func loadUploadIngestChunks(t *testing.T, documentID string) []uploadIngestChunk {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `
		SELECT COALESCE(chunks.text, ''), COALESCE(chunks.index, 0),
		       COALESCE(chunks.type, ''), COALESCE(chunks.user_id, ''),
		       chunks.workspace_id, chunks.metadata::text, document_chunks.page_index
		FROM chunks
		INNER JOIN document_chunks ON document_chunks.chunk_id = chunks.id
		WHERE document_chunks.document_id = $1
		ORDER BY chunks.index ASC, chunks.id ASC`, documentID)
	if err != nil {
		t.Fatalf("query chunks: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var result []uploadIngestChunk
	for rows.Next() {
		var (
			chunk     uploadIngestChunk
			workspace sql.NullString
			metadata  sql.NullString
			pageIndex sql.NullInt64
		)
		if err := rows.Scan(
			&chunk.Text,
			&chunk.Index,
			&chunk.Type,
			&chunk.UserID,
			&workspace,
			&metadata,
			&pageIndex,
		); err != nil {
			t.Fatalf("scan chunk: %v", err)
		}
		if workspace.Valid {
			chunk.WorkspaceID = workspace.String
		}
		if metadata.Valid {
			if err := json.Unmarshal([]byte(metadata.String), &chunk.Metadata); err != nil {
				t.Fatalf("decode chunk metadata: %v", err)
			}
		}
		if pageIndex.Valid {
			value := int(pageIndex.Int64)
			chunk.PageIndex = &value
		}
		result = append(result, chunk)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read chunks: %v", err)
	}
	return result
}

type uploadIngestTask struct {
	ID          string
	Type        string
	Status      string
	ErrorRaw    string
	MetadataRaw string
}

func loadUploadIngestTasks(t *testing.T) []uploadIngestTask {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `
		SELECT id::text, COALESCE(type, ''), COALESCE(status, ''),
		       COALESCE(error::text, ''), COALESCE(metadata::text, '')
		FROM async_tasks
		ORDER BY created_at ASC, id ASC`)
	if err != nil {
		t.Fatalf("query async tasks: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var tasks []uploadIngestTask
	for rows.Next() {
		var task uploadIngestTask
		if err := rows.Scan(
			&task.ID, &task.Type, &task.Status, &task.ErrorRaw, &task.MetadataRaw,
		); err != nil {
			t.Fatalf("scan async task: %v", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read async tasks: %v", err)
	}
	return tasks
}

func uploadIngestTaskErrorName(t *testing.T, task uploadIngestTask) (string, string) {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal([]byte(task.ErrorRaw), &payload); err != nil {
		t.Fatalf("decode task error %q: %v", task.ErrorRaw, err)
	}
	name, _ := payload["name"].(string)
	body, _ := payload["body"].(map[string]any)
	detail, _ := body["detail"].(string)
	return name, detail
}

func loadUploadIngestFileTaskID(t *testing.T, fileID string) string {
	t.Helper()
	var taskID sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT chunk_task_id::text FROM files WHERE id = $1`, fileID,
	).Scan(&taskID); err != nil {
		t.Fatalf("load file chunk task id: %v", err)
	}
	if !taskID.Valid {
		return ""
	}
	return taskID.String
}

func waitForUploadIngestTaskError(
	t *testing.T,
	wantName string,
) uploadIngestTask {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tasks := loadUploadIngestTasks(t)
		if len(tasks) == 1 && tasks[0].Status == "error" {
			name, _ := uploadIngestTaskErrorName(t, tasks[0])
			if name == wantName {
				return tasks[0]
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for task error %q; tasks=%#v", wantName, tasks)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUploadCompleteIngestsDocumentAndChunksWithRealPG(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	fake, client := startUploadIngestWorker(t)

	pathname := "files/alice/guide.pdf"
	content := []byte("guide content")
	harness := newUploadIngestHarness(t, client, map[string][]byte{pathname: content})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fake.setParse(ingestParseResponse(), nil)
	processingObserved := make(chan string, 1)
	fake.setChunkHook(func(
		hookCtx context.Context,
		_ *internalv1.ChunkDocumentRequest,
	) (*internalv1.ChunkDocumentResponse, error) {
		var (
			status   string
			docCount int
			taskID   string
		)
		_ = testDB.QueryRowContext(hookCtx, `
			SELECT COALESCE((
				SELECT status FROM async_tasks ORDER BY created_at DESC, id DESC LIMIT 1
			), '')`).Scan(&status)
		_ = testDB.QueryRowContext(hookCtx, `SELECT count(*) FROM documents`).Scan(&docCount)
		_ = testDB.QueryRowContext(hookCtx, `
			SELECT COALESCE((
				SELECT chunk_task_id::text FROM files LIMIT 1
			), '')`).Scan(&taskID)
		processingObserved <- fmt.Sprintf("%s/%d/%t", status, docCount, taskID != "")
		return ingestChunkResponse(), nil
	})

	upload, completeReq, completeResp, err := harness.upload(
		t, ctx, pathname, "guide.pdf", "application/pdf", content,
	)
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	if upload.GetId() == "" || completeResp.GetUpload().GetStatus() !=
		knowledgev1.UploadStatus_UPLOAD_STATUS_SETTLED {
		t.Fatalf("complete upload = %+v", completeResp)
	}
	fileID := completeResp.GetFile().GetId()
	if fileID == "" {
		t.Fatal("complete upload returned empty file id")
	}

	select {
	case observed := <-processingObserved:
		if observed != "processing/1/true" {
			t.Fatalf("state during worker = %q, want processing/1/true", observed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chunk worker hook did not run")
	}

	doc := loadUploadIngestDocument(t, fileID)
	if doc.FileType != "custom/document" || doc.SourceType != "file" ||
		doc.Source != pathname || doc.Title != "guide" || doc.Filename != "guide" ||
		doc.UserID != "alice" || doc.WorkspaceID != "" {
		t.Fatalf("ingested document = %+v", doc)
	}
	wantContent := "# Guide\n\nalpha chunk\nbeta chunk"
	if doc.Content != wantContent ||
		doc.TotalCharCount != len(wantContent) ||
		doc.TotalLineCount != strings.Count(wantContent, "\n")+1 {
		t.Fatalf("document content/counts = %q (%d/%d), want %q",
			doc.Content, doc.TotalCharCount, doc.TotalLineCount, wantContent)
	}
	if doc.Metadata["format"] != "pdf" || doc.Metadata["blockCount"] != float64(2) {
		t.Fatalf("document metadata = %#v", doc.Metadata)
	}

	chunks := loadUploadIngestChunks(t, doc.ID)
	if len(chunks) != 2 {
		t.Fatalf("chunk rows = %d, want 2: %#v", len(chunks), chunks)
	}
	if chunks[0].Text != "alpha chunk" || chunks[0].Index != 0 ||
		chunks[0].Type != "DocumentChunk" || chunks[0].UserID != "alice" ||
		chunks[0].WorkspaceID != "" || chunks[0].PageIndex == nil ||
		*chunks[0].PageIndex != 1 {
		t.Fatalf("chunk[0] = %#v", chunks[0])
	}
	if chunks[1].Text != "beta chunk" || chunks[1].Index != 1 ||
		chunks[1].Type != "DocumentChunk" || chunks[1].PageIndex == nil ||
		*chunks[1].PageIndex != 2 {
		t.Fatalf("chunk[1] = %#v", chunks[1])
	}
	location, ok := chunks[0].Metadata["location"].(map[string]any)
	if !ok || location["type"] != "pdfPage" || location["page"] != float64(1) {
		t.Fatalf("chunk[0] location metadata = %#v", chunks[0].Metadata)
	}
	headingPath, ok := chunks[0].Metadata["headingPath"].([]any)
	if !ok || len(headingPath) != 2 || headingPath[0] != "Guide" || headingPath[1] != "Intro" {
		t.Fatalf("chunk[0] headingPath = %#v", chunks[0].Metadata["headingPath"])
	}

	tasks := loadUploadIngestTasks(t)
	if len(tasks) != 1 || tasks[0].Type != "chunk" || tasks[0].Status != "success" ||
		tasks[0].ErrorRaw != "" {
		t.Fatalf("async tasks after success = %#v", tasks)
	}
	if got := loadUploadIngestFileTaskID(t, fileID); got != tasks[0].ID {
		t.Fatalf("file chunk_task_id = %q, want %q", got, tasks[0].ID)
	}
	if chunkCalls, parseCalls := fake.calls(); chunkCalls != 1 || parseCalls != 1 {
		t.Fatalf("worker calls chunk=%d parse=%d, want 1/1", chunkCalls, parseCalls)
	}
	chunkReq := fake.lastChunkRequest()
	if chunkReq.GetFilename() != "guide.pdf" || string(chunkReq.GetContent()) != "guide content" {
		t.Fatalf("chunk request = %+v", chunkReq)
	}

	// Replaying CompleteUpload must neither create another document nor
	// schedule another ingest task/chunk write.
	if _, err := harness.server.client.CompleteUpload(
		ctx, connect.NewRequest(completeReq),
	); err != nil {
		t.Fatalf("CompleteUpload replay: %v", err)
	}
	if got := scalarCount(t, "documents", "file_id = $1", fileID); got != 1 {
		t.Fatalf("documents after replay = %d, want 1", got)
	}
	if got := scalarCount(t, "chunks", ""); got != 2 {
		t.Fatalf("chunks after replay = %d, want 2", got)
	}
	if got := scalarCount(t, "document_chunks", ""); got != 2 {
		t.Fatalf("document_chunks after replay = %d, want 2", got)
	}
	if got := scalarCount(t, "async_tasks", ""); got != 1 {
		t.Fatalf("async_tasks after replay = %d, want 1", got)
	}
	if chunkCalls, parseCalls := fake.calls(); chunkCalls != 1 || parseCalls != 1 {
		t.Fatalf("worker calls after replay chunk=%d parse=%d, want 1/1", chunkCalls, parseCalls)
	}

	// A forced retry reuses the document but replaces chunks atomically.
	retryResult, err := harness.ingest.RetryParseFileToChunks(
		ctx, app.Actor{UserID: "alice"}, fileID,
	)
	if err != nil {
		t.Fatalf("RetryParseFileToChunks: %v", err)
	}
	if retryResult.Document == nil || retryResult.Document.ID != doc.ID ||
		retryResult.TaskID == nil || retryResult.TaskStatus != app.AsyncTaskStatusSuccess {
		t.Fatalf("retry result = %+v", retryResult)
	}
	if got := scalarCount(t, "documents", "file_id = $1", fileID); got != 1 {
		t.Fatalf("documents after retry = %d, want 1", got)
	}
	if got := scalarCount(t, "chunks", ""); got != 2 {
		t.Fatalf("chunks after retry = %d, want 2", got)
	}
	if got := scalarCount(t, "document_chunks", ""); got != 2 {
		t.Fatalf("document_chunks after retry = %d, want 2", got)
	}
	if got := scalarCount(t, "async_tasks", ""); got != 2 {
		t.Fatalf("async_tasks after retry = %d, want 2", got)
	}
	if got := loadUploadIngestFileTaskID(t, fileID); got != *retryResult.TaskID {
		t.Fatalf("file chunk_task_id after retry = %q, want %q", got, *retryResult.TaskID)
	}
	if chunkCalls, parseCalls := fake.calls(); chunkCalls != 2 || parseCalls != 2 {
		t.Fatalf("worker calls after retry chunk=%d parse=%d, want 2/2", chunkCalls, parseCalls)
	}
}

func TestUploadCompleteIngestWorkerFailureAndNoChunks(t *testing.T) {
	t.Run("worker failure marks error and writes no chunks", func(t *testing.T) {
		resetFileServiceDB(t)
		insertUser(t, "alice")
		fake, client := startUploadIngestWorker(t)
		pathname := "files/alice/fail.pdf"
		harness := newUploadIngestHarness(
			t, client, map[string][]byte{pathname: []byte("fail content")},
		)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		fake.setParse(ingestParseResponse(), nil)
		fake.setChunkHook(func(
			context.Context,
			*internalv1.ChunkDocumentRequest,
		) (*internalv1.ChunkDocumentResponse, error) {
			return nil, status.Error(codes.Unavailable, "chunk worker down")
		})

		_, _, resp, err := harness.upload(
			t, ctx, pathname, "fail.pdf", "application/pdf", []byte("fail content"),
		)
		if err != nil {
			t.Fatalf("CompleteUpload: %v", err)
		}
		fileID := resp.GetFile().GetId()
		if got := scalarCount(t, "documents", "file_id = $1", fileID); got != 1 {
			t.Fatalf("documents after failure = %d, want 1", got)
		}
		if got := scalarCount(t, "chunks", ""); got != 0 {
			t.Fatalf("chunks after worker failure = %d, want 0", got)
		}
		if got := scalarCount(t, "document_chunks", ""); got != 0 {
			t.Fatalf("document_chunks after worker failure = %d, want 0", got)
		}
		tasks := loadUploadIngestTasks(t)
		if len(tasks) != 1 || tasks[0].Type != "chunk" || tasks[0].Status != "error" {
			t.Fatalf("tasks after failure = %#v", tasks)
		}
		name, detail := uploadIngestTaskErrorName(t, tasks[0])
		if name != string(app.AsyncTaskErrorTypeServerError) ||
			!strings.Contains(detail, "chunk worker down") {
			t.Fatalf("task error = (%q, %q)", name, detail)
		}
		if got := loadUploadIngestFileTaskID(t, fileID); got != tasks[0].ID {
			t.Fatalf("file chunk_task_id = %q, want %q", got, tasks[0].ID)
		}
	})

	t.Run("empty chunk result marks NoChunkError", func(t *testing.T) {
		resetFileServiceDB(t)
		insertUser(t, "alice")
		fake, client := startUploadIngestWorker(t)
		pathname := "files/alice/empty.pdf"
		harness := newUploadIngestHarness(
			t, client, map[string][]byte{pathname: []byte("empty content")},
		)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		fake.setParse(ingestParseResponse(), nil)
		fake.setChunk(&internalv1.ChunkDocumentResponse{}, nil)

		_, _, resp, err := harness.upload(
			t, ctx, pathname, "empty.pdf", "application/pdf", []byte("empty content"),
		)
		if err != nil {
			t.Fatalf("CompleteUpload: %v", err)
		}
		if got := scalarCount(t, "documents", "file_id = $1", resp.GetFile().GetId()); got != 1 {
			t.Fatalf("documents after empty chunk result = %d, want 1", got)
		}
		if got := scalarCount(t, "chunks", ""); got != 0 {
			t.Fatalf("chunks after empty chunk result = %d, want 0", got)
		}
		tasks := loadUploadIngestTasks(t)
		if len(tasks) != 1 || tasks[0].Status != "error" {
			t.Fatalf("tasks after empty chunk result = %#v", tasks)
		}
		name, detail := uploadIngestTaskErrorName(t, tasks[0])
		if name != string(app.AsyncTaskErrorTypeNoChunkError) ||
			detail != wiring.IngestNoChunkErrorMessage {
			t.Fatalf("task error = (%q, %q)", name, detail)
		}
	})
}

func TestUploadCompleteIngestCancellationAndUnsupportedFile(t *testing.T) {
	t.Run("cancel during worker aborts persistence and records TaskCancelled", func(t *testing.T) {
		resetFileServiceDB(t)
		insertUser(t, "alice")
		fake, client := startUploadIngestWorker(t)
		pathname := "files/alice/cancel.pdf"
		harness := newUploadIngestHarness(
			t, client, map[string][]byte{pathname: []byte("cancel content")},
		)
		_, completeReq := harness.initiateAndStage(
			t, context.Background(), pathname, []byte("cancel content"), "application/pdf",
		)
		fake.setParse(ingestParseResponse(), nil)
		started := make(chan struct{})
		fake.setChunkHook(func(
			hookCtx context.Context,
			_ *internalv1.ChunkDocumentRequest,
		) (*internalv1.ChunkDocumentResponse, error) {
			close(started)
			<-hookCtx.Done()
			return nil, status.FromContextError(hookCtx.Err()).Err()
		})

		callCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		errCh := make(chan error, 1)
		go func() {
			_, err := harness.server.client.CompleteUpload(
				callCtx, connect.NewRequest(completeReq),
			)
			errCh <- err
		}()
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("worker did not start")
		}
		cancel()
		var completeErr error
		select {
		case completeErr = <-errCh:
		case <-time.After(10 * time.Second):
			t.Fatal("CompleteUpload did not return after cancel")
		}
		requireCode(t, completeErr, connect.CodeCanceled)

		if got := scalarCount(t, "documents", ""); got != 1 {
			t.Fatalf("documents after cancel = %d, want 1", got)
		}
		if got := scalarCount(t, "chunks", ""); got != 0 {
			t.Fatalf("chunks after cancel = %d, want 0", got)
		}
		if got := scalarCount(t, "document_chunks", ""); got != 0 {
			t.Fatalf("document_chunks after cancel = %d, want 0", got)
		}
		task := waitForUploadIngestTaskError(
			t, string(app.AsyncTaskErrorTypeTaskCancelled),
		)
		name, detail := uploadIngestTaskErrorName(t, task)
		if name != string(app.AsyncTaskErrorTypeTaskCancelled) || detail == "" {
			t.Fatalf("task cancel error = (%q, %q)", name, detail)
		}
		var fileID string
		if err := testDB.QueryRowContext(context.Background(),
			`SELECT id FROM files LIMIT 1`).Scan(&fileID); err != nil {
			t.Fatalf("load file id: %v", err)
		}
		if got := loadUploadIngestFileTaskID(t, fileID); got != task.ID {
			t.Fatalf("file chunk_task_id after cancel = %q, want %q", got, task.ID)
		}

		canceledCtx, cancelNow := context.WithCancel(context.Background())
		cancelNow()
		if _, err := harness.ingest.IngestUploadedFile(
			canceledCtx,
			app.Actor{UserID: "alice"},
			fileID,
			wiring.IngestFileOptions{Retry: true},
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("pre-canceled ingest error = %v, want context canceled", err)
		}
		if got := scalarCount(t, "async_tasks", ""); got != 1 {
			t.Fatalf("async_tasks after pre-canceled ingest = %d, want 1", got)
		}
	})

	t.Run("unsupported file type is not ingested", func(t *testing.T) {
		resetFileServiceDB(t)
		insertUser(t, "alice")
		_, client := startUploadIngestWorker(t)
		pathname := "files/alice/raw.bin"
		harness := newUploadIngestHarness(
			t, client, map[string][]byte{pathname: []byte{0x01, 0x02}},
		)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, _, _, err := harness.upload(
			t, ctx, pathname, "raw.bin", "application/octet-stream", []byte{0x01, 0x02},
		)
		if err != nil {
			t.Fatalf("CompleteUpload unsupported file: %v", err)
		}
		if got := scalarCount(t, "documents", ""); got != 0 {
			t.Fatalf("documents for unsupported file = %d, want 0", got)
		}
		if got := scalarCount(t, "async_tasks", ""); got != 0 {
			t.Fatalf("async_tasks for unsupported file = %d, want 0", got)
		}
	})
}
