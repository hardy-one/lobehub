package core

import (
	"math"
	"testing"
)

func TestEvalRunStatusStateMachine(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{EvalRunStatusIdle, EvalRunStatusPending, true},
		{EvalRunStatusIdle, EvalRunStatusRunning, true},
		{EvalRunStatusIdle, EvalRunStatusCompleted, false},
		{EvalRunStatusPending, EvalRunStatusRunning, true},
		{EvalRunStatusPending, EvalRunStatusAborted, true},
		{EvalRunStatusPending, EvalRunStatusIdle, false},
		{EvalRunStatusRunning, EvalRunStatusCompleted, true},
		{EvalRunStatusRunning, EvalRunStatusFailed, true},
		{EvalRunStatusRunning, EvalRunStatusExternal, true},
		{EvalRunStatusRunning, EvalRunStatusPending, false},
		{EvalRunStatusCompleted, EvalRunStatusCompleted, true},
		{EvalRunStatusCompleted, EvalRunStatusPending, true},
		{EvalRunStatusCompleted, EvalRunStatusRunning, false},
		{EvalRunStatusFailed, EvalRunStatusPending, true},
		{EvalRunStatusAborted, EvalRunStatusPending, true},
		{EvalRunStatusExternal, EvalRunStatusPending, true},
		{EvalRunStatusExternal, EvalRunStatusCompleted, false},
	}
	for _, tc := range cases {
		if got := CanTransitionEvalRunStatus(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionEvalRunStatus(%q, %q) = %v, want %v",
				tc.from, tc.to, got, tc.want)
		}
	}
}

func TestEvalRunTopicStatusStateMachine(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{EvalRunTopicStatusPending, EvalRunTopicStatusRunning, true},
		{EvalRunTopicStatusPending, EvalRunTopicStatusPassed, true},
		{EvalRunTopicStatusRunning, EvalRunTopicStatusFailed, true},
		{EvalRunTopicStatusRunning, EvalRunTopicStatusPending, false},
		{EvalRunTopicStatusPassed, EvalRunTopicStatusFailed, true},
		{EvalRunTopicStatusFailed, EvalRunTopicStatusPassed, true},
		{EvalRunTopicStatusPassed, EvalRunTopicStatusPending, false},
		{EvalRunTopicStatusJudgeError, EvalRunTopicStatusPassed, true},
		{EvalRunTopicStatusJudgeError, EvalRunTopicStatusRunning, false},
		{EvalRunTopicStatusError, EvalRunTopicStatusFailed, false},
		{EvalRunTopicStatusTimeout, EvalRunTopicStatusRunning, false},
		{EvalRunTopicStatusPassed, EvalRunTopicStatusPassed, true},
	}
	for _, tc := range cases {
		if got := CanTransitionEvalRunTopicStatus(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionEvalRunTopicStatus(%q, %q) = %v, want %v",
				tc.from, tc.to, got, tc.want)
		}
	}
}

func TestEvalValidationRules(t *testing.T) {
	if status, err := NormalizeEvalRunInitialStatus(""); err != nil ||
		status != EvalRunStatusIdle {
		t.Fatalf("NormalizeEvalRunInitialStatus empty = %q err=%v", status, err)
	}
	if _, err := NormalizeEvalRunInitialStatus(EvalRunStatusRunning); err == nil {
		t.Fatalf("NormalizeEvalRunInitialStatus running should fail")
	}
	if status, err := NormalizeEvalRunTopicInitialStatus(""); err != nil ||
		status != EvalRunTopicStatusPending {
		t.Fatalf("NormalizeEvalRunTopicInitialStatus empty = %q err=%v", status, err)
	}
	if err := ValidateEvalIdentifier("  "); err == nil {
		t.Fatalf("ValidateEvalIdentifier blank should fail")
	}
	if err := ValidateEvalName("name", "  "); err == nil {
		t.Fatalf("ValidateEvalName blank should fail")
	}
	validMode := "llm-rubric"
	invalidMode := "not-a-mode"
	if err := ValidateEvalMode(&validMode); err != nil {
		t.Fatalf("ValidateEvalMode valid: %v", err)
	}
	if err := ValidateEvalMode(&invalidMode); err == nil {
		t.Fatalf("ValidateEvalMode invalid should fail")
	}
	if err := ValidateEvalMemoryLayer(EvalMemoryLayerIdentity); err != nil {
		t.Fatalf("ValidateEvalMemoryLayer: %v", err)
	}
	if err := ValidateEvalMemoryLayer("bogus"); err == nil {
		t.Fatalf("ValidateEvalMemoryLayer bogus should fail")
	}
	if err := ValidateEvalMemorySource(EvalMemorySourceFixture); err != nil {
		t.Fatalf("ValidateEvalMemorySource: %v", err)
	}
	if err := ValidateEvalMemorySource("bogus"); err == nil {
		t.Fatalf("ValidateEvalMemorySource bogus should fail")
	}
	if err := ValidateEvalEmbedding(make([]float64, EvalEmbeddingDimensions)); err != nil {
		t.Fatalf("ValidateEvalEmbedding 1024: %v", err)
	}
	if err := ValidateEvalEmbedding([]float64{1, 2}); err == nil {
		t.Fatalf("ValidateEvalEmbedding wrong dimension should fail")
	}
	nanEmbedding := make([]float64, EvalEmbeddingDimensions)
	nanEmbedding[0] = math.NaN()
	if err := ValidateEvalEmbedding(nanEmbedding); err == nil {
		t.Fatalf("ValidateEvalEmbedding NaN should fail")
	}
	if !IsFixedLobeBenchMetadata(map[string]any{"kind": "lobe-bench"}) ||
		IsFixedLobeBenchMetadata(map[string]any{"kind": "standard"}) {
		t.Fatalf("IsFixedLobeBenchMetadata mismatch")
	}
	ids, err := NormalizeExperimentBenchmarkIDs([]string{" b1 ", "b2", "b1"}, true)
	if err != nil || len(ids) != 2 || ids[0] != "b1" || ids[1] != "b2" {
		t.Fatalf("NormalizeExperimentBenchmarkIDs = %#v err=%v", ids, err)
	}
	if _, err := NormalizeExperimentBenchmarkIDs(nil, true); err == nil {
		t.Fatalf("NormalizeExperimentBenchmarkIDs empty should fail")
	}
}
