package api_test

import (
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func insertRawTopic(t *testing.T, id, userID, workspaceID, visibility, senderID, title string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, user_id, workspace_id, visibility, sender_id, title, favorite)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6, false)`,
		id, userID, workspaceID, visibility, senderID, title)
}

func TestTopicHandlerScopeIsolationPersonalWorkspace(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")

	ctx := topicTestContext(t)
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""))
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	carolWS2 := startTopicServer(t, testDB, testActor(t, "carol", "ws2"))

	public := topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC)
	private := topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PRIVATE)

	aPersonal := createTopicForTest(t, alicePersonal.client, &conversationv1.TopicCreateInput{Title: "alice personal"})
	bPersonal := createTopicForTest(t, bobPersonal.client, &conversationv1.TopicCreateInput{Title: "bob personal"})
	aWSPub := createTopicForTest(t, aliceWS.client, &conversationv1.TopicCreateInput{
		Title: "alice ws1 public", Visibility: public,
	})
	aWSPriv := createTopicForTest(t, aliceWS.client, &conversationv1.TopicCreateInput{
		Title: "alice ws1 private", Visibility: private,
	})
	aWSNull := createTopicForTest(t, aliceWS.client, &conversationv1.TopicCreateInput{
		Title: "alice ws1 null visibility",
	})
	bWSPub := createTopicForTest(t, bobWS.client, &conversationv1.TopicCreateInput{
		Title: "bob ws1 public", Visibility: public,
	})
	bWSPriv := createTopicForTest(t, bobWS.client, &conversationv1.TopicCreateInput{
		Title: "bob ws1 private", Visibility: private,
	})
	cWS2Pub := createTopicForTest(t, carolWS2.client, &conversationv1.TopicCreateInput{
		Title: "carol ws2 public", Visibility: public,
	})
	insertRawTopic(t, "tpc_legacy_owner", "alice", "ws1", "owner", "", "alice ws1 legacy owner")
	insertRawTopic(t, "tpc_visitor_ws", "alice", "ws1", "public", "visitor-1", "alice ws1 visitor")
	insertRawTopic(t, "tpc_visitor_personal", "alice", "", "", "visitor-2", "alice personal visitor")

	if aPersonal.GetUserId() != "alice" || aPersonal.WorkspaceId != nil {
		t.Fatalf("personal create ownership = user %q workspace %v", aPersonal.GetUserId(), aPersonal.WorkspaceId)
	}
	if aWSPub.GetUserId() != "alice" || aWSPub.GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace create ownership = user %q workspace %q", aWSPub.GetUserId(), aWSPub.GetWorkspaceId())
	}

	requireNotFound := func(t *testing.T, err error) {
		t.Helper()
		requireCode(t, err, connect.CodeNotFound)
	}
	idsOf := func(topics []*conversationv1.Topic) map[string]bool {
		out := make(map[string]bool, len(topics))
		for _, topic := range topics {
			out[topic.GetId()] = true
		}
		return out
	}
	requireVisible := func(t *testing.T, got map[string]bool, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("visible ids = %v, want %v", got, want)
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("visible ids = %v, want %v", got, want)
			}
		}
	}

	// Personal scope: only caller's personal live topics, never workspace rows or visitors.
	list, err := alicePersonal.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("alice personal GetTopics: %v", err)
	}
	requireVisible(t, idsOf(list.Msg.Items), aPersonal.GetId())
	if list.Msg.Total != 1 {
		t.Fatalf("alice personal total = %d, want 1", list.Msg.Total)
	}
	for _, id := range []string{bPersonal.GetId(), aWSPub.GetId(), "tpc_visitor_personal"} {
		_, err := alicePersonal.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: id}))
		requireNotFound(t, err)
	}
	byIDs, err := alicePersonal.client.GetTopicsByIds(ctx, connect.NewRequest(&conversationv1.GetTopicsByIdsRequest{
		Ids: []string{bPersonal.GetId(), aPersonal.GetId(), aWSPub.GetId(), "tpc_visitor_personal"},
	}))
	if err != nil {
		t.Fatalf("alice personal GetTopicsByIds: %v", err)
	}
	if len(byIDs.Msg.Topics) != 1 || byIDs.Msg.Topics[0].GetId() != aPersonal.GetId() {
		t.Fatalf("alice personal GetTopicsByIds = %v", byIDs.Msg.Topics)
	}

	// Personal cannot update/delete/soft-delete another user's topic.
	_, err = alicePersonal.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    bPersonal.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("hack")}},
	}))
	requireNotFound(t, err)
	_, err = alicePersonal.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: bPersonal.GetId()}))
	requireNotFound(t, err)
	soft, err := alicePersonal.client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{bPersonal.GetId()},
	}))
	if err != nil || len(soft.Msg.Topics) != 0 {
		t.Fatalf("personal soft delete other = %v, err %v", soft, err)
	}
	del, err := alicePersonal.client.BatchDeleteTopics(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsRequest{
		Ids: []string{bPersonal.GetId()},
	}))
	if err != nil || del.Msg.GetDeleted() != 0 {
		t.Fatalf("personal hard delete other = %v, err %v", del, err)
	}
	if _, err := bobPersonal.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: bPersonal.GetId()})); err != nil {
		t.Fatalf("bob personal topic should remain: %v", err)
	}

	// alice workspace ws1 sees own private/owner and teammate public/null rows only.
	wsList, err := aliceWS.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("alice ws1 GetTopics: %v", err)
	}
	requireVisible(t, idsOf(wsList.Msg.Items),
		aWSPub.GetId(), aWSPriv.GetId(), aWSNull.GetId(), "tpc_legacy_owner", bWSPub.GetId())
	if wsList.Msg.Total != 5 {
		t.Fatalf("alice ws1 total = %d, want 5", wsList.Msg.Total)
	}
	for _, id := range []string{aWSPub.GetId(), aWSPriv.GetId(), aWSNull.GetId(), bWSPub.GetId(), "tpc_legacy_owner"} {
		if _, err := aliceWS.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: id})); err != nil {
			t.Fatalf("alice ws1 GetTopicDetail(%s): %v", id, err)
		}
	}
	legacy, err := aliceWS.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: "tpc_legacy_owner"}))
	if err != nil {
		t.Fatalf("legacy owner visibility read: %v", err)
	}
	if legacy.Msg.Topic.GetVisibility() != conversationv1.TopicVisibility_TOPIC_VISIBILITY_OWNER {
		t.Fatalf("legacy visibility = %v, want OWNER", legacy.Msg.Topic.Visibility)
	}
	for _, id := range []string{bWSPriv.GetId(), cWS2Pub.GetId(), aPersonal.GetId(), "tpc_visitor_ws"} {
		_, err := aliceWS.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: id}))
		requireNotFound(t, err)
	}
	onlyMine, err := aliceWS.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		OnlyMine: true,
	}))
	if err != nil {
		t.Fatalf("alice ws1 OnlyMine: %v", err)
	}
	requireVisible(t, idsOf(onlyMine.Msg.Items),
		aWSPub.GetId(), aWSPriv.GetId(), aWSNull.GetId(), "tpc_legacy_owner")
	if onlyMine.Msg.Total != 4 {
		t.Fatalf("alice ws1 OnlyMine total = %d, want 4", onlyMine.Msg.Total)
	}

	// bob ws1 sees alice public/null, own public/private, never alice private/owner.
	bobList, err := bobWS.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("bob ws1 GetTopics: %v", err)
	}
	requireVisible(t, idsOf(bobList.Msg.Items),
		aWSPub.GetId(), aWSNull.GetId(), bWSPub.GetId(), bWSPriv.GetId())
	_, err = bobWS.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: aWSPriv.GetId()}))
	requireNotFound(t, err)
	_, err = bobWS.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: aWSNull.GetId()}))
	if err != nil {
		t.Fatalf("bob ws1 should see null visibility: %v", err)
	}
	_, err = bobWS.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    aWSPriv.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("hack")}},
	}))
	requireNotFound(t, err)
	_, err = bobWS.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: aWSPriv.GetId()}))
	requireNotFound(t, err)

	// Cross-workspace and cross-scope mutations are invisible/no-op.
	_, err = aliceWS.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    cWS2Pub.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("hack")}},
	}))
	requireNotFound(t, err)
	_, err = aliceWS.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: cWS2Pub.GetId()}))
	requireNotFound(t, err)
	_, err = aliceWS.client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: cWS2Pub.GetId()}))
	requireNotFound(t, err)
	softCross, err := aliceWS.client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids:   []string{cWS2Pub.GetId(), aPersonal.GetId()},
		Scope: conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil || len(softCross.Msg.Topics) != 0 {
		t.Fatalf("cross-workspace soft delete = %v, err %v", softCross, err)
	}
	delCross, err := aliceWS.client.BatchDeleteTopics(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsRequest{
		Ids: []string{cWS2Pub.GetId(), aPersonal.GetId()},
	}))
	if err != nil || delCross.Msg.GetDeleted() != 0 {
		t.Fatalf("cross-workspace hard delete = %v, err %v", delCross, err)
	}
	if _, err := carolWS2.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: cWS2Pub.GetId()})); err != nil {
		t.Fatalf("carol topic should remain visible in ws2: %v", err)
	}
	if _, err := alicePersonal.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: aPersonal.GetId()})); err != nil {
		t.Fatalf("alice personal topic should remain visible in personal scope: %v", err)
	}

	// Forged identity headers cannot override the ActorContext.
	forged := startTopicServer(t, testDB, testActor(t, "bob", ""), withRequestHeaders(map[string]string{
		"X-User-Id":      "alice",
		"X-Workspace-Id": "ws1",
	}))
	forgedTopic := createTopicForTest(t, forged.client, &conversationv1.TopicCreateInput{
		Title: "forged header topic",
	})
	if forgedTopic.GetUserId() != "bob" || forgedTopic.WorkspaceId != nil {
		t.Fatalf("forged headers changed ownership: user=%q workspace=%v",
			forgedTopic.GetUserId(), forgedTopic.WorkspaceId)
	}
	forgedList, err := forged.client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("forged GetTopics: %v", err)
	}
	requireVisible(t, idsOf(forgedList.Msg.Items), bPersonal.GetId(), forgedTopic.GetId())
	_, err = forged.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: aPersonal.GetId()}))
	requireNotFound(t, err)
	_, err = forged.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    aPersonal.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("hack")}},
	}))
	requireNotFound(t, err)
}
