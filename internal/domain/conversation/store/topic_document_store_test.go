package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicDocumentStoreAssociateGetListDisassociateAndScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")

	insertTopicRow(t, topicFixture{ID: "tpc_personal", UserID: "alice", Favorite: boolPtr(false), Title: ptr("Personal topic")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws_pub", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws_priv", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("private")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws_bob", UserID: "bob", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws2", UserID: "carol", Favorite: boolPtr(false), WorkspaceID: ptr("ws2"), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_trashed", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public"), IsDeleted: boolPtr(true)})
	insertTopicRow(t, topicFixture{ID: "tpc_visitor", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public"), SenderID: ptr("visitor")})

	at := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	insertDocumentRow(t, documentFixture{
		ID: "doc_personal", Title: ptr("Personal doc"), Content: ptr("personal body"),
		UserID: "alice", WorkspaceID: nil, Visibility: "private", Metadata: map[string]any{"k": "v"},
		TotalCharCount: 13, TotalLineCount: 1, CreatedAt: at, UpdatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws_public", Title: ptr("Public doc"), Content: ptr("public body"),
		Description: ptr("description"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"owner": "alice"}, TotalCharCount: 11, TotalLineCount: 1,
		CreatedAt: at, UpdatedAt: at.Add(time.Hour),
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws_private_owner", Title: ptr("Owner private doc"), Content: ptr("secret"),
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "private",
		TotalCharCount: 6, TotalLineCount: 1, CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws_private_bob", Title: ptr("Bob private doc"), Content: ptr("bob secret"),
		UserID: "bob", WorkspaceID: ptr("ws1"), Visibility: "private",
		TotalCharCount: 9, TotalLineCount: 1, CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws_public_bob", Title: ptr("Bob public doc"), Content: ptr("bob public"),
		UserID: "bob", WorkspaceID: ptr("ws1"), Visibility: "public",
		TotalCharCount: 9, TotalLineCount: 1, CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_agent_share", Title: ptr("Share doc"), Content: ptr("share"),
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata:       map[string]any{"agentShare": map[string]any{"shareId": "s1"}},
		TotalCharCount: 5, TotalLineCount: 1, CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_trashed", Title: ptr("Trashed doc"), Content: ptr("trash"),
		UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", IsDeleted: boolPtr(true),
		TotalCharCount: 5, TotalLineCount: 1, CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws2", Title: ptr("WS2 doc"), Content: ptr("ws2"),
		UserID: "carol", WorkspaceID: ptr("ws2"), Visibility: "public",
		TotalCharCount: 3, TotalLineCount: 1, CreatedAt: at,
	})

	clock := at
	ctx := testContext(t)
	alicePersonal := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", Clock: func() time.Time { return clock },
	})
	aliceWS := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})
	bobWS := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})
	carolWS2 := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws2"), Clock: func() time.Time { return clock },
	})

	// Personal association round trip and idempotency.
	personalAssoc, err := alicePersonal.Associate(ctx, "doc_personal", "tpc_personal")
	if err != nil {
		t.Fatalf("personal Associate: %v", err)
	}
	if personalAssoc.DocumentID != "doc_personal" || personalAssoc.TopicID != "tpc_personal" ||
		personalAssoc.UserID != "alice" || personalAssoc.WorkspaceID != nil ||
		!personalAssoc.CreatedAt.Equal(at) {
		t.Fatalf("personal association = %#v", personalAssoc)
	}
	clock = at.Add(time.Minute)
	dup, err := alicePersonal.Associate(ctx, "doc_personal", "tpc_personal")
	if err != nil || dup.DocumentID != "doc_personal" || !dup.CreatedAt.Equal(at) {
		t.Fatalf("idempotent Associate = %#v, %v", dup, err)
	}
	// Personal scope cannot see workspace rows and vice versa.
	if rec, err := aliceWS.GetAssociation(ctx, "doc_personal", "tpc_personal"); err != nil || rec != nil {
		t.Fatalf("workspace GetAssociation personal row = %#v, %v", rec, err)
	}
	if _, err := aliceWS.Associate(ctx, "doc_personal", "tpc_ws_pub"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("workspace Associate personal document = %v, want ErrDocumentNotFound", err)
	}
	if _, err := alicePersonal.Associate(ctx, "doc_ws_public", "tpc_personal"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("personal Associate workspace document = %v, want ErrDocumentNotFound", err)
	}
	if _, err := alicePersonal.Associate(ctx, "doc_personal", "tpc_ws_pub"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("personal Associate workspace topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := alicePersonal.Associate(ctx, "doc_personal", "tpc_missing"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("Associate missing topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := alicePersonal.Associate(ctx, "doc_missing", "tpc_personal"); !errors.Is(err, store.ErrDocumentNotFound) {
		t.Fatalf("Associate missing document = %v, want ErrDocumentNotFound", err)
	}
	if _, err := alicePersonal.Associate(ctx, "  ", "tpc_personal"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Associate blank document = %v, want ErrInvalidInput", err)
	}

	// Workspace associations: public topic + visible docs; hidden docs/topics rejected.
	clock = at
	assocPublic, err := aliceWS.Associate(ctx, "doc_ws_public", "tpc_ws_pub")
	if err != nil {
		t.Fatalf("workspace Associate public doc: %v", err)
	}
	if assocPublic.WorkspaceID == nil || *assocPublic.WorkspaceID != "ws1" || assocPublic.UserID != "alice" {
		t.Fatalf("workspace association = %#v", assocPublic)
	}
	clock = at.Add(time.Minute)
	if _, err := aliceWS.Associate(ctx, "doc_ws_private_owner", "tpc_ws_pub"); err != nil {
		t.Fatalf("associate own private doc: %v", err)
	}
	clock = at.Add(2 * time.Minute)
	if _, err := aliceWS.Associate(ctx, "doc_ws_public_bob", "tpc_ws_pub"); err != nil {
		t.Fatalf("associate teammate public doc: %v", err)
	}
	for _, tc := range []struct {
		name     string
		store    *store.TopicDocumentStore
		document string
		topic    string
		want     error
	}{
		{"agent share doc", aliceWS, "doc_agent_share", "tpc_ws_pub", store.ErrDocumentNotFound},
		{"trashed doc", aliceWS, "doc_trashed", "tpc_ws_pub", store.ErrDocumentNotFound},
		{"other workspace doc", aliceWS, "doc_ws2", "tpc_ws_pub", store.ErrDocumentNotFound},
		{"teammate private doc", aliceWS, "doc_ws_private_bob", "tpc_ws_pub", store.ErrDocumentNotFound},
		{"other workspace topic", aliceWS, "doc_ws_public", "tpc_ws2", store.ErrTopicNotFound},
		{"trashed topic", aliceWS, "doc_ws_public", "tpc_trashed", store.ErrTopicNotFound},
		{"visitor topic", aliceWS, "doc_ws_public", "tpc_visitor", store.ErrTopicNotFound},
		{"private topic teammate", bobWS, "doc_ws_public_bob", "tpc_ws_priv", store.ErrTopicNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.store.Associate(ctx, tc.document, tc.topic); !errors.Is(err, tc.want) {
				t.Fatalf("Associate = %v, want %v", err, tc.want)
			}
		})
	}

	// ListByTopic: ordered association desc + document id asc, fields + metadata.
	docs, err := aliceWS.FindByTopicID(ctx, "tpc_ws_pub", nil)
	if err != nil {
		t.Fatalf("FindByTopicID: %v", err)
	}
	gotIDs := make([]string, len(docs))
	for i, doc := range docs {
		gotIDs[i] = doc.ID
	}
	if !reflect.DeepEqual(gotIDs, []string{"doc_ws_public_bob", "doc_ws_private_owner", "doc_ws_public"}) {
		t.Fatalf("FindByTopicID ids = %v", gotIDs)
	}
	if docs[2].Title == nil || *docs[2].Title != "Public doc" ||
		docs[2].Content == nil || *docs[2].Content != "public body" ||
		docs[2].Description == nil || *docs[2].Description != "description" ||
		docs[2].FileType != "markdown" || docs[2].TotalCharCount != 11 || docs[2].TotalLineCount != 1 ||
		docs[2].Metadata["owner"] != "alice" || !docs[2].AssociatedAt.Equal(at) ||
		!docs[2].CreatedAt.Equal(at) || !docs[2].UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("public doc projection = %#v", docs[2])
	}
	// Bob sees the shared public docs but not alice's private doc.
	bobDocs, err := bobWS.FindByTopicID(ctx, "tpc_ws_pub", nil)
	if err != nil {
		t.Fatalf("bob FindByTopicID: %v", err)
	}
	bobIDs := make([]string, len(bobDocs))
	for i, doc := range bobDocs {
		bobIDs[i] = doc.ID
	}
	if !reflect.DeepEqual(bobIDs, []string{"doc_ws_public_bob", "doc_ws_public"}) {
		t.Fatalf("bob FindByTopicID ids = %v", bobIDs)
	}
	// Flipping a shared document to private removes it from teammates' list.
	execSQL(t, `UPDATE documents SET visibility = 'private' WHERE id = 'doc_ws_public'`)
	afterFlip, err := bobWS.FindByTopicID(ctx, "tpc_ws_pub", nil)
	if err != nil {
		t.Fatalf("bob FindByTopicID after flip: %v", err)
	}
	if len(afterFlip) != 1 || afterFlip[0].ID != "doc_ws_public_bob" {
		t.Fatalf("bob docs after flip = %#v", afterFlip)
	}
	execSQL(t, `UPDATE documents SET visibility = 'public' WHERE id = 'doc_ws_public'`)

	// Type filter uses baseline plain-document equivalence.
	for _, fixture := range []documentFixture{
		{ID: "doc_type_markdown", Title: ptr("md"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "markdown"},
		{ID: "doc_type_custom", Title: ptr("custom"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "custom/document"},
		{ID: "doc_type_agent_doc", Title: ptr("agentdoc"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "agent/document"},
		{ID: "doc_type_mime", Title: ptr("mime"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "text/markdown"},
		{ID: "doc_type_note", Title: ptr("note"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "note"},
		{ID: "doc_type_report", Title: ptr("report"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "report"},
		{ID: "doc_type_plan", Title: ptr("plan"), UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public", FileType: "agent/plan"},
	} {
		insertDocumentRow(t, fixture)
		if _, err := aliceWS.Associate(ctx, fixture.ID, "tpc_ws_bob"); err != nil {
			t.Fatalf("associate type fixture %s: %v", fixture.ID, err)
		}
	}
	filteredIDs := func(filter *string) []string {
		t.Helper()
		records, err := aliceWS.FindByTopicID(ctx, "tpc_ws_bob", filter)
		if err != nil {
			t.Fatalf("FindByTopicID filter: %v", err)
		}
		ids := make([]string, len(records))
		for i, rec := range records {
			ids[i] = rec.ID
		}
		return ids
	}
	md := "markdown"
	mdIDs := filteredIDs(&md)
	for _, want := range []string{"doc_type_markdown", "doc_type_custom", "doc_type_agent_doc", "doc_type_mime"} {
		found := false
		for _, id := range mdIDs {
			if id == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("markdown filter = %v, missing %s", mdIDs, want)
		}
	}
	if len(mdIDs) != 4 {
		t.Fatalf("markdown filter = %v, want 4 docs", mdIDs)
	}
	note := "note"
	if ids := filteredIDs(&note); !reflect.DeepEqual(ids, []string{"doc_type_note"}) {
		t.Fatalf("note filter = %v", ids)
	}
	plan := "agent/plan"
	if ids := filteredIDs(&plan); !reflect.DeepEqual(ids, []string{"doc_type_plan"}) {
		t.Fatalf("plan filter = %v", ids)
	}
	unknown := "application/unknown"
	if ids := filteredIDs(&unknown); len(ids) != 0 {
		t.Fatalf("unknown filter = %v", ids)
	}

	if _, err := aliceWS.FindByTopicID(ctx, "tpc_missing", nil); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("FindByTopicID missing topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := bobWS.FindByTopicID(ctx, "tpc_ws_priv", nil); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("FindByTopicID private topic = %v, want ErrTopicNotFound", err)
	}

	// GetAssociation visibility and cross-scope.
	if rec, err := aliceWS.GetAssociation(ctx, "doc_ws_private_owner", "tpc_ws_pub"); err != nil || rec == nil || rec.DocumentID != "doc_ws_private_owner" {
		t.Fatalf("GetAssociation own private doc = %#v, %v", rec, err)
	}
	if rec, err := bobWS.GetAssociation(ctx, "doc_ws_private_owner", "tpc_ws_pub"); err != nil || rec != nil {
		t.Fatalf("bob GetAssociation hidden private doc = %#v, %v", rec, err)
	}
	if rec, err := aliceWS.GetAssociation(ctx, "doc_missing", "tpc_ws_pub"); err != nil || rec != nil {
		t.Fatalf("GetAssociation missing = %#v, %v", rec, err)
	}

	// FindTopicIDsByDocumentID across topics, hidden/cross user returns empty.
	assoc2, err := aliceWS.Associate(ctx, "doc_ws_public_bob", "tpc_ws_priv")
	if err != nil || assoc2 == nil {
		t.Fatalf("associate public doc to private topic: %v", err)
	}
	topicIDs, err := aliceWS.FindTopicIDsByDocumentID(ctx, "doc_ws_public_bob")
	if err != nil {
		t.Fatalf("FindTopicIDsByDocumentID: %v", err)
	}
	if !reflect.DeepEqual(topicIDs, []string{"tpc_ws_priv", "tpc_ws_pub"}) {
		t.Fatalf("topic ids = %v", topicIDs)
	}
	if ids, err := bobWS.FindTopicIDsByDocumentID(ctx, "doc_ws_private_owner"); err != nil || len(ids) != 0 {
		t.Fatalf("bob doc topics hidden private doc = %v, %v", ids, err)
	}
	if ids, err := carolWS2.FindTopicIDsByDocumentID(ctx, "doc_ws_public"); err != nil || len(ids) != 0 {
		t.Fatalf("cross workspace doc topics = %v, %v", ids, err)
	}

	// Disassociate scope + idempotency.
	if deleted, err := bobWS.Disassociate(ctx, "doc_ws_private_owner", "tpc_ws_pub"); err != nil || deleted != 0 {
		t.Fatalf("bob Disassociate hidden private doc = %d, %v", deleted, err)
	}
	if deleted, err := aliceWS.Disassociate(ctx, "doc_ws_public_bob", "tpc_ws_pub"); err != nil || deleted != 1 {
		t.Fatalf("Disassociate = %d, %v", deleted, err)
	}
	if deleted, err := aliceWS.Disassociate(ctx, "doc_ws_public_bob", "tpc_ws_pub"); err != nil || deleted != 0 {
		t.Fatalf("Disassociate again = %d, %v", deleted, err)
	}
	if rec, err := aliceWS.GetAssociation(ctx, "doc_ws_public_bob", "tpc_ws_pub"); err != nil || rec != nil {
		t.Fatalf("GetAssociation after disassociate = %#v, %v", rec, err)
	}

	// Bulk delete helpers scope to visible rows and cascade on FK deletes.
	if deleted, err := bobWS.DeleteByTopicID(ctx, "tpc_ws_pub"); err != nil || deleted != 1 {
		t.Fatalf("bob DeleteByTopicID (visible document associations only) = %d, %v", deleted, err)
	}
	if rec, err := aliceWS.GetAssociation(ctx, "doc_ws_private_owner", "tpc_ws_pub"); err != nil || rec == nil {
		t.Fatalf("alice private association after bob bulk delete = %#v, %v", rec, err)
	}
	if deleted, err := aliceWS.DeleteByDocumentID(ctx, "doc_ws_public_bob"); err != nil || deleted != 1 {
		t.Fatalf("DeleteByDocumentID = %d, %v", deleted, err)
	}

	// Topic delete cascades associations; document delete cascades too.
	if _, err := alicePersonal.Associate(ctx, "doc_personal", "tpc_ws2"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("setup cross scope expected")
	}
	execSQL(t, `DELETE FROM topics WHERE id = 'tpc_personal'`)
	if deleted, err := alicePersonal.Disassociate(ctx, "doc_personal", "tpc_personal"); err != nil || deleted != 0 {
		t.Fatalf("association after topic delete = %d, %v", deleted, err)
	}
	if _, err := aliceWS.Associate(ctx, "doc_type_note", "tpc_ws_bob"); err != nil {
		t.Fatalf("associate note doc for cascade: %v", err)
	}
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_type_note'`)
	if rec, err := aliceWS.GetAssociation(ctx, "doc_type_note", "tpc_ws_bob"); err != nil || rec != nil {
		t.Fatalf("association after document delete = %#v, %v", rec, err)
	}
	var remaining int
	if err := testDB.QueryRow(`SELECT count(*) FROM topic_documents WHERE document_id = 'doc_type_note'`).Scan(&remaining); err != nil {
		t.Fatalf("count after document delete: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining associations after document delete = %d", remaining)
	}

	// Nil DB error.
	if _, err := (&store.TopicDocumentStore{}).Associate(ctx, "doc", "tpc"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB Associate = %v, want ErrNilDB", err)
	}
}
