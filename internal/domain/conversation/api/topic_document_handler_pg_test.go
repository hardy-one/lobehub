package api_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func apiTopicDocumentIDs(t *testing.T, topicID string) []string {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(),
		`SELECT document_id FROM topic_documents WHERE topic_id = $1 ORDER BY document_id`, topicID)
	if err != nil {
		t.Fatalf("query topic documents: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			t.Fatalf("scan topic document id: %v", scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate topic document ids: %v", err)
	}
	return ids
}

func TestTopicDocumentHandlerAssociateListDisassociateAndScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertAPIWorkspaceMember(t, "ws1", "alice")
	insertAPIWorkspaceMember(t, "ws1", "bob")

	insertRawTopic(t, "tpc_personal", "alice", "", "", "", "Personal topic")
	insertRawTopic(t, "tpc_ws_pub", "alice", "ws1", "public", "", "Public topic")
	insertRawTopic(t, "tpc_ws_priv", "alice", "ws1", "private", "", "Private topic")
	insertRawTopic(t, "tpc_ws_bob", "bob", "ws1", "public", "", "Bob topic")
	insertRawTopic(t, "tpc_ws2", "carol", "ws2", "public", "", "WS2 topic")
	insertRawTopic(t, "tpc_ws_order", "alice", "ws1", "public", "", "Order topic")
	insertRawTopic(t, "tpc_visitor", "alice", "ws1", "public", "visitor-1", "Visitor topic")
	insertRawTopic(t, "tpc_trashed", "alice", "ws1", "public", "", "Trashed topic")
	execSQL(t, `UPDATE topics SET is_deleted = true WHERE id = 'tpc_trashed'`)

	base := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_personal", Title: strPtr("Personal doc"), Content: strPtr("personal body"),
		Description: strPtr("personal description"), FileType: "markdown",
		Metadata: map[string]any{"k": "v"}, TotalCharCount: 13, TotalLineCount: 1,
		UserID: "alice", Visibility: "private", CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_ws_public", Title: strPtr("Public doc"), Content: strPtr("public body"),
		Description: strPtr("public description"), FileType: "markdown",
		Metadata: map[string]any{"owner": "alice"}, TotalCharCount: 11, TotalLineCount: 1,
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public",
		CreatedAt: base, UpdatedAt: base.Add(time.Hour),
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_ws_private", Title: strPtr("Alice private doc"), Content: strPtr("alice secret"),
		FileType: "note", TotalCharCount: 12, TotalLineCount: 1,
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "private",
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_ws_bob_private", Title: strPtr("Bob private doc"), Content: strPtr("bob secret"),
		FileType: "report", TotalCharCount: 10, TotalLineCount: 1,
		UserID: "bob", WorkspaceID: strPtr("ws1"), Visibility: "private",
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_ws_bob_public", Title: strPtr("Bob public doc"), Content: strPtr("bob public"),
		FileType: "custom/document", TotalCharCount: 10, TotalLineCount: 1,
		UserID: "bob", WorkspaceID: strPtr("ws1"), Visibility: "public",
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_agent_share", Title: strPtr("Share doc"), Content: strPtr("share"),
		FileType: "markdown", Metadata: map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
		TotalCharCount: 5, TotalLineCount: 1,
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public",
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_trashed", Title: strPtr("Trashed doc"), Content: strPtr("trash"),
		FileType: "markdown", TotalCharCount: 5, TotalLineCount: 1,
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public", IsDeleted: boolPtr(true),
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_ws2", Title: strPtr("WS2 doc"), Content: strPtr("ws2"),
		FileType: "markdown", TotalCharCount: 3, TotalLineCount: 1,
		UserID: "carol", WorkspaceID: strPtr("ws2"), Visibility: "public",
		CreatedAt: base, UpdatedAt: base,
	})
	for _, fixture := range []apiDocumentFixture{
		{ID: "doc_type_agent_doc", Title: strPtr("agent doc"), FileType: "agent/document", UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public"},
		{ID: "doc_type_mime", Title: strPtr("mime doc"), FileType: "text/markdown", UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public"},
		{ID: "doc_type_report", Title: strPtr("report doc"), FileType: "report", UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public"},
		{ID: "doc_type_plan", Title: strPtr("plan doc"), FileType: "agent/plan", UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public"},
	} {
		insertAPIDocument(t, fixture)
	}

	// Seed ordered associations on tpc_ws_order with explicit times.
	insertAPITopicDocument(t, "doc_ws_public", "tpc_ws_order", "alice", strPtr("ws1"), base)
	insertAPITopicDocument(t, "doc_ws_bob_public", "tpc_ws_order", "alice", strPtr("ws1"), base.Add(time.Minute))
	insertAPITopicDocument(t, "doc_ws_private", "tpc_ws_order", "alice", strPtr("ws1"), base.Add(2*time.Minute))

	ctx := topicTestContext(t)
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	carolWS2 := startTopicServer(t, testDB, testActor(t, "carol", "ws2"))
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""))
	forgedBobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""), withRequestHeaders(map[string]string{
		"X-User-Id": "alice", "X-Workspace-Id": "ws1",
	}))

	// Personal association round trip + field mapping.
	personalResp, err := alicePersonal.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
		TopicId: "tpc_personal", DocumentId: "doc_personal",
	}))
	if err != nil {
		t.Fatalf("personal AssociateTopicDocument: %v", err)
	}
	personalAssoc := personalResp.Msg.GetAssociation()
	if personalAssoc.GetDocumentId() != "doc_personal" || personalAssoc.GetTopicId() != "tpc_personal" ||
		personalAssoc.GetUserId() != "alice" || personalAssoc.WorkspaceId != nil ||
		personalAssoc.GetCreatedAt() == nil {
		t.Fatalf("personal association = %#v", personalAssoc)
	}
	dupResp, err := alicePersonal.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
		TopicId: "tpc_personal", DocumentId: "doc_personal",
	}))
	if err != nil || !dupResp.Msg.GetAssociation().GetCreatedAt().AsTime().Equal(personalAssoc.GetCreatedAt().AsTime()) {
		t.Fatalf("idempotent Associate = %#v, %v", dupResp, err)
	}
	listPersonal, err := alicePersonal.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_personal",
	}))
	if err != nil {
		t.Fatalf("personal ListTopicDocuments: %v", err)
	}
	if listPersonal.Msg.GetTotal() != 1 || len(listPersonal.Msg.GetItems()) != 1 {
		t.Fatalf("personal list = %#v", listPersonal.Msg)
	}
	personalDoc := listPersonal.Msg.GetItems()[0]
	if personalDoc.GetId() != "doc_personal" || personalDoc.GetTitle() != "Personal doc" ||
		personalDoc.GetContent() != "personal body" || personalDoc.GetDescription() != "personal description" ||
		personalDoc.GetFileType() != "markdown" || personalDoc.GetTotalCharCount() != 13 ||
		personalDoc.GetTotalLineCount() != 1 ||
		personalDoc.GetMetadata().GetFields()["k"].GetStringValue() != "v" ||
		personalDoc.GetCreatedAt().AsTime().Format(time.RFC3339) != base.Format(time.RFC3339) ||
		personalDoc.GetUpdatedAt().AsTime().Format(time.RFC3339) != base.Format(time.RFC3339) ||
		personalDoc.GetAssociatedAt().AsTime().Format(time.RFC3339) != personalAssoc.GetCreatedAt().AsTime().Format(time.RFC3339) {
		t.Fatalf("personal document projection = %#v", personalDoc)
	}
	gotPersonal, err := alicePersonal.client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
		TopicId: "tpc_personal", DocumentId: "doc_personal",
	}))
	if err != nil || gotPersonal.Msg.GetAssociation().GetDocumentId() != "doc_personal" {
		t.Fatalf("personal GetTopicDocument = %#v, %v", gotPersonal, err)
	}
	if _, err := alicePersonal.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{TopicId: "tpc_ws_pub"})); err == nil {
		t.Fatal("personal ListTopicDocuments workspace topic should fail")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	_, err = alicePersonal.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
		TopicId: "tpc_personal", DocumentId: "doc_ws_public",
	}))
	connectErr := requireCode(t, err, connect.CodeNotFound)
	if connectErr.Message() != "document not found" {
		t.Fatalf("personal workspace doc message = %q", connectErr.Message())
	}
	_, err = aliceWS.client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
		TopicId: "tpc_personal", DocumentId: "doc_personal",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Workspace associations and cross-surface listing.
	wsAssocResp, err := aliceWS.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_ws_public",
	}))
	if err != nil || wsAssocResp.Msg.GetAssociation().GetWorkspaceId() != "ws1" ||
		wsAssocResp.Msg.GetAssociation().GetUserId() != "alice" {
		t.Fatalf("workspace Associate = %#v, %v", wsAssocResp, err)
	}
	for _, docID := range []string{"doc_ws_private", "doc_ws_bob_public", "doc_type_agent_doc", "doc_type_mime"} {
		if _, err := aliceWS.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
			TopicId: "tpc_ws_pub", DocumentId: docID,
		})); err != nil {
			t.Fatalf("associate %s: %v", docID, err)
		}
	}
	// bob associates his own private report document (visible to bob only).
	if _, err := bobWS.client.AssociateTopicDocument(ctx, connect.NewRequest(&conversationv1.AssociateTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_ws_bob_private",
	})); err != nil {
		t.Fatalf("bob associate own private doc: %v", err)
	}

	orderResp, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_order",
	}))
	if err != nil {
		t.Fatalf("ListTopicDocuments order: %v", err)
	}
	orderIDs := make([]string, len(orderResp.Msg.GetItems()))
	for i, item := range orderResp.Msg.GetItems() {
		orderIDs[i] = item.GetId()
	}
	if !reflect.DeepEqual(orderIDs, []string{"doc_ws_private", "doc_ws_bob_public", "doc_ws_public"}) ||
		orderResp.Msg.GetTotal() != 3 {
		t.Fatalf("ordered topic documents = %v total=%d", orderIDs, orderResp.Msg.GetTotal())
	}

	bobListResp, err := bobWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub",
	}))
	if err != nil {
		t.Fatalf("bob ListTopicDocuments: %v", err)
	}
	bobIDs := make([]string, len(bobListResp.Msg.GetItems()))
	for i, item := range bobListResp.Msg.GetItems() {
		bobIDs[i] = item.GetId()
	}
	if len(bobIDs) != 5 {
		t.Fatalf("bob visible docs = %v, want 5", bobIDs)
	}
	for _, hidden := range []string{"doc_ws_private", "doc_agent_share", "doc_trashed"} {
		for _, id := range bobIDs {
			if id == hidden {
				t.Fatalf("bob list leaked hidden doc %s: %v", hidden, bobIDs)
			}
		}
	}
	// Flipping shared doc to private removes it from teammates' list.
	execSQL(t, `UPDATE documents SET visibility = 'private' WHERE id = 'doc_ws_public'`)
	bobAfterFlip, err := bobWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub",
	}))
	if err != nil {
		t.Fatalf("bob list after flip: %v", err)
	}
	for _, item := range bobAfterFlip.Msg.GetItems() {
		if item.GetId() == "doc_ws_public" {
			t.Fatal("bob list still includes doc flipped private")
		}
	}
	execSQL(t, `UPDATE documents SET visibility = 'public' WHERE id = 'doc_ws_public'`)

	// Type filter equivalence (alice sees markdown-family docs incl. shared custom/agent/text kinds).
	markdownType := "markdown"
	mdResp, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub", Type: &markdownType,
	}))
	if err != nil {
		t.Fatalf("filter markdown: %v", err)
	}
	mdIDs := make([]string, len(mdResp.Msg.GetItems()))
	for i, item := range mdResp.Msg.GetItems() {
		mdIDs[i] = item.GetId()
	}
	wantMarkdown := map[string]bool{
		"doc_ws_public": true, "doc_ws_bob_public": true,
		"doc_type_agent_doc": true, "doc_type_mime": true,
	}
	if len(mdIDs) != len(wantMarkdown) {
		t.Fatalf("markdown filter ids = %v, want %v", mdIDs, wantMarkdown)
	}
	for _, id := range mdIDs {
		if !wantMarkdown[id] {
			t.Fatalf("markdown filter unexpected id %s: %v", id, mdIDs)
		}
	}
	noteType := "note"
	noteResp, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub", Type: &noteType,
	}))
	if err != nil || len(noteResp.Msg.GetItems()) != 1 ||
		noteResp.Msg.GetItems()[0].GetId() != "doc_ws_private" {
		t.Fatalf("filter note = %#v, %v", noteResp, err)
	}
	reportType := "report"
	reportResp, err := bobWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub", Type: &reportType,
	}))
	if err != nil || len(reportResp.Msg.GetItems()) != 1 || reportResp.Msg.GetItems()[0].GetId() != "doc_ws_bob_private" {
		t.Fatalf("bob report filter = %#v, %v", reportResp, err)
	}
	planType := "agent/plan"
	if resp, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_pub", Type: &planType,
	})); err != nil || len(resp.Msg.GetItems()) != 0 {
		t.Fatalf("plan filter on unassociated plan = %#v, %v", resp, err)
	}

	// Scope/visibility/missing error mapping for associate and read.
	for _, tc := range []struct {
		name   string
		server topicTestServer
		req    *conversationv1.AssociateTopicDocumentRequest
		want   string
	}{
		{"agent share document", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_pub", DocumentId: "doc_agent_share"}, "document not found"},
		{"trashed document", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_pub", DocumentId: "doc_trashed"}, "document not found"},
		{"other workspace document", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_pub", DocumentId: "doc_ws2"}, "document not found"},
		{"teammate private document", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_pub", DocumentId: "doc_ws_bob_private"}, "document not found"},
		{"missing document", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_pub", DocumentId: "doc_missing"}, "document not found"},
		{"missing topic", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_missing", DocumentId: "doc_ws_public"}, "topic not found"},
		{"private topic teammate", bobWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws_priv", DocumentId: "doc_ws_public"}, "topic not found"},
		{"trashed topic", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_trashed", DocumentId: "doc_ws_public"}, "topic not found"},
		{"visitor topic", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_visitor", DocumentId: "doc_ws_public"}, "topic not found"},
		{"cross workspace topic", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_ws2", DocumentId: "doc_ws_public"}, "topic not found"},
		{"personal topic in workspace", aliceWS, &conversationv1.AssociateTopicDocumentRequest{TopicId: "tpc_personal", DocumentId: "doc_personal"}, "topic not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.server.client.AssociateTopicDocument(ctx, connect.NewRequest(tc.req))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != tc.want {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.want)
			}
		})
	}
	for name, server := range map[string]topicTestServer{
		"bob workspace":         bobWS,
		"carol other workspace": carolWS2,
		"alice personal":        alicePersonal,
		"bob personal":          bobPersonal,
		"forged bob personal":   forgedBobPersonal,
	} {
		t.Run("Get hidden association "+name, func(t *testing.T) {
			var topicID, docID string
			if name == "bob workspace" || name == "carol other workspace" || name == "alice personal" || name == "bob personal" || name == "forged bob personal" {
				topicID, docID = "tpc_ws_pub", "doc_ws_private"
			}
			_, err := server.client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
				TopicId: topicID, DocumentId: docID,
			}))
			requireCode(t, err, connect.CodeNotFound)
		})
	}
	if _, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{TopicId: "tpc_missing"})); err == nil {
		t.Fatal("ListTopicDocuments missing topic should fail")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bobWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{TopicId: "tpc_ws_priv"})); err == nil {
		t.Fatal("ListTopicDocuments private topic should fail")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// ListDocumentTopics reverse query respecting document visibility/scope.
	topicsResp, err := aliceWS.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_ws_bob_public",
	}))
	if err != nil {
		t.Fatalf("ListDocumentTopics: %v", err)
	}
	if !reflect.DeepEqual(topicsResp.Msg.GetTopicIds(), []string{"tpc_ws_order", "tpc_ws_pub"}) {
		t.Fatalf("doc topics = %v", topicsResp.Msg.GetTopicIds())
	}
	if resp, err := aliceWS.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_ws_bob_private",
	})); err != nil || len(resp.Msg.GetTopicIds()) != 0 {
		t.Fatalf("alice doc topics hidden bob private = %v, %v", resp, err)
	}
	if resp, err := carolWS2.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_ws_public",
	})); err != nil || len(resp.Msg.GetTopicIds()) != 0 {
		t.Fatalf("cross workspace doc topics = %v, %v", resp, err)
	}
	if resp, err := bobPersonal.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_ws_public",
	})); err != nil || len(resp.Msg.GetTopicIds()) != 0 {
		t.Fatalf("personal doc topics workspace doc = %v, %v", resp, err)
	}

	// Disassociate: idempotent, hidden doc returns 0.
	disResp, err := aliceWS.client.DisassociateTopicDocument(ctx, connect.NewRequest(&conversationv1.DisassociateTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_type_mime",
	}))
	if err != nil || disResp.Msg.GetDeleted() != 1 {
		t.Fatalf("Disassociate = %#v, %v", disResp, err)
	}
	againResp, err := aliceWS.client.DisassociateTopicDocument(ctx, connect.NewRequest(&conversationv1.DisassociateTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_type_mime",
	}))
	if err != nil || againResp.Msg.GetDeleted() != 0 {
		t.Fatalf("Disassociate again = %#v, %v", againResp, err)
	}
	hiddenDisResp, err := bobWS.client.DisassociateTopicDocument(ctx, connect.NewRequest(&conversationv1.DisassociateTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_ws_private",
	}))
	if err != nil || hiddenDisResp.Msg.GetDeleted() != 0 {
		t.Fatalf("Disassociate hidden doc = %#v, %v", hiddenDisResp, err)
	}
	_, err = aliceWS.client.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
		TopicId: "tpc_ws_pub", DocumentId: "doc_type_mime",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Cascade on topic delete and document delete.
	if _, err := aliceWS.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: "tpc_ws_pub"})); err != nil {
		t.Fatalf("DeleteTopic cascade: %v", err)
	}
	if ids := apiTopicDocumentIDs(t, "tpc_ws_pub"); len(ids) != 0 {
		t.Fatalf("associations remaining after topic delete = %v", ids)
	}
	_, err = aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{TopicId: "tpc_ws_pub"}))
	requireCode(t, err, connect.CodeNotFound)
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_ws_public'`)
	remainingResp, err := aliceWS.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_ws_public",
	}))
	if err != nil || len(remainingResp.Msg.GetTopicIds()) != 0 {
		t.Fatalf("doc topics after doc delete = %#v, %v", remainingResp, err)
	}
	// Other topic associations survive the document delete.
	stillOrdered, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_ws_order",
	}))
	if err != nil || len(stillOrdered.Msg.GetItems()) != 2 {
		t.Fatalf("order topic after doc delete = %#v, %v", stillOrdered, err)
	}
}
