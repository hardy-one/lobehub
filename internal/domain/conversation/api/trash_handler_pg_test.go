package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestTrashHandlerTopicMessageListRestorePurgeAndEmpty(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := topicTestContext(t)
	alice := startTrashServer(t, testDB, testActor(t, "alice", ""))
	bob := startTrashServer(t, testDB, testActor(t, "bob", ""))

	topic := createTopicForTest(t, alice.conversation, &conversationv1.TopicCreateInput{Title: "API trash topic"})
	soft, err := alice.conversation.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{topic.GetId()},
	}))
	if err != nil || len(soft.Msg.GetTopics()) != 1 {
		t.Fatalf("SoftDeleteTopics = %#v, %v", soft, err)
	}

	list, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil {
		t.Fatalf("ListTrashItems: %v", err)
	}
	if list.Msg.GetTotal() != 1 || len(list.Msg.GetItems()) != 1 {
		t.Fatalf("ListTrashItems = %#v", list.Msg)
	}
	item := list.Msg.GetItems()[0]
	if item.GetResourceType() != conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC ||
		item.GetResourceId() != topic.GetId() || item.GetTitle() != "API trash topic" ||
		item.GetUserId() != "alice" || item.GetDeletedByUserId() != "alice" ||
		item.WorkspaceId != nil || item.RootId != nil ||
		item.GetDeletedAt() == nil || item.GetExpiresAt() == nil {
		t.Fatalf("trash item = %#v", item)
	}
	if got := item.GetExpiresAt().AsTime().Sub(item.GetDeletedAt().AsTime()); got != 30*24*time.Hour {
		t.Fatalf("trash retention = %v, want 30d", got)
	}
	counts, err := alice.client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{}))
	if err != nil || counts.Msg.GetCounts()["topic"] != 1 || counts.Msg.GetTotal() != 1 {
		t.Fatalf("CountTrashByType = %#v, %v", counts, err)
	}

	// Cross-user list, restore, and purge do not see or mutate Alice's item.
	bobList, err := bob.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || bobList.Msg.GetTotal() != 0 || len(bobList.Msg.GetItems()) != 0 {
		t.Fatalf("bob ListTrashItems = %#v, %v", bobList, err)
	}
	requireCode(t, func() error {
		_, err := bob.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{item.GetId()},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := bob.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
			Ids: []string{item.GetId()},
		}))
		return err
	}(), connect.CodeNotFound)

	restored, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{item.GetId()},
	}))
	if err != nil || len(restored.Msg.GetItems()) != 1 || restored.Msg.GetItems()[0].GetId() != item.GetId() {
		t.Fatalf("RestoreTrashItems = %#v, %v", restored, err)
	}
	if _, err := alice.conversation.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{
		Id: topic.GetId(),
	})); err != nil {
		t.Fatalf("GetTopicDetail after restore: %v", err)
	}

	// Message soft delete registers a message root; TrashResources is idempotent.
	msgTopic := createTopicForTest(t, alice.conversation, &conversationv1.TopicCreateInput{Title: "Message topic"})
	createdMsg, err := alice.conversation.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
		Input: &conversationv1.MessageCreateInput{
			Role: "assistant", Content: strPtr("message body"), TopicId: strPtr(msgTopic.GetId()),
		},
	}))
	if err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	msgID := createdMsg.Msg.GetMessage().GetId()
	if _, err := alice.conversation.SoftDeleteMessages(ctx, connect.NewRequest(&conversationv1.SoftDeleteMessagesRequest{
		Ids: []string{msgID},
	})); err != nil {
		t.Fatalf("SoftDeleteMessages: %v", err)
	}
	msgTrash, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		ResourceTypes: []conversationv1.TrashResourceType{conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_MESSAGE},
	}))
	if err != nil || msgTrash.Msg.GetTotal() != 1 || len(msgTrash.Msg.GetItems()) != 1 {
		t.Fatalf("message ListTrashItems = %#v, %v", msgTrash, err)
	}
	msgItem := msgTrash.Msg.GetItems()[0]
	if msgItem.GetResourceId() != msgID || msgItem.GetTitle() != "message body" {
		t.Fatalf("message trash item = %#v", msgItem)
	}
	idempotent, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_MESSAGE,
			ResourceId:   msgID,
		}},
	}))
	if err != nil || len(idempotent.Msg.GetItems()) != 1 || idempotent.Msg.GetItems()[0].GetId() != msgItem.GetId() {
		t.Fatalf("idempotent TrashResources = %#v, %v", idempotent, err)
	}
	purged, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{msgItem.GetId()},
	}))
	if err != nil || len(purged.Msg.GetRemovedItemIds()) != 1 ||
		len(purged.Msg.GetRemovedResourceIds()) != 1 ||
		purged.Msg.GetRemovedResourceIds()[0] != msgID {
		t.Fatalf("PurgeTrashItems message = %#v, %v", purged, err)
	}
	requireCode(t, func() error {
		_, err := alice.conversation.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: msgID}))
		return err
	}(), connect.CodeNotFound)

	// Cursor pagination with two roots sharing one delete stamp, then EmptyTrash
	// in bounded batches.
	emptyTopicA := createTopicForTest(t, alice.conversation, &conversationv1.TopicCreateInput{Title: "Empty A"})
	emptyTopicB := createTopicForTest(t, alice.conversation, &conversationv1.TopicCreateInput{Title: "Empty B"})
	if _, err := alice.conversation.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{emptyTopicA.GetId(), emptyTopicB.GetId()},
	})); err != nil {
		t.Fatalf("SoftDeleteTopics empty setup: %v", err)
	}
	page1, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		Limit: int32Ptr(1),
	}))
	if err != nil || len(page1.Msg.GetItems()) != 1 || page1.Msg.GetTotal() != 2 || page1.Msg.GetNextCursor() == nil {
		t.Fatalf("ListTrashItems page 1 = %#v, %v", page1, err)
	}
	page2, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		Before: page1.Msg.GetNextCursor(),
		Limit:  int32Ptr(1),
	}))
	if err != nil || len(page2.Msg.GetItems()) != 1 || page2.Msg.GetNextCursor() != nil ||
		page2.Msg.GetItems()[0].GetId() == page1.Msg.GetItems()[0].GetId() {
		t.Fatalf("ListTrashItems page 2 = %#v, %v", page2, err)
	}
	empty1, err := alice.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
		Limit: int32Ptr(1),
	}))
	if err != nil || empty1.Msg.GetPurgedCount() != 1 || !empty1.Msg.GetHasMore() {
		t.Fatalf("EmptyTrash page 1 = %#v, %v", empty1, err)
	}
	empty2, err := alice.client.EmptyTrash(ctx, connect.NewRequest(&conversationv1.EmptyTrashRequest{
		Limit: int32Ptr(1),
	}))
	if err != nil || empty2.Msg.GetPurgedCount() != 1 || empty2.Msg.GetHasMore() {
		t.Fatalf("EmptyTrash page 2 = %#v, %v", empty2, err)
	}
	final, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || final.Msg.GetTotal() != 0 {
		t.Fatalf("ListTrashItems after empty = %#v, %v", final, err)
	}
}

