package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func commentMentionIDs(t *testing.T, s *store.TopicCommentStore, commentID string) []string {
	t.Helper()
	mentions, err := s.ListMentions(testContext(t), commentID)
	if err != nil {
		t.Fatalf("ListMentions: %v", err)
	}
	ids := make([]string, len(mentions))
	for i, mention := range mentions {
		ids[i] = mention.MentionedUserID
	}
	return ids
}

func TestTopicCommentStoreCreateFindUpdateDeleteRoundTrip(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	insertWorkspaceMember(t, "ws1", "dave")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public"), Title: ptr("Topic A")})
	insertTopicRow(t, topicFixture{ID: "tpc_priv", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("private"), Title: ptr("Private")})
	insertTopicRow(t, topicFixture{ID: "tpc_bob", UserID: "bob", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public"), Title: ptr("Bob topic")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws2", UserID: "carol", Favorite: boolPtr(false), WorkspaceID: ptr("ws2"), Visibility: ptr("public"), Title: ptr("WS2")})
	insertTopicRow(t, topicFixture{ID: "tpc_visitor", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public"), SenderID: ptr("visitor"), Title: ptr("Visitor")})
	insertCommentMessage(t, "msg_a", "tpc_a", "alice", ptr("ws1"), "user", "hello from user")
	longContent := strings.Repeat("a", 199) + "😀tail"
	insertCommentMessage(t, "msg_long", "tpc_a", "alice", ptr("ws1"), "assistant", longContent)
	insertCommentMessage(t, "msg_other", "tpc_bob", "bob", ptr("ws1"), "assistant", "other topic")
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, workspace_id, is_deleted)
		VALUES ('msg_deleted', 'assistant', 'gone', 'alice', 'tpc_a', 'ws1', true)`)

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := t0
	ctx := testContext(t)
	s := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})
	bobStore := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})

	editor := map[string]any{
		"root": map[string]any{
			"type": "paragraph",
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "carol"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "alice"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "dave"}},
			},
		},
	}
	created, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "  client-1  ", Content: "  hello  ", EditorData: editor,
		MentionedUserIDs: []string{"bob", "carol", "alice", "bob", "dave"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	rec := created.Comment
	if rec == nil || !strings.HasPrefix(rec.ID, "tcm_") || len(rec.ID) != 16 {
		t.Fatalf("generated id = %#v, want tcm_<12>", rec)
	}
	if created.IsDuplicate || rec.TopicID != "tpc_a" || rec.WorkspaceID != "ws1" ||
		rec.AuthorUserID == nil || *rec.AuthorUserID != "alice" || rec.Content != "hello" ||
		rec.ClientID != "client-1" || rec.MessageID != nil || rec.ParentCommentID != nil ||
		rec.AnchorPreview != nil || rec.DeletedAt != nil || rec.ModeratedAt != nil ||
		rec.ModeratedByUserID != nil || rec.ModerationExpiresAt != nil {
		t.Fatalf("created comment = %#v", rec)
	}
	if !reflect.DeepEqual(rec.EditorData, editor) {
		t.Fatalf("editorData = %#v, want %#v", rec.EditorData, editor)
	}
	if !rec.CreatedAt.Equal(t0) || !rec.UpdatedAt.Equal(t0) {
		t.Fatalf("timestamps = %v/%v, want %v", rec.CreatedAt, rec.UpdatedAt, t0)
	}
	if got := commentMentionIDs(t, s, rec.ID); !reflect.DeepEqual(got, []string{"bob", "dave"}) {
		t.Fatalf("stored mentions = %v, want [bob dave]", got)
	}
	if !reflect.DeepEqual(created.AddedMentionUserIDs, []string{"bob", "dave"}) {
		t.Fatalf("added mentions = %v", created.AddedMentionUserIDs)
	}

	// Idempotent retry returns the existing row and no new mentions.
	duplicate, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "client-1", Content: "different content", MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("duplicate Create: %v", err)
	}
	if !duplicate.IsDuplicate || duplicate.Comment.ID != rec.ID || duplicate.Comment.Content != "hello" ||
		len(duplicate.AddedMentionUserIDs) != 0 {
		t.Fatalf("duplicate result = %#v", duplicate)
	}
	if got := commentMentionIDs(t, s, rec.ID); !reflect.DeepEqual(got, []string{"bob", "dave"}) {
		t.Fatalf("mentions changed after duplicate: %v", got)
	}

	// Same clientId from another author or topic creates a distinct row.
	bobCreated, err := bobStore.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "client-1", Content: "bob comment",
	})
	if err != nil || bobCreated.IsDuplicate || bobCreated.Comment.ID == rec.ID {
		t.Fatalf("bob create = %#v, %v", bobCreated, err)
	}
	otherTopic, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_bob", ClientID: "client-1", Content: "other topic",
	})
	if err != nil || otherTopic.IsDuplicate || otherTopic.Comment.ID == rec.ID {
		t.Fatalf("other topic create = %#v, %v", otherTopic, err)
	}

	// Anchored comment snapshots a surrogate-safe excerpt and role.
	anchored, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "anchored", Content: "on message", MessageID: ptr("msg_long"),
	})
	if err != nil {
		t.Fatalf("anchored Create: %v", err)
	}
	if anchored.Comment.MessageID == nil || *anchored.Comment.MessageID != "msg_long" {
		t.Fatalf("anchored message id = %v", anchored.Comment.MessageID)
	}
	wantExcerpt := strings.Repeat("a", 199)
	if anchored.Comment.AnchorPreview == nil ||
		anchored.Comment.AnchorPreview["excerpt"] != wantExcerpt ||
		anchored.Comment.AnchorPreview["role"] != "assistant" {
		t.Fatalf("anchor preview = %#v", anchored.Comment.AnchorPreview)
	}
	shortAnchored, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "anchored-short", Content: "on user message", MessageID: ptr("msg_a"),
	})
	if err != nil || shortAnchored.Comment.AnchorPreview["excerpt"] != "hello from user" ||
		shortAnchored.Comment.AnchorPreview["role"] != "user" {
		t.Fatalf("short anchor preview = %#v, %v", shortAnchored.Comment, err)
	}

	// Reply validation: single-level threading, no anchor on replies, scope checks.
	reply, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "reply-1", Content: "reply", ParentCommentID: ptr(rec.ID),
	})
	if err != nil {
		t.Fatalf("reply Create: %v", err)
	}
	if reply.Comment.ParentCommentID == nil || *reply.Comment.ParentCommentID != rec.ID ||
		reply.Comment.MessageID != nil || reply.Comment.AnchorPreview != nil {
		t.Fatalf("reply = %#v", reply.Comment)
	}
	for _, tc := range []struct {
		name  string
		input store.CreateTopicCommentInput
		check func(error) bool
	}{
		{"reply to reply", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-2", Content: "x", ParentCommentID: ptr(reply.Comment.ID)}, func(err error) bool { return errors.Is(err, store.ErrInvalidInput) }},
		{"reply with anchor", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-3", Content: "x", ParentCommentID: ptr(rec.ID), MessageID: ptr("msg_a")}, func(err error) bool { return errors.Is(err, store.ErrInvalidInput) }},
		{"missing parent", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-4", Content: "x", ParentCommentID: ptr("tcm_missing")}, func(err error) bool { return errors.Is(err, store.ErrReferenceViolation) }},
		{"cross topic parent", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-5", Content: "x", ParentCommentID: ptr(otherTopic.Comment.ID)}, func(err error) bool { return errors.Is(err, store.ErrReferenceViolation) }},
		{"missing message", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "anchor-2", Content: "x", MessageID: ptr("msg_missing")}, func(err error) bool { return errors.Is(err, store.ErrReferenceViolation) }},
		{"message other topic", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "anchor-3", Content: "x", MessageID: ptr("msg_other")}, func(err error) bool { return errors.Is(err, store.ErrReferenceViolation) }},
		{"deleted message", store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "anchor-4", Content: "x", MessageID: ptr("msg_deleted")}, func(err error) bool { return errors.Is(err, store.ErrReferenceViolation) }},
		{"missing topic", store.CreateTopicCommentInput{TopicID: "tpc_missing", ClientID: "c-missing-topic", Content: "x"}, func(err error) bool { return errors.Is(err, store.ErrTopicNotFound) }},
		{"private topic other user", store.CreateTopicCommentInput{TopicID: "tpc_priv", ClientID: "c-priv", Content: "x"}, func(err error) bool { return errors.Is(err, store.ErrTopicNotFound) }},
		{"other workspace topic", store.CreateTopicCommentInput{TopicID: "tpc_ws2", ClientID: "c-ws2", Content: "x"}, func(err error) bool { return errors.Is(err, store.ErrTopicNotFound) }},
		{"visitor topic", store.CreateTopicCommentInput{TopicID: "tpc_visitor", ClientID: "c-visitor", Content: "x"}, func(err error) bool { return errors.Is(err, store.ErrTopicNotFound) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := s
			if tc.name == "private topic other user" {
				target = bobStore
			}
			_, err = target.Create(ctx, tc.input)
			if !tc.check(err) {
				t.Fatalf("%s error = %v", tc.name, err)
			}
		})
	}

	// Update own comment: content + editorData mention diff and updated_at.
	t1 := t0.Add(time.Hour)
	clock = t1
	updatedEditor := map[string]any{
		"root": map[string]any{
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "dave"}},
			},
		},
	}
	updated, err := s.Update(ctx, rec.ID, store.UpdateTopicCommentInput{
		Content:          store.SetOptional("  updated  "),
		EditorData:       store.SetOptional[any](updatedEditor),
		MentionedUserIDs: store.SetOptional([]string{"dave"}),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated == nil || updated.Comment == nil || updated.Comment.Content != "updated" ||
		!updated.Comment.UpdatedAt.Equal(t1) || !updated.Comment.CreatedAt.Equal(t0) {
		t.Fatalf("updated = %#v, %v", updated, err)
	}
	if !reflect.DeepEqual(updated.Comment.EditorData, updatedEditor) {
		t.Fatalf("updated editorData = %#v", updated.Comment.EditorData)
	}
	if got := commentMentionIDs(t, s, rec.ID); !reflect.DeepEqual(got, []string{"dave"}) {
		t.Fatalf("mentions after update = %v, want [dave]", got)
	}
	if !reflect.DeepEqual(updated.AddedMentionUserIDs, []string{}) && len(updated.AddedMentionUserIDs) != 0 {
		t.Fatalf("added mentions = %v, want none", updated.AddedMentionUserIDs)
	}

	// Clear editorData clears the JSONB and, when mentions are provided empty, drops them.
	t2 := t1.Add(time.Hour)
	clock = t2
	cleared, err := s.Update(ctx, rec.ID, store.UpdateTopicCommentInput{
		EditorData:       store.ClearOptional[any](),
		MentionedUserIDs: store.SetOptional([]string{}),
	})
	if err != nil || cleared == nil || cleared.Comment.EditorData != nil ||
		!cleared.Comment.UpdatedAt.Equal(t2) {
		t.Fatalf("clear editorData = %#v, %v", cleared, err)
	}
	if got := commentMentionIDs(t, s, rec.ID); len(got) != 0 {
		t.Fatalf("mentions after clear = %v", got)
	}

	// Update authorization/state/validation.
	if res, err := bobStore.Update(ctx, rec.ID, store.UpdateTopicCommentInput{Content: store.SetOptional("hack")}); err != nil || res != nil {
		t.Fatalf("bob Update alice comment = %#v, %v", res, err)
	}
	if res, err := s.Update(ctx, "tcm_missing", store.UpdateTopicCommentInput{Content: store.SetOptional("x")}); err != nil || res != nil {
		t.Fatalf("Update missing = %#v, %v", res, err)
	}
	if _, err := s.Update(ctx, rec.ID, store.UpdateTopicCommentInput{Content: store.SetOptional("   ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update blank content = %v, want ErrInvalidInput", err)
	}
	if _, err := s.Update(ctx, rec.ID, store.UpdateTopicCommentInput{
		EditorData: store.SetOptional[any](strings.Repeat("x", 129*1024)),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("Update oversized editorData = %v, want ErrInvalidInput", err)
	}

	// FindByID and cross-scope visibility.
	found, err := s.FindByID(ctx, rec.ID, store.TopicCommentReadOptions{})
	if err != nil || found == nil || found.ID != rec.ID || found.Content != "updated" {
		t.Fatalf("FindByID = %#v, %v", found, err)
	}
	if found, err := bobStore.FindByID(ctx, rec.ID, store.TopicCommentReadOptions{}); err != nil || found == nil {
		t.Fatalf("bob workspace FindByID public comment = %#v, %v", found, err)
	}
	privComment, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_priv", ClientID: "priv-1", Content: "private topic comment",
	})
	if err != nil {
		t.Fatalf("private topic comment create: %v", err)
	}
	if found, err := bobStore.FindByID(ctx, privComment.Comment.ID, store.TopicCommentReadOptions{}); err != nil || found != nil {
		t.Fatalf("bob FindByID private topic comment = %#v, %v", found, err)
	}
	ws2Store := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{UserID: "carol", WorkspaceID: ptr("ws2")})
	if found, err := ws2Store.FindByID(ctx, rec.ID, store.TopicCommentReadOptions{}); err != nil || found != nil {
		t.Fatalf("cross workspace FindByID = %#v, %v", found, err)
	}
	if _, err := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{UserID: "alice"}).FindByID(ctx, rec.ID, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("personal mode FindByID = %v, want ErrInvalidInput", err)
	}
	if _, err := (&store.TopicCommentStore{}).FindByID(ctx, rec.ID, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB FindByID = %v, want ErrNilDB", err)
	}

	// Delete: reply-less hard delete, non-owned/missing no-op.
	deletedMode, err := bobStore.Delete(ctx, rec.ID)
	if err != nil || deletedMode != "" {
		t.Fatalf("bob Delete alice comment = %q, %v", deletedMode, err)
	}
	hardDeleted, err := s.Delete(ctx, shortAnchored.Comment.ID)
	if err != nil || hardDeleted != "hard" {
		t.Fatalf("Delete anchored reply-less = %q, %v", hardDeleted, err)
	}
	if found, err := s.FindByID(ctx, shortAnchored.Comment.ID, store.TopicCommentReadOptions{}); err != nil || found != nil {
		t.Fatalf("Find deleted = %#v, %v", found, err)
	}
	if mode, err := s.Delete(ctx, "tcm_missing"); err != nil || mode != "" {
		t.Fatalf("Delete missing = %q, %v", mode, err)
	}
}

func TestTopicCommentStoreThreadsRepliesPaginationSummaryAndTombstoneGC(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "bob")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	insertTopicRow(t, topicFixture{ID: "tpc_priv", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("private")})
	insertTopicRow(t, topicFixture{ID: "tpc_ws2", UserID: "bob", Favorite: boolPtr(false), WorkspaceID: ptr("ws2"), Visibility: ptr("public")})
	insertCommentMessage(t, "msg_1", "tpc_a", "alice", ptr("ws1"), "assistant", "anchor one")
	insertCommentMessage(t, "msg_2", "tpc_a", "alice", ptr("ws1"), "assistant", "anchor two")

	t0 := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	clock := t0
	ctx := testContext(t)
	s := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})
	bobStore := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "bob", WorkspaceID: ptr("ws1"), Clock: func() time.Time { return clock },
	})

	create := func(input store.CreateTopicCommentInput) *store.TopicCommentRecord {
		t.Helper()
		result, err := s.Create(ctx, input)
		if err != nil {
			t.Fatalf("Create %s: %v", input.ClientID, err)
		}
		return result.Comment
	}

	root1 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "root-1", Content: "root one", MessageID: ptr("msg_1")})
	clock = clock.Add(time.Minute)
	root2 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "root-2", Content: "root two"})
	clock = clock.Add(time.Minute)
	root3 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "root-3", Content: "root three", MessageID: ptr("msg_2")})
	clock = clock.Add(time.Minute)
	reply1 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-1", Content: "reply one", ParentCommentID: ptr(root1.ID)})
	clock = clock.Add(time.Minute)
	reply2 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-2", Content: "reply two", ParentCommentID: ptr(root1.ID)})
	clock = clock.Add(time.Minute)
	reply3 := create(store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply-3", Content: "reply three", ParentCommentID: ptr(root2.ID)})

	// ListThreads: newest-first root order, page size + cursor, message filter.
	firstPage, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_a", Limit: 2}, store.TopicCommentReadOptions{})
	if err != nil {
		t.Fatalf("ListThreads page 1: %v", err)
	}
	if len(firstPage.Items) != 2 || firstPage.Items[0].Root.ID != root3.ID ||
		firstPage.Items[1].Root.ID != root2.ID || firstPage.Items[1].ReplyCount != 1 ||
		firstPage.NextCursor == "" {
		t.Fatalf("ListThreads page 1 = %#v", firstPage)
	}
	secondPage, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{
		TopicID: "tpc_a", Limit: 2, Cursor: firstPage.NextCursor,
	}, store.TopicCommentReadOptions{})
	if err != nil {
		t.Fatalf("ListThreads page 2: %v", err)
	}
	if len(secondPage.Items) != 1 || secondPage.Items[0].Root.ID != root1.ID ||
		secondPage.Items[0].ReplyCount != 2 || secondPage.NextCursor != "" {
		t.Fatalf("ListThreads page 2 = %#v", secondPage)
	}
	anchoredPage, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{
		TopicID: "tpc_a", MessageID: ptr("msg_1"),
	}, store.TopicCommentReadOptions{})
	if err != nil || len(anchoredPage.Items) != 1 || anchoredPage.Items[0].Root.ID != root1.ID {
		t.Fatalf("ListThreads message filter = %#v, %v", anchoredPage, err)
	}
	if page, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_priv"}, store.TopicCommentReadOptions{}); err != nil {
		// alice owns the private topic, so it is visible to her.
		if len(page.Items) != 0 {
			t.Fatalf("private topic threads = %#v", page.Items)
		}
	} else if len(page.Items) != 0 {
		t.Fatalf("private topic threads = %#v", page.Items)
	}
	if _, err := bobStore.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_priv"}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("bob ListThreads private topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_missing"}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("ListThreads missing topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_a", Limit: -1}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("ListThreads negative limit = %v, want ErrInvalidInput", err)
	}

	// ListReplies: oldest-first, cursor + total only on first page.
	replyPage1, err := s.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: root1.ID, Limit: 1}, store.TopicCommentReadOptions{})
	if err != nil {
		t.Fatalf("ListReplies page 1: %v", err)
	}
	if len(replyPage1.Items) != 1 || replyPage1.Items[0].ID != reply1.ID ||
		replyPage1.Total == nil || *replyPage1.Total != 2 || replyPage1.NextCursor == "" {
		t.Fatalf("ListReplies page 1 = %#v", replyPage1)
	}
	replyPage2, err := s.ListReplies(ctx, store.ListTopicCommentRepliesParams{
		RootCommentID: root1.ID, Limit: 1, Cursor: replyPage1.NextCursor,
	}, store.TopicCommentReadOptions{})
	if err != nil {
		t.Fatalf("ListReplies page 2: %v", err)
	}
	if len(replyPage2.Items) != 1 || replyPage2.Items[0].ID != reply2.ID ||
		replyPage2.Total != nil || replyPage2.NextCursor != "" {
		t.Fatalf("ListReplies page 2 = %#v", replyPage2)
	}
	if _, err := s.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: "tcm_missing"}, store.TopicCommentReadOptions{}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("ListReplies missing root = %v, want ErrReferenceViolation", err)
	}
	if _, err := bobStore.ListReplies(ctx, store.ListTopicCommentRepliesParams{RootCommentID: root1.ID}, store.TopicCommentReadOptions{}); err != nil {
		t.Fatalf("bob ListReplies public topic: %v", err)
	}

	// Summary: live total = 6, anchored message count = 1 per anchored thread.
	summary, err := s.Summary(ctx, "tpc_a")
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.Total != 6 || len(summary.CountByMessage) != 2 ||
		summary.CountByMessage["msg_1"] != 1 || summary.CountByMessage["msg_2"] != 1 {
		t.Fatalf("Summary = %#v", summary)
	}
	if _, err := bobStore.Summary(ctx, "tpc_priv"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("bob Summary private topic = %v, want ErrTopicNotFound", err)
	}
	if _, err := s.Summary(ctx, "tpc_missing"); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("Summary missing topic = %v, want ErrTopicNotFound", err)
	}

	// Delete reply-less root3 -> hard delete.
	if mode, err := s.Delete(ctx, root3.ID); err != nil || mode != "hard" {
		t.Fatalf("Delete root3 = %q, %v", mode, err)
	}

	// Delete root1 with replies -> tombstone; replies survive and update/delete are frozen.
	clock = clock.Add(time.Hour)
	tombstoneAt := clock
	if mode, err := s.Delete(ctx, root1.ID); err != nil || mode != "soft" {
		t.Fatalf("Delete root1 = %q, %v", mode, err)
	}
	tomb, err := s.FindByID(ctx, root1.ID, store.TopicCommentReadOptions{})
	if err != nil || tomb == nil || tomb.Content != "" || tomb.EditorData != nil ||
		tomb.DeletedAt == nil || !tomb.DeletedAt.Equal(tombstoneAt) ||
		!tomb.UpdatedAt.Equal(tombstoneAt) || tomb.MessageID == nil || *tomb.MessageID != "msg_1" ||
		tomb.AnchorPreview == nil {
		t.Fatalf("tombstone = %#v, %v", tomb, err)
	}
	if mode, err := s.Delete(ctx, root1.ID); err != nil || mode != "" {
		t.Fatalf("Delete tombstone again = %q, %v", mode, err)
	}
	if res, err := s.Update(ctx, root1.ID, store.UpdateTopicCommentInput{Content: store.SetOptional("revive")}); err != nil || res != nil {
		t.Fatalf("Update tombstone = %#v, %v", res, err)
	}
	tombThreads, err := s.ListThreads(ctx, store.ListTopicCommentThreadsParams{TopicID: "tpc_a"}, store.TopicCommentReadOptions{})
	if err != nil {
		t.Fatalf("ListThreads after tombstone: %v", err)
	}
	if len(tombThreads.Items) != 2 || tombThreads.Items[0].Root.ID != root2.ID ||
		tombThreads.Items[0].ReplyCount != 1 || tombThreads.Items[1].Root.ID != root1.ID ||
		tombThreads.Items[1].ReplyCount != 2 {
		t.Fatalf("threads after tombstone = %#v", tombThreads.Items)
	}
	// Summary total drops to 4 live comments; anchored tombstone still counts as one thread.
	summaryAfter, err := s.Summary(ctx, "tpc_a")
	if err != nil {
		t.Fatalf("Summary after tombstone: %v", err)
	}
	if summaryAfter.Total != 4 || summaryAfter.CountByMessage["msg_1"] != 1 ||
		summaryAfter.CountByMessage["msg_2"] != 0 {
		t.Fatalf("Summary after tombstone = %#v", summaryAfter)
	}

	// Deleting replies: first keeps tombstone; last reply GCs the tombstone.
	if mode, err := s.Delete(ctx, reply1.ID); err != nil || mode != "hard" {
		t.Fatalf("Delete reply1 = %q, %v", mode, err)
	}
	if found, err := s.FindByID(ctx, root1.ID, store.TopicCommentReadOptions{}); err != nil || found == nil {
		t.Fatalf("root1 tombstone after first reply delete = %#v, %v", found, err)
	}
	if mode, err := s.Delete(ctx, reply2.ID); err != nil || mode != "hard" {
		t.Fatalf("Delete reply2 = %q, %v", mode, err)
	}
	if found, err := s.FindByID(ctx, root1.ID, store.TopicCommentReadOptions{}); err != nil || found != nil {
		t.Fatalf("root1 after last reply delete = %#v, %v", found, err)
	}
	if mode, err := s.Delete(ctx, reply3.ID); err != nil || mode != "hard" {
		t.Fatalf("Delete reply3 = %q, %v", mode, err)
	}

	// Moderation lifecycle on bob's comment: moderator removal, restore window,
	// expired restore, and read predicate/redaction prerequisites.
	bobComment, err := bobStore.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "bob-1", Content: "bob text", EditorData: map[string]any{"x": float64(1)}})
	if err != nil {
		t.Fatalf("bob create: %v", err)
	}
	clock = clock.Add(time.Hour)
	moderationStart := clock
	moderated, err := s.ModerateRemove(ctx, bobComment.Comment.ID)
	if err != nil || moderated == nil || moderated.ModeratedAt == nil || !moderated.ModeratedAt.Equal(moderationStart) ||
		moderated.ModeratedByUserID == nil || *moderated.ModeratedByUserID != "alice" ||
		moderated.ModerationExpiresAt == nil || !moderated.ModerationExpiresAt.Equal(moderationStart.Add(store.TopicCommentModerationRecovery)) ||
		moderated.Content != "bob text" || !moderated.UpdatedAt.Equal(moderated.CreatedAt) {
		t.Fatalf("moderated = %#v, %v", moderated, err)
	}
	if self, err := s.ModerateRemove(ctx, root2.ID); err != nil || self != nil {
		t.Fatalf("self ModerateRemove = %#v, %v", self, err)
	}
	// Non-moderator sees own moderated row; other workspace members do not.
	if own, err := bobStore.FindByID(ctx, bobComment.Comment.ID, store.TopicCommentReadOptions{}); err != nil || own == nil || own.Content != "bob text" {
		t.Fatalf("bob own moderated FindByID = %#v, %v", own, err)
	}
	if hidden, err := s.FindByID(ctx, bobComment.Comment.ID, store.TopicCommentReadOptions{}); err != nil || hidden != nil {
		t.Fatalf("alice FindByID moderated other = %#v, %v", hidden, err)
	}
	if all, err := s.FindByID(ctx, bobComment.Comment.ID, store.TopicCommentReadOptions{IncludeAllModerated: true}); err != nil || all == nil {
		t.Fatalf("IncludeAllModerated FindByID = %#v, %v", all, err)
	}
	if _, err := bobStore.RestoreModerated(ctx, bobComment.Comment.ID); err != nil {
		t.Fatalf("non-moderator RestoreModerated error: %v", err)
	}
	if restoredByBob, err := bobStore.RestoreModerated(ctx, bobComment.Comment.ID); err != nil || restoredByBob != nil {
		t.Fatalf("non-moderator RestoreModerated = %#v, %v", restoredByBob, err)
	}
	restored, err := s.RestoreModerated(ctx, bobComment.Comment.ID)
	if err != nil || restored == nil || restored.ModeratedAt != nil ||
		restored.ModeratedByUserID != nil || restored.ModerationExpiresAt != nil ||
		restored.Content != "bob text" || !restored.UpdatedAt.Equal(moderated.CreatedAt) {
		t.Fatalf("RestoreModerated = %#v, %v", restored, err)
	}
	// Moderate again and let the window expire.
	if _, err := s.ModerateRemove(ctx, bobComment.Comment.ID); err != nil {
		t.Fatalf("ModerateRemove again: %v", err)
	}
	clock = clock.Add(store.TopicCommentModerationRecovery + time.Second)
	if expired, err := s.RestoreModerated(ctx, bobComment.Comment.ID); !errors.Is(err, store.ErrModerationExpired) || expired != nil {
		t.Fatalf("expired RestoreModerated = %#v, %v", expired, err)
	}
}

func TestTopicCommentStoreCascadeAndFKBehavior(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	insertCommentMessage(t, "msg_a", "tpc_a", "alice", ptr("ws1"), "user", "anchor content")
	ctx := testContext(t)
	s := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{UserID: "alice", WorkspaceID: ptr("ws1")})
	root, err := s.Create(ctx, store.CreateTopicCommentInput{
		TopicID: "tpc_a", ClientID: "root", Content: "root", MessageID: ptr("msg_a"),
		MentionedUserIDs: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("Create anchored root: %v", err)
	}
	reply, err := s.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_a", ClientID: "reply", Content: "reply", ParentCommentID: ptr(root.Comment.ID)})
	if err != nil {
		t.Fatalf("Create reply: %v", err)
	}

	// Deleting the anchor message sets message_id NULL but retains anchor_preview.
	execSQL(t, `DELETE FROM messages WHERE id = 'msg_a'`)
	orphaned, err := s.FindByID(ctx, root.Comment.ID, store.TopicCommentReadOptions{})
	if err != nil || orphaned == nil || orphaned.MessageID != nil || orphaned.AnchorPreview == nil ||
		orphaned.AnchorPreview["excerpt"] != "anchor content" {
		t.Fatalf("orphaned anchored comment = %#v, %v", orphaned, err)
	}

	// Deleting the topic cascades comments and mentions (and replies).
	execSQL(t, `DELETE FROM topics WHERE id = 'tpc_a'`)
	for _, id := range []string{root.Comment.ID, reply.Comment.ID} {
		if found, err := s.FindByID(ctx, id, store.TopicCommentReadOptions{}); err != nil || found != nil {
			t.Fatalf("FindByID after topic delete %s = %#v, %v", id, found, err)
		}
	}
	var commentCount int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM topic_comments WHERE topic_id = 'tpc_a'`).Scan(&commentCount); err != nil {
		t.Fatalf("count comments after topic delete: %v", err)
	}
	if commentCount != 0 {
		t.Fatalf("comments remaining after topic delete = %d", commentCount)
	}
	var mentionCount int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM topic_comment_mentions WHERE comment_id = $1`, root.Comment.ID).Scan(&mentionCount); err != nil {
		t.Fatalf("count mentions after topic delete: %v", err)
	}
	if mentionCount != 0 {
		t.Fatalf("mentions remaining after topic delete = %d", mentionCount)
	}

	// Unique idempotency key ignores tombstoned rows? No: retry returns existing.
	insertTopicRow(t, topicFixture{ID: "tpc_b", UserID: "alice", Favorite: boolPtr(false), WorkspaceID: ptr("ws1"), Visibility: ptr("public")})
	first, err := s.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_b", ClientID: "same", Content: "one"})
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	if _, err := s.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_b", ClientID: "same", Content: "two"}); err != nil {
		t.Fatalf("Create duplicate: %v", err)
	}
	// A hard delete then allows the idempotency key to be reused? Baseline
	// unique index covers deleted rows, and delete removes the row, so reuse works.
	if mode, err := s.Delete(ctx, first.Comment.ID); err != nil || mode != "hard" {
		t.Fatalf("Delete first = %q, %v", mode, err)
	}
	reused, err := s.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_b", ClientID: "same", Content: "three"})
	if err != nil || reused.IsDuplicate || reused.Comment.ID == first.Comment.ID {
		t.Fatalf("reuse client id after delete = %#v, %v", reused, err)
	}

	// Store errors never include SQL text or bound values.
	_, err = s.Create(ctx, store.CreateTopicCommentInput{TopicID: "tpc_missing", ClientID: "missing", Content: "x"})
	if err == nil || strings.Contains(err.Error(), "SELECT") || strings.Contains(err.Error(), "tpc_missing") {
		t.Fatalf("unsafe error = %v", err)
	}
}
