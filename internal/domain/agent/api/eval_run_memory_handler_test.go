package api_test

import (
	"math"
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentEvalHandlerExperimentRunTopicMemoryFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_eval_api_a1", "alice", nil, "private", "eval-api-a1", false)
	insertRawAgent(t, "agt_eval_api_a2", "alice", nil, "private", "eval-api-a2", false)
	insertRawAgent(t, "agt_eval_api_bob", "bob", nil, "private", "eval-api-bob", false)
	insertTopic(t, "topic_api_1", "alice", nil, strPtr("agt_eval_api_a1"), nil)
	insertTopic(t, "topic_api_2", "alice", nil, strPtr("agt_eval_api_a1"), nil)
	insertTopic(t, "topic_api_bob", "bob", nil, strPtr("agt_eval_api_bob"), nil)
	insertEvalAPIThread(t, "thd_api_1", "topic_api_1", "alice", nil)

	clock := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	createBench := func(identifier, name string) *agentv1.AgentEvalBenchmark {
		t.Helper()
		resp, err := alice.client.CreateBenchmark(ctx, connect.NewRequest(
			&agentv1.CreateBenchmarkRequest{
				Identifier: identifier, Name: name, Rubrics: mustValue(t, []any{}),
			}))
		if err != nil {
			t.Fatalf("CreateBenchmark %s: %v", identifier, err)
		}
		return resp.Msg.GetBenchmark()
	}
	benchmarkOne := createBench("eval-api-bench-1", "Eval Bench 1")
	benchmarkTwo := createBench("eval-api-bench-2", "Eval Bench 2")
	datasetResp, err := alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			BenchmarkId: strPtr(benchmarkOne.GetId()),
			Identifier:  "eval-api-dataset",
			Name:        "Eval API Dataset",
		}))
	if err != nil {
		t.Fatalf("CreateDataset: %v", err)
	}
	dataset := datasetResp.Msg.GetDataset()
	caseOneResp, err := alice.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId: dataset.GetId(),
			Content:   mustValue(t, map[string]any{"input": "first"}),
			SortOrder: apiInt32Ptr(1),
		}))
	if err != nil {
		t.Fatalf("CreateTestCase one: %v", err)
	}
	caseTwoResp, err := alice.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId: dataset.GetId(),
			Content:   mustValue(t, map[string]any{"input": "second"}),
			SortOrder: apiInt32Ptr(2),
		}))
	if err != nil {
		t.Fatalf("CreateTestCase two: %v", err)
	}
	caseOne := caseOneResp.Msg.GetTestCase()
	caseTwo := caseTwoResp.Msg.GetTestCase()

	createExperiment, err := alice.client.CreateExperiment(ctx, connect.NewRequest(
		&agentv1.CreateExperimentRequest{
			Id:           strPtr("exp_api_1"),
			Name:         "Experiment API",
			Description:  strPtr("initial"),
			Metadata:     mustValue(t, map[string]any{"owner": "alice"}),
			BenchmarkIds: []string{benchmarkOne.GetId()},
		}))
	if err != nil || !createExperiment.Msg.GetCreated() ||
		len(createExperiment.Msg.GetBenchmarks()) != 1 ||
		createExperiment.Msg.GetExperiment().GetId() != "exp_api_1" {
		t.Fatalf("CreateExperiment = %#v err=%v", createExperiment.Msg, err)
	}
	replayExperiment, err := alice.client.CreateExperiment(ctx, connect.NewRequest(
		&agentv1.CreateExperimentRequest{
			Id: strPtr("exp_api_1"), Name: "Replay",
			BenchmarkIds: []string{benchmarkTwo.GetId()},
		}))
	if err != nil || replayExperiment.Msg.GetCreated() ||
		replayExperiment.Msg.GetExperiment().GetId() != "exp_api_1" {
		t.Fatalf("CreateExperiment replay = %#v err=%v", replayExperiment.Msg, err)
	}
	_, err = bob.client.CreateExperiment(ctx, connect.NewRequest(
		&agentv1.CreateExperimentRequest{
			Id: strPtr("exp_api_1"), Name: "Bob Collision",
			BenchmarkIds: []string{benchmarkOne.GetId()},
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = bob.client.GetExperiment(ctx, connect.NewRequest(
		&agentv1.GetExperimentRequest{Id: "exp_api_1"}))
	requireCode(t, err, connect.CodeNotFound)

	addBenchmark, err := alice.client.AddExperimentBenchmark(ctx, connect.NewRequest(
		&agentv1.AddExperimentBenchmarkRequest{
			ExperimentId: "exp_api_1", BenchmarkId: benchmarkTwo.GetId(),
		}))
	if err != nil || !addBenchmark.Msg.GetCreated() ||
		addBenchmark.Msg.GetBenchmark().GetBenchmarkId() != benchmarkTwo.GetId() {
		t.Fatalf("AddExperimentBenchmark = %#v err=%v", addBenchmark.Msg, err)
	}
	replayAdd, err := alice.client.AddExperimentBenchmark(ctx, connect.NewRequest(
		&agentv1.AddExperimentBenchmarkRequest{
			ExperimentId: "exp_api_1", BenchmarkId: benchmarkTwo.GetId(),
		}))
	if err != nil || replayAdd.Msg.GetCreated() {
		t.Fatalf("AddExperimentBenchmark replay = %#v err=%v", replayAdd.Msg, err)
	}
	detailBeforeRun, err := alice.client.GetExperiment(ctx, connect.NewRequest(
		&agentv1.GetExperimentRequest{Id: "exp_api_1"}))
	if err != nil || len(detailBeforeRun.Msg.GetBenchmarks()) != 2 ||
		len(detailBeforeRun.Msg.GetDatasets()) != 1 ||
		len(detailBeforeRun.Msg.GetRuns()) != 0 {
		t.Fatalf("GetExperiment detail = %#v err=%v", detailBeforeRun.Msg, err)
	}
	updatedExperiment, err := alice.client.UpdateExperiment(ctx, connect.NewRequest(
		&agentv1.UpdateExperimentRequest{
			Id:          "exp_api_1",
			Name:        strPtr("Experiment Renamed"),
			Description: &agentv1.EvalNullableString{},
			Metadata: &agentv1.EvalNullableValue{
				Value: mustValue(t, map[string]any{"owner": "alice", "tier": 2}),
			},
			BenchmarkIds: &agentv1.EvalNullableStringList{
				Values: []string{benchmarkOne.GetId(), benchmarkTwo.GetId()},
			},
		}))
	if err != nil || updatedExperiment.Msg.GetExperiment().GetName() != "Experiment Renamed" ||
		updatedExperiment.Msg.GetExperiment().GetDescription() != "" ||
		len(updatedExperiment.Msg.GetBenchmarks()) != 2 {
		t.Fatalf("UpdateExperiment = %#v err=%v", updatedExperiment.Msg, err)
	}
	removedBenchmark, err := alice.client.RemoveExperimentBenchmark(ctx, connect.NewRequest(
		&agentv1.RemoveExperimentBenchmarkRequest{
			ExperimentId: "exp_api_1", BenchmarkId: benchmarkTwo.GetId(),
		}))
	if err != nil || !removedBenchmark.Msg.GetRemoved() {
		t.Fatalf("RemoveExperimentBenchmark = %#v err=%v", removedBenchmark.Msg, err)
	}
	removedAgain, err := alice.client.RemoveExperimentBenchmark(ctx, connect.NewRequest(
		&agentv1.RemoveExperimentBenchmarkRequest{
			ExperimentId: "exp_api_1", BenchmarkId: benchmarkTwo.GetId(),
		}))
	if err != nil || removedAgain.Msg.GetRemoved() {
		t.Fatalf("RemoveExperimentBenchmark replay = %#v err=%v", removedAgain.Msg, err)
	}
	experimentList, err := alice.client.ListExperiments(ctx, connect.NewRequest(
		&agentv1.ListExperimentsRequest{Keyword: strPtr("renamed"), Limit: 10}))
	if err != nil || experimentList.Msg.GetTotal() != 1 ||
		experimentList.Msg.GetItems()[0].GetId() != "exp_api_1" {
		t.Fatalf("ListExperiments = %#v err=%v", experimentList.Msg, err)
	}

	createRunRequest := &agentv1.CreateRunRequest{
		Id:            strPtr("run_api_1"),
		DatasetId:     dataset.GetId(),
		TargetAgentId: strPtr("agt_eval_api_a1"),
		Name:          strPtr("Run API"),
		Status:        agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE,
		Config:        mustValue(t, map[string]any{"k": 1, "maxSteps": 10}),
		ExperimentId:  strPtr("exp_api_1"),
	}
	createRunResp, err := alice.client.CreateRun(ctx, connect.NewRequest(createRunRequest))
	if err != nil || !createRunResp.Msg.GetCreated() {
		t.Fatalf("CreateRun = %#v err=%v", createRunResp.Msg, err)
	}
	run := createRunResp.Msg.GetRun()
	if run.GetId() != "run_api_1" || run.GetStatus() !=
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE ||
		run.GetTargetAgentId() != "agt_eval_api_a1" ||
		run.GetExperimentId() != "exp_api_1" ||
		evalValueMap(t, run.GetConfig())["maxSteps"] != float64(10) {
		t.Fatalf("created run = %#v", run)
	}
	if gotRun, err := alice.client.GetRun(ctx, connect.NewRequest(
		&agentv1.GetRunRequest{Id: run.GetId()})); err != nil ||
		gotRun.Msg.GetRun().GetDatasetId() != dataset.GetId() {
		t.Fatalf("GetRun = %#v err=%v", gotRun.Msg, err)
	}
	replayRun, err := alice.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			Id:            strPtr("run_api_1"),
			DatasetId:     dataset.GetId(),
			TargetAgentId: strPtr("agt_eval_api_a1"),
			Name:          strPtr("Ignored Name"),
			Status:        agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE,
			Config:        mustValue(t, map[string]any{"k": 1, "maxSteps": 10}),
			ExperimentId:  strPtr("exp_api_1"),
		}))
	if err != nil || replayRun.Msg.GetCreated() ||
		replayRun.Msg.GetRun().GetId() != "run_api_1" {
		t.Fatalf("CreateRun replay = %#v err=%v", replayRun.Msg, err)
	}
	_, err = alice.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			Id:            strPtr("run_api_1"),
			DatasetId:     dataset.GetId(),
			TargetAgentId: strPtr("agt_eval_api_a1"),
			Status:        agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE,
			Config:        mustValue(t, map[string]any{"k": 2}),
			ExperimentId:  strPtr("exp_api_1"),
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = alice.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			DatasetId:     dataset.GetId(),
			TargetAgentId: strPtr("agt_eval_api_bob"),
		}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.GetRun(ctx, connect.NewRequest(
		&agentv1.GetRunRequest{Id: "run_api_1"}))
	requireCode(t, err, connect.CodeNotFound)

	updatedRun, err := alice.client.UpdateRun(ctx, connect.NewRequest(
		&agentv1.UpdateRunRequest{
			Id:            "run_api_1",
			Name:          &agentv1.EvalNullableString{Value: strPtr("Run Renamed")},
			TargetAgentId: &agentv1.EvalNullableString{Value: strPtr("agt_eval_api_a2")},
			Config:        &agentv1.EvalNullableValue{Value: mustValue(t, map[string]any{"k": 3})},
		}))
	if err != nil || updatedRun.Msg.GetRun().GetName() != "Run Renamed" ||
		updatedRun.Msg.GetRun().GetTargetAgentId() != "agt_eval_api_a2" ||
		evalValueMap(t, updatedRun.Msg.GetRun().GetConfig())["k"] != float64(3) {
		t.Fatalf("UpdateRun = %#v err=%v", updatedRun.Msg, err)
	}
	runningResp, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:             "run_api_1",
			Status:         agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING,
			ExpectedStatus: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_IDLE.Enum(),
		}))
	if err != nil || runningResp.Msg.GetIdempotent() ||
		runningResp.Msg.GetRun().GetStatus() !=
			agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING ||
		!runningResp.Msg.GetRun().GetStartedAt().AsTime().Equal(clock) {
		t.Fatalf("UpdateRunStatus running = %#v err=%v", runningResp.Msg, err)
	}
	completedResp, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     "run_api_1",
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED,
			Metrics: &agentv1.EvalNullableValue{
				Value: mustValue(t, map[string]any{"totalCases": 2, "passRate": 0.5}),
			},
		}))
	if err != nil || completedResp.Msg.GetIdempotent() ||
		completedResp.Msg.GetRun().GetStatus() !=
			agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED ||
		evalValueMap(t, completedResp.Msg.GetRun().GetMetrics())["totalCases"] != float64(2) {
		t.Fatalf("UpdateRunStatus completed = %#v err=%v", completedResp.Msg, err)
	}
	_, err = alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     "run_api_1",
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING,
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	idempotentResp, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     "run_api_1",
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED,
		}))
	if err != nil || !idempotentResp.Msg.GetIdempotent() {
		t.Fatalf("UpdateRunStatus idempotent = %#v err=%v", idempotentResp.Msg, err)
	}
	if _, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     "run_api_1",
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_PENDING,
		})); err != nil {
		t.Fatalf("UpdateRunStatus reopen pending: %v", err)
	}
	_, err = alice.client.UpdateRun(ctx, connect.NewRequest(
		&agentv1.UpdateRunRequest{
			Id:        "run_api_1",
			DatasetId: &agentv1.EvalNullableString{Value: strPtr(dataset.GetId())},
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	for _, status := range []agentv1.AgentEvalRunStatus{
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING,
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_ABORTED,
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_PENDING,
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_RUNNING,
		agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_COMPLETED,
	} {
		if _, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
			&agentv1.UpdateRunStatusRequest{Id: "run_api_1", Status: status})); err != nil {
			t.Fatalf("UpdateRunStatus %s: %v", status, err)
		}
	}

	createTopicOne, err := alice.client.CreateRunTopic(ctx, connect.NewRequest(
		&agentv1.CreateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1", TestCaseId: caseOne.GetId(),
		}))
	if err != nil || createTopicOne.Msg.GetRunTopic().GetStatus() !=
		agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PENDING {
		t.Fatalf("CreateRunTopic = %#v err=%v", createTopicOne.Msg, err)
	}
	if gotTopic, err := alice.client.GetRunTopic(ctx, connect.NewRequest(
		&agentv1.GetRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1",
		})); err != nil || gotTopic.Msg.GetRunTopic().GetTestCaseId() != caseOne.GetId() {
		t.Fatalf("GetRunTopic = %#v err=%v", gotTopic.Msg, err)
	}
	_, err = alice.client.CreateRunTopic(ctx, connect.NewRequest(
		&agentv1.CreateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1", TestCaseId: caseOne.GetId(),
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	if _, err := alice.client.CreateRunTopic(ctx, connect.NewRequest(
		&agentv1.CreateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_2", TestCaseId: caseTwo.GetId(),
		})); err != nil {
		t.Fatalf("CreateRunTopic second: %v", err)
	}
	runTopicList, err := alice.client.ListRunTopics(ctx, connect.NewRequest(
		&agentv1.ListRunTopicsRequest{RunId: strPtr("run_api_1"), Limit: 10}))
	if err != nil || runTopicList.Msg.GetTotal() != 2 ||
		len(runTopicList.Msg.GetItems()) != 2 ||
		runTopicList.Msg.GetItems()[0].GetTestCaseId() != caseOne.GetId() {
		t.Fatalf("ListRunTopics = %#v err=%v", runTopicList.Msg, err)
	}
	_, err = alice.client.UpdateRunTopic(ctx, connect.NewRequest(
		&agentv1.UpdateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1",
			Status: agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_RUNNING.Enum(),
		}))
	if err != nil {
		t.Fatalf("UpdateRunTopic running: %v", err)
	}
	passedTopic, err := alice.client.UpdateRunTopic(ctx, connect.NewRequest(
		&agentv1.UpdateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1",
			Status: agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PASSED.Enum(),
			Score:  &agentv1.EvalNullableDouble{Value: apiFloat64Ptr(0.9)},
			Passed: &agentv1.EvalNullableBool{Value: boolPtr(true)},
			EvalResult: &agentv1.EvalNullableValue{
				Value: mustValue(t, map[string]any{"reason": "matched"}),
			},
		}))
	if err != nil || passedTopic.Msg.GetRunTopic().GetStatus() !=
		agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PASSED ||
		math.Abs(passedTopic.Msg.GetRunTopic().GetScore()-0.9) > 1e-6 ||
		!passedTopic.Msg.GetRunTopic().GetPassed() ||
		evalValueMap(t, passedTopic.Msg.GetRunTopic().GetEvalResult())["reason"] != "matched" {
		t.Fatalf("UpdateRunTopic passed = %#v err=%v", passedTopic.Msg, err)
	}
	_, err = alice.client.UpdateRunTopic(ctx, connect.NewRequest(
		&agentv1.UpdateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1",
			Status: agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_PENDING.Enum(),
		}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if _, err := alice.client.UpdateRunTopic(ctx, connect.NewRequest(
		&agentv1.UpdateRunTopicRequest{
			RunId: "run_api_1", TopicId: "topic_api_1",
			Status: agentv1.AgentEvalRunTopicStatus_AGENT_EVAL_RUN_TOPIC_STATUS_FAILED.Enum(),
			Passed: &agentv1.EvalNullableBool{Value: boolPtr(false)},
		})); err != nil {
		t.Fatalf("UpdateRunTopic rejudge failed: %v", err)
	}
	runResults, err := alice.client.GetRunResults(ctx, connect.NewRequest(
		&agentv1.GetRunResultsRequest{Id: "run_api_1"}))
	if err != nil || runResults.Msg.GetTotal() != 2 ||
		len(runResults.Msg.GetItems()) != 2 ||
		runResults.Msg.GetRun().GetId() != "run_api_1" {
		t.Fatalf("GetRunResults = %#v err=%v", runResults.Msg, err)
	}
	_, err = bob.client.GetRunResults(ctx, connect.NewRequest(
		&agentv1.GetRunResultsRequest{Id: "run_api_1"}))
	requireCode(t, err, connect.CodeNotFound)

	memoryResp, err := alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId:       "run_api_1",
			TopicId:     strPtr("topic_api_1"),
			ThreadId:    strPtr("thd_api_1"),
			AttemptId:   "run_api_1:topic_api_1:thd_api_1",
			Layer:       agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_IDENTITY,
			Source:      agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			FixtureHash: strPtr("hash-api"),
			Title:       strPtr("Identity memory"),
			Summary:     strPtr("Prefers concise answers"),
			Tags:        mustValue(t, []any{"identity", "tone"}),
			Payload:     mustValue(t, map[string]any{"identity": map[string]any{"name": "Alice"}}),
			Embedding:   evalFloat64Slice(0.5, 1024),
			CapturedAt:  apiTS(clock.Add(time.Minute)),
			Metadata:    mustValue(t, map[string]any{"source": "api"}),
		}))
	if err != nil {
		t.Fatalf("CreateMemory: %v", err)
	}
	memory := memoryResp.Msg.GetMemory()
	if memory.GetId() == "" || len(memory.GetEmbedding()) != 1024 ||
		memory.GetEmbedding()[0] != 0.5 ||
		memory.GetTags().GetListValue().GetValues()[0].GetStringValue() != "identity" ||
		evalValueMap(t, memory.GetPayload())["identity"] == nil ||
		!memory.GetCapturedAt().AsTime().Equal(clock.Add(time.Minute)) {
		t.Fatalf("created memory = %#v", memory)
	}
	if gotMemory, err := alice.client.GetMemory(ctx, connect.NewRequest(
		&agentv1.GetMemoryRequest{Id: memory.GetId()})); err != nil ||
		gotMemory.Msg.GetMemory().GetAttemptId() != "run_api_1:topic_api_1:thd_api_1" {
		t.Fatalf("GetMemory = %#v err=%v", gotMemory.Msg, err)
	}
	_, err = alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId: "run_api_1", AttemptId: "bad-layer",
			Source:  agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			Payload: mustValue(t, map[string]any{}),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId: "run_api_1", AttemptId: "bad-embedding",
			Layer:     agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source:    agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			Payload:   mustValue(t, map[string]any{}),
			Embedding: []float64{1, 2, 3},
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId: "run_api_1", AttemptId: "missing-payload",
			Layer:  agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source: agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	secondMemoryResp, err := alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId:      "run_api_1",
			TopicId:    strPtr("topic_api_2"),
			AttemptId:  "run_api_1:topic_api_2",
			Layer:      agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source:     agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_FIXTURE,
			Title:      strPtr("Second memory"),
			Payload:    mustValue(t, map[string]any{"context": "note"}),
			CapturedAt: apiTS(clock.Add(2 * time.Minute)),
		}))
	if err != nil {
		t.Fatalf("CreateMemory second: %v", err)
	}
	secondMemory := secondMemoryResp.Msg.GetMemory()
	memories, err := alice.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{RunId: strPtr("run_api_1"), Limit: 10}))
	if err != nil || memories.Msg.GetTotal() != 2 ||
		len(memories.Msg.GetItems()) != 2 ||
		memories.Msg.GetItems()[0].GetId() != memory.GetId() {
		t.Fatalf("ListMemories = %#v err=%v", memories.Msg, err)
	}
	identityMemories, err := alice.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{
			RunId: strPtr("run_api_1"),
			Layer: agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_IDENTITY.Enum(),
		}))
	if err != nil || identityMemories.Msg.GetTotal() != 1 ||
		identityMemories.Msg.GetItems()[0].GetId() != memory.GetId() {
		t.Fatalf("ListMemories layer = %#v err=%v", identityMemories.Msg, err)
	}
	updatedMemory, err := alice.client.UpdateMemory(ctx, connect.NewRequest(
		&agentv1.UpdateMemoryRequest{
			Id:        memory.GetId(),
			Title:     &agentv1.EvalNullableString{Value: strPtr("Updated identity")},
			Tags:      &agentv1.EvalNullableValue{Value: mustValue(t, []any{"updated"})},
			Embedding: &agentv1.EvalNullableDoubleList{},
			RemovedReason: &agentv1.EvalNullableString{
				Value: strPtr("removed by user"),
			},
		}))
	if err != nil || updatedMemory.Msg.GetMemory().GetTitle() != "Updated identity" ||
		len(updatedMemory.Msg.GetMemory().GetEmbedding()) != 0 ||
		updatedMemory.Msg.GetMemory().GetRemovedReason() != "removed by user" {
		t.Fatalf("UpdateMemory = %#v err=%v", updatedMemory.Msg, err)
	}
	visibleMemories, err := alice.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{RunId: strPtr("run_api_1")}))
	if err != nil || visibleMemories.Msg.GetTotal() != 1 ||
		visibleMemories.Msg.GetItems()[0].GetId() != secondMemory.GetId() {
		t.Fatalf("ListMemories default removed filter = %#v err=%v", visibleMemories.Msg, err)
	}
	allMemories, err := alice.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{
			RunId: strPtr("run_api_1"), IncludeRemoved: boolPtr(true),
		}))
	if err != nil || allMemories.Msg.GetTotal() != 2 {
		t.Fatalf("ListMemories include removed = %#v err=%v", allMemories.Msg, err)
	}
	_, err = bob.client.GetMemory(ctx, connect.NewRequest(
		&agentv1.GetMemoryRequest{Id: memory.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.DeleteMemory(ctx, connect.NewRequest(
		&agentv1.DeleteMemoryRequest{Id: secondMemory.GetId()})); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(
		&agentv1.GetMemoryRequest{Id: secondMemory.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Experiment deletion with runs refuses active runs and then cascades.
	sourceDatasetResp, err := alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			BenchmarkId:        strPtr(benchmarkOne.GetId()),
			SourceExperimentId: strPtr("exp_api_1"),
			Identifier:         "eval-api-source",
			Name:               "Source Dataset",
		}))
	if err != nil {
		t.Fatalf("CreateDataset source: %v", err)
	}
	activeRunResp, err := alice.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			Id:           strPtr("run_api_active"),
			DatasetId:    sourceDatasetResp.Msg.GetDataset().GetId(),
			Status:       agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_PENDING,
			ExperimentId: strPtr("exp_api_1"),
		}))
	if err != nil {
		t.Fatalf("CreateRun active: %v", err)
	}
	experimentRunsPage, err := alice.client.ListRuns(ctx, connect.NewRequest(
		&agentv1.ListRunsRequest{
			ExperimentId: strPtr("exp_api_1"), Limit: 1, Offset: 1,
		}))
	if err != nil || experimentRunsPage.Msg.GetTotal() != 2 ||
		len(experimentRunsPage.Msg.GetItems()) != 1 ||
		experimentRunsPage.Msg.GetItems()[0].GetId() != "run_api_1" {
		t.Fatalf("ListRuns experiment page = %#v err=%v", experimentRunsPage.Msg, err)
	}
	_, err = alice.client.DeleteExperiment(ctx, connect.NewRequest(
		&agentv1.DeleteExperimentRequest{Id: "exp_api_1", DeleteRuns: true}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if _, err := alice.client.UpdateRunStatus(ctx, connect.NewRequest(
		&agentv1.UpdateRunStatusRequest{
			Id:     activeRunResp.Msg.GetRun().GetId(),
			Status: agentv1.AgentEvalRunStatus_AGENT_EVAL_RUN_STATUS_ABORTED,
		})); err != nil {
		t.Fatalf("abort run: %v", err)
	}
	if _, err := alice.client.DeleteExperiment(ctx, connect.NewRequest(
		&agentv1.DeleteExperimentRequest{Id: "exp_api_1", DeleteRuns: true})); err != nil {
		t.Fatalf("DeleteExperiment with runs: %v", err)
	}
	_, err = alice.client.GetRun(ctx, connect.NewRequest(
		&agentv1.GetRunRequest{Id: "run_api_active"}))
	requireCode(t, err, connect.CodeNotFound)
	sourceDatasetAfter, err := alice.client.GetDataset(ctx, connect.NewRequest(
		&agentv1.GetDatasetRequest{Id: sourceDatasetResp.Msg.GetDataset().GetId()}))
	if err != nil || sourceDatasetAfter.Msg.GetDataset().GetSourceExperimentId() != "" {
		t.Fatalf("source dataset after experiment delete = %#v err=%v",
			sourceDatasetAfter.Msg, err)
	}

	// Dataset deletion cascades runs, run topics and memories.
	if _, err := alice.client.DeleteDataset(ctx, connect.NewRequest(
		&agentv1.DeleteDatasetRequest{Id: dataset.GetId()})); err != nil {
		t.Fatalf("DeleteDataset cascade: %v", err)
	}
	_, err = alice.client.GetRun(ctx, connect.NewRequest(
		&agentv1.GetRunRequest{Id: "run_api_1"}))
	requireCode(t, err, connect.CodeNotFound)
	if countRows(t, `SELECT count(*) FROM agent_eval_run_topics WHERE run_id = 'run_api_1'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_memories WHERE run_id = 'run_api_1'`) != 0 {
		t.Fatalf("DeleteDataset left run topic or memory rows")
	}

	// Run deletion cascades its run topics and memories.
	runDeleteDatasetResp, err := alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			Identifier: "eval-api-run-delete", Name: "Run Delete Dataset",
		}))
	if err != nil {
		t.Fatalf("CreateDataset run delete: %v", err)
	}
	runDeleteDataset := runDeleteDatasetResp.Msg.GetDataset()
	runDeleteCaseResp, err := alice.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId: runDeleteDataset.GetId(),
			Content:   mustValue(t, map[string]any{"input": "delete"}),
			SortOrder: apiInt32Ptr(1),
		}))
	if err != nil {
		t.Fatalf("CreateTestCase run delete: %v", err)
	}
	runDeleteResp, err := alice.client.CreateRun(ctx, connect.NewRequest(
		&agentv1.CreateRunRequest{
			Id: strPtr("run_api_delete"), DatasetId: runDeleteDataset.GetId(),
		}))
	if err != nil {
		t.Fatalf("CreateRun delete: %v", err)
	}
	if _, err := alice.client.CreateRunTopic(ctx, connect.NewRequest(
		&agentv1.CreateRunTopicRequest{
			RunId:      runDeleteResp.Msg.GetRun().GetId(),
			TopicId:    "topic_api_1",
			TestCaseId: runDeleteCaseResp.Msg.GetTestCase().GetId(),
		})); err != nil {
		t.Fatalf("CreateRunTopic run delete: %v", err)
	}
	if _, err := alice.client.CreateMemory(ctx, connect.NewRequest(
		&agentv1.CreateMemoryRequest{
			RunId:     runDeleteResp.Msg.GetRun().GetId(),
			AttemptId: "delete-me",
			Layer:     agentv1.AgentEvalMemoryLayer_AGENT_EVAL_MEMORY_LAYER_CONTEXT,
			Source:    agentv1.AgentEvalMemorySource_AGENT_EVAL_MEMORY_SOURCE_AGENT,
			Payload:   mustValue(t, map[string]any{"k": "v"}),
		})); err != nil {
		t.Fatalf("CreateMemory run delete: %v", err)
	}
	if _, err := alice.client.DeleteRun(ctx, connect.NewRequest(
		&agentv1.DeleteRunRequest{Id: runDeleteResp.Msg.GetRun().GetId()})); err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM agent_eval_run_topics WHERE run_id = 'run_api_delete'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_memories WHERE run_id = 'run_api_delete'`) != 0 {
		t.Fatalf("DeleteRun left run topic or memory rows")
	}

	if empty, err := alice.client.ListRuns(ctx, connect.NewRequest(
		&agentv1.ListRunsRequest{DatasetId: strPtr(runDeleteDataset.GetId())})); err != nil ||
		empty.Msg.GetTotal() != 0 || len(empty.Msg.GetItems()) != 0 {
		t.Fatalf("ListRuns empty = %#v err=%v", empty.Msg, err)
	}
	if empty, err := alice.client.ListMemories(ctx, connect.NewRequest(
		&agentv1.ListMemoriesRequest{RunId: strPtr("missing_run")})); err != nil ||
		empty.Msg.GetTotal() != 0 || len(empty.Msg.GetItems()) != 0 {
		t.Fatalf("ListMemories empty = %#v err=%v", empty.Msg, err)
	}
}
