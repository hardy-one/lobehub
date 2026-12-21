package store_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func insertEvalThread(t *testing.T, id, topicID, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO threads (id, type, topic_id, user_id, workspace_id)
		VALUES ($1, 'subagent', $2, $3, $4)`,
		id, topicID, userID, workspaceID)
}

func TestAgentEvalStoreRunTopicsMemoriesAndCascades(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertRawAgent(t, "agt_eval_a1", "alice", nil, "private", "eval-a1", false)
	insertRawAgent(t, "agt_eval_a2", "alice", nil, "private", "eval-a2", false)
	insertRawAgent(t, "agt_eval_bob", "bob", nil, "private", "eval-bob", false)
	insertTopic(t, "topic_eval_1", "alice", nil, strPtr("agt_eval_a1"), nil)
	insertTopic(t, "topic_eval_2", "alice", nil, strPtr("agt_eval_a1"), nil)
	insertTopic(t, "topic_eval_bob", "bob", nil, strPtr("agt_eval_bob"), nil)
	insertEvalThread(t, "thd_eval_1", "topic_eval_1", "alice", nil)

	now, clock := evalStoreClock()
	alice := newEvalStore("alice", "", clock)
	bob := newEvalStore("bob", "", clock)

	benchmark, err := alice.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_run_1", Identifier: "run-bench", Name: "Run Bench", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("CreateBenchmark: %v", err)
	}
	dataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_run_1", BenchmarkID: &benchmark.ID, Identifier: "run-dataset",
		Name: "Run Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset: %v", err)
	}
	caseOne, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_run_1", DatasetID: dataset.ID,
		Content: map[string]any{"input": "first"}, SortOrder: evalIntPtr(1),
	})
	if err != nil {
		t.Fatalf("CreateTestCase one: %v", err)
	}
	caseTwo, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_run_2", DatasetID: dataset.ID,
		Content: map[string]any{"input": "second"}, SortOrder: evalIntPtr(2),
	})
	if err != nil {
		t.Fatalf("CreateTestCase two: %v", err)
	}
	experiment, _, created, err := alice.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_run_1", Name: "Run Experiment", BenchmarkIDs: []string{benchmark.ID},
	})
	if err != nil || !created {
		t.Fatalf("CreateExperiment = %#v created=%v err=%v", experiment, created, err)
	}

	run, created, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID:            "run_one",
		DatasetID:     dataset.ID,
		TargetAgentID: strPtr("agt_eval_a1"),
		Name:          strPtr("Run One"),
		Status:        "idle",
		Config:        map[string]any{"k": 1, "maxSteps": 10},
		ExperimentID:  &experiment.ID,
	})
	if err != nil || !created || run.Status != "idle" ||
		run.ExperimentID == nil || *run.ExperimentID != experiment.ID ||
		run.TargetAgentID == nil || *run.TargetAgentID != "agt_eval_a1" {
		t.Fatalf("CreateRun = %#v created=%v err=%v", run, created, err)
	}
	replayed, replayedCreated, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID:            "run_one",
		DatasetID:     dataset.ID,
		TargetAgentID: strPtr("agt_eval_a1"),
		Name:          strPtr("Different Name Is Not Immutable"),
		Status:        "idle",
		Config:        map[string]any{"k": 1, "maxSteps": 10},
		ExperimentID:  &experiment.ID,
	})
	if err != nil || replayedCreated || replayed.ID != run.ID {
		t.Fatalf("CreateRun replay = %#v created=%v err=%v", replayed, replayedCreated, err)
	}
	_, _, err = alice.CreateRun(store.CreateAgentEvalRunInput{
		ID:            "run_one",
		DatasetID:     dataset.ID,
		TargetAgentID: strPtr("agt_eval_a1"),
		Status:        "idle",
		Config:        map[string]any{"k": 2},
		ExperimentID:  &experiment.ID,
	})
	requireStoreError(t, err, store.ErrEvalIDConflict)
	bobBenchmark, err := bob.CreateBenchmark(store.CreateAgentEvalBenchmarkInput{
		ID: "evb_bob_run", Identifier: "bob-run-bench", Name: "Bob Bench", Rubrics: []any{},
	})
	if err != nil {
		t.Fatalf("bob CreateBenchmark: %v", err)
	}
	bobDataset, err := bob.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_bob_run", BenchmarkID: &bobBenchmark.ID, Identifier: "bob-run",
		Name: "Bob Dataset",
	})
	if err != nil {
		t.Fatalf("bob CreateDataset: %v", err)
	}
	_, _, err = bob.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_one", DatasetID: bobDataset.ID, Status: "idle",
	})
	requireStoreError(t, err, store.ErrEvalIDConflict)
	if _, err := bob.GetRun("run_one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetRun err = %v", err)
	}
	_, _, err = alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_bad_agent", DatasetID: dataset.ID,
		TargetAgentID: strPtr("agt_eval_bob"), Status: "idle",
	})
	requireStoreError(t, err, store.ErrReferenceViolation)

	updatedRun, err := alice.UpdateRun(run.ID, store.UpdateAgentEvalRunInput{
		Name:          store.SetOptional(strPtr("Run Renamed")),
		TargetAgentID: store.SetOptional(strPtr("agt_eval_a2")),
		Config:        store.SetOptional[any](map[string]any{"k": 3}),
	})
	if err != nil || updatedRun.Name == nil || *updatedRun.Name != "Run Renamed" ||
		updatedRun.TargetAgentID == nil || *updatedRun.TargetAgentID != "agt_eval_a2" ||
		updatedRun.Config.(map[string]any)["k"] != float64(3) {
		t.Fatalf("UpdateRun = %#v err=%v", updatedRun, err)
	}

	running, idempotent, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "running", ExpectedStatus: strPtr("idle"),
	})
	if err != nil || idempotent || running.Status != "running" ||
		running.StartedAt == nil || !running.StartedAt.Equal(now) {
		t.Fatalf("UpdateRunStatus running = %#v idempotent=%v err=%v",
			running, idempotent, err)
	}
	_, _, err = alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "idle",
	})
	requireStoreError(t, err, store.ErrEvalInvalidState)
	_, _, err = alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "completed", ExpectedStatus: strPtr("pending"),
	})
	requireStoreError(t, err, store.ErrEvalInvalidState)
	completed, idempotent, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status:  "completed",
		Metrics: store.SetOptional[any](map[string]any{"totalCases": 2, "passRate": 0.5}),
	})
	if err != nil || idempotent || completed.Status != "completed" ||
		completed.Metrics.(map[string]any)["totalCases"] != float64(2) {
		t.Fatalf("UpdateRunStatus completed = %#v idempotent=%v err=%v",
			completed, idempotent, err)
	}
	same, idempotent, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "completed",
	})
	if err != nil || !idempotent || same.Status != "completed" {
		t.Fatalf("UpdateRunStatus idempotent = %#v idempotent=%v err=%v", same, idempotent, err)
	}
	_, _, err = alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "running",
	})
	requireStoreError(t, err, store.ErrEvalInvalidState)
	_, err = alice.UpdateRun(run.ID, store.UpdateAgentEvalRunInput{
		DatasetID: strPtr("ds_other"),
	})
	requireStoreError(t, err, store.ErrEvalInvalidState)

	// Terminal runs reopen through pending for a rerun, then claim back to
	// running with a monotonically advancing started_at.
	pending, _, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "pending",
	})
	if err != nil || pending.Status != "pending" {
		t.Fatalf("UpdateRunStatus reopen pending = %#v err=%v", pending, err)
	}
	reclaimed, _, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "running",
	})
	if err != nil || reclaimed.Status != "running" || reclaimed.StartedAt == nil ||
		!reclaimed.StartedAt.After(now) {
		t.Fatalf("UpdateRunStatus reclaim = %#v err=%v", reclaimed, err)
	}
	if _, _, err := alice.UpdateRunStatus(run.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "completed",
	}); err != nil {
		t.Fatalf("UpdateRunStatus complete again: %v", err)
	}

	runTopic, err := alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: run.ID, TopicID: "topic_eval_1", TestCaseID: caseOne.ID,
	})
	if err != nil || runTopic.Status == nil || *runTopic.Status != "pending" {
		t.Fatalf("CreateRunTopic = %#v err=%v", runTopic, err)
	}
	_, err = alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: run.ID, TopicID: "topic_eval_1", TestCaseID: caseOne.ID,
	})
	requireStoreError(t, err, store.ErrEvalAssociationConflict)
	if _, err := alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: run.ID, TopicID: "topic_eval_2", TestCaseID: caseTwo.ID,
	}); err != nil {
		t.Fatalf("CreateRunTopic second: %v", err)
	}
	_, err = alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: run.ID, TopicID: "topic_eval_bob", TestCaseID: caseOne.ID,
	})
	requireStoreError(t, err, store.ErrReferenceViolation)
	if _, err := alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: run.ID, TopicID: "topic_eval_2", TestCaseID: "case_missing",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("CreateRunTopic missing case err = %v", err)
	}

	topics, topTotal, err := alice.ListRunTopics(store.ListAgentEvalRunTopicsParams{
		RunID: &run.ID, Limit: 10,
	})
	if err != nil || topTotal != 2 || len(topics) != 2 ||
		topics[0].TestCaseID != caseOne.ID || topics[1].TestCaseID != caseTwo.ID {
		t.Fatalf("ListRunTopics = %#v total=%d err=%v", topics, topTotal, err)
	}
	topics, topTotal, err = alice.ListRunTopics(store.ListAgentEvalRunTopicsParams{
		RunID: &run.ID, Limit: 1, Offset: 1,
	})
	if err != nil || topTotal != 2 || len(topics) != 1 || topics[0].TestCaseID != caseTwo.ID {
		t.Fatalf("ListRunTopics page = %#v total=%d err=%v", topics, topTotal, err)
	}
	byCase, topTotal, err := alice.ListRunTopics(store.ListAgentEvalRunTopicsParams{
		TestCaseID: &caseTwo.ID,
	})
	if err != nil || topTotal != 1 || len(byCase) != 1 || byCase[0].RunID != run.ID {
		t.Fatalf("ListRunTopics by case = %#v total=%d err=%v", byCase, topTotal, err)
	}
	updatedTopic, idempotent, err := alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{Status: strPtr("running")})
	if err != nil || idempotent || updatedTopic.Status == nil ||
		*updatedTopic.Status != "running" {
		t.Fatalf("UpdateRunTopic running = %#v idempotent=%v err=%v",
			updatedTopic, idempotent, err)
	}
	passed, _, err := alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{
			Status:     strPtr("passed"),
			Score:      store.SetOptional(evalFloatPtr(0.9)),
			Passed:     store.SetOptional(boolPtr(true)),
			EvalResult: store.SetOptional[any](map[string]any{"reason": "matched"}),
		})
	if err != nil || passed.Status == nil || *passed.Status != "passed" ||
		passed.Score == nil || math.Abs(*passed.Score-0.9) > 1e-6 ||
		passed.Passed == nil || !*passed.Passed ||
		passed.EvalResult.(map[string]any)["reason"] != "matched" {
		t.Fatalf("UpdateRunTopic passed = %#v err=%v", passed, err)
	}
	_, _, err = alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{Status: strPtr("pending")})
	requireStoreError(t, err, store.ErrEvalInvalidState)
	_, _, err = alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{
			Status: strPtr("passed"), ExpectedStatus: strPtr("failed"),
		})
	requireStoreError(t, err, store.ErrEvalInvalidState)
	rejudged, _, err := alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{
			Status: strPtr("failed"), Passed: store.SetOptional(boolPtr(false)),
		})
	if err != nil || rejudged.Status == nil || *rejudged.Status != "failed" {
		t.Fatalf("UpdateRunTopic rejudge = %#v err=%v", rejudged, err)
	}
	_, idempotent, err = alice.UpdateRunTopic(run.ID, "topic_eval_1",
		store.UpdateAgentEvalRunTopicInput{Status: strPtr("failed")})
	if err != nil || !idempotent {
		t.Fatalf("UpdateRunTopic idempotent err=%v idempotent=%v", err, idempotent)
	}
	resultRun, resultItems, err := alice.GetRunResults(run.ID)
	if err != nil || resultRun.ID != run.ID || len(resultItems) != 2 {
		t.Fatalf("GetRunResults = %#v items=%#v err=%v", resultRun, resultItems, err)
	}
	if _, _, err := bob.GetRunResults(run.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetRunResults err = %v", err)
	}

	embedding := make([]float64, 1024)
	embedding[0] = 0.5
	memory, err := alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID:          run.ID,
		TopicID:        strPtr("topic_eval_1"),
		ThreadID:       strPtr("thd_eval_1"),
		AttemptID:      "run_one:topic_eval_1:thd_eval_1",
		Layer:          "identity",
		Source:         "agent",
		FixtureHash:    strPtr("hash-one"),
		Title:          strPtr("User identity"),
		Summary:        strPtr("Prefers concise answers"),
		Details:        strPtr("details"),
		MemoryCategory: strPtr("profile"),
		MemoryType:     strPtr("preference"),
		Tags:           []string{"tone", "identity"},
		Payload:        map[string]any{"identity": map[string]any{"name": "Alice"}},
		Embedding:      embedding,
		CapturedAt:     now.Add(time.Minute),
		Metadata:       map[string]any{"source": "test"},
	})
	if err != nil {
		t.Fatalf("CreateMemory: %v", err)
	}
	if len(memory.Embedding) != 1024 || memory.Embedding[0] != 0.5 ||
		len(memory.Tags) != 2 || memory.Payload.(map[string]any)["identity"] == nil {
		t.Fatalf("created memory = %#v", memory)
	}
	_, err = alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID: run.ID, AttemptID: "bad-layer", Layer: "invalid", Source: "agent",
		Payload: map[string]any{},
	})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID: run.ID, AttemptID: "bad-source", Layer: "context", Source: "other",
		Payload: map[string]any{},
	})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID: run.ID, AttemptID: "bad-embedding", Layer: "context", Source: "agent",
		Payload: map[string]any{}, Embedding: []float64{1, 2, 3},
	})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, err = alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID: "missing", AttemptID: "missing", Layer: "context", Source: "agent",
		Payload: map[string]any{},
	})
	requireStoreError(t, err, store.ErrReferenceViolation)

	secondMemory, err := alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID:      run.ID,
		TopicID:    strPtr("topic_eval_2"),
		AttemptID:  "run_one:topic_eval_2",
		Layer:      "context",
		Source:     "fixture",
		Title:      strPtr("Context note"),
		Summary:    strPtr("Second memory"),
		Payload:    map[string]any{"context": "note"},
		CapturedAt: now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateMemory second: %v", err)
	}
	memories, memTotal, err := alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID, Limit: 10,
	})
	if err != nil || memTotal != 2 || len(memories) != 2 ||
		memories[0].ID != memory.ID || memories[1].ID != secondMemory.ID {
		t.Fatalf("ListMemories = %#v total=%d err=%v", memories, memTotal, err)
	}
	memories, memTotal, err = alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID, Layer: strPtr("identity"), Limit: 10,
	})
	if err != nil || memTotal != 1 || len(memories) != 1 || memories[0].ID != memory.ID {
		t.Fatalf("ListMemories layer = %#v total=%d err=%v", memories, memTotal, err)
	}
	memories, memTotal, err = alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID, Limit: 1, Offset: 1,
	})
	if err != nil || memTotal != 2 || len(memories) != 1 || memories[0].ID != secondMemory.ID {
		t.Fatalf("ListMemories page = %#v total=%d err=%v", memories, memTotal, err)
	}
	updatedMemory, err := alice.UpdateMemory(memory.ID, store.UpdateAgentEvalMemoryInput{
		Title:         store.SetOptional(strPtr("Updated identity")),
		Tags:          store.SetOptional([]string{"updated"}),
		Embedding:     store.SetOptional([]float64(nil)),
		RemovedReason: store.SetOptional(strPtr("user removed")),
	})
	if err != nil || updatedMemory.Title == nil || *updatedMemory.Title != "Updated identity" ||
		len(updatedMemory.Embedding) != 0 || updatedMemory.RemovedReason == nil {
		t.Fatalf("UpdateMemory = %#v err=%v", updatedMemory, err)
	}
	memories, memTotal, err = alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID,
	})
	if err != nil || memTotal != 1 || len(memories) != 1 || memories[0].ID != secondMemory.ID {
		t.Fatalf("ListMemories default remove filter = %#v total=%d err=%v",
			memories, memTotal, err)
	}
	memories, memTotal, err = alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID, IncludeRemoved: true,
	})
	if err != nil || memTotal != 2 || len(memories) != 2 {
		t.Fatalf("ListMemories include removed = %#v total=%d err=%v",
			memories, memTotal, err)
	}
	if _, err := bob.GetMemory(memory.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob GetMemory err = %v", err)
	}
	if items, total, err := bob.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: &run.ID,
	}); err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("bob ListMemories = %#v total=%d err=%v", items, total, err)
	}
	if err := alice.DeleteMemory(secondMemory.ID); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	if _, err := alice.GetMemory(secondMemory.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetMemory deleted err = %v", err)
	}

	expDetail, links, expDatasets, expRuns, err := alice.GetExperiment(experiment.ID)
	if err != nil || expDetail.ID != experiment.ID || len(links) != 1 ||
		len(expDatasets) != 1 || len(expRuns) != 1 || expRuns[0].ID != run.ID {
		t.Fatalf("GetExperiment detail = %#v links=%#v datasets=%#v runs=%#v err=%v",
			expDetail, links, expDatasets, expRuns, err)
	}

	// Deleting the run cascades run topics and memories.
	if err := alice.DeleteRun(run.ID); err != nil {
		t.Fatalf("DeleteRun: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM agent_eval_run_topics WHERE run_id = 'run_one'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_memories WHERE run_id = 'run_one'`) != 0 {
		t.Fatalf("DeleteRun left run_topic or memory rows")
	}

	// Experiment deletion without delete_runs detaches runs and source datasets.
	expTwo, _, _, err := alice.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_two", Name: "Detach Experiment", BenchmarkIDs: []string{benchmark.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment two: %v", err)
	}
	sourceDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_source", BenchmarkID: &benchmark.ID, SourceExperimentID: &expTwo.ID,
		Identifier: "source-dataset", Name: "Source Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset source: %v", err)
	}
	detachedRun, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_detach", DatasetID: sourceDataset.ID, Status: "idle", ExperimentID: &expTwo.ID,
	})
	if err != nil {
		t.Fatalf("CreateRun detach: %v", err)
	}
	if err := alice.DeleteExperiment(expTwo.ID, false); err != nil {
		t.Fatalf("DeleteExperiment detach: %v", err)
	}
	if afterRun, err := alice.GetRun(detachedRun.ID); err != nil || afterRun.ExperimentID != nil {
		t.Fatalf("detached run = %#v err=%v", afterRun, err)
	}
	if afterDataset, err := alice.GetDataset(sourceDataset.ID); err != nil ||
		afterDataset.SourceExperimentID != nil {
		t.Fatalf("detached dataset = %#v err=%v", afterDataset, err)
	}

	// Deleting an experiment with delete_runs refuses while a run is active and
	// then cascades terminal runs and detaches datasets.
	expThree, _, _, err := alice.CreateExperiment(store.CreateAgentEvalExperimentInput{
		ID: "exp_three", Name: "Cascade Experiment", BenchmarkIDs: []string{benchmark.ID},
	})
	if err != nil {
		t.Fatalf("CreateExperiment three: %v", err)
	}
	activeRun, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_active", DatasetID: dataset.ID, Status: "pending", ExperimentID: &expThree.ID,
	})
	if err != nil {
		t.Fatalf("CreateRun active: %v", err)
	}
	err = alice.DeleteExperiment(expThree.ID, true)
	requireStoreError(t, err, store.ErrEvalInvalidState)
	if _, _, err := alice.UpdateRunStatus(activeRun.ID, store.UpdateAgentEvalRunStatusInput{
		Status: "aborted",
	}); err != nil {
		t.Fatalf("abort active run: %v", err)
	}
	if err := alice.DeleteExperiment(expThree.ID, true); err != nil {
		t.Fatalf("DeleteExperiment with runs: %v", err)
	}
	if _, err := alice.GetRun(activeRun.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetRun after experiment cascade err = %v", err)
	}

	// Dataset deletion cascades cases, runs, run topics and memories.
	cascadeDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_cascade_run", Identifier: "cascade-run", Name: "Cascade Run Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset cascade: %v", err)
	}
	cascadeCase, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_cascade_run", DatasetID: cascadeDataset.ID,
		Content: map[string]any{"input": "cascade"}, SortOrder: evalIntPtr(1),
	})
	if err != nil {
		t.Fatalf("CreateTestCase cascade: %v", err)
	}
	cascadeRun, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_cascade", DatasetID: cascadeDataset.ID, Status: "idle",
	})
	if err != nil {
		t.Fatalf("CreateRun cascade: %v", err)
	}
	if _, err := alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: cascadeRun.ID, TopicID: "topic_eval_1", TestCaseID: cascadeCase.ID,
	}); err != nil {
		t.Fatalf("CreateRunTopic cascade: %v", err)
	}
	if _, err := alice.CreateMemory(store.CreateAgentEvalMemoryInput{
		RunID: cascadeRun.ID, AttemptID: "cascade", Layer: "context",
		Source: "agent", Payload: map[string]any{"k": "v"},
	}); err != nil {
		t.Fatalf("CreateMemory cascade: %v", err)
	}
	if err := alice.DeleteDataset(cascadeDataset.ID); err != nil {
		t.Fatalf("DeleteDataset cascade: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM agent_eval_runs WHERE id = 'run_cascade'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_run_topics WHERE run_id = 'run_cascade'`) != 0 ||
		countRows(t, `SELECT count(*) FROM agent_eval_memories WHERE run_id = 'run_cascade'`) != 0 {
		t.Fatalf("DeleteDataset left run, run_topic or memory rows")
	}

	// Deleting a test case cascades its run-topic associations but keeps the run.
	caseDeleteDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_case_delete", Identifier: "case-delete", Name: "Case Delete Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset case delete: %v", err)
	}
	caseToDelete, err := alice.CreateTestCase(store.CreateAgentEvalTestCaseInput{
		ID: "case_to_delete", DatasetID: caseDeleteDataset.ID,
		Content: map[string]any{"input": "delete"}, SortOrder: evalIntPtr(1),
	})
	if err != nil {
		t.Fatalf("CreateTestCase to delete: %v", err)
	}
	caseRun, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_case_delete", DatasetID: caseDeleteDataset.ID, Status: "idle",
	})
	if err != nil {
		t.Fatalf("CreateRun case delete: %v", err)
	}
	if _, err := alice.CreateRunTopic(store.CreateAgentEvalRunTopicInput{
		RunID: caseRun.ID, TopicID: "topic_eval_2", TestCaseID: caseToDelete.ID,
	}); err != nil {
		t.Fatalf("CreateRunTopic case delete: %v", err)
	}
	if err := alice.DeleteTestCase(caseToDelete.ID); err != nil {
		t.Fatalf("DeleteTestCase cascade: %v", err)
	}
	if countRows(t, `SELECT count(*) FROM agent_eval_run_topics WHERE run_id = 'run_case_delete'`) != 0 {
		t.Fatalf("DeleteTestCase left run_topic rows")
	}
	if _, err := alice.GetRun(caseRun.ID); err != nil {
		t.Fatalf("run should remain after case delete: %v", err)
	}

	// Empty list results.
	if empty, total, err := alice.ListRuns(store.ListAgentEvalRunsParams{
		DatasetID: strPtr("ds_bob_run"),
	}); err != nil || total != 0 || len(empty) != 0 {
		t.Fatalf("ListRuns empty = %#v total=%d err=%v", empty, total, err)
	}
	if empty, total, err := alice.ListMemories(store.ListAgentEvalMemoriesParams{
		RunID: strPtr("missing_run"),
	}); err != nil || total != 0 || len(empty) != 0 {
		t.Fatalf("ListMemories empty = %#v total=%d err=%v", empty, total, err)
	}

	// Forking a run inherits immutable dataset/target/config and rejects
	// overrides.
	parentDataset, err := alice.CreateDataset(store.CreateAgentEvalDatasetInput{
		ID: "ds_fork", Identifier: "fork", Name: "Fork Dataset",
	})
	if err != nil {
		t.Fatalf("CreateDataset fork: %v", err)
	}
	parentRun, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_parent", DatasetID: parentDataset.ID,
		TargetAgentID: strPtr("agt_eval_a1"), Status: "idle",
		Config: map[string]any{"k": 1},
	})
	if err != nil {
		t.Fatalf("CreateRun parent: %v", err)
	}
	fork, _, err := alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_fork", DatasetID: parentDataset.ID, Status: "idle",
		ParentRunID: &parentRun.ID,
	})
	if err != nil || fork.ParentRunID == nil || *fork.ParentRunID != parentRun.ID ||
		fork.TargetAgentID == nil || *fork.TargetAgentID != "agt_eval_a1" ||
		fork.Config.(map[string]any)["k"] != float64(1) {
		t.Fatalf("CreateRun fork = %#v err=%v", fork, err)
	}
	_, _, err = alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_fork_bad", DatasetID: dataset.ID, Status: "idle",
		ParentRunID: &parentRun.ID,
	})
	requireStoreError(t, err, store.ErrInvalidInput)
	_, _, err = alice.CreateRun(store.CreateAgentEvalRunInput{
		ID: "run_fork_bad_config", DatasetID: parentDataset.ID, Status: "idle",
		ParentRunID: &parentRun.ID, Config: map[string]any{"k": 2},
	})
	requireStoreError(t, err, store.ErrInvalidInput)
}
