package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func trashRootID(t *testing.T, resourceType, resourceID string) string {
	t.Helper()
	var id string
	if err := testDB.QueryRowContext(testContext(t), `
		SELECT id::text FROM trash_items
		WHERE resource_type = $1 AND resource_id = $2 AND root_id IS NULL
		LIMIT 1`, resourceType, resourceID).Scan(&id); err != nil {
		t.Fatalf("query trash root %s/%s: %v", resourceType, resourceID, err)
	}
	return id
}

func newClockTrashStore(t *testing.T, userID string, workspaceID *string, at time.Time) *store.TrashStore {
	t.Helper()
	return store.NewTrashStore(testDB, store.TrashStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
		Clock:       func() time.Time { return at },
	})
}

func trashMetaChildIDs(t *testing.T, item *store.TrashItemRecord) []string {
	t.Helper()
	if item == nil || item.Meta == nil {
		t.Fatalf("trash item meta missing: %#v", item)
	}
	tree, ok := item.Meta["messageTree"].(map[string]any)
	if !ok {
		t.Fatalf("trash item messageTree missing: %#v", item.Meta)
	}
	raw, ok := tree["childIds"].([]any)
	if !ok {
		t.Fatalf("trash item childIds missing: %#v", tree)
	}
	out := make([]string, len(raw))
	for i, value := range raw {
		out[i], _ = value.(string)
	}
	return out
}

