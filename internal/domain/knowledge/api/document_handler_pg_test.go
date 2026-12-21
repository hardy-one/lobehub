package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func resetDocumentServiceDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		document_histories,
		agent_documents,
		knowledge_base_files,
		documents,
		files,
		knowledge_bases,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func docNullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func docNullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

func docJSONB(t *testing.T, value any) any {
	t.Helper()
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal json fixture: %v", err)
	}
	return string(encoded)
}

type documentRowSeed struct {
	ID               string
	UserID           string
	WorkspaceID      string
	Visibility       string
	FileType         string
	Title            string
	Description      string
	Content          *string
	Filename         string
	ParentID         string
	FileID           string
	KnowledgeBaseID  string
	Slug             string
	Source           string
	SourceType       string
	ClientID         string
	CreatedByAgentID string
	Metadata         any
	EditorData       any
	Pages            any
	TotalCharCount   int
	TotalLineCount   int
	IsDeleted        *bool
	DeletedAt        *time.Time
	AccessedAt       *time.Time
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
}

func insertDocumentRow(t *testing.T, seed documentRowSeed) {
	t.Helper()
	fileType := seed.FileType
	if fileType == "" {
		fileType = "article"
	}
	visibility := seed.Visibility
	if visibility == "" {
		visibility = "public"
	}
	source := seed.Source
	if source == "" {
		source = "https://example.test/source"
	}
	sourceType := seed.SourceType
	if sourceType == "" {
		sourceType = "api"
	}
	var content sql.NullString
	if seed.Content != nil {
		content = sql.NullString{String: *seed.Content, Valid: true}
	}
	var deleted sql.NullBool
	if seed.IsDeleted != nil {
		deleted = sql.NullBool{Bool: *seed.IsDeleted, Valid: true}
	}
	execSQL(t, `INSERT INTO documents
		(id, knowledge_base_id, parent_id, file_id, file_type, user_id, workspace_id,
		 visibility, title, description, content, filename, source, source_type,
		 client_id, slug, created_by_agent_id, metadata, editor_data, pages,
		 total_char_count, total_line_count, is_deleted, deleted_at,
		 accessed_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
		 $15, $16, $17, $18::jsonb, $19::jsonb, $20::jsonb, $21, $22, $23, $24,
		 COALESCE($25::timestamptz, now()), COALESCE($26::timestamptz, now()),
		 COALESCE($27::timestamptz, now()))`,
		seed.ID,
		docNullString(seed.KnowledgeBaseID),
		docNullString(seed.ParentID),
		docNullString(seed.FileID),
		fileType,
		seed.UserID,
		docNullString(seed.WorkspaceID),
		visibility,
		docNullString(seed.Title),
		docNullString(seed.Description),
		content,
		docNullString(seed.Filename),
		source,
		sourceType,
		docNullString(seed.ClientID),
		docNullString(seed.Slug),
		docNullString(seed.CreatedByAgentID),
		docJSONB(t, seed.Metadata),
		docJSONB(t, seed.EditorData),
		docJSONB(t, seed.Pages),
		seed.TotalCharCount,
		seed.TotalLineCount,
		deleted,
		docNullTime(seed.DeletedAt),
		docNullTime(seed.AccessedAt),
		docNullTime(seed.CreatedAt),
		docNullTime(seed.UpdatedAt),
	)
}

func insertDocumentHistoryRow(
	t *testing.T,
	id, documentID, userID, workspaceID string,
	editorData any,
	saveSource string,
	savedAt time.Time,
	editorIDs []string,
	agentID, operationID *string,
) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	var editorIDsArg any
	if editorIDs != nil {
		editorIDsArg = editorIDs
	}
	var agent any
	if agentID != nil {
		agent = *agentID
	}
	var operation any
	if operationID != nil {
		operation = *operationID
	}
	execSQL(t, `INSERT INTO document_histories
		(id, document_id, user_id, workspace_id, editor_data, save_source, saved_at,
		 editor_ids, operation_id, agent_id)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8::text[], $9, $10)`,
		id, documentID, userID, workspace, docJSONB(t, editorData), saveSource,
		savedAt, editorIDsArg, operation, agent)
}

