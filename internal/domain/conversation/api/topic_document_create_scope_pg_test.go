package api_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func apiAgentShareActor(
	t *testing.T,
	userID, workspaceID, agentID, shareID, visitorUserID string,
) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(
		principal,
		kernel.WithServerAttribution(agentID, &kernel.SpendOrigin{
			Trigger: "agent_share",
			AgentShare: &kernel.AgentShareVisitorIDs{
				AgentID:       agentID,
				ShareID:       shareID,
				VisitorUserID: visitorUserID,
			},
		}),
	)
	if err != nil {
		t.Fatalf("NewActorContext(agent share): %v", err)
	}
	return actor
}

func apiQueryIntContext(t *testing.T, ctx context.Context, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return count
}

func apiListTopicDocumentIDs(t *testing.T, items []*conversationv1.TopicDocument) []string {
	t.Helper()
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.GetId()
	}
	return ids
}

func TestTopicDocumentCreateDedupePaginationAndAgentShareScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice", "owner")
	insertWorkspaceMember(t, "ws1", "bob", "member")
	insertRawTopic(t, "tpc_pub", "alice", "ws1", "public", "", "Public topic")
	insertRawTopic(t, "tpc_other", "alice", "ws1", "public", "", "Other topic")
	insertRawTopic(t, "tpc_visitor", "alice", "ws1", "public", "bob", "Visitor topic")

	base := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_twin", Title: strPtr("Report"), Content: strPtr("Same body"),
		Description: strPtr("original"), FileType: "custom/document",
		Metadata: map[string]any{"owner": "alice"}, TotalCharCount: 9, TotalLineCount: 1,
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public",
		CreatedAt: base, UpdatedAt: base,
	})
	insertAPITopicDocument(t, "doc_twin", "tpc_pub", "alice", strPtr("ws1"), base)
	for i := 0; i < 4; i++ {
		docID := "doc_page_" + string(rune('a'+i))
		insertAPIDocument(t, apiDocumentFixture{
			ID: docID, Title: strPtr("Page " + docID), Content: strPtr("page"),
			FileType: "markdown", TotalCharCount: 4, TotalLineCount: 1,
			UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public",
			CreatedAt: base, UpdatedAt: base,
		})
		insertAPITopicDocument(t, docID, "tpc_pub", "alice", strPtr("ws1"),
			base.Add(time.Duration(i+1)*time.Minute))
	}

	// Two visitor topics' provenance records; only the exact visitor may see each.
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_share_bob", Title: strPtr("Bob share doc"), Content: strPtr("bob share"),
		FileType: "markdown", Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-1", "topicId": "tpc_visitor", "visitorUserId": "bob"}},
		TotalCharCount: 9, TotalLineCount: 1, UserID: "alice",
		WorkspaceID: strPtr("ws1"), Visibility: "public", CreatedAt: base, UpdatedAt: base,
	})
	insertAPITopicDocument(t, "doc_share_bob", "tpc_visitor", "alice", strPtr("ws1"), base)
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_share_carol", Title: strPtr("Carol share doc"), Content: strPtr("carol share"),
		FileType: "markdown", Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-1", "topicId": "tpc_visitor", "visitorUserId": "carol"}},
		TotalCharCount: 11, TotalLineCount: 1, UserID: "alice",
		WorkspaceID: strPtr("ws1"), Visibility: "public", CreatedAt: base, UpdatedAt: base,
	})
	insertAPITopicDocument(t, "doc_share_carol", "tpc_visitor", "alice", strPtr("ws1"), base)

	ctx := topicTestContext(t)
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	shareBob := startTopicServer(t, testDB, apiAgentShareActor(t, "alice", "ws1", "agt_share", "share-1", "bob"))
	shareCarol := startTopicServer(t, testDB, apiAgentShareActor(t, "alice", "ws1", "agt_share", "share-1", "carol"))

	// Equivalent plain-document kinds dedupe; the existing row is reused.
	before := apiQueryIntContext(t, ctx, `SELECT count(*) FROM documents`)
	deduped, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_pub", Title: "Report", Content: "Same body", Description: strPtr("ignored"),
		Type: strPtr("markdown"), Metadata: mustStruct(t, map[string]any{"owner": "forged"}),
	}))
	if err != nil || !deduped.Msg.GetIsDuplicate() || deduped.Msg.GetDocument().GetId() != "doc_twin" ||
		deduped.Msg.GetAssociation().GetDocumentId() != "doc_twin" {
		t.Fatalf("deduplicated CreateTopicDocument = %#v, %v", deduped, err)
	}
	if got := apiQueryIntContext(t, ctx, `SELECT count(*) FROM documents`); got != before {
		t.Fatalf("dedupe inserted a document: %d -> %d", before, got)
	}
	// A labelled kind is not answered by a plain-document row.
	noted, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_pub", Title: "Report", Content: "Same body", Description: strPtr("note desc"),
		Type: strPtr("note"), Metadata: mustStruct(t, map[string]any{
			"purpose": "note", "agentShare": map[string]any{"shareId": "forged"},
		}),
	}))
	if err != nil || noted.Msg.GetIsDuplicate() || noted.Msg.GetDocument().GetId() == "doc_twin" ||
		!strings.HasPrefix(noted.Msg.GetDocument().GetId(), "docs_") {
		t.Fatalf("note CreateTopicDocument = %#v, %v", noted, err)
	}
	noteDoc := noted.Msg.GetDocument()
	if noteDoc.GetFileType() != "note" || noteDoc.GetTitle() != "Report" ||
		noteDoc.GetContent() != "Same body" || noteDoc.GetDescription() != "note desc" ||
		noteDoc.GetTotalCharCount() != 9 || noteDoc.GetTotalLineCount() != 1 ||
		noteDoc.GetMetadata().GetFields()["purpose"].GetStringValue() != "note" ||
		noteDoc.GetMetadata().GetFields()["agentShare"] != nil {
		t.Fatalf("noted document projection = %#v", noteDoc)
	}
	if noted.Msg.GetAssociation().GetUserId() != "alice" ||
		noted.Msg.GetAssociation().GetWorkspaceId() != "ws1" {
		t.Fatalf("noted association = %#v", noted.Msg.GetAssociation())
	}
	if again, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_pub", Title: "Report", Content: "Same body", Type: strPtr("note"),
	})); err != nil || !again.Msg.GetIsDuplicate() || again.Msg.GetDocument().GetId() != noteDoc.GetId() {
		t.Fatalf("repeat note CreateTopicDocument = %#v, %v", again, err)
	}
	// A structured plan never reuses the plain row with the same text.
	plainForPlan, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_pub", Title: "Plan title", Content: "Plan body", Type: strPtr("markdown"),
	}))
	if err != nil || plainForPlan.Msg.GetIsDuplicate() {
		t.Fatalf("plain create for plan = %#v, %v", plainForPlan, err)
	}
	plan, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_pub", Title: "Plan title", Content: "Plan body", Type: strPtr("agent/plan"),
	}))
	if err != nil || plan.Msg.GetIsDuplicate() ||
		plan.Msg.GetDocument().GetId() == plainForPlan.Msg.GetDocument().GetId() {
		t.Fatalf("plan CreateTopicDocument = %#v, %v", plan, err)
	}
	if _, err := aliceWS.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_missing", Title: "x", Content: "y",
	})); err == nil {
		t.Fatal("CreateTopicDocument missing topic should fail")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// Pagination is stable across pages and preserves total/filter semantics.
	expectedTotal := apiQueryIntContext(t, ctx, `
		SELECT count(*)
		FROM topic_documents td
		INNER JOIN documents d ON d.id = td.document_id
		WHERE td.topic_id = 'tpc_pub'
			AND d.is_deleted IS NOT TRUE
			AND NOT COALESCE(d.metadata ? 'agentShare', false)`)
	var (
		cursor string
		seen   = map[string]bool{}
		pages  int
	)
	for {
		req := &conversationv1.ListTopicDocumentsRequest{TopicId: "tpc_pub", Limit: int32Ptr(2)}
		if cursor != "" {
			req.Cursor = &cursor
		}
		page, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(req))
		if err != nil {
			t.Fatalf("ListTopicDocuments page %d: %v", pages, err)
		}
		pages++
		if page.Msg.GetTotal() != int64(expectedTotal) {
			t.Fatalf("page total = %d, want %d", page.Msg.GetTotal(), expectedTotal)
		}
		if len(page.Msg.GetItems()) > 2 {
			t.Fatalf("page items = %d, want <= 2", len(page.Msg.GetItems()))
		}
		for _, item := range page.Msg.GetItems() {
			if seen[item.GetId()] {
				t.Fatalf("duplicate id %s across pages", item.GetId())
			}
			seen[item.GetId()] = true
		}
		if page.Msg.NextCursor == nil {
			break
		}
		if *page.Msg.NextCursor == "" {
			t.Fatal("empty next_cursor returned")
		}
		cursor = *page.Msg.NextCursor
	}
	if len(seen) != expectedTotal || pages < 2 {
		t.Fatalf("paged ids = %d, want %d (pages=%d)", len(seen), expectedTotal, pages)
	}
	noteType := "note"
	filtered, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_pub", Type: &noteType, Limit: int32Ptr(1),
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || len(filtered.Msg.GetItems()) != 1 ||
		filtered.Msg.GetItems()[0].GetId() != noteDoc.GetId() || filtered.Msg.NextCursor != nil {
		t.Fatalf("note filter list = %#v, %v", filtered, err)
	}
	if _, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_pub", Cursor: strPtr("not-a-cursor"),
	})); err == nil {
		t.Fatal("invalid cursor should fail")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	allDocs, err := aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_pub",
	}))
	if err != nil || len(allDocs.Msg.GetItems()) != expectedTotal || allDocs.Msg.GetTotal() != int64(expectedTotal) {
		t.Fatalf("unpaged list = %d/%d, %v", len(allDocs.Msg.GetItems()), allDocs.Msg.GetTotal(), err)
	}

	// Ordinary callers cannot see the visitor topic at all.
	_, err = aliceWS.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_visitor",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Agent-share scopes see only their own provenance tuple.
	bobList, err := shareBob.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_visitor",
	}))
	if err != nil || !reflect.DeepEqual(apiListTopicDocumentIDs(t, bobList.Msg.GetItems()), []string{"doc_share_bob"}) {
		t.Fatalf("bob agentShare list = %#v, %v", bobList, err)
	}
	carolList, err := shareCarol.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_visitor",
	}))
	if err != nil || !reflect.DeepEqual(apiListTopicDocumentIDs(t, carolList.Msg.GetItems()), []string{"doc_share_carol"}) {
		t.Fatalf("carol agentShare list = %#v, %v", carolList, err)
	}
	otherList, err := shareBob.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_other",
	}))
	if err != nil || len(otherList.Msg.GetItems()) != 0 || otherList.Msg.GetTotal() != 0 {
		t.Fatalf("bob agentShare other topic list = %#v, %v", otherList, err)
	}

	// Agent-share creation stamps server-owned provenance and dedupes.
	shareCreated, err := shareBob.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_visitor", Title: "Visitor note", Content: "visitor body", Type: strPtr("markdown"),
		Metadata: mustStruct(t, map[string]any{
			"purpose": "visitor",
			"agentShare": map[string]any{
				"shareId": "forged", "topicId": "forged", "visitorUserId": "forged",
			},
		}),
	}))
	if err != nil || shareCreated.Msg.GetIsDuplicate() {
		t.Fatalf("agentShare CreateTopicDocument = %#v, %v", shareCreated, err)
	}
	shareMeta := shareCreated.Msg.GetDocument().GetMetadata().GetFields()
	provenance := shareMeta["agentShare"].GetStructValue().GetFields()
	if shareMeta["purpose"].GetStringValue() != "visitor" ||
		provenance["shareId"].GetStringValue() != "share-1" ||
		provenance["topicId"].GetStringValue() != "tpc_visitor" ||
		provenance["visitorUserId"].GetStringValue() != "bob" {
		t.Fatalf("agentShare metadata = %v", shareMeta)
	}
	shareRepeat, err := shareBob.client.CreateTopicDocument(ctx, connect.NewRequest(&conversationv1.CreateTopicDocumentRequest{
		TopicId: "tpc_visitor", Title: "Visitor note", Content: "visitor body", Type: strPtr("markdown"),
	}))
	if err != nil || !shareRepeat.Msg.GetIsDuplicate() ||
		shareRepeat.Msg.GetDocument().GetId() != shareCreated.Msg.GetDocument().GetId() {
		t.Fatalf("repeat agentShare CreateTopicDocument = %#v, %v", shareRepeat, err)
	}
	bobListAfter, err := shareBob.client.ListTopicDocuments(ctx, connect.NewRequest(&conversationv1.ListTopicDocumentsRequest{
		TopicId: "tpc_visitor",
	}))
	if err != nil || bobListAfter.Msg.GetTotal() != 2 {
		t.Fatalf("bob list after create = %#v, %v", bobListAfter, err)
	}

	// ListDocumentTopics needs the topic to bind agentShare scope; ordinary
	// callers cannot discover agent-share docs.
	if resp, err := shareBob.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_share_bob", TopicId: strPtr("tpc_visitor"),
	})); err != nil || !reflect.DeepEqual(resp.Msg.GetTopicIds(), []string{"tpc_visitor"}) {
		t.Fatalf("agentShare ListDocumentTopics = %#v, %v", resp, err)
	}
	if _, err := shareBob.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_share_bob",
	})); err == nil {
		t.Fatal("agentShare ListDocumentTopics without topicId should fail")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if resp, err := aliceWS.client.ListDocumentTopics(ctx, connect.NewRequest(&conversationv1.ListDocumentTopicsRequest{
		DocumentId: "doc_share_bob",
	})); err != nil || len(resp.Msg.GetTopicIds()) != 0 {
		t.Fatalf("ordinary ListDocumentTopics agentShare doc = %#v, %v", resp, err)
	}
}
