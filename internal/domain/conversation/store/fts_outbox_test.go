package store_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

type conversationFtsOutboxRow struct {
	Entity     string
	DocumentID string
	Priority   int16
	Revision   int64
}

func resetConversationFtsOutboxTest(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
}

func conversationFtsOutboxRows(t *testing.T) map[string]conversationFtsOutboxRow {
	t.Helper()
	rows, err := testDB.QueryContext(context.Background(), `
		SELECT entity, document_id, priority, revision
		FROM fts_search_sync_outbox
		ORDER BY entity, document_id`)
	if err != nil {
		t.Fatalf("query fts outbox rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	result := make(map[string]conversationFtsOutboxRow)
	for rows.Next() {
		var row conversationFtsOutboxRow
		if scanErr := rows.Scan(&row.Entity, &row.DocumentID, &row.Priority, &row.Revision); scanErr != nil {
			t.Fatalf("scan fts outbox row: %v", scanErr)
		}
		result[row.Entity+":"+row.DocumentID] = row
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate fts outbox rows: %v", err)
	}
	return result
}

func requireConversationOutboxRow(
	t *testing.T,
	rows map[string]conversationFtsOutboxRow,
	entity, documentID string,
	priority int16,
) conversationFtsOutboxRow {
	t.Helper()
	key := entity + ":" + documentID
	row, ok := rows[key]
	if !ok {
		t.Fatalf("outbox row %s is missing (have %v)", key, rows)
	}
	if row.Priority != priority {
		t.Fatalf("outbox row %s priority = %d, want %d", key, row.Priority, priority)
	}
	if row.Revision <= 0 {
		t.Fatalf("outbox row %s revision = %d, want > 0", key, row.Revision)
	}
	return row
}

func requireConversationOutboxOnly(
	t *testing.T,
	rows map[string]conversationFtsOutboxRow,
	keys ...string,
) {
	t.Helper()
	if len(rows) != len(keys) {
		t.Fatalf("outbox keys = %v, want %v", rows, keys)
	}
	for _, key := range keys {
		if _, ok := rows[key]; !ok {
			t.Fatalf("outbox key %s is missing (have %v)", key, rows)
		}
	}
}

func TestMessageFtsOutboxLifecycleWithRealPG(t *testing.T) {
	resetConversationFtsOutboxTest(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	messages := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	created, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_life",
		Role:    "user",
		Content: ptr("hello world"),
	})
	if err != nil {
		t.Fatalf("create message: %v", err)
	}
	rows := conversationFtsOutboxRows(t)
	requireConversationOutboxOnly(t, rows, "messages:"+created.ID)
	inserted := requireConversationOutboxRow(t, rows, "messages", created.ID, 10)

	if _, err := messages.Update(ctx, created.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr("changed text")),
	}); err != nil {
		t.Fatalf("update message content: %v", err)
	}
	updated := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", created.ID, 10,
	)
	if updated.Revision <= inserted.Revision {
		t.Fatalf("revision did not advance: %d -> %d", inserted.Revision, updated.Revision)
	}

	if _, err := messages.Update(ctx, created.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr("changed text")),
	}); err != nil {
		t.Fatalf("same-value update message content: %v", err)
	}
	unchanged := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", created.ID, 10,
	)
	if unchanged.Revision != updated.Revision {
		t.Fatalf("same-value update advanced revision: %d -> %d", updated.Revision, unchanged.Revision)
	}

	if _, err := messages.Update(ctx, created.ID, store.MessageUpdate{
		Model: store.SetOptional(ptr("gpt-4")),
	}); err != nil {
		t.Fatalf("update non-projected field: %v", err)
	}
	if got := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", created.ID, 10,
	); got.Revision != unchanged.Revision {
		t.Fatalf("non-projected update advanced revision: %d -> %d", unchanged.Revision, got.Revision)
	}

	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if _, err := messages.SoftDelete(
		ctx, []string{created.ID}, store.MessageSoftDeleteOptions{},
	); err != nil {
		t.Fatalf("soft delete message: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("soft delete enqueued outbox rows: %v", rows)
	}
	if _, err := messages.Restore(
		ctx, []store.RestoreMessageEntry{{ID: created.ID}},
	); err != nil {
		t.Fatalf("restore message: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("restore enqueued outbox rows: %v", rows)
	}

	if affected, err := messages.Delete(ctx, created.ID); err != nil || affected != 1 {
		t.Fatalf("delete message: affected=%d err=%v", affected, err)
	}
	deleted := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", created.ID, 0,
	)
	if affected, err := messages.Delete(ctx, created.ID); err != nil || affected != 0 {
		t.Fatalf("repeat delete message: affected=%d err=%v", affected, err)
	}
	afterRepeat := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", created.ID, 0,
	)
	if afterRepeat.Revision != deleted.Revision {
		t.Fatalf("repeat delete advanced revision: %d -> %d", deleted.Revision, afterRepeat.Revision)
	}
}

