package eval_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/workflow"
)

func decodeMetrics(t *testing.T, raw any) eval.RunMetrics {
	t.Helper()
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal metrics: %v", err)
	}
	var metrics eval.RunMetrics
	if err := json.Unmarshal(encoded, &metrics); err != nil {
		t.Fatalf("unmarshal metrics: %v", err)
	}
	return metrics
}

func TestRunExecutesScoresAndFinalizes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
		{ID: "case_1", Input: "correct", Expected: "42"},
		{ID: "case_2", Input: "wrong", Expected: "42"},
	})
	h.createRun("run_main", datasetID, map[string]any{"k": 1, "executionMode": "internal"})

	h.startRunPersonal("run_main", eval.StartOptions{})
	h.waitIdle()

	run := h.getRun("run_main")
	if run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("run status = %q, want completed", run.Status)
	}
	if run.StartedAt == nil {
		t.Fatalf("run startedAt is nil")
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.TotalCases != 2 || metrics.CompletedCases != 2 ||
		metrics.PassedCases != 1 || metrics.FailedCases != 1 {
		t.Fatalf("metrics counts = %+v", metrics)
	}
	if metrics.PassRate != 0.5 || metrics.AverageScore != 0.5 {
		t.Fatalf("metrics rates = %+v", metrics)
	}
	if metrics.TotalTokens == nil || *metrics.TotalTokens != 300 ||
		metrics.Steps == nil || *metrics.Steps != 4 ||
		metrics.ToolCalls == nil || *metrics.ToolCalls != 2 ||
		metrics.LLMCalls == nil || *metrics.LLMCalls != 2 {
		t.Fatalf("metrics usage = %+v", metrics)
	}
	if metrics.TotalCost == nil || *metrics.TotalCost != 0.02469 {
		t.Fatalf("metrics cost = %v, want 0.02469", metrics.TotalCost)
	}

	topics := h.listRunTopics("run_main")
	if len(topics) != 2 {
		t.Fatalf("run topics = %d, want 2", len(topics))
	}
	statuses := map[string]int{}
	for _, topic := range topics {
		statuses[stringValue(topic.Status)]++
		var topicCount int
		if err := pgtest.DB.QueryRowContext(context.Background(),
			`SELECT COUNT(*) FROM topics WHERE id = $1`, topic.TopicID).Scan(&topicCount); err != nil || topicCount != 1 {
			t.Fatalf("provisioned topic %s count=%d err=%v", topic.TopicID, topicCount, err)
		}
	}
	if statuses["passed"] != 1 || statuses["failed"] != 1 {
		t.Fatalf("run topic statuses = %+v", statuses)
	}

	memories := h.listMemories("run_main")
	if len(memories) != 1 {
		t.Fatalf("extracted memories = %d, want 1", len(memories))
	}
	if memories[0].Source != "agent" || memories[0].Layer != "preference" ||
		memories[0].RunID != "run_main" {
		t.Fatalf("memory = %+v", memories[0])
	}

	// A second trigger without Force is an idempotent no-op.
	h.startRunPersonal("run_main", eval.StartOptions{})
	h.waitIdle()
	if h.executor.CallCount() != 2 {
		t.Fatalf("executor calls after re-trigger = %d, want 2", h.executor.CallCount())
	}
	if run := h.getRun("run_main"); run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("run status after retrigger = %q", run.Status)
	}
}

