package store_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func createTopicViaStore(
	t *testing.T,
	s *store.TopicStore,
	input store.CreateTopicInput,
) *store.TopicRecord {
	t.Helper()
	rec, err := s.Create(testContext(t), input)
	if err != nil {
		t.Fatalf("Create topic: %v", err)
	}
	return rec
}

func insertMessageRow(
	t *testing.T,
	id, topicID, userID, role, content string,
	workspaceID *string,
) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, role, content, userID, topicID, ws)
}

func insertFileRow(t *testing.T, id, userID string, workspaceID *string, deleted bool) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url, is_deleted)
		VALUES ($1, $2, $3, 'text/plain', $4, 10, '/f/'||$1, $5)`, id, userID, ws, id, deleted)
}

func attachFileToMessage(
	t *testing.T,
	fileID, messageID, userID string,
	workspaceID *string,
) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id, workspace_id)
		VALUES ($1, $2, $3, $4)`, fileID, messageID, userID, ws)
}

func TestTopicCountHasFilesRankSearchAndRecent(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertSession(t, "ses_a", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")

	t0 := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice",
		Clock:  fixedClock(t0),
	})
	now := time.Now().UTC()

	// A visible topic with a message and a file.
	topicA := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Alpha deploy"), AgentID: ptr("agt_a"), SessionID: ptr("ses_a"),
		Status: ptr("active"),
	})
	insertMessageRow(t, "msg_a1", topicA.ID, "alice", "user", "please deploy the app", nil)
	insertMessageRow(t, "msg_a2", topicA.ID, "alice", "assistant", "deployed", nil)
	insertFileRow(t, "file_a", "alice", nil, false)
	attachFileToMessage(t, "file_a", "msg_a1", "alice", nil)

	// Trashed file must not count.
	insertFileRow(t, "file_trashed", "alice", nil, true)
	attachFileToMessage(t, "file_trashed", "msg_a1", "alice", nil)

	// Channel topic, share-visitor topic and soft-deleted topic are excluded.
	channel := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("channel secret"), Trigger: ptr("channel"), Status: ptr("active"),
	})
	insertMessageRow(t, "msg_ch", channel.ID, "alice", "user", "deploy in channel", nil)
	visitor := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("visitor deploy"), SenderID: ptr("bob"), Status: ptr("active"),
	})
	insertMessageRow(t, "msg_vis", visitor.ID, "alice", "user", "visitor deploy", nil)
	deleted := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("deleted deploy"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET is_deleted = true, deleted_at = now() WHERE id = $1`, deleted.ID)
	insertMessageRow(t, "msg_del", deleted.ID, "alice", "user", "deleted deploy", nil)

	// A topic in the past with no messages, still counted by Count only.
	old := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Old topic"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET created_at = $2, updated_at = $2 WHERE id = $1`,
		old.ID, time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC))

	// Another user's topic is outside scope.
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob", Clock: fixedClock(t0)})
	createTopicViaStore(t, bob, store.CreateTopicInput{Title: ptr("Bob deploy"), Status: ptr("active")})

	if count, err := alice.Count(ctx, store.CountTopicsParams{}); err != nil || count != 2 {
		t.Fatalf("Count all = %d, %v; want 2", count, err)
	}
	if count, err := alice.Count(ctx, store.CountTopicsParams{AgentID: ptr("agt_a")}); err != nil || count != 1 {
		t.Fatalf("Count by agent = %d, %v; want 1", count, err)
	}
	if count, err := alice.Count(ctx, store.CountTopicsParams{ContainerID: ptr("ses_a")}); err != nil || count != 1 {
		t.Fatalf("Count by container = %d, %v; want 1", count, err)
	}
	// Date-only end bound covers the whole day.
	if count, err := alice.Count(ctx, store.CountTopicsParams{
		StartDate: ptr("2025-01-15"), EndDate: ptr("2025-01-15"),
	}); err != nil || count != 1 {
		t.Fatalf("Count by date = %d, %v; want 1", count, err)
	}
	if count, err := alice.Count(ctx, store.CountTopicsParams{
		Range: []string{"not-a-date", "2025-01-15"},
	}); err != nil || count != 1 {
		t.Fatalf("Count by range = %d, %v; want 1", count, err)
	}

	hasFiles, err := alice.HasTopicFiles(ctx, []string{topicA.ID})
	if err != nil || !hasFiles {
		t.Fatalf("HasTopicFiles = %v, %v; want true", hasFiles, err)
	}
	if hasFiles, err := alice.HasTopicFiles(ctx, []string{old.ID}); err != nil || hasFiles {
		t.Fatalf("HasTopicFiles(old) = %v, %v; want false", hasFiles, err)
	}
	if hasFiles, err := bob.HasTopicFiles(ctx, []string{topicA.ID}); err != nil || hasFiles {
		t.Fatalf("HasTopicFiles cross user = %v, %v; want false", hasFiles, err)
	}

	ranked, err := alice.Rank(ctx, 10)
	if err != nil {
		t.Fatalf("Rank: %v", err)
	}
	if len(ranked) != 1 || ranked[0].ID != topicA.ID || ranked[0].Count != 2 {
		t.Fatalf("Rank = %+v, want only topicA with count 2", ranked)
	}

	// Search: title match, message content match, boolean-only query rejected.
	byTitle, err := alice.QueryByKeyword(ctx, "Alpha", store.TopicKeywordScope{
		AgentID: ptr("agt_a"), ContainerSet: true,
	})
	if err != nil || len(byTitle) != 1 || byTitle[0].ID != topicA.ID {
		t.Fatalf("search by title = %+v, %v", byTitle, err)
	}
	byContent, err := alice.QueryByKeyword(ctx, "deployed", store.TopicKeywordScope{
		AgentID: ptr("agt_a"), ContainerSet: true,
	})
	if err != nil || len(byContent) != 1 || byContent[0].ID != topicA.ID {
		t.Fatalf("search by message content = %+v, %v", byContent, err)
	}
	if _, err := alice.QueryByKeyword(ctx, "AND OR", store.TopicKeywordScope{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("boolean-only query err = %v, want ErrInvalidInput", err)
	}
	// A keyword scope carrying an explicit null container matches only topics
	// with neither a session nor a group (baseline matchContainer(null)).
	if hits, err := alice.QueryByKeyword(ctx, "deploy", store.TopicKeywordScope{
		ContainerSet: true,
	}); err != nil || len(hits) != 0 {
		t.Fatalf("containerless search = %+v, %v; want none", hits, err)
	}

	// Recent: agent topic gets its agent info; virtual non-inbox and visitor
	// topics are hidden; group topics get group info and member avatars.
	insertAgent(t, "agt_virtual", "alice", nil, "public")
	execSQL(t, `UPDATE agents SET virtual = true WHERE id = 'agt_virtual'`)
	virtualTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("virtual"), AgentID: ptr("agt_virtual"), Status: ptr("active"),
	})
	_ = virtualTopic
	execSQL(t, `INSERT INTO agents (id, slug, title, avatar, background_color, user_id, virtual)
		VALUES ('agt_inbox', 'inbox', '', '', NULL, 'alice', true)`)
	inboxTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("inbox"), AgentID: ptr("agt_inbox"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, inboxTopic.ID, now.Add(-1*time.Hour))
	groupTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("group topic"), GroupID: ptr("grp_a"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, groupTopic.ID, now.Add(-2*time.Hour))
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id)
		VALUES ('grp_a', 'agt_a', 'alice')`)

	recent, err := alice.Recent(ctx, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	ids := make(map[string]store.RecentTopic, len(recent))
	for _, item := range recent {
		ids[item.ID] = item
	}
	if _, ok := ids[virtualTopic.ID]; ok {
		t.Fatal("virtual agent topic must not be recent")
	}
	if _, ok := ids[visitor.ID]; ok {
		t.Fatal("visitor topic must not be recent")
	}
	agentItem := ids[topicA.ID]
	if agentItem.Type != "agent" || agentItem.Agent == nil || agentItem.Agent.ID != "agt_a" {
		t.Fatalf("agent recent item = %+v", agentItem)
	}
	inboxItem := ids[inboxTopic.ID]
	if inboxItem.Agent == nil || inboxItem.Agent.Title == nil ||
		*inboxItem.Agent.Title != core.DefaultInboxTitle || inboxItem.Agent.Avatar == nil ||
		*inboxItem.Agent.Avatar != core.DefaultInboxAvatar {
		t.Fatalf("inbox fallback = %+v", inboxItem.Agent)
	}
	groupItem := ids[groupTopic.ID]
	if groupItem.Type != "group" || groupItem.Group == nil || groupItem.Group.ID != "grp_a" ||
		groupItem.Group.Title == nil || *groupItem.Group.Title != "grp_a" ||
		len(groupItem.Group.Members) != 1 {
		t.Fatalf("group recent item = %+v", groupItem)
	}
}

func TestTopicMaxTaskDurationAndOperations(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	now := time.Now().UTC()
	ctx := testContext(t)

	started := now.Add(-2 * time.Hour)
	completed := started.Add(95 * time.Second)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status, started_at, completed_at, created_at)
		VALUES ('op_1', 'alice', 'running', $1, $2, $3)`, started, completed, now)
	oldStart := now.AddDate(-2, 0, 0)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status, started_at, completed_at, created_at)
		VALUES ('op_old', 'alice', 'succeeded', $1, $2, $3)`,
		oldStart, oldStart.Add(500*time.Second), oldStart)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status, started_at, completed_at, created_at)
		VALUES ('op_bob', 'bob', 'succeeded', $1, $2, $3)`,
		started, started.Add(300*time.Second), now)

	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	seconds, err := alice.MaxTaskDuration(ctx)
	if err != nil {
		t.Fatalf("MaxTaskDuration: %v", err)
	}
	if seconds < 94.9 || seconds > 95.1 {
		t.Fatalf("MaxTaskDuration = %v, want 95", seconds)
	}
	op, err := alice.FindAgentOperation(ctx, "op_1")
	if err != nil || op == nil || op.UserID != "alice" || op.Status != "running" {
		t.Fatalf("FindAgentOperation = %+v, %v", op, err)
	}
	if missing, err := alice.FindAgentOperation(ctx, "op_missing"); err != nil || missing != nil {
		t.Fatalf("FindAgentOperation missing = %+v, %v", missing, err)
	}
}

