package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
)

type fileTestServer struct {
	client knowledgev1connect.FileServiceClient
}

func startFileServer(
	t *testing.T,
	handler *api.FileServiceHandler,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) fileTestServer {
	t.Helper()
	mux := http.NewServeMux()
	handler.Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	client := knowledgev1connect.NewFileServiceClient(newH2CClient(t), server.URL, opts...)
	return fileTestServer{client: client}
}

func resetFileServiceDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		fts_search_sync_outbox,
		custom_emojis,
		emoji_packs,
		file_uploads,
		async_tasks,
		unstructured_chunks,
		embeddings,
		document_chunks,
		file_chunks,
		chunks,
		agent_documents,
		knowledge_base_files,
		documents,
		files,
		global_files,
		knowledge_bases,
		agents,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func insertGlobalFileForService(t *testing.T, hashID, creator string) {
	t.Helper()
	execSQL(t, `INSERT INTO global_files (hash_id, file_type, size, url, creator)
		VALUES ($1, 'application/pdf', 123, 'files/global.pdf', $2)`, hashID, creator)
}

func fileVisibilityPointer(value knowledgev1.FileVisibility) *knowledgev1.FileVisibility {
	return &value
}

func scalarCount(t *testing.T, table, where string, args ...any) int {
	t.Helper()
	query := `SELECT count(*) FROM ` + table
	if where != "" {
		query += ` WHERE ` + where
	}
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func fileIDsFromResponse(files []*knowledgev1.File) []string {
	ids := make([]string, 0, len(files))
	for _, file := range files {
		ids = append(ids, file.GetId())
	}
	return ids
}

func fileMetadataMap(t *testing.T, file *knowledgev1.File) map[string]any {
	t.Helper()
	if file.GetMetadata() == nil {
		return nil
	}
	return file.GetMetadata().AsMap()
}

func TestFileServicePGLifecycle(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertKnowledgeBaseFixture(t, "kb1", "alice", "", "public", "", false)
	insertDocumentFixture(t, "doc_parent", "alice", "", "public", "", nil)
	insertGlobalFileForService(t, "hash1", "alice")

	now := time.Date(2026, 5, 6, 7, 8, 9, 123456000, time.UTC)
	clock := func() time.Time { return now }
	proxyAccessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled:     true,
		ProxyBaseURL: "https://app.lobehub.com/",
		Clock:        clock,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor proxy: %v", err)
	}
	handler := api.NewFileServiceHandler(testDB,
		api.WithFileServiceClock(clock),
		api.WithFileServiceURLAccessor(proxyAccessor),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	server := startFileServer(t, handler, browserActor(t, "alice", ""))

	metadata, err := structpb.NewStruct(map[string]any{
		"mimeType": "application/pdf",
		"nested":   map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	createResp, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType:        "application/pdf",
		Name:            "Report.pdf",
		Size:            1234,
		Url:             "files/report.pdf",
		FileHash:        stringPointer("hash1"),
		Source:          stringPointer("upload"),
		ParentId:        stringPointer("doc_parent"),
		ClientId:        stringPointer("client-1"),
		Metadata:        metadata,
		Visibility:      fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC),
		KnowledgeBaseId: stringPointer("kb1"),
	}))
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	created := createResp.Msg.GetFile()
	mainID := created.GetId()
	if !strings.HasPrefix(mainID, "file_") || len(mainID) != len("file_")+12 {
		t.Fatalf("created id = %q", mainID)
	}
	if created.GetUserId() != "alice" || created.GetWorkspaceId() != "" ||
		created.GetName() != "Report.pdf" || created.GetFileType() != "application/pdf" ||
		created.GetSize() != 1234 || created.GetUrl() != "files/report.pdf" {
		t.Fatalf("created file = %+v", created)
	}
	if created.GetFileHash() != "hash1" || created.GetSource() != "upload" ||
		created.GetParentId() != "doc_parent" || created.GetClientId() != "client-1" ||
		created.GetVisibility() != knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC {
		t.Fatalf("created optional fields = %+v", created)
	}
	if created.GetCreatedAt().AsTime() != now || created.GetUpdatedAt().AsTime() != now ||
		created.GetAccessedAt().AsTime() != now {
		t.Fatalf("created timestamps = %v/%v/%v, want %v",
			created.GetCreatedAt().AsTime(), created.GetUpdatedAt().AsTime(),
			created.GetAccessedAt().AsTime(), now)
	}
	meta := fileMetadataMap(t, created)
	if meta["mimeType"] != "application/pdf" {
		t.Fatalf("created metadata = %#v", meta)
	}
	nested, ok := meta["nested"].(map[string]any)
	if !ok || nested["k"] != "v" {
		t.Fatalf("created nested metadata = %#v", meta["nested"])
	}
	if count := scalarCount(t, "knowledge_base_files",
		"knowledge_base_id = 'kb1' AND file_id = $1", mainID); count != 1 {
		t.Fatalf("knowledge_base_files link count = %d, want 1", count)
	}

	getResp, err := server.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{Id: mainID}))
	if err != nil {
		t.Fatalf("GetFile: %v", err)
	}
	if getResp.Msg.GetFile().GetName() != "Report.pdf" {
		t.Fatalf("GetFile = %+v", getResp.Msg.GetFile())
	}
	if _, err := server.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{Id: "missing"})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Create additional files for list filters and sorting.
	createImage, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "image/png", Name: "Alpha Image.png", Size: 200,
		Url: "files/alpha.png", Source: stringPointer("chat-attachment"),
	}))
	if err != nil {
		t.Fatalf("CreateFile image: %v", err)
	}
	imageID := createImage.Msg.GetFile().GetId()
	if _, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "image/png", Name: "Hidden Evidence.png", Size: 50,
		Url: "files/hidden.png", Source: stringPointer("acceptance"),
	})); err != nil {
		t.Fatalf("CreateFile hidden: %v", err)
	}
	createPrivate, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "application/pdf", Name: "Beta.pdf", Size: 300,
		Url: "files/beta.pdf", Source: stringPointer("upload"),
		Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE),
	}))
	if err != nil {
		t.Fatalf("CreateFile private: %v", err)
	}
	privateID := createPrivate.Msg.GetFile().GetId()

	defaultList, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{}))
	if err != nil {
		t.Fatalf("ListFiles default: %v", err)
	}
	if defaultList.Msg.GetTotal() != 3 || len(defaultList.Msg.GetFiles()) != 3 {
		t.Fatalf("default list total=%d files=%v", defaultList.Msg.GetTotal(), fileIDsFromResponse(defaultList.Msg.GetFiles()))
	}
	visible := map[string]bool{}
	for _, id := range fileIDsFromResponse(defaultList.Msg.GetFiles()) {
		visible[id] = true
	}
	if !visible[mainID] || !visible[imageID] || !visible[privateID] {
		t.Fatalf("default list missing visible files: %v", visible)
	}
	for _, file := range defaultList.Msg.GetFiles() {
		if file.GetSource() == "acceptance" {
			t.Fatalf("hidden source leaked into default list: %+v", file)
		}
	}

	byType, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		FileType: stringPointer("image/png"),
	}))
	if err != nil || byType.Msg.GetTotal() != 1 ||
		byType.Msg.GetFiles()[0].GetId() != imageID {
		t.Fatalf("ListFiles file_type = (%+v, %v)", byType, err)
	}
	byKeyword, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		Keyword: "ALPHA",
	}))
	if err != nil || byKeyword.Msg.GetTotal() != 1 ||
		byKeyword.Msg.GetFiles()[0].GetName() != "Alpha Image.png" {
		t.Fatalf("ListFiles keyword = (%+v, %v)", byKeyword, err)
	}
	byVisibility, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE),
	}))
	if err != nil || byVisibility.Msg.GetTotal() != 1 ||
		byVisibility.Msg.GetFiles()[0].GetId() != privateID {
		t.Fatalf("ListFiles visibility = (%+v, %v)", byVisibility, err)
	}
	roots, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		ParentId: stringPointer(""),
	}))
	if err != nil || roots.Msg.GetTotal() != 2 {
		t.Fatalf("ListFiles roots = (%+v, %v)", roots, err)
	}
	for _, id := range fileIDsFromResponse(roots.Msg.GetFiles()) {
		if id == mainID {
			t.Fatalf("root filter returned child file %q", id)
		}
	}
	children, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		ParentId: stringPointer("doc_parent"),
	}))
	if err != nil || children.Msg.GetTotal() != 1 ||
		children.Msg.GetFiles()[0].GetId() != mainID {
		t.Fatalf("ListFiles children = (%+v, %v)", children, err)
	}
	pageOne, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		Sorter: "name", SortType: "asc", Limit: int32Pointer(1),
	}))
	if err != nil || pageOne.Msg.GetTotal() != 3 ||
		pageOne.Msg.GetFiles()[0].GetName() != "Alpha Image.png" {
		t.Fatalf("ListFiles page 1 = (%+v, %v)", pageOne, err)
	}
	pageTwo, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
		Sorter: "name", SortType: "asc", Limit: int32Pointer(1), Offset: int32Pointer(1),
	}))
	if err != nil || pageTwo.Msg.GetTotal() != 3 ||
		pageTwo.Msg.GetFiles()[0].GetName() != "Beta.pdf" {
		t.Fatalf("ListFiles page 2 = (%+v, %v)", pageTwo, err)
	}
	for _, tc := range []struct {
		name   string
		params *knowledgev1.ListFilesRequest
	}{
		{"zero limit", &knowledgev1.ListFilesRequest{Limit: int32Pointer(0)}},
		{"oversize limit", &knowledgev1.ListFilesRequest{Limit: int32Pointer(101)}},
		{"negative offset", &knowledgev1.ListFilesRequest{Offset: int32Pointer(-1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := server.client.ListFiles(ctx, connect.NewRequest(tc.params))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}

	// Update metadata and advance the injected clock.
	now = now.Add(time.Minute)
	updatedMetadata, err := structpb.NewStruct(map[string]any{
		"mimeType": "text/plain",
		"tags":     []any{"a", "b"},
	})
	if err != nil {
		t.Fatalf("structpb.NewStruct updated: %v", err)
	}
	updateResp, err := server.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: mainID,
		Value: &knowledgev1.UpdateFileValue{
			Name:       stringPointer("Renamed.pdf"),
			Size:       int32Pointer(2048),
			Metadata:   updatedMetadata,
			Source:     stringPointer(""),
			ParentId:   stringPointer(""),
			Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	updated := updateResp.Msg.GetFile()
	if updated.GetName() != "Renamed.pdf" || updated.GetSize() != 2048 ||
		updated.GetSource() != "" || updated.GetParentId() != "" ||
		updated.GetVisibility() != knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE ||
		updated.GetClientId() != "client-1" || updated.GetFileHash() != "hash1" {
		t.Fatalf("updated file = %+v", updated)
	}
	if !updated.GetUpdatedAt().AsTime().Equal(now) ||
		!updated.GetCreatedAt().AsTime().Equal(now.Add(-time.Minute)) {
		t.Fatalf("updated timestamps = %v/%v", updated.GetCreatedAt().AsTime(), updated.GetUpdatedAt().AsTime())
	}
	if got := fileMetadataMap(t, updated)["mimeType"]; got != "text/plain" {
		t.Fatalf("updated metadata = %#v", updated.GetMetadata())
	}
	if _, err := server.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: "missing", Value: &knowledgev1.UpdateFileValue{Name: stringPointer("x")},
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Access URL in production/proxy mode.
	urlResp, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(&knowledgev1.GetFileAccessURLRequest{
		Id: mainID,
	}))
	if err != nil || urlResp.Msg.GetUrl() != "https://app.lobehub.com/f/"+mainID {
		t.Fatalf("GetFileAccessURL proxy = (%q, %v)", urlResp.Msg.GetUrl(), err)
	}

	// Soft delete keeps row + KB link and hides it from reads.
	softResp, err := server.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{
		Id: mainID, Mode: knowledgev1.FileDeleteMode_FILE_DELETE_MODE_SOFT,
	}))
	if err != nil || softResp.Msg.GetDeleted() != 1 {
		t.Fatalf("soft DeleteFile = (%+v, %v)", softResp, err)
	}
	if count := scalarCount(t, "files", "id = $1", mainID); count != 1 {
		t.Fatalf("soft-deleted row count = %d, want 1", count)
	}
	if count := scalarCount(t, "knowledge_base_files", "file_id = $1", mainID); count != 1 {
		t.Fatalf("soft delete removed KB link")
	}
	if _, err := server.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{Id: mainID})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Restore then hard-delete: baseline cascades KB link and global file.
	execSQL(t, `UPDATE files SET is_deleted = NULL, deleted_at = NULL WHERE id = $1`, mainID)
	hardResp, err := server.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{Id: mainID}))
	if err != nil {
		t.Fatalf("hard DeleteFile: %v", err)
	}
	if hardResp.Msg.GetDeleted() != 1 || hardResp.Msg.GetGlobalFilesDeleted() != 1 ||
		len(hardResp.Msg.GetReleasedObjects()) != 1 ||
		hardResp.Msg.GetReleasedObjects()[0].GetFileId() != mainID ||
		hardResp.Msg.GetReleasedObjects()[0].GetUrl() != "files/report.pdf" {
		t.Fatalf("hard DeleteFile response = %+v", hardResp.Msg)
	}
	if count := scalarCount(t, "files", "id = $1", mainID); count != 0 {
		t.Fatalf("hard-deleted file still present")
	}
	if count := scalarCount(t, "knowledge_base_files", "file_id = $1", mainID); count != 0 {
		t.Fatalf("hard delete did not cascade knowledge_base_files")
	}
	if count := scalarCount(t, "global_files", "hash_id = 'hash1'"); count != 0 {
		t.Fatalf("hard delete did not reclaim global_files")
	}
	if _, err := server.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{Id: mainID})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Batch delete pre-checks accessibility and supports soft/hard modes.
	if _, err := server.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
		Ids: []string{privateID, "missing"},
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if count := scalarCount(t, "files", "id = $1", privateID); count != 1 {
		t.Fatalf("failed batch deleted an accessible file")
	}
	batchResp, err := server.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
		Ids: []string{privateID, imageID, privateID, imageID},
	}))
	if err != nil || batchResp.Msg.GetDeleted() != 2 {
		t.Fatalf("batch hard DeleteFiles = (%+v, %v)", batchResp, err)
	}
	if count := scalarCount(t, "files", "id IN ($1, $2)", privateID, imageID); count != 0 {
		t.Fatalf("batch hard delete left visible rows")
	}
}

