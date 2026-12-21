package api_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type memoryEditLease struct {
	expiresAt time.Time
	userID    string
	ownerID   string
}

// memoryEditLockStore is an in-memory DocumentEditLockStore fake matching the
// baseline Redis lease semantics (30s TTL, same-user takeover, fail-open hook).
type memoryEditLockStore struct {
	mu          sync.Mutex
	locks       map[string]memoryEditLease
	now         time.Time
	failAcquire bool
}

func newMemoryEditLockStore(now time.Time) *memoryEditLockStore {
	return &memoryEditLockStore{locks: map[string]memoryEditLease{}, now: now}
}

func (s *memoryEditLockStore) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now.Add(d)
}

func (s *memoryEditLockStore) key(resourceType, resourceID string) string {
	return resourceType + ":" + resourceID
}

func (s *memoryEditLockStore) AcquireEditLock(
	_ context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (app.DocumentLockResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failAcquire {
		return app.DocumentLockResult{}, errors.New("redis unavailable")
	}
	key := s.key(resourceType, resourceID)
	lease, ok := s.locks[key]
	if ok && !s.now.Before(lease.expiresAt) {
		delete(s.locks, key)
		ok = false
	}
	if !ok {
		expires := s.now.Add(30 * time.Second)
		s.locks[key] = memoryEditLease{expiresAt: expires, userID: userID, ownerID: ownerID}
		return app.DocumentLockResult{ExpiresAt: &expires, HolderID: userID, OwnerID: ownerID}, nil
	}
	if lease.userID == userID {
		expires := s.now.Add(30 * time.Second)
		s.locks[key] = memoryEditLease{expiresAt: expires, userID: userID, ownerID: ownerID}
		return app.DocumentLockResult{ExpiresAt: &expires, HolderID: userID, OwnerID: ownerID}, nil
	}
	expiry := lease.expiresAt
	return app.DocumentLockResult{
		ExpiresAt:     &expiry,
		HolderID:      lease.userID,
		LockedByOther: true,
		OwnerID:       lease.ownerID,
	}, nil
}

func (s *memoryEditLockStore) GetActiveEditLock(
	_ context.Context,
	resourceType string,
	resourceID string,
) (*app.ActiveEditLock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lease, ok := s.locks[s.key(resourceType, resourceID)]
	if !ok {
		return nil, nil
	}
	if !s.now.Before(lease.expiresAt) {
		delete(s.locks, s.key(resourceType, resourceID))
		return nil, nil
	}
	expiry := lease.expiresAt
	return &app.ActiveEditLock{ExpiresAt: &expiry, OwnerID: lease.ownerID, UserID: lease.userID}, nil
}

func (s *memoryEditLockStore) ReleaseEditLock(
	_ context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.key(resourceType, resourceID)
	lease, ok := s.locks[key]
	if !ok {
		return false, nil
	}
	if lease.userID != userID || (lease.ownerID != "" && lease.ownerID != ownerID) {
		return false, nil
	}
	delete(s.locks, key)
	return true, nil
}

func TestNewDocumentRPCActorValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	handler := api.NewKnowledgeBaseHandler(nil)
	public := knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC
	for _, actorCase := range []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{name: "missing actor", actor: nil},
		{name: "anonymous actor", actor: anonymousActor(t)},
	} {
		t.Run(actorCase.name, func(t *testing.T) {
			server := startServer(t, handler, actorCase.actor)
			calls := map[string]func() error{
				"ParseDocument": func() error {
					_, err := server.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{Id: "file_1"}))
					return err
				},
				"ParseFileContent": func() error {
					_, err := server.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_1"}))
					return err
				},
				"AcquireDocumentLock": func() error {
					_, err := server.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_1"}))
					return err
				},
				"GetDocumentLock": func() error {
					_, err := server.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{Id: "docs_1"}))
					return err
				},
				"ReleaseDocumentLock": func() error {
					_, err := server.client.ReleaseDocumentLock(ctx, connect.NewRequest(&knowledgev1.ReleaseDocumentLockRequest{Id: "docs_1"}))
					return err
				},
				"SetDocumentVisibility": func() error {
					_, err := server.client.SetDocumentVisibility(ctx, connect.NewRequest(&knowledgev1.SetDocumentVisibilityRequest{Id: "docs_1", Visibility: public}))
					return err
				},
				"PublishDocumentToWorkspace": func() error {
					_, err := server.client.PublishDocumentToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishDocumentToWorkspaceRequest{Id: "docs_1"}))
					return err
				},
				"TransferDocument": func() error {
					_, err := server.client.TransferDocument(ctx, connect.NewRequest(&knowledgev1.TransferDocumentRequest{DocumentId: "docs_1"}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
		})
	}
}