func TestMessageFtsOutboxSearchableEligibilityWithRealPG(t *testing.T) {
	resetConversationFtsOutboxTest(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	messages := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	tool, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_tool",
		Role:    "tool",
		Content: ptr("Internal tool output"),
	})
	if err != nil {
		t.Fatalf("create tool message: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("tool insert enqueued outbox rows: %v", rows)
	}
	if _, err := messages.Update(ctx, tool.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr("Changed tool output")),
	}); err != nil {
		t.Fatalf("update tool content: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("tool content update enqueued outbox rows: %v", rows)
	}
	if _, err := messages.Update(ctx, tool.ID, store.MessageUpdate{
		Role: store.SetOptional(ptr("assistant")),
	}); err != nil {
		t.Fatalf("promote tool role: %v", err)
	}
	requireConversationOutboxRow(t, conversationFtsOutboxRows(t), "messages", tool.ID, 10)

	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if _, err := messages.Update(ctx, tool.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr(" \t\n")),
	}); err != nil {
		t.Fatalf("blank message content: %v", err)
	}
	requireConversationOutboxRow(t, conversationFtsOutboxRows(t), "messages", tool.ID, 10)

	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if _, err := messages.Update(ctx, tool.ID, store.MessageUpdate{
		Summary: store.SetOptional(ptr("Visible summary")),
	}); err != nil {
		t.Fatalf("set visible summary: %v", err)
	}
	requireConversationOutboxRow(t, conversationFtsOutboxRows(t), "messages", tool.ID, 10)

	blank, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_nbsp",
		Role:    "assistant",
		Content: ptr("\u00A0"),
	})
	if err != nil {
		t.Fatalf("create blank message: %v", err)
	}
	rows := conversationFtsOutboxRows(t)
	if _, ok := rows["messages:"+blank.ID]; ok {
		t.Fatalf("blank message was enqueued: %v", rows)
	}
	if _, err := messages.Update(ctx, blank.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr("visible")),
	}); err != nil {
		t.Fatalf("make blank message visible: %v", err)
	}
	requireConversationOutboxRow(t, conversationFtsOutboxRows(t), "messages", blank.ID, 10)
}

