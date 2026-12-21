package store_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func insertWorkspaceMemberRole(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func TestTopicFeedLastMessageParentVisibilityAndRunStart(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspaceMemberRole(t, "ws_1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws_1", "bob", "member")
	ws := ptr("ws_1")
	insertAgent(t, "agt_pub", "alice", ws, "public")
	insertAgent(t, "agt_priv", "alice", ws, "private")
	insertAgent(t, "agt_bob_priv", "bob", ws, "private")
	insertChatGroup(t, "grp_priv", "alice", ws, "private")

	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws})
	personal := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	t0 := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	// Personal topic with assistant replies, empty reply, tool reply and long reply.
	personalTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Personal feed"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, personalTopic.ID, t0)
	insertMessageRow(t, "m_u", personalTopic.ID, "alice", "user", "question", nil)
	insertMessageRow(t, "m_a1", personalTopic.ID, "alice", "assistant", "older reply", nil)
	execSQL(t, `UPDATE messages SET created_at = $2 WHERE id = $1`, "m_a1", t0.Add(time.Minute))
	insertMessageRow(t, "m_a2", personalTopic.ID, "alice", "assistant", "latest reply", nil)
	execSQL(t, `UPDATE messages SET created_at = $2 WHERE id = $1`, "m_a2", t0.Add(2*time.Minute))
	insertMessageRow(t, "m_empty", personalTopic.ID, "alice", "assistant", "", nil)
	execSQL(t, `UPDATE messages SET created_at = $2 WHERE id = $1`, "m_empty", t0.Add(3*time.Minute))
	insertMessageRow(t, "m_tool", personalTopic.ID, "alice", "tool", "tool output", nil)
	execSQL(t, `UPDATE messages SET created_at = $2 WHERE id = $1`, "m_tool", t0.Add(4*time.Minute))

	longText := strings.Repeat("x", store.LastMessagePreviewLength+1)
	longTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Long feed"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, longTopic.ID, t0.Add(-time.Minute))
	insertMessageRow(t, "m_long", longTopic.ID, "alice", "assistant", longText, nil)
	exactText := strings.Repeat("y", store.LastMessagePreviewLength)
	exactTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Exact feed"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, exactTopic.ID, t0.Add(-2*time.Minute))
	insertMessageRow(t, "m_exact", exactTopic.ID, "alice", "assistant", exactText, nil)

	// Bot metadata creator projection.
	botTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Bot feed"), Status: ptr("active"),
		Metadata: map[string]any{"bot": map[string]any{"platform": "test"}},
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, botTopic.ID, t0.Add(-3*time.Minute))
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, metadata)
		VALUES ('m_bot', 'user', 'hi bot', 'alice', $1, '{"botSender":{"name":"bot-one"}}'::jsonb)`, botTopic.ID)

	// Running topic with operation start and stamped fallback.
	runTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Running feed"), Status: ptr("running"),
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, runTopic.ID, t0.Add(-4*time.Minute))
	startedAt := t0.Add(-10 * time.Minute)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, topic_id, status, started_at)
		VALUES ('op_run', 'alice', $1, 'running', $2)`, runTopic.ID, startedAt)
	stampedTopic := createTopicViaStore(t, personal, store.CreateTopicInput{
		Title: ptr("Stamped feed"), Status: ptr("running"),
		Metadata: map[string]any{"runStartedAt": "2026-06-01T09:00:00Z"},
	})
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, stampedTopic.ID, t0.Add(-5*time.Minute))

	// Workspace topics: public agent, private agent, private group, hidden bob agent,
	// channel, visitor and soft-deleted.
	wsPublic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS public"), AgentID: ptr("agt_pub"), Status: ptr("active"),
	})
	wsPrivateAgent := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS private agent"), AgentID: ptr("agt_priv"), Status: ptr("active"),
	})
	wsPrivateGroup := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS private group"), GroupID: ptr("grp_priv"), Status: ptr("active"),
	})
	wsHiddenID := "tpc_ws_hidden"
	insertTopicRow(t, topicFixture{
		ID: wsHiddenID, UserID: "alice", WorkspaceID: ws,
		Title: ptr("WS hidden parent"), AgentID: ptr("agt_bob_priv"), Status: ptr("active"),
	})
	channel := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS channel"), Trigger: ptr("channel"), Status: ptr("active"),
	})
	visitor := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS visitor"), SenderID: ptr("visitor_1"), Status: ptr("active"),
	})
	deleted := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("WS deleted"), Status: ptr("active"),
	})
	execSQL(t, `UPDATE topics SET is_deleted = true, deleted_at = now() WHERE id = $1`, deleted.ID)

	feed, err := personal.QueryTopicFeed(ctx, store.QueryTopicFeedParams{WithLastMessage: true})
	if err != nil {
		t.Fatalf("QueryTopicFeed personal: %v", err)
	}
	byID := make(map[string]store.QueryTopicFeedItem, len(feed))
	for _, item := range feed {
		byID[item.Topic.ID] = item
	}
	if len(feed) != 6 {
		t.Fatalf("personal feed count = %d, want 6", len(feed))
	}
	if got := byID[personalTopic.ID].LastAssistantMessage; got == nil || *got != "latest reply" {
		t.Fatalf("latest assistant = %v, want latest reply", got)
	}
	if got := byID[longTopic.ID].LastAssistantMessage; got == nil ||
		len([]rune(*got)) != store.LastMessagePreviewLength+1 || !strings.HasSuffix(*got, "…") {
		t.Fatalf("long preview length = %d, suffix=%q", len([]rune(deref(got))), deref(got)[len(deref(got))-1:])
	}
	if got := byID[exactTopic.ID].LastAssistantMessage; got == nil || *got != exactText {
		t.Fatalf("exact preview mismatch (len %d)", len(deref(got)))
	}
	if got := byID[botTopic.ID].Topic.Metadata["botCreator"]; got == nil {
		t.Fatalf("botCreator = %#v, want projected sender", got)
	}
	if got := byID[runTopic.ID].RunStartedAt; got == nil || !got.Equal(startedAt) {
		t.Fatalf("runStartedAt = %v, want %v", got, startedAt)
	}
	if got := byID[stampedTopic.ID].RunStartedAt; got == nil || got.UTC().Format(time.RFC3339) != "2026-06-01T09:00:00Z" {
		t.Fatalf("stamped runStartedAt = %v", got)
	}
	// Without withLastMessage the preview is absent.
	noPreview, err := personal.QueryTopicFeed(ctx, store.QueryTopicFeedParams{})
	if err != nil {
		t.Fatalf("QueryTopicFeed without last message: %v", err)
	}
	for _, item := range noPreview {
		if item.LastAssistantMessage != nil {
			t.Fatalf("lastAssistantMessage leaked without flag: %v", *item.LastAssistantMessage)
		}
	}
	// Status filter + explicit pageSize 0.
	running, err := personal.QueryTopicFeed(ctx, store.QueryTopicFeedParams{Statuses: []string{"running"}})
	if err != nil || len(running) != 2 {
		t.Fatalf("status filter feed = %d, %v", len(running), err)
	}
	empty, err := personal.QueryTopicFeed(ctx, store.QueryTopicFeedParams{PageSizeSet: true, PageSize: 0})
	if err != nil || len(empty) != 0 {
		t.Fatalf("pageSize=0 feed = %d, %v", len(empty), err)
	}
	limited, err := personal.QueryTopicFeed(ctx, store.QueryTopicFeedParams{PageSizeSet: true, PageSize: 2})
	if err != nil || len(limited) != 2 {
		t.Fatalf("pageSize=2 feed = %d, %v", len(limited), err)
	}

	// Workspace feed: hidden parent/channel/visitor/deleted excluded; parent
	// visibility reports private/public.
	wsFeed, err := alice.QueryTopicFeed(ctx, store.QueryTopicFeedParams{WithLastMessage: true})
	if err != nil {
		t.Fatalf("QueryTopicFeed workspace: %v", err)
	}
	wsByID := make(map[string]store.QueryTopicFeedItem, len(wsFeed))
	for _, item := range wsFeed {
		wsByID[item.Topic.ID] = item
	}
	for _, excluded := range []string{wsHiddenID, channel.ID, visitor.ID, deleted.ID} {
		if _, ok := wsByID[excluded]; ok {
			t.Fatalf("workspace feed leaked excluded topic %s", excluded)
		}
	}
	for _, included := range []string{wsPublic.ID, wsPrivateAgent.ID, wsPrivateGroup.ID} {
		if _, ok := wsByID[included]; !ok {
			t.Fatalf("workspace feed missing topic %s", included)
		}
	}
	if got := wsByID[wsPublic.ID].ParentVisibility; got == nil || *got != "public" {
		t.Fatalf("public parent visibility = %v", got)
	}
	if got := wsByID[wsPrivateGroup.ID].ParentVisibility; got == nil || *got != "private" {
		t.Fatalf("private group parent visibility = %v", got)
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func TestQueryByKeywordLikeFallbackWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertSession(t, "ses_a", "alice", nil)
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	titleTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Kubernetes 100% rollout"), AgentID: ptr("agt_a"), Status: ptr("active"),
	})
	contentTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Notes"), AgentID: ptr("agt_a"), Status: ptr("active"),
	})
	insertMessageRow(t, "m_k1", contentTopic.ID, "alice", "assistant", "deploy Kubernetes cluster", nil)
	groupTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Kubernetes group"), GroupID: ptr("grp_a"), Status: ptr("active"),
	})
	_ = groupTopic
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob"})
	createTopicViaStore(t, bob, store.CreateTopicInput{
		Title: ptr("Kubernetes bob"), Status: ptr("active"),
	})

	hits, err := alice.QueryByKeywordLike(ctx, "kubernetes", store.TopicKeywordScope{})
	if err != nil {
		t.Fatalf("QueryByKeywordLike: %v", err)
	}
	if len(hits) != 3 {
		t.Fatalf("pg_like hits = %d, want 3", len(hits))
	}
	byAgent, err := alice.QueryByKeywordLike(ctx, "kubernetes", store.TopicKeywordScope{AgentID: ptr("agt_a")})
	if err != nil || len(byAgent) != 2 {
		t.Fatalf("pg_like agent scope = %d, %v; want 2", len(byAgent), err)
	}
	byGroup, err := alice.QueryByKeywordLike(ctx, "kubernetes", store.TopicKeywordScope{GroupID: ptr("grp_a")})
	if err != nil || len(byGroup) != 1 || byGroup[0].ID != groupTopic.ID {
		t.Fatalf("pg_like group scope = %+v, %v", byGroup, err)
	}
	// Literal wildcard matching: "%" in the keyword must not act as a wildcard.
	wild, err := alice.QueryByKeywordLike(ctx, "100%", store.TopicKeywordScope{})
	if err != nil || len(wild) != 1 || wild[0].ID != titleTopic.ID {
		t.Fatalf("pg_like wildcard escape = %+v, %v", wild, err)
	}
	// Multi-term AND requires both terms in the same title/message.
	both, err := alice.QueryByKeywordLike(ctx, "deploy cluster", store.TopicKeywordScope{})
	if err != nil || len(both) != 1 || both[0].ID != contentTopic.ID {
		t.Fatalf("pg_like multi-term = %+v, %v", both, err)
	}
	if _, err := alice.QueryByKeywordLike(ctx, "AND OR", store.TopicKeywordScope{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("boolean-only pg_like err = %v", err)
	}
}