func TestTrashHandlerThreadCommentDocumentCascadeAndParentGuard(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertAPIWorkspaceMember(t, "ws1", "alice")
	insertAPIWorkspaceMember(t, "ws1", "bob")
	at := time.Date(2026, 8, 8, 9, 0, 0, 0, time.UTC)
	insertRawTopic(t, "tpc_ws", "alice", "ws1", "public", "", "WS topic")
	insertAPIThreadFixture(t, apiThreadFixture{
		ID: "thd_api", TopicID: "tpc_ws", Title: strPtr("API thread"),
		UserID: "alice", WorkspaceID: strPtr("ws1"), CreatedAt: at,
	})
	insertAPITopicComment(t, apiTopicCommentFixture{
		ID: "cmt_api", TopicID: "tpc_ws", AuthorUserID: strPtr("bob"),
		WorkspaceID: "ws1", Content: "bob api comment", ClientID: "client-api-cmt", CreatedAt: at,
	})
	insertAPIDocument(t, apiDocumentFixture{
		ID: "doc_api", Title: strPtr("API doc"), Content: strPtr("body"),
		UserID: "alice", WorkspaceID: strPtr("ws1"), Visibility: "public", CreatedAt: at,
	})
	insertAPITopicDocument(t, "doc_api", "tpc_ws", "alice", strPtr("ws1"), at)

	ctx := topicTestContext(t)
	alice := startTrashServer(t, testDB, testActor(t, "alice", "ws1"))
	docKey := "tpc_ws:doc_api"
	trashed, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD, ResourceId: "thd_api"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT, ResourceId: "cmt_api"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT, ResourceId: docKey},
		},
	}))
	if err != nil || len(trashed.Msg.GetItems()) != 3 {
		t.Fatalf("TrashResources = %#v, %v", trashed, err)
	}
	if trashed.Msg.GetItems()[0].GetResourceType() != conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD ||
		trashed.Msg.GetItems()[1].GetResourceType() != conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT ||
		trashed.Msg.GetItems()[2].GetResourceType() != conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT {
		t.Fatalf("TrashResources types = %#v", trashed.Msg.GetItems())
	}
	if trashed.Msg.GetItems()[0].GetTitle() != "API thread" ||
		trashed.Msg.GetItems()[1].GetTitle() != "bob api comment" ||
		trashed.Msg.GetItems()[2].GetTitle() != "API doc" {
		t.Fatalf("TrashResources titles = %#v", trashed.Msg.GetItems())
	}
	if trashed.Msg.GetItems()[2].GetMeta().AsMap()["topicId"] != "tpc_ws" ||
		trashed.Msg.GetItems()[2].GetMeta().AsMap()["documentId"] != "doc_api" {
		t.Fatalf("topic document meta = %#v", trashed.Msg.GetItems()[2].GetMeta().AsMap())
	}
	list, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{
		ResourceTypes: []conversationv1.TrashResourceType{
			conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD,
			conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT,
			conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT,
		},
	}))
	if err != nil || list.Msg.GetTotal() != 3 || len(list.Msg.GetItems()) != 3 {
		t.Fatalf("ListTrashItems = %#v, %v", list, err)
	}
	counts, err := alice.client.CountTrashByType(ctx, connect.NewRequest(&conversationv1.CountTrashByTypeRequest{}))
	if err != nil || counts.Msg.GetCounts()["thread"] != 1 ||
		counts.Msg.GetCounts()["topicComment"] != 1 ||
		counts.Msg.GetCounts()["topicDocument"] != 1 {
		t.Fatalf("CountTrashByType = %#v, %v", counts, err)
	}
	requireCode(t, func() error {
		_, err := alice.conversation.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_api"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.conversation.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "cmt_api"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.conversation.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
			TopicId: "tpc_ws", DocumentId: "doc_api",
		}))
		return err
	}(), connect.CodeNotFound)

	// Restore in reverse order succeeds and brings back the association.
	restored, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{
			trashed.Msg.GetItems()[2].GetId(),
			trashed.Msg.GetItems()[1].GetId(),
			trashed.Msg.GetItems()[0].GetId(),
		},
	}))
	if err != nil || len(restored.Msg.GetItems()) != 3 ||
		restored.Msg.GetItems()[0].GetId() != trashed.Msg.GetItems()[2].GetId() ||
		restored.Msg.GetItems()[1].GetId() != trashed.Msg.GetItems()[1].GetId() ||
		restored.Msg.GetItems()[2].GetId() != trashed.Msg.GetItems()[0].GetId() {
		t.Fatalf("RestoreTrashItems = %#v, %v", restored, err)
	}
	if _, err := alice.conversation.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_api"})); err != nil {
		t.Fatalf("GetThread after restore: %v", err)
	}
	commentResp, err := alice.conversation.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "cmt_api"}))
	if err != nil || commentResp.Msg.GetComment().GetModeratedAt() != nil {
		t.Fatalf("GetTopicComment after restore = %#v, %v", commentResp, err)
	}
	docResp, err := alice.conversation.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
		TopicId: "tpc_ws", DocumentId: "doc_api",
	}))
	if err != nil || docResp.Msg.GetAssociation() == nil {
		t.Fatalf("GetTopicDocument after restore = %#v, %v", docResp, err)
	}

	// Trash children and then the parent topic in one batch.
	dependent, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_THREAD, ResourceId: "thd_api"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_COMMENT, ResourceId: "cmt_api"},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC_DOCUMENT, ResourceId: docKey},
			{ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC, ResourceId: "tpc_ws"},
		},
	}))
	if err != nil || len(dependent.Msg.GetItems()) != 4 {
		t.Fatalf("TrashResources dependent batch = %#v, %v", dependent, err)
	}
	parentErr := requireCode(t, func() error {
		_, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
			Ids: []string{dependent.Msg.GetItems()[0].GetId()},
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if parentErr.Message() != "parent resource is in the recycle bin" {
		t.Fatalf("parent-trased message = %q", parentErr.Message())
	}
	stillTrashed, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || stillTrashed.Msg.GetTotal() != 4 {
		t.Fatalf("ListTrashItems after failed restore = %#v, %v", stillTrashed, err)
	}

	// Children first, parent last resolves through multi-pass restore.
	restoredAll, err := alice.client.RestoreTrashItems(ctx, connect.NewRequest(&conversationv1.RestoreTrashItemsRequest{
		Ids: []string{
			dependent.Msg.GetItems()[0].GetId(),
			dependent.Msg.GetItems()[1].GetId(),
			dependent.Msg.GetItems()[2].GetId(),
			dependent.Msg.GetItems()[3].GetId(),
		},
	}))
	if err != nil || len(restoredAll.Msg.GetItems()) != 4 {
		t.Fatalf("RestoreTrashItems dependent = %#v, %v", restoredAll, err)
	}
	if _, err := alice.conversation.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
		TopicId: "tpc_ws", DocumentId: "doc_api",
	})); err != nil {
		t.Fatalf("GetTopicDocument after dependent restore: %v", err)
	}

	// Trash the topic and purge it: cascaded conversation rows and registry
	// roots disappear together.
	topicOnly, err := alice.client.TrashResources(ctx, connect.NewRequest(&conversationv1.TrashResourcesRequest{
		Resources: []*conversationv1.TrashResource{{
			ResourceType: conversationv1.TrashResourceType_TRASH_RESOURCE_TYPE_TOPIC,
			ResourceId:   "tpc_ws",
		}},
	}))
	if err != nil || len(topicOnly.Msg.GetItems()) != 1 {
		t.Fatalf("trash topic = %#v, %v", topicOnly, err)
	}
	purged, err := alice.client.PurgeTrashItems(ctx, connect.NewRequest(&conversationv1.PurgeTrashItemsRequest{
		Ids: []string{topicOnly.Msg.GetItems()[0].GetId()},
	}))
	if err != nil || len(purged.Msg.GetRemovedItemIds()) != 1 {
		t.Fatalf("PurgeTrashItems topic = %#v, %v", purged, err)
	}
	for name, call := range map[string]func() error{
		"GetThread": func() error {
			_, err := alice.conversation.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_api"}))
			return err
		},
		"GetTopicComment": func() error {
			_, err := alice.conversation.GetTopicComment(ctx, connect.NewRequest(&conversationv1.GetTopicCommentRequest{Id: "cmt_api"}))
			return err
		},
		"GetTopicDocument": func() error {
			_, err := alice.conversation.GetTopicDocument(ctx, connect.NewRequest(&conversationv1.GetTopicDocumentRequest{
				TopicId: "tpc_ws", DocumentId: "doc_api",
			}))
			return err
		},
		"GetTopicDetail": func() error {
			_, err := alice.conversation.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: "tpc_ws"}))
			return err
		},
	} {
		t.Run(name+" after purge", func(t *testing.T) {
			requireCode(t, call(), connect.CodeNotFound)
		})
	}
	final, err := alice.client.ListTrashItems(ctx, connect.NewRequest(&conversationv1.ListTrashItemsRequest{}))
	if err != nil || final.Msg.GetTotal() != 0 {
		t.Fatalf("ListTrashItems after topic purge = %#v, %v", final, err)
	}
}
