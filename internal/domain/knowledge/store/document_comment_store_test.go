package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func socialClock() (func() time.Time, func(time.Time)) {
	current := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return func() time.Time { return current }, func(next time.Time) { current = next }
}

func insertSocialWorkspaceMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func socialCount(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	var total int64
	if err := testDB.QueryRowContext(context.Background(), query, args...).Scan(&total); err != nil {
		t.Fatalf("count query failed: %v\nquery: %s", err, query)
	}
	return total
}

func TestDocumentCommentStoreLifecyclePaginationAndDelete(t *testing.T) {
	resetDatabase(t)
	for _, userID := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, userID)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertSocialWorkspaceMember(t, "ws1", "alice", "owner")
	insertSocialWorkspaceMember(t, "ws1", "bob", "member")
	insertSocialWorkspaceMember(t, "ws1", "dave", "viewer")
	insertSocialWorkspaceMember(t, "ws2", "carol", "owner")

	insertDocument(t, documentFixture{ID: "doc_ws1", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_ws1b", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_other", UserID: "carol", WorkspaceID: ptr("ws2"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_page", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_del", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{ID: "doc_cascade", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public"})
	insertDocument(t, documentFixture{
		ID: "doc_trashed", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		IsDeleted: boolPtr(true),
	})
	insertDocument(t, documentFixture{
		ID: "doc_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertFileRow(t, fileFixture{
		ID: "file_agentshare", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		Metadata: map[string]any{"agentShare": map[string]any{"shareId": "share"}},
	})
	insertDocument(t, documentFixture{
		ID: "doc_agentshare_file", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: "public",
		FileID: "file_agentshare",
	})

	nowFn, setNow := socialClock()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alice := store.NewDocumentCommentStore(testDB, store.DocumentCommentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: nowFn,
	})
	bob := store.NewDocumentCommentStore(testDB, store.DocumentCommentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"), Clock: nowFn,
	})
	carol := store.NewDocumentCommentStore(testDB, store.DocumentCommentStoreOptions{
		UserID: "carol", WorkspaceID: ptr("ws2"), Clock: nowFn,
	})
	if _, err := store.NewDocumentCommentStore(nil, store.DocumentCommentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"),
	}).FindByID(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db error = %v, want ErrNilDB", err)
	}
	if _, err := store.NewDocumentCommentStore(testDB, store.DocumentCommentStoreOptions{
		UserID: "alice",
	}).FilterActiveWorkspaceMemberIDs(ctx, []string{"bob"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing workspace error = %v, want ErrInvalidInput", err)
	}

	active, err := alice.FilterActiveWorkspaceMemberIDs(
		ctx, []string{"alice", "bob", "dave", "bob", "carol", "ghost"},
	)
	if err != nil || len(active) != 2 || active[0] != "bob" || active[1] != "dave" {
		t.Fatalf("FilterActiveWorkspaceMemberIDs = (%#v, %v), want [bob dave]", active, err)
	}

	for _, docID := range []string{"missing", "doc_other", "doc_trashed", "doc_agentshare", "doc_agentshare_file"} {
		if _, err := alice.Create(ctx, store.CreateDocumentCommentInput{
			DocumentID: docID, ClientID: "client-x", Content: "hello",
		}); !errors.Is(err, store.ErrDocumentNotFound) {
			t.Fatalf("Create(%s) error = %v, want ErrDocumentNotFound", docID, err)
		}
	}

	rootStart := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	setNow(rootStart)
	anchor := &store.DocumentCommentSelectionAnchor{Quote: "hello", Start: 0, End: 5}
	editor := map[string]any{"root": map[string]any{"type": "root", "children": []any{
		map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
	}}}
	created, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID:       "doc_ws1",
		ClientID:         "c-root",
		Content:          "hello",
		EditorData:       editor,
		SelectionAnchor:  anchor,
		MentionedUserIDs: []string{"bob", "dave"},
	})
	if err != nil {
		t.Fatalf("Create root: %v", err)
	}
	if created.IsDuplicate || created.Comment == nil || created.Comment.ID == "" {
		t.Fatalf("created = %#v", created)
	}
	root := created.Comment
	if root.DocumentID != "doc_ws1" || root.ParentCommentID != nil || root.ReplyToCommentID != nil ||
		root.AuthorUserID == nil || *root.AuthorUserID != "alice" || root.WorkspaceID != "ws1" ||
		root.Content != "hello" || root.ClientID != "c-root" || root.SelectionAnchor == nil ||
		root.SelectionAnchor.Quote != "hello" || !root.CreatedAt.Equal(rootStart) ||
		!root.UpdatedAt.Equal(rootStart) {
		t.Fatalf("created root = %#v", root)
	}
	if len(created.AddedMentionUserIDs) != 2 || created.AddedMentionUserIDs[0] != "bob" ||
		created.AddedMentionUserIDs[1] != "dave" {
		t.Fatalf("added mentions = %#v", created.AddedMentionUserIDs)
	}
	if len(root.MentionedUserIDs) != 2 || root.MentionedUserIDs[0] != "bob" ||
		root.MentionedUserIDs[1] != "dave" {
		t.Fatalf("root mentions = %#v", root.MentionedUserIDs)
	}

	setNow(rootStart.Add(time.Minute))
	duplicate, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_ws1", ClientID: "c-root", Content: "changed", MentionedUserIDs: []string{"bob"},
	})
	if err != nil || !duplicate.IsDuplicate || duplicate.Comment.ID != root.ID ||
		len(duplicate.AddedMentionUserIDs) != 0 || duplicate.Comment.Content != "hello" ||
		len(duplicate.Comment.MentionedUserIDs) != 2 {
		t.Fatalf("duplicate create = (%#v, %v)", duplicate, err)
	}
	if count := socialCount(t, `SELECT count(*) FROM document_comments WHERE document_id = 'doc_ws1'`); count != 1 {
		t.Fatalf("comments after duplicate = %d, want 1", count)
	}

	if _, err := bob.Update(ctx, root.ID, store.DocumentCommentUpdate{
		Content: store.SetOptional("hijack"),
	}); !errors.Is(err, store.ErrDocumentCommentForbidden) {
		t.Fatalf("bob update alice root error = %v, want ErrDocumentCommentForbidden", err)
	}
	if _, err := alice.Update(ctx, "missing-comment", store.DocumentCommentUpdate{
		Content: store.SetOptional("x"),
	}); !errors.Is(err, store.ErrDocumentCommentNotFound) {
		t.Fatalf("update missing error = %v, want ErrDocumentCommentNotFound", err)
	}
	updatedAt := rootStart.Add(2 * time.Minute)
	setNow(updatedAt)
	updated, err := alice.Update(ctx, root.ID, store.DocumentCommentUpdate{
		Content:          store.SetOptional("hello edited"),
		EditorData:       store.SetOptionalAny(editor),
		MentionedUserIDs: store.SetOptional([]string{"dave"}),
	})
	if err != nil {
		t.Fatalf("Update root: %v", err)
	}
	if updated.Comment.Content != "hello edited" || !updated.Comment.UpdatedAt.Equal(updatedAt) ||
		len(updated.Comment.MentionedUserIDs) != 1 || updated.Comment.MentionedUserIDs[0] != "dave" ||
		len(updated.AddedMentionUserIDs) != 0 {
		t.Fatalf("updated root = %#v added=%#v", updated.Comment, updated.AddedMentionUserIDs)
	}
	added, err := alice.Update(ctx, root.ID, store.DocumentCommentUpdate{
		MentionedUserIDs: store.SetOptional([]string{"bob", "dave"}),
	})
	if err != nil || len(added.AddedMentionUserIDs) != 1 || added.AddedMentionUserIDs[0] != "bob" ||
		len(added.Comment.MentionedUserIDs) != 2 {
		t.Fatalf("mention re-add = (%#v, %v)", added, err)
	}
	cleared, err := alice.Update(ctx, root.ID, store.DocumentCommentUpdate{
		MentionedUserIDs: store.SetOptional([]string{}),
	})
	if err != nil || len(cleared.Comment.MentionedUserIDs) != 0 || len(cleared.AddedMentionUserIDs) != 0 {
		t.Fatalf("mention clear = (%#v, %v)", cleared, err)
	}
	if count := socialCount(t, `SELECT count(*) FROM document_comment_mentions WHERE comment_id::text = $1`, root.ID); count != 0 {
		t.Fatalf("mentions after clear = %d, want 0", count)
	}

	// Replies: anchor is dropped; reply-to-reply keeps root parent + direct target.
	replyTime := rootStart.Add(3 * time.Minute)
	setNow(replyTime)
	bobReply, err := bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID:      "doc_ws1",
		ClientID:        "c-reply-1",
		Content:         "bob reply",
		ParentCommentID: &root.ID,
		SelectionAnchor: anchor,
	})
	if err != nil || bobReply.Comment.ParentCommentID == nil || *bobReply.Comment.ParentCommentID != root.ID ||
		bobReply.Comment.ReplyToCommentID != nil || bobReply.Comment.SelectionAnchor != nil ||
		bobReply.Comment.AuthorUserID == nil || *bobReply.Comment.AuthorUserID != "bob" {
		t.Fatalf("bob reply = (%#v, %v)", bobReply, err)
	}
	replyToReply, err := bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID:      "doc_ws1",
		ClientID:        "c-reply-2",
		Content:         "alice nested",
		ParentCommentID: &bobReply.Comment.ID,
	})
	if err != nil || replyToReply.Comment.ParentCommentID == nil ||
		*replyToReply.Comment.ParentCommentID != root.ID ||
		replyToReply.Comment.ReplyToCommentID == nil ||
		*replyToReply.Comment.ReplyToCommentID != bobReply.Comment.ID {
		t.Fatalf("reply to reply = (%#v, %v)", replyToReply, err)
	}
	missingParent := "missing-parent"
	if _, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_ws1", ClientID: "c-missing-parent", Content: "x", ParentCommentID: &missingParent,
	}); !errors.Is(err, store.ErrDocumentCommentParentNotFound) {
		t.Fatalf("missing parent error = %v, want ErrDocumentCommentParentNotFound", err)
	}
	if _, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_ws1b", ClientID: "c-cross-doc-parent", Content: "x", ParentCommentID: &root.ID,
	}); !errors.Is(err, store.ErrDocumentCommentParentNotFound) {
		t.Fatalf("cross-document parent error = %v, want ErrDocumentCommentParentNotFound", err)
	}

	// Paginated threads/replies/anchors/summary on doc_page.
	createRoot := func(st *store.DocumentCommentStore, clientID, content string, anchored bool) *store.DocumentCommentRecord {
		t.Helper()
		in := store.CreateDocumentCommentInput{DocumentID: "doc_page", ClientID: clientID, Content: content}
		if anchored {
			in.SelectionAnchor = &store.DocumentCommentSelectionAnchor{Quote: content, Start: 0, End: len(content)}
		}
		res, callErr := st.Create(ctx, in)
		if callErr != nil {
			t.Fatalf("Create(%s): %v", clientID, callErr)
		}
		return res.Comment
	}
	setNow(rootStart.Add(10 * time.Minute))
	rootA := createRoot(alice, "a-root-a", "alpha", true)
	setNow(rootStart.Add(11 * time.Minute))
	rootB := createRoot(bob, "b-root-b", "beta", false)
	setNow(rootStart.Add(12 * time.Minute))
	rootC := createRoot(alice, "c-root-c", "gamma", true)
	setNow(rootStart.Add(13 * time.Minute))
	rootD := createRoot(bob, "d-root-d", "delta", true)
	setNow(rootStart.Add(14 * time.Minute))
	_, err = bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_page", ClientID: "d-reply", Content: "delta reply", ParentCommentID: &rootD.ID,
	})
	if err != nil {
		t.Fatalf("Create rootD reply: %v", err)
	}
	setNow(rootStart.Add(15 * time.Minute))
	reply1, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_page", ClientID: "a-reply-1", Content: "reply 1", ParentCommentID: &rootA.ID,
		MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("Create reply1: %v", err)
	}
	setNow(rootStart.Add(16 * time.Minute))
	reply2, err := bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_page", ClientID: "a-reply-2", Content: "reply 2", ParentCommentID: &rootA.ID,
	})
	if err != nil {
		t.Fatalf("Create reply2: %v", err)
	}
	setNow(rootStart.Add(17 * time.Minute))
	if _, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_page", ClientID: "a-reply-3", Content: "reply 3", ParentCommentID: &rootA.ID,
	}); err != nil {
		t.Fatalf("Create reply3: %v", err)
	}
	if mode, err := bob.Delete(ctx, rootD.ID); err != nil || mode != "soft" {
		t.Fatalf("delete rootD = (%q, %v), want soft", mode, err)
	}

	page1, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: "doc_page", Limit: 2,
	})
	if err != nil || len(page1.Items) != 2 || page1.Items[0].Root.ID != rootA.ID ||
		page1.Items[1].Root.ID != rootB.ID || page1.NextCursor == "" {
		t.Fatalf("ListThreads page1 = (%#v, %v)", page1, err)
	}
	page2, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: "doc_page", Limit: 2, Cursor: page1.NextCursor,
	})
	if err != nil || len(page2.Items) != 2 || page2.Items[0].Root.ID != rootC.ID ||
		page2.Items[1].Root.ID != rootD.ID || page2.Items[1].Root.DeletedAt == nil ||
		page2.Items[1].Root.Content != "" || page2.Items[1].ReplyCount != 1 ||
		page2.NextCursor != "" {
		t.Fatalf("ListThreads page2 = (%#v, %v)", page2, err)
	}
	anchoredTrue := true
	anchoredFalse := false
	anchoredPage, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: "doc_page", Anchored: &anchoredTrue,
	})
	if err != nil || len(anchoredPage.Items) != 3 ||
		anchoredPage.Items[0].Root.ID != rootA.ID ||
		anchoredPage.Items[1].Root.ID != rootC.ID ||
		anchoredPage.Items[2].Root.ID != rootD.ID ||
		anchoredPage.Items[0].ReplyCount != 3 {
		t.Fatalf("anchored ListThreads = (%#v, %v)", anchoredPage, err)
	}
	unanchoredPage, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: "doc_page", Anchored: &anchoredFalse,
	})
	if err != nil || len(unanchoredPage.Items) != 1 || unanchoredPage.Items[0].Root.ID != rootB.ID {
		t.Fatalf("unanchored ListThreads = (%#v, %v)", unanchoredPage, err)
	}

	replies1, err := alice.ListReplies(ctx, store.DocumentCommentRepliesParams{
		RootCommentID: rootA.ID, Limit: 2,
	})
	if err != nil || len(replies1.Items) != 2 || replies1.Items[0].ID != reply1.Comment.ID ||
		replies1.Items[1].ID != reply2.Comment.ID || replies1.NextCursor == "" ||
		replies1.Total == nil || *replies1.Total != 3 ||
		len(replies1.Items[0].MentionedUserIDs) != 1 || replies1.Items[0].MentionedUserIDs[0] != "bob" {
		t.Fatalf("ListReplies page1 = (%#v, %v)", replies1, err)
	}
	replies2, err := alice.ListReplies(ctx, store.DocumentCommentRepliesParams{
		RootCommentID: rootA.ID, Limit: 2, Cursor: replies1.NextCursor,
	})
	if err != nil || len(replies2.Items) != 1 || replies2.Items[0].Content != "reply 3" ||
		replies2.Total != nil || replies2.NextCursor != "" {
		t.Fatalf("ListReplies page2 = (%#v, %v)", replies2, err)
	}

	anchors, err := alice.ListAnchors(ctx, "doc_page")
	if err != nil || len(anchors) != 3 || anchors[0].ID != rootA.ID ||
		anchors[1].ID != rootC.ID || anchors[2].ID != rootD.ID ||
		anchors[2].SelectionAnchor.Quote != "delta" {
		t.Fatalf("ListAnchors = (%#v, %v)", anchors, err)
	}
	summary, err := alice.Summary(ctx, "doc_page")
	if err != nil || summary != 7 {
		t.Fatalf("Summary = (%d, %v), want 7", summary, err)
	}
	if _, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{
		DocumentID: "doc_page", Cursor: "bad-cursor",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad cursor error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.ListReplies(ctx, store.DocumentCommentRepliesParams{
		RootCommentID: rootA.ID, Limit: 51,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad limit error = %v, want ErrInvalidInput", err)
	}
	if got, err := carol.ListThreads(ctx, store.DocumentCommentThreadsParams{DocumentID: "doc_page"}); err != nil || len(got.Items) != 0 {
		t.Fatalf("carol cross-workspace threads = (%#v, %v), want empty", got, err)
	}

	// Delete/tombstone cleanup on doc_del.
	setNow(rootStart.Add(30 * time.Minute))
	delRoot, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_del", ClientID: "del-root", Content: "to delete",
		SelectionAnchor:  &store.DocumentCommentSelectionAnchor{Quote: "to", Start: 0, End: 2},
		MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("Create delRoot: %v", err)
	}
	delReply, err := bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_del", ClientID: "del-reply", Content: "reply",
		ParentCommentID: &delRoot.Comment.ID,
	})
	if err != nil {
		t.Fatalf("Create delReply: %v", err)
	}
	if mode, err := bob.Delete(ctx, delRoot.Comment.ID); err != nil || mode != "" {
		t.Fatalf("wrong-author delete = (%q, %v), want empty", mode, err)
	}
	if mode, err := carol.Delete(ctx, delRoot.Comment.ID, store.DocumentCommentDeleteOptions{OverrideAuthorScope: true}); err != nil || mode != "" {
		t.Fatalf("cross-workspace delete = (%q, %v), want empty", mode, err)
	}
	setNow(rootStart.Add(31 * time.Minute))
	if mode, err := alice.Delete(ctx, delRoot.Comment.ID); err != nil || mode != "soft" {
		t.Fatalf("soft delete root = (%q, %v)", mode, err)
	}
	var (
		content    string
		deletedAt  sql.NullTime
		editorNull bool
	)
	if err := testDB.QueryRowContext(ctx, `
		SELECT content, deleted_at, editor_data IS NULL FROM document_comments WHERE id::text = $1`,
		delRoot.Comment.ID).Scan(&content, &deletedAt, &editorNull); err != nil {
		t.Fatalf("load tombstone: %v", err)
	}
	if content != "" || !deletedAt.Valid || !editorNull {
		t.Fatalf("tombstone row = content %q deletedAt %v editorNull %v", content, deletedAt, editorNull)
	}
	if count := socialCount(t, `SELECT count(*) FROM document_comment_mentions WHERE comment_id::text = $1`, delRoot.Comment.ID); count != 0 {
		t.Fatalf("tombstone mentions = %d, want 0", count)
	}
	if mode, err := alice.Delete(ctx, delRoot.Comment.ID); err != nil || mode != "" {
		t.Fatalf("delete tombstone again = (%q, %v), want empty", mode, err)
	}
	if total, err := alice.Summary(ctx, "doc_del"); err != nil || total != 1 {
		t.Fatalf("doc_del summary (root tombstoned, reply live) = (%d, %v), want 1", total, err)
	}
	threadsDel, err := alice.ListThreads(ctx, store.DocumentCommentThreadsParams{DocumentID: "doc_del"})
	if err != nil || len(threadsDel.Items) != 1 || threadsDel.Items[0].ReplyCount != 1 ||
		threadsDel.Items[0].Root.DeletedAt == nil {
		t.Fatalf("tombstoned thread = (%#v, %v)", threadsDel, err)
	}
	if mode, err := bob.Delete(ctx, delReply.Comment.ID); err != nil || mode != "hard" {
		t.Fatalf("delete last reply = (%q, %v), want hard", mode, err)
	}
	if count := socialCount(t, `SELECT count(*) FROM document_comments WHERE document_id = 'doc_del'`); count != 0 {
		t.Fatalf("comments after last reply delete = %d, want 0", count)
	}

	// Override author scope allows deleting a leaf owned by another user.
	overrideRoot, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_del", ClientID: "override-root", Content: "override",
		MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("Create overrideRoot: %v", err)
	}
	if mode, err := bob.Delete(ctx, overrideRoot.Comment.ID, store.DocumentCommentDeleteOptions{
		OverrideAuthorScope: true,
	}); err != nil || mode != "hard" {
		t.Fatalf("override delete = (%q, %v), want hard", mode, err)
	}

	// Document hard delete cascades comments and mentions.
	setNow(rootStart.Add(40 * time.Minute))
	cascadeRoot, err := alice.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_cascade", ClientID: "cascade-root", Content: "cascade",
		MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("Create cascadeRoot: %v", err)
	}
	if _, err := bob.Create(ctx, store.CreateDocumentCommentInput{
		DocumentID: "doc_cascade", ClientID: "cascade-reply", Content: "reply",
		ParentCommentID: &cascadeRoot.Comment.ID,
	}); err != nil {
		t.Fatalf("Create cascadeReply: %v", err)
	}
	execSQL(t, `DELETE FROM documents WHERE id = 'doc_cascade'`)
	if comments := socialCount(t, `SELECT count(*) FROM document_comments WHERE document_id = 'doc_cascade'`); comments != 0 {
		t.Fatalf("cascade comments = %d, want 0", comments)
	}
	if mentions := socialCount(t, `SELECT count(*) FROM document_comment_mentions WHERE comment_id::text = $1`, cascadeRoot.Comment.ID); mentions != 0 {
		t.Fatalf("cascade mentions = %d, want 0", mentions)
	}
	_ = replyToReply
}
