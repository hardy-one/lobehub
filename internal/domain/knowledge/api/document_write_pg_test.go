package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

const writeValidEditorJSON = `{"root":{"type":"root","children":[{"type":"paragraph","children":[{"type":"text","text":"x"}]}]}}`

func writeResetDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		resource_permissions, document_histories, work_versions, works,
		agent_operations, topics, agent_documents, knowledge_base_files,
		documents, files, knowledge_bases, agents, workspace_members,
		rbac_user_roles, rbac_role_permissions, rbac_roles, rbac_permissions,
		workspaces, users
		RESTART IDENTITY CASCADE`)
}

func writeInsertMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func writeInsertPermission(t *testing.T, workspaceID, resourceType, resourceID, accessLevel, userID, createdBy string) {
	t.Helper()
	var userArg, createdArg any
	if userID != "" {
		userArg = userID
	}
	if createdBy != "" {
		createdArg = createdBy
	}
	execSQL(t, `INSERT INTO resource_permissions
		(workspace_id, resource_type, resource_id, access_level, user_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		workspaceID, resourceType, resourceID, accessLevel, userArg, createdArg)
}

func writeCount(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("query count: %v\nquery: %s", err, query)
	}
	return count
}

func writeCountDocuments(t *testing.T) int {
	t.Helper()
	return writeCount(t, `SELECT count(*) FROM documents`)
}

func writeDocPermCount(t *testing.T, workspaceID, resourceID string) int {
	t.Helper()
	return writeCount(t, `SELECT count(*) FROM resource_permissions
		WHERE workspace_id = $1 AND resource_type = 'document' AND resource_id = $2`,
		workspaceID, resourceID)
}

type writeDocumentState struct {
	Title           sql.NullString
	Filename        sql.NullString
	Content         sql.NullString
	ParentID        sql.NullString
	KnowledgeBaseID sql.NullString
	Slug            sql.NullString
	FileType        string
	Visibility      string
	TotalCharCount  int
	TotalLineCount  int
	EditorData      []byte
	Metadata        []byte
	UpdatedAt       time.Time
}

func writeLoadDocument(t *testing.T, id string) *writeDocumentState {
	t.Helper()
	var state writeDocumentState
	err := testDB.QueryRowContext(context.Background(), `SELECT
		title, filename, content, parent_id, knowledge_base_id, slug, file_type,
		visibility, total_char_count, total_line_count, editor_data, metadata, updated_at
		FROM documents WHERE id = $1`, id).Scan(
		&state.Title, &state.Filename, &state.Content, &state.ParentID,
		&state.KnowledgeBaseID, &state.Slug, &state.FileType, &state.Visibility,
		&state.TotalCharCount, &state.TotalLineCount, &state.EditorData,
		&state.Metadata, &state.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		t.Fatalf("load document %q: %v", id, err)
	}
	return &state
}

func writeInsertDoc(t *testing.T, id, userID, workspaceID, visibility, fileType, parentID, kbID string) {
	t.Helper()
	if fileType == "" {
		fileType = "custom/document"
	}
	if visibility == "" {
		visibility = "public"
	}
	insertDocumentRow(t, documentRowSeed{
		ID: id, UserID: userID, WorkspaceID: workspaceID, Visibility: visibility,
		FileType: fileType, Title: id, Filename: id, ParentID: parentID,
		KnowledgeBaseID: kbID, Source: "document", SourceType: "api",
	})
}

func writeCreate(
	t *testing.T, ctx context.Context, client knowledgev1connect.KnowledgeServiceClient,
	req *knowledgev1.CreateDocumentRequest,
) *knowledgev1.Document {
	t.Helper()
	resp, err := client.CreateDocument(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatalf("CreateDocument: %v", err)
	}
	return resp.Msg.GetDocument()
}

func writeUpdate(
	t *testing.T, ctx context.Context, client knowledgev1connect.KnowledgeServiceClient,
	req *knowledgev1.UpdateDocumentRequest,
) *knowledgev1.UpdateDocumentResponse {
	t.Helper()
	resp, err := client.UpdateDocument(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	return resp.Msg
}

func writeDelete(t *testing.T, ctx context.Context, client knowledgev1connect.KnowledgeServiceClient, id string) int64 {
	t.Helper()
	resp, err := client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: id}))
	if err != nil {
		t.Fatalf("DeleteDocument %q: %v", id, err)
	}
	return resp.Msg.GetDeleted()
}

func writeExpectEditorRoot(t *testing.T, editorData *structpb.Struct) {
	t.Helper()
	if editorData == nil {
		t.Fatal("editorData is nil")
	}
	root, ok := editorData.AsMap()["root"].(map[string]any)
	if !ok || root["type"] != "root" {
		t.Fatalf("editorData root = %#v", editorData.AsMap()["root"])
	}
	if children, ok := root["children"].([]any); !ok || len(children) == 0 {
		t.Fatalf("editorData root children = %#v", root["children"])
	}
}

func writeMustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	message, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return message
}

func ptrVisibility(v knowledgev1.DocumentVisibility) *knowledgev1.DocumentVisibility { return &v }

func ptrSaveSource(v knowledgev1.DocumentHistorySaveSource) *knowledgev1.DocumentHistorySaveSource {
	return &v
}

func writeBoolPtr(v bool) *bool { return &v }

func optionalNonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func writeAssertContent(t *testing.T, doc *knowledgev1.Document, want string) {
	t.Helper()
	if doc.Content == nil || doc.GetContent() != want {
		t.Fatalf("content = %v, want %q", doc.Content, want)
	}
}

func TestDocumentWritePGPersonalCreate(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	folder := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Personal Folder", FileType: stringPointer("custom/folder"), Slug: stringPointer("personal-folder"),
	})
	if !strings.HasPrefix(folder.GetId(), "docs_") || folder.GetSlug() != "personal-folder" ||
		folder.GetFileType() != "custom/folder" || folder.Content != nil {
		t.Fatalf("folder = %+v", folder)
	}

	child := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Child", Content: stringPointer("# Child\nhello 🌍\nline3"),
		ParentId: stringPointer("personal-folder"),
		Metadata: writeMustStruct(t, map[string]any{
			"keep": "yes", "agentShare": map[string]any{"shareId": "share-1"},
		}),
	})
	if child.GetParentId() != folder.GetId() || child.GetTitle() != "Child" || child.GetFilename() != "Child" ||
		child.GetFileType() != "custom/document" || child.GetSource() != "document" || child.GetSourceType() != "api" {
		t.Fatalf("child = %+v", child)
	}
	if child.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC {
		t.Fatalf("child visibility = %v", child.GetVisibility())
	}
	writeAssertContent(t, child, "hello 🌍\nline3")
	if child.GetTotalCharCount() != 14 || child.GetTotalLineCount() != 2 {
		t.Fatalf("child counts = %d/%d, want 14/2", child.GetTotalCharCount(), child.GetTotalLineCount())
	}
	if child.GetSlug() == "" || child.GetSlug() == folder.GetSlug() || child.CreatedAt == nil || child.UpdatedAt == nil {
		t.Fatalf("child slug/timestamps = %q %v %v", child.GetSlug(), child.CreatedAt, child.UpdatedAt)
	}
	writeExpectEditorRoot(t, child.GetEditorData())
	childMeta := child.GetMetadata().AsMap()
	if childMeta["keep"] != "yes" {
		t.Fatalf("metadata keep = %#v", childMeta["keep"])
	}
	state := writeLoadDocument(t, child.GetId())
	if state == nil || state.Title.String != "Child" || state.Filename.String != "Child" ||
		state.Content.String != "hello 🌍\nline3" || state.TotalCharCount != 14 ||
		state.TotalLineCount != 2 || state.Visibility != "public" || state.Slug.String != child.GetSlug() {
		t.Fatalf("db child state = %+v", state)
	}
	if writeCount(t, `SELECT count(*) FROM documents WHERE id = $1 AND metadata ? 'agentShare'`, child.GetId()) != 0 {
		t.Fatal("agentShare provenance persisted in metadata")
	}

	byID := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "By ID", Content: stringPointer("plain"), ParentId: stringPointer(folder.GetId()),
	})
	if byID.GetParentId() != folder.GetId() {
		t.Fatalf("child by id parent = %q", byID.GetParentId())
	}
	empty := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Empty Body", Content: stringPointer(""),
	})
	if empty.Content == nil || empty.GetContent() != "" || empty.GetTotalCharCount() != 0 || empty.GetTotalLineCount() != 1 {
		t.Fatalf("empty content doc = %+v", empty)
	}
	blank := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{Title: "No Body"})
	if blank.Content != nil || blank.GetTotalCharCount() != 0 || blank.GetTotalLineCount() != 0 {
		t.Fatalf("no-content doc = %+v", blank)
	}
	if writeCount(t, `SELECT count(*) FROM documents WHERE user_id = 'bob'`) != 0 {
		t.Fatal("unexpected bob row")
	}
}

