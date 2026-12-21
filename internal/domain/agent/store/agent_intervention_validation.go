package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
)

// NewAgentInterventionStore creates a per-request intervention store.
func NewAgentInterventionStore(
	db *sql.DB,
	opts AgentInterventionStoreOptions,
) *AgentInterventionStore {
	now := opts.Clock
	if now == nil {
		now = time.Now
	}
	return &AgentInterventionStore{
		db:          db,
		userID:      strings.TrimSpace(opts.UserID),
		workspaceID: normalizeWorkspaceID(opts.WorkspaceID),
		now:         now,
	}
}

func (s *AgentInterventionStore) requireReady(op string, ctx context.Context) error {
	if s == nil || s.db == nil {
		return ErrNilDB
	}
	if err := contextError(op, ctx); err != nil {
		return err
	}
	if s.userID == "" {
		return invalidInputError(op, "user id is required")
	}
	return nil
}

func (s *AgentInterventionStore) workspaceIDPtr() *string {
	if s.workspaceID == "" {
		return nil
	}
	workspace := s.workspaceID
	return &workspace
}

func normalizeCreateInterventionBatchInput(
	op string,
	input CreateAgentInterventionBatchInput,
) (CreateAgentInterventionBatchInput, error) {
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.BatchID = strings.TrimSpace(input.BatchID)
	input.ActivityKey = strings.TrimSpace(input.ActivityKey)
	input.Source = strings.TrimSpace(input.Source)
	input.Provider = normalizeOptionalID(input.Provider)
	input.ApprovalMode = normalizeOptionalID(input.ApprovalMode)
	input.SystemActionEligibility = strings.TrimSpace(input.SystemActionEligibility)
	if !input.Deadline.IsZero() {
		input.Deadline = input.Deadline.UTC()
	}
	items := make([]CreateAgentInterventionItemInput, len(input.Items))
	for index, item := range input.Items {
		item.ToolCallID = strings.TrimSpace(item.ToolCallID)
		item.ToolMessageID = normalizeOptionalID(item.ToolMessageID)
		item.CanonicalToolKey = normalizeOptionalID(item.CanonicalToolKey)
		item.Provider = normalizeOptionalID(item.Provider)
		item.InteractionKind = strings.TrimSpace(item.InteractionKind)
		item.Surface = strings.TrimSpace(item.Surface)
		item.RequestRevisionHash = strings.TrimSpace(item.RequestRevisionHash)
		item.ReviewTokenHash = strings.TrimSpace(item.ReviewTokenHash)
		actions := make([]string, len(item.AllowedActions))
		for actionIndex, action := range item.AllowedActions {
			actions[actionIndex] = strings.TrimSpace(action)
		}
		item.AllowedActions = actions
		items[index] = item
	}
	input.Items = items
	validationItems := make([]core.InterventionValidationItem, 0, len(items))
	for _, item := range items {
		provider := ""
		if item.Provider != nil {
			provider = *item.Provider
		}
		validationItems = append(validationItems, core.InterventionValidationItem{
			AllowedActions:      item.AllowedActions,
			CanonicalToolKey:    valueOrEmpty(item.CanonicalToolKey),
			InteractionKind:     item.InteractionKind,
			Provider:            provider,
			RequestRevisionHash: item.RequestRevisionHash,
			ReviewContext:       item.ReviewContext,
			ReviewTokenHash:     item.ReviewTokenHash,
			Risk:                nullableMapValue(item.Risk),
			SanitizedRequest:    item.SanitizedRequest,
			Surface:             item.Surface,
			ToolCallID:          item.ToolCallID,
		})
	}
	provider := ""
	if input.Provider != nil {
		provider = *input.Provider
	}
	approvalMode := ""
	if input.ApprovalMode != nil {
		approvalMode = *input.ApprovalMode
	}
	if err := core.ValidateInterventionBatch(core.InterventionBatchValidationInput{
		ActivityKey:             input.ActivityKey,
		ApprovalMode:            approvalMode,
		BatchID:                 input.BatchID,
		Deadline:                input.Deadline,
		Items:                   validationItems,
		OperationID:             input.OperationID,
		Provider:                provider,
		Source:                  input.Source,
		StepIndex:               input.StepIndex,
		SystemActionEligibility: input.SystemActionEligibility,
	}); err != nil {
		return input, invalidInputError(op, err.Error())
	}
	return input, nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func nullableMapValue(value map[string]any) any {
	if value == nil {
		return nil
	}
	return value
}

func sameCreateInterventionBatch(
	existing []*AgentInterventionRecord,
	input CreateAgentInterventionBatchInput,
	operationOwner string,
	operationWorkspace *string,
) bool {
	if len(existing) != len(input.Items) {
		return false
	}
	for index, row := range existing {
		item := input.Items[index]
		expectedProvider := item.Provider
		if expectedProvider == nil {
			expectedProvider = input.Provider
		}
		if row.ItemIndex != index || row.ItemCount != len(input.Items) ||
			row.OperationID != input.OperationID || row.BatchID != input.BatchID ||
			row.UserID != operationOwner ||
			!workspaceMatches(row.WorkspaceID, operationWorkspace) ||
			row.Source != input.Source || row.ActivityKey != input.ActivityKey ||
			row.StepIndex != input.StepIndex ||
			row.SystemActionEligibility != input.SystemActionEligibility ||
			!stringPtrEqual(row.ApprovalMode, input.ApprovalMode) ||
			!row.Deadline.Equal(input.Deadline) ||
			!row.Sealed || row.ToolCallID != item.ToolCallID ||
			!stringPtrEqual(row.ToolMessageID, item.ToolMessageID) ||
			!stringPtrEqual(row.CanonicalToolKey, item.CanonicalToolKey) ||
			!stringPtrEqual(row.Provider, expectedProvider) ||
			row.InteractionKind != item.InteractionKind ||
			row.Surface != item.Surface ||
			row.RequestRevisionHash != item.RequestRevisionHash ||
			row.ReviewTokenHash != item.ReviewTokenHash ||
			!sameStringSet(row.AllowedActions, item.AllowedActions) ||
			!jsonValuesEqual(row.ReviewContext, item.ReviewContext) ||
			!jsonValuesEqual(row.Risk, item.Risk) ||
			!jsonValuesEqual(row.SanitizedRequest, item.SanitizedRequest) {
			return false
		}
	}
	return true
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	leftCopy := append([]string(nil), left...)
	rightCopy := append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}

func uniqueSortedStrings(values []string) ([]string, bool) {
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, false
		}
		if _, exists := seen[value]; exists {
			return nil, false
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	sort.Strings(normalized)
	return normalized, true
}

func sameStringSlice(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func sameIntMap(left, right map[string]int) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func sameStringMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}