func TestQueryTopicContentIDs(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	topic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Content refs"), Status: ptr("active"),
	})
	insertMessageRow(t, "m_ref", topic.ID, "alice", "user", "see files", nil)
	execSQL(t, `INSERT INTO documents (id, user_id, title, content, file_type, total_char_count, total_line_count, source_type, source)
		VALUES ('docs_ref_1', 'alice', 'Doc', 'body', 'custom/document', 4, 1, 'custom', 'custom')`)
	execSQL(t, `INSERT INTO topic_documents (document_id, topic_id, user_id)
		VALUES ('docs_ref_1', $1, 'alice')`, topic.ID)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_ref_1', 'alice', 'text/plain', 'a.txt', 1, '/a')`)
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id)
		VALUES ('file_ref_1', 'm_ref', 'alice')`)
	ids, err := alice.QueryTopicContentIDs(ctx, topic.ID)
	if err != nil {
		t.Fatalf("QueryTopicContentIDs: %v", err)
	}
	if len(ids) != 2 || ids[0] != "docs_ref_1" || ids[1] != "file_ref_1" {
		t.Fatalf("content ids = %v, want [docs_ref_1 file_ref_1]", ids)
	}
}

func TestBatchMoveTopicsGoalHandoffWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertAgent(t, "agt_src", "alice", nil, "public")
	insertAgent(t, "agt_dst", "alice", nil, "public")
	execSQL(t, `UPDATE agents SET model = 'dst-model', provider = 'dst-provider' WHERE id = 'agt_dst'`)
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})
	now := time.Now().UTC()
	topic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Goal topic"), AgentID: ptr("agt_src"), Status: ptr("active"),
	})
	managementTopic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Goal management: old"), AgentID: ptr("agt_src"), Status: ptr("active"),
		Trigger: ptr("goal_supervision"),
	})

	// Goal following the topic, with planning/task model overrides and a consumed
	// managerState pointing at the old management topic.
	execSQL(t, `INSERT INTO goals (id, user_id, agent_id, title, status, subject_type, subject_id, config, visibility)
		VALUES ('goal_follow', 'alice', 'agt_src', 'Follow', 'running', 'topic', $1,
		        $2::jsonb, 'public')`, topic.ID,
		`{"model":"old-model","provider":"old-provider","taskModel":"old-task-model","taskProvider":"old-task-provider","managerState":{"consumed":true,"topicId":"`+managementTopic.ID+`","previousTopicIds":[]}}`)
	// Goal already on target: must not be reported.
	execSQL(t, `INSERT INTO goals (id, user_id, agent_id, title, status, subject_type, subject_id)
		VALUES ('goal_same', 'alice', 'agt_dst', 'Same', 'running', 'topic', $1)`, topic.ID)
	// Terminal goal: untouched.
	execSQL(t, `INSERT INTO goals (id, user_id, agent_id, title, status, subject_type, subject_id)
		VALUES ('goal_done', 'alice', 'agt_src', 'Done', 'achieved', 'topic', $1)`, topic.ID)
	// Dedicated executor goal: goal agent moves, tasks stay.
	execSQL(t, `INSERT INTO goals (id, user_id, agent_id, title, status, subject_type, subject_id, config)
		VALUES ('goal_dedicated', 'alice', 'agt_src', 'Dedicated', 'running', 'topic', $1,
		        '{"model":"old","provider":"old","taskAgentId":"agt_exec","taskModel":"keep-model","taskProvider":"keep-provider"}'::jsonb)`, topic.ID)
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, visibility) VALUES ('agt_exec', 'exec', 'exec', 'alice', 'public')`)

	// Unfinished task bound to goal_follow through goal_nodes, plus a completed task.
	execSQL(t, `INSERT INTO tasks (id, identifier, seq, created_by_user_id, instruction, status, assignee_agent_id, config)
		VALUES ('task_open', 'T-1', 1, 'alice', 'do it', 'backlog', 'agt_src', '{"model":"old-model","provider":"old-provider"}'::jsonb),
		       ('task_done', 'T-2', 2, 'alice', 'done', 'completed', 'agt_src', '{}'::jsonb)`)
	execSQL(t, `INSERT INTO goal_nodes (goal_id, kind, status, title, task_id)
		VALUES ('goal_follow', 'task', 'active', 'Task 1', 'task_open'),
		       ('goal_follow', 'task', 'done', 'Task 2', 'task_done')`)
	execSQL(t, `INSERT INTO tasks (id, identifier, seq, created_by_user_id, instruction, status, assignee_agent_id, config)
		VALUES ('task_dedicated', 'T-3', 3, 'alice', 'stay', 'backlog', 'agt_exec', '{}'::jsonb)`)
	execSQL(t, `INSERT INTO goal_nodes (goal_id, kind, status, title, task_id)
		VALUES ('goal_dedicated', 'task', 'active', 'Task 3', 'task_dedicated')`)

	result, err := alice.BatchMoveTopics(ctx, []string{topic.ID}, "agt_dst")
	if err != nil {
		t.Fatalf("BatchMoveTopics: %v", err)
	}
	if len(result.MovedTopicIDs) != 1 || result.MovedTopicIDs[0] != topic.ID {
		t.Fatalf("moved topics = %v", result.MovedTopicIDs)
	}
	wantGoals := map[string]bool{"goal_follow": true, "goal_dedicated": true}
	if len(result.MovedGoalIDs) != 2 {
		t.Fatalf("moved goals = %v, want goal_follow + goal_dedicated", result.MovedGoalIDs)
	}
	for _, id := range result.MovedGoalIDs {
		if !wantGoals[id] {
			t.Fatalf("unexpected moved goal %s", id)
		}
	}

	var (
		agentID    string
		configText string
	)
	if err := testDB.QueryRowContext(ctx,
		`SELECT agent_id, config::text FROM goals WHERE id = 'goal_follow'`,
	).Scan(&agentID, &configText); err != nil {
		t.Fatalf("load goal_follow: %v", err)
	}
	if agentID != "agt_dst" {
		t.Fatalf("goal_follow agent = %s, want agt_dst", agentID)
	}
	for _, forbidden := range []string{`"model"`, `"provider"`, `"taskModel"`, `"taskProvider"`} {
		if strings.Contains(configText, forbidden) {
			t.Fatalf("goal config kept stale override %s: %s", forbidden, configText)
		}
	}
	var goalConfig struct {
		ManagerState struct {
			TopicID          string   `json:"topicId"`
			PreviousTopicIDs []string `json:"previousTopicIds"`
		} `json:"managerState"`
	}
	if err := json.Unmarshal([]byte(configText), &goalConfig); err != nil {
		t.Fatalf("decode goal config: %v", err)
	}
	if goalConfig.ManagerState.TopicID == "" || goalConfig.ManagerState.TopicID == managementTopic.ID {
		t.Fatalf("goal managerState was not re-pointed: %s", configText)
	}
	if len(goalConfig.ManagerState.PreviousTopicIDs) != 1 ||
		goalConfig.ManagerState.PreviousTopicIDs[0] != managementTopic.ID {
		t.Fatalf("goal managerState previousTopicIds = %v, want [%s]",
			goalConfig.ManagerState.PreviousTopicIDs, managementTopic.ID)
	}
	var newManagementAgent, newManagementTrigger string
	if err := testDB.QueryRowContext(ctx, `
		SELECT t.agent_id, t.trigger FROM topics t
		WHERE t.id = $1`, goalConfig.ManagerState.TopicID).Scan(&newManagementAgent, &newManagementTrigger); err != nil {
		t.Fatalf("new management topic missing: %v", err)
	}
	if newManagementAgent != "agt_dst" || newManagementTrigger != "goal_supervision" {
		t.Fatalf("new management topic = agent %s trigger %s", newManagementAgent, newManagementTrigger)
	}

	var taskAgent, taskConfig string
	if err := testDB.QueryRowContext(ctx,
		`SELECT assignee_agent_id, config::text FROM tasks WHERE id = 'task_open'`,
	).Scan(&taskAgent, &taskConfig); err != nil {
		t.Fatalf("load task_open: %v", err)
	}
	if taskAgent != "agt_dst" || !strings.Contains(taskConfig, `"dst-model"`) ||
		!strings.Contains(taskConfig, `"dst-provider"`) {
		t.Fatalf("task_open = agent %s config %s", taskAgent, taskConfig)
	}
	var doneAgent string
	if err := testDB.QueryRowContext(ctx, `SELECT assignee_agent_id FROM tasks WHERE id = 'task_done'`).Scan(&doneAgent); err != nil {
		t.Fatalf("load task_done: %v", err)
	}
	if doneAgent != "agt_src" {
		t.Fatalf("completed task moved to %s", doneAgent)
	}
	var dedicatedAgent, dedicatedTaskAgent string
	if err := testDB.QueryRowContext(ctx,
		`SELECT agent_id FROM goals WHERE id = 'goal_dedicated'`).Scan(&dedicatedAgent); err != nil {
		t.Fatalf("load goal_dedicated: %v", err)
	}
	if err := testDB.QueryRowContext(ctx,
		`SELECT assignee_agent_id FROM tasks WHERE id = 'task_dedicated'`).Scan(&dedicatedTaskAgent); err != nil {
		t.Fatalf("load task_dedicated: %v", err)
	}
	if dedicatedAgent != "agt_dst" || dedicatedTaskAgent != "agt_exec" {
		t.Fatalf("dedicated goal agent=%s taskAgent=%s", dedicatedAgent, dedicatedTaskAgent)
	}
	// Terminal and already-target goals stayed untouched.
	var doneGoalAgent string
	if err := testDB.QueryRowContext(ctx, `SELECT agent_id FROM goals WHERE id = 'goal_done'`).Scan(&doneGoalAgent); err != nil {
		t.Fatalf("load goal_done: %v", err)
	}
	if doneGoalAgent != "agt_src" {
		t.Fatalf("terminal goal moved to %s", doneGoalAgent)
	}
	_ = now
}