func TestTrashStoreTopicAndMessageRegistrationRestoreIdempotence(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertProject(t, "prj_a", "alice", nil)
	at := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	insertTopicRow(t, topicFixture{
		ID: "tpc_a", UserID: "alice", Title: ptr("Alpha"), ProjectID: ptr("prj_a"),
		Favorite: boolPtr(false), CreatedAt: at,
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_2", UserID: "alice", Title: ptr("Messages"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_bob", UserID: "bob", Title: ptr("Bob"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_p", UserID: "alice", TopicID: ptr("tpc_2"), Content: ptr("parent"), CreatedAt: at,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_req", Role: "assistant", UserID: "alice", TopicID: ptr("tpc_2"), ParentID: ptr("m_p"),
		Content: ptr("assistant answer"),
		Tools:   []any{map[string]any{"id": "call_1"}}, CreatedAt: at.Add(time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_child", UserID: "alice", TopicID: ptr("tpc_2"), ParentID: ptr("m_req"),
		Content: ptr("child"), CreatedAt: at.Add(2 * time.Minute),
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_tool", Role: "tool", UserID: "alice", Content: ptr("tool output"),
		CreatedAt: at.Add(3 * time.Minute),
	})
	insertMessagePluginFixture(t, "m_tool", "call_1", "alice", nil)

	ctx := testContext(t)
	aliceTopics := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: func() time.Time { return at },
	})
	soft, err := aliceTopics.SoftDelete(ctx, []string{"tpc_a"}, store.SoftDeleteOptions{})
	if err != nil || len(soft) != 1 {
		t.Fatalf("SoftDelete topic = %#v, %v", soft, err)
	}
	rootID := trashRootID(t, core.TrashResourceTypeTopic, "tpc_a")
	aliceTrash := newClockTrashStore(t, "alice", nil, at)
	items, err := aliceTrash.FindRootsByIDs(ctx, []string{rootID})
	if err != nil || len(items) != 1 {
		t.Fatalf("FindRootsByIDs = %#v, %v", items, err)
	}
	item := items[0]
	if item.Title == nil || *item.Title != "Alpha" ||
		item.ProjectID == nil || *item.ProjectID != "prj_a" ||
		item.UserID != "alice" || item.WorkspaceID != nil ||
		item.DeletedByUserID == nil || *item.DeletedByUserID != "alice" ||
		!item.DeletedAt.Equal(at) || !item.ExpiresAt.Equal(at.Add(core.TrashRetention)) ||
		item.RootID != nil {
		t.Fatalf("topic trash item = %#v", item)
	}
	// Repeating the delete is idempotent: no restamp, no duplicate registry row.
	repeated, err := aliceTopics.SoftDelete(ctx, []string{"tpc_a"}, store.SoftDeleteOptions{
		DeletedAt: at.Add(time.Hour),
	})
	if err != nil || len(repeated) != 0 {
		t.Fatalf("repeat SoftDelete = %#v, %v", repeated, err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'topic' AND resource_id = 'tpc_a'`) != 1 {
		t.Fatal("repeat delete created a duplicate trash_items row")
	}
	againItem, err := aliceTrash.FindRootsByIDs(ctx, []string{rootID})
	if err != nil || len(againItem) != 1 || !againItem[0].DeletedAt.Equal(at) {
		t.Fatalf("repeat delete changed stamp: %#v, %v", againItem, err)
	}

	list, err := aliceTrash.List(ctx, store.TrashListParams{})
	if err != nil || list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != rootID {
		t.Fatalf("alice List = %#v, %v", list, err)
	}
	counts, err := aliceTrash.CountByType(ctx, nil, "")
	if err != nil || counts[core.TrashResourceTypeTopic] != 1 || len(counts) != 1 {
		t.Fatalf("alice CountByType = %#v, %v", counts, err)
	}

	// Cross-user and cross-scope registry ids are invisible and unmanageable.
	bobTrash := newClockTrashStore(t, "bob", nil, at)
	bobList, err := bobTrash.List(ctx, store.TrashListParams{})
	if err != nil || bobList.Total != 0 || len(bobList.Items) != 0 {
		t.Fatalf("bob List = %#v, %v", bobList, err)
	}
	bobCounts, err := bobTrash.CountByType(ctx, nil, "")
	if err != nil || len(bobCounts) != 0 {
		t.Fatalf("bob CountByType = %#v, %v", bobCounts, err)
	}
	if _, err := bobTrash.Restore(ctx, []string{rootID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("bob Restore alice item = %v, want ErrTrashItemNotFound", err)
	}
	if _, err := bobTrash.Purge(ctx, []string{rootID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("bob Purge alice item = %v, want ErrTrashItemNotFound", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, rootID) != 1 {
		t.Fatal("cross-user restore/purge removed alice's registry row")
	}

	restored, err := aliceTrash.Restore(ctx, []string{rootID})
	if err != nil || len(restored) != 1 || restored[0].ID != rootID {
		t.Fatalf("alice Restore = %#v, %v", restored, err)
	}
	if rec, err := aliceTopics.FindByID(ctx, "tpc_a"); err != nil || rec == nil {
		t.Fatalf("restored topic = %#v, %v", rec, err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, rootID) != 0 {
		t.Fatal("restore left the registry row behind")
	}
	if _, err := aliceTrash.Restore(ctx, []string{rootID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("second Restore = %v, want ErrTrashItemNotFound", err)
	}

	// TrashResources is idempotent for an already-trashed resource of the caller.
	resourceItems, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_a"},
	})
	if err != nil || len(resourceItems) != 1 {
		t.Fatalf("TrashResources topic = %#v, %v", resourceItems, err)
	}
	repeatResource, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_a"},
	})
	if err != nil || len(repeatResource) != 1 || repeatResource[0].ID != resourceItems[0].ID {
		t.Fatalf("repeat TrashResources = %#v, %v", repeatResource, err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'topic' AND resource_id = 'tpc_a'`) != 1 {
		t.Fatal("repeat TrashResources created a duplicate registry row")
	}

	// Message roots register tool companions as children and preserve tree data.
	aliceMessages := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", Clock: func() time.Time { return at },
	})
	entries, err := aliceMessages.SoftDelete(ctx, []string{"m_req"}, store.MessageSoftDeleteOptions{
		DeletedAt: at,
	})
	if err != nil || len(entries) != 2 {
		t.Fatalf("SoftDelete messages = %#v, %v", entries, err)
	}
	msgRootID := trashRootID(t, core.TrashResourceTypeMessage, "m_req")
	msgItems, err := aliceTrash.FindRootsByIDs(ctx, []string{msgRootID})
	if err != nil || len(msgItems) != 1 {
		t.Fatalf("message trash root = %#v, %v", msgItems, err)
	}
	msgItem := msgItems[0]
	if msgItem.Title == nil || *msgItem.Title != "assistant answer" ||
		msgItem.Meta["role"] != "assistant" {
		t.Fatalf("message trash item = %#v", msgItem)
	}
	if childIDs := trashMetaChildIDs(t, msgItem); len(childIDs) != 1 || childIDs[0] != "m_child" {
		t.Fatalf("message childIds = %#v", childIDs)
	}
	tree := msgItem.Meta["messageTree"].(map[string]any)
	if tree["parentId"] != "m_p" {
		t.Fatalf("message parentId = %#v", tree["parentId"])
	}
	var toolRootID, toolChildRootID string
	if err := testDB.QueryRowContext(ctx, `
		SELECT id::text, COALESCE(root_id::text, '') FROM trash_items
		WHERE resource_type = 'message' AND resource_id = 'm_tool'`).Scan(&toolChildRootID, &toolRootID); err != nil {
		t.Fatalf("query tool trash row: %v", err)
	}
	if toolChildRootID == "" || toolRootID != msgRootID {
		t.Fatalf("tool companion root_id = %q, want %q", toolRootID, msgRootID)
	}
	msgList, err := aliceTrash.List(ctx, store.TrashListParams{ResourceTypes: []string{core.TrashResourceTypeMessage}})
	if err != nil || msgList.Total != 1 || len(msgList.Items) != 1 || msgList.Items[0].ID != msgRootID {
		t.Fatalf("message List = %#v, %v", msgList, err)
	}
	msgCounts, err := aliceTrash.CountByType(ctx, []string{core.TrashResourceTypeMessage}, "")
	if err != nil || msgCounts[core.TrashResourceTypeMessage] != 1 {
		t.Fatalf("message CountByType = %#v, %v", msgCounts, err)
	}

	// Restore brings the request and its tool companion back and re-parents m_child.
	if _, err := aliceTrash.Restore(ctx, []string{msgRootID}); err != nil {
		t.Fatalf("Restore message root: %v", err)
	}
	for _, id := range []string{"m_req", "m_tool"} {
		if deletedAt, isDeleted := queryMessageDeleted(t, id); deletedAt.Valid || isDeleted.Valid {
			t.Fatalf("restored message %s still stamped: %v/%v", id, deletedAt, isDeleted)
		}
	}
	if parent := queryMessageParent(t, "m_child"); parent == nil || *parent != "m_req" {
		t.Fatalf("restored child parent = %v, want m_req", parent)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'message' AND resource_id IN ('m_req', 'm_tool')`) != 0 {
		t.Fatal("message restore left registry rows behind")
	}

	// Re-trash and purge the message root, deleting its companion too.
	retrashed, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeMessage, ResourceID: "m_req"},
	})
	if err != nil || len(retrashed) != 1 {
		t.Fatalf("re-trash message = %#v, %v", retrashed, err)
	}
	purgedMsg, err := aliceTrash.Purge(ctx, []string{retrashed[0].ID})
	if err != nil || len(purgedMsg.RemovedItemIDs) != 1 || len(purgedMsg.RemovedResourceIDs) != 1 {
		t.Fatalf("purge message = %#v, %v", purgedMsg, err)
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id IN ('m_req', 'm_tool')`) != 0 {
		t.Fatal("message purge did not delete the root and companion")
	}
	if parent := queryMessageParent(t, "m_child"); parent == nil || *parent != "m_p" {
		t.Fatalf("child parent after message purge = %v, want m_p", parent)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type = 'message' AND resource_id IN ('m_req', 'm_tool')`) != 0 {
		t.Fatal("message purge left registry rows behind")
	}
}

func TestTrashStoreCascadeAndAssociatedTableConsistency(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice")
	ws1 := ptr("ws1")
	at := time.Date(2026, 8, 2, 9, 0, 0, 0, time.UTC)
	insertTopicRow(t, topicFixture{
		ID: "tpc_ws", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"),
		Title: ptr("Workspace topic"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_ws", UserID: "alice", TopicID: ptr("tpc_ws"), WorkspaceID: ws1,
		Content: ptr("associated message"), CreatedAt: at,
	})
	insertThreadRow(t, threadFixture{
		ID: "thd_ws", TopicID: "tpc_ws", UserID: "alice", WorkspaceID: ws1,
		Type: "continuation", CreatedAt: at,
	})
	insertTopicCommentRow(t, topicCommentFixture{
		ID: "cmt_ws", TopicID: "tpc_ws", AuthorUserID: ptr("alice"),
		WorkspaceID: "ws1", Content: "associated comment", CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_ws", Title: ptr("Doc"), Content: ptr("body"), UserID: "alice",
		WorkspaceID: ws1, Visibility: "public", CreatedAt: at,
	})
	insertTopicDocumentRow(t, "doc_ws", "tpc_ws", "alice", ws1, at)

	ctx := testContext(t)
	aliceTrash := newClockTrashStore(t, "alice", ws1, at)
	aliceMessages := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	if _, err := aliceMessages.SoftDelete(ctx, []string{"m_ws"}, store.MessageSoftDeleteOptions{DeletedAt: at}); err != nil {
		t.Fatalf("soft delete message: %v", err)
	}
	msgRootID := trashRootID(t, core.TrashResourceTypeMessage, "m_ws")
	items, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_ws"},
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("trash topic = %#v, %v", items, err)
	}
	topicRootID := items[0].ID
	counts, err := aliceTrash.CountByType(ctx, nil, "")
	if err != nil || counts[core.TrashResourceTypeTopic] != 1 || counts[core.TrashResourceTypeMessage] != 1 {
		t.Fatalf("counts after topic/message trash = %#v, %v", counts, err)
	}

	comments := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	threads := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	docs := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	if rec, err := aliceMessages.FindByID(ctx, "m_ws"); err != nil || rec != nil {
		t.Fatalf("message visible under trashed topic = %#v, %v", rec, err)
	}
	if rec, err := threads.FindByID(ctx, "thd_ws"); err != nil || rec != nil {
		t.Fatalf("thread visible under trashed topic = %#v, %v", rec, err)
	}
	if rec, err := comments.FindByID(ctx, "cmt_ws", store.TopicCommentReadOptions{}); err != nil || rec != nil {
		t.Fatalf("comment visible under trashed topic = %#v, %v", rec, err)
	}
	if rec, err := docs.GetAssociation(ctx, "doc_ws", "tpc_ws"); err != nil || rec != nil {
		t.Fatalf("topic document visible under trashed topic = %#v, %v", rec, err)
	}

	// Restoring the topic brings its associated rows back; the independently
	// trashed message stays in the bin.
	if _, err := aliceTrash.Restore(ctx, []string{topicRootID}); err != nil {
		t.Fatalf("restore topic: %v", err)
	}
	if rec, err := docs.GetAssociation(ctx, "doc_ws", "tpc_ws"); err != nil || rec == nil {
		t.Fatalf("topic document after restore = %#v, %v", rec, err)
	}
	if rec, err := comments.FindByID(ctx, "cmt_ws", store.TopicCommentReadOptions{}); err != nil || rec == nil {
		t.Fatalf("comment after restore = %#v, %v", rec, err)
	}
	if rec, err := threads.FindByID(ctx, "thd_ws"); err != nil || rec == nil {
		t.Fatalf("thread after restore = %#v, %v", rec, err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, msgRootID) != 1 {
		t.Fatal("restoring topic removed the independently trashed message root")
	}

	// Trash the topic again, then purge it: all associated rows and registry
	// roots (including the earlier message root) must be cleaned.
	items, err = aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_ws"},
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("re-trash topic = %#v, %v", items, err)
	}
	if _, err := aliceTrash.Purge(ctx, []string{items[0].ID}); err != nil {
		t.Fatalf("purge topic: %v", err)
	}
	for _, table := range []string{"messages", "threads", "topic_comments", "topic_documents"} {
		if got := countRows(t, `SELECT count(*) FROM `+table+` WHERE topic_id = 'tpc_ws'`); got != 0 {
			t.Fatalf("%s rows left after topic purge: %d", table, got)
		}
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_type IN ('topic', 'message') AND resource_id IN ('tpc_ws', 'm_ws')`) != 0 {
		t.Fatal("topic purge left topic/message registry rows behind")
	}

	// Hard DeleteTopic also cleans the registry rows of its cascaded children.
	insertTopicRow(t, topicFixture{
		ID: "tpc_hard", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"),
		Title: ptr("Hard topic"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_hard", UserID: "alice", TopicID: ptr("tpc_hard"), WorkspaceID: ws1, CreatedAt: at,
	})
	if _, err := aliceMessages.SoftDelete(ctx, []string{"m_hard"}, store.MessageSoftDeleteOptions{DeletedAt: at}); err != nil {
		t.Fatalf("soft delete m_hard: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE resource_id = 'm_hard'`) != 1 {
		t.Fatal("m_hard not registered before topic hard delete")
	}
	aliceTopics := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1})
	if deleted, err := aliceTopics.Delete(ctx, "tpc_hard"); err != nil || deleted != 1 {
		t.Fatalf("hard delete topic = %d, %v", deleted, err)
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = 'm_hard'`) != 0 ||
		countRows(t, `SELECT count(*) FROM trash_items WHERE resource_id = 'm_hard'`) != 0 {
		t.Fatal("hard topic delete did not clean cascaded message and registry row")
	}
}

func TestTrashStoreThreadCommentDocumentAndParentGuard(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	ws1 := ptr("ws1")
	at := time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)
	insertTopicRow(t, topicFixture{
		ID: "tpc_ws", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"),
		Title: ptr("Thread topic"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertThreadRow(t, threadFixture{
		ID: "thd_1", TopicID: "tpc_ws", UserID: "alice", WorkspaceID: ws1,
		Title: ptr("Thread one"), Type: "continuation", CreatedAt: at,
	})
	insertTopicCommentRow(t, topicCommentFixture{
		ID: "cmt_1", TopicID: "tpc_ws", AuthorUserID: ptr("bob"),
		WorkspaceID: "ws1", ClientID: "client-cmt-1", Content: "bob comment", CreatedAt: at,
	})
	// Add a reply so the comment purge guard can be exercised later.
	insertTopicCommentRow(t, topicCommentFixture{
		ID: "cmt_reply", TopicID: "tpc_ws", AuthorUserID: ptr("bob"),
		ParentCommentID: ptr("cmt_1"), WorkspaceID: "ws1", ClientID: "client-cmt-reply",
		Content: "reply", CreatedAt: at.Add(time.Minute),
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_1", Title: ptr("Doc one"), Content: ptr("body"), UserID: "alice",
		WorkspaceID: ws1, Visibility: "public", CreatedAt: at,
	})
	insertTopicDocumentRow(t, "doc_1", "tpc_ws", "alice", ws1, at)

	ctx := testContext(t)
	aliceTrash := newClockTrashStore(t, "alice", ws1, at)
	docKey := core.TopicDocumentResourceID("tpc_ws", "doc_1")
	items, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeThread, ResourceID: "thd_1"},
		{ResourceType: core.TrashResourceTypeTopicComment, ResourceID: "cmt_1"},
		{ResourceType: core.TrashResourceTypeTopicDocument, ResourceID: docKey},
	})
	if err != nil || len(items) != 3 {
		t.Fatalf("TrashResources thread/comment/doc = %#v, %v", items, err)
	}
	if items[0].ResourceType != core.TrashResourceTypeThread ||
		items[1].ResourceType != core.TrashResourceTypeTopicComment ||
		items[2].ResourceType != core.TrashResourceTypeTopicDocument {
		t.Fatalf("TrashResources order = %#v", items)
	}
	if items[0].Title == nil || *items[0].Title != "Thread one" ||
		items[1].Title == nil || *items[1].Title != "bob comment" ||
		items[2].Title == nil || *items[2].Title != "Doc one" {
		t.Fatalf("TrashResources titles = %#v / %#v / %#v", items[0], items[1], items[2])
	}
	if items[2].Meta["topicId"] != "tpc_ws" || items[2].Meta["documentId"] != "doc_1" {
		t.Fatalf("topic document meta = %#v", items[2].Meta)
	}
	threads := store.NewThreadStore(testDB, store.ThreadStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	comments := store.NewTopicCommentStore(testDB, store.TopicCommentStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	docs := store.NewTopicDocumentStore(testDB, store.TopicDocumentStoreOptions{
		UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at },
	})
	if rec, err := threads.FindByID(ctx, "thd_1"); err != nil || rec != nil {
		t.Fatalf("trashed thread visible = %#v, %v", rec, err)
	}
	if rec, err := comments.FindByID(ctx, "cmt_1", store.TopicCommentReadOptions{}); err != nil ||
		rec == nil || rec.ModeratedAt == nil {
		t.Fatalf("moderated root comment state = %#v, %v", rec, err)
	}
	if rec, err := docs.GetAssociation(ctx, "doc_1", "tpc_ws"); err != nil || rec != nil {
		t.Fatalf("stashed association visible = %#v, %v", rec, err)
	}
	counts, err := aliceTrash.CountByType(ctx, nil, "")
	if err != nil || counts[core.TrashResourceTypeThread] != 1 ||
		counts[core.TrashResourceTypeTopicComment] != 1 ||
		counts[core.TrashResourceTypeTopicDocument] != 1 {
		t.Fatalf("CountByType = %#v, %v", counts, err)
	}

	// Restore in reverse order: all three come back, including the association
	// with its original creation timestamp.
	restored, err := aliceTrash.Restore(ctx, []string{items[2].ID, items[1].ID, items[0].ID})
	if err != nil || len(restored) != 3 {
		t.Fatalf("Restore = %#v, %v", restored, err)
	}
	if restored[0].ID != items[2].ID || restored[1].ID != items[1].ID || restored[2].ID != items[0].ID {
		t.Fatalf("Restore order = %#v", restored)
	}
	if rec, err := threads.FindByID(ctx, "thd_1"); err != nil || rec == nil {
		t.Fatalf("restored thread = %#v, %v", rec, err)
	}
	if rec, err := comments.FindByID(ctx, "cmt_1", store.TopicCommentReadOptions{}); err != nil || rec == nil || rec.ModeratedAt != nil {
		t.Fatalf("restored comment = %#v, %v", rec, err)
	}
	assoc, err := docs.GetAssociation(ctx, "doc_1", "tpc_ws")
	if err != nil || assoc == nil || !assoc.CreatedAt.Equal(at) || assoc.UserID != "alice" ||
		assoc.WorkspaceID == nil || *assoc.WorkspaceID != "ws1" {
		t.Fatalf("restored association = %#v, %v", assoc, err)
	}

	// Trash thread/comment/document and then the parent topic in one batch.
	items, err = aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeThread, ResourceID: "thd_1"},
		{ResourceType: core.TrashResourceTypeTopicComment, ResourceID: "cmt_1"},
		{ResourceType: core.TrashResourceTypeTopicDocument, ResourceID: docKey},
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_ws"},
	})
	if err != nil || len(items) != 4 {
		t.Fatalf("TrashResources with parent topic = %#v, %v", items, err)
	}
	// Restoring a child while the parent topic is still trashed fails atomically.
	if _, err := aliceTrash.Restore(ctx, []string{items[0].ID}); !errors.Is(err, store.ErrTrashParentTrashed) {
		t.Fatalf("restore child under trashed topic = %v, want ErrTrashParentTrashed", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, items[0].ID) != 1 {
		t.Fatal("failed parent-guarded restore still removed the registry row")
	}
	var threadIsDeleted, commentModeratedAt bool
	if err := testDB.QueryRowContext(ctx, `SELECT is_deleted FROM threads WHERE id = 'thd_1'`).Scan(&threadIsDeleted); err != nil || !threadIsDeleted {
		t.Fatalf("thread state after failed restore = %v, %v", threadIsDeleted, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT moderated_at IS NOT NULL FROM topic_comments WHERE id = 'cmt_1'`).Scan(&commentModeratedAt); err != nil || !commentModeratedAt {
		t.Fatalf("comment state after failed restore = %v, %v", commentModeratedAt, err)
	}

	// Restoring children first and the parent last resolves through multi-pass order.
	restored, err = aliceTrash.Restore(ctx, []string{items[0].ID, items[1].ID, items[2].ID, items[3].ID})
	if err != nil || len(restored) != 4 {
		t.Fatalf("Restore dependent batch = %#v, %v", restored, err)
	}
	for i := range items {
		if restored[i].ID != items[i].ID {
			t.Fatalf("restored order = %#v, want input order", restored)
		}
	}
	if rec, err := docs.GetAssociation(ctx, "doc_1", "tpc_ws"); err != nil || rec == nil {
		t.Fatalf("association after dependent restore = %#v, %v", rec, err)
	}

	// A moderated comment with replies cannot be purged.
	trashedComment, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopicComment, ResourceID: "cmt_1"},
	})
	if err != nil || len(trashedComment) != 1 {
		t.Fatalf("re-trash comment = %#v, %v", trashedComment, err)
	}
	if _, err := aliceTrash.Purge(ctx, []string{trashedComment[0].ID}); !errors.Is(err, store.ErrTrashPurgeBlocked) {
		t.Fatalf("purge moderated comment with replies = %v, want ErrTrashPurgeBlocked", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, trashedComment[0].ID) != 1 ||
		countRows(t, `SELECT count(*) FROM topic_comments WHERE id = 'cmt_1'`) != 1 {
		t.Fatal("blocked comment purge still mutated rows")
	}
	execSQL(t, `DELETE FROM topic_comments WHERE id = 'cmt_reply'`)
	if _, err := aliceTrash.Purge(ctx, []string{trashedComment[0].ID}); err != nil {
		t.Fatalf("purge moderated comment after removing reply: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM topic_comments WHERE id = 'cmt_1'`) != 0 ||
		countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, trashedComment[0].ID) != 0 {
		t.Fatal("comment purge did not remove comment and registry row")
	}
}

func TestTrashStoreExpiryEmptyAndAtomicBatchRollback(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	at := time.Date(2026, 8, 4, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"tpc_e1", "tpc_e2", "tpc_e3", "tpc_e4", "tpc_rb", "tpc_parent", "tpc_atomic"} {
		insertTopicRow(t, topicFixture{
			ID: id, UserID: "alice", Title: ptr(id), Favorite: boolPtr(false), CreatedAt: at,
		})
	}
	insertMessageFixture(t, messageFixture{
		ID: "m_parent_child", UserID: "alice", TopicID: ptr("tpc_parent"), CreatedAt: at,
	})
	ctx := testContext(t)
	topicStoreAt := func(clock time.Time) *store.TopicStore {
		return store.NewTopicStore(testDB, store.TopicStoreOptions{
			UserID: "alice", Clock: func() time.Time { return clock },
		})
	}
	if _, err := topicStoreAt(at).SoftDelete(ctx, []string{"tpc_e1", "tpc_e2"}, store.SoftDeleteOptions{}); err != nil {
		t.Fatalf("soft delete expired roots: %v", err)
	}
	if _, err := topicStoreAt(at.Add(24*time.Hour)).SoftDelete(ctx, []string{"tpc_e3"}, store.SoftDeleteOptions{}); err != nil {
		t.Fatalf("soft delete later root: %v", err)
	}
	expiringTrash := newClockTrashStore(t, "alice", nil, at.Add(core.TrashRetention))
	emptied, err := expiringTrash.Empty(ctx, store.EmptyTrashParams{ExpiredOnly: true})
	if err != nil || emptied.PurgedCount != 2 || emptied.HasMore ||
		len(emptied.RemovedItemIDs) != 2 {
		t.Fatalf("Empty expired = %#v, %v", emptied, err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id IN ('tpc_e1', 'tpc_e2')`) != 0 ||
		countRows(t, `SELECT count(*) FROM topics WHERE id = 'tpc_e3'`) != 1 ||
		countRows(t, `SELECT count(*) FROM trash_items WHERE resource_id = 'tpc_e3'`) != 1 {
		t.Fatal("expired empty removed the wrong roots")
	}

	// Batch limit + has_more empties oldest roots first.
	if _, err := topicStoreAt(at.Add(25*time.Hour)).SoftDelete(ctx, []string{"tpc_e4"}, store.SoftDeleteOptions{}); err != nil {
		t.Fatalf("soft delete tpc_e4: %v", err)
	}
	laterTrash := newClockTrashStore(t, "alice", nil, at.Add(26*time.Hour))
	page1, err := laterTrash.Empty(ctx, store.EmptyTrashParams{Limit: 1})
	if err != nil || page1.PurgedCount != 1 || !page1.HasMore {
		t.Fatalf("Empty page 1 = %#v, %v", page1, err)
	}
	page2, err := laterTrash.Empty(ctx, store.EmptyTrashParams{Limit: 1})
	if err != nil || page2.PurgedCount != 1 || page2.HasMore {
		t.Fatalf("Empty page 2 = %#v, %v", page2, err)
	}

	// Atomic purge/restore batches roll back completely when one id is out of
	// scope or missing.
	if _, err := topicStoreAt(at).SoftDelete(ctx, []string{"tpc_atomic"}, store.SoftDeleteOptions{}); err != nil {
		t.Fatalf("soft delete atomic root: %v", err)
	}
	atomicRoot := trashRootID(t, core.TrashResourceTypeTopic, "tpc_atomic")
	missingID := "00000000-0000-4000-8000-000000000000"
	if _, err := laterTrash.Purge(ctx, []string{atomicRoot, missingID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("mixed purge = %v, want ErrTrashItemNotFound", err)
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'tpc_atomic'`) != 1 ||
		countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, atomicRoot) != 1 {
		t.Fatal("failed purge batch did not roll back")
	}
	if _, err := laterTrash.Restore(ctx, []string{atomicRoot, missingID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("mixed restore = %v, want ErrTrashItemNotFound", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, atomicRoot) != 1 {
		t.Fatal("failed restore batch removed a registry row")
	}

	// Parent-trashed guard and dependency resolution across one restore batch.
	msgStore := store.NewMessageStore(testDB, store.MessageStoreOptions{
		UserID: "alice", Clock: func() time.Time { return at },
	})
	if _, err := msgStore.SoftDelete(ctx, []string{"m_parent_child"}, store.MessageSoftDeleteOptions{DeletedAt: at}); err != nil {
		t.Fatalf("soft delete child message: %v", err)
	}
	parentTopicItems, err := laterTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_parent"},
	})
	if err != nil || len(parentTopicItems) != 1 {
		t.Fatalf("trash parent topic = %#v, %v", parentTopicItems, err)
	}
	messageRoot := trashRootID(t, core.TrashResourceTypeMessage, "m_parent_child")
	if _, err := laterTrash.Restore(ctx, []string{messageRoot}); !errors.Is(err, store.ErrTrashParentTrashed) {
		t.Fatalf("restore message under trashed topic = %v, want ErrTrashParentTrashed", err)
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id = $1::uuid`, messageRoot) != 1 {
		t.Fatal("parent-guarded restore removed registry row")
	}
	restored, err := laterTrash.Restore(ctx, []string{messageRoot, parentTopicItems[0].ID})
	if err != nil || len(restored) != 2 || restored[0].ID != messageRoot || restored[1].ID != parentTopicItems[0].ID {
		t.Fatalf("dependent restore = %#v, %v", restored, err)
	}
}

func TestTrashStoreRegistrationFailureRollsBackSourceMutation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "alice")
	ws1 := ptr("ws1")
	at := time.Date(2026, 8, 6, 9, 0, 0, 0, time.UTC)
	insertTopicRow(t, topicFixture{
		ID: "tpc_rb", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"),
		Title: ptr("Rollback"), Favorite: boolPtr(false), CreatedAt: at,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m_rb", UserID: "alice", TopicID: ptr("tpc_rb"), WorkspaceID: ws1, CreatedAt: at,
	})
	insertThreadRow(t, threadFixture{
		ID: "thd_rb", TopicID: "tpc_rb", UserID: "alice", WorkspaceID: ws1, Type: "continuation", CreatedAt: at,
	})
	insertDocumentRow(t, documentFixture{
		ID: "doc_rb", Title: ptr("Rollback doc"), UserID: "alice", WorkspaceID: ws1,
		Visibility: "public", CreatedAt: at,
	})
	insertTopicDocumentRow(t, "doc_rb", "tpc_rb", "alice", ws1, at)

	execSQL(t, `CREATE OR REPLACE FUNCTION conversation_trash_test_fail() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'forced trash failure';
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS conversation_trash_test_fail ON trash_items`)
	execSQL(t, `CREATE TRIGGER conversation_trash_test_fail
		BEFORE INSERT ON trash_items FOR EACH ROW EXECUTE FUNCTION conversation_trash_test_fail()`)
	defer func() {
		_, _ = testDB.ExecContext(testContext(t), `DROP TRIGGER IF EXISTS conversation_trash_test_fail ON trash_items`)
		_, _ = testDB.ExecContext(testContext(t), `DROP FUNCTION IF EXISTS conversation_trash_test_fail()`)
	}()

	ctx := testContext(t)
	topicStore := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at }})
	if _, err := topicStore.SoftDelete(ctx, []string{"tpc_rb"}, store.SoftDeleteOptions{}); err == nil {
		t.Fatal("soft delete topic succeeded despite forced registry failure")
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'tpc_rb' AND deleted_at IS NULL AND is_deleted IS NULL`) != 1 {
		t.Fatal("failed registration left the topic stamped")
	}
	msgStore := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at }})
	if _, err := msgStore.SoftDelete(ctx, []string{"m_rb"}, store.MessageSoftDeleteOptions{}); err == nil {
		t.Fatal("soft delete message succeeded despite forced registry failure")
	}
	if countRows(t, `SELECT count(*) FROM messages WHERE id = 'm_rb' AND deleted_at IS NULL AND is_deleted IS NULL`) != 1 {
		t.Fatal("failed message registration left the message stamped")
	}
	threadStore := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice", WorkspaceID: ws1, Clock: func() time.Time { return at }})
	if _, err := threadStore.SoftDelete(ctx, []string{"thd_rb"}, store.SoftDeleteOptions{}); err == nil {
		t.Fatal("soft delete thread succeeded despite forced registry failure")
	}
	if countRows(t, `SELECT count(*) FROM threads WHERE id = 'thd_rb' AND deleted_at IS NULL AND is_deleted IS NULL`) != 1 {
		t.Fatal("failed thread registration left the thread stamped")
	}
	aliceTrash := newClockTrashStore(t, "alice", ws1, at)
	docKey := core.TopicDocumentResourceID("tpc_rb", "doc_rb")
	if _, err := aliceTrash.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopicDocument, ResourceID: docKey},
	}); err == nil {
		t.Fatal("topic document stash succeeded despite forced registry failure")
	}
	if countRows(t, `SELECT count(*) FROM topic_documents WHERE topic_id = 'tpc_rb' AND document_id = 'doc_rb'`) != 1 {
		t.Fatal("failed topic document registration did not roll back the stashed association")
	}
	if countRows(t, `SELECT count(*) FROM trash_items`) != 0 {
		t.Fatal("failed transactions left registry rows behind")
	}
}