func validDocumentEditorData(text string) map[string]any {
	return map[string]any{
		"root": map[string]any{
			"type":    "root",
			"version": float64(1),
			"children": []any{
				map[string]any{
					"type": "paragraph",
					"children": []any{
						map[string]any{"type": "text", "text": text, "version": float64(1)},
					},
				},
			},
		},
	}
}

func TestDocumentServicePGGetDocument(t *testing.T) {
	resetDocumentServiceDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")

	createdAt := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(2 * time.Hour)
	accessedAt := createdAt.Add(3 * time.Hour)
	content := "hello sophisticated body"
	editorData := validDocumentEditorData("hello")
	pages := []any{map[string]any{"text": "page one"}}
	metadata := map[string]any{"purpose": "pg-full-read", "nested": map[string]any{"k": "v"}}

	insertDocumentRow(t, documentRowSeed{
		ID: "folder_1", UserID: "alice", FileType: "custom/folder",
		Title: "Folder", Visibility: "private",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_alice_personal", UserID: "alice", Visibility: "private",
		Title: "Alice personal", Description: "Full description", Content: &content,
		Filename: "alice.md", ParentID: "folder_1", Slug: "alice-doc",
		Source: "https://example.com/page", SourceType: "web",
		ClientID: "client-1", CreatedByAgentID: "agent-1",
		Metadata: metadata, EditorData: editorData, Pages: pages,
		TotalCharCount: len(content), TotalLineCount: 2,
		AccessedAt: &accessedAt, CreatedAt: &createdAt, UpdatedAt: &updatedAt,
	})
	empty := ""
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_alice_empty", UserID: "alice", Visibility: "public",
		Title: "Empty content", Content: &empty,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		Title: "Workspace public", Content: &content,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws_private_bob", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
		Title: "Bob private", Content: &content,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2_public", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		Title: "Carol ws2", Content: &content,
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_alice_trashed", UserID: "alice", Title: "Trashed",
		Content: &content, IsDeleted: &trashed, DeletedAt: &updatedAt,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_alice_share", UserID: "alice", Title: "Shared",
		Content:  &content,
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s"}},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	alicePersonal := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	aliceWS := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", "ws_1"))
	carolPersonal := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "carol", ""))

	// Normal full document read: content/editorData/pages and all columns.
	resp, err := alicePersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_alice_personal"}))
	if err != nil {
		t.Fatalf("GetDocument(alice personal): %v", err)
	}
	doc := resp.Msg.GetDocument()
	if doc.GetId() != "doc_alice_personal" || doc.GetUserId() != "alice" ||
		doc.GetTitle() != "Alice personal" || doc.GetDescription() != "Full description" ||
		doc.GetContent() != content || doc.GetFilename() != "alice.md" ||
		doc.GetParentId() != "folder_1" || doc.GetSlug() != "alice-doc" ||
		doc.GetSource() != "https://example.com/page" || doc.GetSourceType() != "web" ||
		doc.GetClientId() != "client-1" || doc.GetCreatedByAgentId() != "agent-1" ||
		doc.GetTotalCharCount() != int32(len(content)) || doc.GetTotalLineCount() != 2 ||
		doc.GetVisibility() != knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE {
		t.Fatalf("GetDocument mapped = %+v", doc)
	}
	if doc.GetMetadata().AsMap()["purpose"] != "pg-full-read" ||
		doc.GetMetadata().AsMap()["nested"].(map[string]any)["k"] != "v" {
		t.Fatalf("GetDocument metadata = %v", doc.GetMetadata())
	}
	if doc.GetEditorData() == nil || doc.GetEditorData().AsMap()["root"] == nil {
		t.Fatalf("GetDocument editorData = %v", doc.GetEditorData())
	}
	if len(doc.GetPages().GetValues()) != 1 ||
		doc.GetPages().GetValues()[0].GetStructValue().AsMap()["text"] != "page one" {
		t.Fatalf("GetDocument pages = %v", doc.GetPages())
	}
	if !doc.GetAccessedAt().AsTime().Equal(accessedAt) ||
		!doc.GetCreatedAt().AsTime().Equal(createdAt) ||
		!doc.GetUpdatedAt().AsTime().Equal(updatedAt) {
		t.Fatalf("GetDocument timestamps = %v/%v/%v", doc.GetAccessedAt(), doc.GetCreatedAt(), doc.GetUpdatedAt())
	}
	if doc.WorkspaceId != nil || doc.KnowledgeBaseId != nil || doc.FileId != nil || doc.IsDeleted != nil {
		t.Fatalf("GetDocument unexpected nullable presence: %+v", doc)
	}

	// Empty string content keeps presence, unlike SQL NULL.
	emptyResp, err := alicePersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_alice_empty"}))
	if err != nil {
		t.Fatalf("GetDocument(empty): %v", err)
	}
	if emptyResp.Msg.GetDocument().Content == nil || emptyResp.Msg.GetDocument().GetContent() != "" {
		t.Fatalf("GetDocument(empty) content presence = %v", emptyResp.Msg.GetDocument().Content)
	}

	// NotFound cases: missing, soft-deleted, agentShare, cross-user and
	// personal/workspace isolation.
	for name, server := range map[string]testServer{
		"alice personal": alicePersonal,
		"alice ws":       aliceWS,
		"bob ws":         bobWS,
		"carol personal": carolPersonal,
	} {
		for _, id := range []string{"missing_doc", "doc_alice_trashed", "doc_alice_share"} {
			_, err := server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: id}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "document not found" {
				t.Fatalf("%s GetDocument(%s) message = %q", name, id, connectErr.Message())
			}
		}
	}
	for name, id := range map[string]struct {
		server testServer
		id     string
	}{
		"cross-user personal":                  {alicePersonal, "bob_missing_but_other_user"},
		"alice ws cannot read personal":        {aliceWS, "doc_alice_personal"},
		"alice ws cannot read ws2":             {aliceWS, "doc_ws2_public"},
		"bob ws cannot read alice personal":    {bobWS, "doc_alice_personal"},
		"carol cannot read ws1 public":         {carolPersonal, "doc_ws_public"},
		"alice personal cannot read workspace": {alicePersonal, "doc_ws_public"},
	} {
		_, err := id.server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: id.id}))
		requireCode(t, err, connect.CodeNotFound)
		_ = name
	}

	// Another member's private document inside the same workspace is visible to
	// the permission resolver and denied with FORBIDDEN, not disguised as 404.
	if _, err := aliceWS.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws_private_bob"})); err == nil {
		t.Fatal("alice ws read bob private document")
	} else {
		connectErr := requireCode(t, err, connect.CodePermissionDenied)
		if connectErr.Message() != "You do not have permission to view this document" {
			t.Fatalf("alice ws bob private message = %q", connectErr.Message())
		}
	}

	// Cross-user personal row isolation.
	insertDocumentRow(t, documentRowSeed{ID: "doc_bob_personal", UserID: "bob", Visibility: "private", Content: &content})
	if _, err := alicePersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_bob_personal"})); err == nil {
		t.Fatal("alice read bob personal document")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Workspace sharing: public visible to another member, own private visible.
	if _, err := bobWS.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws_public"})); err != nil {
		t.Fatalf("bob ws GetDocument(public): %v", err)
	}
	if _, err := bobWS.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws_private_bob"})); err != nil {
		t.Fatalf("bob ws GetDocument(own private): %v", err)
	}
	if _, err := aliceWS.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws_public"})); err != nil {
		t.Fatalf("alice ws GetDocument(public): %v", err)
	}
	if _, err := carolPersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws2_public"})); err == nil {
		t.Fatal("carol personal read ws2 workspace row")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	carolWS2 := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "carol", "ws_2"))
	if _, err := carolWS2.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws2_public"})); err != nil {
		t.Fatalf("carol ws2 GetDocument(own workspace): %v", err)
	}
	if _, err := carolWS2.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "doc_ws_public"})); err == nil {
		t.Fatal("carol ws2 read ws1 document")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Missing id validation.
	_, err = alicePersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
}

