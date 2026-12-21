package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func requireConnectMessage(t *testing.T, err error, code connect.Code, message string) {
	t.Helper()
	connectErr := requireCode(t, err, code)
	if connectErr.Message() != message {
		t.Fatalf("message = %q, want %q", connectErr.Message(), message)
	}
}

func TestDocumentReadAuthzPG(t *testing.T) {
	writeResetDB(t)
	for _, userID := range []string{"alice", "bob", "carol", "dave", "eve"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")
	writeInsertMember(t, "ws_1", "alice", "owner")
	writeInsertMember(t, "ws_1", "bob", "member")
	writeInsertMember(t, "ws_1", "dave", "viewer")
	writeInsertMember(t, "ws_2", "carol", "owner")

	insertKnowledgeBaseFixture(t, "kb_open", "alice", "ws_1", "public", "", false)
	insertKnowledgeBaseFixture(t, "kb_restricted", "alice", "ws_1", "public", "", false)
	writeInsertPermission(t, "ws_1", "knowledgeBase", "kb_restricted", "use", "", "alice")

	insertFileFixture(t, "file_open", "alice", "ws_1", "public", false)
	insertFileFixture(t, "file_restricted", "alice", "ws_1", "public", false)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_open', 'file_open', 'alice', 'ws_1'),
		       ('kb_restricted', 'file_restricted', 'alice', 'ws_1')`)

	now := time.Now().UTC().Truncate(time.Microsecond)
	publicBody := "public body"
	privateAliceBody := "alice secret"
	privateBobBody := "bob secret"
	restrictedBody := "restricted body"
	restrictedFileBody := "restricted file body"
	restrictedOpenFileBody := "open but restricted file"
	ws2Body := "ws2 body"
	personalBody := "personal body"
	shareBody := "share secret"

	insertDocumentRow(t, documentRowSeed{
		ID: "docs_public", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		KnowledgeBaseID: "kb_open", FileID: "file_open", FileType: "custom/document",
		Title: "Public", Content: &publicBody, Slug: "public-slug",
		Source: "https://example.test/public", SourceType: "web",
		UpdatedAt: &now, CreatedAt: &now,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_private_alice", UserID: "alice", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Alice private", Content: &privateAliceBody,
		Slug: "alice-private-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_private_bob", UserID: "bob", WorkspaceID: "ws_1", Visibility: "private",
		FileType: "custom/document", Title: "Bob private", Content: &privateBobBody,
		Slug: "bob-private-slug",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_restricted", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		KnowledgeBaseID: "kb_restricted", FileType: "custom/document",
		Title: "Restricted", Content: &restrictedBody,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_restricted_file", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileID: "file_restricted", FileType: "custom/document",
		Title: "Restricted via file", Content: &restrictedFileBody,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_restricted_open_file", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		KnowledgeBaseID: "kb_open", FileID: "file_restricted", FileType: "custom/document",
		Title: "Open KB restricted file", Content: &restrictedOpenFileBody,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_ws2", UserID: "carol", WorkspaceID: "ws_2", Visibility: "public",
		FileType: "custom/document", Title: "WS2", Content: &ws2Body,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_personal", UserID: "alice", Visibility: "private",
		FileType: "custom/document", Title: "Personal", Content: &personalBody,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_bob_personal", UserID: "bob", Visibility: "private",
		FileType: "custom/document", Title: "Bob personal",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_share", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Share provenance", Content: &shareBody,
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "docs_trashed", UserID: "alice", WorkspaceID: "ws_1", Visibility: "public",
		FileType: "custom/document", Title: "Trashed", Content: &shareBody,
		IsDeleted: &trashed,
	})

	// Workspace-wide view access still lets members view; the private doc is
	// denied by visibility and non-members remain rejected by membership.
	writeInsertPermission(t, "ws_1", "document", "docs_public", "view", "", "alice")

	histSavedAt := now.Add(-time.Hour)
	insertDocumentHistoryRow(t, "hist_public", "docs_public", "alice", "ws_1",
		map[string]any{"v": "public"}, "manual", histSavedAt, []string{"alice"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_restricted", "docs_restricted", "alice", "ws_1",
		map[string]any{"v": "restricted"}, "manual", histSavedAt, []string{"alice"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_private_bob", "docs_private_bob", "bob", "ws_1",
		map[string]any{"v": "bob"}, "manual", histSavedAt, []string{"bob"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_ws2", "docs_ws2", "carol", "ws_2",
		map[string]any{"v": "ws2"}, "manual", histSavedAt, []string{"carol"}, nil, nil)
	insertDocumentHistoryRow(t, "hist_personal", "docs_personal", "alice", "",
		map[string]any{"v": "personal"}, "manual", histSavedAt, []string{"alice"}, nil, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	handler := api.NewKnowledgeBaseHandler(testDB)
	alicePersonal := startServer(t, handler, browserActor(t, "alice", ""))
	aliceWS := startServer(t, handler, browserActor(t, "alice", "ws_1"))
	bobWS := startServer(t, handler, browserActor(t, "bob", "ws_1"))
	bobPersonal := startServer(t, handler, browserActor(t, "bob", ""))
	daveWS := startServer(t, handler, browserActor(t, "dave", "ws_1"))
	eveWS := startServer(t, handler, browserActor(t, "eve", "ws_1"))
	carolWS2 := startServer(t, handler, browserActor(t, "carol", "ws_2"))

	// --- GetDocument allowed reads ---

	for name, tc := range map[string]struct {
		server testServer
		id     string
		body   string
	}{
		"alice owner public":                 {aliceWS, "docs_public", publicBody},
		"bob member public":                  {bobWS, "docs_public", publicBody},
		"dave viewer public":                 {daveWS, "docs_public", publicBody},
		"alice own private":                  {aliceWS, "docs_private_alice", privateAliceBody},
		"bob own private":                    {bobWS, "docs_private_bob", privateBobBody},
		"alice personal":                     {alicePersonal, "docs_personal", personalBody},
		"alice creator restricted":           {aliceWS, "docs_restricted", restrictedBody},
		"alice creator restricted file":      {aliceWS, "docs_restricted_file", restrictedFileBody},
		"alice creator open+restricted file": {aliceWS, "docs_restricted_open_file", restrictedOpenFileBody},
		"carol ws2 public":                   {carolWS2, "docs_ws2", ws2Body},
	} {
		t.Run("allowed/"+name, func(t *testing.T) {
			resp, err := tc.server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: tc.id}))
			if err != nil {
				t.Fatalf("GetDocument(%s): %v", tc.id, err)
			}
			if resp.Msg.GetDocument().GetContent() != tc.body {
				t.Fatalf("GetDocument(%s) content = %q, want %q", tc.id, resp.Msg.GetDocument().GetContent(), tc.body)
			}
		})
	}

	// --- GetDocument forbidden / invisible ---

	for name, tc := range map[string]struct {
		server testServer
		id     string
	}{
		"other member private": {aliceWS, "docs_private_bob"},
		"member private other": {bobWS, "docs_private_alice"},
		"non member public":    {eveWS, "docs_public"},
	} {
		t.Run("forbidden/"+name, func(t *testing.T) {
			resp, err := tc.server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: tc.id}))
			if resp != nil {
				t.Fatal("forbidden GetDocument returned a response")
			}
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"You do not have permission to view this document")
		})
	}

	for name, tc := range map[string]struct {
		server testServer
		id     string
	}{
		"cross workspace":         {aliceWS, "docs_ws2"},
		"workspace from personal": {alicePersonal, "docs_public"},
		"personal from workspace": {aliceWS, "docs_personal"},
		"cross personal":          {bobPersonal, "docs_personal"},
		"agent share provenance":  {aliceWS, "docs_share"},
		"trashed":                 {aliceWS, "docs_trashed"},
		"missing":                 {aliceWS, "missing_doc"},
	} {
		t.Run("notfound/"+name, func(t *testing.T) {
			resp, err := tc.server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: tc.id}))
			if resp != nil {
				t.Fatal("not-found GetDocument returned a response")
			}
			requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
		})
	}

	// --- Restricted knowledge-base content guard ---

	for _, id := range []string{
		"docs_restricted", "docs_restricted_file", "docs_restricted_open_file",
	} {
		for name, server := range map[string]testServer{"bob member": bobWS, "dave viewer": daveWS} {
			t.Run("restricted-read/"+name+"/"+id, func(t *testing.T) {
				resp, err := server.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: id}))
				if resp != nil {
					t.Fatal("restricted GetDocument returned content")
				}
				requireConnectMessage(t, err, connect.CodePermissionDenied,
					"Only knowledge base managers can view this document")
			})
		}
	}
	if _, err := carolWS2.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "docs_restricted"})); err == nil {
		// Cross-workspace restricted doc stays invisible to ws_2 callers.
		t.Fatal("carol ws2 read ws1 restricted doc")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := daveWS.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "docs_ws2"})); err == nil {
		t.Fatal("ws1 viewer read ws2 doc")
	} else {
		requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	}

	// --- History read permissions ---

	for name, tc := range map[string]struct {
		server testServer
		docID  string
	}{
		"bob member public":        {bobWS, "docs_public"},
		"dave viewer public":       {daveWS, "docs_public"},
		"alice owner public":       {aliceWS, "docs_public"},
		"alice creator restricted": {aliceWS, "docs_restricted"},
	} {
		t.Run("history-list/"+name, func(t *testing.T) {
			resp, err := tc.server.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
				DocumentId: tc.docID,
			}))
			if err != nil {
				t.Fatalf("ListDocumentHistory(%s): %v", tc.docID, err)
			}
			if len(resp.Msg.GetItems()) == 0 || resp.Msg.GetItems()[0].GetId() != "head" {
				t.Fatalf("ListDocumentHistory(%s) items = %+v", tc.docID, resp.Msg.GetItems())
			}
		})
	}

	for name, tc := range map[string]struct {
		server testServer
		docID  string
	}{
		"other member private": {aliceWS, "docs_private_bob"},
		"member private other": {bobWS, "docs_private_alice"},
		"non member public":    {eveWS, "docs_public"},
	} {
		t.Run("history-forbidden/"+name, func(t *testing.T) {
			_, err := tc.server.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
				DocumentId: tc.docID,
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"You do not have permission to view this document")
			_, err = tc.server.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
				DocumentId: tc.docID, HistoryId: "head",
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"You do not have permission to view this document")
			_, err = tc.server.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: tc.docID, FromHistoryId: "head", ToHistoryId: "head",
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"You do not have permission to view this document")
			_, err = tc.server.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: tc.docID, EditorData: writeValidEditorJSON,
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"You do not have permission to view this document")
		})
	}

	for _, id := range []string{"docs_restricted", "docs_restricted_file", "docs_restricted_open_file"} {
		t.Run("history-restricted/"+id, func(t *testing.T) {
			_, err := bobWS.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{DocumentId: id}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"Only knowledge base managers can view this document")
			_, err = bobWS.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
				DocumentId: id, HistoryId: "head",
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"Only knowledge base managers can view this document")
			_, err = bobWS.client.CompareDocumentHistoryItems(ctx, connect.NewRequest(&knowledgev1.CompareDocumentHistoryItemsRequest{
				DocumentId: id, FromHistoryId: "head", ToHistoryId: "head",
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"Only knowledge base managers can view this document")
			_, err = bobWS.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
				DocumentId: id, EditorData: writeValidEditorJSON,
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"Only knowledge base managers can view this document")
			_, err = bobWS.client.SnapshotPageVersion(ctx, connect.NewRequest(&knowledgev1.SnapshotPageVersionRequest{
				DocumentId: id,
				SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
			}))
			requireConnectMessage(t, err, connect.CodePermissionDenied,
				"Only knowledge base managers can view this document")
		})
	}
	historyCountBefore := writeCount(t, `SELECT count(*) FROM document_histories`)

	// Restricted history is readable by the KB creator.
	restrictedHist, err := aliceWS.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "docs_restricted", HistoryId: "hist_restricted",
	}))
	if err != nil {
		t.Fatalf("alice restricted history: %v", err)
	}
	if restrictedHist.Msg.GetItem().GetEditorData().AsMap()["v"] != "restricted" {
		t.Fatalf("restricted history item = %+v", restrictedHist.Msg.GetItem())
	}

	// Workspace member can save history for a public document; non-members and
	// other members' private documents are denied.
	if _, err := bobWS.client.SaveDocumentHistory(ctx, connect.NewRequest(&knowledgev1.SaveDocumentHistoryRequest{
		DocumentId: "docs_public", EditorData: writeValidEditorJSON,
		SaveSource: knowledgev1.DocumentHistorySaveSource_DOCUMENT_HISTORY_SAVE_SOURCE_MANUAL,
	})); err != nil {
		t.Fatalf("bob save public history: %v", err)
	}

	// Cross-workspace and missing history reads keep their empty/not-found
	// semantics instead of probing another workspace.
	if resp, err := aliceWS.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "docs_ws2",
	})); err != nil || len(resp.Msg.GetItems()) != 0 {
		t.Fatalf("cross-workspace history list = (%+v, %v), want empty", resp.Msg.GetItems(), err)
	}
	_, err = aliceWS.client.GetDocumentHistoryItem(ctx, connect.NewRequest(&knowledgev1.GetDocumentHistoryItemRequest{
		DocumentId: "docs_ws2", HistoryId: "hist_ws2",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	if resp, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "missing_doc",
	})); err != nil || len(resp.Msg.GetItems()) != 0 {
		t.Fatalf("missing history list = (%+v, %v), want empty", resp.Msg.GetItems(), err)
	}
	if resp, err := aliceWS.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "docs_trashed",
	})); err != nil || len(resp.Msg.GetItems()) != 0 {
		t.Fatalf("trashed history list = (%+v, %v), want empty", resp.Msg.GetItems(), err)
	}

	// --- QueryDocuments restricted-KB exclusion and membership ---

	bobQuery, err := bobWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("bob QueryDocuments: %v", err)
	}
	assertStringSet(t, "bob workspace query", queryIDs(bobQuery.Msg), []string{
		"docs_public", "docs_private_bob",
	})
	if bobQuery.Msg.GetTotal() != 2 {
		t.Fatalf("bob workspace query total = %d, want 2", bobQuery.Msg.GetTotal())
	}

	aliceQuery, err := aliceWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("alice QueryDocuments: %v", err)
	}
	assertStringSet(t, "alice workspace query", queryIDs(aliceQuery.Msg), []string{
		"docs_public", "docs_private_alice", "docs_restricted",
		"docs_restricted_file", "docs_restricted_open_file",
	})
	if aliceQuery.Msg.GetTotal() != 5 {
		t.Fatalf("alice workspace query total = %d, want 5", aliceQuery.Msg.GetTotal())
	}

	daveQuery, err := daveWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{}))
	if err != nil {
		t.Fatalf("dave QueryDocuments: %v", err)
	}
	assertStringSet(t, "dave workspace query", queryIDs(daveQuery.Msg), []string{"docs_public"})

	if _, err := eveWS.client.QueryDocuments(ctx, connect.NewRequest(&knowledgev1.QueryDocumentsRequest{})); err == nil {
		t.Fatal("non-member QueryDocuments succeeded")
	} else {
		requireConnectMessage(t, err, connect.CodePermissionDenied,
			"You do not have permission to view this resource")
	}

	// Non-member breadcrumb and restricted KB names stay closed.
	if _, err := eveWS.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "public-slug"})); err == nil {
		t.Fatal("non-member GetFolderBreadcrumb succeeded")
	} else {
		requireConnectMessage(t, err, connect.CodePermissionDenied,
			"You do not have permission to view this resource")
	}
	if resp, err := aliceWS.client.GetFolderBreadcrumb(ctx, connect.NewRequest(&knowledgev1.GetFolderBreadcrumbRequest{Slug: "public-slug"})); err != nil ||
		len(resp.Msg.GetItems()) != 1 || resp.Msg.GetItems()[0].GetId() != "docs_public" {
		t.Fatalf("alice breadcrumb = (%+v, %v)", resp, err)
	}

	// The denied restricted save/snapshot attempts above must not have written
	// history rows (only the allowed bob save added one).
	if after := writeCount(t, `SELECT count(*) FROM document_histories`); after != historyCountBefore+1 {
		t.Fatalf("document_histories count = %d, want %d", after, historyCountBefore+1)
	}

	// Personal scope remains owner-only and never probes workspace permissions.
	if resp, err := alicePersonal.client.ListDocumentHistory(ctx, connect.NewRequest(&knowledgev1.ListDocumentHistoryRequest{
		DocumentId: "docs_personal",
	})); err != nil || len(resp.Msg.GetItems()) == 0 || resp.Msg.GetItems()[1].GetId() != "hist_personal" {
		t.Fatalf("alice personal history = (%+v, %v)", resp, err)
	}
	if _, err := bobPersonal.client.GetDocument(ctx, connect.NewRequest(&knowledgev1.GetDocumentRequest{Id: "docs_bob_personal"})); err != nil {
		t.Fatalf("bob personal GetDocument: %v", err)
	}
}