func TestRunDryRunPaginationAndMemoryFixture(t *testing.T) {
	h := newHarness(t, harnessOptions{pageSize: 1})

	environment, err := h.store.CreateEnvironment(context.Background(), store.CreateAgentEvalEnvironmentInput{
		Name: "fixture env",
		Config: map[string]any{"memory": map[string]any{
			"preferences": []any{map[string]any{"title": "tone", "directives": "be brief"}},
			"seededAt":    "2026-12-01T00:00:00Z",
		}},
	})
	if err != nil {
		t.Fatalf("CreateEnvironment: %v", err)
	}
	datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
		{ID: "case_1", Input: "correct", Expected: "a", EnvironmentID: &environment.ID},
		{ID: "case_2", Input: "correct", Expected: "b"},
		{ID: "case_3", Input: "correct", Expected: "c"},
	})
	h.createRun("run_dry", datasetID, map[string]any{"k": 1})
	if err := h.runner.Execute(context.Background(), workflow.AgentEvalRunArgs{
		Action: workflow.ActionAgentEvalRunBenchmark,
		RunID:  "run_dry",
		UserID: evalUser,
		DryRun: true,
	}); err != nil {
		t.Fatalf("dry run Execute: %v", err)
	}
	dryRun := h.getRun("run_dry")
	if dryRun.Status != core.EvalRunStatusIdle {
		t.Fatalf("dry run status = %q, want idle", dryRun.Status)
	}
	metrics := decodeMetrics(t, dryRun.Metrics)
	if metrics.TotalCases != 3 || metrics.PendingCases != 3 {
		t.Fatalf("dry run metrics = %+v", metrics)
	}
	if h.executor.CallCount() != 0 {
		t.Fatalf("dry run executed %d cases", h.executor.CallCount())
	}

	h.startRunPersonal("run_dry", eval.StartOptions{})
	h.waitIdle()
	finalRun := h.getRun("run_dry")
	if finalRun.Status != core.EvalRunStatusCompleted {
		t.Fatalf("paginated run status = %q", finalRun.Status)
	}
	metrics = decodeMetrics(t, finalRun.Metrics)
	if metrics.TotalCases != 3 || metrics.PassedCases != 3 || metrics.PassRate != 1 {
		t.Fatalf("paginated metrics = %+v", metrics)
	}
	if h.executor.CallCount() != 3 {
		t.Fatalf("paginated executor calls = %d, want 3", h.executor.CallCount())
	}
	memories := h.listMemories("run_dry")
	var fixtureCount, agentCount int
	for _, memory := range memories {
		switch memory.Source {
		case "fixture":
			fixtureCount++
			if memory.CapturedAt.UTC().Format(time.RFC3339) != "2026-12-01T00:00:00Z" {
				t.Fatalf("fixture capturedAt = %v", memory.CapturedAt)
			}
		case "agent":
			agentCount++
		}
	}
	if fixtureCount != 1 || agentCount != 3 {
		t.Fatalf("memory sources fixture=%d agent=%d", fixtureCount, agentCount)
	}
}

