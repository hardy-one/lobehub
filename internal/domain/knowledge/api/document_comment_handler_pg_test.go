package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
)

func TestDocumentCommentServicePG(t *testing.T) {
	resetSocialDB(t)
	for _, user := range [][4]string{
		{"alice", "alice_u", "Alice", "alice.png"},
		{"bob", "bob_u", "Bob", "bob.png"},
		{"dave", "dave_u", "Dave", "dave.png"},
		{"carol", "carol_u", "Carol", "carol.png"},
	} {
		socialInsertUser(t, user[0], user[1], user[2], user[3])
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	socialInsertMember(t, "ws1", "alice", "owner")
	socialInsertMember(t, "ws1", "bob", "member")
	socialInsertMember(t, "ws1", "dave", "viewer")
	socialInsertMember(t, "ws2", "carol", "owner")

	body := "document body"
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_pub", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Public Doc", Content: &body,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_priv_bob", UserID: "bob", WorkspaceID: "ws1", Visibility: "private",
		FileType: "custom/document", Title: "Bob Private",
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_ws2", UserID: "carol", WorkspaceID: "ws2", Visibility: "public",
		FileType: "custom/document", Title: "WS2",
	})
	trashed := true
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_trashed", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Trashed", IsDeleted: &trashed,
	})
	insertDocumentRow(t, documentRowSeed{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: "ws1", Visibility: "public",
		FileType: "custom/document", Title: "Agent share",
		Metadata: map[string]any{"agentShare": map[string]any{
			"shareId": "share-a", "topicId": "topic-a", "visitorUserId": "visitor-a",
		}},
	})

	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	opts := []api.SocialOption{api.WithSocialClock(clock)}
	alice := startSocialServer(t, testDB, browserActor(t, "alice", "ws1"), opts...)
	bob := startSocialServer(t, testDB, browserActor(t, "bob", "ws1"), opts...)
	dave := startSocialServer(t, testDB, browserActor(t, "dave", "ws1"), opts...)
	carol := startSocialServer(t, testDB, browserActor(t, "carol", "ws2"), opts...)
	eve := startSocialServer(t, testDB, browserActor(t, "eve", "ws1"), opts...)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	editor := socialEditorWithMentions("bob", "dave", "ghost", "alice", "bob")
	createResp, err := alice.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub",
		ClientId:   "client-root",
		Content:    "  hello world  ",
		EditorData: socialValue(t, editor),
		SelectionAnchor: &knowledgev1.DocumentCommentSelectionAnchor{
			Quote: "world", Start: 6, End: 11, Prefix: stringPointer("hello "), Suffix: stringPointer(""),
		},
	}))
	if err != nil {
		t.Fatalf("Create root: %v", err)
	}
	root := createResp.Msg.GetComment()
	if createResp.Msg.GetIsDuplicate() || root == nil || root.GetId() == "" ||
		root.GetDocumentId() != "doc_pub" || root.GetWorkspaceId() != "ws1" ||
		root.GetAuthorUserId() != "alice" || root.GetContent() != "hello world" ||
		root.GetClientId() != "client-root" || root.GetEditorData() == nil ||
		root.GetParentCommentId() != "" || root.GetReplyToCommentId() != "" ||
		root.GetSelectionAnchor().GetQuote() != "world" || root.GetSelectionAnchor().GetStart() != 6 ||
		root.GetSelectionAnchor().GetEnd() != 11 || root.GetSelectionAnchor().GetPrefix() != "hello " ||
		!root.GetCreatedAt().AsTime().Equal(now) || !root.GetUpdatedAt().AsTime().Equal(now) ||
		root.GetDeletedAt() != nil {
		t.Fatalf("created root = %+v", root)
	}
	mentions := root.GetMentionedUserIds()
	if len(mentions) != 2 || mentions[0] != "bob" || mentions[1] != "dave" {
		t.Fatalf("root mentions = %#v, want [bob dave]", mentions)
	}
	added := createResp.Msg.GetAddedMentionUserIds()
	if len(added) != 2 || !((added[0] == "bob" && added[1] == "dave") || (added[0] == "dave" && added[1] == "bob")) {
		t.Fatalf("added mentions = %#v", added)
	}

	dupResp, err := alice.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "client-root", Content: "changed",
	}))
	if err != nil || !dupResp.Msg.GetIsDuplicate() || dupResp.Msg.GetComment().GetId() != root.GetId() ||
		dupResp.Msg.GetComment().GetContent() != "hello world" ||
		len(dupResp.Msg.GetComment().GetMentionedUserIds()) != 2 ||
		len(dupResp.Msg.GetAddedMentionUserIds()) != 0 {
		t.Fatalf("duplicate create = (%+v, %v)", dupResp.Msg, err)
	}

	now = now.Add(time.Minute)
	bobReplyResp, err := bob.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "client-bob-reply", Content: "bob reply",
		ParentCommentId: stringPointer(root.GetId()),
	}))
	if resp, err := bob.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "client-bob-reply-anchor", Content: "anchor reply",
		ParentCommentId: stringPointer(root.GetId()),
		SelectionAnchor: &knowledgev1.DocumentCommentSelectionAnchor{Quote: "x", Start: 0, End: 1},
	})); resp != nil || err == nil {
		t.Fatalf("reply with anchor = (%+v, %v), want invalid argument", resp, err)
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}
	if err != nil {
		t.Fatalf("Bob reply: %v", err)
	}
	bobReply := bobReplyResp.Msg.GetComment()
	if bobReply.GetParentCommentId() != root.GetId() || bobReply.GetReplyToCommentId() != "" ||
		bobReply.GetSelectionAnchor() != nil || bobReply.GetAuthorUserId() != "bob" ||
		bobReply.GetContent() != "bob reply" {
		t.Fatalf("bob reply = %+v", bobReply)
	}

	now = now.Add(time.Minute)
	aliceNestedResp, err := alice.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "client-alice-nested", Content: "alice nested",
		ParentCommentId: stringPointer(bobReply.GetId()),
	}))
	if err != nil {
		t.Fatalf("Alice nested reply: %v", err)
	}
	nested := aliceNestedResp.Msg.GetComment()
	if nested.GetParentCommentId() != root.GetId() || nested.GetReplyToCommentId() != bobReply.GetId() {
		t.Fatalf("nested reply = %+v", nested)
	}

	now = now.Add(time.Minute)
	secondRootResp, err := bob.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "client-root-2", Content: "second root",
	}))
	if err != nil {
		t.Fatalf("Create second root: %v", err)
	}
	secondRoot := secondRootResp.Msg.GetComment()

	// Update own reply and mention diff.
	now = now.Add(time.Minute)
	updateResp, err := bob.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id: bobReply.GetId(), Content: stringPointer(" bob reply edited "),
		EditorData: socialValue(t, socialEditorWithMentions("alice", "dave")),
	}))
	if err != nil {
		t.Fatalf("Bob update reply: %v", err)
	}
	if updateResp.Msg.GetComment().GetContent() != "bob reply edited" ||
		!updateResp.Msg.GetComment().GetUpdatedAt().AsTime().Equal(now) {
		t.Fatalf("updated bob reply = %+v", updateResp.Msg.GetComment())
	}
	if got := updateResp.Msg.GetComment().GetMentionedUserIds(); len(got) != 2 {
		t.Fatalf("updated mentions = %#v", got)
	}
	if got := updateResp.Msg.GetAddedMentionUserIds(); len(got) != 2 {
		t.Fatalf("added mentions = %#v", got)
	}
	updateResp2, err := bob.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id:         bobReply.GetId(),
		EditorData: socialValue(t, socialEditorWithMentions("dave")),
	}))
	if err != nil || len(updateResp2.Msg.GetComment().GetMentionedUserIds()) != 1 ||
		updateResp2.Msg.GetComment().GetMentionedUserIds()[0] != "dave" ||
		len(updateResp2.Msg.GetAddedMentionUserIds()) != 0 {
		t.Fatalf("second update mentions = (%+v, %v)", updateResp2.Msg, err)
	}

	// Read views and pagination.
	gotRoot, err := dave.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: root.GetId()}))
	if err != nil || gotRoot.Msg.GetComment().GetContent() != "hello world" ||
		len(gotRoot.Msg.GetComment().GetMentionedUserIds()) != 2 {
		t.Fatalf("dave Get root = (%+v, %v)", gotRoot.Msg, err)
	}
	threads, err := alice.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_pub",
	}))
	if err != nil || len(threads.Msg.GetItems()) != 2 ||
		threads.Msg.GetItems()[0].GetRoot().GetId() != root.GetId() ||
		threads.Msg.GetItems()[0].GetReplyCount() != 2 ||
		threads.Msg.GetItems()[1].GetRoot().GetId() != secondRoot.GetId() ||
		threads.Msg.GetItems()[1].GetReplyCount() != 0 {
		t.Fatalf("ListThreads = (%+v, %v)", threads.Msg, err)
	}
	anchored := true
	anchoredThreads, err := alice.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_pub", Anchored: &anchored,
	}))
	if err != nil || len(anchoredThreads.Msg.GetItems()) != 1 ||
		anchoredThreads.Msg.GetItems()[0].GetRoot().GetId() != root.GetId() {
		t.Fatalf("anchored threads = (%+v, %v)", anchoredThreads.Msg, err)
	}
	unanchored := false
	unanchoredThreads, err := alice.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_pub", Anchored: &unanchored,
	}))
	if err != nil || len(unanchoredThreads.Msg.GetItems()) != 1 ||
		unanchoredThreads.Msg.GetItems()[0].GetRoot().GetId() != secondRoot.GetId() {
		t.Fatalf("unanchored threads = (%+v, %v)", unanchoredThreads.Msg, err)
	}
	replyPage1, err := alice.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
		RootCommentId: root.GetId(), Limit: int32Pointer(1),
	}))
	if err != nil || len(replyPage1.Msg.GetItems()) != 1 ||
		replyPage1.Msg.GetItems()[0].GetId() != bobReply.GetId() ||
		replyPage1.Msg.GetNextCursor() == "" || replyPage1.Msg.Total == nil ||
		replyPage1.Msg.GetTotal() != 2 {
		t.Fatalf("replies page1 = (%+v, %v)", replyPage1.Msg, err)
	}
	replyPage2, err := alice.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
		RootCommentId: root.GetId(), Limit: int32Pointer(1), Cursor: stringPointer(replyPage1.Msg.GetNextCursor()),
	}))
	if err != nil || len(replyPage2.Msg.GetItems()) != 1 ||
		replyPage2.Msg.GetItems()[0].GetId() != nested.GetId() ||
		replyPage2.Msg.NextCursor != nil || replyPage2.Msg.Total != nil {
		t.Fatalf("replies page2 = (%+v, %v)", replyPage2.Msg, err)
	}
	anchorsResp, err := alice.comments.ListAnchors(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListAnchorsRequest{
		DocumentId: "doc_pub",
	}))
	if err != nil || len(anchorsResp.Msg.GetItems()) != 1 ||
		anchorsResp.Msg.GetItems()[0].GetId() != root.GetId() ||
		anchorsResp.Msg.GetItems()[0].GetSelectionAnchor().GetQuote() != "world" {
		t.Fatalf("ListAnchors = (%+v, %v)", anchorsResp.Msg, err)
	}
	summary, err := dave.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{
		DocumentId: "doc_pub",
	}))
	if err != nil || summary.Msg.GetTotal() != 4 {
		t.Fatalf("Summary = (%+v, %v), want 4", summary.Msg, err)
	}

	// Permissions and scoping matrix.
	_, err = dave.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "viewer-create", Content: "no",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Insufficient document comment permission")
	_, err = dave.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id: bobReply.GetId(), Content: stringPointer("no"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Insufficient document comment permission")
	_, err = dave.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: bobReply.GetId()}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Insufficient document comment permission")
	_, err = bob.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id: root.GetId(), Content: stringPointer("hijack"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document comment operation not permitted")
	_, err = alice.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id: bobReply.GetId(), Content: stringPointer("hijack"),
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "document comment operation not permitted")
	_, err = bob.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: root.GetId()}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Cannot delete comment")
	_, err = eve.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{DocumentId: "doc_pub"}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "Insufficient document comment permission")

	// Private docs are denied to other members; bob can comment on his own.
	_, err = bob.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_priv_bob", ClientId: "bob-private", Content: "private note",
	}))
	if err != nil {
		t.Fatalf("bob create private doc comment: %v", err)
	}
	_, err = alice.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_priv_bob",
	}))
	requireConnectMessage(t, err, connect.CodePermissionDenied, "You do not have permission to view this document")
	if resp, err := bob.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_priv_bob",
	})); err != nil || len(resp.Msg.GetItems()) != 1 {
		t.Fatalf("bob list private doc threads = (%+v, %v)", resp, err)
	}
	_, err = carol.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: root.GetId()}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment not found")
	_, err = alice.comments.ListThreads(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListThreadsRequest{
		DocumentId: "doc_ws2",
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	for _, docID := range []string{"doc_trashed", "doc_agentshare", "missing_doc"} {
		_, err = alice.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{DocumentId: docID}))
		requireConnectMessage(t, err, connect.CodeNotFound, "document not found")
	}
	_, err = alice.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: "missing-comment"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment not found")
	_, err = alice.comments.Update(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceUpdateRequest{
		Id: "missing-comment", Content: stringPointer("x"),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment not found")
	_, err = alice.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: "missing-comment"}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment not found")
	_, err = alice.comments.ListReplies(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceListRepliesRequest{
		RootCommentId: bobReply.GetId(),
	}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment thread not found")

	// Deleting a root with replies tombstones it; deleting replies removes the
	// emptied tombstoned root.
	softResp, err := alice.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: root.GetId()}))
	if err != nil || softResp.Msg.GetMode() != knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_SOFT {
		t.Fatalf("soft delete root = (%+v, %v)", softResp, err)
	}
	tombstone, err := alice.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: root.GetId()}))
	if err != nil || tombstone.Msg.GetComment().GetContent() != "" ||
		tombstone.Msg.GetComment().GetEditorData() != nil ||
		tombstone.Msg.GetComment().GetDeletedAt() == nil ||
		len(tombstone.Msg.GetComment().GetMentionedUserIds()) != 0 ||
		tombstone.Msg.GetComment().GetSelectionAnchor().GetQuote() != "world" {
		t.Fatalf("tombstone = (%+v, %v)", tombstone.Msg, err)
	}
	if resp, err := alice.comments.Summary(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceSummaryRequest{DocumentId: "doc_pub"})); err != nil || resp.Msg.GetTotal() != 3 {
		t.Fatalf("summary after tombstone = (%+v, %v), want 3", resp.Msg, err)
	}
	hardBob, err := bob.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: bobReply.GetId()}))
	if err != nil || hardBob.Msg.GetMode() != knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("hard delete bob reply = (%+v, %v)", hardBob, err)
	}
	// Root tombstone still has the nested reply, so it remains.
	if resp, err := alice.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: root.GetId()})); err != nil || resp.Msg.GetComment().GetDeletedAt() == nil {
		t.Fatalf("root before last reply removal = (%+v, %v)", resp.Msg, err)
	}
	hardNested, err := alice.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{Id: nested.GetId()}))
	if err != nil || hardNested.Msg.GetMode() != knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("hard delete nested reply = (%+v, %v)", hardNested, err)
	}
	_, err = alice.comments.Get(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceGetRequest{Id: root.GetId()}))
	requireConnectMessage(t, err, connect.CodeNotFound, "document comment not found")

	// Moderator delete:all can hard-delete another author's leaf comment.
	leafResp, err := bob.comments.Create(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceCreateRequest{
		DocumentId: "doc_pub", ClientId: "bob-leaf", Content: "leaf",
	}))
	if err != nil {
		t.Fatalf("create leaf: %v", err)
	}
	overrideResp, err := alice.comments.Delete(ctx, connect.NewRequest(&knowledgev1.DocumentCommentServiceDeleteRequest{
		Id: leafResp.Msg.GetComment().GetId(),
	}))
	if err != nil || overrideResp.Msg.GetMode() != knowledgev1.DocumentCommentDeleteMode_DOCUMENT_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("override delete leaf = (%+v, %v)", overrideResp, err)
	}
}
