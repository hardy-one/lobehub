package runtimebridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
)

// EvalCaseExecutor implements eval.CaseExecutor over the durable AgentRuntime
// Invoker. The operation id is deterministic per (run, case, attempt) so a
// retried eval trajectory reuses the same operation instead of starting a
// duplicate run.
type EvalCaseExecutor struct {
	invoker Invoker
}

// NewEvalCaseExecutor builds the eval case executor.
func NewEvalCaseExecutor(invoker Invoker) (*EvalCaseExecutor, error) {
	if invoker == nil {
		return nil, errors.New("runtimebridge: eval case executor requires an invoker")
	}
	return &EvalCaseExecutor{invoker: invoker}, nil
}

// ExecuteCase runs one eval attempt and maps the operation result back to the
// eval runner.
func (e *EvalCaseExecutor) ExecuteCase(
	ctx context.Context,
	request eval.CaseExecutionRequest,
) (eval.CaseExecutionResult, error) {
	if e == nil || e.invoker == nil {
		return eval.CaseExecutionResult{}, fmt.Errorf("%w: eval case executor is not configured", eval.ErrExternalEvalUnavailable)
	}
	metadata := map[string]any{
		"source":         "agentEval",
		"evalRunId":      request.RunID,
		"evalTestCaseId": request.TestCaseID,
		"evalAttempt":    request.Attempt,
		"evalTopicId":    request.TopicID,
	}
	if envPrompt, ok := request.Environment["envPrompt"].(string); ok && strings.TrimSpace(envPrompt) != "" {
		metadata["evalEnvironmentPrompt"] = envPrompt
	}
	result, err := e.invoker.Invoke(ctx, InvokeRequest{
		OperationID: evalOperationID(request),
		UserID:      strings.TrimSpace(request.Scope.UserID),
		WorkspaceID: strings.TrimSpace(request.Scope.WorkspaceID),
		AgentID:     firstNonEmptyString(request.AgentID, request.Scope.AgentID),
		TopicID:     request.TopicID,
		Instruction: request.Instruction,
		Model:       request.Model,
		Provider:    request.Provider,
		MaxSteps:    request.MaxSteps,
		Timeout:     request.Timeout,
		Metadata:    metadata,
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return eval.CaseExecutionResult{
				TopicID: request.TopicID, Status: "timeout", Error: err.Error(),
			}, nil
		}
		if errors.Is(err, context.Canceled) {
			return eval.CaseExecutionResult{}, err
		}
		return eval.CaseExecutionResult{
			TopicID: request.TopicID, Status: "error", Error: err.Error(),
		}, nil
	}
	status := result.Status
	switch status {
	case "completed", "done":
		status = "completed"
	case "interrupted":
		status = "error"
	case "timeout":
		status = "timeout"
	case "error":
		status = "error"
	default:
		if result.Error != "" {
			status = "error"
		}
	}
	return eval.CaseExecutionResult{
		TopicID:    request.TopicID,
		Content:    result.Content,
		Reasoning:  result.Reasoning,
		Status:     status,
		Error:      result.Error,
		Usage:      result.Usage,
		Steps:      result.Steps,
		ToolCalls:  result.Usage.ToolCalls,
		LLMCalls:   result.Usage.LLMCalls,
		DurationMs: result.DurationMs,
	}, nil
}

func evalOperationID(request eval.CaseExecutionRequest) string {
	raw := fmt.Sprintf("%s|%s|%d", request.RunID, request.TestCaseID, request.Attempt)
	sum := sha256.Sum256([]byte(raw))
	return "op_eval_" + hex.EncodeToString(sum[:12])
}
