package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentEvalHandlerWorkspaceScopeAndPermissions(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "viewer")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "viewer", "viewer")
	insertRawAgent(t, "agt_eval_ws", "alice", strPtr(wsOne), "public", "eval-ws", false)
	insertTopic(t, "topic_eval_ws", "alice", strPtr(wsOne),
		strPtr("agt_eval_ws"), strPtr("public"))
	insertEvalAPIThread(t, "thd_eval_ws", "topic_eval_ws", "alice", strPtr(wsOne))

	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	aliceWS := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	viewerWS := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "viewer", wsOne), opts...)
	bobWS := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	alicePersonal := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bobPersonal := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	// Identifiers are unique per scope; the same identifier is valid in
	// personal and workspace scopes.
	personalBench, err := alicePersonal.client.CreateBenchmark(ctx, connect.NewRequest(
		&agentv1.CreateBenchmarkRequest{
			Identifier: "shared-eval-id", Name: "Personal Bench",
			Rubrics: mustValue(t, []any{}),
		}))
	if err != nil {
		t.Fatalf("personal CreateBenchmark: %v", err)
	}
	wsBenchResp, err := aliceWS.client.CreateBenchmark(ctx, connect.NewRequest(
		&agentv1.CreateBenchmarkRequest{
			Identifier: "shared-eval-id", Name: "Workspace Bench",
			Rubrics: mustValue(t, []any{}),
		}))
	if err != nil {
		t.Fatalf("workspace CreateBenchmark: %v", err)
	}
	wsBench := wsBenchResp.Msg.GetBenchmark()
	if wsBench.GetWorkspaceId() != wsOne || wsBench.GetUserId() != "alice" {
		t.Fatalf("workspace benchmark = %#v", wsBench)
	}
	if personalBench.Msg.GetBenchmark().GetWorkspaceId() != "" {
		t.Fatalf("personal benchmark workspace = %#v", personalBench.Msg.GetBenchmark())
	}
	if _, err := alicePersonal.client.GetBenchmark(ctx, connect.NewRequest(
		&agentv1.GetBenchmarkRequest{Id: wsBench.GetId()})); err == nil {
		t.Fatalf("personal scope saw workspace benchmark")
	}
	if _, err := bobPersonal.client.GetBenchmark(ctx, connect.NewRequest(
		&agentv1.GetBenchmarkRequest{Id: wsBench.GetId()})); err == nil {
		t.Fatalf("bob personal scope saw workspace benchmark")
	}

	envResp, err := aliceWS.client.CreateEnvironment(ctx, connect.NewRequest(
		&agentv1.CreateEnvironmentRequest{
			Name:   "Workspace Environment",
			Config: mustValue(t, map[string]any{"timezone": "UTC"}),
		}))
	if err != nil {
		t.Fatalf("workspace CreateEnvironment: %v", err)
	}
	environment := envResp.Msg.GetEnvironment()
	datasetResp, err := aliceWS.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			BenchmarkId: strPtr(wsBench.GetId()),
			Identifier:  "shared-eval-id",
			Name:        "Workspace Dataset",
		}))
	if err != nil {
		t.Fatalf("workspace CreateDataset: %v", err)
	}
	dataset := datasetResp.Msg.GetDataset()
	caseResp, err := aliceWS.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId:     dataset.GetId(),
			EnvironmentId: strPtr(environment.GetId()),
			Content:       mustValue(t, map[string]any{"input": "workspace"}),
			SortOrder:     apiInt32Ptr(1),
		}))
	if err != nil {
		t.Fatalf("workspace CreateTestCase: %v", err)
	}
	testCase := caseResp.Msg.GetTestCase()
	experimentResp, err := aliceWS.client.CreateExperiment(ctx, connect.NewRequest(
		&agentv1.CreateExperimentRequest{
			Name: "Workspace Experiment", BenchmarkIds: []string{wsBench.GetId()},
		}))
	if err != nil {
		t.Fatalf("workspace CreateExperiment: %v", err)
	}
	experiment := experimentResp.Msg.GetExperiment()
	runResp, err := aliceWS.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			Id:            strPtr("run_eval_ws"),
			DatasetId:     dataset.GetId(),
			TargetAgentId: strPtr("agt_eval_ws"),
			ExperimentId:  strPtr(experiment.GetId()),
			Status:        agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE,
		}))
	if err != nil {
		t.Fatalf("workspace CreateRun: %v", err)
	}
	run := runResp.Msg.GetRun()
	if run.GetWorkspaceId() != wsOne || run.GetUserId() != "alice" {
		t.Fatalf("workspace run = %#v", run)
	}
	if _, err := aliceWS.client.CreateRunTopic(ctx, connect.NewRequest(
		&agentv1.CreateRunTopicRequest{
			RunId: run.GetId(), TopicId: "topic_eval_ws", TestCaseId: testCase.GetId(),
		})); err != nil {
		t.Fatalf("workspace CreateRunTopic: %v", err)
	}
	memoryResp, err := aliceWS.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId: run.GetId(), TopicId: strPtr("topic_eval_ws"),
			ThreadId: strPtr("thd_eval_ws"), AttemptId: "run_eval_ws_attempt",
			Layer:   agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source:  agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			Payload: mustValue(t, map[string]any{"ctx": "workspace"}),
		}))
	if err != nil {
		t.Fatalf("workspace CreateMemory: %v", err)
	}
	memory := memoryResp.Msg.GetMemory()
	if memory.GetWorkspaceId() != wsOne {
		t.Fatalf("workspace memory = %#v", memory)
	}

	// Viewers may read workspace rows.
	if _, err := viewerWS.client.GetBenchmark(ctx, connect.NewRequest(
		&agentv1.GetBenchmarkRequest{Id: wsBench.GetId()})); err != nil {
		t.Fatalf("viewer GetBenchmark: %v", err)
	}
	if _, err := viewerWS.client.GetDataset(ctx, connect.NewRequest(
		&agentv1.GetDatasetRequest{Id: dataset.GetId()})); err != nil {
		t.Fatalf("viewer GetDataset: %v", err)
	}
	if _, err := viewerWS.client.GetTestCase(ctx, connect.NewRequest(
		&agentv1.GetTestCaseRequest{Id: testCase.GetId()})); err != nil {
		t.Fatalf("viewer GetTestCase: %v", err)
	}
	viewerRuns, err := viewerWS.client.ListRuns(ctx, connect.NewRequest(
		&agentv1.ListRunsRequest{DatasetId: strPtr(dataset.GetId())}))
	if err != nil || viewerRuns.Msg.GetTotal() != 1 ||
		viewerRuns.Msg.GetItems()[0].GetId() != run.GetId() {
		t.Fatalf("viewer ListRuns = %#v err=%v", viewerRuns.Msg, err)
	}
	if _, err := viewerWS.client.GetRunResults(ctx, connect.NewRequest(
		&agentv1.GetRunResultsRequest{Id: run.GetId()})); err != nil {
		t.Fatalf("viewer GetRunResults: %v", err)
	}
	viewerMemories, err := viewerWS.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{RunId: strPtr(run.GetId())}))
	if err != nil || viewerMemories.Msg.GetTotal() != 1 {
		t.Fatalf("viewer ListMemories = %#v err=%v", viewerMemories.Msg, err)
	}
	if _, err := viewerWS.client.GetExperiment(ctx, connect.NewRequest(
		&agentv1.GetExperimentRequest{Id: experiment.GetId()})); err != nil {
		t.Fatalf("viewer GetExperiment: %v", err)
	}

	// Viewers cannot write.
	_, err = viewerWS.client.CreateBenchmark(ctx, connect.NewRequest(
		&agentv1.CreateBenchmarkRequest{
			Identifier: "viewer-bench", Name: "Viewer Bench",
			Rubrics: mustValue(t, []any{}),
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.UpdateBenchmark(ctx, connect.NewRequest(
		&agentv1.UpdateBenchmarkRequest{Id: wsBench.GetId(), Name: strPtr("Nope")}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.CreateEnvironment(ctx, connect.NewRequest(
		&agentv1.CreateEnvironmentRequest{
			Name: "Viewer Environment", Config: mustValue(t, map[string]any{}),
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId: dataset.GetId(),
			Content:   mustValue(t, map[string]any{"input": "nope"}),
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{DatasetId: dataset.GetId()}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     run.GetId(),
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING,
		}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = viewerWS.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId: run.GetId(), AttemptId: "viewer-attempt",
			Layer:   agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source:  agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			Payload: mustValue(t, map[string]any{}),
		}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Non-members cannot even read the workspace scope.
	_, err = bobWS.client.ListBenchmarks(ctx, connect.NewRequest(
		&agentv1.ListBenchmarksRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.client.GetRun(ctx, connect.NewRequest(
		&agentv1.GetRunRequest{Id: run.GetId()}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bobWS.client.GetMemory(ctx, connect.NewRequest(
		&agentv1.GetMemoryRequest{Id: memory.GetId()}))
	requireCode(t, err, connect.CodePermissionDenied)

	empty, err := viewerWS.client.ListRuns(ctx, connect.NewRequest(
		&agentv1.ListRunsRequest{DatasetId: strPtr("missing_dataset")}))
	if err != nil || empty.Msg.GetTotal() != 0 || len(empty.Msg.GetItems()) != 0 {
		t.Fatalf("workspace empty ListRuns = %#v err=%v", empty.Msg, err)
	}
}
