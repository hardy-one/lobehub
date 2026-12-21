package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func evalStoreClock() (time.Time, func() time.Time) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	return now, func() time.Time { return now }
}

func newEvalStore(userID, workspaceID string, now func() time.Time) *evalStoreClient {
	var workspace *string
	if workspaceID != "" {
		workspace = &workspaceID
	}
	return &evalStoreClient{
		ctx: context.Background(),
		store: store.NewAgentEvalStore(pgtest.DB, store.AgentEvalStoreOptions{
			UserID:      userID,
			WorkspaceID: workspace,
			Clock:       now,
		}),
	}
}

func requireStoreError(t *testing.T, err, target error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %v, got nil", target)
	}
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want %v", err, target)
	}
}

func evalIntPtr(value int) *int           { return &value }
func evalFloatPtr(value float64) *float64 { return &value }

func TestAgentEvalStoreBenchmarkDatasetEnvironmentAndCaseFlow(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	_, clock := evalStoreClock()
	alice := newEvalStore("alice", "", clock)
	bob := newEvalStore("bob", "", clock)

	benchmark, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID:           "evb_one",
		Identifier:   "bench-one",
		Name:         "Bench One",
		Description:  strPtr("primary benchmark"),
		Rubrics:      []any{map[string]any{"id": "r1", "type": "contains"}},
		ReferenceURL: strPtr("https://example.test/bench"),
		Metadata:     map[string]any{"kind": "standard"},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark: %v", err)
	}
	if benchmark.ID != "evb_one" || benchmark.UserID == nil || *benchmark.UserID != "alice" ||
		benchmark.WorkspaceID != nil || benchmark.IsSystem ||
		benchmark.Metadata["kind"] != "standard" {
		t.Fatalf("created benchmark = %#v", benchmark)
	}
	_, err = alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_dup", Identifier: "bench-one", Name: "Duplicate", Rubrics: []any{},
	})
	requireStoreError(t, err, store.ErrEvalIdentifierConflict)

	// Personal uniqueness is per user, not global.
	if _, err := bob.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_bob", Identifier: "bench-one", Name: "Bob Bench", Rubrics: []any{},
	}); err != nil {
		t.Fatalf("bob CreateBenchmark: %v", err)
	}
	if _, err := bob.GetBenchmark(benchmark.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetBenchmark cross-scope err = %v", err)
	}

	// System rows are globally readable and never mutable.
	execSQL(t, `INSERT INTO agent_eval_benchmarks
		(id, identifier, name, rubrics, is_system, user_id, workspace_id)
		VALUES ('evb_system', 'system-bench', 'System Bench', '[]'::jsonb, true, NULL, NULL)`)
	if system, err := alice.GetBenchmark("evb_system"); err != nil || !system.IsSystem {
		t.Fatalf("GetBenchmark system = %#v err=%v", system, err)
	}
	if _, err := alice.UpdateBenchmark("evb_system",
		store.UpdateAgentEvalBenchmarkInput{Name: strPtr("Nope")}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("UpdateBenchmark system err = %v", err)
	}
	if err := alice.DeleteBenchmark("evb_system"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("DeleteBenchmark system err = %v", err)
	}

	items, total, err := alice.ListBenchmarks(store.ListAgentEvalBenchmarksParams{
		IncludeSystem: false, Limit: 1,
	})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != benchmark.ID {
		t.Fatalf("ListBenchmarks page1 = %#v total=%d err=%v", items, total, err)
	}
	items, total, err = alice.ListBenchmarks(store.ListAgentEvalBenchmarksParams{
		IncludeSystem: false, Limit: 1, Offset: 1,
	})
	if err != nil || total != 1 || len(items) != 0 {
		t.Fatalf("ListBenchmarks page2 = %#v total=%d err=%v", items, total, err)
	}
	items, total, err = alice.ListBenchmarks(store.ListAgentEvalBenchmarksParams{
		IncludeSystem: true, Keyword: strPtr("system"),
	})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "evb_system" {
		t.Fatalf("ListBenchmarks system keyword = %#v total=%d err=%v", items, total, err)
	}
	updatedBenchmark, err := alice.UpdateBenchmark(benchmark.ID, store.UpdateAgentEvalBenchmarkInput{
		Name:        strPtr("Bench Renamed"),
		Description: store.ClearOptional[*string](),
		Metadata:    store.SetOptional(map[string]any{"kind": "standard", "release": "r2"}),
	})
	if err != nil || updatedBenchmark.Name != "Bench Renamed" ||
		updatedBenchmark.Description != nil ||
		updatedBenchmark.Metadata["release"] != "r2" {
		t.Fatalf("UpdateBenchmark = %#v err=%v", updatedBenchmark, err)
	}

	environment, err := alice.CreateEnvironment(store.CreateAgentEvalEnvironmentInput{
		Identifier:  strPtr("env-main"),
		Name:        "Environment Main",
		Description: strPtr("isolated fixture"),
		Config:      map[string]any{"envPrompt": "be concise"},
		Metadata:    map[string]any{"source": "test"},
	})
	if err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	if environment.ID == "" || environment.Identifier == nil ||
		*environment.Identifier != "env-main" {
		t.Fatalf("created environment = %#v", environment)
	}
	_, err = alice.CreateEnvironment(store.CreateAgentEvalEnvironmentInput{
		Identifier: strPtr("env-main"), Name: "Duplicate", Config: map[string]any{},
	})
	requireStoreError(t, err, store.ErrEvalIdentifierConflict)
	secondEnvironment, err := alice.CreateEnvironment(store.CreateAgentEvalEnvironmentInput{
		Name: "Environment Two", Config: map[string]any{"timezone": "UTC"},
	})
	if err != nil {
		t.Fatalf("CreateEnvironment second: %v", err)
	}
	updatedEnvironment, err := alice.UpdateEnvironment(environment.ID,
		store.UpdateAgentEvalEnvironmentInput{
			Name:   strPtr("Environment Updated"),
			Config: map[string]any{"envPrompt": "updated"},
		})
	if err != nil || updatedEnvironment.Name != "Environment Updated" ||
		updatedEnvironment.Config.(map[string]any)["envPrompt"] != "updated" {
		t.Fatalf("UpdateEnvironment = %#v err=%v", updatedEnvironment, err)
	}
	envs, envTotal, err := alice.ListEnvironments(store.ListAgentEvalEnvironmentsParams{
		Keyword: strPtr("updated"), Limit: 10,
	})
	if err != nil || envTotal != 1 || len(envs) != 1 || envs[0].ID != environment.ID {
		t.Fatalf("ListEnvironments = %#v total=%d err=%v", envs, envTotal, err)
	}
	envs, envTotal, err = alice.ListEnvironments(store.ListAgentEvalEnvironmentsParams{
		IncludeSystem: false, Limit: 1, Offset: 1,
	})
	if err != nil || envTotal != 2 || len(envs) != 1 {
		t.Fatalf("ListEnvironments page = %#v total=%d err=%v", envs, envTotal, err)
	}

	dataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID:          "ds_one",
		BenchmarkID: &benchmark.ID,
		Identifier:  "dataset-one",
		Name:        "Dataset One",
		EvalMode:    strPtr("llm-rubric"),
		EvalConfig:  map[string]any{"judgePrompt": "judge carefully"},
		Metadata:    map[string]any{"release": "r1"},
	})
	if err != nil {
		t.Fatalf("CreateDataset: %v", err)
	}
	if dataset.BenchmarkID == nil || *dataset.BenchmarkID != benchmark.ID ||
		dataset.EvalMode == nil || *dataset.EvalMode != "llm-rubric" {
		t.Fatalf("created dataset = %#v", dataset)
	}
	_, err = alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_dup", Identifier: "dataset-one", Name: "Duplicate",
	})
	requireStoreError(t, err, store.ErrEvalIdentifierConflict)
	if _, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_bad_bench", BenchmarkID: strPtr("missing"), Identifier: "bad", Name: "Bad",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("CreateDataset missing benchmark err = %v", err)
	}
	freeDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_two", Identifier: "dataset-two", Name: "Dataset Two",
	})
	if err != nil {
		t.Fatalf("CreateDataset second: %v", err)
	}
	datasets, datasetTotal, err := alice.ListDatasets(store.ListAgentEvalDatasetsParams{
		BenchmarkID: &benchmark.ID, Limit: 10,
	})
	if err != nil || datasetTotal != 1 || len(datasets) != 1 || datasets[0].ID != dataset.ID {
		t.Fatalf("ListDatasets filter = %#v total=%d err=%v", datasets, datasetTotal, err)
	}
	datasets, datasetTotal, err = alice.ListDatasets(store.ListAgentEvalDatasetsParams{
		Limit: 1, Offset: 1,
	})
	if err != nil || datasetTotal != 2 || len(datasets) != 1 {
		t.Fatalf("ListDatasets page = %#v total=%d err=%v", datasets, datasetTotal, err)
	}
	updatedDataset, err := alice.UpdateDataset(dataset.ID, store.UpdateAgentEvalDatasetInput{
		Name:       strPtr("Dataset Renamed"),
		EvalConfig: store.SetOptional(map[string]any{"judgePrompt": "updated"}),
		Metadata:   store.SetOptional(map[string]any{"release": "r2"}),
	})
	if err != nil || updatedDataset.Name != "Dataset Renamed" ||
		updatedDataset.EvalConfig["judgePrompt"] != "updated" ||
		updatedDataset.Metadata["release"] != "r2" {
		t.Fatalf("UpdateDataset = %#v err=%v", updatedDataset, err)
	}

	caseOne, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID:            "case_one",
		DatasetID:     dataset.ID,
		EnvironmentID: &environment.ID,
		Content:       map[string]any{"input": "hello", "expected": "world"},
		Metadata:      map[string]any{"caseId": "c1", "tags": []string{"smoke"}},
	})
	if err != nil {
		t.Fatalf("CreateTestCase: %v", err)
	}
	if caseOne.SortOrder == nil || *caseOne.SortOrder != 1 ||
		caseOne.EnvironmentID == nil || *caseOne.EnvironmentID != environment.ID {
		t.Fatalf("created test case = %#v", caseOne)
	}
	caseTwo, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID:        "case_two",
		DatasetID: dataset.ID,
		Content:   map[string]any{"input": "second", "expected": "answer"},
	})
	if err != nil || caseTwo.SortOrder == nil || *caseTwo.SortOrder != 2 {
		t.Fatalf("CreateTestCase second = %#v err=%v", caseTwo, err)
	}
	batch, err := alice.BatchCreateTestCases(dataset.ID, []store.CreateAgentEvalTestCaseInput{
		{ID: "case_three", Content: map[string]any{"input": "third"},
			SortOrder: evalIntPtr(3)},
		{ID: "case_four", Content: map[string]any{"input": "fourth"},
			SortOrder: evalIntPtr(4), Metadata: map[string]any{"retired": true}},
	})
	if err != nil || len(batch) != 2 {
		t.Fatalf("BatchCreateTestCases = %#v err=%v", batch, err)
	}
	cases, caseTotal, err := alice.ListTestCases(store.ListAgentEvalTestCasesParams{
		DatasetID: dataset.ID, Limit: 10,
	})
	if err != nil || caseTotal != 3 || len(cases) != 3 ||
		cases[0].ID != "case_one" || cases[2].ID != "case_three" {
		t.Fatalf("ListTestCases active = %#v total=%d err=%v", cases, caseTotal, err)
	}
	cases, caseTotal, err = alice.ListTestCases(store.ListAgentEvalTestCasesParams{
		DatasetID: dataset.ID, IncludeRetired: true, Limit: 10,
	})
	if err != nil || caseTotal != 4 || len(cases) != 4 {
		t.Fatalf("ListTestCases include retired = %#v total=%d err=%v", cases, caseTotal, err)
	}
	cases, caseTotal, err = alice.ListTestCases(store.ListAgentEvalTestCasesParams{
		DatasetID: dataset.ID, Limit: 1, Offset: 1,
	})
	if err != nil || caseTotal != 3 || len(cases) != 1 || cases[0].ID != "case_two" {
		t.Fatalf("ListTestCases page = %#v total=%d err=%v", cases, caseTotal, err)
	}
	updatedCase, err := alice.UpdateTestCase(caseOne.ID, store.UpdateAgentEvalTestCaseInput{
		Content: map[string]any{"expected": "updated world"},
	})
	if err != nil {
		t.Fatalf("UpdateTestCase: %v", err)
	}
	updatedContent := updatedCase.Content.(map[string]any)
	if updatedContent["input"] != "hello" || updatedContent["expected"] != "updated world" {
		t.Fatalf("merged test case content = %#v", updatedContent)
	}
	if err := alice.DeleteEnvironment(environment.ID); err != nil {
		t.Fatalf("DeleteEnvironment: %v", err)
	}
	resolvedCase, err := alice.GetTestCase(caseOne.ID)
	if err != nil || resolvedCase.EnvironmentID != nil {
		t.Fatalf("GetTestCase after env delete = %#v err=%v", resolvedCase, err)
	}
	if err := alice.DeleteTestCase(caseTwo.ID); err != nil {
		t.Fatalf("DeleteTestCase: %v", err)
	}
	if _, err := alice.GetTestCase(caseTwo.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetTestCase deleted err = %v", err)
	}

	// A fixed Lobe Bench dataset can be populated once and then resists case
	// mutations.
	fixedBenchmark, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_fixed", Identifier: "fixed-bench", Name: "Fixed",
		Rubrics: []any{}, Metadata: map[string]any{"kind": "lobe-bench"},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark fixed: %v", err)
	}
	fixedDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_fixed", BenchmarkID: &fixedBenchmark.ID, Identifier: "fixed-dataset",
		Name: "Fixed Dataset", Metadata: map[string]any{"kind": "lobe-bench"},
	})
	if err != nil {
		t.Fatalf("CreateDataset fixed: %v", err)
	}
	fixedCase, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_fixed", DatasetID: fixedDataset.ID,
		Content: map[string]any{"input": "fixed"},
	})
	if err != nil {
		t.Fatalf("CreateTestCase fixed first: %v", err)
	}
	_, err = alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_fixed_2", DatasetID: fixedDataset.ID,
		Content: map[string]any{"input": "fixed2"},
	})
	requireStoreError(t, err, store.ErrEvalFixedDataset)
	_, err = alice.UpdateTestCase(fixedCase.ID, store.UpdateAgentEvalTestCaseInput{
		Content: map[string]any{"expected": "changed"},
	})
	requireStoreError(t, err, store.ErrEvalFixedDataset)
	err = alice.DeleteTestCase(fixedCase.ID)
	requireStoreError(t, err, store.ErrEvalFixedDataset)
	_, err = alice.UpdateDataset(fixedDataset.ID, store.UpdateAgentEvalDatasetInput{
		EvalMode: store.SetOptional[*string](strPtr("contains")),
	})
	requireStoreError(t, err, store.ErrEvalFixedDataset)
	if _, err := alice.UpdateDataset(fixedDataset.ID, store.UpdateAgentEvalDatasetInput{
		Name: strPtr("Fixed Renamed"),
	}); err != nil {
		t.Fatalf("UpdateDataset fixed name: %v", err)
	}
	if err := alice.DeleteBenchmark(fixedBenchmark.ID); err != nil {
		t.Fatalf("DeleteBenchmark fixed: %v", err)
	}
	detached, err := alice.GetDataset(fixedDataset.ID)
	if err != nil || detached.BenchmarkID != nil {
		t.Fatalf("fixed dataset after benchmark delete = %#v err=%v", detached, err)
	}

	// A non-fixed benchmark cascades datasets and their cases.
	cascadeBenchmark, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_cascade", Identifier: "cascade-bench", Name: "Cascade", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark cascade: %v", err)
	}
	cascadeDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_cascade", BenchmarkID: &cascadeBenchmark.ID,
		Identifier: "cascade-dataset", Name: "Cascade Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset cascade: %v", err)
	}
	if _, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_cascade", DatasetID: cascadeDataset.ID,
		Content: map[string]any{"input": "cascade"},
	}); err != nil {
		t.Fatalf("CreateTestCase cascade: %v", err)
	}
	if err := alice.DeleteBenchmark(cascadeBenchmark.ID); err != nil {
		t.Fatalf("DeleteBenchmark cascade: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM agent_eval_datasets WHERE id = 'ds_cascade'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_test_cases WHERE id = 'case_cascade'`) != 0 {
		t.Fatalf("benchmark cascade left dataset or test case rows")
	}

	// Workspace rows are opaque to personal stores and other workspaces.
	wsStore := newEvalStore("alice", wsOne, clock)
	wsBenchmark, err := wsStore.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_ws", Identifier: "bench-ws", Name: "Workspace Bench", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("workspace CreateBenchmark: %v", err)
	}
	if _, err := alice.GetBenchmark(wsBenchmark.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("personal GetBenchmark workspace err = %v", err)
	}
	if _, err := newEvalStore("alice", wsTwo, clock).GetBenchmark(wsBenchmark.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other workspace GetBenchmark err = %v", err)
	}
	_ = secondEnvironment
	_ = freeDataset
}