func TestFileServicePGConstraintsAndWorkspaceScope(t *testing.T) {
	resetFileServiceDB(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")
	insertGlobalFileForService(t, "hash1", "alice")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled: true, ProxyBaseURL: "https://app.lobehub.com",
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	newHandler := func() *api.FileServiceHandler {
		return api.NewFileServiceHandler(testDB, api.WithFileServiceURLAccessor(accessor))
	}
	alicePersonal := startFileServer(t, newHandler(), browserActor(t, "alice", ""))
	aliceWS1 := startFileServer(t, newHandler(), browserActor(t, "alice", "ws_1"))
	bobWS1 := startFileServer(t, newHandler(), browserActor(t, "bob", "ws_1"))
	carolWS2 := startFileServer(t, newHandler(), browserActor(t, "carol", "ws_2"))

	// Validation/reference/unique constraints.
	if _, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "text/plain", Name: "x.txt", Size: -1, Url: "files/x.txt",
	})); err != nil {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if _, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "text/plain", Name: "x.txt", Size: 1, Url: "files/x.txt",
		FileHash: stringPointer("missing_hash"),
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("file_bad_kb"), FileType: "text/plain", Name: "x.txt", Size: 1,
		Url: "files/x.txt", KnowledgeBaseId: stringPointer("kb_missing"),
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if count := scalarCount(t, "files", "id = 'file_bad_kb'"); count != 0 {
		t.Fatalf("failed KB link insert left file row")
	}
	dupResp, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("file_dup"), FileType: "text/plain", Name: "dup.txt", Size: 1,
		Url: "files/dup.txt", ClientId: stringPointer("client-dup"),
	}))
	if err != nil {
		t.Fatalf("CreateFile dup seed: %v", err)
	}
	if dupResp.Msg.GetFile().GetId() != "file_dup" {
		t.Fatalf("explicit id = %q", dupResp.Msg.GetFile().GetId())
	}
	if _, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("file_dup"), FileType: "text/plain", Name: "dup2.txt", Size: 1,
		Url: "files/dup2.txt",
	})); err != nil {
		requireCode(t, err, connect.CodeAlreadyExists)
	}
	if _, err := alicePersonal.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		FileType: "text/plain", Name: "dup3.txt", Size: 1, Url: "files/dup3.txt",
		ClientId: stringPointer("client-dup"),
	})); err != nil {
		requireCode(t, err, connect.CodeAlreadyExists)
	}

	// Workspace visibility + cross-workspace isolation.
	alicePublicResp, err := aliceWS1.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("ws_alice_public"), FileType: "application/pdf", Name: "Public.pdf",
		Size: 10, Url: "files/public.pdf",
		Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC),
	}))
	if err != nil {
		t.Fatalf("create workspace public: %v", err)
	}
	if alicePublicResp.Msg.GetFile().GetWorkspaceId() != "ws_1" {
		t.Fatalf("workspace file = %+v", alicePublicResp.Msg.GetFile())
	}
	if _, err := aliceWS1.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("ws_alice_private"), FileType: "application/pdf", Name: "Private.pdf",
		Size: 20, Url: "files/private.pdf",
		Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PRIVATE),
	})); err != nil {
		t.Fatalf("create workspace private: %v", err)
	}
	if _, err := bobWS1.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
		Id: stringPointer("ws_bob_public"), FileType: "application/pdf", Name: "Bob.pdf",
		Size: 30, Url: "files/bob.pdf",
		Visibility: fileVisibilityPointer(knowledgev1.FileVisibility_FILE_VISIBILITY_PUBLIC),
	})); err != nil {
		t.Fatalf("create bob workspace public: %v", err)
	}

	if _, err := bobWS1.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{
		Id: "ws_alice_public",
	})); err != nil {
		t.Fatalf("bob GetFile public: %v", err)
	}
	if _, err := bobWS1.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{
		Id: "ws_alice_private",
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := carolWS2.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{
		Id: "ws_alice_public",
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alicePersonal.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{
		Id: "ws_alice_public",
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	bobList, err := bobWS1.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 2 {
		t.Fatalf("bob workspace list = (%+v, %v), want 2", bobList, err)
	}
	for _, id := range fileIDsFromResponse(bobList.Msg.GetFiles()) {
		if id == "ws_alice_private" {
			t.Fatalf("bob list leaked alice private file")
		}
	}
	carolList, err := carolWS2.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{}))
	if err != nil || carolList.Msg.GetTotal() != 0 {
		t.Fatalf("carol workspace list = (%+v, %v), want empty", carolList, err)
	}

	// A workspace member can patch a visible public file but not a hidden one.
	renameResp, err := bobWS1.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: "ws_alice_public", Value: &knowledgev1.UpdateFileValue{Name: stringPointer("Renamed by bob.pdf")},
	}))
	if err != nil || renameResp.Msg.GetFile().GetName() != "Renamed by bob.pdf" {
		t.Fatalf("bob UpdateFile public = (%+v, %v)", renameResp, err)
	}
	if _, err := bobWS1.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: "ws_alice_private", Value: &knowledgev1.UpdateFileValue{Name: stringPointer("x")},
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Batch precheck requires every id to be visible.
	if _, err := bobWS1.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
		Ids: []string{"ws_alice_public", "ws_alice_private"},
	})); err != nil {
		requireCode(t, err, connect.CodeNotFound)
	}
	if count := scalarCount(t, "files", "id = 'ws_alice_public'"); count != 1 {
		t.Fatalf("failed batch deleted public file")
	}

	// RestrictToCreator leaves another member's public row intact.
	deleteRestricted, err := bobWS1.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
		Ids: []string{"ws_alice_public", "ws_bob_public"}, RestrictToCreator: true,
	}))
	if err != nil || deleteRestricted.Msg.GetDeleted() != 1 {
		t.Fatalf("restricted DeleteFiles = (%+v, %v), want 1", deleteRestricted, err)
	}
	if count := scalarCount(t, "files", "id = 'ws_alice_public'"); count != 1 {
		t.Fatalf("restricted delete removed alice's public file")
	}
	if count := scalarCount(t, "files", "id = 'ws_bob_public'"); count != 0 {
		t.Fatalf("restricted delete kept bob's public file")
	}

	// Non-restricted workspace delete can remove another member's visible row.
	deletePublic, err := bobWS1.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{
		Id: "ws_alice_public",
	}))
	if err != nil || deletePublic.Msg.GetDeleted() != 1 {
		t.Fatalf("bob DeleteFile public = (%+v, %v)", deletePublic, err)
	}
	if count := scalarCount(t, "files", "id = 'ws_alice_private'"); count != 1 {
		t.Fatalf("private row should remain")
	}
}

