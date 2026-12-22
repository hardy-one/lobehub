package eval_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
)

type stubJudge struct {
	calls   int
	result  eval.JudgeResult
	err     error
	request eval.JudgeRequest
}

func (j *stubJudge) Judge(_ context.Context, request eval.JudgeRequest) (eval.JudgeResult, error) {
	j.calls++
	j.request = request
	return j.result, j.err
}

func TestScorerDeterministicRubrics(t *testing.T) {
	scorer := eval.NewScorer(nil)
	ctx := context.Background()

	result, err := scorer.Evaluate(ctx, eval.ScoreInput{
		Input:    "what is 6*7",
		Expected: "42",
		Actual:   "The answer is 42",
		EvalMode: "contains",
	})
	if err != nil || !result.Passed || result.Score != 1 {
		t.Fatalf("contains result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Expected: "Hello World",
		Actual:   "  hello world  ",
		EvalMode: "equals",
	})
	if err != nil || !result.Passed {
		t.Fatalf("equals result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Expected:   "42",
		Actual:     "value: 42.004",
		EvalMode:   "numeric",
		EvalConfig: map[string]any{"tolerance": 0.01},
	})
	if err != nil || !result.Passed {
		t.Fatalf("numeric result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Expected: "42",
		Actual:   "43",
		EvalMode: "numeric",
	})
	if err != nil || result.Passed {
		t.Fatalf("numeric mismatch result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Actual:   `{"answer": 42, "tags": ["a"]}`,
		EvalMode: "json-schema",
		EvalConfig: map[string]any{"schema": map[string]any{
			"type":     "object",
			"required": []any{"answer"},
			"properties": map[string]any{
				"answer": map[string]any{"type": "integer"},
				"tags":   map[string]any{"type": "array"},
			},
		}},
	})
	if err != nil || !result.Passed {
		t.Fatalf("json-schema result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Actual:   `{"answer": "not-an-int"}`,
		EvalMode: "json-schema",
		EvalConfig: map[string]any{"schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"answer": map[string]any{"type": "integer"},
			},
		}},
	})
	if err != nil || result.Passed {
		t.Fatalf("json-schema invalid result = %+v err=%v", result, err)
	}

	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Expected:   "kitten",
		Actual:     "sitten",
		EvalMode:   "levenshtein",
		EvalConfig: map[string]any{"threshold": 0.6},
	})
	if err != nil || !result.Passed || result.Score < 0.6 {
		t.Fatalf("levenshtein result = %+v err=%v", result, err)
	}

	// Weighted benchmark rubrics with passThreshold.
	result, err = scorer.Evaluate(ctx, eval.ScoreInput{
		Expected: "yes",
		Actual:   "yes and no",
		Rubrics: []eval.Rubric{
			{ID: "r1", Type: "contains", Weight: 3},
			{ID: "r2", Type: "equals", Weight: 1},
		},
		EvalConfig: map[string]any{"passThreshold": 0.7},
	})
	if err != nil || !result.Passed || result.Score != 0.75 {
		t.Fatalf("weighted result = %+v err=%v", result, err)
	}

	// No rubrics and no expected fails closed as a judge error.
	result, err = scorer.Evaluate(ctx, eval.ScoreInput{Actual: "something"})
	if err != nil || result.Passed || result.JudgeError == "" {
		t.Fatalf("missing rubric result = %+v err=%v", result, err)
	}
}

func TestScorerLLMJudgeAndChecklist(t *testing.T) {
	ctx := context.Background()

	// No judge port: judge-backed rubrics fail closed.
	result, err := eval.NewScorer(nil).Evaluate(ctx, eval.ScoreInput{
		Expected:   "42",
		Actual:     "41",
		EvalMode:   "llm-rubric",
		EvalConfig: map[string]any{"judgePrompt": "must answer 42"},
	})
	if err != nil || result.Passed || result.JudgeError == "" {
		t.Fatalf("missing judge result = %+v err=%v", result, err)
	}

	judge := &stubJudge{result: eval.JudgeResult{Score: 1, Passed: true, Reason: "matches"}}
	result, err = eval.NewScorer(judge).Evaluate(ctx, eval.ScoreInput{
		Expected:   "42",
		Actual:     "42",
		EvalMode:   "llm-rubric",
		EvalConfig: map[string]any{"judgePrompt": "must answer 42"},
	})
	if err != nil || !result.Passed || judge.calls != 1 {
		t.Fatalf("judge result = %+v err=%v calls=%d", result, err, judge.calls)
	}
	if judge.request.Criteria != "must answer 42" {
		t.Fatalf("judge criteria = %q, want judgePrompt fallback", judge.request.Criteria)
	}

	// A failing judge is a judge error, never a pass.
	failing := &stubJudge{err: errors.New("provider unavailable")}
	result, err = eval.NewScorer(failing).Evaluate(ctx, eval.ScoreInput{
		Expected:   "42",
		Actual:     "42",
		EvalMode:   "llm-rubric",
		EvalConfig: map[string]any{"criteria": "must answer 42"},
	})
	if err != nil || result.Passed || result.JudgeError == "" {
		t.Fatalf("judge failure result = %+v err=%v", result, err)
	}

	// Rule checklist is a gating rubric: one violated rule fails the case.
	checklist := &stubJudge{result: eval.JudgeResult{Verdicts: []eval.RuleVerdict{
		{Index: 1, Verdict: "satisfied", Reason: "ok"},
		{Index: 2, Verdict: "violated", Reason: "missing"},
	}}}
	result, err = eval.NewScorer(checklist).Evaluate(ctx, eval.ScoreInput{
		Actual:   "done",
		EvalMode: "rule-checklist",
		EvalConfig: map[string]any{
			"criteria": "Must: answer\nMust not: invent sources",
		},
	})
	if err != nil || result.Passed || result.Score != 0.5 {
		t.Fatalf("checklist result = %+v err=%v", result, err)
	}

	// Missing verdicts are reported as a judge error.
	incomplete := &stubJudge{result: eval.JudgeResult{Verdicts: []eval.RuleVerdict{
		{Index: 1, Verdict: "satisfied"},
	}}}
	result, err = eval.NewScorer(incomplete).Evaluate(ctx, eval.ScoreInput{
		Actual:   "done",
		EvalMode: "rule-checklist",
		EvalConfig: map[string]any{
			"criteria": "Must: answer\nMust: cite",
		},
	})
	if err != nil || result.Passed || result.JudgeError == "" {
		t.Fatalf("incomplete checklist result = %+v err=%v", result, err)
	}
}
