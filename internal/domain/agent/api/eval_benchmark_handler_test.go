package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentEvalHandlerBenchmarkDatasetEnvironmentAndCases(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startAgentEvalAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	anonymous := startAgentEvalAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)
	nilDB := startAgentEvalAPIServer(t, nil, testActor(t, "alice", ""), opts...)

	_, err := anonymous.client.ListBenchmarks(
		ctx, connect.NewRequest(&agentv1.ListBenchmarksRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	_, err = nilDB.client.CreateBenchmark(
		ctx, connect.NewRequest(&agentv1.CreateBenchmarkRequest{
			Identifier: "nil-db", Name: "Nil DB",
		}))
	requireGenericInternal(t, err)

	createBenchmark := &agentv1.CreateBenchmarkRequest{
		Identifier:   "bench-one",
		Name:         "Benchmark One",
		Description:  strPtr("primary benchmark"),
		Rubrics:      mustValue(t, []any{map[string]any{"id": "r1", "type": "contains"}}),
		ReferenceUrl: strPtr("https://example.test/bench"),
		Metadata:     mustValue(t, map[string]any{"kind": "standard"}),
		IsSystem:     boolPtr(false),
	}
	createdResp, err := alice.client.CreateBenchmark(
		ctx, connect.NewRequest(createBenchmark))
	if err != nil {
		t.Fatalf("CreateBenchmark: %v", err)
	}
	benchmark := createdResp.Msg.GetBenchmark()
	if benchmark.GetId() == "" || benchmark.GetIdentifier() != "bench-one" ||
		benchmark.GetName() != "Benchmark One" ||
		benchmark.GetDescription() != "primary benchmark" ||
		benchmark.GetReferenceUrl() != "https://example.test/bench" ||
		evalValueMap(t, benchmark.GetMetadata())["kind"] != "standard" ||
		benchmark.GetUserId() != "alice" || benchmark.GetWorkspaceId() != "" ||
		benchmark.GetIsSystem() ||
		!benchmark.GetCreatedAt().AsTime().Equal(clock) ||
		len(benchmark.GetRubrics().GetListValue().GetValues()) != 1 {
		t.Fatalf("created benchmark = %#v", benchmark)
	}
	_, err = alice.client.CreateBenchmark(ctx, connect.NewRequest(createBenchmark))
	requireCode(t, err, connect.CodeAlreadyExists)
	_, err = bob.client.GetBenchmark(
		ctx, connect.NewRequest(&agentv1.GetBenchmarkRequest{Id: benchmark.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	execSQL(t, `INSERT INTO agent_eval_benchmarks
		(id, identifier, name, rubrics, is_system, user_id, workspace_id)
		VALUES ('evb_api_system', 'system-bench', 'System Bench', '[]'::jsonb, true, NULL, NULL)`)
	if _, err := alice.client.GetBenchmark(ctx, connect.NewRequest(
		&agentv1.GetBenchmarkRequest{Id: "evb_api_system"})); err != nil {
		t.Fatalf("GetBenchmark system: %v", err)
	}
	_, err = alice.client.UpdateBenchmark(ctx, connect.NewRequest(
		&agentv1.UpdateBenchmarkRequest{Id: "evb_api_system", Name: strPtr("No")}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.DeleteBenchmark(ctx, connect.NewRequest(
		&agentv1.DeleteBenchmarkRequest{Id: "evb_api_system"}))
	requireCode(t, err, connect.CodeNotFound)

	clock = clock.Add(time.Minute)
	secondBenchmarkResp, err := alice.client.CreateBenchmark(
		ctx, connect.NewRequest(&agentv1.CreateBenchmarkRequest{
			Identifier: "bench-two", Name: "Benchmark Two",
			Rubrics: mustValue(t, []any{}),
		}))
	if err != nil {
		t.Fatalf("CreateBenchmark second: %v", err)
	}
	secondBenchmark := secondBenchmarkResp.Msg.GetBenchmark()
	listResp, err := alice.client.ListBenchmarks(
		ctx, connect.NewRequest(&agentv1.ListBenchmarksRequest{
			IncludeSystem: boolPtr(true), Limit: 10,
		}))
	if err != nil || listResp.Msg.GetTotal() != 3 || len(listResp.Msg.GetItems()) != 3 {
		t.Fatalf("ListBenchmarks include system = %#v err=%v", listResp.Msg, err)
	}
	pageResp, err := alice.client.ListBenchmarks(
		ctx, connect.NewRequest(&agentv1.ListBenchmarksRequest{
			IncludeSystem: boolPtr(false), Limit: 1, Offset: 1,
		}))
	if err != nil || pageResp.Msg.GetTotal() != 2 ||
		len(pageResp.Msg.GetItems()) != 1 ||
		pageResp.Msg.GetItems()[0].GetId() != benchmark.GetId() {
		t.Fatalf("ListBenchmarks page = %#v err=%v", pageResp.Msg, err)
	}
	emptyList, err := alice.client.ListBenchmarks(
		ctx, connect.NewRequest(&agentv1.ListBenchmarksRequest{
			Keyword: strPtr("does-not-exist"),
		}))
	if err != nil || emptyList.Msg.GetTotal() != 0 || len(emptyList.Msg.GetItems()) != 0 {
		t.Fatalf("ListBenchmarks empty = %#v err=%v", emptyList.Msg, err)
	}
	updateBenchmarkResp, err := alice.client.UpdateBenchmark(
		ctx, connect.NewRequest(&agentv1.UpdateBenchmarkRequest{
			Id:          benchmark.GetId(),
			Name:        strPtr("Benchmark Renamed"),
			Description: &agentv1.EvalNullableString{},
			Metadata: &agentv1.EvalNullableValue{
				Value: mustValue(t, map[string]any{"kind": "standard", "release": "r2"}),
			},
		}))
	if err != nil {
		t.Fatalf("UpdateBenchmark: %v", err)
	}
	updatedBenchmark := updateBenchmarkResp.Msg.GetBenchmark()
	if updatedBenchmark.GetName() != "Benchmark Renamed" ||
		updatedBenchmark.GetDescription() != "" ||
		evalValueMap(t, updatedBenchmark.GetMetadata())["release"] != "r2" {
		t.Fatalf("updated benchmark = %#v", updatedBenchmark)
	}

	createEnvResp, err := alice.client.CreateEnvironment(
		ctx, connect.NewRequest(&agentv1.CreateEnvironmentRequest{
			Identifier:  strPtr("env-api"),
			Name:        "API Environment",
			Description: strPtr("fixture"),
			Config:      mustValue(t, map[string]any{"envPrompt": "be brief"}),
			Metadata:    mustValue(t, map[string]any{"source": "api-test"}),
		}))
	if err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	environment := createEnvResp.Msg.GetEnvironment()
	if environment.GetId() == "" || environment.GetIdentifier() != "env-api" ||
		evalValueMap(t, environment.GetConfig())["envPrompt"] != "be brief" {
		t.Fatalf("created environment = %#v", environment)
	}
	if gotEnv, err := alice.client.GetEnvironment(ctx, connect.NewRequest(
		&agentv1.GetEnvironmentRequest{Id: environment.GetId()})); err != nil ||
		gotEnv.Msg.GetEnvironment().GetIdentifier() != "env-api" {
		t.Fatalf("GetEnvironment = %#v err=%v", gotEnv.Msg, err)
	}
	_, err = alice.client.CreateEnvironment(ctx, connect.NewRequest(
		&agentv1.CreateEnvironmentRequest{
			Identifier: strPtr("env-api"), Name: "Duplicate",
			Config: mustValue(t, map[string]any{}),
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	if _, err := alice.client.CreateEnvironment(ctx, connect.NewRequest(
		&agentv1.CreateEnvironmentRequest{
			Name: "Second Environment", Config: mustValue(t, map[string]any{"timezone": "UTC"}),
		})); err != nil {
		t.Fatalf("CreateEnvironment second: %v", err)
	}
	envList, err := alice.client.ListEnvironments(ctx, connect.NewRequest(
		&agentv1.ListEnvironmentsRequest{IncludeSystem: boolPtr(false), Limit: 1, Offset: 1}))
	if err != nil || envList.Msg.GetTotal() != 2 || len(envList.Msg.GetItems()) != 1 {
		t.Fatalf("ListEnvironments page = %#v err=%v", envList.Msg, err)
	}
	updatedEnvResp, err := alice.client.UpdateEnvironment(ctx, connect.NewRequest(
		&agentv1.UpdateEnvironmentRequest{
			Id:          environment.GetId(),
			Name:        strPtr("Environment Updated"),
			Description: &agentv1.EvalNullableString{},
			Config:      mustValue(t, map[string]any{"envPrompt": "updated"}),
		}))
	if err != nil || updatedEnvResp.Msg.GetEnvironment().GetName() != "Environment Updated" ||
		updatedEnvResp.Msg.GetEnvironment().GetDescription() != "" ||
		evalValueMap(t, updatedEnvResp.Msg.GetEnvironment().GetConfig())["envPrompt"] != "updated" {
		t.Fatalf("UpdateEnvironment = %#v err=%v", updatedEnvResp.Msg, err)
	}

	createDatasetResp, err := alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			BenchmarkId: strPtr(benchmark.GetId()),
			Identifier:  "dataset-api",
			Name:        "API Dataset",
			Description: strPtr("dataset description"),
			EvalMode:    strPtr("llm-rubric"),
			EvalConfig:  mustValue(t, map[string]any{"judgePrompt": "judge"}),
			Metadata:    mustValue(t, map[string]any{"release": "r1"}),
		}))
	if err != nil {
		t.Fatalf("CreateDataset: %v", err)
	}
	dataset := createDatasetResp.Msg.GetDataset()
	if dataset.GetId() == "" || dataset.GetIdentifier() != "dataset-api" ||
		dataset.GetBenchmarkId() != benchmark.GetId() ||
		dataset.GetEvalMode() != "llm-rubric" ||
		evalValueMap(t, dataset.GetEvalConfig())["judgePrompt"] != "judge" {
		t.Fatalf("created dataset = %#v", dataset)
	}
	_, err = alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			Identifier: "dataset-api", Name: "Duplicate",
			EvalMode: strPtr("not-a-mode"),
		}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.CreateDataset(ctx, connect.NewRequest(
		&agentv1.CreateDatasetRequest{
			Identifier: "dataset-api", Name: "Duplicate",
		}))
	requireCode(t, err, connect.CodeAlreadyExists)
	datasetList, err := alice.client.ListDatasets(ctx, connect.NewRequest(
		&agentv1.ListDatasetsRequest{
			BenchmarkId: strPtr(benchmark.GetId()), IncludeSystem: boolPtr(false),
		}))
	if err != nil || datasetList.Msg.GetTotal() != 1 ||
		datasetList.Msg.GetItems()[0].GetId() != dataset.GetId() {
		t.Fatalf("ListDatasets = %#v err=%v", datasetList.Msg, err)
	}
	_, err = bob.client.ListDatasets(ctx, connect.NewRequest(
		&agentv1.ListDatasetsRequest{BenchmarkId: strPtr(benchmark.GetId())}))
	if err != nil {
		t.Fatalf("bob ListDatasets: %v", err)
	}
	updatedDatasetResp, err := alice.client.UpdateDataset(ctx, connect.NewRequest(
		&agentv1.UpdateDatasetRequest{
			Id:         dataset.GetId(),
			Name:       strPtr("Dataset Renamed"),
			EvalConfig: &agentv1.EvalNullableValue{Value: mustValue(t, map[string]any{"judgePrompt": "updated"})},
			Metadata:   &agentv1.EvalNullableValue{Value: mustValue(t, map[string]any{"release": "r2"})},
		}))
	if err != nil || updatedDatasetResp.Msg.GetDataset().GetName() != "Dataset Renamed" ||
		evalValueMap(t, updatedDatasetResp.Msg.GetDataset().GetEvalConfig())["judgePrompt"] != "updated" {
		t.Fatalf("UpdateDataset = %#v err=%v", updatedDatasetResp.Msg, err)
	}

	createCaseResp, err := alice.client.CreateTestCase(ctx, connect.NewRequest(
		&agentv1.CreateTestCaseRequest{
			DatasetId:     dataset.GetId(),
			EnvironmentId: strPtr(environment.GetId()),
			Content:       mustValue(t, map[string]any{"input": "hello", "expected": "world"}),
			EvalMode:      strPtr("contains"),
			EvalConfig:    mustValue(t, map[string]any{"case": true}),
			Metadata:      mustValue(t, map[string]any{"caseId": "c1"}),
		}))
	if err != nil {
		t.Fatalf("CreateTestCase: %v", err)
	}
	testCase := createCaseResp.Msg.GetTestCase()
	if testCase.GetId() == "" || testCase.GetSortOrder() != 1 ||
		testCase.GetEnvironmentId() != environment.GetId() ||
		evalValueMap(t, testCase.GetContent())["input"] != "hello" {
		t.Fatalf("created test case = %#v", testCase)
	}
	batchResp, err := alice.client.BatchCreateTestCases(ctx, connect.NewRequest(
		&agentv1.BatchCreateTestCasesRequest{
			DatasetId: dataset.GetId(),
			Cases: []*agentv1.AgentEvalTestCaseWrite{
				{
					Content:   mustValue(t, map[string]any{"input": "second"}),
					SortOrder: apiInt32Ptr(2),
					Metadata:  mustValue(t, map[string]any{"caseId": "c2"}),
				},
				{
					Content:   mustValue(t, map[string]any{"input": "third"}),
					SortOrder: apiInt32Ptr(3),
					Metadata:  mustValue(t, map[string]any{"caseId": "c3", "retired": true}),
				},
			},
		}))
	if err != nil || batchResp.Msg.GetCount() != 2 || len(batchResp.Msg.GetItems()) != 2 {
		t.Fatalf("BatchCreateTestCases = %#v err=%v", batchResp.Msg, err)
	}
	caseList, err := alice.client.ListTestCases(ctx, connect.NewRequest(
		&agentv1.ListTestCasesRequest{DatasetId: dataset.GetId(), Limit: 10}))
	if err != nil || caseList.Msg.GetTotal() != 2 || len(caseList.Msg.GetItems()) != 2 {
		t.Fatalf("ListTestCases active = %#v err=%v", caseList.Msg, err)
	}
	retiredList, err := alice.client.ListTestCases(ctx, connect.NewRequest(
		&agentv1.ListTestCasesRequest{
			DatasetId: dataset.GetId(), IncludeRetired: boolPtr(true), Limit: 10,
		}))
	if err != nil || retiredList.Msg.GetTotal() != 3 || len(retiredList.Msg.GetItems()) != 3 {
		t.Fatalf("ListTestCases retired = %#v err=%v", retiredList.Msg, err)
	}
	updatedCaseResp, err := alice.client.UpdateTestCase(ctx, connect.NewRequest(
		&agentv1.UpdateTestCaseRequest{
			Id:      testCase.GetId(),
			Content: mustValue(t, map[string]any{"expected": "updated world"}),
			SortOrder: &agentv1.EvalNullableInt32{
				Value: apiInt32Ptr(9),
			},
		}))
	if err != nil {
		t.Fatalf("UpdateTestCase: %v", err)
	}
	updatedCase := updatedCaseResp.Msg.GetTestCase()
	if evalValueMap(t, updatedCase.GetContent())["input"] != "hello" ||
		evalValueMap(t, updatedCase.GetContent())["expected"] != "updated world" ||
		updatedCase.GetSortOrder() != 9 {
		t.Fatalf("updated test case = %#v", updatedCase)
	}
	datasetDetail, err := alice.client.GetDataset(ctx, connect.NewRequest(
		&agentv1.GetDatasetRequest{Id: dataset.GetId()}))
	if err != nil || len(datasetDetail.Msg.GetTestCases()) != 2 {
		t.Fatalf("GetDataset detail = %#v err=%v", datasetDetail.Msg, err)
	}

	if _, err := alice.client.DeleteEnvironment(ctx, connect.NewRequest(
		&agentv1.DeleteEnvironmentRequest{Id: environment.GetId()})); err != nil {
		t.Fatalf("DeleteEnvironment: %v", err)
	}
	caseAfterEnvDelete, err := alice.client.GetTestCase(ctx, connect.NewRequest(
		&agentv1.GetTestCaseRequest{Id: testCase.GetId()}))
	if err != nil || caseAfterEnvDelete.Msg.GetTestCase().GetEnvironmentId() != "" {
		t.Fatalf("GetTestCase after env delete = %#v err=%v", caseAfterEnvDelete.Msg, err)
	}
	if _, err := alice.client.DeleteTestCase(ctx, connect.NewRequest(
		&agentv1.DeleteTestCaseRequest{Id: testCase.GetId()})); err != nil {
		t.Fatalf("DeleteTestCase: %v", err)
	}
	_, err = alice.client.GetTestCase(ctx, connect.NewRequest(
		&agentv1.GetTestCaseRequest{Id: testCase.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.DeleteDataset(ctx, connect.NewRequest(
		&agentv1.DeleteDatasetRequest{Id: dataset.GetId()})); err != nil {
		t.Fatalf("DeleteDataset: %v", err)
	}
	_, err = alice.client.GetDataset(ctx, connect.NewRequest(
		&agentv1.GetDatasetRequest{Id: dataset.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.DeleteBenchmark(ctx, connect.NewRequest(
		&agentv1.DeleteBenchmarkRequest{Id: secondBenchmark.GetId()})); err != nil {
		t.Fatalf("DeleteBenchmark: %v", err)
	}
}