func TestDocumentWritePGPersonalUpdateAndGuards(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertKnowledgeBaseFixture(t, "kb_personal", "alice", "", "public", "", false)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	bob := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", ""))

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Doc", Content: stringPointer("initial"),
	})
	result := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), Title: stringPointer("Renamed"), Content: stringPointer("new 🌍\nline"),
		Metadata: writeMustStruct(t, map[string]any{"k": "v"}), BreakAutosaveWindow: writeBoolPtr(true),
		SaveSource: ptrSaveSource(knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL),
	})
	if result.GetId() != doc.GetId() || !result.GetHistoryAppended() || len(result.GetAddedMentionUserIds()) != 0 ||
		result.SavedAt == nil || result.UpdatedAt == nil {
		t.Fatalf("update result = %+v", result)
	}
	if result.SavedAt.AsTime().UnixMilli() != result.UpdatedAt.AsTime().UnixMilli() ||
		!result.UpdatedAt.AsTime().After(doc.GetUpdatedAt().AsTime()) {
		t.Fatalf("update times saved=%v updated=%v created=%v",
			result.SavedAt.AsTime(), result.UpdatedAt.AsTime(), doc.GetUpdatedAt().AsTime())
	}
	state := writeLoadDocument(t, doc.GetId())
	if state.Title.String != "Renamed" || state.Filename.String != "Renamed" ||
		state.Content.String != "new 🌍\nline" || state.TotalCharCount != 11 || state.TotalLineCount != 2 {
		t.Fatalf("updated db state = %+v", state)
	}
	var metadata map[string]any
	if err := json.Unmarshal(state.Metadata, &metadata); err != nil || metadata["k"] != "v" {
		t.Fatalf("metadata = %s (err %v)", state.Metadata, err)
	}

	htmlResult := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), FileType: stringPointer("custom/html"), Content: stringPointer("<p>hi</p>"),
	})
	if htmlResult.GetHistoryAppended() {
		t.Fatal("HTML update reported historyAppended")
	}
	if htmlResult.GetSavedAt() != nil {
		t.Fatalf("HTML update savedAt = %v, want nil", htmlResult.GetSavedAt())
	}
	if writeCount(t, `SELECT count(*) FROM documents WHERE id = $1 AND editor_data IS NULL AND file_type = 'custom/html'`,
		doc.GetId()) != 1 {
		t.Fatal("HTML update did not clear editor_data")
	}
	if _, err := alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), FileType: stringPointer("custom/document"), Content: stringPointer("x"),
		EditorData: stringPointer(writeValidEditorJSON),
	})); err != nil {
		t.Fatalf("UpdateDocument valid editorData: %v", err)
	}
	state = writeLoadDocument(t, doc.GetId())
	var editorState map[string]any
	if err := json.Unmarshal(state.EditorData, &editorState); err != nil {
		t.Fatalf("editor_data = %s: %v", state.EditorData, err)
	}
	root, _ := editorState["root"].(map[string]any)
	blocks, _ := root["children"].([]any)
	var savedText any
	if len(blocks) == 1 {
		if paragraph, ok := blocks[0].(map[string]any); ok {
			if leaves, ok := paragraph["children"].([]any); ok && len(leaves) == 1 {
				if textNode, ok := leaves[0].(map[string]any); ok {
					savedText = textNode["text"]
				}
			}
		}
	}
	if savedText != "x" ||
		state.Content.String != "x" || state.TotalCharCount != 1 || state.TotalLineCount != 1 {
		t.Fatalf("editorData update state = %+v", state)
	}

	freshUpdatedAt := writeLoadDocument(t, doc.GetId()).UpdatedAt
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), Title: stringPointer("Optimistic"), ExpectedUpdatedAt: timestamppb.New(freshUpdatedAt),
	})
	_, err := alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: doc.GetId(), Title: stringPointer("Stale"), ExpectedUpdatedAt: timestamppb.New(freshUpdatedAt),
	}))
	requireCode(t, err, connect.CodeAborted)
	if state := writeLoadDocument(t, doc.GetId()); state.Title.String != "Optimistic" {
		t.Fatalf("stale update changed title to %q", state.Title.String)
	}

	folderA := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Folder A", FileType: stringPointer("custom/folder"), Slug: stringPointer("folder-a"),
	})
	folderB := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Folder B", FileType: stringPointer("custom/folder"), Slug: stringPointer("folder-b"),
	})
	child := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Child", ParentId: stringPointer(folderA.GetId()),
	})
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: child.GetId(), ParentId: stringPointer(folderB.GetId()),
	})
	if writeLoadDocument(t, child.GetId()).ParentID.String != folderB.GetId() {
		t.Fatal("move did not update parent")
	}
	writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
		Id: child.GetId(), ParentId: stringPointer(""),
	})
	if writeLoadDocument(t, child.GetId()).ParentID.Valid {
		t.Fatal("detach did not clear parent")
	}

	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: folderA.GetId(), ParentId: stringPointer(folderA.GetId()),
	}))
	selfErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(selfErr.Message(), "DOCUMENT_PARENT_SELF") {
		t.Fatalf("self parent message = %q", selfErr.Message())
	}
	folderChild := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Nested", FileType: stringPointer("custom/folder"), ParentId: stringPointer(folderA.GetId()),
	})
	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: folderA.GetId(), ParentId: stringPointer(folderChild.GetId()),
	}))
	cycleErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(cycleErr.Message(), "DOCUMENT_PARENT_CYCLE") {
		t.Fatalf("cycle message = %q", cycleErr.Message())
	}
	if writeLoadDocument(t, folderA.GetId()).ParentID.Valid {
		t.Fatal("cycle move changed parent")
	}

	kbDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "KB Doc", KnowledgeBaseId: stringPointer("kb_personal"),
	})
	_, err = alice.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Bad Parent", KnowledgeBaseId: stringPointer("kb_personal"),
		ParentId: stringPointer(kbDoc.GetId()),
	}))
	nonFolderErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(nonFolderErr.Message(), "DOCUMENT_PARENT_NOT_FOLDER") {
		t.Fatalf("non-folder parent message = %q", nonFolderErr.Message())
	}
	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: "docs_missing", Title: stringPointer("ghost"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	bobDoc := writeCreate(t, ctx, bob.client, &knowledgev1.CreateDocumentRequest{
		Title: "Bob Doc", Content: stringPointer("bob content"),
	})
	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: bobDoc.GetId(), Title: stringPointer("stolen"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if state := writeLoadDocument(t, bobDoc.GetId()); state.Title.String != "Bob Doc" {
		t.Fatalf("cross-user update changed title to %q", state.Title.String)
	}
}

func TestDocumentWritePGPersonalDelete(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	create := func(title, parentID string) *knowledgev1.Document {
		t.Helper()
		return writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
			Title: title, ParentId: optionalNonEmpty(parentID),
		})
	}
	createFolder := func(title, parentID string) *knowledgev1.Document {
		t.Helper()
		return writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
			Title: title, FileType: stringPointer("custom/folder"), ParentId: optionalNonEmpty(parentID),
		})
	}

	single := create("Single", "")
	if writeDelete(t, ctx, alice.client, single.GetId()) != 1 || writeLoadDocument(t, single.GetId()) != nil {
		t.Fatal("single delete failed")
	}
	folder := createFolder("Folder", "")
	child := createFolder("Child", folder.GetId())
	grandchild := create("Grandchild", child.GetId())
	if writeDelete(t, ctx, alice.client, folder.GetId()) != 3 {
		t.Fatal("folder cascade count mismatch")
	}
	for _, id := range []string{folder.GetId(), child.GetId(), grandchild.GetId()} {
		if writeLoadDocument(t, id) != nil {
			t.Fatalf("cascade left %s", id)
		}
	}
	_, err := alice.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_missing"}))
	requireCode(t, err, connect.CodeNotFound)

	writeInsertDoc(t, "docs_bob_personal", "bob", "", "public", "custom/document", "", "")
	_, err = alice.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_bob_personal"}))
	requireCode(t, err, connect.CodeNotFound)
	if writeLoadDocument(t, "docs_bob_personal") == nil {
		t.Fatal("cross-user delete removed bob's row")
	}

	first := create("First", "")
	second := create("Second", "")
	batch, err := alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{first.GetId(), second.GetId(), first.GetId()},
	}))
	if err != nil || batch.Msg.GetDeleted() != 2 ||
		writeLoadDocument(t, first.GetId()) != nil || writeLoadDocument(t, second.GetId()) != nil {
		t.Fatalf("batch delete = %v, %v", batch.Msg.GetDeleted(), err)
	}
	if empty, err := alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{})); err != nil ||
		empty.Msg.GetDeleted() != 0 {
		t.Fatalf("empty batch = %v, %v", empty.Msg.GetDeleted(), err)
	}

	keep := create("Keep", "")
	_, err = alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{keep.GetId(), "docs_missing"},
	}))
	missingErr := requireCode(t, err, connect.CodeNotFound)
	if !strings.Contains(missingErr.Message(), "One or more documents") ||
		writeLoadDocument(t, keep.GetId()) == nil {
		t.Fatalf("batch missing = %q", missingErr.Message())
	}
	_, err = alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{keep.GetId(), "docs_bob_personal"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if writeLoadDocument(t, keep.GetId()) == nil {
		t.Fatal("out-of-scope batch id deleted visible row")
	}
	batchFolder := createFolder("Batch Folder", "")
	batchChild := create("Batch Child", batchFolder.GetId())
	other := create("Other", "")
	cascade, err := alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{batchFolder.GetId(), other.GetId()},
	}))
	if err != nil || cascade.Msg.GetDeleted() != 3 || writeLoadDocument(t, batchChild.GetId()) != nil {
		t.Fatalf("batch cascade = %v, %v", cascade.Msg.GetDeleted(), err)
	}
}