func TestTopicFtsOutboxLifecycleWithRealPG(t *testing.T) {
	resetConversationFtsOutboxTest(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	topics := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	messages := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	created, err := topics.Create(ctx, store.CreateTopicInput{
		ID:     "tpc_fts_life",
		Title:  ptr("Original"),
		Status: ptr("unread"),
	})
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	rows := conversationFtsOutboxRows(t)
	requireConversationOutboxOnly(t, rows, "topics:"+created.ID)
	inserted := requireConversationOutboxRow(t, rows, "topics", created.ID, 10)

	if _, err := topics.Update(ctx, created.ID, store.TopicUpdate{
		Title: store.SetOptional(ptr("Changed")),
	}); err != nil {
		t.Fatalf("update topic title: %v", err)
	}
	updated := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "topics", created.ID, 10,
	)
	if updated.Revision <= inserted.Revision {
		t.Fatalf("revision did not advance: %d -> %d", inserted.Revision, updated.Revision)
	}

	if _, err := topics.Update(ctx, created.ID, store.TopicUpdate{
		Title: store.SetOptional(ptr("Changed")),
	}); err != nil {
		t.Fatalf("same-value update topic title: %v", err)
	}
	if got := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "topics", created.ID, 10,
	); got.Revision != updated.Revision {
		t.Fatalf("same-value title advanced revision: %d -> %d", updated.Revision, got.Revision)
	}

	if _, err := topics.Update(ctx, created.ID, store.TopicUpdate{
		Model: store.SetOptional(ptr("gpt-4")),
	}); err != nil {
		t.Fatalf("update non-projected topic field: %v", err)
	}
	if got := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "topics", created.ID, 10,
	); got.Revision != updated.Revision {
		t.Fatalf("non-projected topic update advanced revision: %d -> %d", updated.Revision, got.Revision)
	}

	if _, err := topics.MarkRead(ctx, created.ID); err != nil {
		t.Fatalf("mark topic read: %v", err)
	}
	markRead := requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "topics", created.ID, 10,
	)
	if markRead.Revision <= updated.Revision {
		t.Fatalf("mark read did not advance revision: %d -> %d", updated.Revision, markRead.Revision)
	}

	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if _, err := topics.SoftDelete(ctx, []string{created.ID}, store.SoftDeleteOptions{}); err != nil {
		t.Fatalf("soft delete topic: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("soft delete topic enqueued outbox rows: %v", rows)
	}
	if _, err := topics.Restore(ctx, []string{created.ID}); err != nil {
		t.Fatalf("restore topic: %v", err)
	}
	if rows := conversationFtsOutboxRows(t); len(rows) != 0 {
		t.Fatalf("restore topic enqueued outbox rows: %v", rows)
	}

	userMessage, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_topic_user",
		Role:    "user",
		Content: ptr("hello topic"),
		TopicID: ptr(created.ID),
	})
	if err != nil {
		t.Fatalf("create topic user message: %v", err)
	}
	toolMessage, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_topic_tool",
		Role:    "tool",
		Content: ptr("tool output"),
		TopicID: ptr(created.ID),
	})
	if err != nil {
		t.Fatalf("create topic tool message: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	if affected, err := topics.Delete(ctx, created.ID); err != nil || affected != 1 {
		t.Fatalf("delete topic: affected=%d err=%v", affected, err)
	}
	rows = conversationFtsOutboxRows(t)
	requireConversationOutboxRow(t, rows, "topics", created.ID, 0)
	requireConversationOutboxRow(t, rows, "messages", userMessage.ID, 0)
	requireConversationOutboxRow(t, rows, "messages", toolMessage.ID, 0)
}