func TestDocumentServicePGHistory(t *testing.T) {
	resetDocumentServiceDB(t)
	for _, userID := range []string{"alice", "bob", "carol"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_2", "carol", "owner")

	now := time.Now().UTC().Truncate(time.Microsecond)
	headUpdatedAt := now.Add(-30 * time.Minute)
	headValidity := validDocumentEditorData("head")
	content := "current body"

	insertDocumentRow(t, documentRowSeed{
		ID: "doc_history", UserID: "alice", Title: "History doc", Content: &content,
		EditorData: headValidity, UpdatedAt: &headUpdatedAt,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_bob", UserID: "bob", Title: "Bob doc", Content: &content,
		EditorData: validDocumentEditorData("bob"), UpdatedAt: &headUpdatedAt,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws1", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		Title: "WS1 doc", Content: &content, UpdatedAt: &headUpdatedAt,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		Title: "WS2 doc", Content: &content, UpdatedAt: &headUpdatedAt,
	})

	oldSavedAt := now.Add(-40 * 24 * time.Hour)
	h1SavedAt := now.Add(-3 * time.Hour)
	h2SavedAt := now.Add(-2 * time.Hour)
	h3SavedAt := now.Add(-1 * time.Hour)
	wsSavedAt := now.Add(-2 * time.Hour)
	agentID := "agt_1"

	insertDocumentHistoryRow(t, "hist_old", "doc_history", "alice", "", map[string]any{"v": "old"}, "manual", oldSavedAt, []string{"alice"}, &agentID, nil)
	insertDocumentHistoryRow(t, "hist_1", "doc_history", "alice", "", map[string]any{"v": float64(1)}, "manual", h1SavedAt, []string{"alice"}, &agentID, stringPointer("op_1"))
	insertDocumentHistoryRow(t, "hist_2", "doc_history", "alice", "", map[string]any{"v": float64(2)}, "autosave", h2SavedAt, []string{"alice", "bob"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_3", "doc_history", "alice", "", map[string]any{"v": float64(3)}, "manual", h3SavedAt, []string{"bob"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_bob", "doc_bob", "bob", "", map[string]any{"v": "bob"}, "manual", h3SavedAt, []string{"bob"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_ws1", "doc_ws1", "alice", "ws_1", map[string]any{"v": "ws1"}, "manual", wsSavedAt, []string{"alice"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_ws2", "doc_ws2", "carol", "ws_2", map[string]any{"v": "ws2"}, "manual", wsSavedAt, []string{"carol"}, nil, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	alicePersonal := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", ""))
	aliceWS := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "alice", "ws_1"))
	bobPersonal := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "bob", ""))
	carolWS2 := startServer(t, api.NewKnowledgeBaseHandler(testDB), browserActor(t, "carol", "ws_2"))

	// Default list: head + recent rows, old row outside the 30-day window excluded.
	listResp, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_history"}))
	if err != nil {
		t.Fatalf("ListDocumentHistory default: %v", err)
	}
	items := listResp.Msg.GetItems()
	wantIDs := []string{"head", "hist_3", "hist_2", "hist_1"}
	if len(items) != len(wantIDs) {
		t.Fatalf("list items = %d, want %d: %+v", len(items), len(wantIDs), items)
	}
	for i, wantID := range wantIDs {
		if items[i].GetId() != wantID {
			t.Fatalf("item[%d].id = %q, want %q", i, items[i].GetId(), wantID)
		}
	}
	head := items[0]
	if !head.GetIsCurrent() ||
		head.GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM ||
		head.GetUserId() != "alice" || !head.GetSavedAt().AsTime().Equal(headUpdatedAt) ||
		head.GetAgentId() != "" || len(head.GetEditorIds()) != 0 {
		t.Fatalf("head list item = %+v", head)
	}
	if items[1].GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL ||
		items[1].GetUserId() != "alice" || items[1].GetAgentId() != "" {
		t.Fatalf("hist_3 list item = %+v", items[1])
	}
	if items[2].GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE ||
		len(items[2].GetEditorIds()) != 2 || items[2].GetEditorIds()[0] != "alice" ||
		items[2].GetEditorIds()[1] != "bob" {
		t.Fatalf("hist_2 list item = %+v", items[2])
	}
	if items[3].GetAgentId() != "agt_1" || len(items[3].GetEditorIds()) != 1 ||
		!items[3].GetSavedAt().AsTime().Equal(h1SavedAt) {
		t.Fatalf("hist_1 list item = %+v", items[3])
	}
	if listResp.Msg.NextBeforeId != nil || listResp.Msg.NextBeforeSavedAt != nil {
		t.Fatalf("unexpected cursor on short list: %q/%v", listResp.Msg.GetNextBeforeId(), listResp.Msg.GetNextBeforeSavedAt())
	}

	// includeCurrent=false omits synthetic head.
	includeFalse := false
	withoutHead, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "doc_history", IncludeCurrent: &includeFalse,
	}))
	if err != nil {
		t.Fatalf("ListDocumentHistory includeCurrent=false: %v", err)
	}
	if len(withoutHead.Msg.GetItems()) != 3 || withoutHead.Msg.GetItems()[0].GetId() != "hist_3" {
		t.Fatalf("withoutHead items = %+v", withoutHead.Msg.GetItems())
	}

	// Pagination: limit 2 with head returns head+hist_3 and cursor on hist_3,
	// then hist_2+hist_1 and cursor on hist_1, then an empty page.
	limit2 := int32(2)
	page1, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "doc_history", Limit: &limit2,
	}))
	if err != nil {
		t.Fatalf("ListDocumentHistory page1: %v", err)
	}
	if len(page1.Msg.GetItems()) != 2 || page1.Msg.GetItems()[0].GetId() != "head" ||
		page1.Msg.GetItems()[1].GetId() != "hist_3" {
		t.Fatalf("page1 items = %+v", page1.Msg.GetItems())
	}
	if page1.Msg.NextBeforeId == nil || page1.Msg.GetNextBeforeId() != "hist_3" ||
		page1.Msg.NextBeforeSavedAt == nil ||
		!page1.Msg.GetNextBeforeSavedAt().AsTime().Equal(h3SavedAt) {
		t.Fatalf("page1 cursor = %q/%v", page1.Msg.GetNextBeforeId(), page1.Msg.GetNextBeforeSavedAt())
	}
	page2, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId:    "doc_history",
		Limit:         &limit2,
		BeforeId:      stringPointer(page1.Msg.GetNextBeforeId()),
		BeforeSavedAt: page1.Msg.GetNextBeforeSavedAt(),
	}))
	if err != nil {
		t.Fatalf("ListDocumentHistory page2: %v", err)
	}
	if len(page2.Msg.GetItems()) != 2 || page2.Msg.GetItems()[0].GetId() != "hist_2" ||
		page2.Msg.GetItems()[1].GetId() != "hist_1" {
		t.Fatalf("page2 items = %+v", page2.Msg.GetItems())
	}
	if page2.Msg.GetNextBeforeId() != "hist_1" || page2.Msg.NextBeforeSavedAt == nil ||
		!page2.Msg.GetNextBeforeSavedAt().AsTime().Equal(h1SavedAt) {
		t.Fatalf("page2 cursor = %q/%v", page2.Msg.GetNextBeforeId(), page2.Msg.GetNextBeforeSavedAt())
	}
	page3, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId:    "doc_history",
		Limit:         &limit2,
		BeforeId:      stringPointer(page2.Msg.GetNextBeforeId()),
		BeforeSavedAt: page2.Msg.GetNextBeforeSavedAt(),
	}))
	if err != nil {
		t.Fatalf("ListDocumentHistory page3: %v", err)
	}
	if len(page3.Msg.GetItems()) != 0 || page3.Msg.NextBeforeId != nil {
		t.Fatalf("page3 = items:%+v cursor:%v", page3.Msg.GetItems(), page3.Msg.NextBeforeId)
	}

	// Cursor validation.
	_, err = alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "doc_history", BeforeId: stringPointer("hist_3"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "doc_history", BeforeSavedAt: timestamppb.New(h3SavedAt),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	zero := int32(0)
	_, err = alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "doc_history", Limit: &zero,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// GetDocumentHistoryItem: head and history row.
	headResp, err := alicePersonal.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "doc_history", HistoryId: "head",
	}))
	if err != nil {
		t.Fatalf("GetDocumentHistoryItem(head): %v", err)
	}
	headItem := headResp.Msg.GetItem()
	if headItem.GetId() != "head" || !headItem.GetIsCurrent() ||
		headItem.GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM ||
		!headItem.GetSavedAt().AsTime().Equal(headUpdatedAt) ||
		headItem.GetEditorData().AsMap()["root"] == nil {
		t.Fatalf("GetDocumentHistoryItem(head) = %+v", headItem)
	}
	histResp, err := alicePersonal.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "doc_history", HistoryId: "hist_2",
	}))
	if err != nil {
		t.Fatalf("GetDocumentHistoryItem(hist_2): %v", err)
	}
	histItem := histResp.Msg.GetItem()
	if histItem.GetId() != "hist_2" || histItem.GetIsCurrent() ||
		histItem.GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_AUTOSAVE ||
		!histItem.GetSavedAt().AsTime().Equal(h2SavedAt) ||
		histItem.GetEditorData().AsMap()["v"] != float64(2) {
		t.Fatalf("GetDocumentHistoryItem(hist_2) = %+v", histItem)
	}
	// Old row outside the 30-day window and unknown ids are NotFound.
	for _, historyID := range []string{"hist_old", "missing_hist"} {
		_, err := alicePersonal.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
			DocumentId: "doc_history", HistoryId: historyID,
		}))
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "document history not found" {
			t.Fatalf("GetDocumentHistoryItem(%s) message = %q", historyID, connectErr.Message())
		}
	}

	// Compare: two history rows and history vs head.
	compareResp, err := alicePersonal.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
		DocumentId: "doc_history", FromHistoryId: "hist_1", ToHistoryId: "hist_3",
	}))
	if err != nil {
		t.Fatalf("CompareDocumentHistoryItems: %v", err)
	}
	if compareResp.Msg.GetFrom().GetId() != "hist_1" ||
		compareResp.Msg.GetFrom().GetEditorData().AsMap()["v"] != float64(1) ||
		compareResp.Msg.GetTo().GetId() != "hist_3" ||
		compareResp.Msg.GetTo().GetEditorData().AsMap()["v"] != float64(3) {
		t.Fatalf("CompareDocumentHistoryItems = from:%+v to:%+v", compareResp.Msg.GetFrom(), compareResp.Msg.GetTo())
	}
	compareHead, err := alicePersonal.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
		DocumentId: "doc_history", FromHistoryId: "hist_3", ToHistoryId: "head",
	}))
	if err != nil {
		t.Fatalf("CompareDocumentHistoryItems(head): %v", err)
	}
	if compareHead.Msg.GetTo().GetId() != "head" || !compareHead.Msg.GetTo().GetIsCurrent() ||
		compareHead.Msg.GetTo().GetSaveSource() != knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_SYSTEM ||
		compareHead.Msg.GetTo().GetEditorData().AsMap()["root"] == nil {
		t.Fatalf("Compare head item = %+v", compareHead.Msg.GetTo())
	}
	_, err = alicePersonal.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
		DocumentId: "doc_history", FromHistoryId: "hist_1", ToHistoryId: "hist_old",
	}))
	connectErr := requireCode(t, err, connect.CodeNotFound)
	if connectErr.Message() != "document history not found" {
		t.Fatalf("Compare old message = %q", connectErr.Message())
	}

	// Missing/out-of-scope list returns an empty list, matching the baseline.
	for name, tc := range map[string]struct {
		server     testServer
		documentID string
	}{
		"missing doc":         {alicePersonal, "missing_doc"},
		"cross-user":          {alicePersonal, "doc_bob"},
		"cross-workspace":     {alicePersonal, "doc_ws2"},
		"personal from ws":    {aliceWS, "doc_history"},
		"other workspace":     {aliceWS, "doc_ws2"},
		"bob reads alice":     {bobPersonal, "doc_history"},
		"ws1 public from ws2": {carolWS2, "doc_ws1"},
	} {
		t.Run("empty list/"+name, func(t *testing.T) {
			resp, err := tc.server.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
				DocumentId: tc.documentID,
			}))
			if err != nil {
				t.Fatalf("ListDocumentHistory: %v", err)
			}
			if len(resp.Msg.GetItems()) != 0 ||
				resp.Msg.NextBeforeId != nil || resp.Msg.NextBeforeSavedAt != nil {
				t.Fatalf("items = %+v, cursor = %q/%v", resp.Msg.GetItems(), resp.Msg.GetNextBeforeId(), resp.Msg.GetNextBeforeSavedAt())
			}
		})
	}

	// Cross-user and cross-workspace GetHistoryItem/Compare return NotFound
	// with "document not found" (the document itself is out of scope).
	for name, tc := range map[string]struct {
		server     testServer
		documentID string
		historyID  string
	}{
		"alice reads bob":          {alicePersonal, "doc_bob", "hist_bob"},
		"alice ws reads bob":       {aliceWS, "doc_bob", "hist_bob"},
		"bob reads alice":          {bobPersonal, "doc_history", "hist_1"},
		"alice ws reads ws2":       {aliceWS, "doc_ws2", "hist_ws2"},
		"carol ws2 reads ws1":      {carolWS2, "doc_ws1", "hist_ws1"},
		"alice personal reads ws1": {alicePersonal, "doc_ws1", "hist_ws1"},
	} {
		t.Run("scope not found/"+name, func(t *testing.T) {
			_, err := tc.server.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
				DocumentId: tc.documentID, HistoryId: tc.historyID,
			}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "document not found" {
				t.Fatalf("GetDocumentHistoryItem message = %q", connectErr.Message())
			}
			_, err = tc.server.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: tc.documentID, FromHistoryId: tc.historyID, ToHistoryId: "head",
			}))
			connectErr = requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "document not found" {
				t.Fatalf("Compare message = %q", connectErr.Message())
			}
		})
	}

	// Workspace public history is visible inside the same workspace for both
	// the creator and another member, and head/history/compare work there.
	workspaceList, err := aliceWS.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_ws1"}))
	if err != nil {
		t.Fatalf("alice ws ListDocumentHistory(ws1): %v", err)
	}
	if len(workspaceList.Msg.GetItems()) != 2 ||
		workspaceList.Msg.GetItems()[0].GetId() != "head" ||
		workspaceList.Msg.GetItems()[1].GetId() != "hist_ws1" {
		t.Fatalf("alice ws list = %+v", workspaceList.Msg.GetItems())
	}
	wsItem, err := aliceWS.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "doc_ws1", HistoryId: "hist_ws1",
	}))
	if err != nil {
		t.Fatalf("alice ws GetDocumentHistoryItem(ws1): %v", err)
	}
	if wsItem.Msg.GetItem().GetEditorData().AsMap()["v"] != "ws1" {
		t.Fatalf("ws item = %+v", wsItem.Msg.GetItem())
	}
	wsCompare, err := aliceWS.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
		DocumentId: "doc_ws1", FromHistoryId: "hist_ws1", ToHistoryId: "head",
	}))
	if err != nil {
		t.Fatalf("alice ws CompareDocumentHistoryItems(ws1): %v", err)
	}
	if wsCompare.Msg.GetFrom().GetId() != "hist_ws1" || wsCompare.Msg.GetTo().GetId() != "head" {
		t.Fatalf("ws compare = %+v", wsCompare.Msg)
	}
	ws2List, err := carolWS2.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: "doc_ws2"}))
	if err != nil {
		t.Fatalf("carol ws2 ListDocumentHistory(ws2): %v", err)
	}
	if len(ws2List.Msg.GetItems()) != 2 || ws2List.Msg.GetItems()[1].GetId() != "hist_ws2" {
		t.Fatalf("carol ws2 list = %+v", ws2List.Msg.GetItems())
	}
}