func TestDocumentWritePGWorkspaceLifecycle(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")
	insertKnowledgeBaseFixture(t, "kb_public", "alice", "ws_1", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_private", "alice", "ws_1", "private", "", false)
	insertKnowledgeBaseFixture(t, "kb_ws2", "carol", "ws_2", "public", "", false)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))
	bob := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", "ws_1"))
	carol := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "carol", "ws_2"))

	publicDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Workspace Public", Content: stringPointer("public body"),
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC),
	})
	if publicDoc.GetWorkspaceId() != "ws_1" || publicDoc.GetUserId() != "alice" ||
		publicDoc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC ||
		writeCount(t, `SELECT count(*) FROM resource_permissions WHERE workspace_id = 'ws_1'
			AND resource_type = 'document' AND resource_id = $1 AND user_id IS NULL
			AND access_level = 'edit' AND created_by = 'alice'`, publicDoc.GetId()) != 1 {
		t.Fatalf("public doc = %+v", publicDoc)
	}
	privateDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Workspace Private", Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
	})
	if privateDoc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE ||
		writeDocPermCount(t, "ws_1", privateDoc.GetId()) != 0 {
		t.Fatalf("private doc = %+v", privateDoc)
	}
	kbPublicDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "In Public KB", KnowledgeBaseId: stringPointer("kb_public"),
		Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
	})
	if kbPublicDoc.GetKnowledgeBaseId() != "kb_public" ||
		kbPublicDoc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC ||
		writeDocPermCount(t, "ws_1", kbPublicDoc.GetId()) != 1 {
		t.Fatalf("public KB doc = %+v", kbPublicDoc)
	}
	kbPrivateDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "In Private KB", KnowledgeBaseId: stringPointer("kb_private"),
	})
	if kbPrivateDoc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE ||
		writeDocPermCount(t, "ws_1", kbPrivateDoc.GetId()) != 0 {
		t.Fatalf("private KB doc = %+v", kbPrivateDoc)
	}
	folder := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "WS Folder", FileType: stringPointer("custom/folder"), Slug: stringPointer("ws-folder"),
	})
	wsChild := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "WS Child", ParentId: stringPointer("ws-folder"),
	})
	if wsChild.GetParentId() != folder.GetId() {
		t.Fatalf("workspace child parent = %q", wsChild.GetParentId())
	}

	before := writeCountDocuments(t)
	_, err := bob.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Missing Parent", ParentId: stringPointer("docs_missing"),
	}))
	parentErr := requireCode(t, err, connect.CodeNotFound)
	if !strings.Contains(parentErr.Message(), "Parent document not found") {
		t.Fatalf("missing parent message = %q", parentErr.Message())
	}
	_, err = bob.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Private Parent", ParentId: stringPointer(privateDoc.GetId()),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Unknown KB", KnowledgeBaseId: stringPointer("kb_missing"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Cross WS KB", KnowledgeBaseId: stringPointer("kb_ws2"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if writeCountDocuments(t) != before {
		t.Fatal("rejected workspace creates wrote rows")
	}

	writeUpdate(t, ctx, bob.client, &knowledgev1.UpdateDocumentRequest{
		Id: publicDoc.GetId(), Title: stringPointer("Bob Edit"), Content: stringPointer("bob body"),
	})
	if state := writeLoadDocument(t, publicDoc.GetId()); state.Title.String != "Bob Edit" || state.Content.String != "bob body" {
		t.Fatalf("member update = %+v", state)
	}
	_, err = bob.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: privateDoc.GetId(), Title: stringPointer("hacked"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: privateDoc.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if writeLoadDocument(t, privateDoc.GetId()) == nil {
		t.Fatal("member deleted another member's private doc")
	}
	writeDelete(t, ctx, bob.client, publicDoc.GetId())
	if writeDocPermCount(t, "ws_1", publicDoc.GetId()) != 0 {
		t.Fatal("member delete left permission rows")
	}

	cleanup := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{Title: "Permission Cleanup"})
	writeInsertPermission(t, "ws_1", "document", cleanup.GetId(), "view", "bob", "alice")
	writeDelete(t, ctx, alice.client, cleanup.GetId())
	if writeDocPermCount(t, "ws_1", cleanup.GetId()) != 0 {
		t.Fatal("delete left collaborator permission rows")
	}

	writeInsertDoc(t, "docs_ws_folder", "alice", "ws_1", "public", "custom/folder", "", "")
	writeInsertDoc(t, "docs_ws_child", "alice", "ws_1", "public", "custom/folder", "docs_ws_folder", "")
	writeInsertDoc(t, "docs_ws_grand", "alice", "ws_1", "public", "custom/document", "docs_ws_child", "")
	writeInsertDoc(t, "docs_ws_bob_private", "bob", "ws_1", "private", "custom/document", "docs_ws_folder", "")
	if writeDelete(t, ctx, alice.client, "docs_ws_folder") != 3 {
		t.Fatal("workspace cascade count mismatch")
	}
	for _, id := range []string{"docs_ws_folder", "docs_ws_child", "docs_ws_grand"} {
		if writeLoadDocument(t, id) != nil {
			t.Fatalf("workspace cascade left %s", id)
		}
	}
	bobChild := writeLoadDocument(t, "docs_ws_bob_private")
	if bobChild == nil || bobChild.ParentID.Valid {
		t.Fatalf("bob private child = %+v, want preserved with NULL parent", bobChild)
	}

	writeInsertDoc(t, "docs_ws2_doc", "carol", "ws_2", "public", "custom/document", "", "")
	_, err = bob.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_ws2_doc"}))
	requireCode(t, err, connect.CodeNotFound)
	if writeLoadDocument(t, "docs_ws2_doc") == nil {
		t.Fatal("cross-workspace doc was deleted")
	}
	_, err = bob.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: "docs_ws2_doc", Title: stringPointer("cross"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	if state := writeLoadDocument(t, "docs_ws2_doc"); state.Title.String != "docs_ws2_doc" {
		t.Fatalf("cross-workspace update changed title to %q", state.Title.String)
	}
	writeDelete(t, ctx, carol.client, "docs_ws2_doc")
}