func insertParseTestFile(
	t *testing.T,
	id, userID, workspaceID, parentID, name, url string,
	size int,
	metadata any,
) {
	t.Helper()
	var ws, parent any
	if workspaceID != "" {
		ws = workspaceID
	}
	if parentID != "" {
		parent = parentID
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, workspace_id, visibility, file_type, name, size, url, metadata, parent_id)
		VALUES ($1, $2, $3, 'public', 'application/pdf', $4, $5, $6, $7::jsonb, $8)`,
		id, userID, ws, name, size, url, docJSONB(t, metadata), parent)
}

func TestDocumentParseRPCsWithFakeWorkerPG(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")
	writeInsertDoc(t, "parent_doc", "alice", "ws_1", "public", "custom/folder", "", "")

	fake, client := startUploadIngestWorker(t)
	contents := map[string][]byte{
		"files/guide.pdf":  []byte("guide bytes"),
		"files/notes.md":   []byte("# Notes body"),
		"files/empty.txt":  []byte{},
		"files/worker.txt": []byte("worker bytes"),
	}
	newParser := func(worker *uploadIngestWorker) *wiring.DocumentParseService {
		return wiring.NewDocumentParseService(
			testDB,
			wiring.WithDocumentParseContentParser(wiring.NewDocumentParseWorker(client)),
			wiring.WithDocumentParseFileContentReader(wiring.FileContentReaderFunc(
				func(_ context.Context, file *store.FileRecord) ([]byte, error) {
					content, ok := contents[file.URL]
					if !ok {
						if file.URL == "files/missing-object.txt" {
							return nil, storage.ErrObjectNotFound
						}
						return nil, fmt.Errorf("missing object %q", file.URL)
					}
					return append([]byte(nil), content...), nil
				},
			)),
		)
	}
	_ = newParser
	parseService := newParser(fake)
	handler := api.NewKnowledgeBaseHandler(
		testDB,
		api.WithKnowledgeBaseDocumentParseService(parseService),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))

	insertParseTestFile(t, "file_doc", "alice", "ws_1", "parent_doc", "Guide.PDF", "files/guide.pdf", 11, map[string]any{"title": "Doc Title"})
	insertParseTestFile(t, "file_md", "alice", "ws_1", "", "Notes.md", "files/notes.md", 13, nil)
	insertParseTestFile(t, "file_empty", "alice", "ws_1", "", "empty.txt", "files/empty.txt", 0, nil)
	insertParseTestFile(t, "file_missing", "alice", "ws_1", "", "missing.txt", "files/missing-object.txt", 3, nil)
	insertParseTestFile(t, "file_worker", "alice", "ws_1", "", "worker.txt", "files/worker.txt", 3, nil)
	insertParseTestFile(t, "file_big", "alice", "ws_1", "", "big.bin", "files/big.bin", int(core.MaxFileParseSize)+1, nil)
	insertParseTestFile(t, "file_restricted", "alice", "ws_1", "", "secret.pdf", "files/guide.pdf", 11, nil)
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_restricted', 'file_restricted', 'alice', 'ws_1')`)

	fake.setParse(&internalv1.ParseDocumentResponse{
		Document: &internalv1.Document{
			Format: internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
			Blocks: []*internalv1.DocumentBlock{
				{Text: "# Guide"},
				{Text: "alpha\nbeta"},
			},
			Metadata: &internalv1.DocumentMetadata{
				Format:     internalv1.DocumentFormat_DOCUMENT_FORMAT_PDF,
				BlockCount: 2,
				CharCount:  16,
				ByteCount:  16,
			},
		},
	}, nil)

	_, err := aliceWS.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)

	resp, err := aliceWS.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{Id: "file_doc"}))
	if err != nil {
		t.Fatalf("ParseDocument: %v", err)
	}
	doc := resp.Msg.GetDocument()
	wantContent := "# Guide\n\nalpha\nbeta"
	if doc.GetId() == "" || doc.GetFileId() != "file_doc" || doc.GetFileType() != "custom/document" ||
		doc.GetTitle() != "Doc Title" || doc.GetFilename() != "Doc Title" ||
		doc.GetParentId() != "parent_doc" || doc.GetSource() != "files/guide.pdf" ||
		doc.GetSourceType() != "file" || doc.GetUserId() != "alice" ||
		doc.GetWorkspaceId() != "ws_1" ||
		doc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC {
		t.Fatalf("parsed document = %+v", doc)
	}
	if doc.GetContent() != wantContent {
		t.Fatalf("parsed content = %q, want %q", doc.GetContent(), wantContent)
	}
	if doc.GetTotalCharCount() != int32(core.MeasureDocumentCharCount(&wantContent, nil)) ||
		doc.GetTotalLineCount() != 4 {
		t.Fatalf("counts = %d/%d", doc.GetTotalCharCount(), doc.GetTotalLineCount())
	}
	if got := doc.GetMetadata().AsMap()["format"]; got != "pdf" {
		t.Fatalf("metadata format = %#v", got)
	}
	firstID := doc.GetId()

	second, err := aliceWS.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{Id: "file_doc"}))
	if err != nil {
		t.Fatalf("second ParseDocument: %v", err)
	}
	if second.Msg.GetDocument().GetId() == firstID {
		t.Fatal("ParseDocument did not create a fresh document row")
	}
	if got := writeCount(t, `SELECT count(*) FROM documents WHERE file_id = 'file_doc'`); got != 2 {
		t.Fatalf("documents for file_doc = %d, want 2", got)
	}

	fake.setParse(&internalv1.ParseDocumentResponse{
		Document: &internalv1.Document{
			Format: internalv1.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN,
			Blocks: []*internalv1.DocumentBlock{{Text: "# Notes"}},
			Metadata: &internalv1.DocumentMetadata{
				Format:     internalv1.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN,
				BlockCount: 1,
				CharCount:  7,
				ByteCount:  7,
			},
		},
	}, nil)
	_, parseCallsBefore := fake.calls()
	fileResp, err := aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_md"}))
	if err != nil {
		t.Fatalf("ParseFileContent: %v", err)
	}
	fileDoc := fileResp.Msg.GetDocument()
	if fileDoc.GetTitle() != "Notes" || fileDoc.GetFilename() != "Notes" ||
		fileDoc.GetContent() != "# Notes" || fileDoc.GetFileId() != "file_md" ||
		fileDoc.GetSource() != "files/notes.md" || fileDoc.GetSourceType() != "file" {
		t.Fatalf("parse cache document = %+v", fileDoc)
	}
	_, parseCallsAfter := fake.calls()
	if parseCallsAfter != parseCallsBefore+1 {
		t.Fatalf("parse calls after first ParseFileContent = %d, want %d", parseCallsAfter, parseCallsBefore+1)
	}
	skip := true
	fileAgain, err := aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_md", SkipExist: &skip}))
	if err != nil || fileAgain.Msg.GetDocument().GetId() != fileDoc.GetId() {
		t.Fatalf("idempotent ParseFileContent = (%+v, %v)", fileAgain.Msg, err)
	}
	_, parseCallsFinal := fake.calls()
	if parseCallsFinal != parseCallsAfter {
		t.Fatalf("second ParseFileContent re-parsed file: calls=%d, want %d", parseCallsFinal, parseCallsAfter)
	}

	// Workspace member cannot parse restricted knowledge-base content.
	_, err = bobWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_restricted"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")
	_, err = bobWS.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{Id: "file_restricted"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")
	// Viewer lacks document:update.
	_, err = daveWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_md"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")

	// Missing file, empty content, missing object, oversized file.
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "missing_file"}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "File not found")
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_empty"}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "File content is empty")
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_missing"}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "File not found")
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_big"}))
	connectErr := requireCode(t, err, connect.CodeResourceExhausted)
	if connectErr.Message() != core.FileParseSizeLimitErrorMessage {
		t.Fatalf("oversized message = %q", connectErr.Message())
	}

	// Worker errors map to Connect codes without leaking provider text.
	fake.setParse(nil, status.Error(codes.Unavailable, "worker secret detail"))
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_worker"}))
	requireConnectMessage(t, err, connect.CodeUnavailable, "file parse service unavailable")
	fake.setParse(nil, status.Error(codes.InvalidArgument, "bad request detail"))
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_worker"}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "invalid file parse input")
	fake.setParse(nil, status.Error(codes.Internal, "internal detail"))
	_, err = aliceWS.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_worker"}))
	requireConnectMessage(t, err, connect.CodeInternal, "internal error")

	// Personal-scope parse uses the caller's scope.
	insertParseTestFile(t, "file_personal", "alice", "", "", "Personal.md", "files/notes.md", 13, nil)
	fake.setParse(&internalv1.ParseDocumentResponse{
		Document: &internalv1.Document{
			Format:   internalv1.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN,
			Blocks:   []*internalv1.DocumentBlock{{Text: "personal body"}},
			Metadata: &internalv1.DocumentMetadata{Format: internalv1.DocumentFormat_DOCUMENT_FORMAT_MARKDOWN, BlockCount: 1, CharCount: 13, ByteCount: 13},
		},
	}, nil)
	personalResp, personalErr := alicePersonal.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_personal"}))
	if personalErr != nil || personalResp.Msg.GetDocument().GetWorkspaceId() != "" ||
		personalResp.Msg.GetDocument().GetUserId() != "alice" {
		t.Fatalf("personal parse = (%v, %v)", personalResp, personalErr)
	}
}

