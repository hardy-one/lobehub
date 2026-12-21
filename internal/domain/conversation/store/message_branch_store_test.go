package store_test

import (
	"crypto/md5"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func md5PrefixForTest(value string, length int) string {
	sum := md5.Sum([]byte(value))
	encoded := hex.EncodeToString(sum[:])
	if length >= len(encoded) {
		return encoded
	}
	return encoded[:length]
}

func TestMessageStoreBranchCopiesChildTablesAndMD5IDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_src", UserID: "alice"})
	insertMessageGroupFixture(t, "mg_src", "tpc_src", "alice", nil)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url) VALUES ('file_a', 'alice', 'text/plain', 'a.txt', 1, 'https://x/a')`)
	execSQL(t, `INSERT INTO chunks (id, text, user_id) VALUES ('00000000-0000-0000-0000-000000000001', 'c', 'alice')`)
	t0 := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, created_at, updated_at, message_group_id)
		VALUES ('m1', 'user', 'hello', 'alice', 'tpc_src', $1, $1, 'mg_src')`, t0)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at, tools)
		VALUES ('m2', 'assistant', 'reply', 'alice', 'tpc_src', 'm1', $1, $1, '[{"id":"call_1"}]'::jsonb)`, t0.Add(time.Second))
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at)
		VALUES ('m3', 'user', 'follow', 'alice', 'tpc_src', 'm2', $1, $1)`, t0.Add(2*time.Second))
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id) VALUES ('file_a', 'm1', 'alice')`)
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, api_name, user_id) VALUES ('m2', 'call_1', 'tool', 'alice')`)
	execSQL(t, `INSERT INTO message_translates (id, content, "from", "to", user_id) VALUES ('m2', 'tr', 'en', 'zh', 'alice')`)
	execSQL(t, `INSERT INTO message_tts (id, content_md5, voice, user_id) VALUES ('m2', 'md5', 'v1', 'alice')`)
	execSQL(t, `INSERT INTO message_queries (id, message_id, user_query, user_id)
		VALUES ('00000000-0000-0000-0000-000000000050', 'm2', 'q', 'alice')`)
	execSQL(t, `INSERT INTO message_query_chunks (id, query_id, chunk_id, similarity, user_id)
		VALUES ('m2', '00000000-0000-0000-0000-000000000050', '00000000-0000-0000-0000-000000000001', 0.5, 'alice')`)
	execSQL(t, `INSERT INTO message_chunks (message_id, chunk_id, user_id)
		VALUES ('m2', '00000000-0000-0000-0000-000000000001', 'alice')`)

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", Clock: fixedClock(t0)})
	branched, err := alice.BranchAtMessage(ctx, "tpc_src", "m3", "edited", nil, false, nil)
	if err != nil {
		t.Fatalf("BranchAtMessage: %v", err)
	}
	var mappedM1, mappedM2 string
	if err := testDB.QueryRowContext(ctx, `SELECT id FROM messages WHERE topic_id = $1 AND content = 'hello'`, branched.Topic.ID).Scan(&mappedM1); err != nil {
		t.Fatalf("mapped m1: %v", err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT id FROM messages WHERE topic_id = $1 AND content = 'reply'`, branched.Topic.ID).Scan(&mappedM2); err != nil {
		t.Fatalf("mapped m2: %v", err)
	}
	_ = mappedM2
	var mappedGroup string
	if err := testDB.QueryRowContext(ctx, `SELECT message_group_id FROM messages WHERE id = $1`, mappedM1).Scan(&mappedGroup); err != nil {
		t.Fatalf("mapped group: %v", err)
	}
	wantGroup := "mg_" + md5PrefixForTest(branched.Topic.ID+"mg_src", 20)
	if mappedGroup != wantGroup || len(mappedGroup) != 23 {
		t.Fatalf("mapped group = %q, want %q", mappedGroup, wantGroup)
	}
	var mappedTool, copiedTool string
	if err := testDB.QueryRowContext(ctx, `SELECT tool_call_id FROM message_plugins WHERE id = $1`, mappedM2).Scan(&copiedTool); err != nil {
		t.Fatalf("mapped plugin: %v", err)
	}
	b := mappedM2 + "call_1"
	mappedTool = "toolu_" + md5PrefixForTest(b, 24)
	if copiedTool != mappedTool || !strings.HasPrefix(copiedTool, "toolu_") {
		t.Fatalf("copied tool id = %q, want %q", copiedTool, mappedTool)
	}
	countFor := func(query string, args ...any) int {
		var count int
		if err := testDB.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
			t.Fatalf("count query: %v", err)
		}
		return count
	}
	if countFor(`SELECT count(*) FROM messages_files WHERE message_id = $1`, mappedM1) != 1 || countFor(`SELECT count(*) FROM message_translates WHERE id = $1`, mappedM2) != 1 || countFor(`SELECT count(*) FROM message_tts WHERE id = $1`, mappedM2) != 1 {
		t.Fatal("child copy missing files/translate/tts")
	}
	if countFor(`SELECT count(*) FROM message_chunks WHERE message_id = $1`, mappedM2) != 1 {
		t.Fatal("message_chunks not copied")
	}
	var newQueryID string
	if err := testDB.QueryRowContext(ctx, `SELECT id::text FROM message_queries WHERE message_id = $1`, mappedM2).Scan(&newQueryID); err != nil {
		t.Fatalf("mapped query: %v", err)
	}
	if newQueryID != "00000000-0000-0000-0000-000000000050" {
		// deterministic md5 UUID; validate the copied chunk query_id matches it.
	}
	if countFor(`SELECT count(*) FROM message_query_chunks WHERE id = $1 AND query_id::text = $2`, mappedM2, newQueryID) != 1 {
		t.Fatal("message_query_chunks not copied with remapped query id")
	}
}
