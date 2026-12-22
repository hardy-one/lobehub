package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// LocalExternalEvalAdapter is an in-process external evaluation adapter that
// requires no network. Submit records a pending submission; Poll returns
// pending until pollAfter polls have happened and then grades deterministically
// with the injected scorer. It is the local fake used by tests and local dev.
type LocalExternalEvalAdapter struct {
	mu          sync.Mutex
	scorer      *Scorer
	pollAfter   int
	submissions map[string]*localExternalSubmission
	order       []string
}

type localExternalSubmission struct {
	request ExternalEvalRequest
	polls   int
	result  *ExternalEvalResult
}

// NewLocalExternalEvalAdapter builds the local external eval adapter.
func NewLocalExternalEvalAdapter(scorer *Scorer, pollAfter int) *LocalExternalEvalAdapter {
	if scorer == nil {
		scorer = NewScorer(nil)
	}
	if pollAfter < 1 {
		pollAfter = 1
	}
	return &LocalExternalEvalAdapter{
		scorer:      scorer,
		pollAfter:   pollAfter,
		submissions: map[string]*localExternalSubmission{},
	}
}

// Submit records a pending external evaluation.
func (a *LocalExternalEvalAdapter) Submit(
	ctx context.Context,
	request ExternalEvalRequest,
) (ExternalEvalResult, error) {
	if err := ctx.Err(); err != nil {
		return ExternalEvalResult{}, err
	}
	externalID := localExternalID(request)
	a.mu.Lock()
	defer a.mu.Unlock()
	if existing, ok := a.submissions[externalID]; ok {
		if existing.result != nil {
			return *existing.result, nil
		}
		return ExternalEvalResult{ExternalID: externalID, Status: "pending"}, nil
	}
	a.submissions[externalID] = &localExternalSubmission{
		request: request,
		polls:   0,
	}
	a.order = append(a.order, externalID)
	return ExternalEvalResult{ExternalID: externalID, Status: "pending"}, nil
}

// Poll advances one submission and returns its verdict when ready.
func (a *LocalExternalEvalAdapter) Poll(
	ctx context.Context,
	request ExternalEvalPollRequest,
) (ExternalEvalResult, error) {
	if err := ctx.Err(); err != nil {
		return ExternalEvalResult{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	submission, ok := a.submissions[request.ExternalID]
	if !ok {
		return ExternalEvalResult{}, fmt.Errorf("eval: external submission %q not found", request.ExternalID)
	}
	if submission.result != nil {
		return *submission.result, nil
	}
	submission.polls++
	if submission.polls < a.pollAfter {
		return ExternalEvalResult{ExternalID: request.ExternalID, Status: "pending"}, nil
	}
	result, err := a.evaluate(ctx, submission.request)
	if err != nil {
		return ExternalEvalResult{}, err
	}
	result.ExternalID = request.ExternalID
	submission.result = &result
	return result, nil
}

func (a *LocalExternalEvalAdapter) evaluate(
	ctx context.Context,
	request ExternalEvalRequest,
) (ExternalEvalResult, error) {
	if boolFromMap(request.EvalConfig, "externalSimulateFailure", false) {
		return ExternalEvalResult{
			Status: "failed",
			Reason: "external evaluator reported a failure",
		}, nil
	}
	evalMode := request.EvalMode
	if evalMode == "" || evalMode == "external" {
		if request.Expected != "" {
			evalMode = "contains"
		} else {
			evalMode = ""
		}
	}
	scored, err := a.scorer.Evaluate(ctx, ScoreInput{
		Input:      request.Input,
		Expected:   request.Expected,
		Actual:     request.Actual,
		Rubrics:    request.Rubrics,
		EvalMode:   evalMode,
		EvalConfig: request.EvalConfig,
	})
	if err != nil {
		return ExternalEvalResult{}, err
	}
	details := map[string]any{
		"rubricScores": scored.RubricScores,
	}
	if scored.JudgeError != "" {
		details["judgeError"] = scored.JudgeError
	}
	result := ExternalEvalResult{
		Status:  "completed",
		Score:   &scored.Score,
		Passed:  &scored.Passed,
		Reason:  scored.Reason,
		Details: details,
	}
	if scored.JudgeError != "" {
		result.Status = "failed"
		result.Passed = nil
	}
	return result, nil
}

// PendingCount reports how many submissions have not reached a verdict.
func (a *LocalExternalEvalAdapter) PendingCount() int {
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pending := 0
	for _, submission := range a.submissions {
		if submission.result == nil {
			pending++
		}
	}
	return pending
}

func localExternalID(request ExternalEvalRequest) string {
	raw := fmt.Sprintf("%s|%s|%d|%s", request.RunID, request.TestCaseID, request.Attempt, request.Expected)
	sum := sha256.Sum256([]byte(raw))
	return "ext_" + hex.EncodeToString(sum[:12])
}

// ErrExternalEvalUnavailable is returned when no external adapter is wired.
var ErrExternalEvalUnavailable = errors.New("eval: external evaluation adapter is not configured")

// ExternalFromEvalResult extracts the external status from a stored eval result.
func ExternalFromEvalResult(evalResult any) (externalID string, status string) {
	values := mapFromAny(evalResult)
	if values == nil {
		return "", ""
	}
	externalID = stringFromMap(values, "externalId", "")
	status = strings.TrimSpace(stringFromMap(values, "externalStatus", ""))
	return externalID, status
}