func TestDocumentWritePGDeletePartialFailureAndRedaction(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	first := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{Title: "First"})
	writeInsertDoc(t, "docs_fail_target", "alice", "", "public", "custom/document", "", "")
	execSQL(t, `CREATE OR REPLACE FUNCTION write_fail_document_delete() RETURNS trigger AS $$
		BEGIN
			IF OLD.id = 'docs_fail_target' THEN
				RAISE EXCEPTION 'forced delete failure for docs_fail_target';
			END IF;
			RETURN OLD;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `CREATE TRIGGER write_fail_document_delete_trigger
		BEFORE DELETE ON documents FOR EACH ROW
		EXECUTE FUNCTION write_fail_document_delete()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS write_fail_document_delete_trigger ON documents`)
		_, _ = testDB.ExecContext(context.Background(),
			`DROP FUNCTION IF EXISTS write_fail_document_delete()`)
	})

	_, err := alice.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_fail_target"}))
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" ||
		strings.Contains(strings.ToLower(connectErr.Message()), "sql") ||
		writeLoadDocument(t, "docs_fail_target") == nil {
		t.Fatalf("single delete DB error = %q", connectErr.Message())
	}

	_, err = alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{first.GetId(), "docs_fail_target"},
	}))
	connectErr = requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("batch delete DB error = %q", connectErr.Message())
	}
	if writeLoadDocument(t, first.GetId()) != nil {
		t.Fatal("batch delete rolled back already deleted first document")
	}
	if writeLoadDocument(t, "docs_fail_target") == nil {
		t.Fatal("failed delete removed the target row")
	}
}

func TestDocumentWritePGWorkspaceRestrictedAndIsolation(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	writeInsertDoc(t, "docs_restricted", "alice", "ws_1", "public", "custom/document", "", "kb_restricted")
	writeInsertDoc(t, "docs_normal", "alice", "ws_1", "public", "custom/document", "", "")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))
	bob := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", "ws_1"))
	carol := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "carol", "ws_2"))

	before := writeCountDocuments(t)
	_, err := bob.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Restricted KB Create", KnowledgeBaseId: stringPointer("kb_restricted"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Restricted Parent Create", ParentId: stringPointer("docs_restricted"),
	}))
	restrictedParentErr := requireCode(t, err, connect.CodePermissionDenied)
	if !strings.Contains(restrictedParentErr.Message(), "Only knowledge base managers can view this document") {
		t.Fatalf("restricted parent message = %q", restrictedParentErr.Message())
	}
	if writeCountDocuments(t) != before {
		t.Fatal("restricted creates wrote rows")
	}

	_, err = bob.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: "docs_restricted", Title: stringPointer("hacked"), Content: stringPointer("hacked"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if state := writeLoadDocument(t, "docs_restricted"); state.Title.String != "docs_restricted" {
		t.Fatalf("restricted doc changed to %q", state.Title.String)
	}
	_, err = bob.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_restricted"}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{"docs_normal", "docs_restricted"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if writeLoadDocument(t, "docs_normal") == nil || writeLoadDocument(t, "docs_restricted") == nil {
		t.Fatal("restricted batch delete removed rows before failing")
	}
	_, err = carol.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id: "docs_restricted", Title: stringPointer("cross"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	writeUpdate(t, ctx, bob.client, &knowledgev1.UpdateDocumentRequest{
		Id: "docs_normal", Title: stringPointer("Bob Allowed"),
	})
	writeDelete(t, ctx, bob.client, "docs_normal")
	writeDelete(t, ctx, alice.client, "docs_restricted")
	if writeLoadDocument(t, "docs_restricted") != nil {
		t.Fatal("creator delete left restricted doc")
	}
}

func TestDocumentWritePGCreateDocumentsBatch(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	empty, err := alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{}))
	if err != nil || len(empty.Msg.GetDocuments()) != 0 {
		t.Fatalf("empty batch = %v, %v", empty.Msg.GetDocuments(), err)
	}
	folder := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Batch Folder", FileType: stringPointer("custom/folder"), Slug: stringPointer("batch-folder"),
	})
	resp, err := alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "Batch One", Content: stringPointer("one")},
			{Title: "Batch Two", Content: stringPointer("two"), ParentId: stringPointer("batch-folder")},
			{Title: "Batch Three", Content: stringPointer("three"), ParentId: stringPointer(folder.GetId())},
		},
	}))
	if err != nil {
		t.Fatalf("CreateDocuments batch: %v", err)
	}
	docs := resp.Msg.GetDocuments()
	if len(docs) != 3 {
		t.Fatalf("batch len = %d", len(docs))
	}
	for i, want := range []string{"Batch One", "Batch Two", "Batch Three"} {
		if docs[i].GetTitle() != want || docs[i].GetSlug() == "" || docs[i].GetEditorData() == nil {
			t.Fatalf("docs[%d] = %+v", i, docs[i])
		}
	}
	if docs[1].GetParentId() != folder.GetId() || docs[2].GetParentId() != folder.GetId() ||
		docs[0].GetParentId() != "" || docs[0].GetTotalCharCount() != 3 || docs[0].GetTotalLineCount() != 1 {
		t.Fatalf("batch parents/counts = %+v %+v %+v", docs[0], docs[1], docs[2])
	}

	before := writeCountDocuments(t)
	_, err = alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "Preflight Good", Content: stringPointer("ok")},
			{Title: "Preflight Bad Editor", EditorData: stringPointer("{")},
		},
	}))
	editorErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(editorErr.Message(), "Invalid editorData JSON") || writeCountDocuments(t) != before {
		t.Fatalf("preflight editorData = %q", editorErr.Message())
	}
	_, err = alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "Preflight Good Parent", Content: stringPointer("ok")},
			{Title: "Preflight Missing Parent", ParentId: stringPointer("docs_missing")},
		},
	}))
	parentErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(parentErr.Message(), "DOCUMENT_PARENT_NOT_FOUND") || writeCountDocuments(t) != before {
		t.Fatalf("preflight parent = %q", parentErr.Message())
	}

	_, err = alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "Partial One", Content: stringPointer("created")},
			{Title: "Partial Two", KnowledgeBaseId: stringPointer("kb_missing")},
		},
	}))
	partialErr := requireCode(t, err, connect.CodeNotFound)
	if !strings.Contains(partialErr.Message(), "Knowledge base not found: kb_missing") ||
		writeCount(t, `SELECT count(*) FROM documents WHERE title = 'Partial One'`) != 1 ||
		writeCount(t, `SELECT count(*) FROM documents WHERE title = 'Partial Two'`) != 0 {
		t.Fatalf("partial batch error = %q", partialErr.Message())
	}
}

func TestDocumentWritePGWorkspaceBatch(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	insertKnowledgeBaseFixture(t, "kb_public", "alice", "ws_1", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))
	bob := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", "ws_1"))

	resp, err := alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "WS Batch Public", Content: stringPointer("public")},
			{
				Title:      "WS Batch Private",
				Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE),
			},
			{Title: "WS Batch KB", Content: stringPointer("kb"), KnowledgeBaseId: stringPointer("kb_public")},
		},
	}))
	if err != nil {
		t.Fatalf("workspace batch: %v", err)
	}
	docs := resp.Msg.GetDocuments()
	if len(docs) != 3 {
		t.Fatalf("workspace batch len = %d", len(docs))
	}
	if docs[0].GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC ||
		docs[1].GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE ||
		docs[2].GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC {
		t.Fatalf("workspace batch visibilities = %v/%v/%v",
			docs[0].GetVisibility(), docs[1].GetVisibility(), docs[2].GetVisibility())
	}
	for i, want := range []int{1, 0, 1} {
		if got := writeDocPermCount(t, "ws_1", docs[i].GetId()); got != want {
			t.Fatalf("docs[%d] access rows = %d, want %d", i, got, want)
		}
	}
	before := writeCountDocuments(t)
	_, err = bob.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{
			{Title: "Bob Normal", Content: stringPointer("ok")},
			{Title: "Bob Restricted", KnowledgeBaseId: stringPointer("kb_restricted")},
		},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if writeCountDocuments(t) != before {
		t.Fatal("restricted workspace batch wrote rows")
	}
	if _, err := bob.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{
		Ids: []string{docs[0].GetId(), docs[2].GetId()},
	})); err != nil {
		t.Fatalf("workspace batch delete: %v", err)
	}
	if writeDocPermCount(t, "ws_1", docs[0].GetId()) != 0 ||
		writeDocPermCount(t, "ws_1", docs[2].GetId()) != 0 ||
		writeLoadDocument(t, docs[1].GetId()) == nil {
		t.Fatal("workspace batch delete left wrong state")
	}
}

func TestDocumentWritePGAuthAndParams(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	unauthed := func(server testServer) {
		t.Helper()
		_, err := server.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{Title: "x"}))
		requireCode(t, err, connect.CodeUnauthenticated)
		_, err = server.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{}))
		requireCode(t, err, connect.CodeUnauthenticated)
		_, err = server.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{Id: "docs_x"}))
		requireCode(t, err, connect.CodeUnauthenticated)
		_, err = server.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{Id: "docs_x"}))
		requireCode(t, err, connect.CodeUnauthenticated)
		_, err = server.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{Ids: []string{"docs_x"}}))
		requireCode(t, err, connect.CodeUnauthenticated)
	}
	unauthed(startServer(t, api.NewKnowledgeBaseHandler(testDB), nil))
	unauthed(startServer(t, api.NewKnowledgeBaseHandler(testDB), anonymousActor(t)))

	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	before := writeCountDocuments(t)
	_, err := alice.client.CreateDocument(ctx, connect.NewRequest(&knowledgev1.CreateDocumentRequest{
		Title: "Bad Visibility", Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{},
	}))
	if err != nil {
		t.Fatalf("empty batch should succeed: %v", err)
	}
	_, err = alice.client.CreateDocuments(ctx, connect.NewRequest(&knowledgev1.CreateDocumentsRequest{
		Documents: []*knowledgev1.CreateDocumentInput{{
			Title:      "Bad Batch Visibility",
			Visibility: ptrVisibility(knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_UNSPECIFIED),
		}},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{}))
	idErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(idErr.Message(), "id is required") {
		t.Fatalf("missing update id message = %q", idErr.Message())
	}
	_, err = alice.client.UpdateDocument(ctx, connect.NewRequest(&knowledgev1.UpdateDocumentRequest{
		Id:         "docs_x",
		SaveSource: ptrSaveSource(knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_UNSPECIFIED),
	}))
	saveErr := requireCode(t, err, connect.CodeInvalidArgument)
	if !strings.Contains(saveErr.Message(), "saveSource") {
		t.Fatalf("bad saveSource message = %q", saveErr.Message())
	}
	_, err = alice.client.DeleteDocument(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.DeleteDocuments(ctx, connect.NewRequest(&knowledgev1.DeleteDocumentsRequest{Ids: []string{""}}))
	requireCode(t, err, connect.CodeInvalidArgument)
	if writeCountDocuments(t) != before {
		t.Fatal("validation failures wrote rows")
	}

	opDoc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Operation Ignored", OperationId: stringPointer("op_123"),
	})
	writeDelete(t, ctx, alice.client, opDoc.GetId())
}

func TestDocumentWritePGCharStatsAndHistory(t *testing.T) {
	writeResetDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))

	doc := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Stats", Content: stringPointer("😀a\nb"),
		Metadata: writeMustStruct(t, map[string]any{
			"nested": map[string]any{"count": float64(3)}, "flag": true,
		}),
	})
	if doc.GetTotalCharCount() != 5 || doc.GetTotalLineCount() != 2 {
		t.Fatalf("stats counts = %d/%d, want 5/2", doc.GetTotalCharCount(), doc.GetTotalLineCount())
	}
	metaMap := doc.GetMetadata().AsMap()
	nested, ok := metaMap["nested"].(map[string]any)
	if !ok || nested["count"] != float64(3) || metaMap["flag"] != true {
		t.Fatalf("metadata round trip = %#v", metaMap)
	}

	explicit := writeCreate(t, ctx, alice.client, &knowledgev1.CreateDocumentRequest{
		Title: "Explicit Editor", EditorData: stringPointer(writeValidEditorJSON),
	})
	if explicit.Content != nil {
		t.Fatalf("explicit editor content = %v", explicit.Content)
	}
	root, _ := explicit.GetEditorData().AsMap()["root"].(map[string]any)
	children, _ := root["children"].([]any)
	if len(children) != 1 {
		t.Fatalf("explicit editorData root = %#v", root)
	}
	if writeCount(t, `SELECT count(*) FROM document_histories`) != 0 {
		t.Fatal("create wrote history rows")
	}
	sources := []knowledgev1.DocumentHistorySaveSource{
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_RESTORE,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM,
		knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_LLM_CALL,
	}
	for index, source := range sources {
		result := writeUpdate(t, ctx, alice.client, &knowledgev1.UpdateDocumentRequest{
			Id:         doc.GetId(),
			Content:    stringPointer(fmt.Sprintf("save source body %d", index)),
			SaveSource: ptrSaveSource(source),
		})
		if !result.GetHistoryAppended() || result.SavedAt == nil ||
			result.SavedAt.AsTime().UnixMilli() != result.GetUpdatedAt().AsTime().UnixMilli() {
			t.Fatalf("saveSource %v result = %+v", source, result)
		}
	}
	if got := writeCount(t, `SELECT count(*) FROM document_histories`); got != len(sources) {
		t.Fatalf("history rows = %d, want %d", got, len(sources))
	}
	if state := writeLoadDocument(t, doc.GetId()); state.Content.String != "save source body 4" {
		t.Fatalf("final content = %q", state.Content.String)
	}
}