func TestRunFailureAndTimeoutRecorded(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
		{ID: "case_error", Input: "error", Expected: "x"},
		{ID: "case_timeout", Input: "timeout", Expected: "x"},
	})
	h.createRun("run_fail", datasetID, map[string]any{"k": 1})
	h.startRunPersonal("run_fail", eval.StartOptions{})
	h.waitIdle()

	run := h.getRun("run_fail")
	if run.Status != core.EvalRunStatusFailed {
		t.Fatalf("run status = %q, want failed", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.ErrorCases != 1 || metrics.TimeoutCases != 1 || metrics.PassedCases != 0 {
		t.Fatalf("failure metrics = %+v", metrics)
	}
	statuses := map[string]int{}
	for _, topic := range h.listRunTopics("run_fail") {
		statuses[stringValue(topic.Status)]++
	}
	if statuses["error"] != 1 || statuses["timeout"] != 1 {
		t.Fatalf("failure topic statuses = %+v", statuses)
	}
}

func TestRunJudgeErrorFailsClosedIntoJudgeError(t *testing.T) {
	h := newHarness(t, harnessOptions{
		judge: &stubJudge{err: errors.New("judge model unavailable")},
	})
	datasetID := h.seedDataset("", nil, "llm-rubric", map[string]any{
		"criteria": "must equal 42",
	}, []seedCase{
		{ID: "case_judge", Input: "correct", Expected: "42"},
	})
	h.createRun("run_judge", datasetID, map[string]any{"k": 1})
	h.startRunPersonal("run_judge", eval.StartOptions{})
	h.waitIdle()

	run := h.getRun("run_judge")
	if run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("judge-error run status = %q, want completed", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.JudgeErrorCases != 1 || metrics.PassedCases != 0 || metrics.FailedCases != 0 {
		t.Fatalf("judge-error metrics = %+v", metrics)
	}
	topics := h.listRunTopics("run_judge")
	if len(topics) != 1 || stringValue(topics[0].Status) != "judge_error" {
		t.Fatalf("judge-error topic = %+v", topics)
	}
	if topics[0].Passed != nil || topics[0].Score != nil {
		t.Fatalf("judge-error topic must not have passed/score: %+v", topics[0])
	}
	encoded, _ := json.Marshal(topics[0].EvalResult)
	if !json.Valid(encoded) || !containsText(string(encoded), "judge model unavailable") {
		t.Fatalf("judge-error evalResult = %s", encoded)
	}
}

func TestRunAbortedBeforeStartAndDuringExecution(t *testing.T) {
	t.Run("before start", func(t *testing.T) {
		h := newHarness(t, harnessOptions{})
		datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
			{ID: "case_1", Input: "correct", Expected: "ok"},
		})
		h.createRun("run_abort_pre", datasetID, map[string]any{"k": 1})
		if _, _, err := h.store.UpdateRunStatus(context.Background(), "run_abort_pre",
			store.UpdateAgentEvalRunStatusInput{Status: core.EvalRunStatusAborted}); err != nil {
			t.Fatalf("abort run: %v", err)
		}
		h.startRunPersonal("run_abort_pre", eval.StartOptions{})
		h.waitIdle()
		if run := h.getRun("run_abort_pre"); run.Status != core.EvalRunStatusAborted {
			t.Fatalf("pre-aborted status = %q", run.Status)
		}
		if h.executor.CallCount() != 0 {
			t.Fatalf("pre-aborted executor calls = %d", h.executor.CallCount())
		}
	})

	t.Run("during execution", func(t *testing.T) {
		runID := "run_abort_mid"
		h := newHarness(t, harnessOptions{
			onCase: func(eval.CaseExecutionRequest) {
				if _, err := pgtest.DB.ExecContext(context.Background(),
					`UPDATE agent_eval_runs SET status = 'aborted' WHERE id = $1`, runID); err != nil {
					t.Errorf("abort update: %v", err)
				}
			},
		})
		datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
			{ID: "case_1", Input: "correct", Expected: "ok"},
		})
		h.createRun(runID, datasetID, map[string]any{"k": 1})
		h.startRunPersonal(runID, eval.StartOptions{})
		h.waitIdle()
		if run := h.getRun(runID); run.Status != core.EvalRunStatusAborted {
			t.Fatalf("mid-aborted status = %q", run.Status)
		}
		if h.executor.CallCount() != 1 {
			t.Fatalf("mid-aborted executor calls = %d, want 1", h.executor.CallCount())
		}
		topics := h.listRunTopics(runID)
		if len(topics) != 1 || stringValue(topics[0].Status) != "error" {
			t.Fatalf("mid-aborted topics = %+v", topics)
		}
		encoded, _ := json.Marshal(topics[0].EvalResult)
		if !containsText(string(encoded), "aborted") {
			t.Fatalf("mid-aborted evalResult = %s", encoded)
		}
	})
}

