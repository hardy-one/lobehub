package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestQueryTopicsFeedRPCWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_priv", "alice", nil, "private")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))

	first := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "First", AgentId: strPtr("agt_a"),
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	second := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title:  "Second",
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	completed := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Completed", AgentId: strPtr("agt_priv"),
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED),
	})
	t0 := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, first.Id, t0)
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, second.Id, t0.Add(time.Minute))
	execSQL(t, `UPDATE topics SET updated_at = $2 WHERE id = $1`, completed.Id, t0.Add(2*time.Minute))

	apiInsertMessage(t, "m_f1", first.Id, "alice", "user", "question", nil)
	apiInsertMessage(t, "m_f2", first.Id, "alice", "assistant", "first answer", nil)
	apiInsertMessage(t, "m_f3", first.Id, "alice", "assistant", "", nil)
	longReply := strings.Repeat("z", 2001)
	apiInsertMessage(t, "m_s1", second.Id, "alice", "assistant", longReply, nil)

	// Default page size, ordering newest updated_at first.
	resp, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{}))
	if err != nil || len(resp.Msg.GetItems()) != 3 {
		t.Fatalf("QueryTopics = %+v, %v", resp, err)
	}
	if resp.Msg.GetItems()[0].GetTopic().GetId() != completed.Id ||
		resp.Msg.GetItems()[1].GetTopic().GetId() != second.Id ||
		resp.Msg.GetItems()[2].GetTopic().GetId() != first.Id {
		t.Fatalf("QueryTopics order mismatch: %+v", resp.Msg.GetItems())
	}
	for _, item := range resp.Msg.GetItems() {
		if item.LastAssistantMessage != nil {
			t.Fatalf("last assistant message leaked without flag: %v", item.GetLastAssistantMessage())
		}
	}
	if got := resp.Msg.GetItems()[2].ParentVisibility; got == nil || *got != "public" {
		t.Fatalf("first parent visibility = %v, want public", got)
	}
	if got := resp.Msg.GetItems()[1].ParentVisibility; got != nil {
		t.Fatalf("second parent visibility = %v, want unset", got)
	}
	if got := resp.Msg.GetItems()[0].ParentVisibility; got == nil || *got != "private" {
		t.Fatalf("completed parent visibility = %v, want private", got)
	}

	// withLastMessage picks the latest non-empty assistant reply and truncates.
	withLast, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		WithLastMessage: boolPtr(true),
	}))
	if err != nil || len(withLast.Msg.GetItems()) != 3 {
		t.Fatalf("QueryTopics with last message = %+v, %v", withLast, err)
	}
	byID := make(map[string]*conversationv1.QueryTopicsItem, 3)
	for _, item := range withLast.Msg.GetItems() {
		byID[item.GetTopic().GetId()] = item
	}
	if got := byID[first.Id].GetLastAssistantMessage(); got != "first answer" {
		t.Fatalf("first last assistant = %q, want first answer", got)
	}
	gotLong := byID[second.Id].GetLastAssistantMessage()
	if len([]rune(gotLong)) != 2001 || !strings.HasSuffix(gotLong, "…") {
		t.Fatalf("second last assistant len=%d suffix=%q", len([]rune(gotLong)), gotLong[len(gotLong)-3:])
	}
	if got := byID[completed.Id].GetLastAssistantMessage(); got != "" {
		t.Fatalf("completed last assistant = %q, want empty", got)
	}

	// Status filter + pageSize.
	activeOnly, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		Statuses: []conversationv1.TopicStatus{conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE},
		PageSize: int32Ptr(1),
	}))
	if err != nil || len(activeOnly.Msg.GetItems()) != 1 ||
		activeOnly.Msg.GetItems()[0].GetTopic().GetId() != second.Id {
		t.Fatalf("QueryTopics status/pageSize = %+v, %v", activeOnly, err)
	}
	empty, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		PageSize: int32Ptr(0),
	}))
	if err != nil || len(empty.Msg.GetItems()) != 0 {
		t.Fatalf("QueryTopics pageSize=0 = %+v, %v", empty, err)
	}
	if _, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		PageSize: int32Ptr(501),
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected pageSize above cap InvalidArgument")
	}
	if _, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		PageSize: int32Ptr(-1),
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected negative pageSize InvalidArgument")
	}
	if _, err := server.client.QueryTopics(ctx, connect.NewRequest(&conversationv1.QueryTopicsRequest{
		Statuses: []conversationv1.TopicStatus{conversationv1.TopicStatus_TOPIC_STATUS_UNSPECIFIED},
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected unspecified status InvalidArgument")
	}
}

func TestGetTopicContextWorkspacePermissionGuardsWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES
		('ws_1', 'alice', 'owner'), ('ws_1', 'bob', 'member')`)
	ws := strPtr("ws_1")
	insertAgent(t, "agt_priv", "alice", ws, "private")
	insertAgent(t, "agt_pub", "alice", ws, "public")
	ctx := topicTestContext(t)
	alice := startTopicServer(t, testDB, testActor(t, "alice", "ws_1"))
	bob := startTopicServer(t, testDB, testActor(t, "bob", "ws_1"))
	carol := startTopicServer(t, testDB, testActor(t, "carol", "ws_1"))

	// Topic under a private agent: only its creator may read it.
	privTopic := createTopicForTest(t, alice.client, &conversationv1.TopicCreateInput{
		Title: "Private agent topic", AgentId: strPtr("agt_priv"),
		HistorySummary: strPtr("private secret"),
		Status:         topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	// A public topic under the private agent: visibility allows members.
	publicTopic := createTopicForTest(t, alice.client, &conversationv1.TopicCreateInput{
		Title: "Public topic", AgentId: strPtr("agt_priv"),
		HistorySummary: strPtr("public topic body"),
		Visibility:     topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC),
		Status:         topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	// Topic under a public agent: members pass the resource permission check.
	pubAgentTopic := createTopicForTest(t, alice.client, &conversationv1.TopicCreateInput{
		Title: "Public agent topic", AgentId: strPtr("agt_pub"),
		HistorySummary: strPtr("public agent body"),
		Status:         topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})

	// Creator reads its own private-agent topic.
	okResp, err := alice.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: privTopic.Id,
	}))
	if err != nil || !okResp.Msg.GetSuccess() || !strings.Contains(okResp.Msg.GetContent(), "private secret") {
		t.Fatalf("alice private topic context = %+v, %v", okResp, err)
	}
	// Member cannot view the private-agent topic: treated as missing.
	denied, err := bob.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: privTopic.Id,
	}))
	if err != nil || denied.Msg.GetSuccess() || denied.Msg.GetContent() != "Topic not found: "+privTopic.Id {
		t.Fatalf("bob private agent topic context = %+v, %v", denied, err)
	}
	// Non-member also cannot read a public-agent topic.
	nonMember, err := carol.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: pubAgentTopic.Id,
	}))
	if err != nil || nonMember.Msg.GetSuccess() {
		t.Fatalf("carol public agent topic context = %+v, %v", nonMember, err)
	}
	// Public topic visibility lets a member read even under a private agent.
	publicResp, err := bob.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: publicTopic.Id,
	}))
	if err != nil || !publicResp.Msg.GetSuccess() || !strings.Contains(publicResp.Msg.GetContent(), "public topic body") {
		t.Fatalf("bob public topic context = %+v, %v", publicResp, err)
	}
	// Member reads a public-agent topic.
	agentResp, err := bob.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: pubAgentTopic.Id,
	}))
	if err != nil || !agentResp.Msg.GetSuccess() || !strings.Contains(agentResp.Msg.GetContent(), "public agent body") {
		t.Fatalf("bob public agent topic context = %+v, %v", agentResp, err)
	}
}

func TestGetTopicContextRestrictedKnowledgeBaseGuardWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws_1", "alice")
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES
		('ws_1', 'alice', 'owner'), ('ws_1', 'bob', 'member')`)
	ws := strPtr("ws_1")
	insertAgent(t, "agt_pub", "alice", ws, "public")
	// Restricted public KB: workspace-wide use row for a KB created by alice.
	execSQL(t, `INSERT INTO knowledge_bases (id, name, user_id, workspace_id, visibility)
		VALUES ('kb_restricted', 'Restricted', 'alice', 'ws_1', 'public')`)
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id)
		VALUES ('knowledgeBase', 'kb_restricted', 'ws_1', 'use', NULL)`)
	execSQL(t, `INSERT INTO documents (id, user_id, workspace_id, knowledge_base_id, title, content,
		file_type, total_char_count, total_line_count, source_type, source, visibility)
		VALUES ('docs_restricted', 'alice', 'ws_1', 'kb_restricted', 'Secret doc', 'secret body',
		'custom/document', 11, 1, 'custom', 'custom', 'public')`)
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url)
		VALUES ('file_restricted', 'alice', 'ws_1', 'text/plain', 'secret.txt', 11, '/secret')`)
	execSQL(t, `INSERT INTO knowledge_base_files (knowledge_base_id, file_id, user_id, workspace_id)
		VALUES ('kb_restricted', 'file_restricted', 'alice', 'ws_1')`)

	ctx := topicTestContext(t)
	alice := startTopicServer(t, testDB, testActor(t, "alice", "ws_1"))
	bob := startTopicServer(t, testDB, testActor(t, "bob", "ws_1"))

	docTopic := createTopicForTest(t, bob.client, &conversationv1.TopicCreateInput{
		Title: "Doc topic", AgentId: strPtr("agt_pub"),
		HistorySummary: strPtr("doc summary"),
		Status:         topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	execSQL(t, `INSERT INTO topic_documents (document_id, topic_id, user_id, workspace_id)
		VALUES ('docs_restricted', $1, 'bob', 'ws_1')`, docTopic.Id)

	fileTopic := createTopicForTest(t, bob.client, &conversationv1.TopicCreateInput{
		Title: "File topic", AgentId: strPtr("agt_pub"),
		HistorySummary: strPtr("file summary"),
		Status:         topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	apiInsertMessage(t, "m_restricted_file", fileTopic.Id, "bob", "user", "see file", nil)
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id, workspace_id)
		VALUES ('file_restricted', 'm_restricted_file', 'bob', 'ws_1')`)

	// Member is refused for both restricted document and file references.
	docDenied, err := bob.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: docTopic.Id,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if docDenied != nil {
		t.Fatalf("restricted doc context = %+v, want nil response", docDenied)
	}
	fileDenied, err := bob.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: fileTopic.Id,
	}))
	connectErr := requireCode(t, err, connect.CodePermissionDenied)
	if fileDenied != nil || !strings.Contains(connectErr.Message(), "knowledge base") {
		t.Fatalf("restricted file context = %+v err=%v", fileDenied, connectErr)
	}

	// Creator/manager reads both topics.
	for _, topicID := range []string{docTopic.Id, fileTopic.Id} {
		resp, readErr := alice.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
			TopicId: topicID,
		}))
		if readErr != nil || !resp.Msg.GetSuccess() {
			t.Fatalf("alice topic %s context = %+v, %v", topicID, resp, readErr)
		}
	}
}

func TestBatchMoveTopicsGoalHandoffRPCWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_b", "alice", nil, "public")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))

	topic := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Goal move", AgentId: strPtr("agt_a"),
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	execSQL(t, `INSERT INTO goals (id, user_id, agent_id, title, status, subject_type, subject_id)
		VALUES ('goal_api_move', 'alice', 'agt_a', 'API goal', 'running', 'topic', $1)`, topic.Id)

	moved, err := server.client.BatchMoveTopics(ctx, connect.NewRequest(&conversationv1.BatchMoveTopicsRequest{
		TargetAgentId: "agt_b", TopicIds: []string{topic.Id},
	}))
	if err != nil || len(moved.Msg.GetMovedTopicIds()) != 1 ||
		len(moved.Msg.GetMovedGoalIds()) != 1 || moved.Msg.GetMovedGoalIds()[0] != "goal_api_move" {
		t.Fatalf("BatchMoveTopics = %+v, %v", moved, err)
	}
	var goalAgent string
	if err := testDB.QueryRowContext(ctx, `SELECT agent_id FROM goals WHERE id = 'goal_api_move'`).Scan(&goalAgent); err != nil {
		t.Fatalf("load goal: %v", err)
	}
	if goalAgent != "agt_b" {
		t.Fatalf("goal agent = %s, want agt_b", goalAgent)
	}
}
