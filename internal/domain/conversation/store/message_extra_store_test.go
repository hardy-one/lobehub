package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMessageStoreRelationsProjectionAndAddFiles(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertTopicRow(t, topicFixture{ID: "tpc_b", UserID: "bob"})
	insertMessageGroupFixture(t, "mg_a", "tpc_a", "alice", nil)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url, metadata)
		VALUES ('file_a', 'alice', 'image/png', 'a.png', 12, 'https://x/a.png', '{"width":10}'::jsonb)`)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_b', 'bob', 'image/png', 'b.png', 12, 'https://x/b.png')`)
	execSQL(t, `INSERT INTO chunks (id, text, user_id) VALUES
		('00000000-0000-0000-0000-000000000001', 'chunk text', 'alice')`)
	execSQL(t, `INSERT INTO file_chunks (file_id, chunk_id, user_id)
		VALUES ('file_a', '00000000-0000-0000-0000-000000000001', 'alice')`)

	ctx := testContext(t)
	alice := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	bob := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "bob"})
	groupID := "mg_a"
	msg, err := alice.Create(ctx, store.CreateMessageInput{
		Role: "assistant", Content: ptr("hello"), TopicID: ptr("tpc_a"), MessageGroupID: &groupID,
		Metadata: map[string]any{"agentSender": map[string]any{"id": "x"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, type, api_name, arguments, identifier, state, error, user_id, workspace_id, intervention)
		VALUES ($1, 'call_1', 'default', 'api', '{"a":1}', 'ident', '{"k":"v"}'::jsonb, '{"e":1}'::jsonb, 'alice', NULL, '{"status":"pending"}'::jsonb)`, msg.ID)
	execSQL(t, `INSERT INTO message_translates (id, content, "from", "to", user_id) VALUES ($1, 'trans', 'en', 'zh', 'alice')`, msg.ID)
	execSQL(t, `INSERT INTO message_tts (id, content_md5, file_id, voice, user_id) VALUES ($1, 'md5', 'file_a', 'v1', 'alice')`, msg.ID)
	execSQL(t, `INSERT INTO message_queries (id, message_id, rewrite_query, user_query, user_id)
		VALUES ('00000000-0000-0000-0000-000000000010', $1, 'rw', 'uq', 'alice')`, msg.ID)
	execSQL(t, `INSERT INTO message_query_chunks (id, query_id, chunk_id, similarity, user_id)
		VALUES ($1, '00000000-0000-0000-0000-000000000010', '00000000-0000-0000-0000-000000000001', 0.9, 'alice')`, msg.ID)

	files, err := alice.AddFilesToMessage(ctx, msg.ID, []string{"file_a", "file_a", "file_b"})
	if err == nil || !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("foreign file AddFilesToMessage err = %v", err)
	}
	files, err = alice.AddFilesToMessage(ctx, msg.ID, []string{"file_a", "file_a"})
	if err != nil || len(files) != 1 || files[0].FileID != "file_a" {
		t.Fatalf("AddFilesToMessage = %#v, %v", files, err)
	}
	if files2, err := alice.AddFilesToMessage(ctx, msg.ID, []string{"file_a"}); err != nil || len(files2) != 1 {
		t.Fatalf("second AddFilesToMessage = %#v, %v", files2, err)
	}
	if _, err := bob.AddFilesToMessage(ctx, msg.ID, []string{"file_a"}); !errors.Is(err, store.ErrMessageNotFound) {
		t.Fatalf("bob AddFilesToMessage err = %v", err)
	}
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id) VALUES ('file_b', $1, 'alice')`, msg.ID)

	relations, err := alice.Relations(ctx, []string{msg.ID, "missing"})
	if err != nil {
		t.Fatalf("Relations: %v", err)
	}
	rel := relations[msg.ID]
	if rel == nil || rel.Plugin == nil || rel.MessageGroup == nil || rel.Translate == nil || rel.TTS == nil ||
		len(rel.Files) != 2 || len(rel.RagQueries) != 1 || len(rel.RagChunks) != 1 {
		t.Fatalf("relations = %#v", rel)
	}
	if rel.Plugin.ToolCallID == nil || *rel.Plugin.ToolCallID != "call_1" || rel.Plugin.State == nil {
		t.Fatalf("plugin = %#v", rel.Plugin)
	}
	if rel.Files[0].FileID != "file_a" || rel.Files[0].Inaccessible || rel.Files[0].Name == nil || *rel.Files[0].Name != "a.png" {
		t.Fatalf("file_a = %#v", rel.Files[0])
	}
	if rel.Files[1].FileID != "file_b" || !rel.Files[1].Inaccessible || rel.Files[1].Name != nil {
		t.Fatalf("foreign file should be tombstoned: %#v", rel.Files[1])
	}
	if rel.MessageGroup.ID != "mg_a" || rel.RagChunks[0].ID != "00000000-0000-0000-0000-000000000001" ||
		rel.RagChunks[0].MessageID != msg.ID || rel.RagChunks[0].Text == nil || *rel.RagChunks[0].Text != "chunk text" {
		t.Fatalf("group/chunks = %#v / %#v", rel.MessageGroup, rel.RagChunks[0])
	}
	bobRelations, err := bob.Relations(ctx, []string{msg.ID})
	if err != nil || len(bobRelations) != 0 {
		t.Fatalf("bob relations = %#v, %v", bobRelations, err)
	}
}

func TestMessageStorePluginAndToolMutations(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertMessageGroupFixture(t, "mg_a", "tpc_a", "alice", nil)
	ctx := testContext(t)
	fixed := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	alice := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice", Clock: fixedClock(fixed)})
	bob := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "bob", Clock: fixedClock(fixed)})
	parent, err := alice.Create(ctx, store.CreateMessageInput{
		Role: "assistant", Content: ptr("call"), TopicID: ptr("tpc_a"),
		Tools: []any{map[string]any{"id": "call_1", "arguments": `{"a":1}`}},
	})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	tool, err := alice.Create(ctx, store.CreateMessageInput{
		Role: "tool", Content: ptr("result"), TopicID: ptr("tpc_a"), ParentID: &parent.ID,
		Metadata: map[string]any{"keep": "yes"},
	})
	if err != nil {
		t.Fatalf("create tool: %v", err)
	}
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, type, api_name, arguments, identifier, state, user_id)
		VALUES ($1, 'call_1', 'default', 'api', '{}', 'ident', '{"a":1,"keep":true}'::jsonb, 'alice')`, tool.ID)

	plugin, err := alice.UpdateMessagePlugin(ctx, tool.ID, store.MessagePluginUpdate{
		APIName:   store.SetOptional(ptr(strings.Repeat("a", 300))),
		Arguments: store.SetOptional(ptr(`{"a":2}`)),
		State:     store.SetOptional[any](map[string]any{"x": 1.0}),
		Error:     store.SetOptional[any](map[string]any{"e": "bad"}),
	})
	if err != nil || plugin == nil || plugin.APIName == nil || len(*plugin.APIName) != 255 {
		t.Fatalf("UpdateMessagePlugin = %#v, %v", plugin, err)
	}
	if _, err := bob.UpdateMessagePlugin(ctx, tool.ID, store.MessagePluginUpdate{Arguments: store.SetOptional(ptr("{}"))}); !errors.Is(err, store.ErrMessagePluginNotFound) {
		t.Fatalf("bob UpdateMessagePlugin err = %v", err)
	}
	state, err := alice.UpdatePluginState(ctx, tool.ID, map[string]any{"a": 2.0, "b": 3.0})
	if err != nil {
		t.Fatalf("UpdatePluginState: %v", err)
	}
	stateMap := state.State.(map[string]any)
	if stateMap["a"] != 2.0 || stateMap["b"] != 3.0 {
		t.Fatalf("state merge = %#v", stateMap)
	}
	if cleared, err := alice.UpdatePluginError(ctx, tool.ID, nil); err != nil || cleared.Error != nil {
		t.Fatalf("clear plugin error = %#v, %v", cleared, err)
	}
	result, err := alice.UpdateToolMessage(ctx, tool.ID, store.ToolMessageUpdate{Content: ptr("updated"), Metadata: map[string]any{"merged": true}, PluginState: store.Optional[map[string]any]{Set: true, Value: map[string]any{"a": 9.0}}, PluginError: store.Optional[any]{Set: true, Value: map[string]any{"type": "err"}}, HeterogeneousToolState: &store.HeterogeneousToolStateSnapshot{OperationID: "op_1", SnapshotSeq: 2}})
	if err != nil || result == nil || !result.Applied || result.Message.Content == nil || *result.Message.Content != "updated" {
		t.Fatalf("UpdateToolMessage = %#v, %v", result, err)
	}
	if result.Message.Metadata["keep"] != "yes" || result.Message.Metadata["merged"] != true || result.Plugin.State.(map[string]any)["a"] != 9.0 || result.Plugin.State.(map[string]any)["b"] != nil {
		t.Fatalf("tool update = %#v / %#v", result.Message.Metadata, result.Plugin.State)
	}
	stale, err := alice.UpdateToolMessage(ctx, tool.ID, store.ToolMessageUpdate{HeterogeneousToolState: &store.HeterogeneousToolStateSnapshot{OperationID: "op_1", SnapshotSeq: 1}})
	if err != nil || stale.Applied {
		t.Fatalf("stale snapshot = %#v, %v", stale, err)
	}
	parentAfter, pluginAfter, err := alice.UpdateToolArguments(ctx, "call_1", `{"a":3}`)
	if err != nil || parentAfter == nil || pluginAfter == nil || *pluginAfter.Arguments != `{"a":3}` {
		t.Fatalf("UpdateToolArguments = %#v %#v %v", parentAfter, pluginAfter, err)
	}
	tools := parentAfter.Tools.([]any)
	if tools[0].(map[string]any)["arguments"] != `{"a":3}` {
		t.Fatalf("parent tools = %#v", tools)
	}
	if _, _, err := alice.UpdateToolArguments(ctx, "missing", "{}"); !errors.Is(err, store.ErrToolCallNotFound) {
		t.Fatalf("missing tool call err = %v", err)
	}
	group, err := alice.UpdateMessageGroupMetadata(ctx, "mg_a", map[string]any{"expanded": true})
	if err != nil || group == nil || group.Metadata["expanded"] != true {
		t.Fatalf("UpdateMessageGroupMetadata = %#v, %v", group, err)
	}
	if _, err := bob.UpdateMessageGroupMetadata(ctx, "mg_a", map[string]any{"expanded": true}); !errors.Is(err, store.ErrMessageGroupNotFound) {
		t.Fatalf("bob group err = %v", err)
	}
	if _, err := alice.UpdateMessageGroupMetadata(ctx, "mg_missing", map[string]any{}); !errors.Is(err, store.ErrMessageGroupNotFound) {
		t.Fatalf("missing group err = %v", err)
	}
	execSQL(t, `INSERT INTO message_queries (id, message_id, user_id) VALUES ('00000000-0000-0000-0000-000000000099', $1, 'alice')`, tool.ID)
	if deleted, err := alice.DeleteMessageQuery(ctx, "00000000-0000-0000-0000-000000000099"); err != nil || deleted != 1 {
		t.Fatalf("DeleteMessageQuery = %d, %v", deleted, err)
	}
	if _, err := alice.DeleteMessageQuery(ctx, "not-a-uuid"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid query id err = %v", err)
	}
}
