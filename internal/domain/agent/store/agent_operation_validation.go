package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

func normalizeCreateOperationInput(
	op string,
	input CreateAgentOperationInput,
	now time.Time,
) (CreateAgentOperationInput, error) {
	input.ID = strings.TrimSpace(input.ID)
	if input.ID == "" {
		input.ID = "op_" + uuid.NewString()
	}
	status, err := core.NormalizeOperationInitialStatus(input.Status)
	if err != nil {
		return input, invalidInputError(op, err.Error())
	}
	input.Status = status
	input.Currency = strings.TrimSpace(input.Currency)
	if input.Currency == "" {
		input.Currency = "USD"
	}
	input.AgentID = normalizeOptionalID(input.AgentID)
	input.TopicID = normalizeOptionalID(input.TopicID)
	input.ThreadID = normalizeOptionalID(input.ThreadID)
	input.TaskID = normalizeOptionalID(input.TaskID)
	input.ChatGroupID = normalizeOptionalID(input.ChatGroupID)
	input.ParentOperationID = normalizeOptionalID(input.ParentOperationID)
	input.Model = normalizeOptionalID(input.Model)
	input.Provider = normalizeOptionalID(input.Provider)
	input.Trigger = normalizeOptionalID(input.Trigger)
	input.TraceS3Key = normalizeOptionalID(input.TraceS3Key)
	input.VerifyStatus = normalizeOptionalID(input.VerifyStatus)
	if input.Metadata == nil {
		input.Metadata = map[string]any{}
	}
	if input.StartedAt != nil {
		started := input.StartedAt.UTC()
		input.StartedAt = &started
	}
	if input.VerifyPlanConfirmedAt != nil {
		confirmed := input.VerifyPlanConfirmedAt.UTC()
		input.VerifyPlanConfirmedAt = &confirmed
	}
	if input.Status == core.OperationStatusRunning && input.StartedAt == nil {
		started := now
		input.StartedAt = &started
	}
	if err := validateOperationNumericFields(
		op,
		input.TotalCost,
		input.StepCount,
		input.MaxSteps,
		input.TotalInputTokens,
		input.TotalOutputTokens,
		input.TotalTokens,
		input.LLMCalls,
		input.ToolCalls,
		input.HumanInterventions,
		input.ProcessingTimeMs,
		input.HumanWaitingTimeMs,
	); err != nil {
		return input, err
	}
	for field, value := range map[string]map[string]any{
		"modelRuntimeConfig": input.ModelRuntimeConfig,
		"appContext":         input.AppContext,
		"interruption":       input.Interruption,
		"error":              input.Error,
		"cost":               input.Cost,
		"usage":              input.Usage,
		"costLimit":          input.CostLimit,
	} {
		if value != nil {
			if err := core.ValidateJSONObject(field, value); err != nil {
				return input, invalidInputError(op, err.Error())
			}
		}
	}
	if err := core.ValidateJSONObject("metadata", input.Metadata); err != nil {
		return input, invalidInputError(op, err.Error())
	}
	if err := core.ValidateOptionalJSON("verifyPlan", input.VerifyPlan); err != nil {
		return input, invalidInputError(op, err.Error())
	}
	return input, nil
}

func validateOperationNumericFields(
	op string,
	totalCost *float64,
	stepCount, maxSteps *int,
	totalInputTokens, totalOutputTokens, totalTokens *int64,
	llmCalls, toolCalls, humanInterventions, processingTimeMs, humanWaitingTimeMs *int,
) error {
	if totalCost != nil {
		if err := core.ValidateFiniteNumber("totalCost", *totalCost); err != nil {
			return invalidInputError(op, err.Error())
		}
		if *totalCost < 0 {
			return invalidInputError(op, "totalCost must not be negative")
		}
	}
	checks := []struct {
		field string
		value *int
	}{
		{"stepCount", stepCount},
		{"maxSteps", maxSteps},
		{"llmCalls", llmCalls},
		{"toolCalls", toolCalls},
		{"humanInterventions", humanInterventions},
		{"processingTimeMs", processingTimeMs},
		{"humanWaitingTimeMs", humanWaitingTimeMs},
	}
	for _, check := range checks {
		if check.value != nil && *check.value < 0 {
			return invalidInputError(op, check.field+" must not be negative")
		}
	}
	for _, token := range []struct {
		field string
		value *int64
	}{
		{"totalInputTokens", totalInputTokens},
		{"totalOutputTokens", totalOutputTokens},
		{"totalTokens", totalTokens},
	} {
		if token.value != nil && *token.value < 0 {
			return invalidInputError(op, token.field+" must not be negative")
		}
	}
	return nil
}

func stringPtrEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func intPtrEqual(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func int64PtrEqual(left, right *int64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func float64PtrEqual(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func boolPtrEqual(left, right *bool) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func timePtrEqual(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func jsonValuesEqual(left, right any) bool {
	leftEncoded, leftErr := json.Marshal(left)
	rightEncoded, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftEncoded) == string(rightEncoded)
}

func workspaceMatches(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func (s *AgentOperationStore) matchCreateRequest(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	existing *AgentOperationRecord,
	input CreateAgentOperationInput,
	now time.Time,
) (*AgentOperationRecord, bool, error) {
	existingWorkspace := s.workspaceIDPtr()
	if existing.UserID != s.userID || !workspaceMatches(existing.WorkspaceID, existingWorkspace) {
		return nil, false, conflictError(op, ErrOperationConflict)
	}
	if !operationIdentityMatchesForScope(existing, input, s.userID, existingWorkspace) {
		return nil, false, conflictError(op, ErrOperationConflict)
	}
	if existing.Status == input.Status {
		return existing, false, nil
	}
	if existing.Status != core.OperationStatusIdle ||
		input.Status != core.OperationStatusRunning {
		return nil, false, conflictError(op, ErrOperationConflict)
	}
	startedAt := now
	if input.StartedAt != nil {
		startedAt = *input.StartedAt
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_operations
		SET status = 'running', started_at = $1, accessed_at = $2, updated_at = $2
		WHERE id = $3 AND status = 'idle'`, startedAt, now, existing.ID); err != nil {
		return nil, false, mapDBError(op, ctx, err)
	}
	updated, err := s.getOperation(ctx, tx, op, existing.ID, false)
	if err != nil {
		return nil, false, err
	}
	return updated, false, nil
}

func operationIdentityMatchesForScope(
	existing *AgentOperationRecord,
	input CreateAgentOperationInput,
	userID string,
	workspaceID *string,
) bool {
	return existing.UserID == userID &&
		workspaceMatches(existing.WorkspaceID, workspaceID) &&
		operationIdentityMatchesFields(existing, input)
}

func operationIdentityMatchesFields(
	existing *AgentOperationRecord,
	input CreateAgentOperationInput,
) bool {
	return stringPtrEqual(existing.AgentID, input.AgentID) &&
		stringPtrEqual(existing.TopicID, input.TopicID) &&
		stringPtrEqual(existing.ThreadID, input.ThreadID) &&
		stringPtrEqual(existing.TaskID, input.TaskID) &&
		stringPtrEqual(existing.ChatGroupID, input.ChatGroupID) &&
		stringPtrEqual(existing.ParentOperationID, input.ParentOperationID) &&
		stringPtrEqual(existing.Model, input.Model) &&
		stringPtrEqual(existing.Provider, input.Provider) &&
		stringPtrEqual(existing.Trigger, input.Trigger) &&
		stringPtrEqual(existing.TraceS3Key, input.TraceS3Key) &&
		stringPtrEqual(existing.VerifyStatus, input.VerifyStatus) &&
		existing.Currency == input.Currency &&
		intPtrEqual(existing.StepCount, input.StepCount) &&
		intPtrEqual(existing.MaxSteps, input.MaxSteps) &&
		boolPtrEqual(existing.ForceFinish, input.ForceFinish) &&
		float64PtrEqual(existing.TotalCost, input.TotalCost) &&
		int64PtrEqual(existing.TotalInputTokens, input.TotalInputTokens) &&
		int64PtrEqual(existing.TotalOutputTokens, input.TotalOutputTokens) &&
		int64PtrEqual(existing.TotalTokens, input.TotalTokens) &&
		intPtrEqual(existing.LLMCalls, input.LLMCalls) &&
		intPtrEqual(existing.ToolCalls, input.ToolCalls) &&
		intPtrEqual(existing.HumanInterventions, input.HumanInterventions) &&
		intPtrEqual(existing.ProcessingTimeMs, input.ProcessingTimeMs) &&
		intPtrEqual(existing.HumanWaitingTimeMs, input.HumanWaitingTimeMs) &&
		jsonValuesEqual(existing.ModelRuntimeConfig, input.ModelRuntimeConfig) &&
		jsonValuesEqual(existing.AppContext, input.AppContext) &&
		jsonValuesEqual(existing.Metadata, input.Metadata) &&
		jsonValuesEqual(existing.Interruption, input.Interruption) &&
		jsonValuesEqual(existing.Error, input.Error) &&
		jsonValuesEqual(existing.Cost, input.Cost) &&
		jsonValuesEqual(existing.Usage, input.Usage) &&
		jsonValuesEqual(existing.CostLimit, input.CostLimit) &&
		jsonValuesEqual(existing.VerifyPlan, input.VerifyPlan) &&
		timePtrEqual(existing.VerifyPlanConfirmedAt, input.VerifyPlanConfirmedAt)
}
