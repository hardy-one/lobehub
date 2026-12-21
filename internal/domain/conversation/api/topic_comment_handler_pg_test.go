package api_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func apiCommentMentionIDs(t *testing.T, commentID string) []string {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(),
		`SELECT mentioned_user_id FROM topic_comment_mentions WHERE comment_id = $1 ORDER BY mentioned_user_id`,
		commentID)
	if err != nil {
		t.Fatalf("query comment mentions: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			t.Fatalf("scan comment mention: %v", scanErr)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate comment mentions: %v", err)
	}
	return ids
}

func TestTopicCommentHandlerCRUDScopeAndValidation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	for _, user := range []string{"alice", "bob", "carol"} {
		insertAPIWorkspaceMember(t, "ws1", user)
	}
	insertRawTopic(t, "tpc_pub", "alice", "ws1", "public", "", "Public topic")
	insertRawTopic(t, "tpc_priv", "alice", "ws1", "private", "", "Private topic")
	insertRawTopic(t, "tpc_bob", "bob", "ws1", "public", "", "Bob topic")
	insertRawTopic(t, "tpc_ws2", "carol", "ws2", "public", "", "WS2 topic")
	insertRawTopic(t, "tpc_visitor", "alice", "ws1", "public", "visitor-1", "Visitor topic")
	insertRawTopic(t, "tpc_personal", "alice", "", "", "", "Personal topic")

	longBody := strings.Repeat("a", 199) + "😀tail"
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_anchor", Role: "assistant", Content: strPtr(longBody),
		UserID: "alice", TopicID: strPtr("tpc_pub"), WorkspaceID: strPtr("ws1"),
	})
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_other", Role: "assistant", Content: strPtr("other"),
		UserID: "bob", TopicID: strPtr("tpc_bob"), WorkspaceID: strPtr("ws1"),
	})
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_deleted", Role: "assistant", Content: strPtr("gone"),
		UserID: "alice", TopicID: strPtr("tpc_pub"), WorkspaceID: strPtr("ws1"),
		IsDeleted: boolPtr(true),
	})

	ctx := topicTestContext(t)
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	carolWS2 := startTopicServer(t, testDB, testActor(t, "carol", "ws2"))
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	forgedBob := startTopicServer(t, testDB, testActor(t, "bob", "ws1"), withRequestHeaders(map[string]string{
		"X-User-Id": "alice", "X-Workspace-Id": "ws1",
	}))

	editor := mustValue(t, map[string]any{
		"root": map[string]any{
			"type": "paragraph",
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "carol"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "alice"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "dave"}},
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "bob"}},
			},
		},
	})
	createResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "  client-1  ", Content: "  hello  ", EditorData: editor,
	}))
	if err != nil {
		t.Fatalf("CreateTopicComment: %v", err)
	}
	created := createResp.Msg.GetComment()
	if !strings.HasPrefix(created.GetId(), "tcm_") || len(created.GetId()) != 16 {
		t.Fatalf("generated comment id = %q", created.GetId())
	}
	if createResp.Msg.GetIsDuplicate() || created.GetTopicId() != "tpc_pub" ||
		created.GetWorkspaceId() != "ws1" || created.GetAuthorUserId() != "alice" ||
		created.GetContent() != "hello" || created.GetClientId() != "client-1" ||
		created.MessageId != nil || created.ParentCommentId != nil ||
		created.AnchorPreview != nil || created.DeletedAt != nil || created.ModeratedAt != nil ||
		created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil {
		t.Fatalf("created comment = %#v", created)
	}
	if got := created.GetEditorData().AsInterface(); got == nil {
		t.Fatalf("editorData not round-tripped: %#v", created.EditorData)
	}
	if mentions := apiCommentMentionIDs(t, created.GetId()); !reflect.DeepEqual(mentions, []string{"bob", "carol"}) {
		t.Fatalf("stored mentions = %v, want [bob carol]", mentions)
	}

	// Idempotent retry returns the existing row and preserves mentions.
	dupResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "client-1", Content: "different",
	}))
	if err != nil {
		t.Fatalf("duplicate CreateTopicComment: %v", err)
	}
	if !dupResp.Msg.GetIsDuplicate() || dupResp.Msg.GetComment().GetId() != created.GetId() ||
		dupResp.Msg.GetComment().GetContent() != "hello" {
		t.Fatalf("duplicate response = %#v", dupResp.Msg)
	}
	if mentions := apiCommentMentionIDs(t, created.GetId()); !reflect.DeepEqual(mentions, []string{"bob", "carol"}) {
		t.Fatalf("mentions after duplicate = %v", mentions)
	}
	bobSameClient, err := bobWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "client-1", Content: "bob comment",
	}))
	if err != nil || bobSameClient.Msg.GetIsDuplicate() ||
		bobSameClient.Msg.GetComment().GetId() == created.GetId() {
		t.Fatalf("bob same client = %#v, %v", bobSameClient, err)
	}

	// Anchored comment snapshots a surrogate-safe excerpt.
	anchorResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "anchor-1", Content: "on message", MessageId: strPtr("msg_anchor"),
	}))
	if err != nil {
		t.Fatalf("CreateTopicComment anchored: %v", err)
	}
	anchored := anchorResp.Msg.GetComment()
	if anchored.GetMessageId() != "msg_anchor" ||
		anchored.GetAnchorPreview().GetFields()["excerpt"].GetStringValue() != strings.Repeat("a", 199) ||
		anchored.GetAnchorPreview().GetFields()["role"].GetStringValue() != "assistant" {
		t.Fatalf("anchored comment = %#v", anchored)
	}

	// Reply creation and validation.
	replyResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "reply-1", Content: "first reply",
		ParentCommentId: strPtr(created.GetId()),
	}))
	if err != nil {
		t.Fatalf("CreateTopicComment reply: %v", err)
	}
	reply := replyResp.Msg.GetComment()
	if reply.GetParentCommentId() != created.GetId() || reply.MessageId != nil || reply.AnchorPreview != nil {
		t.Fatalf("reply = %#v", reply)
	}
	invalidCalls := []struct {
		name string
		req  *conversationv1.CreateTopicCommentRequest
	}{
		{"reply to reply", &conversationv1.CreateTopicCommentRequest{
			TopicId: "tpc_pub", ClientId: "reply-2", Content: "x", ParentCommentId: strPtr(reply.GetId()),
		}},
		{"reply with anchor", &conversationv1.CreateTopicCommentRequest{
			TopicId: "tpc_pub", ClientId: "reply-3", Content: "x",
			ParentCommentId: strPtr(created.GetId()), MessageId: strPtr("msg_anchor"),
		}},
	}
	for _, tc := range invalidCalls {
		t.Run(tc.name, func(t *testing.T) {
			_, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, connect.CodeInvalidArgument)
		})
	}
	otherTopicResp, err := bobWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_bob", ClientId: "other-topic", Content: "on other topic",
	}))
	if err != nil {
		t.Fatalf("create other topic comment: %v", err)
	}
	otherTopicCommentID := otherTopicResp.Msg.GetComment().GetId()
	notFoundCreates := []struct {
		name string
		req  *conversationv1.CreateTopicCommentRequest
		want string
	}{
		{"missing topic", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_missing", ClientId: "c", Content: "x"}, "topic not found"},
		{"missing message", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_pub", ClientId: "c", Content: "x", MessageId: strPtr("msg_missing")}, "referenced record not found"},
		{"message other topic", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_pub", ClientId: "c", Content: "x", MessageId: strPtr("msg_other")}, "referenced record not found"},
		{"deleted message", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_pub", ClientId: "c", Content: "x", MessageId: strPtr("msg_deleted")}, "referenced record not found"},
		{"missing parent", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_pub", ClientId: "c", Content: "x", ParentCommentId: strPtr("tcm_missing")}, "referenced record not found"},
		{"cross topic parent", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_pub", ClientId: "c", Content: "x", ParentCommentId: strPtr(otherTopicCommentID)}, "referenced record not found"},
		{"personal topic", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_personal", ClientId: "c", Content: "x"}, "topic not found"},
		{"visitor topic", &conversationv1.CreateTopicCommentRequest{TopicId: "tpc_visitor", ClientId: "c", Content: "x"}, "topic not found"},
	}
	for _, tc := range notFoundCreates {
		t.Run(tc.name, func(t *testing.T) {
			_, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(tc.req))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != tc.want {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.want)
			}
		})
	}
	_, err = bobWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_priv", ClientId: "c", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = carolWS2.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "c", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Private-topic comment creation by owner, then cross-user read isolation.
	privResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_priv", ClientId: "priv-1", Content: "private comment",
	}))
	if err != nil {
		t.Fatalf("create on private topic: %v", err)
	}
	privComment := privResp.Msg.GetComment()
	if _, err := aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: privComment.GetId()})); err != nil {
		t.Fatalf("owner GetTopicComment private: %v", err)
	}
	for name, server := range map[string]topicTestServer{
		"bob workspace":         bobWS,
		"carol other workspace": carolWS2,
		"forged bob":            forgedBob,
	} {
		t.Run("Get private comment "+name, func(t *testing.T) {
			_, err := server.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: privComment.GetId()}))
			requireCode(t, err, connect.CodeNotFound)
		})
	}
	getResp, err := aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: created.GetId()}))
	if err != nil || getResp.Msg.GetComment().GetContent() != "hello" {
		t.Fatalf("GetTopicComment = %#v, %v", getResp, err)
	}
	if got, err := bobWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: created.GetId()})); err != nil ||
		got.Msg.GetComment().GetId() != created.GetId() {
		t.Fatalf("bob Get public comment = %#v, %v", got, err)
	}
	if _, err := aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "tcm_missing"})); err == nil {
		t.Fatal("GetTopicComment missing should fail")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alicePersonal.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: created.GetId()})); err == nil {
		t.Fatal("personal GetTopicComment should fail")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Update: content + mention replacement, then clearing editorData.
	updateEditor := mustValue(t, map[string]any{
		"root": map[string]any{
			"children": []any{
				map[string]any{"type": "mention", "metadata": map[string]any{"type": "member", "id": "carol"}},
			},
		},
	})
	updateResp, err := aliceWS.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
		Id: created.GetId(), Content: strPtr("  updated  "), EditorData: updateEditor,
	}))
	if err != nil {
		t.Fatalf("UpdateTopicComment: %v", err)
	}
	updated := updateResp.Msg.GetComment()
	if updated.GetContent() != "updated" ||
		!updated.GetUpdatedAt().AsTime().After(created.GetUpdatedAt().AsTime()) {
		t.Fatalf("updated comment = %#v", updated)
	}
	if mentions := apiCommentMentionIDs(t, created.GetId()); !reflect.DeepEqual(mentions, []string{"carol"}) {
		t.Fatalf("mentions after update = %v", mentions)
	}
	clearResp, err := aliceWS.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
		Id: created.GetId(), EditorData: mustValue(t, nil),
	}))
	if err != nil || clearResp.Msg.GetComment().EditorData != nil {
		t.Fatalf("clear editorData = %#v, %v", clearResp, err)
	}
	if mentions := apiCommentMentionIDs(t, created.GetId()); len(mentions) != 0 {
		t.Fatalf("mentions after clearing editorData = %v", mentions)
	}
	for _, tc := range []struct {
		name   string
		server topicTestServer
		req    *conversationv1.UpdateTopicCommentRequest
		code   connect.Code
	}{
		{"bob update alice", bobWS, &conversationv1.UpdateTopicCommentRequest{Id: created.GetId(), Content: strPtr("hack")}, connect.CodeNotFound},
		{"missing comment", aliceWS, &conversationv1.UpdateTopicCommentRequest{Id: "tcm_missing", Content: strPtr("x")}, connect.CodeNotFound},
		{"blank content", aliceWS, &conversationv1.UpdateTopicCommentRequest{Id: created.GetId(), Content: strPtr("  ")}, connect.CodeInvalidArgument},
		{"oversized editor", aliceWS, &conversationv1.UpdateTopicCommentRequest{
			Id: created.GetId(), EditorData: mustValue(t, map[string]any{"big": strings.Repeat("x", 129*1024)}),
		}, connect.CodeInvalidArgument},
	} {
		t.Run("Update "+tc.name, func(t *testing.T) {
			_, err := tc.server.client.UpdateTopicComment(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, tc.code)
		})
	}

	// Delete: hard delete reply-less, tombstone with replies, GC last reply, scope checks.
	hardResp, err := aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: anchored.GetId()}))
	if err != nil || hardResp.Msg.GetMode() != conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_HARD {
		t.Fatalf("DeleteTopicComment hard = %#v, %v", hardResp, err)
	}
	_, err = aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: anchored.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	softResp, err := aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: created.GetId()}))
	if err != nil || softResp.Msg.GetMode() != conversationv1.TopicCommentDeleteMode_TOPIC_COMMENT_DELETE_MODE_SOFT {
		t.Fatalf("DeleteTopicComment soft = %#v, %v", softResp, err)
	}
	tombResp, err := aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("Get tombstone: %v", err)
	}
	tomb := tombResp.Msg.GetComment()
	if tomb.GetContent() != "" || tomb.DeletedAt == nil || tomb.GetParentCommentId() != "" ||
		tomb.GetMessageId() != "" || tomb.GetClientId() != "client-1" {
		t.Fatalf("tombstone comment = %#v", tomb)
	}
	_, err = aliceWS.client.UpdateTopicComment(ctx, connect.NewRequest(&conversationv1.UpdateTopicCommentRequest{
		Id: created.GetId(), Content: strPtr("revive"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: reply.GetId()}))
	if err != nil {
		t.Fatalf("Delete reply: %v", err)
	}
	_, err = aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	_, err = bobWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: bobSameClient.Msg.GetComment().GetId()}))
	if err != nil {
		t.Fatalf("bob delete own: %v", err)
	}
	// Alice cannot delete bob's reply (author-only).
	_, err = bobWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_pub", ClientId: "bob-2", Content: "bob owned",
	}))
	if err != nil {
		t.Fatalf("bob create second: %v", err)
	}
	_, err = aliceWS.client.DeleteTopicComment(ctx, connect.NewRequest(&conversationv1.DeleteTopicCommentRequest{Id: "tcm_missing"}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestTopicCommentHandlerPaginationSummaryModerationAndCascade(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertAPIWorkspaceMember(t, "ws1", "alice")
	insertAPIWorkspaceMember(t, "ws1", "bob")
	insertRawTopic(t, "tpc_pub", "alice", "ws1", "public", "", "Public topic")
	insertRawTopic(t, "tpc_priv", "alice", "ws1", "private", "", "Private topic")
	insertRawTopic(t, "tpc_cascade", "alice", "ws1", "public", "", "Cascade topic")
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_1", Role: "assistant", Content: strPtr("one"),
		UserID: "alice", TopicID: strPtr("tpc_pub"), WorkspaceID: strPtr("ws1"),
	})
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_2", Role: "assistant", Content: strPtr("two"),
		UserID: "alice", TopicID: strPtr("tpc_pub"), WorkspaceID: strPtr("ws1"),
	})
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_cascade", Role: "assistant", Content: strPtr("cascade anchor"),
		UserID: "alice", TopicID: strPtr("tpc_cascade"), WorkspaceID: strPtr("ws1"),
	})

	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	anchor1 := map[string]any{"excerpt": "one", "role": "assistant"}
	anchor2 := map[string]any{"excerpt": "two", "role": "assistant"}
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_root1", TopicID: "tpc_pub", MessageID: strPtr("msg_1"), AuthorUserID: strPtr("alice"), WorkspaceID: "ws1", Content: "root one", ClientID: "r1", AnchorPreview: anchor1, CreatedAt: base.Add(1 * time.Minute)})
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_root2", TopicID: "tpc_pub", AuthorUserID: strPtr("bob"), WorkspaceID: "ws1", Content: "root two", ClientID: "r2", CreatedAt: base.Add(2 * time.Minute)})
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_root3", TopicID: "tpc_pub", MessageID: strPtr("msg_1"), AuthorUserID: strPtr("alice"), WorkspaceID: "ws1", Content: "root three", ClientID: "r3", AnchorPreview: anchor1, CreatedAt: base.Add(3 * time.Minute)})
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_reply1", TopicID: "tpc_pub", ParentCommentID: strPtr("tcm_root1"), AuthorUserID: strPtr("bob"), WorkspaceID: "ws1", Content: "reply one", ClientID: "rp1", CreatedAt: base.Add(4 * time.Minute)})
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_reply2", TopicID: "tpc_pub", ParentCommentID: strPtr("tcm_root1"), AuthorUserID: strPtr("alice"), WorkspaceID: "ws1", Content: "reply two", ClientID: "rp2", CreatedAt: base.Add(5 * time.Minute)})
	insertAPITopicComment(t, apiTopicCommentFixture{ID: "tcm_reply3", TopicID: "tpc_pub", ParentCommentID: strPtr("tcm_root2"), AuthorUserID: strPtr("alice"), WorkspaceID: "ws1", Content: "reply three", ClientID: "rp3", CreatedAt: base.Add(6 * time.Minute)})
	// Anchored tombstone kept alive by one live reply (created latest).
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "tcm_root4", TopicID: "tpc_pub", MessageID: strPtr("msg_2"), AuthorUserID: strPtr("alice"),
		WorkspaceID: "ws1", Content: "", ClientID: "r4", AnchorPreview: anchor2,
		DeletedAt: timePtr(base.Add(8 * time.Minute)), CreatedAt: base.Add(7 * time.Minute), UpdatedAt: base.Add(8 * time.Minute),
	})
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "tcm_reply4", TopicID: "tpc_pub", ParentCommentID: strPtr("tcm_root4"), AuthorUserID: strPtr("bob"),
		WorkspaceID: "ws1", Content: "reply four", ClientID: "rp4", CreatedAt: base.Add(9 * time.Minute),
	})

	ctx := topicTestContext(t)
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))

	// ListThreads: newest-first root order, cursor pagination, reply counts, filter.
	page1Resp, err := aliceWS.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
		TopicId: "tpc_pub", Limit: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("ListTopicCommentThreads page 1: %v", err)
	}
	page1 := page1Resp.Msg
	if len(page1.GetItems()) != 2 || page1.GetItems()[0].GetRoot().GetId() != "tcm_root4" ||
		page1.GetItems()[0].GetReplyCount() != 1 || page1.GetItems()[1].GetRoot().GetId() != "tcm_root3" ||
		page1.GetItems()[1].GetReplyCount() != 0 || page1.NextCursor == nil || *page1.NextCursor == "" {
		t.Fatalf("threads page 1 = %#v", page1)
	}
	page2Resp, err := aliceWS.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
		TopicId: "tpc_pub", Limit: int32Ptr(2), Cursor: page1.NextCursor,
	}))
	if err != nil {
		t.Fatalf("ListTopicCommentThreads page 2: %v", err)
	}
	page2 := page2Resp.Msg
	if len(page2.GetItems()) != 2 || page2.GetItems()[0].GetRoot().GetId() != "tcm_root2" ||
		page2.GetItems()[0].GetReplyCount() != 1 ||
		page2.GetItems()[1].GetRoot().GetId() != "tcm_root1" ||
		page2.GetItems()[1].GetReplyCount() != 2 || page2.NextCursor != nil {
		t.Fatalf("threads page 2 = %#v", page2)
	}
	filteredResp, err := aliceWS.client.ListTopicCommentThreads(ctx, connect.NewRequest(&conversationv1.ListTopicCommentThreadsRequest{
		TopicId: "tpc_pub", MessageId: strPtr("msg_1"),
	}))
	if err != nil {
		t.Fatalf("ListTopicCommentThreads message filter: %v", err)
	}
	filteredIDs := make([]string, len(filteredResp.Msg.GetItems()))
	for i, item := range filteredResp.Msg.GetItems() {
		filteredIDs[i] = item.GetRoot().GetId()
	}
	if !reflect.DeepEqual(filteredIDs, []string{"tcm_root3", "tcm_root1"}) {
		t.Fatalf("filtered thread ids = %v", filteredIDs)
	}
	for _, tc := range []struct {
		name string
		req  *conversationv1.ListTopicCommentThreadsRequest
		code connect.Code
	}{
		{"missing topic", &conversationv1.ListTopicCommentThreadsRequest{TopicId: "tpc_missing"}, connect.CodeNotFound},
		{"private topic", &conversationv1.ListTopicCommentThreadsRequest{TopicId: "tpc_priv"}, connect.CodeNotFound},
	} {
		t.Run("ListThreads "+tc.name, func(t *testing.T) {
			server := aliceWS
			if tc.name == "private topic" {
				server = bobWS
			}
			_, err := server.client.ListTopicCommentThreads(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, tc.code)
		})
	}

	// ListReplies: ascending cursor pagination, total only on first page.
	replies1Resp, err := aliceWS.client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{
		RootCommentId: "tcm_root1", Limit: int32Ptr(1),
	}))
	if err != nil {
		t.Fatalf("ListTopicCommentReplies page 1: %v", err)
	}
	replies1 := replies1Resp.Msg
	if len(replies1.GetItems()) != 1 || replies1.GetItems()[0].GetId() != "tcm_reply1" ||
		replies1.Total == nil || *replies1.Total != 2 || replies1.NextCursor == nil ||
		*replies1.NextCursor == "" {
		t.Fatalf("replies page 1 = %#v", replies1)
	}
	replies2Resp, err := aliceWS.client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{
		RootCommentId: "tcm_root1", Limit: int32Ptr(1), Cursor: replies1.NextCursor,
	}))
	if err != nil {
		t.Fatalf("ListTopicCommentReplies page 2: %v", err)
	}
	replies2 := replies2Resp.Msg
	if len(replies2.GetItems()) != 1 || replies2.GetItems()[0].GetId() != "tcm_reply2" ||
		replies2.Total != nil || replies2.NextCursor != nil {
		t.Fatalf("replies page 2 = %#v", replies2)
	}
	_, err = aliceWS.client.ListTopicCommentReplies(ctx, connect.NewRequest(&conversationv1.ListTopicCommentRepliesRequest{
		RootCommentId: "tcm_missing",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Summary: live total and per-message live thread counts.
	summaryResp, err := aliceWS.client.GetTopicCommentSummary(ctx, connect.NewRequest(&conversationv1.GetTopicCommentSummaryRequest{
		TopicId: "tpc_pub",
	}))
	if err != nil {
		t.Fatalf("GetTopicCommentSummary: %v", err)
	}
	summary := summaryResp.Msg.GetSummary()
	if summary.GetTotal() != 7 {
		t.Fatalf("summary total = %d, want 7", summary.GetTotal())
	}
	if !reflect.DeepEqual(summary.GetCountByMessage(), map[string]int64{"msg_1": 2, "msg_2": 1}) {
		t.Fatalf("summary count_by_message = %v", summary.GetCountByMessage())
	}
	_, err = bobWS.client.GetTopicCommentSummary(ctx, connect.NewRequest(&conversationv1.GetTopicCommentSummaryRequest{TopicId: "tpc_priv"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.client.GetTopicCommentSummary(ctx, connect.NewRequest(&conversationv1.GetTopicCommentSummaryRequest{TopicId: "tpc_missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// Moderation via store, then API read redaction + moderator-only restore.
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "tcm_moderated", TopicID: "tpc_pub", AuthorUserID: strPtr("bob"), WorkspaceID: "ws1",
		Content: "bob secret", ClientID: "mod-1", EditorData: map[string]any{"x": 1},
		CreatedAt: base.Add(10 * time.Minute),
	})
	modStore := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{UserID: "alice", WorkspaceID: strPtr("ws1")})
	if _, err := modStore.ModerateRemove(ctx, "tcm_moderated"); err != nil {
		t.Fatalf("ModerateRemove: %v", err)
	}
	ownModResp, err := bobWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "tcm_moderated"}))
	if err != nil {
		t.Fatalf("author Get moderated: %v", err)
	}
	ownMod := ownModResp.Msg.GetComment()
	if ownMod.GetContent() != "" || ownMod.EditorData != nil || ownMod.ModeratedAt == nil {

		t.Fatalf("redacted moderated comment = %#v", ownMod)
	}
	_, err = aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "tcm_moderated"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: "tcm_moderated"}))
	requireCode(t, err, connect.CodeNotFound)
	restoredResp, err := aliceWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: "tcm_moderated"}))
	if err != nil {
		t.Fatalf("moderator RestoreTopicComment: %v", err)
	}
	restored := restoredResp.Msg.GetComment()
	if restored.GetContent() != "bob secret" || restored.ModeratedAt != nil ||
		restored.GetEditorData() == nil {
		t.Fatalf("restored comment = %#v", restored)
	}
	// Expired moderation window rejects restore with a fixed InvalidArgument.
	expiredAt := base.Add(-time.Hour)
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "tcm_expired_mod", TopicID: "tpc_pub", AuthorUserID: strPtr("bob"), WorkspaceID: "ws1",
		Content: "expired", ClientID: "mod-2", ModeratedAt: &expiredAt,
		ModeratedByUserID: strPtr("alice"), ModerationExpiresAt: &expiredAt,
		CreatedAt: base.Add(11 * time.Minute),
	})
	_, err = aliceWS.client.RestoreTopicComment(ctx, connect.NewRequest(&conversationv1.RestoreTopicCommentRequest{Id: "tcm_expired_mod"}))
	connectErr := requireCode(t, err, connect.CodeInvalidArgument)
	if connectErr.Message() != "topic comment moderation window has expired" {
		t.Fatalf("expired restore message = %q", connectErr.Message())
	}

	// Anchor message delete keeps anchor_preview and clears message_id; topic delete cascades.
	cascadeResp, err := aliceWS.client.CreateTopicComment(ctx, connect.NewRequest(&conversationv1.CreateTopicCommentRequest{
		TopicId: "tpc_cascade", ClientId: "cascade-1", Content: "cascade comment",
		MessageId: strPtr("msg_cascade"),
	}))
	if err != nil {
		t.Fatalf("create cascade comment: %v", err)
	}
	cascadeID := cascadeResp.Msg.GetComment().GetId()
	execSQL(t, `DELETE FROM messages WHERE id = 'msg_cascade'`)
	orphanResp, err := aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: cascadeID}))
	if err != nil {
		t.Fatalf("get orphaned anchored comment: %v", err)
	}
	if orphanResp.Msg.GetComment().MessageId != nil ||
		orphanResp.Msg.GetComment().GetAnchorPreview().GetFields()["excerpt"].GetStringValue() != "cascade anchor" {
		t.Fatalf("orphaned anchored comment = %#v", orphanResp.Msg.GetComment())
	}
	_, err = aliceWS.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: "tpc_cascade"}))
	if err != nil {
		t.Fatalf("DeleteTopic cascade: %v", err)
	}
	_, err = aliceWS.client.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: cascadeID}))
	requireCode(t, err, connect.CodeNotFound)
	var remaining int
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT count(*) FROM topic_comments WHERE topic_id = 'tpc_cascade'`).Scan(&remaining); err != nil {
		t.Fatalf("count comments after topic delete: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("comments remaining after topic delete = %d", remaining)
	}
}
