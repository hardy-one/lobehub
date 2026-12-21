package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func insertUpdateSyncFile(t *testing.T, id, ownerID, workspaceID, visibility, name string) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, workspace_id, visibility, file_type, name, size, url)
		VALUES ($1, $2, $3, $4, 'text/plain', $5, 5, 'files/' || $1)`,
		id, ownerID, ws, visibility, name)
}

func loadDocTitleParent(t *testing.T, id string) (string, string, time.Time) {
	t.Helper()
	var title, parent string
	var updated time.Time
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT COALESCE(title, ''), COALESCE(parent_id, ''), updated_at FROM documents WHERE id = $1`, id,
	).Scan(&title, &parent, &updated); err != nil {
		t.Fatalf("load document %s: %v", id, err)
	}
	return title, parent, updated
}

func TestFileUpdateSyncsMirrorDocumentsPG(t *testing.T) {
	resetDocumentOpsDB(t)
	for _, userID := range []string{"alice", "bob", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")

	insertUpdateSyncFile(t, "file_personal", "alice", "", "public", "old.txt")
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_mirror_a", UserID: "alice", Visibility: "public", FileID: "file_personal",
		FileType: "custom/document", Title: "old.txt", Filename: "old.txt",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_mirror_b", UserID: "alice", Visibility: "public", FileID: "file_personal",
		FileType: "custom/document", Title: "old.txt", Filename: "old.txt",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "parent_personal", UserID: "alice", Visibility: "public",
		FileType: "custom/folder", Title: "Parent", Slug: "parent-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "parent_by_id", UserID: "alice", Visibility: "public",
		FileType: "custom/folder", Title: "Parent by id",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "descendant_personal", UserID: "alice", Visibility: "public",
		FileType: "custom/document", Title: "Descendant", ParentID: "docs_mirror_a",
	})

	// Workspace fixtures: restricted KB file, restricted parent doc, public mirror.
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	insertUpdateSyncFile(t, "file_ws_restricted", "alice", "ws_1", "public", "restricted.txt")
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_restricted', 'file_ws_restricted', 'alice', 'ws_1')`)
	insertUpdateSyncFile(t, "file_ws_public", "alice", "ws_1", "public", "public.txt")
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws_mirror", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileID: "file_ws_public", FileType: "custom/document", Title: "public.txt", Filename: "public.txt",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_restricted_parent", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/folder", Title: "Restricted parent", KnowledgeBaseID: "kb_restricted",
	})

	handler := api.NewFileServiceHandler(testDB)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	alicePersonal := startFileServer(t, handler, browserActor(t, "alice", ""))
	aliceWS := startFileServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startFileServer(t, handler, browserActor(t, "bob", "ws_1"))
	daveWS := startFileServer(t, handler, browserActor(t, "dave", "ws_1"))

	beforeA, _, beforeAUpdated := loadDocTitleParent(t, "docs_mirror_a")
	if beforeA != "old.txt" {
		t.Fatalf("initial doc title = %q", beforeA)
	}
	_, _, beforeBUpdated := loadDocTitleParent(t, "docs_mirror_b")

	// Rename syncs title + filename on every mirror document and enqueues FTS.
	rename, err := alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{Name: stringPointer("renamed.txt")},
	}))
	if err != nil || rename.Msg.GetFile().GetName() != "renamed.txt" {
		t.Fatalf("rename = (%+v, %v)", rename.Msg, err)
	}
	for _, id := range []string{"docs_mirror_a", "docs_mirror_b"} {
		title, _, updated := loadDocTitleParent(t, id)
		if title != "renamed.txt" {
			t.Fatalf("mirror %s title = %q, want renamed.txt", id, title)
		}
		var filename string
		if err := testDB.QueryRowContext(ctx, `SELECT COALESCE(filename, '') FROM documents WHERE id = $1`, id).Scan(&filename); err != nil {
			t.Fatalf("load filename %s: %v", id, err)
		}
		if filename != "renamed.txt" {
			t.Fatalf("mirror %s filename = %q", id, filename)
		}
		if !updated.After(beforeAUpdated) && id == "docs_mirror_a" {
			t.Fatalf("mirror a updated_at did not advance: %v <= %v", updated, beforeAUpdated)
		}
		if !updated.After(beforeBUpdated) && id == "docs_mirror_b" {
			t.Fatalf("mirror b updated_at did not advance: %v <= %v", updated, beforeBUpdated)
		}
	}
	if count := scalarCount(t, "fts_search_sync_outbox", "entity = 'documents' AND document_id IN ('docs_mirror_a', 'docs_mirror_b')"); count != 2 {
		t.Fatalf("document FTS outbox rows = %d, want 2", count)
	}

	// Move by parent slug resolves to the document id.
	move, err := alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("parent-slug")},
	}))
	if err != nil || move.Msg.GetFile().GetParentId() != "parent_personal" {
		t.Fatalf("move by slug = (%+v, %v)", move.Msg, err)
	}
	if _, parent, _ := loadDocTitleParent(t, "docs_mirror_a"); parent != "parent_personal" {
		t.Fatalf("mirror parent after slug move = %q", parent)
	}
	// Move by direct id.
	if _, err := alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("parent_by_id")},
	})); err != nil {
		t.Fatalf("move by id: %v", err)
	}
	if _, parent, _ := loadDocTitleParent(t, "docs_mirror_b"); parent != "parent_by_id" {
		t.Fatalf("mirror parent after id move = %q", parent)
	}
	// Detach clears parent_id to NULL on both sides.
	detach, err := alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("")},
	}))
	if err != nil || detach.Msg.GetFile().GetParentId() != "" {
		t.Fatalf("detach = (%+v, %v)", detach.Msg, err)
	}
	if _, parent, _ := loadDocTitleParent(t, "docs_mirror_a"); parent != "" {
		t.Fatalf("mirror parent after detach = %q", parent)
	}

	// Metadata-only update does not touch mirror documents.
	_, _, docUpdatedBeforeMeta := loadDocTitleParent(t, "docs_mirror_a")
	meta, err := alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: "file_personal",
		Value: &knowledgev1.UpdateFileValue{
			Metadata: writeMustStruct(t, map[string]any{"k": "v"}),
		},
	}))
	if err != nil || meta.Msg.GetFile().GetMetadata().AsMap()["k"] != "v" {
		t.Fatalf("metadata-only update = (%+v, %v)", meta.Msg, err)
	}
	titleAfterMeta, _, docUpdatedAfterMeta := loadDocTitleParent(t, "docs_mirror_a")
	if titleAfterMeta != "renamed.txt" || !docUpdatedAfterMeta.Equal(docUpdatedBeforeMeta) {
		t.Fatalf("metadata-only update changed mirror doc: title=%q updated %v->%v",
			titleAfterMeta, docUpdatedBeforeMeta, docUpdatedAfterMeta)
	}

	// Missing parent and self/cycle parent guards.
	_, err = alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("missing_parent")},
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "Parent document not found")
	_, err = alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("docs_mirror_a")},
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "DOCUMENT_PARENT_SELF")
	_, err = alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_personal",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("descendant_personal")},
	}))
	requireConnectMessage(t, err, connect.CodeInvalidArgument, "DOCUMENT_PARENT_CYCLE")

	// Atomicity: a failing file row update rolls back the mirror document sync.
	_, err = alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id: "file_personal",
		Value: &knowledgev1.UpdateFileValue{
			Name:     stringPointer("rollback.txt"),
			FileHash: stringPointer("missing_hash"),
		},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if title, _, _ := loadDocTitleParent(t, "docs_mirror_a"); title != "renamed.txt" {
		t.Fatalf("failed update left mirror title mutated: %q", title)
	}
	if count := scalarCount(t, "files", "id = 'file_personal' AND name = 'renamed.txt'"); count != 1 {
		t.Fatal("failed update left file name mutated")
	}
	_, err = alicePersonal.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "missing_file",
		Value: &knowledgev1.UpdateFileValue{Name: stringPointer("x")},
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "file not found")

	// Workspace member rename updates another member's public mirror document.
	if _, err := bobWS.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_ws_public",
		Value: &knowledgev1.UpdateFileValue{Name: stringPointer("bob-renamed.txt")},
	})); err != nil {
		t.Fatalf("bob rename workspace public: %v", err)
	}
	if title, _, _ := loadDocTitleParent(t, "docs_ws_mirror"); title != "bob-renamed.txt" {
		t.Fatalf("workspace mirror title = %q", title)
	}

	// Restricted KB file and restricted parent doc are refused.
	_, err = bobWS.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_ws_restricted",
		Value: &knowledgev1.UpdateFileValue{Name: stringPointer("hijack")},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this file")
	_, err = bobWS.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_ws_public",
		Value: &knowledgev1.UpdateFileValue{ParentId: stringPointer("docs_restricted_parent")},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Only knowledge base managers can view this document")
	// Viewer lacks file:update.
	_, err = daveWS.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
		Id:    "file_ws_public",
		Value: &knowledgev1.UpdateFileValue{Name: stringPointer("viewer")},
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to perform this action")
	_ = aliceWS
}