func TestRunKThreadsPassAtK(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	datasetID := h.seedDataset("", nil, "contains", nil, []seedCase{
		{ID: "case_flaky", Input: "flaky", Expected: "ok"},
	})
	h.createRun("run_k", datasetID, map[string]any{"k": 2})
	h.startRunPersonal("run_k", eval.StartOptions{})
	h.waitIdle()

	run := h.getRun("run_k")
	if run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("k run status = %q", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.TotalCases != 1 || metrics.PassedCases != 1 ||
		metrics.PassAtK == nil || *metrics.PassAtK != 1 ||
		metrics.PassAllK == nil || *metrics.PassAllK != 0 ||
		metrics.AverageScore != 0.5 {
		t.Fatalf("k metrics = %+v", metrics)
	}
	topics := h.listRunTopics("run_k")
	if len(topics) != 2 {
		t.Fatalf("k run topics = %d, want 2", len(topics))
	}
	if h.executor.CallCount() != 2 {
		t.Fatalf("k executor calls = %d", h.executor.CallCount())
	}
}

func TestRunExternalAdapterClosedLoop(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	datasetID := h.seedDataset("", nil, "external", nil, []seedCase{
		{ID: "case_ext", Input: "correct", Expected: "42"},
	})
	h.createRun("run_ext", datasetID, map[string]any{"k": 1})
	h.startRunPersonal("run_ext", eval.StartOptions{})
	h.waitIdle()

	run := h.getRun("run_ext")
	if run.Status != core.EvalRunStatusExternal {
		t.Fatalf("external run status = %q, want external", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.ExternalCases != 1 || metrics.PassedCases != 0 {
		t.Fatalf("external metrics = %+v", metrics)
	}
	topics := h.listRunTopics("run_ext")
	if len(topics) != 1 || stringValue(topics[0].Status) != "external" {
		t.Fatalf("external topic = %+v", topics)
	}

	count, err := h.runner.ResumeRun(context.Background(), eval.RunScope{UserID: evalUser}, "run_ext")
	if err != nil || count != 1 {
		t.Fatalf("ResumeRun count=%d err=%v", count, err)
	}
	h.waitIdle()
	finalRun := h.getRun("run_ext")
	if finalRun.Status != core.EvalRunStatusCompleted {
		t.Fatalf("resumed run status = %q, want completed", finalRun.Status)
	}
	metrics = decodeMetrics(t, finalRun.Metrics)
	if metrics.PassedCases != 1 || metrics.ExternalCases != 0 || metrics.PassRate != 1 {
		t.Fatalf("resumed metrics = %+v", metrics)
	}
	topics = h.listRunTopics("run_ext")
	if len(topics) != 1 || stringValue(topics[0].Status) != "passed" {
		t.Fatalf("resumed topic = %+v", topics)
	}
	if h.executor.CallCount() != 1 {
		t.Fatalf("resume re-executed the case: calls=%d", h.executor.CallCount())
	}
}

func TestRunExternalAdapterFailure(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	datasetID := h.seedDataset("", nil, "external", nil, []seedCase{
		{ID: "case_ext_fail", Input: "correct", Expected: "42",
			EvalConfig: map[string]any{"externalSimulateFailure": true}},
	})
	h.createRun("run_ext_fail", datasetID, map[string]any{"k": 1})
	h.startRunPersonal("run_ext_fail", eval.StartOptions{})
	h.waitIdle()
	if run := h.getRun("run_ext_fail"); run.Status != core.EvalRunStatusExternal {
		t.Fatalf("external failure run status = %q", run.Status)
	}
	if _, err := h.runner.ResumeRun(context.Background(), eval.RunScope{UserID: evalUser}, "run_ext_fail"); err != nil {
		t.Fatalf("ResumeRun: %v", err)
	}
	h.waitIdle()
	run := h.getRun("run_ext_fail")
	if run.Status != core.EvalRunStatusFailed {
		t.Fatalf("external failure final status = %q, want failed", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.ErrorCases != 1 || metrics.ExternalCases != 0 {
		t.Fatalf("external failure metrics = %+v", metrics)
	}
}

func TestWorkspaceScopedExecution(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	workspace := evalWorkspace
	workspaceStore := store.NewAgentEvalStore(pgtest.DB, store.AgentEvalStoreOptions{
		UserID: evalUser, WorkspaceID: &workspace,
	})
	ctx := context.Background()
	if _, err := workspaceStore.CreateDataset(ctx, store.CreateAgentEvalDatasetInput{
		ID: "ds_ws", Identifier: "ds_ws", Name: "Workspace Dataset",
	}); err != nil {
		t.Fatalf("CreateDataset workspace: %v", err)
	}
	mode := "contains"
	if _, err := workspaceStore.CreateTestCase(ctx, store.CreateAgentEvalTestCaseInput{
		ID: "case_ws", DatasetID: "ds_ws",
		Content:  map[string]any{"input": "correct", "expected": "ws-ok"},
		EvalMode: &mode,
	}); err != nil {
		t.Fatalf("CreateTestCase workspace: %v", err)
	}
	if _, _, err := workspaceStore.CreateRun(ctx, store.CreateAgentEvalRunInput{
		ID: "run_ws", DatasetID: "ds_ws", Status: "idle", Config: map[string]any{"k": 1},
	}); err != nil {
		t.Fatalf("CreateRun workspace: %v", err)
	}
	if _, err := h.scheduler.StartRun(ctx, eval.RunScope{
		UserID: evalUser, WorkspaceID: evalWorkspace,
	}, "run_ws", eval.StartOptions{}); err != nil {
		t.Fatalf("StartRun workspace: %v", err)
	}
	h.waitIdle()
	run, err := workspaceStore.GetRun(ctx, "run_ws")
	if err != nil {
		t.Fatalf("GetRun workspace: %v", err)
	}
	if run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("workspace run status = %q", run.Status)
	}
	if _, err := h.store.GetRun(ctx, "run_ws"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("personal store read workspace run err = %v", err)
	}
}

func containsText(haystack, needle string) bool {
	return len(needle) == 0 || (len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for index := 0; index+len(needle) <= len(haystack); index++ {
		if haystack[index:index+len(needle)] == needle {
			return index
		}
	}
	return -1
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
