package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func apiMessageTime(offset time.Duration) time.Time {
	return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(offset)
}

func TestMessageHandlerQueryFiltersThreadsAndPagination(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_a", "alice", nil)
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertAPITopic(t, "tpc_a", "alice", nil, nil, nil)
	insertAPIThread(t, "thd_cont", "tpc_a", "alice", "continuation", strPtr("t_main2"), nil)
	insertAPIThread(t, "thd_sa", "tpc_a", "alice", "standalone", strPtr("t_main1"), nil)
	insertAPIThread(t, "thd_iso", "tpc_a", "alice", "isolation", strPtr("t_main1"), nil)
	insertAPIMessageGroup(t, "mg_a", "tpc_a", "alice", nil)

	roles := []string{"user", "assistant", "user", "assistant", "user"}
	for i := 0; i < 5; i++ {
		insertAPIMessage(t, apiMessageFixture{
			ID:        "m" + string(rune('0'+i)),
			UserID:    "alice",
			Role:      roles[i],
			CreatedAt: apiMessageTime(time.Duration(i) * time.Minute),
		})
	}
	insertAPIMessage(t, apiMessageFixture{ID: "m_bob", UserID: "bob", CreatedAt: apiMessageTime(30 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_main0", UserID: "alice", Role: "user", TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(10 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_main1", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(11 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_main2", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(12 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_main3", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(13 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_th", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), ThreadID: strPtr("thd_cont"), CreatedAt: apiMessageTime(14 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_sa", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), ThreadID: strPtr("thd_sa"), CreatedAt: apiMessageTime(15 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_iso", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), ThreadID: strPtr("thd_iso"), CreatedAt: apiMessageTime(16 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "t_grouped", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_a"), MessageGroupID: strPtr("mg_a"), CreatedAt: apiMessageTime(17 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "s_msg", UserID: "alice", SessionID: strPtr("ses_a"), CreatedAt: apiMessageTime(18 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "g_msg", UserID: "alice", GroupID: strPtr("grp_a"), TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(19 * time.Minute)})

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	// Default branch: containerless, NULL session/group/thread, ungrouped.
	defaultPage, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{}))
	if err != nil {
		t.Fatalf("GetMessages default: %v", err)
	}
	if defaultPage.Msg.GetTotal() != 5 || len(defaultPage.Msg.GetItems()) != 5 ||
		defaultPage.Msg.GetItems()[0].GetId() != "m0" || defaultPage.Msg.GetItems()[4].GetId() != "m4" {
		t.Fatalf("default page = total %d items %v", defaultPage.Msg.GetTotal(), defaultPage.Msg.GetItems())
	}
	page0, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		Current: int32Ptr(0), PageSize: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("GetMessages page0: %v", err)
	}
	if page0.Msg.GetTotal() != 5 || len(page0.Msg.GetItems()) != 2 ||
		page0.Msg.GetItems()[0].GetId() != "m3" || page0.Msg.GetItems()[1].GetId() != "m4" {
		t.Fatalf("page0 = total %d items %v", page0.Msg.GetTotal(), page0.Msg.GetItems())
	}
	page1, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		Current: int32Ptr(1), PageSize: int32Ptr(2),
	}))
	if err != nil || len(page1.Msg.GetItems()) != 2 || page1.Msg.GetItems()[0].GetId() != "m1" ||
		page1.Msg.GetItems()[1].GetId() != "m2" {
		t.Fatalf("page1 = %v, %v", page1.Msg.GetItems(), err)
	}
	before, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		Before: &conversationv1.MessageCursor{CreatedAt: protoTime(apiMessageTime(2 * time.Minute)), Id: "m2"},
	}))
	if err != nil || before.Msg.GetTotal() != 2 || len(before.Msg.GetItems()) != 2 ||
		before.Msg.GetItems()[0].GetId() != "m0" || before.Msg.GetItems()[1].GetId() != "m1" {
		t.Fatalf("before = total %d items %v, %v", before.Msg.GetTotal(), before.Msg.GetItems(), err)
	}
	clampedLow, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		Current: int32Ptr(0), PageSize: int32Ptr(0),
	}))
	if err != nil || len(clampedLow.Msg.GetItems()) != 1 || clampedLow.Msg.GetItems()[0].GetId() != "m4" {
		t.Fatalf("pageSize clamp low = %v, %v", clampedLow.Msg.GetItems(), err)
	}
	clampedHigh, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		PageSize: int32Ptr(5000),
	}))
	if err != nil || len(clampedHigh.Msg.GetItems()) != 5 {
		t.Fatalf("pageSize clamp high = %v, %v", clampedHigh.Msg.GetItems(), err)
	}
	byRole, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		Role: strPtr("assistant"),
	}))
	if err != nil || byRole.Msg.GetTotal() != 2 || len(byRole.Msg.GetItems()) != 2 ||
		byRole.Msg.GetItems()[0].GetId() != "m1" || byRole.Msg.GetItems()[1].GetId() != "m3" {
		t.Fatalf("role filter = total %d items %v, %v", byRole.Msg.GetTotal(), byRole.Msg.GetItems(), err)
	}

	// Topic branch.
	topicPage, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"),
	}))
	if err != nil || topicPage.Msg.GetTotal() != 4 || len(topicPage.Msg.GetItems()) != 4 ||
		topicPage.Msg.GetItems()[0].GetId() != "t_main0" || topicPage.Msg.GetItems()[3].GetId() != "t_main3" {
		t.Fatalf("topic page = total %d items %v, %v", topicPage.Msg.GetTotal(), topicPage.Msg.GetItems(), err)
	}
	topicRole, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"), Role: strPtr("assistant"),
	}))
	if err != nil || topicRole.Msg.GetTotal() != 3 || len(topicRole.Msg.GetItems()) != 3 {
		t.Fatalf("topic role = total %d items %v, %v", topicRole.Msg.GetTotal(), topicRole.Msg.GetItems(), err)
	}
	grouped, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"), MessageGroupId: strPtr("mg_a"),
	}))
	if err != nil || grouped.Msg.GetTotal() != 1 || len(grouped.Msg.GetItems()) != 1 ||
		grouped.Msg.GetItems()[0].GetId() != "t_grouped" {
		t.Fatalf("grouped filter = total %d items %v, %v", grouped.Msg.GetTotal(), grouped.Msg.GetItems(), err)
	}

	// Thread branches.
	cont, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"), ThreadId: strPtr("thd_cont"),
	}))
	if err != nil || len(cont.Msg.GetItems()) != 4 || cont.Msg.GetItems()[0].GetId() != "t_main0" ||
		cont.Msg.GetItems()[2].GetId() != "t_main2" || cont.Msg.GetItems()[3].GetId() != "t_th" {
		t.Fatalf("continuation thread = %v, %v", cont.Msg.GetItems(), err)
	}
	standalone, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"), ThreadId: strPtr("thd_sa"),
	}))
	if err != nil || len(standalone.Msg.GetItems()) != 2 || standalone.Msg.GetItems()[0].GetId() != "t_main1" ||
		standalone.Msg.GetItems()[1].GetId() != "t_sa" {
		t.Fatalf("standalone thread = %v, %v", standalone.Msg.GetItems(), err)
	}
	isolation, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		TopicId: strPtr("tpc_a"), ThreadId: strPtr("thd_iso"),
	}))
	if err != nil || len(isolation.Msg.GetItems()) != 1 || isolation.Msg.GetItems()[0].GetId() != "t_iso" {
		t.Fatalf("isolation thread = %v, %v", isolation.Msg.GetItems(), err)
	}

	// Session/group branches and session endpoint.
	sessionPage, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		SessionId: strPtr("ses_a"),
	}))
	if err != nil || sessionPage.Msg.GetTotal() != 1 || sessionPage.Msg.GetItems()[0].GetId() != "s_msg" {
		t.Fatalf("session page = total %d items %v, %v", sessionPage.Msg.GetTotal(), sessionPage.Msg.GetItems(), err)
	}
	bySession, err := client.GetMessagesBySessionId(ctx, connect.NewRequest(&conversationv1.GetMessagesBySessionIdRequest{
		SessionId: strPtr("ses_a"),
	}))
	if err != nil || len(bySession.Msg.GetMessages()) != 1 || bySession.Msg.GetMessages()[0].GetId() != "s_msg" {
		t.Fatalf("GetMessagesBySessionId = %v, %v", bySession.Msg.GetMessages(), err)
	}
	groupPage, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		GroupId: strPtr("grp_a"), TopicId: strPtr("tpc_a"),
	}))
	if err != nil || groupPage.Msg.GetTotal() != 1 || groupPage.Msg.GetItems()[0].GetId() != "g_msg" {
		t.Fatalf("group page = total %d items %v, %v", groupPage.Msg.GetTotal(), groupPage.Msg.GetItems(), err)
	}
	groupNullTopic, err := client.GetMessages(ctx, connect.NewRequest(&conversationv1.GetMessagesRequest{
		GroupId: strPtr("grp_a"),
	}))
	if err != nil || groupNullTopic.Msg.GetTotal() != 0 || len(groupNullTopic.Msg.GetItems()) != 0 {
		t.Fatalf("group null-topic page = total %d items %v, %v",
			groupNullTopic.Msg.GetTotal(), groupNullTopic.Msg.GetItems(), err)
	}
}

func TestMessageHandlerTreeChildrenAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAPITopic(t, "tpc_tree", "alice", nil, nil, nil)
	insertAPIThread(t, "thd_tree", "tpc_tree", "alice", "continuation", strPtr("root"), nil)
	insertAPIMessageGroup(t, "mg_tree", "tpc_tree", "alice", nil)

	insertAPIMessage(t, apiMessageFixture{ID: "root", UserID: "alice", Role: "user", TopicID: strPtr("tpc_tree"), CreatedAt: apiMessageTime(0)})
	insertAPIMessage(t, apiMessageFixture{ID: "child", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_tree"), ParentID: strPtr("root"), CreatedAt: apiMessageTime(time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "grand", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_tree"), ParentID: strPtr("child"), CreatedAt: apiMessageTime(2 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "grouped", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_tree"), ParentID: strPtr("root"), MessageGroupID: strPtr("mg_tree"), CreatedAt: apiMessageTime(3 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "thread_msg", UserID: "alice", Role: "assistant", TopicID: strPtr("tpc_tree"), ThreadID: strPtr("thd_tree"), ParentID: strPtr("root"), CreatedAt: apiMessageTime(4 * time.Minute)})
	insertAPIMessage(t, apiMessageFixture{ID: "bob_child", UserID: "bob", Role: "assistant", TopicID: strPtr("tpc_tree"), ParentID: strPtr("root"), CreatedAt: apiMessageTime(5 * time.Minute)})

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	tree, err := client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{TopicId: "tpc_tree"}))
	if err != nil {
		t.Fatalf("GetTopicMessageTree: %v", err)
	}
	nodes := tree.Msg.GetNodes()
	if len(nodes) != 4 || nodes[0].GetId() != "root" || nodes[1].GetId() != "child" ||
		nodes[2].GetId() != "grand" || nodes[3].GetId() != "grouped" {
		t.Fatalf("tree nodes = %#v", nodes)
	}
	if nodes[3].GetMessageGroupId() != "mg_tree" || nodes[1].GetParentId() != "root" {
		t.Fatalf("tree links = %#v", nodes)
	}
	threadTree, err := client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{
		TopicId: "tpc_tree", ThreadId: strPtr("thd_tree"),
	}))
	if err != nil || len(threadTree.Msg.GetNodes()) != 1 || threadTree.Msg.GetNodes()[0].GetId() != "thread_msg" {
		t.Fatalf("thread tree = %#v, %v", threadTree, err)
	}

	children, err := client.GetMessageChildren(ctx, connect.NewRequest(&conversationv1.GetMessageChildrenRequest{ParentId: "root"}))
	if err != nil {
		t.Fatalf("GetMessageChildren: %v", err)
	}
	if len(children.Msg.GetMessages()) != 3 || children.Msg.GetMessages()[0].GetId() != "child" ||
		children.Msg.GetMessages()[1].GetId() != "grouped" || children.Msg.GetMessages()[2].GetId() != "thread_msg" {
		t.Fatalf("children = %#v", children.Msg.GetMessages())
	}
	grandChildren, err := client.GetMessageChildren(ctx, connect.NewRequest(&conversationv1.GetMessageChildrenRequest{ParentId: "child"}))
	if err != nil || len(grandChildren.Msg.GetMessages()) != 1 || grandChildren.Msg.GetMessages()[0].GetId() != "grand" {
		t.Fatalf("grand children = %#v, %v", grandChildren, err)
	}

	descendant, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_tree", AncestorId: "root", DescendantId: "grand",
	}))
	if err != nil || !descendant.Msg.GetIsDescendant() {
		t.Fatalf("root->grand descendant = %#v, %v", descendant, err)
	}
	childToGrand, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_tree", AncestorId: "child", DescendantId: "grand",
	}))
	if err != nil || !childToGrand.Msg.GetIsDescendant() {
		t.Fatalf("child->grand descendant = %#v, %v", childToGrand, err)
	}
	reverse, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_tree", AncestorId: "grand", DescendantId: "root",
	}))
	if err != nil || reverse.Msg.GetIsDescendant() {
		t.Fatalf("grand->root descendant = %#v, %v", reverse, err)
	}
	bobInvisible, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_tree", AncestorId: "root", DescendantId: "bob_child",
	}))
	if err != nil || bobInvisible.Msg.GetIsDescendant() {
		t.Fatalf("bob child descendant = %#v, %v", bobInvisible, err)
	}
	requireCode(t, func() error {
		_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "bob_child"}))
		return err
	}(), connect.CodeNotFound)
}