func TestFileServicePGAccessURLModes(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_a', 'alice', 'text/plain', 'a.txt', 3, 'files/a.txt'),
		       ('file_b', 'alice', 'text/plain', 'b.txt', 4, 'https://app.lobehub.com/f/file_a')`)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	actor := browserActor(t, "alice", "")
	signingTime := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	cfg := storage.Config{
		AccessKeyID:        "AKIAFILEACCESS",
		SecretAccessKey:    "file-access-secret-value",
		Endpoint:           "https://s3.example.com",
		Bucket:             "bucket",
		Region:             "us-east-1",
		ForcePathStyle:     true,
		PreviewURLExpireIn: time.Hour,
	}

	t.Run("signed success and resolved proxy key", func(t *testing.T) {
		accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Storage:     cfg,
			Dev:         true,
			Clock:       func() time.Time { return signingTime },
			KeyResolver: wiring.NewSQLFileStorageKeyResolver(testDB),
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor signed: %v", err)
		}
		server := startFileServer(t, api.NewFileServiceHandler(testDB,
			api.WithFileServiceURLAccessor(accessor),
		), actor)
		resp, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "file_a"},
		))
		if err != nil {
			t.Fatalf("signed GetFileAccessURL: %v", err)
		}
		signed := resp.Msg.GetUrl()
		parsed, err := url.Parse(signed)
		if err != nil {
			t.Fatalf("parse signed URL: %v", err)
		}
		if parsed.Path != "/bucket/files/a.txt" ||
			parsed.Query().Get("X-Amz-Date") != "20260607T080910Z" ||
			parsed.Query().Get("X-Amz-Signature") == "" ||
			strings.Contains(signed, cfg.SecretAccessKey) {
			t.Fatalf("signed URL = %s (query=%v)", signed, parsed.Query())
		}

		resolvedResp, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "file_b"},
		))
		if err != nil {
			t.Fatalf("resolved proxy GetFileAccessURL: %v", err)
		}
		resolvedParsed, err := url.Parse(resolvedResp.Msg.GetUrl())
		if err != nil || resolvedParsed.Path != "/bucket/files/a.txt" {
			t.Fatalf("resolved proxy URL = (%q, %v)", resolvedResp.Msg.GetUrl(), err)
		}
	})

	t.Run("proxy mode", func(t *testing.T) {
		accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Storage:      cfg,
			Dev:          false,
			ProxyBaseURL: "https://app.lobehub.com",
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor proxy: %v", err)
		}
		server := startFileServer(t, api.NewFileServiceHandler(testDB,
			api.WithFileServiceURLAccessor(accessor),
		), actor)
		resp, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "file_a"},
		))
		if err != nil || resp.Msg.GetUrl() != "https://app.lobehub.com/f/file_a" {
			t.Fatalf("proxy GetFileAccessURL = (%q, %v)", resp.Msg.GetUrl(), err)
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		noCredsCfg := cfg
		noCredsCfg.AccessKeyID = ""
		noCredsCfg.SecretAccessKey = ""
		accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Storage: noCredsCfg,
			Dev:     true,
			Clock:   func() time.Time { return signingTime },
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor no creds: %v", err)
		}
		server := startFileServer(t, api.NewFileServiceHandler(testDB,
			api.WithFileServiceURLAccessor(accessor),
		), actor)
		_, err = server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "file_a"},
		))
		connectErr := requireCode(t, err, connect.CodeFailedPrecondition)
		if strings.Contains(connectErr.Message(), "secret") {
			t.Fatalf("missing-credential error leaked detail: %q", connectErr.Message())
		}
	})

	t.Run("disabled and missing file", func(t *testing.T) {
		accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
			Disabled: true, Dev: true,
		})
		if err != nil {
			t.Fatalf("NewS3FileURLAccessor disabled: %v", err)
		}
		server := startFileServer(t, api.NewFileServiceHandler(testDB,
			api.WithFileServiceURLAccessor(accessor),
		), actor)
		_, err = server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "file_a"},
		))
		requireCode(t, err, connect.CodeFailedPrecondition)
		_, err = server.client.GetFileAccessURL(ctx, connect.NewRequest(
			&knowledgev1.GetFileAccessURLRequest{Id: "missing"},
		))
		requireCode(t, err, connect.CodeNotFound)
	})
}

func TestFileServicePGDeletedFileAccessURL(t *testing.T) {
	resetFileServiceDB(t)
	insertUser(t, "alice")
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_internal', 'alice', 'custom/document', 'doc', 0, 'internal://doc')`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	accessor, err := wiring.NewS3FileURLAccessor(wiring.S3FileURLAccessorOptions{
		Disabled: true, Dev: true,
	})
	if err != nil {
		t.Fatalf("NewS3FileURLAccessor: %v", err)
	}
	server := startFileServer(t, api.NewFileServiceHandler(testDB,
		api.WithFileServiceURLAccessor(accessor),
	), browserActor(t, "alice", ""))
	resp, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(
		&knowledgev1.GetFileAccessURLRequest{Id: "file_internal"},
	))
	if err != nil {
		t.Fatalf("internal URL GetFileAccessURL: %v", err)
	}
	if resp.Msg.GetUrl() != "" {
		t.Fatalf("internal URL response = %q, want empty", resp.Msg.GetUrl())
	}
}

func int32Pointer(value int32) *int32 { return &value }