func TestAgentEvalStoreExperimentAssociationsAndLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	_, clock := evalStoreClock()
	alice := newEvalStore("alice", "", clock)
	bob := newEvalStore("bob", "", clock)

	benchmarkOne, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_exp_1", Identifier: "exp-bench-1", Name: "Exp Bench 1", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark one: %v", err)
	}
	benchmarkTwo, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_exp_2", Identifier: "exp-bench-2", Name: "Exp Bench 2", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark two: %v", err)
	}
	experiment, links, created, err := alice.CreateExperiment(
		store.CreateAgentEvalExperimentInput{
			ID:           "exp_one",
			Name:         "Experiment One",
			Description:  strPtr("compare"),
			Metadata:     map[string]any{"owner": "alice"},
			BenchmarkIDs: []string{benchmarkOne.ID, benchmarkOne.ID},
		})
	if err != nil || !created || len(links) != 1 || experiment.Name != "Experiment One" {
		t.Fatalf("CreateExperiment = %#v links=%#v created=%v err=%v",
			experiment, links, created, err)
	}
	replayed, replayLinks, replayCreated, err := alice.CreateExperiment(
		store.CreateAgentEvalExperimentInput{
			ID: "exp_one", Name: "Ignored Idempotent Params", BenchmarkIDs: []string{benchmarkTwo.ID},
		})
	if err != nil || replayCreated || replayed.ID != experiment.ID ||
		len(replayLinks) != 1 || replayLinks[0].BenchmarkID != benchmarkOne.ID {
		t.Fatalf("CreateExperiment replay = %#v links=%#v created=%v err=%v",
			replayed, replayLinks, replayCreated, err)
	}
	_, _, _, err = alice.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_missing_bench", Name: "Missing", BenchmarkIDs: []string{"missing"},
	})
	requireStoreError(t, err, store.ErrReferenceViolation)
	_, _, _, err = bob.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_one", Name: "Cross Scope", BenchmarkIDs: []string{benchmarkOne.ID},
	})
	requireStoreError(t, err, store.ErrEvalIDConflict)
	if _, _, _, _, err := bob.GetExperiment("exp_one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetExperiment err = %v", err)
	}

	link, created, err := alice.AddExperimentBenchmark("exp_one", benchmarkTwo.ID)
	if err != nil || !created || link.BenchmarkID != benchmarkTwo.ID {
		t.Fatalf("AddExperimentBenchmark = %#v created=%v err=%v", link, created, err)
	}
	sameLink, created, err := alice.AddExperimentBenchmark("exp_one", benchmarkTwo.ID)
	if err != nil || created || sameLink.BenchmarkID != benchmarkTwo.ID {
		t.Fatalf("AddExperimentBenchmark replay = %#v created=%v err=%v",
			sameLink, created, err)
	}
	if _, _, err := alice.AddExperimentBenchmark("exp_one", "missing"); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("AddExperimentBenchmark missing err = %v", err)
	}
	if _, _, err := bob.AddExperimentBenchmark("exp_one", benchmarkTwo.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob AddExperimentBenchmark err = %v", err)
	}
	if removed, err := alice.RemoveExperimentBenchmark("exp_one", benchmarkTwo.ID); err != nil || !removed {
		t.Fatalf("RemoveExperimentBenchmark = %v err=%v", removed, err)
	}
	if removed, err := alice.RemoveExperimentBenchmark("exp_one", benchmarkTwo.ID); err != nil || removed {
		t.Fatalf("RemoveExperimentBenchmark replay = %v err=%v", removed, err)
	}
	if _, _, err := alice.UpdateExperiment("exp_one", store.UpdateAgentEvalExperimentInput{
		Name:         strPtr("Experiment Renamed"),
		Description:  store.ClearOptional[*string](),
		BenchmarkIDs: store.SetOptional([]string{benchmarkOne.ID, benchmarkTwo.ID}),
	}); err != nil {
		t.Fatalf("UpdateExperiment: %v", err)
	}
	rec, links, datasets, runs, err := alice.GetExperiment("exp_one")
	if err != nil || rec.Name != "Experiment Renamed" || rec.Description != nil ||
		len(links) != 2 || len(datasets) != 0 || len(runs) != 0 {
		t.Fatalf("GetExperiment = %#v links=%#v datasets=%#v runs=%#v err=%v",
			rec, links, datasets, runs, err)
	}
	list, total, err := alice.ListExperiments(store.ListAgentEvalExperimentsParams{
		Keyword: strPtr("renamed"), Limit: 10,
	})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != "exp_one" {
		t.Fatalf("ListExperiments = %#v total=%d err=%v", list, total, err)
	}
	if _, _, _, err := alice.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_second", Name: "Second Experiment", BenchmarkIDs: []string{benchmarkOne.ID},
	}); err != nil {
		t.Fatalf("CreateExperiment second: %v", err)
	}
	list, total, err = alice.ListExperiments(store.ListAgentEvalExperimentsParams{
		Limit: 1, Offset: 1,
	})
	if err != nil || total != 2 || len(list) != 1 || list[0].ID != "exp_second" {
		t.Fatalf("ListExperiments page = %#v total=%d err=%v", list, total, err)
	}
	list, total, err = alice.ListExperiments(store.ListAgentEvalExperimentsParams{
		Keyword: strPtr("not-found"),
	})
	if err != nil || total != 0 || len(list) != 0 {
		t.Fatalf("ListExperiments empty = %#v total=%d err=%v", list, total, err)
	}
}
