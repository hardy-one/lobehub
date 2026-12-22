package eval_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func benchmarkPackageJSON(t *testing.T, name, expected string) []byte {
	t.Helper()
	encoded, err := json.Marshal(eval.BenchmarkPackage{
		SchemaVersion: 1,
		Benchmark: &eval.BenchmarkPackageItem{
			Identifier:  "smoke-bench",
			Name:        name,
			Description: "imported benchmark",
			Rubrics: []map[string]any{
				{"id": "r1", "name": "contains", "type": "contains", "weight": 1},
			},
			Metadata: map[string]any{"source": "local-package"},
		},
		Dataset: eval.BenchmarkPackageDataset{
			Identifier:  "smoke-dataset",
			Name:        name,
			Description: "imported dataset",
			EvalMode:    "contains",
			EvalConfig:  map[string]any{"passThreshold": 0.6},
			Metadata:    map[string]any{"release": "r1"},
		},
		Environments: []eval.EnvironmentPackage{{
			Identifier: "smoke-env",
			Name:       "Smoke Environment",
			Config:     map[string]any{"envPrompt": "be concise"},
		}},
		Cases: []eval.BenchmarkPackageCase{
			{
				CaseID:        "case-a",
				EnvironmentID: "smoke-env",
				Content:       map[string]any{"input": "correct", "expected": expected},
				Metadata:      map[string]any{"tags": []string{"smoke"}},
			},
			{
				CaseID:  "case-b",
				Content: map[string]any{"input": "correct", "expected": "7"},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal package: %v", err)
	}
	return encoded
}

func TestBenchmarkImportIsIdempotentScopedAndExecutable(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	ctx := context.Background()
	raw := benchmarkPackageJSON(t, "Smoke Bench", "42")

	first, err := h.importer.ImportPackage(ctx, eval.RunScope{UserID: evalUser}, raw, false)
	if err != nil {
		t.Fatalf("ImportPackage first: %v", err)
	}
	if first.BenchmarkID == "" || first.DatasetID == "" || len(first.EnvironmentIDs) != 1 ||
		first.CreatedCases != 2 || first.UpdatedCases != 0 || first.SkippedCases != 0 {
		t.Fatalf("first import result = %+v", first)
	}
	dataset, err := h.store.GetDataset(ctx, first.DatasetID)
	if err != nil {
		t.Fatalf("GetDataset: %v", err)
	}
	if dataset.BenchmarkID == nil || *dataset.BenchmarkID != first.BenchmarkID ||
		dataset.EvalMode == nil || *dataset.EvalMode != "contains" {
		t.Fatalf("imported dataset = %+v", dataset)
	}
	cases, total, err := h.store.ListTestCases(ctx, store.ListAgentEvalTestCasesParams{
		DatasetID: first.DatasetID, Limit: 10,
	})
	if err != nil || total != 2 || len(cases) != 2 {
		t.Fatalf("imported cases = %d total=%d err=%v", len(cases), total, err)
	}
	if cases[0].EnvironmentID == nil || *cases[0].EnvironmentID != first.EnvironmentIDs[0] {
		t.Fatalf("case environment = %v, want %s", cases[0].EnvironmentID, first.EnvironmentIDs[0])
	}

	// Idempotent re-import with replace=false leaves every case untouched.
	second, err := h.importer.ImportPackage(ctx, eval.RunScope{UserID: evalUser}, raw, false)
	if err != nil {
		t.Fatalf("ImportPackage second: %v", err)
	}
	if second.DatasetID != first.DatasetID || second.CreatedCases != 0 ||
		second.UpdatedCases != 0 || second.SkippedCases != 2 {
		t.Fatalf("second import result = %+v", second)
	}

	// Scope isolation: another user imports the same package into their scope.
	other, err := h.importer.ImportPackage(ctx, eval.RunScope{UserID: evalOther}, raw, false)
	if err != nil {
		t.Fatalf("ImportPackage other scope: %v", err)
	}
	if other.DatasetID == first.DatasetID || other.BenchmarkID == first.BenchmarkID {
		t.Fatalf("cross-scope import reused ids: first=%+v other=%+v", first, other)
	}

	// replace=true updates the dataset/cases and appends a new case.
	var replacement eval.BenchmarkPackage
	if err := json.Unmarshal(raw, &replacement); err != nil {
		t.Fatalf("unmarshal package: %v", err)
	}
	replacement.Dataset.Name = "Smoke Bench v2"
	replacement.Cases[0].Content["expected"] = "43"
	replacement.Cases = append(replacement.Cases, eval.BenchmarkPackageCase{
		CaseID:  "case-c",
		Content: map[string]any{"input": "correct", "expected": "9"},
	})
	replacementJSON, err := json.Marshal(replacement)
	if err != nil {
		t.Fatalf("marshal replacement: %v", err)
	}
	third, err := h.importer.ImportPackage(ctx, eval.RunScope{UserID: evalUser}, replacementJSON, true)
	if err != nil {
		t.Fatalf("ImportPackage replacement: %v", err)
	}
	if third.DatasetID != first.DatasetID || third.CreatedCases != 1 ||
		third.UpdatedCases != 2 || !third.Replaced {
		t.Fatalf("replacement import result = %+v", third)
	}
	updated, err := h.store.GetDataset(ctx, first.DatasetID)
	if err != nil || updated.Name != "Smoke Bench v2" {
		t.Fatalf("replaced dataset = %+v err=%v", updated, err)
	}

	// Invalid packages are rejected before any write.
	invalid := []byte(`{"dataset":{"identifier":"bad","name":"Bad"},"cases":[{}]}`)
	if _, err := h.importer.ImportPackage(ctx, eval.RunScope{UserID: evalUser}, invalid, false); err == nil {
		t.Fatalf("invalid package import succeeded")
	}

	// The imported dataset executes through the closed loop.
	h.createRun("run_imported", first.DatasetID, map[string]any{"k": 1})
	h.startRunPersonal("run_imported", eval.StartOptions{})
	h.waitIdle()
	run := h.getRun("run_imported")
	if run.Status != core.EvalRunStatusCompleted {
		t.Fatalf("imported run status = %q", run.Status)
	}
	metrics := decodeMetrics(t, run.Metrics)
	if metrics.TotalCases != 3 || metrics.PassedCases != 3 || metrics.PassRate != 1 {
		t.Fatalf("imported run metrics = %+v", metrics)
	}
	if h.executor.CallCount() != 3 {
		t.Fatalf("imported run executor calls = %d", h.executor.CallCount())
	}
	var envPromptValue string
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT config->>'envPrompt' FROM agent_eval_environments
		WHERE id = $1::uuid`, first.EnvironmentIDs[0]).Scan(&envPromptValue); err != nil ||
		envPromptValue != "be concise" {
		t.Fatalf("stored environment prompt = %q err=%v", envPromptValue, err)
	}
}