func TestTrashStoreWorkspaceIsolationAndOwnership(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertWorkspaceMember(t, "ws1", "alice")
	insertWorkspaceMember(t, "ws1", "bob")
	insertWorkspaceMember(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	at := time.Date(2026, 8, 7, 9, 0, 0, 0, time.UTC)
	insertTopicRow(t, topicFixture{ID: "tpc_a_ws", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("A ws"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "tpc_b_ws", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("B ws"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "tpc_a_priv", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("private"), Title: ptr("A priv"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "tpc_c_ws2", UserID: "carol", WorkspaceID: ws2, Visibility: ptr("public"), Title: ptr("C ws2"), Favorite: boolPtr(false), CreatedAt: at})
	insertTopicRow(t, topicFixture{ID: "tpc_a_personal", UserID: "alice", Title: ptr("A personal"), Favorite: boolPtr(false), CreatedAt: at})
	ctx := testContext(t)

	aliceWS := newClockTrashStore(t, "alice", ws1, at)
	items, err := aliceWS.TrashResources(ctx, []store.TrashResourceSpec{
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_a_ws"},
		{ResourceType: core.TrashResourceTypeTopic, ResourceID: "tpc_b_ws"},
	})
	if err != nil || len(items) != 2 {
		t.Fatalf("alice ws TrashResources = %#v, %v", items, err)
	}
	for _, item := range items {
		if item.WorkspaceID == nil || *item.WorkspaceID != "ws1" ||
			item.DeletedByUserID == nil || *item.DeletedByUserID != "alice" {
			t.Fatalf("workspace trash item ownership = %#v", item)
		}
	}
	list, err := aliceWS.List(ctx, store.TrashListParams{})
	if err != nil || list.Total != 2 {
		t.Fatalf("alice ws List = %#v, %v", list, err)
	}

	bobWS := newClockTrashStore(t, "bob", ws1, at)
	if got, err := bobWS.List(ctx, store.TrashListParams{}); err != nil || got.Total != 0 {
		t.Fatalf("bob ws List = %#v, %v", got, err)
	}
	if got, err := bobWS.CountByType(ctx, nil, ""); err != nil || len(got) != 0 {
		t.Fatalf("bob ws CountByType = %#v, %v", got, err)
	}
	if _, err := bobWS.Restore(ctx, []string{items[0].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("bob ws Restore alice item = %v", err)
	}
	if _, err := bobWS.Purge(ctx, []string{items[0].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("bob ws Purge alice item = %v", err)
	}
	carolWS2 := newClockTrashStore(t, "carol", ws2, at)
	if _, err := carolWS2.Restore(ctx, []string{items[0].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("carol other-workspace Restore = %v", err)
	}
	alicePersonal := newClockTrashStore(t, "alice", nil, at)
	if got, err := alicePersonal.List(ctx, store.TrashListParams{}); err != nil || got.Total != 0 {
		t.Fatalf("alice personal List = %#v, %v", got, err)
	}
	if _, err := alicePersonal.Restore(ctx, []string{items[0].ID}); !errors.Is(err, store.ErrTrashItemNotFound) {
		t.Fatalf("alice personal Restore workspace item = %v", err)
	}

	for _, tc := range []struct {
		name  string
		store *store.TrashStore
		id    string
	}{
		{"teammate private topic", bobWS, "tpc_a_priv"},
		{"other workspace topic", aliceWS, "tpc_c_ws2"},
		{"personal topic from workspace", aliceWS, "tpc_a_personal"},
		{"workspace topic from personal", alicePersonal, "tpc_a_ws"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.store.TrashResources(ctx, []store.TrashResourceSpec{
				{ResourceType: core.TrashResourceTypeTopic, ResourceID: tc.id},
			})
			if !errors.Is(err, store.ErrReferenceViolation) {
				t.Fatalf("TrashResources = %v, want ErrReferenceViolation", err)
			}
		})
	}
	if countRows(t, `SELECT count(*) FROM topics WHERE id = 'tpc_a_priv' AND deleted_at IS NULL AND is_deleted IS NULL`) != 1 ||
		countRows(t, `SELECT count(*) FROM trash_items WHERE resource_id = 'tpc_a_priv'`) != 0 {
		t.Fatal("cross-scope TrashResources mutated a private topic")
	}
	if countRows(t, `SELECT count(*) FROM trash_items WHERE id IN ($1::uuid, $2::uuid)`, items[0].ID, items[1].ID) != 2 {
		t.Fatal("cross-scope restore/purge mutated alice's items")
	}
}