func TestBatchMoveTopicsGoalHandoffWorkspaceGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspaceMemberRole(t, "ws_1", "alice", "owner")
	insertWorkspaceMemberRole(t, "ws_1", "bob", "member")
	ws := ptr("ws_1")
	insertAgent(t, "agt_src", "alice", ws, "public")
	insertAgent(t, "agt_dst", "alice", ws, "public")
	insertAgent(t, "agt_bob", "bob", ws, "public")
	insertAgent(t, "agt_private", "alice", ws, "private")
	ctx := testContext(t)

	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws})
	topic := createTopicViaStore(t, alice, store.CreateTopicInput{
		Title: ptr("Shared goal topic"), AgentID: ptr("agt_src"), Status: ptr("active"),
	})
	execSQL(t, `INSERT INTO goals (id, user_id, workspace_id, agent_id, title, status, subject_type, subject_id, visibility)
		VALUES ('goal_shared', 'alice', 'ws_1', 'agt_src', 'Shared', 'running', 'topic', $1, 'public')`, topic.ID)

	// A regular member cannot move another member's goal.
	bob := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob", WorkspaceID: ws})
	if _, err := bob.BatchMoveTopics(ctx, []string{topic.ID}, "agt_bob"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member move err = %v, want ErrPermissionDenied", err)
	}

	// Owner moves it, but a public goal cannot go to a private agent.
	if _, err := alice.BatchMoveTopics(ctx, []string{topic.ID}, "agt_private"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("public goal -> private agent err = %v, want ErrInvalidInput", err)
	}

	// Owner move succeeds and hands the goal over.
	result, err := alice.BatchMoveTopics(ctx, []string{topic.ID}, "agt_dst")
	if err != nil || len(result.MovedGoalIDs) != 1 || result.MovedGoalIDs[0] != "goal_shared" {
		t.Fatalf("owner move = %+v, %v", result, err)
	}
}