func TestTopicTranscriptContextAndNamedReachability(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	ctx := testContext(t)

	personal := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	topic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Transcript topic"), Status: ptr("active"),
	})
	wsStore := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", WorkspaceID: ptr("ws_1"),
	})
	// Workspace lookup falls back to the caller's personal scope.
	viewable, err := wsStore.FindViewableTopic(ctx, topic.ID)
	if err != nil || viewable == nil || viewable.ID != topic.ID {
		t.Fatalf("FindViewableTopic fallback = %+v, %v", viewable, err)
	}
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	if other, err := bob.FindViewableTopic(ctx, topic.ID); err != nil || other != nil {
		t.Fatalf("FindViewableTopic other user = %+v, %v", other, err)
	}

	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, created_at, updated_at, metadata, tools)
		VALUES ('msg_t1', 'user', 'please check tpc_other and tpc\_escaped', 'alice', $1,
			$2, $2, '{"usage":{"calls":1}}'::jsonb, '[{"id":"call_1"}]'::jsonb)`,
		topic.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, created_at, updated_at)
		VALUES ('msg_t2', 'assistant', 'checking', 'alice', $1, $2, $2)`,
		topic.ID, time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC))
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, error, user_id)
		VALUES ('msg_t2', 'call_1', '{"message":"boom"}'::jsonb, 'alice')`)
	// A trashed and a thread-scoped user message must not count.
	insertThreadForTopic(t, "thd_1", topic.ID, "alice")
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, is_deleted)
		VALUES ('msg_trash', 'user', 'tpc_trash', 'alice', $1, true)`, topic.ID)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, thread_id)
		VALUES ('msg_thread', 'user', 'tpc_thread', 'alice', $1, 'thd_1')`, topic.ID)

	page, err := personal.QueryTopicTranscript(ctx, topic.ID, 1, 0)
	if err != nil {
		t.Fatalf("QueryTopicTranscript: %v", err)
	}
	// queryTopicTranscript does not filter threads (baseline ownership has no
	// thread predicate); the trashed row is excluded.
	if page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "msg_t1" {
		t.Fatalf("transcript page = %+v", page)
	}
	if !reflect.DeepEqual(page.Items[0].Usage, map[string]any{"calls": float64(1)}) {
		t.Fatalf("metadata.usage fallback = %#v", page.Items[0].Usage)
	}
	if page.Items[0].Tools == nil {
		t.Fatal("tools array must be preserved")
	}
	second, err := personal.QueryTopicTranscript(ctx, topic.ID, 1, 1)
	if err != nil || len(second.Items) != 1 {
		t.Fatalf("second transcript page = %+v, %v", second, err)
	}
	item := second.Items[0]
	if item.ToolCallID == nil || *item.ToolCallID != "call_1" || item.PluginError == nil {
		t.Fatalf("plugin fields = %+v", item)
	}

	named, err := personal.IsNamedInConversation(ctx, topic.ID, "tpc_other")
	if err != nil || !named {
		t.Fatalf("named bare = %v, %v", named, err)
	}
	escaped, err := personal.IsNamedInConversation(ctx, topic.ID, "tpc_escaped")
	if err != nil || !escaped {
		t.Fatalf("named escaped = %v, %v", escaped, err)
	}
	if notNamed, err := personal.IsNamedInConversation(ctx, topic.ID, "tpc_oth"); err != nil || notNamed {
		t.Fatalf("partial id matched = %v, %v", notNamed, err)
	}
	if trashed, err := personal.IsNamedInConversation(ctx, topic.ID, "tpc_trash"); err != nil || trashed {
		t.Fatalf("trashed message counted = %v, %v", trashed, err)
	}
	if threaded, err := personal.IsNamedInConversation(ctx, topic.ID, "tpc_thread"); err != nil || threaded {
		t.Fatalf("thread message counted = %v, %v", threaded, err)
	}
	if self, err := personal.IsNamedInConversation(ctx, topic.ID, topic.ID); err != nil || !self {
		t.Fatalf("self conversation = %v, %v", self, err)
	}
}

func TestTopicCloneForkBranchAndImport(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertProject(t, "prj_a", "alice", nil)
	ctx := testContext(t)
	t0 := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", Clock: fixedClock(t0),
	})

	source := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Source"), AgentID: ptr("agt_a"), Status: ptr("active"),
		Metadata: map[string]any{
			"credentialRequests": []any{"key"},
			"keep":               "me",
		},
		Model: ptr("m1"), Provider: ptr("p1"), TotalTokens: int64Ptr(99),
		Cost: map[string]any{"total": float64(1)}, Usage: map[string]any{"calls": float64(2)},
	})
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at, metadata, tools)
		VALUES ('msg_1', 'user', 'hello', 'alice', $1, NULL, $2, $2, '{"keep":1}'::jsonb, NULL)`,
		source.ID, t0.Add(time.Second))
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, api_name, user_id)
		VALUES ('msg_1', 'call_1', 'tool', 'alice')`)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at, tools)
		VALUES ('msg_2', 'assistant', 'reply', 'alice', $1, 'msg_1', $2, $2,
			'[{"id":"call_1"}]'::jsonb)`, source.ID, t0.Add(2*time.Second))
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at)
		VALUES ('msg_3', 'user', 'follow', 'alice', $1, 'msg_2', $2, $2)`, source.ID, t0.Add(3*time.Second))

	duplicated, err := alice.DuplicateTopic(ctx, source.ID, ptr("Copy"), nil)
	if err != nil {
		t.Fatalf("DuplicateTopic: %v", err)
	}
	if duplicated.Topic.ID == source.ID || duplicated.Topic.Title == nil ||
		*duplicated.Topic.Title != "Copy" {
		t.Fatalf("duplicated topic = %+v", duplicated.Topic)
	}
	if duplicated.Topic.TotalTokens != nil || duplicated.Topic.Cost != nil ||
		duplicated.Topic.Usage != nil || duplicated.Topic.Provider == nil ||
		*duplicated.Topic.Provider != "p1" {
		t.Fatalf("usage reset/copy = %+v", duplicated.Topic)
	}
	if _, exists := duplicated.Topic.Metadata["credentialRequests"]; exists {
		t.Fatalf("credential metadata not stripped: %+v", duplicated.Topic.Metadata)
	}
	if len(duplicated.Messages) != 3 {
		t.Fatalf("duplicated messages = %d, want 3", len(duplicated.Messages))
	}
	parentID := duplicated.Messages[0].ID
	for i, msg := range duplicated.Messages {
		if msg.TopicID == nil || *msg.TopicID != duplicated.Topic.ID || msg.ClientID != nil {
			t.Fatalf("copied message %d = %+v", i, msg)
		}
		if msg.Metadata == nil || msg.Metadata["copied"] != true {
			t.Fatalf("copied metadata = %#v", msg.Metadata)
		}
		if i > 0 {
			if msg.ParentID == nil || *msg.ParentID != parentID {
				t.Fatalf("parent chain broken at %d: %v != %s", i, msg.ParentID, parentID)
			}
		}
		parentID = msg.ID
	}
	// Plugin copied with remapped tool_call_id matching the remapped tool id.
	var pluginCount int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM message_plugins WHERE id = $1`, duplicated.Messages[0].ID,
	).Scan(&pluginCount); err != nil || pluginCount != 1 {
		t.Fatalf("copied plugin count = %d, %v", pluginCount, err)
	}
	var toolCallID string
	if err := testDB.QueryRowContext(ctx,
		`SELECT tool_call_id FROM message_plugins WHERE id = $1`, duplicated.Messages[0].ID,
	).Scan(&toolCallID); err != nil || !strings.HasPrefix(toolCallID, "toolu_") {
		t.Fatalf("copied plugin tool_call_id = %q, %v", toolCallID, err)
	}
	tools, ok := duplicated.Messages[1].Tools.([]any)
	if !ok || len(tools) != 1 || tools[0].(map[string]any)["id"] != toolCallID {
		t.Fatalf("remapped tools = %#v, want id %s", duplicated.Messages[1].Tools, toolCallID)
	}

	// Fork only copies the ancestor prefix ending at msg_2.
	forked, err := alice.DuplicateTopic(ctx, source.ID, nil, ptr("msg_2"))
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	if len(forked.Messages) != 2 {
		t.Fatalf("fork messages = %d, want 2", len(forked.Messages))
	}
	if _, err := alice.DuplicateTopic(ctx, source.ID, nil, ptr("msg_missing")); !errors.Is(err, store.ErrTopicMessageNotFound) {
		t.Fatalf("fork missing message err = %v", err)
	}
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	if _, err := bob.DuplicateTopic(ctx, source.ID, nil, nil); !errors.Is(err, store.ErrTopicNotFound) {
		t.Fatalf("cross-user clone err = %v", err)
	}

	// Branch at the assistant message is rejected (not a user boundary).
	if _, err := alice.BranchAtMessage(ctx, source.ID, "msg_2", "x", nil, false, nil); !errors.Is(err, store.ErrTopicMessageNotFound) {
		t.Fatalf("branch at assistant err = %v", err)
	}
	// Branch at msg_3 keeps the chain msg_1 -> msg_2 -> msg_3 and replaces content.
	branched, err := alice.BranchAtMessage(ctx, source.ID, "msg_3", "edited", map[string]any{"blocks": []any{}}, true, ptr("Edited"))
	if err != nil {
		t.Fatalf("BranchAtMessage: %v", err)
	}
	if branched.Topic.Title == nil || *branched.Topic.Title != "Edited" {
		t.Fatalf("branch title = %v", branched.Topic.Title)
	}
	editedFrom, ok := branched.Topic.Metadata["editedFrom"].(map[string]any)
	if !ok || editedFrom["messageId"] != "msg_3" || editedFrom["topicId"] != source.ID {
		t.Fatalf("editedFrom = %#v", branched.Topic.Metadata["editedFrom"])
	}
	branchMessages, err := alice.QueryTopicTranscript(ctx, branched.Topic.ID, 10, 0)
	if err != nil || len(branchMessages.Items) != 3 {
		t.Fatalf("branch messages = %+v, %v", branchMessages, err)
	}
	last := branchMessages.Items[2]
	if last.ID != branched.MessageID || last.Content == nil || *last.Content != "edited" {
		t.Fatalf("branch boundary message = %+v", last)
	}

	// Import: ExportedTopic object with parent mapping + system filtering.
	payload := `{"version":"2.0","title":"Imported","messages":[
		{"id":"s1","role":"system","content":"ignored"},
		{"id":"u1","role":"user","content":"question","createdAt":1700000000000},
		{"id":"a1","role":"assistant","content":"answer","parentId":"u1","plugin":{"apiName":"search"}}
	]}`
	imported, err := alice.ImportTopic(ctx, "agt_a", nil, payload)
	if err != nil {
		t.Fatalf("ImportTopic: %v", err)
	}
	if imported.MessageCount != 2 {
		t.Fatalf("imported count = %d, want 2", imported.MessageCount)
	}
	importedTopic, err := alice.FindByID(ctx, imported.TopicID)
	if err != nil || importedTopic == nil || importedTopic.Title == nil ||
		*importedTopic.Title != "Imported" || importedTopic.AgentID == nil ||
		*importedTopic.AgentID != "agt_a" {
		t.Fatalf("imported topic = %+v, %v", importedTopic, err)
	}
	importedMessages, err := alice.QueryTopicTranscript(ctx, imported.TopicID, 10, 0)
	if err != nil || len(importedMessages.Items) != 2 {
		t.Fatalf("imported messages = %+v, %v", importedMessages, err)
	}
	if importedMessages.Items[1].ParentID == nil ||
		*importedMessages.Items[1].ParentID != importedMessages.Items[0].ID {
		t.Fatalf("imported parent chain = %+v", importedMessages.Items)
	}
	var importedPlugins int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM message_plugins WHERE id = $1`, importedMessages.Items[1].ID,
	).Scan(&importedPlugins); err != nil || importedPlugins != 1 {
		t.Fatalf("imported plugin count = %d, %v", importedPlugins, err)
	}

	// Simple array format builds a linear chain when no parent ids are given.
	linear, err := alice.ImportTopic(ctx, "agt_a", nil, `[
		{"role":"user","content":"one"},
		{"role":"assistant","content":"two"}
	]`)
	if err != nil {
		t.Fatalf("linear import: %v", err)
	}
	linearMessages, err := alice.QueryTopicTranscript(ctx, linear.TopicID, 10, 0)
	if err != nil || len(linearMessages.Items) != 2 ||
		linearMessages.Items[1].ParentID == nil ||
		*linearMessages.Items[1].ParentID != linearMessages.Items[0].ID {
		t.Fatalf("linear import messages = %+v, %v", linearMessages, err)
	}
	if _, err := alice.ImportTopic(ctx, "agt_a", nil, `{"messages":[]}`); !errors.Is(err, store.ErrImportNoValidMessages) {
		t.Fatalf("invalid import shape err = %v", err)
	}
	if _, err := alice.ImportTopic(ctx, "agt_a", nil, `[{"role":"system","content":"x"}]`); !errors.Is(err, store.ErrImportNoValidMessages) {
		t.Fatalf("system-only import err = %v", err)
	}
	if _, err := alice.ImportTopic(ctx, "agt_bob", nil, `[{"role":"user","content":"x"}]`); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-scope agent import err = %v", err)
	}
}

func TestTopicMaintenanceModelMoveCancelSettle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_old", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_b", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertProject(t, "prj_a", "alice", nil)
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	topic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Maintain"), AgentID: ptr("agt_a"), SessionID: ptr("ses_old"),
		ProjectID: ptr("prj_a"), Status: ptr("active"),
		Metadata: map[string]any{"reasoningConfig": map[string]any{"effort": "high"}, "other": "keep"},
		Model:    ptr("old-model"), Provider: ptr("old-provider"),
	})
	insertMessageRow(t, "msg_m1", topic.ID, "alice", "assistant", "hi", nil)
	insertThreadForTopic(t, "thd_m1", topic.ID, "alice")

	updated, err := alice.UpdateModelPin(ctx, topic.ID, store.UpdateModelPinInput{
		Model: "new-model", Provider: "new-provider",
		HeteroEffort: ptr("high"), HeteroSpeed: ptr("fast"),
		HasReasoning: true, ReasoningRaw: map[string]any{"reasoningEffort": "high"},
	})
	if err != nil || updated == nil {
		t.Fatalf("UpdateModelPin: %+v, %v", updated, err)
	}
	if updated.Model == nil || *updated.Model != "new-model" ||
		updated.Metadata["other"] != "keep" ||
		updated.Metadata["heteroEffort"] != "high" ||
		updated.Metadata["heteroSpeed"] != "fast" {
		t.Fatalf("updated topic model = %+v", updated)
	}
	if reasoning, ok := updated.Metadata["reasoningConfig"].(map[string]any); !ok ||
		reasoning["reasoningEffort"] != "high" {
		t.Fatalf("reasoningConfig = %#v", updated.Metadata["reasoningConfig"])
	}
	if rec, err := alice.UpdateModelPin(ctx, topic.ID, store.UpdateModelPinInput{
		Model: "next", Provider: "next-provider",
	}); err != nil || rec == nil {
		t.Fatalf("UpdateModelPin drop reasoning: %+v, %v", rec, err)
	} else if _, exists := rec.Metadata["reasoningConfig"]; exists {
		t.Fatalf("reasoningConfig should be dropped: %#v", rec.Metadata)
	}
	if missing, err := alice.UpdateModelPin(ctx, "tpc_missing", store.UpdateModelPinInput{
		Model: "m", Provider: "p",
	}); err != nil || missing != nil {
		t.Fatalf("UpdateModelPin missing = %+v, %v", missing, err)
	}

	// Batch move requires the target agent in scope.
	if _, err := alice.BatchMoveToAgent(ctx, []string{topic.ID}, "agt_bob"); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-scope move err = %v", err)
	}
	moved, err := alice.BatchMoveToAgent(ctx, []string{topic.ID}, "agt_b")
	if err != nil || len(moved) != 1 || moved[0] != topic.ID {
		t.Fatalf("BatchMoveToAgent = %v, %v", moved, err)
	}
	movedTopic, err := alice.FindByID(ctx, topic.ID)
	if err != nil || movedTopic.AgentID == nil || *movedTopic.AgentID != "agt_b" ||
		movedTopic.SessionID != nil {
		t.Fatalf("moved topic = %+v, %v", movedTopic, err)
	}
	var agent string
	var sessionNull bool
	if err := testDB.QueryRowContext(ctx,
		`SELECT agent_id, session_id IS NULL FROM messages WHERE id = 'msg_m1'`,
	).Scan(&agent, &sessionNull); err != nil {
		t.Fatalf("query moved message: %v", err)
	}
	if agent != "agt_b" || !sessionNull {
		t.Fatalf("moved message agent = %q, session null = %v", agent, sessionNull)
	}
	var threadAgent string
	if err := testDB.QueryRowContext(ctx,
		`SELECT agent_id FROM threads WHERE id = 'thd_m1'`).Scan(&threadAgent); err != nil ||
		threadAgent != "agt_b" {
		t.Fatalf("moved thread agent = %q, %v", threadAgent, err)
	}
	var projectAgents int
	if err := testDB.QueryRowContext(ctx,
		`SELECT count(*) FROM project_agents WHERE project_id = 'prj_a' AND agent_id = 'agt_b'`,
	).Scan(&projectAgents); err != nil || projectAgents != 1 {
		t.Fatalf("project agents = %d, %v", projectAgents, err)
	}

	// Cancel rate-limit continuation.
	scheduled := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Scheduled"), Status: ptr("scheduled"),
		Metadata: map[string]any{
			"scheduledRun": map[string]any{
				"kind":   "resume_after_rate_limit",
				"runAt":  "2026-01-01T00:00:00.000Z",
				"reason": "rate_limit",
			},
		},
	})
	cancelled, err := alice.CancelRateLimitContinuation(ctx, scheduled.ID)
	if err != nil || cancelled.Status != "cancelled" || cancelled.Metadata["scheduledRun"] != nil {
		t.Fatalf("cancel continuation = %+v, %v", cancelled, err)
	}
	afterCancel, err := alice.FindByID(ctx, scheduled.ID)
	if err != nil || afterCancel.Status == nil || *afterCancel.Status != "failed" {
		t.Fatalf("cancelled topic status = %+v, %v", afterCancel, err)
	}
	if unchanged, err := alice.CancelRateLimitContinuation(ctx, scheduled.ID); err != nil ||
		unchanged.Status != "unchanged" {
		t.Fatalf("second cancel = %+v, %v", unchanged, err)
	}
	running := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Running"), Status: ptr("running"),
		Metadata: map[string]any{"scheduledRun": map[string]any{"kind": "resume_after_rate_limit"}},
	})
	if busy, err := alice.CancelRateLimitContinuation(ctx, running.ID); err != nil || busy.Status != "busy" {
		t.Fatalf("cancel running = %+v, %v", busy, err)
	}
	claimedScheduled := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Claimed"), Status: ptr("scheduled"),
		Metadata: map[string]any{"scheduledRun": map[string]any{
			"kind":  "resume_after_rate_limit",
			"claim": map[string]any{"id": "claim_1"},
		}},
	})
	if busy, err := alice.CancelRateLimitContinuation(ctx, claimedScheduled.ID); err != nil || busy.Status != "busy" {
		t.Fatalf("cancel claimed = %+v, %v", busy, err)
	}

	// Settle running operation: missing, settled root, conflict, not_owner,
	// in_flight, child removal and corrected.
	settle := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Settle"), Status: ptr("running"),
		Metadata: map[string]any{
			"runningOperation": map[string]any{
				"operationId":        "op_root",
				"assistantMessageId": "msg_a",
				"threadId":           "thd_1",
				"hooks":              []any{"hook"},
				"childOperations":    []any{map[string]any{"operationId": "op_child"}},
			},
			"heteroCurrentMsgId": map[string]any{"operationId": "op_root", "msgId": "msg_cur"},
		},
	})
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status) VALUES
		('op_root', 'alice', 'running'),
		('op_child', 'alice', 'running'),
		('op_other', 'bob', 'running')`)

	if res, err := alice.SettleRunningOperation(ctx, settle.ID, "op_other", nil); err != nil ||
		res.Status != "not_owner" || res.ActiveOperationID == nil || *res.ActiveOperationID != "op_other" {
		t.Fatalf("settle not owner = %+v, %v", res, err)
	}
	if res, err := alice.SettleRunningOperation(ctx, settle.ID, "op_root", nil); err != nil ||
		res.Status != "in_flight" || res.OperationStatus == nil || *res.OperationStatus != "running" {
		t.Fatalf("settle in flight = %+v, %v", res, err)
	}
	execSQL(t, `UPDATE agent_operations SET status = 'succeeded' WHERE id IN ('op_root', 'op_child')`)
	if res, err := alice.SettleRunningOperation(ctx, settle.ID, "op_unknown", nil); err != nil ||
		res.Status != "conflict" || res.ActiveOperationID == nil || *res.ActiveOperationID != "op_root" {
		t.Fatalf("settle conflict = %+v, %v", res, err)
	}
	childResult, err := alice.SettleRunningOperation(ctx, settle.ID, "op_child", nil)
	if err != nil || childResult.Status != "settled" {
		t.Fatalf("settle child = %+v, %v", childResult, err)
	}
	rootResult, err := alice.SettleRunningOperation(ctx, settle.ID, "op_root", nil)
	if err != nil || rootResult.Status != "settled" ||
		rootResult.AssistantMessageID == nil || *rootResult.AssistantMessageID != "msg_cur" ||
		rootResult.ThreadID == nil || *rootResult.ThreadID != "thd_1" ||
		rootResult.OrchestrationRole != nil || rootResult.Hooks == nil {
		t.Fatalf("settle root = %+v, %v", rootResult, err)
	}
	settled, err := alice.FindByID(ctx, settle.ID)
	if err != nil || settled.Status == nil || *settled.Status != "unread" ||
		settled.Metadata["runningOperation"] != nil ||
		settled.Metadata["lastSettledOperationId"] != "op_root" {
		t.Fatalf("settled topic = %+v, %v", settled, err)
	}
	if res, err := alice.SettleRunningOperation(ctx, settle.ID, "op_root", ptr("active")); err != nil ||
		res.Status != "corrected" || res.AssistantMessageID == nil || *res.AssistantMessageID != "msg_cur" {
		t.Fatalf("settle corrected = %+v, %v", res, err)
	}
	if res, err := alice.SettleRunningOperation(ctx, settle.ID, "op_root", nil); err != nil ||
		res.Status != "missing" {
		t.Fatalf("settle missing marker = %+v, %v", res, err)
	}
	correctedTopic, err := alice.FindByID(ctx, settle.ID)
	if err != nil || correctedTopic.Status == nil || *correctedTopic.Status != "active" {
		t.Fatalf("corrected topic = %+v, %v", correctedTopic, err)
	}
}