func TestTopicBatchMoveAndThreadDeleteFtsOutboxWithRealPG(t *testing.T) {
	resetConversationFtsOutboxTest(t)
	insertUser(t, "alice")
	insertAgent(t, "agent_target", "alice", nil, "public")
	ctx := testContext(t)
	topics := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	messages := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	topic, err := topics.Create(ctx, store.CreateTopicInput{
		ID:    "tpc_fts_move",
		Title: ptr("Move me"),
	})
	if err != nil {
		t.Fatalf("create topic: %v", err)
	}
	userMessage, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_move_user",
		Role:    "user",
		Content: ptr("hello"),
		TopicID: ptr(topic.ID),
	})
	if err != nil {
		t.Fatalf("create user message: %v", err)
	}
	toolMessage, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_move_tool",
		Role:    "tool",
		Content: ptr("tool output"),
		TopicID: ptr(topic.ID),
	})
	if err != nil {
		t.Fatalf("create tool message: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)

	if _, err := topics.BatchMoveTopics(ctx, []string{topic.ID}, "agent_target"); err != nil {
		t.Fatalf("batch move topics: %v", err)
	}
	rows := conversationFtsOutboxRows(t)
	requireConversationOutboxRow(t, rows, "topics", topic.ID, 10)
	requireConversationOutboxRow(t, rows, "messages", userMessage.ID, 10)
	if _, ok := rows["messages:"+toolMessage.ID]; ok {
		t.Fatalf("tool message enqueued on agent move: %v", rows)
	}

	insertThreadRow(t, threadFixture{ID: "thr_fts", TopicID: topic.ID, UserID: "alice"})
	threadMessage, err := messages.Create(ctx, store.CreateMessageInput{
		ID:       "msg_fts_thread",
		Role:     "user",
		Content:  ptr("thread message"),
		TopicID:  ptr(topic.ID),
		ThreadID: ptr("thr_fts"),
	})
	if err != nil {
		t.Fatalf("create thread message: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	threads := store.NewThreadStore(testDB, store.ThreadStoreOptions{UserID: "alice"})
	if affected, err := threads.Delete(ctx, "thr_fts"); err != nil || affected != 1 {
		t.Fatalf("delete thread: affected=%d err=%v", affected, err)
	}
	requireConversationOutboxRow(
		t, conversationFtsOutboxRows(t), "messages", threadMessage.ID, 0,
	)
}

func TestConversationFtsOutboxRollsBackOnEnqueueFailure(t *testing.T) {
	resetConversationFtsOutboxTest(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	topics := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	messages := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	execSQL(t, `CREATE OR REPLACE FUNCTION test_fail_conversation_outbox() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'conversation outbox failure';
		END;
		$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_conversation_outbox ON fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_conversation_outbox
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_conversation_outbox()`)
	defer func() {
		_, _ = testDB.ExecContext(
			context.Background(),
			`DROP TRIGGER IF EXISTS test_fail_conversation_outbox ON fts_search_sync_outbox`,
		)
	}()

	if _, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_fail",
		Role:    "user",
		Content: ptr("hello"),
	}); err == nil {
		t.Fatal("message create succeeded despite outbox failure")
	}
	var count int
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM messages WHERE id = 'msg_fts_fail'`,
	).Scan(&count); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if count != 0 {
		t.Fatalf("message row survived outbox failure: count=%d", count)
	}

	if _, err := topics.Create(ctx, store.CreateTopicInput{
		ID:    "tpc_fts_fail",
		Title: ptr("Fail"),
	}); err == nil {
		t.Fatal("topic create succeeded despite outbox failure")
	}
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM topics WHERE id = 'tpc_fts_fail'`,
	).Scan(&count); err != nil {
		t.Fatalf("count topics: %v", err)
	}
	if count != 0 {
		t.Fatalf("topic row survived outbox failure: count=%d", count)
	}

	execSQL(t, `DROP TRIGGER IF EXISTS test_fail_conversation_outbox ON fts_search_sync_outbox`)
	message, err := messages.Create(ctx, store.CreateMessageInput{
		ID:      "msg_fts_rollback_update",
		Role:    "user",
		Content: ptr("before"),
	})
	if err != nil {
		t.Fatalf("create message before rollback test: %v", err)
	}
	topic, err := topics.Create(ctx, store.CreateTopicInput{
		ID:    "tpc_fts_rollback_update",
		Title: ptr("Before"),
	})
	if err != nil {
		t.Fatalf("create topic before rollback test: %v", err)
	}
	execSQL(t, `TRUNCATE TABLE fts_search_sync_outbox`)
	execSQL(t, `CREATE TRIGGER test_fail_conversation_outbox
		BEFORE INSERT OR UPDATE ON fts_search_sync_outbox
		FOR EACH ROW EXECUTE FUNCTION test_fail_conversation_outbox()`)

	if _, err := messages.Update(ctx, message.ID, store.MessageUpdate{
		Content: store.SetOptional(ptr("after")),
	}); err == nil {
		t.Fatal("message update succeeded despite outbox failure")
	}
	var content string
	if err := testDB.QueryRowContext(
		ctx, `SELECT content FROM messages WHERE id = $1`, message.ID,
	).Scan(&content); err != nil {
		t.Fatalf("load updated message: %v", err)
	}
	if content != "before" {
		t.Fatalf("message content changed despite rollback: %q", content)
	}

	if _, err := topics.Update(ctx, topic.ID, store.TopicUpdate{
		Title: store.SetOptional(ptr("After")),
	}); err == nil {
		t.Fatal("topic update succeeded despite outbox failure")
	}
	var title string
	if err := testDB.QueryRowContext(
		ctx, `SELECT title FROM topics WHERE id = $1`, topic.ID,
	).Scan(&title); err != nil {
		t.Fatalf("load updated topic: %v", err)
	}
	if title != "Before" {
		t.Fatalf("topic title changed despite rollback: %q", title)
	}

	if affected, err := messages.Delete(ctx, message.ID); err == nil || affected != 0 {
		t.Fatalf("message delete should fail and report 0: affected=%d err=%v", affected, err)
	}
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM messages WHERE id = $1`, message.ID,
	).Scan(&count); err != nil {
		t.Fatalf("count rolled-back message: %v", err)
	}
	if count != 1 {
		t.Fatalf("message delete was not rolled back: count=%d", count)
	}

	if affected, err := topics.Delete(ctx, topic.ID); err == nil || affected != 0 {
		t.Fatalf("topic delete should fail and report 0: affected=%d err=%v", affected, err)
	}
	if err := testDB.QueryRowContext(
		ctx, `SELECT count(*) FROM topics WHERE id = $1`, topic.ID,
	).Scan(&count); err != nil {
		t.Fatalf("count rolled-back topic: %v", err)
	}
	if count != 1 {
		t.Fatalf("topic delete was not rolled back: count=%d", count)
	}
}
