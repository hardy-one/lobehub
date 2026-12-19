package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestMessageHandlerDeleteSoftDeleteRestoreAndPurge(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertProject(t, "prj_proj", "alice", nil)
	insertAPITopic(t, "tpc_del", "alice", nil, nil, nil)
	execSQL(t, `UPDATE topics SET project_id = 'prj_proj' WHERE id = 'tpc_del'`)

	insertAPIMessage(t, apiMessageFixture{ID: "p", UserID: "alice", TopicID: strPtr("tpc_del"), CreatedAt: apiMessageTime(0)})
	insertAPIMessage(t, apiMessageFixture{
		ID: "r", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("p"),
		Tools:     []any{map[string]any{"id": "call_1", "identifier": "search"}},
		CreatedAt: apiMessageTime(time.Minute),
	})
	insertAPIMessage(t, apiMessageFixture{ID: "c", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("r"), CreatedAt: apiMessageTime(2 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "tc", UserID: "alice", Role: "tool", Content: strPtr("result"), CreatedAt: apiMessageTime(3 * time.Minute)})
	insertAPIMessagePlugin(t, "tc", "call_1", "alice", nil)
	insertAPIMessage(t, apiMessageFixture{ID: "u", UserID: "alice", CreatedAt: apiMessageTime(4 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "bob_msg", UserID: "bob", CreatedAt: apiMessageTime(5 * time.Minute)})

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	soft, err := client.SoftDeleteMessages(ctx, connect.NewRequest(&conversationv1.SoftDeleteMessagesRequest{Ids: []string{"r"}}))
	if err != nil {
		t.Fatalf("SoftDeleteMessages: %v", err)
	}
	if len(soft.Msg.GetMessages()) != 2 {
		t.Fatalf("SoftDeleteMessages entries = %d, want 2", len(soft.Msg.GetMessages()))
	}
	var requested, companion *conversationv1.SoftDeletedMessage
	for _, entry := range soft.Msg.GetMessages() {
		if entry.GetId() == "r" {
			requested = entry
		}
		if entry.GetId() == "tc" {
			companion = entry
		}
	}
	if requested == nil || companion == nil {
		t.Fatalf("missing soft delete entries: %#v / %#v", requested, companion)
	}
	if requested.GetIsCompanion() || requested.GetProjectId() != "prj_proj" || requested.GetTopicId() != "tpc_del" ||
		requested.GetParentId() != "p" || len(requested.GetChildIds()) != 1 || requested.GetChildIds()[0] != "c" {
		t.Fatalf("requested entry = %#v", requested)
	}
	if !companion.GetIsCompanion() || companion.GetOwnerId() != "r" {
		t.Fatalf("companion entry = %#v", companion)
	}
	requireCode(t, func() error {
		_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "r"}))
		return err
	}(), connect.CodeNotFound)
	trashed, err := client.ListTrashedMessages(ctx, connect.NewRequest(&conversationv1.ListTrashedMessagesRequest{
		Ids: []string{"tc", "r", "r", "u", "missing"},
	}))
	if err != nil || len(trashed.Msg.GetMessages()) != 2 ||
		trashed.Msg.GetMessages()[0].GetId() != "tc" || trashed.Msg.GetMessages()[1].GetId() != "r" {
		t.Fatalf("ListTrashedMessages = %#v, %v", trashed, err)
	}
	if !trashed.Msg.GetMessages()[0].GetIsDeleted() || trashed.Msg.GetMessages()[0].DeletedAt == nil {
		t.Fatalf("trashed row missing soft-delete fields: %#v", trashed.Msg.GetMessages()[0])
	}

	restored, err := client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{
		Entries: []*conversationv1.RestoreMessageEntry{
			{Id: "r", ChildIds: []string{"c"}},
			{Id: "tc"},
		},
	}))
	if err != nil || len(restored.Msg.GetMessages()) != 2 ||
		restored.Msg.GetMessages()[0].GetId() != "r" || restored.Msg.GetMessages()[1].GetId() != "tc" {
		t.Fatalf("RestoreMessages = %#v, %v", restored, err)
	}
	for _, message := range restored.Msg.GetMessages() {
		if message.DeletedAt != nil || message.IsDeleted != nil {
			t.Fatalf("restored row still stamped: %#v", message)
		}
	}
	childDetail, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "c"}))
	if err != nil || childDetail.Msg.GetMessage().GetParentId() != "r" {
		t.Fatalf("child parent after restore = %#v, %v", childDetail, err)
	}
	liveRestore, err := client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{
		Entries: []*conversationv1.RestoreMessageEntry{{Id: "r"}},
	}))
	if err != nil || len(liveRestore.Msg.GetMessages()) != 0 {
		t.Fatalf("restore live row = %#v, %v", liveRestore, err)
	}

	if _, err := client.SoftDeleteMessages(ctx, connect.NewRequest(&conversationv1.SoftDeleteMessagesRequest{Ids: []string{"r"}})); err != nil {
		t.Fatalf("SoftDeleteMessages before purge: %v", err)
	}
	purged, err := client.PurgeMessages(ctx, connect.NewRequest(&conversationv1.PurgeMessagesRequest{
		Ids: []string{"r", "u", "bob_msg", "missing"},
	}))
	if err != nil || len(purged.Msg.GetRemovedIds()) != 1 || purged.Msg.GetRemovedIds()[0] != "r" {
		t.Fatalf("PurgeMessages = %#v, %v", purged, err)
	}
	requireCode(t, func() error {
		_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "r"}))
		return err
	}(), connect.CodeNotFound)
	if _, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "u"})); err != nil {
		t.Fatalf("live row u removed by purge: %v", err)
	}
	if len(trashed.Msg.GetMessages()) == 0 {
		t.Fatal("trashed setup missing")
	}

	// Hard delete single + companion, and batch delete with re-parenting.
	insertAPIMessage(t, apiMessageFixture{ID: "p2", UserID: "alice", TopicID: strPtr("tpc_del"), CreatedAt: apiMessageTime(10 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{
		ID: "r2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("p2"),
		Tools:     []any{map[string]any{"id": "call_2"}},
		CreatedAt: apiMessageTime(11 * time.Minute),
	})
	insertAPIMessage(t, apiMessageFixture{ID: "c2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("r2"), CreatedAt: apiMessageTime(12 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "tc2", UserID: "alice", Role: "tool", CreatedAt: apiMessageTime(13 * time.Minute)})
	insertAPIMessagePlugin(t, "tc2", "call_2", "alice", nil)
	deleted, err := client.DeleteMessage(ctx, connect.NewRequest(&conversationv1.DeleteMessageRequest{Id: "r2"}))
	if err != nil || deleted.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteMessage = %#v, %v", deleted, err)
	}
	requireCode(t, func() error {
		_, err := client.DeleteMessage(ctx, connect.NewRequest(&conversationv1.DeleteMessageRequest{Id: "r2"}))
		return err
	}(), connect.CodeNotFound)
	c2, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "c2"}))
	if err != nil || c2.Msg.GetMessage().GetParentId() != "p2" {
		t.Fatalf("c2 parent after DeleteMessage = %#v, %v", c2, err)
	}

	insertAPIMessage(t, apiMessageFixture{ID: "a2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("p2"), CreatedAt: apiMessageTime(20 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "b2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("a2"), CreatedAt: apiMessageTime(21 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "d2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("b2"), CreatedAt: apiMessageTime(22 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "e2", UserID: "alice", TopicID: strPtr("tpc_del"), ParentID: strPtr("d2"), CreatedAt: apiMessageTime(23 * time.Minute)})
	batch, err := client.DeleteMessages(ctx, connect.NewRequest(&conversationv1.DeleteMessagesRequest{
		Ids: []string{"a2", "b2", "bob_msg", "missing"},
	}))
	if err != nil || batch.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteMessages = %#v, %v", batch, err)
	}
	d2, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "d2"}))
	if err != nil || d2.Msg.GetMessage().GetParentId() != "p2" {
		t.Fatalf("d2 parent after DeleteMessages = %#v, %v", d2, err)
	}
	e2, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "e2"}))
	if err != nil || e2.Msg.GetMessage().GetParentId() != "d2" {
		t.Fatalf("e2 parent after DeleteMessages = %#v, %v", e2, err)
	}
	requireCode(t, func() error {
		_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "a2"}))
		return err
	}(), connect.CodeNotFound)
	var bobCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE id = 'bob_msg'`).Scan(&bobCount); err != nil || bobCount != 1 {
		t.Fatalf("cross-user message affected: count=%d err=%v", bobCount, err)
	}
}

func TestMessageHandlerDeleteAllMessages(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertAPITopic(t, "tpc_visitor", "alice", strPtr("ws1"), nil, strPtr("visitor"))
	insertAPIMessage(t, apiMessageFixture{ID: "m1", UserID: "alice"})
	insertAPIMessage(t, apiMessageFixture{ID: "m2", UserID: "alice"})
	insertAPIMessage(t, apiMessageFixture{ID: "b1", UserID: "bob"})
	insertAPIMessage(t, apiMessageFixture{ID: "m_ws", UserID: "alice", WorkspaceID: strPtr("ws1")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_bob_ws", UserID: "bob", WorkspaceID: strPtr("ws1")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_visitor", UserID: "alice", WorkspaceID: strPtr("ws1"), TopicID: strPtr("tpc_visitor")})

	ctx := topicTestContext(t)
	personal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	deleted, err := personal.client.DeleteAllMessages(ctx, connect.NewRequest(&conversationv1.DeleteAllMessagesRequest{}))
	if err != nil || deleted.Msg.GetDeleted() != 2 {
		t.Fatalf("personal DeleteAllMessages = %#v, %v", deleted, err)
	}
	count := func() int {
		t.Helper()
		var total int
		if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM messages`).Scan(&total); err != nil {
			t.Fatalf("count messages: %v", err)
		}
		return total
	}
	if count() != 4 {
		t.Fatalf("row count after personal delete = %d, want 4", count())
	}
	workspace := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	deleted, err = workspace.client.DeleteAllMessages(ctx, connect.NewRequest(&conversationv1.DeleteAllMessagesRequest{}))
	if err != nil || deleted.Msg.GetDeleted() != 2 {
		t.Fatalf("workspace DeleteAllMessages = %#v, %v", deleted, err)
	}
	if count() != 2 {
		t.Fatalf("row count after workspace delete = %d, want 2 (bob personal + visitor)", count())
	}
	// Empty batch/trash calls are no-ops.
	if resp, err := workspace.client.DeleteMessages(ctx, connect.NewRequest(&conversationv1.DeleteMessagesRequest{})); err != nil || resp.Msg.GetDeleted() != 0 {
		t.Fatalf("empty DeleteMessages = %#v, %v", resp, err)
	}
	if resp, err := workspace.client.SoftDeleteMessages(ctx, connect.NewRequest(&conversationv1.SoftDeleteMessagesRequest{})); err != nil || len(resp.Msg.GetMessages()) != 0 {
		t.Fatalf("empty SoftDeleteMessages = %#v, %v", resp, err)
	}
	if resp, err := workspace.client.PurgeMessages(ctx, connect.NewRequest(&conversationv1.PurgeMessagesRequest{})); err != nil || len(resp.Msg.GetRemovedIds()) != 0 {
		t.Fatalf("empty PurgeMessages = %#v, %v", resp, err)
	}
	if resp, err := workspace.client.RestoreMessages(ctx, connect.NewRequest(&conversationv1.RestoreMessagesRequest{})); err != nil || len(resp.Msg.GetMessages()) != 0 {
		t.Fatalf("empty RestoreMessages = %#v, %v", resp, err)
	}
}
