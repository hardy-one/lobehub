package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
	knowledgecore "github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestTopicDocumentStoreCreateTwinPaginationAndAgentShareScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws1", "bob", "member")
	insertTopicRow(t, topicFixture{
		ID: "tpc_ws", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("public"),
		Favorite: boolPtr(false), Title: ptr("WS topic"),
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_other", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("public"),
		Favorite: boolPtr(false), Title: ptr("Other topic"),
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_visitor", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("public"),
		Favorite: boolPtr(false), SenderID: ptr("bob"), Title: ptr("Visitor topic"),
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_personal", UserID: "alice", Favorite: boolPtr(false), Title: ptr("Personal topic"),
	})

	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	insertDocumentRow(t, documentFixture{
		ID: "doc_twin", Title: ptr("Report"), Content: ptr("Same body"), FileType: "custom/document",
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", TotalCharCount: 9,
		TotalLineCount: 1, CreatedAt: base, UpdatedAt: base,
	})
	insertTopicDocumentRow(t, "doc_twin", "tpc_ws", "alice", ptr("ws1"), base)
	insertDocumentRow(t, documentFixture{
		ID: "doc_plan", Title: ptr("Report"), Content: ptr("Same body"), FileType: "agent/plan",
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", TotalCharCount: 9,
		TotalLineCount: 1, CreatedAt: base, UpdatedAt: base,
	})
	insertTopicDocumentRow(t, "doc_plan", "tpc_ws", "alice", ptr("ws1"), base)

	// Pagination fixtures: same associated_at exercises the document-id tiebreak.
	for i, createdAt := range []time.Time{
		base.Add(3 * time.Minute), base.Add(2 * time.Minute), base.Add(2 * time.Minute), base.Add(time.Minute),
	} {
		docID := []string{"doc_page_a", "doc_page_b", "doc_page_c", "doc_page_d"}[i]
		insertDocumentRow(t, documentFixture{
			ID: docID, Title: ptr("Page " + docID), Content: ptr("page"), FileType: "markdown",
			UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", CreatedAt: base,
			UpdatedAt: base,
		})
		insertTopicDocumentRow(t, docID, "tpc_ws", "alice", ptr("ws1"), createdAt)
	}

	// Agent-share docs: one exact match and wrong share/topic/visitor variants.
	provenance := map[string]any{
		"agentShare": map[string]any{
			"shareId": "share-1", "topicId": "tpc_visitor", "visitorUserId": "bob",
		},
	}
	insertDocumentRow(t, documentFixture{
		ID: "doc_share", Title: ptr("Share doc"), Content: ptr("share"), FileType: "markdown",
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", Metadata: provenance,
		CreatedAt: base, UpdatedAt: base,
	})
	insertTopicDocumentRow(t, "doc_share", "tpc_visitor", "alice", ptr("ws1"), base)
	for _, variant := range []struct {
		id   string
		meta map[string]any
	}{
		{"doc_share_wrong_share", map[string]any{"agentShare": map[string]any{
			"shareId": "other", "topicId": "tpc_visitor", "visitorUserId": "bob"}}},
		{"doc_share_wrong_topic", map[string]any{"agentShare": map[string]any{
			"shareId": "share-1", "topicId": "tpc_other", "visitorUserId": "bob"}}},
		{"doc_share_wrong_visitor", map[string]any{"agentShare": map[string]any{
			"shareId": "share-1", "topicId": "tpc_visitor", "visitorUserId": "carol"}}},
	} {
		insertDocumentRow(t, documentFixture{
			ID: variant.id, Title: ptr(variant.id), Content: ptr("share"), FileType: "markdown",
			UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", Metadata: variant.meta,
			CreatedAt: base, UpdatedAt: base,
		})
		insertTopicDocumentRow(t, variant.id, "tpc_visitor", "alice", ptr("ws1"), base)
	}

	clock := base.Add(time.Hour)
	ctx := testContext(t)
	aliceWS := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})

	// Twin lookup: equivalent plain kinds match; labelled/structured kinds stay distinct.
	twin, err := aliceWS.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{
		TopicID: "tpc_ws", Title: "Report", Content: "Same body", FileType: "markdown",
	})
	if err != nil || twin == nil || twin.ID != "doc_twin" {
		t.Fatalf("FindVerbatimTwin markdown = %#v, %v", twin, err)
	}
	if twin, err := aliceWS.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{
		TopicID: "tpc_ws", Title: "Report", Content: "Same body", FileType: "note",
	}); err != nil || twin != nil {
		t.Fatalf("FindVerbatimTwin note = %#v, %v", twin, err)
	}
	if twin, err := aliceWS.FindVerbatimTwin(ctx, store.FindTopicDocumentTwinParams{
		TopicID: "tpc_ws", Title: "Report", Content: "Same body", FileType: "agent/plan",
	}); err != nil || twin == nil || twin.ID != "doc_plan" {
		t.Fatalf("FindVerbatimTwin plan = %#v, %v", twin, err)
	}

	beforeCount := queryInt(t, `SELECT count(*) FROM documents`)
	created, err := aliceWS.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: "tpc_ws", Title: "Report", Content: "Same body", FileType: "markdown",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "forged"}},
	})
	if err != nil || created == nil || !created.IsDuplicate || created.Document.ID != "doc_twin" ||
		created.Association == nil || created.Association.DocumentID != "doc_twin" {
		t.Fatalf("deduplicated Create = %#v, %v", created, err)
	}
	if got := queryInt(t, `SELECT count(*) FROM documents`); got != beforeCount {
		t.Fatalf("deduplicated Create inserted a row: count %d -> %d", beforeCount, got)
	}

	// A new note preserves UTF-16 baseline stats and strips forged provenance.
	createdNote, err := aliceWS.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: "tpc_ws", Title: "New note", Content: "hi😀\nline", FileType: "note",
		Description: ptr("desc"), Metadata: map[string]any{
			"k": "v", "agentShare": map[string]any{"shareId": "forged"},
		},
	})
	if err != nil || createdNote.IsDuplicate || createdNote.Document.ID == "" {
		t.Fatalf("Create note = %#v, %v", createdNote, err)
	}
	if createdNote.Document.Metadata["k"] != "v" {
		t.Fatalf("created metadata = %#v", createdNote.Document.Metadata)
	}
	if _, forged := createdNote.Document.Metadata["agentShare"]; forged {
		t.Fatalf("forged agentShare leaked into ordinary document: %#v", createdNote.Document.Metadata)
	}
	var (
		charCount, lineCount int
		userID, workspaceID  string
		visibility           string
	)
	if err := testDB.QueryRowContext(ctx, `
		SELECT total_char_count, total_line_count, user_id, workspace_id, visibility
		FROM documents WHERE id = $1`, createdNote.Document.ID).
		Scan(&charCount, &lineCount, &userID, &workspaceID, &visibility); err != nil {
		t.Fatalf("load created document: %v", err)
	}
	if charCount != 9 || lineCount != 2 || userID != "alice" || workspaceID != "ws1" || visibility != "public" {
		t.Fatalf("created row stats = chars %d lines %d user %s ws %s vis %s",
			charCount, lineCount, userID, workspaceID, visibility)
	}
	if got := queryInt(t, `SELECT count(*) FROM topic_documents WHERE document_id = $1 AND topic_id = 'tpc_ws'`, createdNote.Document.ID); got != 1 {
		t.Fatalf("created association count = %d", got)
	}
	// Repeating the note write reuses it.
	again, err := aliceWS.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: "tpc_ws", Title: "New note", Content: "hi😀\nline", FileType: "note",
	})
	if err != nil || !again.IsDuplicate || again.Document.ID != createdNote.Document.ID {
		t.Fatalf("repeat note Create = %#v, %v", again, err)
	}

	// Pagination: order (associated_at DESC, id ASC), 2 per page, stable cursor.
	page1, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_ws", Limit: 2})
	if err != nil || len(page1.Items) != 2 || page1.NextCursor == "" || page1.Total != 7 {
		t.Fatalf("ListByTopic page1 = %#v, %v", page1, err)
	}
	if page1.Items[0].ID != createdNote.Document.ID || page1.Items[1].ID != "doc_page_a" {
		t.Fatalf("page1 ids = %s,%s", page1.Items[0].ID, page1.Items[1].ID)
	}
	page2, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{
		TopicID: "tpc_ws", Limit: 2, Cursor: page1.NextCursor,
	})
	if err != nil || len(page2.Items) != 2 || page2.Items[0].ID != "doc_page_b" || page2.Items[1].ID != "doc_page_c" {
		t.Fatalf("page2 = %#v, %v", page2, err)
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, pageErr := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{
			TopicID: "tpc_ws", Limit: 2, Cursor: cursor,
		})
		if pageErr != nil {
			t.Fatalf("paged list: %v", pageErr)
		}
		for _, item := range page.Items {
			if seen[item.ID] {
				t.Fatalf("duplicate document id %s across pages", item.ID)
			}
			seen[item.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 7 {
		t.Fatalf("paged total = %d, want 7", len(seen))
	}
	// Unpaginated compatibility wrapper still returns every matching row.
	all, err := aliceWS.FindByTopicID(ctx, "tpc_ws", nil)
	if err != nil || len(all) != len(seen) {
		t.Fatalf("FindByTopicID = %d rows, %v; paged %d", len(all), err, len(seen))
	}
	if _, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_ws", Cursor: "bad"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid cursor error = %v", err)
	}
	if _, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_ws", Limit: store.MaxTopicDocumentListLimit + 1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("oversized limit error = %v", err)
	}

	// Agent-share scope isolates the visitor topic and its provenance.
	shareScope := knowledgecore.AgentShareDocumentAccessScope("share-1", "tpc_visitor", "bob")
	shareAlice := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), AccessScope: shareScope,
		Clock: func() time.Time { return clock },
	})
	sharePage, err := shareAlice.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_visitor"})
	if err != nil || len(sharePage.Items) != 1 || sharePage.Items[0].ID != "doc_share" {
		t.Fatalf("agentShare ListByTopic = %#v, %v", sharePage, err)
	}
	if got, err := shareAlice.FindTopicIDsByDocumentID(ctx, "doc_share"); err != nil || !reflect.DeepEqual(got, []string{"tpc_visitor"}) {
		t.Fatalf("agentShare FindTopicIDsByDocumentID = %v, %v", got, err)
	}
	if got, err := shareAlice.FindTopicIDsByDocumentID(ctx, "doc_share_wrong_visitor"); err != nil || len(got) != 0 {
		t.Fatalf("agentShare wrong-visitor topic ids = %v, %v", got, err)
	}
	// Ordinary scope cannot see the visitor topic or its provenance documents.
	if _, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_visitor"}); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("ordinary visitor topic error = %v", err)
	}
	// An agentShare store is pinned to its topic.
	if _, err := shareAlice.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_other"}); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("agentShare other topic error = %v", err)
	}
	// Wrong scope variants see only their own provenance tuple, never doc_share.
	for _, tc := range []struct {
		scope  knowledgecore.DocumentAccessScope
		expect string
	}{
		{knowledgecore.AgentShareDocumentAccessScope("other", "tpc_visitor", "bob"), "doc_share_wrong_share"},
		{knowledgecore.AgentShareDocumentAccessScope("share-1", "tpc_visitor", "carol"), "doc_share_wrong_visitor"},
	} {
		wrong := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
			UserID: "alice", WorkspaceID: ptr("ws1"), AccessScope: tc.scope,
		})
		page, err := wrong.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_visitor"})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != tc.expect {
			t.Fatalf("wrong agentShare scope %+v list = %#v, %v", tc.scope, page, err)
		}
	}
	// Creation in agentShare scope stamps server-owned provenance and dedupes.
	shareCreated, err := shareAlice.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: "tpc_visitor", Title: "Visitor note", Content: "visitor body",
		FileType: "markdown", Metadata: map[string]any{
			"purpose": "visitor",
			"agentShare": map[string]any{
				"shareId": "forged", "topicId": "forged", "visitorUserId": "forged",
			},
		},
	})
	if err != nil || shareCreated.IsDuplicate {
		t.Fatalf("agentShare Create = %#v, %v", shareCreated, err)
	}
	provenanceMap, ok := shareCreated.Document.Metadata["agentShare"].(map[string]any)
	if !ok || provenanceMap["shareId"] != "share-1" || provenanceMap["topicId"] != "tpc_visitor" ||
		provenanceMap["visitorUserId"] != "bob" || shareCreated.Document.Metadata["purpose"] != "visitor" {
		t.Fatalf("agentShare created metadata = %#v", shareCreated.Document.Metadata)
	}
	shareAgain, err := shareAlice.Create(ctx, store.CreateTopicDocumentInput{
		TopicID: "tpc_visitor", Title: "Visitor note", Content: "visitor body", FileType: "markdown",
	})
	if err != nil || !shareAgain.IsDuplicate || shareAgain.Document.ID != shareCreated.Document.ID {
		t.Fatalf("agentShare repeat Create = %#v, %v", shareAgain, err)
	}
	if page, err := aliceWS.ListByTopic(ctx, store.ListTopicDocumentsParams{TopicID: "tpc_ws"}); err != nil || page.Total != 7 {
		t.Fatalf("ordinary list after agentShare create = %#v, %v", page, err)
	}
}