func TestDocumentParseStripsPageWrappersAndKeepsPagesPG(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertParseTestFile(t, "file_pages_a", "alice", "", "", "Pages.pdf", "files/pages.pdf", 5, nil)
	insertParseTestFile(t, "file_pages_b", "alice", "", "", "Pages2.pdf", "files/pages.pdf", 5, nil)
	parser := wiring.DocumentContentParserFunc(func(_ context.Context, _ string, _ []byte) (core.ParsedFileDocument, error) {
		return core.ParsedFileDocument{
			Content:  "<page p=\"1\">one</page>\n\n<page p=\"2\">two</page>",
			Metadata: map[string]any{"format": "pdf"},
			Pages:    []any{map[string]any{"page": 1}, map[string]any{"page": 2}},
		}, nil
	})
	service := wiring.NewDocumentParseService(
		testDB,
		wiring.WithDocumentParseContentParser(parser),
		wiring.WithDocumentParseFileContentReader(wiring.FileContentReaderFunc(
			func(_ context.Context, _ *store.FileRecord) ([]byte, error) { return []byte("bytes"), nil },
		)),
	)
	handler := api.NewKnowledgeBaseHandler(testDB, api.WithKnowledgeBaseDocumentParseService(service))
	server := startServer(t, handler, browserActor(t, "alice", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	docResp, err := server.client.ParseDocument(ctx, connect.NewRequest(&knowledgev1.ParseDocumentRequest{Id: "file_pages_a"}))
	if err != nil {
		t.Fatalf("ParseDocument pages: %v", err)
	}
	if got := docResp.Msg.GetDocument().GetContent(); got != "one\n\ntwo" {
		t.Fatalf("ParseDocument stripped content = %q, want %q", got, "one\n\ntwo")
	}
	if docResp.Msg.GetDocument().GetPages() != nil {
		t.Fatalf("ParseDocument should not persist pages: %+v", docResp.Msg.GetDocument().GetPages())
	}
	fileResp, err := server.client.ParseFileContent(ctx, connect.NewRequest(&knowledgev1.ParseFileContentRequest{Id: "file_pages_b"}))
	if err != nil {
		t.Fatalf("ParseFileContent pages: %v", err)
	}
	if len(fileResp.Msg.GetDocument().GetPages().GetValues()) != 2 {
		t.Fatalf("ParseFileContent pages = %+v", fileResp.Msg.GetDocument().GetPages())
	}
}

func TestDocumentLockRPCsPG(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "dave", "eve"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")
	writeInsertDoc(t, "docs_public", "alice", "ws_1", "public", "custom/document", "", "")
	writeInsertDoc(t, "docs_private", "alice", "ws_1", "private", "custom/document", "", "")
	writeInsertDoc(t, "docs_personal", "alice", "", "private", "custom/document", "", "")
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	writeInsertDoc(t, "docs_restricted", "alice", "ws_1", "public", "custom/document", "", "kb_restricted")

	fixedNow := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	lockStore := newMemoryEditLockStore(fixedNow)
	handler := api.NewKnowledgeBaseHandler(testDB, api.WithKnowledgeBaseEditLockStore(lockStore))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))
	eveWS := startServer(t, handler, browserActor(t, "eve", "ws_1"))

	// Personal/private documents always report unlocked.
	for name, call := range map[string]func() (*knowledgev1.DocumentLock, error){
		"personal acquire": func() (*knowledgev1.DocumentLock, error) {
			resp, err := alicePersonal.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_personal"}))
			if err != nil {
				return nil, err
			}
			return resp.Msg.GetLock(), nil
		},
		"private acquire": func() (*knowledgev1.DocumentLock, error) {
			resp, err := aliceWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_private"}))
			if err != nil {
				return nil, err
			}
			return resp.Msg.GetLock(), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := call()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			lock := resp
			if lock == nil || lock.GetExpiresAt() != nil || lock.GetHolderId() != "" ||
				lock.GetOwnerId() != "" || lock.GetLockedByOther() {
				t.Fatalf("%s lock = %+v, want unlocked", name, lock)
			}
		})
	}

	acquire, err := aliceWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-a"),
	}))
	if err != nil {
		t.Fatalf("alice acquire: %v", err)
	}
	lock := acquire.Msg.GetLock()
	if lock.GetHolderId() != "alice" || lock.GetOwnerId() != "tab-a" || lock.GetLockedByOther() ||
		!lock.GetExpiresAt().AsTime().Equal(fixedNow.Add(30*time.Second)) {
		t.Fatalf("alice lock = %+v", lock)
	}
	// Heartbeat refresh keeps ownership and extends expiry.
	lockStore.advance(10 * time.Second)
	refresh, err := aliceWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-b"),
	}))
	if err != nil {
		t.Fatalf("alice refresh: %v", err)
	}
	if refresh.Msg.GetLock().GetOwnerId() != "tab-b" || refresh.Msg.GetLock().GetLockedByOther() ||
		!refresh.Msg.GetLock().GetExpiresAt().AsTime().Equal(fixedNow.Add(40*time.Second)) {
		t.Fatalf("alice refresh lock = %+v", refresh.Msg.GetLock())
	}

	// Another member cannot steal the lock and sees the current holder.
	bobAcquire, err := bobWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_public"}))
	if err != nil {
		t.Fatalf("bob acquire: %v", err)
	}
	if !bobAcquire.Msg.GetLock().GetLockedByOther() ||
		bobAcquire.Msg.GetLock().GetHolderId() != "alice" ||
		bobAcquire.Msg.GetLock().GetOwnerId() != "tab-b" {
		t.Fatalf("bob conflict lock = %+v", bobAcquire.Msg.GetLock())
	}
	bobGet, err := bobWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{Id: "docs_public"}))
	if err != nil || !bobGet.Msg.GetLock().GetLockedByOther() || bobGet.Msg.GetLock().GetHolderId() != "alice" {
		t.Fatalf("bob get lock = (%+v, %v)", bobGet.Msg, err)
	}
	aliceGetSameOwner, err := aliceWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-b"),
	}))
	if err != nil || aliceGetSameOwner.Msg.GetLock().GetLockedByOther() {
		t.Fatalf("alice get same owner = (%+v, %v)", aliceGetSameOwner.Msg, err)
	}
	aliceGetStaleOwner, err := aliceWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-old"),
	}))
	if err != nil || !aliceGetStaleOwner.Msg.GetLock().GetLockedByOther() {
		t.Fatalf("alice get stale owner = (%+v, %v)", aliceGetStaleOwner.Msg, err)
	}

	// Stale or foreign releasers do not delete the lease.
	if _, err := bobWS.client.ReleaseDocumentLock(ctx, connect.NewRequest(&knowledgev1.ReleaseDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-b"),
	})); err != nil {
		t.Fatalf("bob release: %v", err)
	}
	still, err := aliceWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{Id: "docs_public"}))
	if err != nil || still.Msg.GetLock().GetHolderId() != "alice" {
		t.Fatalf("bob release unlocked lease: (%+v, %v)", still.Msg, err)
	}
	if _, err := aliceWS.client.ReleaseDocumentLock(ctx, connect.NewRequest(&knowledgev1.ReleaseDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-wrong"),
	})); err != nil {
		t.Fatalf("alice wrong owner release: %v", err)
	}
	still, _ = aliceWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{Id: "docs_public"}))
	if still.Msg.GetLock().GetHolderId() != "alice" {
		t.Fatal("wrong-owner release deleted lease")
	}
	if _, err := aliceWS.client.ReleaseDocumentLock(ctx, connect.NewRequest(&knowledgev1.ReleaseDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-b"),
	})); err != nil {
		t.Fatalf("alice release: %v", err)
	}
	unlocked, err := aliceWS.client.GetDocumentLock(ctx, connect.NewRequest(&knowledgev1.GetDocumentLockRequest{Id: "docs_public"}))
	if err != nil || unlocked.Msg.GetLock().GetHolderId() != "" || unlocked.Msg.GetLock().GetLockedByOther() {
		t.Fatalf("after release get = (%+v, %v)", unlocked.Msg, err)
	}
	// Release is idempotent.
	if _, err := aliceWS.client.ReleaseDocumentLock(ctx, connect.NewRequest(&knowledgev1.ReleaseDocumentLockRequest{
		Id: "docs_public", OwnerId: stringPointer("tab-b"),
	})); err != nil {
		t.Fatalf("idempotent release: %v", err)
	}

	// Restricted KB and scoped-permission guards.
	_, err = bobWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_restricted"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this document")
	_, err = daveWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_public"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_, err = eveWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_public"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")

	// Redis failures downgrade to unlocked (fail-open).
	lockStore.failAcquire = true
	failed, err := aliceWS.client.AcquireDocumentLock(ctx, connect.NewRequest(&knowledgev1.AcquireDocumentLockRequest{Id: "docs_public"}))
	if err != nil || failed.Msg.GetLock().GetHolderId() != "" || failed.Msg.GetLock().GetLockedByOther() {
		t.Fatalf("fail-open acquire = (%+v, %v)", failed.Msg, err)
	}
}
