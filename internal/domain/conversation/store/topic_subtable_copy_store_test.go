package store_test

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func queryInt(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := testDB.QueryRowContext(testContext(t), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v\nquery: %s", err, query)
	}
	return count
}

func queryString(t *testing.T, query string, args ...any) string {
	t.Helper()
	var value string
	if err := testDB.QueryRowContext(testContext(t), query, args...).Scan(&value); err != nil {
		t.Fatalf("string query: %v\nquery: %s", err, query)
	}
	return value
}

func TestDuplicateAndBranchCopyMessageSubtables(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspaceMemberRole(t, "ws1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws1", "bob", "member")

	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url, workspace_id)
		VALUES ('file_ws', 'bob', 'text/plain', 'ws.txt', 1, 'https://x/ws', 'ws1'),
		       ('file_personal_on_ws_msg', 'alice', 'text/plain', 'p.txt', 1, 'https://x/p', NULL),
		       ('file_personal', 'alice', 'text/plain', 'personal.txt', 1, 'https://x/personal', NULL)`)
	execSQL(t, `INSERT INTO chunks (id, text, user_id) VALUES
		('00000000-0000-0000-0000-000000000001', 'chunk-a', 'alice'),
		('00000000-0000-0000-0000-000000000002', 'chunk-b', 'alice')`)
	execSQL(t, `INSERT INTO embeddings (id, chunk_id, user_id)
		VALUES ('00000000-0000-0000-0000-000000000009', '00000000-0000-0000-0000-000000000001', 'alice')`)

	insertTopicRow(t, topicFixture{
		ID: "tpc_ws", UserID: "alice", WorkspaceID: ptr("ws1"), Visibility: ptr("public"),
		Favorite: boolPtr(false), Title: ptr("Workspace topic"),
	})
	insertTopicRow(t, topicFixture{
		ID: "tpc_personal", UserID: "alice", Favorite: boolPtr(false), Title: ptr("Personal topic"),
	})

	t0 := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	insertMessageFixture(t, messageFixture{
		ID: "m1", Role: "user", Content: ptr("hello"), UserID: "alice",
		TopicID: ptr("tpc_ws"), WorkspaceID: ptr("ws1"),
		CreatedAt: t0, UpdatedAt: t0,
	})
	insertMessageFixture(t, messageFixture{
		ID: "m2", Role: "assistant", Content: ptr("reply"), UserID: "bob",
		TopicID: ptr("tpc_ws"), WorkspaceID: ptr("ws1"), ParentID: ptr("m1"),
		CreatedAt: t0.Add(time.Second), UpdatedAt: t0.Add(time.Second),
	})
	insertMessageFixture(t, messageFixture{
		ID: "m3", Role: "user", Content: ptr("follow"), UserID: "alice",
		TopicID: ptr("tpc_ws"), WorkspaceID: ptr("ws1"), ParentID: ptr("m2"),
		CreatedAt: t0.Add(2 * time.Second), UpdatedAt: t0.Add(2 * time.Second),
	})
	insertMessageFixture(t, messageFixture{
		ID: "m4", Role: "user", Content: ptr("sibling"), UserID: "alice",
		TopicID: ptr("tpc_ws"), WorkspaceID: ptr("ws1"),
		CreatedAt: t0.Add(3 * time.Second), UpdatedAt: t0.Add(3 * time.Second),
	})

	sourceQueryID := "00000000-0000-0000-0000-000000000050"
	sourceQueryID2 := "00000000-0000-0000-0000-000000000051"
	// Workspace rows created by a different member still belong to the topic copy.
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id, workspace_id) VALUES
		('file_ws', 'm1', 'bob', 'ws1'),
		('file_personal_on_ws_msg', 'm1', 'alice', NULL)`)
	execSQL(t, `INSERT INTO message_translates (id, content, "from", "to", user_id, client_id, workspace_id)
		VALUES ('m2', 'translated', 'en', 'zh', 'bob', 'client-x', 'ws1')`)
	execSQL(t, `INSERT INTO message_tts (id, content_md5, file_id, voice, user_id, client_id, workspace_id)
		VALUES ('m2', 'md5', 'file_ws', 'v1', 'bob', 'client-x', 'ws1')`)
	execSQL(t, `INSERT INTO message_queries (id, message_id, rewrite_query, user_query, embeddings_id, user_id, client_id, workspace_id)
		VALUES ($1, 'm2', 'rewrite', 'query', '00000000-0000-0000-0000-000000000009', 'bob', 'client-x', 'ws1')`,
		sourceQueryID)
	execSQL(t, `INSERT INTO message_query_chunks (id, query_id, chunk_id, similarity, user_id, workspace_id)
		VALUES ('m2', $1, '00000000-0000-0000-0000-000000000001', 0.5, 'bob', 'ws1')`, sourceQueryID)
	execSQL(t, `INSERT INTO message_chunks (message_id, chunk_id, user_id, workspace_id)
		VALUES ('m2', '00000000-0000-0000-0000-000000000001', 'bob', 'ws1')`)

	// A personal-scope row on a workspace message must not leak into a workspace copy.
	execSQL(t, `INSERT INTO message_chunks (message_id, chunk_id, user_id, workspace_id)
		VALUES ('m1', '00000000-0000-0000-0000-000000000002', 'alice', NULL)`)
	execSQL(t, `INSERT INTO message_queries (id, message_id, rewrite_query, user_query, user_id, workspace_id)
		VALUES ($1, 'm4', 'r4', 'q4', 'bob', 'ws1')`, sourceQueryID2)

	// Personal topic with an ordinary personal child row and a stray workspace row.
	insertMessageFixture(t, messageFixture{
		ID: "m_personal", Role: "user", Content: ptr("personal"), UserID: "alice",
		TopicID: ptr("tpc_personal"), CreatedAt: t0, UpdatedAt: t0,
	})
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id, workspace_id) VALUES
		('file_personal', 'm_personal', 'alice', NULL),
		('file_ws', 'm_personal', 'alice', 'ws1')`)
	execSQL(t, `INSERT INTO message_translates (id, content, "from", "to", user_id, workspace_id)
		VALUES ('m_personal', 'p', 'en', 'zh', 'alice', NULL)`)

	ctx := testContext(t)
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws1"), Clock: fixedClock(t0.Add(time.Hour)),
	})

	cloned, err := aliceWS.DuplicateTopic(ctx, "tpc_ws", nil, nil)
	if err != nil {
		var storeErr *store.Error
		if errors.As(err, &storeErr) {
			t.Logf("DuplicateTopic cause: %v", storeErr.Cause())
		}
		t.Fatalf("DuplicateTopic clone: %v", err)
	}
	if len(cloned.Messages) != 4 {
		t.Fatalf("cloned messages = %d, want 4", len(cloned.Messages))
	}
	byContent := make(map[string]*store.MessageRecord, len(cloned.Messages))
	for _, msg := range cloned.Messages {
		if msg.Content != nil {
			byContent[*msg.Content] = msg
		}
	}
	cloneM1 := byContent["hello"].ID
	cloneM2 := byContent["reply"].ID
	cloneM4 := byContent["sibling"].ID

	if got := queryInt(t, `SELECT count(*) FROM messages_files WHERE message_id = $1`, cloneM1); got != 1 {
		t.Fatalf("cloned m1 messages_files count = %d, want 1 (workspace scope only)", got)
	}
	if got := queryString(t, `SELECT file_id || '|' || user_id || '|' || workspace_id FROM messages_files WHERE message_id = $1`, cloneM1); got != "file_ws|alice|ws1" {
		t.Fatalf("cloned m1 messages_files = %q", got)
	}
	if got := queryString(t, `SELECT content || '|' || "from" || '|' || "to" || '|' || user_id || '|' || COALESCE(client_id, '<null>') || '|' || workspace_id FROM message_translates WHERE id = $1`, cloneM2); got != "translated|en|zh|alice|<null>|ws1" {
		t.Fatalf("cloned message_translates = %q", got)
	}
	if got := queryString(t, `SELECT content_md5 || '|' || file_id || '|' || voice || '|' || user_id || '|' || COALESCE(client_id, '<null>') || '|' || workspace_id FROM message_tts WHERE id = $1`, cloneM2); got != "md5|file_ws|v1|alice|<null>|ws1" {
		t.Fatalf("cloned message_tts = %q", got)
	}
	wantQueryID := fmt.Sprintf("%x", md5.Sum([]byte(cloneM2+sourceQueryID)))
	wantQueryID = fmt.Sprintf("%s-%s-%s-%s-%s", wantQueryID[0:8], wantQueryID[8:12], wantQueryID[12:16], wantQueryID[16:20], wantQueryID[20:32])
	if got := queryString(t, `SELECT id::text || '|' || message_id || '|' || rewrite_query || '|' || user_query || '|' || COALESCE(client_id, '<null>') || '|' || user_id || '|' || workspace_id FROM message_queries WHERE message_id = $1`, cloneM2); got != wantQueryID+"|"+cloneM2+"|rewrite|query|<null>|alice|ws1" {
		t.Fatalf("cloned message_queries = %q (want query id %s)", got, wantQueryID)
	}
	if got := queryString(t, `SELECT id || '|' || query_id::text || '|' || user_id || '|' || workspace_id || '|' || similarity::text FROM message_query_chunks WHERE id = $1`, cloneM2); got != cloneM2+"|"+wantQueryID+"|alice|ws1|0.50000" {
		t.Fatalf("cloned message_query_chunks = %q", got)
	}
	if got := queryString(t, `SELECT message_id || '|' || user_id || '|' || workspace_id FROM message_chunks WHERE message_id = $1 AND chunk_id = '00000000-0000-0000-0000-000000000001'`, cloneM2); got != cloneM2+"|alice|ws1" {
		t.Fatalf("cloned message_chunks = %q", got)
	}
	// m1's personal-scope chunk is excluded from the workspace copy.
	if got := queryInt(t, `SELECT count(*) FROM message_chunks WHERE message_id = $1`, cloneM1); got != 0 {
		t.Fatalf("cloned m1 personal chunk leaked into workspace copy: %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_queries WHERE message_id = $1`, cloneM4); got != 1 {
		t.Fatalf("cloned m4 queries = %d, want 1", got)
	}
	// Source rows stay untouched.
	if got := queryInt(t, `SELECT count(*) FROM message_translates WHERE id = 'm2'`); got != 1 {
		t.Fatalf("source translates changed: %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_chunks WHERE message_id = 'm2'`); got != 1 {
		t.Fatalf("source chunks changed: %d", got)
	}

	// Fork at m2 copies m1+m2 only, so m4's query stays behind.
	forked, err := aliceWS.DuplicateTopic(ctx, "tpc_ws", ptr("Fork"), ptr("m2"))
	if err != nil {
		t.Fatalf("DuplicateTopic fork: %v", err)
	}
	if len(forked.Messages) != 2 {
		t.Fatalf("fork messages = %d, want 2", len(forked.Messages))
	}
	forkM2 := forked.Messages[1].ID
	if got := queryInt(t, `SELECT count(*) FROM message_translates WHERE id = $1`, forkM2); got != 1 {
		t.Fatalf("fork translates = %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_query_chunks WHERE id = $1`, forkM2); got != 1 {
		t.Fatalf("fork query chunks = %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_queries WHERE message_id = 'm4'`); got != 1 {
		t.Fatalf("unselected source query changed: %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_queries WHERE message_id = ANY($1::text[])`, []string{forked.Messages[0].ID, forkM2}); got != 1 {
		t.Fatalf("fork queries = %d, want 1 (m2 only)", got)
	}

	// Branch at m3 copies the ancestor chain and its child tables.
	branched, err := aliceWS.BranchAtMessage(ctx, "tpc_ws", "m3", "edited", nil, false, nil)
	if err != nil {
		t.Fatalf("BranchAtMessage: %v", err)
	}
	branchM2 := queryString(t, `SELECT id FROM messages WHERE topic_id = $1 AND content = 'reply'`, branched.Topic.ID)
	if got := queryInt(t, `SELECT count(*) FROM message_translates WHERE id = $1`, branchM2); got != 1 {
		t.Fatalf("branch translates = %d", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM message_chunks WHERE message_id = $1`, branchM2); got != 1 {
		t.Fatalf("branch chunks = %d", got)
	}

	// Personal clone keeps personal child rows and drops workspace-scoped ones.
	alicePersonal := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: fixedClock(t0.Add(2 * time.Hour)),
	})
	personalClone, err := alicePersonal.DuplicateTopic(ctx, "tpc_personal", nil, nil)
	if err != nil {
		t.Fatalf("personal clone: %v", err)
	}
	personalMsgID := personalClone.Messages[0].ID
	if got := queryString(t, `SELECT file_id || '|' || user_id || '|' || COALESCE(workspace_id, '<null>') FROM messages_files WHERE message_id = $1`, personalMsgID); got != "file_personal|alice|<null>" {
		t.Fatalf("personal clone messages_files = %q", got)
	}
	if got := queryString(t, `SELECT content || '|' || user_id FROM message_translates WHERE id = $1`, personalMsgID); got != "p|alice" {
		t.Fatalf("personal clone translate = %q", got)
	}
}
