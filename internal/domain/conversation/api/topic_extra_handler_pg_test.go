package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func apiInsertMessage(
	t *testing.T,
	id, topicID, userID, role, content string,
	extra map[string]any,
) {
	t.Helper()
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id)
		VALUES ($1, $2, $3, $4, $5)`, id, role, content, userID, topicID)
	if extra != nil {
		if parentID, ok := extra["parentId"].(string); ok {
			execSQL(t, `UPDATE messages SET parent_id = $2 WHERE id = $1`, id, parentID)
		}
		if threadID, ok := extra["threadId"].(string); ok {
			execSQL(t, `UPDATE messages SET thread_id = $2 WHERE id = $1`, id, threadID)
		}
		if tools, ok := extra["tools"]; ok {
			encoded, err := json.Marshal(tools)
			if err != nil {
				t.Fatalf("marshal tools: %v", err)
			}
			execSQL(t, `UPDATE messages SET tools = $2::jsonb WHERE id = $1`, id, string(encoded))
		}
	}
}

func apiUpdateTopicMetadata(t *testing.T, id string, metadata map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("marshal metadata: %v", err)
	}
	execSQL(t, `UPDATE topics SET metadata = $2::jsonb WHERE id = $1`, id, string(encoded))
}

func TestTopicExtraHandlersQueryRoundTripAndScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertSession(t, "ses_a", "alice", nil)
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobServer := startTopicServer(t, testDB, testActor(t, "bob", ""))

	topic := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Alpha deploy", AgentId: strPtr("agt_a"), SessionId: strPtr("ses_a"),
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	apiInsertMessage(t, "m1", topic.Id, "alice", "user", "please deploy the app", nil)
	apiInsertMessage(t, "m2", topic.Id, "alice", "assistant", "deployed", nil)
	execSQL(t, `INSERT INTO threads (id, type, topic_id, user_id) VALUES ('thd_1', 'continuation', $1, 'alice')`, topic.Id)
	execSQL(t, `INSERT INTO threads (id, type, topic_id, user_id) VALUES ('thd_2', 'continuation', $1, 'alice')`, topic.Id)
	apiInsertMessage(t, "m3", topic.Id, "alice", "user", "tpc_named", map[string]any{"threadId": "thd_1"})

	// CountTopics / HasTopics.
	countResp, err := server.client.CountTopics(ctx, connect.NewRequest(&conversationv1.CountTopicsRequest{
		AgentId: strPtr("agt_a"),
	}))
	if err != nil || countResp.Msg.GetCount() != 1 {
		t.Fatalf("CountTopics = %+v, %v", countResp, err)
	}
	if _, err := server.client.CountTopics(ctx, connect.NewRequest(&conversationv1.CountTopicsRequest{
		Range: []string{"only-one"},
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid range error")
	}
	hasTopics, err := server.client.HasTopics(ctx, connect.NewRequest(&conversationv1.HasTopicsRequest{}))
	if err != nil || hasTopics.Msg.GetNoTopics() || hasTopics.Msg.GetCount() != 1 {
		t.Fatalf("HasTopics = %+v, %v", hasTopics, err)
	}
	bobCount, err := bobServer.client.CountTopics(ctx, connect.NewRequest(&conversationv1.CountTopicsRequest{}))
	if err != nil || bobCount.Msg.GetCount() != 0 {
		t.Fatalf("bob CountTopics = %+v, %v", bobCount, err)
	}
	bobHas, err := bobServer.client.HasTopics(ctx, connect.NewRequest(&conversationv1.HasTopicsRequest{}))
	if err != nil || !bobHas.Msg.GetNoTopics() {
		t.Fatalf("bob HasTopics = %+v, %v", bobHas, err)
	}

	// HasTopicFiles.
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url)
		VALUES ('file_a', 'alice', 'text/plain', 'a.txt', 10, '/a.txt')`)
	execSQL(t, `INSERT INTO messages_files (file_id, message_id, user_id)
		VALUES ('file_a', 'm1', 'alice')`)
	hasFiles, err := server.client.HasTopicFiles(ctx, connect.NewRequest(&conversationv1.HasTopicFilesRequest{
		Ids: []string{topic.Id},
	}))
	if err != nil || !hasFiles.Msg.GetHasFiles() {
		t.Fatalf("HasTopicFiles = %+v, %v", hasFiles, err)
	}
	bobFiles, err := bobServer.client.HasTopicFiles(ctx, connect.NewRequest(&conversationv1.HasTopicFilesRequest{
		Ids: []string{topic.Id},
	}))
	if err != nil || bobFiles.Msg.GetHasFiles() {
		t.Fatalf("bob HasTopicFiles = %+v, %v", bobFiles, err)
	}
	if _, err := server.client.HasTopicFiles(ctx, connect.NewRequest(&conversationv1.HasTopicFilesRequest{})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid HasTopicFiles")
	}

	// GetMaxTaskDuration.
	started := time.Now().UTC().Add(-time.Hour)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status, started_at, completed_at)
		VALUES ('op_1', 'alice', 'succeeded', $1, $2)`, started, started.Add(42*time.Second))
	duration, err := server.client.GetMaxTaskDuration(ctx, connect.NewRequest(&conversationv1.GetMaxTaskDurationRequest{}))
	if err != nil || duration.Msg.GetSeconds() < 41.9 || duration.Msg.GetSeconds() > 42.1 {
		t.Fatalf("GetMaxTaskDuration = %+v, %v", duration, err)
	}

	// RankTopics / RecentTopics.
	ranked, err := server.client.RankTopics(ctx, connect.NewRequest(&conversationv1.RankTopicsRequest{}))
	if err != nil || len(ranked.Msg.GetItems()) != 1 || ranked.Msg.GetItems()[0].GetId() != topic.Id ||
		ranked.Msg.GetItems()[0].GetCount() != 3 {
		t.Fatalf("RankTopics = %+v, %v", ranked, err)
	}
	if _, err := server.client.RankTopics(ctx, connect.NewRequest(&conversationv1.RankTopicsRequest{
		Limit: int32Ptr(51),
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected rank limit error")
	}
	recent, err := server.client.RecentTopics(ctx, connect.NewRequest(&conversationv1.RecentTopicsRequest{}))
	if err != nil || len(recent.Msg.GetItems()) != 1 || recent.Msg.GetItems()[0].GetType() != "agent" ||
		recent.Msg.GetItems()[0].GetAgent().GetId() != "agt_a" {
		t.Fatalf("RecentTopics = %+v, %v", recent, err)
	}
	if _, err := server.client.RecentTopics(ctx, connect.NewRequest(&conversationv1.RecentTopicsRequest{
		Limit: int32Ptr(51),
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected recent limit error")
	}

	// SearchTopics.
	search, err := server.client.SearchTopics(ctx, connect.NewRequest(&conversationv1.SearchTopicsRequest{
		AgentId: strPtr("agt_a"), Keywords: "deployed",
	}))
	if err != nil || len(search.Msg.GetItems()) != 1 || search.Msg.GetItems()[0].GetId() != topic.Id {
		t.Fatalf("SearchTopics = %+v, %v", search, err)
	}
	bobSearch, err := bobServer.client.SearchTopics(ctx, connect.NewRequest(&conversationv1.SearchTopicsRequest{
		AgentId: strPtr("agt_bob"), Keywords: "deployed",
	}))
	if err != nil {
		t.Fatalf("bob SearchTopics: %v", err)
	}
	if bobSearch.Msg.GetItems() != nil {
		t.Fatalf("bob SearchTopics leaked rows: %+v", bobSearch.Msg.GetItems())
	}
	if _, err := bobServer.client.SearchTopics(ctx, connect.NewRequest(&conversationv1.SearchTopicsRequest{
		AgentId: strPtr("agt_a"), Keywords: "deployed",
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected cross-scope search agent NotFound")
	}
	if _, err := server.client.SearchTopics(ctx, connect.NewRequest(&conversationv1.SearchTopicsRequest{
		Keywords: "AND",
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected boolean-only search invalid argument")
	}

	// GetTopicTranscript + pagination/bounds.
	transcript, err := server.client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{
		TopicId: topic.Id, Limit: int32Ptr(2), Offset: int32Ptr(1),
	}))
	if err != nil || len(transcript.Msg.GetItems()) != 2 || transcript.Msg.GetTopic().GetId() != topic.Id ||
		transcript.Msg.Total == nil || *transcript.Msg.Total == 0 {
		t.Fatalf("GetTopicTranscript = %+v, %v", transcript, err)
	}
	if transcript.Msg.GetItems()[0].GetId() == "" || transcript.Msg.GetItems()[0].GetRole() == "" {
		t.Fatalf("transcript item = %+v", transcript.Msg.GetItems()[0])
	}
	noMessages := false
	without, err := server.client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{
		TopicId: topic.Id, IncludeMessages: &noMessages,
	}))
	if err != nil || len(without.Msg.GetItems()) != 0 || without.Msg.Total != nil {
		t.Fatalf("GetTopicTranscript without messages = %+v, %v", without, err)
	}
	if _, err := server.client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid transcript topic")
	}
	if _, err := server.client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{
		TopicId: topic.Id, Limit: int32Ptr(501),
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid transcript limit")
	}
	if _, err := bobServer.client.GetTopicTranscript(ctx, connect.NewRequest(&conversationv1.GetTopicTranscriptRequest{
		TopicId: topic.Id,
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected bob transcript forbidden")
	}

	// GetTopicContext.
	contextResp, err := server.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: topic.Id,
	}))
	if err != nil || !contextResp.Msg.GetSuccess() ||
		!strings.Contains(contextResp.Msg.GetContent(), "# Topic: Alpha deploy") ||
		!strings.Contains(contextResp.Msg.GetContent(), "**User**: please deploy the app") {
		t.Fatalf("GetTopicContext = %+v, %v", contextResp, err)
	}
	missingContext, err := bobServer.client.GetTopicContext(ctx, connect.NewRequest(&conversationv1.GetTopicContextRequest{
		TopicId: topic.Id,
	}))
	if err != nil || missingContext.Msg.GetSuccess() ||
		missingContext.Msg.GetContent() != "Topic not found: "+topic.Id {
		t.Fatalf("bob GetTopicContext = %+v, %v", missingContext, err)
	}
}

func TestTopicExtraHandlersCloneForkBranchImportAndMaintenance(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_b", "alice", nil, "public")
	insertAgent(t, "agt_bob", "bob", nil, "public")
	insertProject(t, "prj_a", "alice", nil)
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))

	source := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Source", AgentId: strPtr("agt_a"),
		Status:    topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
		ProjectId: strPtr("prj_a"),
	})
	apiInsertMessage(t, "m1", source.Id, "alice", "user", "hello", nil)
	apiInsertMessage(t, "m2", source.Id, "alice", "assistant", "reply", map[string]any{"parentId": "m1"})
	apiInsertMessage(t, "m3", source.Id, "alice", "user", "follow", map[string]any{"parentId": "m2"})

	cloned, err := server.client.CloneTopic(ctx, connect.NewRequest(&conversationv1.CloneTopicRequest{
		Id: source.Id, NewTitle: strPtr("Clone"),
	}))
	if err != nil || cloned.Msg.GetTopicId() == "" || cloned.Msg.GetTopicId() == source.Id {
		t.Fatalf("CloneTopic = %+v, %v", cloned, err)
	}
	forked, err := server.client.ForkTopic(ctx, connect.NewRequest(&conversationv1.ForkTopicRequest{
		Id: source.Id, MessageId: "m2",
	}))
	if err != nil || forked.Msg.GetTopicId() == "" {
		t.Fatalf("ForkTopic = %+v, %v", forked, err)
	}
	if _, err := server.client.ForkTopic(ctx, connect.NewRequest(&conversationv1.ForkTopicRequest{
		Id: source.Id, MessageId: "missing",
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected fork missing message NotFound")
	}
	branched, err := server.client.BranchTopicAtMessage(ctx, connect.NewRequest(&conversationv1.BranchTopicAtMessageRequest{
		TopicId: source.Id, MessageId: "m3", Content: "edited m3", Title: strPtr("Branch"),
	}))
	if err != nil || branched.Msg.GetTopicId() == "" || branched.Msg.GetMessageId() == "" {
		t.Fatalf("BranchTopicAtMessage = %+v, %v", branched, err)
	}
	if _, err := server.client.BranchTopicAtMessage(ctx, connect.NewRequest(&conversationv1.BranchTopicAtMessageRequest{
		TopicId: source.Id, MessageId: "m2", Content: "x",
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected branch at assistant NotFound")
	}

	imported, err := server.client.ImportTopic(ctx, connect.NewRequest(&conversationv1.ImportTopicRequest{
		AgentId: "agt_a",
		Data:    `[{"role":"user","content":"one"},{"role":"assistant","content":"two"}]`,
	}))
	if err != nil || imported.Msg.GetMessageCount() != 2 || imported.Msg.GetTopicId() == "" {
		t.Fatalf("ImportTopic = %+v, %v", imported, err)
	}
	if _, err := server.client.ImportTopic(ctx, connect.NewRequest(&conversationv1.ImportTopicRequest{
		AgentId: "agt_a", Data: `[{"role":"system","content":"x"}]`,
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid import data")
	}
	if _, err := server.client.ImportTopic(ctx, connect.NewRequest(&conversationv1.ImportTopicRequest{
		AgentId: "agt_bob", Data: `[{"role":"user","content":"x"}]`,
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected cross-scope import NotFound")
	}

	// UpdateTopicModel.
	modelResp, err := server.client.UpdateTopicModel(ctx, connect.NewRequest(&conversationv1.UpdateTopicModelRequest{
		Id: source.Id, Model: "new-model", Provider: "new-provider",
		Metadata: mustStruct(t, map[string]any{"heteroEffort": "high"}),
	}))
	if err != nil || modelResp.Msg.GetTopic().GetModel() != "new-model" ||
		modelResp.Msg.GetTopic().GetProvider() != "new-provider" ||
		modelResp.Msg.GetTopic().GetMetadata().GetFields()["heteroEffort"].GetStringValue() != "high" {
		t.Fatalf("UpdateTopicModel = %+v, %v", modelResp, err)
	}
	if _, err := server.client.UpdateTopicModel(ctx, connect.NewRequest(&conversationv1.UpdateTopicModelRequest{
		Id: source.Id, Model: "m",
	})); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected update model missing provider")
	}

	// BatchMoveTopics + old GetTopicDetail regression.
	moved, err := server.client.BatchMoveTopics(ctx, connect.NewRequest(&conversationv1.BatchMoveTopicsRequest{
		TargetAgentId: "agt_b", TopicIds: []string{source.Id},
	}))
	if err != nil || len(moved.Msg.GetMovedTopicIds()) != 1 || len(moved.Msg.GetMovedGoalIds()) != 0 {
		t.Fatalf("BatchMoveTopics = %+v, %v", moved, err)
	}
	detail, err := server.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: source.Id}))
	if err != nil || detail.Msg.GetTopic().GetAgentId() != "agt_b" {
		t.Fatalf("GetTopicDetail after move = %+v, %v", detail, err)
	}
	if _, err := server.client.BatchMoveTopics(ctx, connect.NewRequest(&conversationv1.BatchMoveTopicsRequest{
		TargetAgentId: "agt_bob", TopicIds: []string{source.Id},
	})); requireCode(t, err, connect.CodeNotFound) == nil {
		t.Fatal("expected cross-scope target agent NotFound")
	}

	// CancelRateLimitContinuation.
	scheduled := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Scheduled", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED),
	})
	apiUpdateTopicMetadata(t, scheduled.Id, map[string]any{
		"scheduledRun": map[string]any{
			"kind": "resume_after_rate_limit", "runAt": "2026-01-01T00:00:00.000Z",
		},
	})
	cancelled, err := server.client.CancelRateLimitContinuation(ctx, connect.NewRequest(
		&conversationv1.CancelRateLimitContinuationRequest{Id: scheduled.Id},
	))
	if err != nil || !cancelled.Msg.GetCancelled() || cancelled.Msg.GetMetadata() == nil {
		t.Fatalf("CancelRateLimitContinuation = %+v, %v", cancelled, err)
	}
	unchanged, err := server.client.CancelRateLimitContinuation(ctx, connect.NewRequest(
		&conversationv1.CancelRateLimitContinuationRequest{Id: scheduled.Id},
	))
	if err != nil || unchanged.Msg.GetCancelled() {
		t.Fatalf("second CancelRateLimitContinuation = %+v, %v", unchanged, err)
	}
	runningScheduled := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Busy", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED),
	})
	apiUpdateTopicMetadata(t, runningScheduled.Id, map[string]any{
		"scheduledRun": map[string]any{
			"kind": "resume_after_rate_limit", "claim": map[string]any{"id": "c1"},
		},
	})
	if _, err := server.client.CancelRateLimitContinuation(ctx, connect.NewRequest(
		&conversationv1.CancelRateLimitContinuationRequest{Id: runningScheduled.Id},
	)); requireCode(t, err, connect.CodeFailedPrecondition) == nil {
		t.Fatal("expected busy continuation FailedPrecondition")
	}

	// SettleRunningOperation: not_owner and settled outcomes.
	settle := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Settle", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_RUNNING),
	})
	apiUpdateTopicMetadata(t, settle.Id, map[string]any{
		"runningOperation": map[string]any{"operationId": "op_api"},
	})
	execSQL(t, `INSERT INTO agent_operations (id, user_id, status) VALUES
		('op_api', 'alice', 'succeeded'),
		('op_other', 'bob', 'running')`)
	notOwner, err := server.client.SettleRunningOperation(ctx, connect.NewRequest(
		&conversationv1.SettleRunningOperationRequest{Id: settle.Id, OperationId: "op_other"},
	))
	if err != nil || notOwner.Msg.GetOutcome() != conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_NOT_OWNER {
		t.Fatalf("Settle not owner = %+v, %v", notOwner, err)
	}
	settled, err := server.client.SettleRunningOperation(ctx, connect.NewRequest(
		&conversationv1.SettleRunningOperationRequest{
			Id: settle.Id, OperationId: "op_api",
			Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED),
		},
	))
	if err != nil || settled.Msg.GetOutcome() != conversationv1.TopicSettleOutcome_TOPIC_SETTLE_OUTCOME_SETTLED {
		t.Fatalf("Settle = %+v, %v", settled, err)
	}
	if _, err := server.client.SettleRunningOperation(ctx, connect.NewRequest(
		&conversationv1.SettleRunningOperationRequest{Id: settle.Id, OperationId: "op_api"},
	)); err != nil {
		t.Fatalf("Settle idempotent missing: %v", err)
	}
}

func TestTopicExtraHandlersWorktreeAndOperationTranscript(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAgent(t, "agt_a", "alice", nil, "public")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobServer := startTopicServer(t, testDB, testActor(t, "bob", ""))
	t.Setenv("KEY_VAULTS_SECRET", "api-worktree-secret")

	receipt, err := server.client.IssueWorktreeReceipt(ctx, connect.NewRequest(
		&conversationv1.IssueWorktreeReceiptRequest{},
	))
	if err != nil || receipt.Msg.GetReceipt() == nil ||
		receipt.Msg.GetReceipt().GetNonce() == "" || receipt.Msg.GetReceipt().GetToken() == "" {
		t.Fatalf("IssueWorktreeReceipt = %+v, %v", receipt, err)
	}

	path := "/work/api"
	topic := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Worktree", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED),
	})
	apiUpdateTopicMetadata(t, topic.Id, map[string]any{
		"ownedWorktrees": []any{map[string]any{
			"branch":     "lobehub/api",
			"createdAt":  "2026-01-01T00:00:00.000Z",
			"ownerNonce": receipt.Msg.GetReceipt().GetNonce(),
			"ownerToken": receipt.Msg.GetReceipt().GetToken(),
			"path":       path,
			"sourcePath": "/code/repo",
			"cleanup": map[string]any{
				"at": "2026-01-01T00:00:00.000Z", "state": "kept", "trigger": "archived",
			},
		}},
	})

	discard, err := server.client.DiscardOwnedWorktree(ctx, connect.NewRequest(
		&conversationv1.DiscardOwnedWorktreeRequest{TopicId: topic.Id, Path: path, Local: true},
	))
	if err != nil || discard.Msg.GetEntry() == nil ||
		discard.Msg.GetEntry().GetCleanup().GetState() != "running" ||
		discard.Msg.GetEntry().GetCleanup().GetTrigger() != "discarded" ||
		discard.Msg.GetEntry().GetOwnerNonce() != "" ||
		discard.Msg.GetEntry().GetOwnerToken() != receipt.Msg.GetReceipt().GetToken() {
		t.Fatalf("DiscardOwnedWorktree = %+v, %v", discard, err)
	}
	keep, err := server.client.KeepOwnedWorktree(ctx, connect.NewRequest(
		&conversationv1.KeepOwnedWorktreeRequest{TopicId: topic.Id, Path: path},
	))
	if err != nil || keep.Msg.GetEntry() == nil ||
		keep.Msg.GetEntry().GetCleanup().GetState() != "kept" {
		t.Fatalf("KeepOwnedWorktree = %+v, %v", keep, err)
	}

	// Claim local cleanups: a pending no-device cleanup on a trashed topic.
	pendingTopic := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Pending", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED),
	})
	pendingPath := "/work/pending-api"
	apiUpdateTopicMetadata(t, pendingTopic.Id, map[string]any{
		"ownedWorktrees": []any{map[string]any{
			"createdAt": "2026-01-01T00:00:00.000Z", "path": pendingPath, "sourcePath": "/code/repo",
			"cleanup": map[string]any{
				"at": "2026-01-01T00:00:00.000Z", "state": "pending", "trigger": "archived",
			},
		}},
	})
	claimed, err := server.client.ClaimLocalWorktreeCleanups(ctx, connect.NewRequest(
		&conversationv1.ClaimLocalWorktreeCleanupsRequest{},
	))
	if err != nil || len(claimed.Msg.GetCleanups()) != 1 ||
		claimed.Msg.GetCleanups()[0].GetTopicId() != pendingTopic.Id ||
		claimed.Msg.GetCleanups()[0].GetDiscard() ||
		claimed.Msg.GetCleanups()[0].GetEntry().GetCleanup().GetState() != "running" {
		t.Fatalf("ClaimLocalWorktreeCleanups = %+v, %v", claimed, err)
	}
	reported, err := server.client.ReportOwnedWorktreeCleanup(ctx, connect.NewRequest(
		&conversationv1.ReportOwnedWorktreeCleanupRequest{
			TopicId: pendingTopic.Id, Path: pendingPath, Trigger: "archived",
			Result: &conversationv1.OwnedWorktreeCleanupResult{Outcome: "removed"},
		},
	))
	if err != nil || reported.Msg.GetEntry().GetCleanup().GetState() != "removed" {
		t.Fatalf("ReportOwnedWorktreeCleanup = %+v, %v", reported, err)
	}
	if _, err := server.client.ReportOwnedWorktreeCleanup(ctx, connect.NewRequest(
		&conversationv1.ReportOwnedWorktreeCleanupRequest{
			TopicId: pendingTopic.Id, Path: pendingPath, Trigger: "bogus",
			Result: &conversationv1.OwnedWorktreeCleanupResult{Outcome: "removed"},
		},
	)); requireCode(t, err, connect.CodeInvalidArgument) == nil {
		t.Fatal("expected invalid cleanup trigger")
	}

	// Restore: provided restored result clears cleanup; unknown path refuses.
	restore, err := server.client.RestoreOwnedWorktree(ctx, connect.NewRequest(
		&conversationv1.RestoreOwnedWorktreeRequest{
			TopicId: pendingTopic.Id, Path: pendingPath,
			Result: &conversationv1.OwnedWorktreeRestoreResult{Outcome: "restored"},
		},
	))
	if err != nil || restore.Msg.GetResult().GetOutcome() != "restored" {
		t.Fatalf("RestoreOwnedWorktree = %+v, %v", restore, err)
	}
	unknown, err := server.client.RestoreOwnedWorktree(ctx, connect.NewRequest(
		&conversationv1.RestoreOwnedWorktreeRequest{TopicId: pendingTopic.Id, Path: "/work/nope"},
	))
	if err != nil || unknown.Msg.GetResult().GetOutcome() != "refused" {
		t.Fatalf("Restore unknown = %+v, %v", unknown, err)
	}
	// Bob sees no owned worktree from alice's scope.
	bobDiscard, err := bobServer.client.DiscardOwnedWorktree(ctx, connect.NewRequest(
		&conversationv1.DiscardOwnedWorktreeRequest{TopicId: topic.Id, Path: path, Local: true},
	))
	if err != nil || bobDiscard.Msg.GetEntry() != nil {
		t.Fatalf("bob Discard = %+v, %v", bobDiscard, err)
	}

	// Operation transcript reads.
	conversation := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Conversation", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	target := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Target", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	unnamed := createTopicForTest(t, server.client, &conversationv1.TopicCreateInput{
		Title: "Unnamed", Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	apiInsertMessage(t, "c1", conversation.Id, "alice", "user", "see "+target.Id, nil)
	execSQL(t, `INSERT INTO agent_operations (id, user_id, topic_id, status)
		VALUES ('op_read', 'alice', $1, 'running')`, conversation.Id)

	internalPrincipal, er := kernel.NewInternalPrincipal("alice", "")
	if er != nil {
		t.Fatalf("NewInternalPrincipal: %v", er)
	}
	opActor, er := kernel.NewActorContext(internalPrincipal,
		kernel.WithHeteroOperationID("op_read"),
		kernel.WithHeteroCapabilities(kernel.CapHeteroIngest),
	)
	if er != nil {
		t.Fatalf("NewActorContext internal: %v", er)
	}
	opServer := startTopicServer(t, testDB, opActor)
	opTranscript, err := opServer.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: conversation.Id},
	))
	if err != nil || opTranscript.Msg.GetTopic().GetId() != conversation.Id {
		t.Fatalf("GetTopicTranscriptOperation own = %+v, %v", opTranscript, err)
	}
	namedTranscript, err := opServer.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: target.Id},
	))
	if err != nil || namedTranscript.Msg.GetTopic().GetId() != target.Id {
		t.Fatalf("GetTopicTranscriptOperation named = %+v, %v", namedTranscript, err)
	}
	if _, err := opServer.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: unnamed.Id},
	)); requireCode(t, err, connect.CodePermissionDenied) == nil {
		t.Fatal("expected unnamed operation transcript PermissionDenied")
	}

	// Browser actor and internal actor without operation id are rejected.
	if _, err := server.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: conversation.Id},
	)); requireCode(t, err, connect.CodeUnauthenticated) == nil {
		t.Fatal("expected browser actor unauthenticated")
	}
	noOpPrincipal, _ := kernel.NewInternalPrincipal("alice", "")
	noOpActor, _ := kernel.NewActorContext(noOpPrincipal,
		kernel.WithHeteroCapabilities(kernel.CapHeteroIngest))
	noOpServer := startTopicServer(t, testDB, noOpActor)
	if _, err := noOpServer.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: conversation.Id},
	)); requireCode(t, err, connect.CodeUnauthenticated) == nil {
		t.Fatal("expected missing operation id unauthenticated")
	}
	noCapPrincipal, _ := kernel.NewInternalPrincipal("alice", "")
	noCapActor, _ := kernel.NewActorContext(noCapPrincipal, kernel.WithHeteroOperationID("op_read"))
	noCapServer := startTopicServer(t, testDB, noCapActor)
	if _, err := noCapServer.client.GetTopicTranscriptOperation(ctx, connect.NewRequest(
		&conversationv1.GetTopicTranscriptOperationRequest{TopicId: conversation.Id},
	)); requireCode(t, err, connect.CodePermissionDenied) == nil {
		t.Fatal("expected missing capability PermissionDenied")
	}
}
