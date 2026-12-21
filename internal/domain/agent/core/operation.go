package core

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	OperationStatusIdle               = "idle"
	OperationStatusRunning            = "running"
	OperationStatusWaitingForHuman    = "waiting_for_human"
	OperationStatusWaitingForAsync    = "waiting_for_async_tool"
	OperationStatusWaitingForClient   = "waiting_for_client"
	OperationStatusDone               = "done"
	OperationStatusError              = "error"
	OperationStatusInterrupted        = "interrupted"
	OperationStatusAbandoned          = "abandoned"
	OperationCompletionCostLimit      = "cost_limit"
	OperationCompletionDone           = "done"
	OperationCompletionError          = "error"
	OperationCompletionInterrupted    = "interrupted"
	OperationCompletionLeaseExpired   = "lease_expired"
	OperationCompletionMaxSteps       = "max_steps"
	OperationCompletionRepeatLimit    = "tool_call_repeat_limit"
	OperationCompletionWaitingAsync   = "waiting_for_async_tool"
	OperationCompletionWaitingClient  = "waiting_for_client"
	OperationCompletionWaitingHuman   = "waiting_for_human"
	InterventionSourceRuntime         = "runtime"
	InterventionSourceHeterogeneous   = "heterogeneous"
	InterventionSourceMCP             = "mcp"
	InterventionKindToolApproval      = "tool_approval"
	InterventionKindCustom            = "custom"
	InterventionKindQuestion          = "question"
	InterventionKindPermission        = "permission"
	InterventionKindPlan              = "plan"
	InterventionSurfaceBinary         = "binary"
	InterventionSurfaceForm           = "form"
	InterventionEligibilityReviewOnly = "review_only"
	InterventionEligibilitySafeSingle = "safe_single_binary"
	InterventionApprovalAutoRun       = "auto-run"
	InterventionApprovalAllowList     = "allow-list"
	InterventionApprovalManual        = "manual"
	InterventionApprovalHeadless      = "headless"
	InterventionStatusPending         = "pending"
	InterventionStatusResolving       = "resolving"
	InterventionStatusPublished       = "published"
	InterventionStatusResolved        = "resolved"
	InterventionStatusCancelled       = "cancelled"
	InterventionStatusTimedOut        = "timed_out"
	InterventionStatusSessionEnded    = "session_ended"
	ResolutionScopeSingle             = "single"
	ResolutionScopeSelected           = "selected"
	ResolutionScopeAll                = "all"
	ResolutionStatusResolving         = "resolving"
	ResolutionStatusPublished         = "published"
	ResolutionStatusAcknowledged      = "acknowledged"
	ResolutionStatusCompleted         = "completed"
	ResolutionStatusRolledBack        = "rolled_back"
	ResolutionStatusTimedOut          = "timed_out"
	ResolutionStatusSessionEnded      = "session_ended"
	AllowedActionApprove              = "approve"
	AllowedActionApproveRemember      = "approve_remember"
	AllowedActionRejectContinue       = "reject_continue"
	AllowedActionStop                 = "stop"
	AllowedActionEditArguments        = "edit_arguments"
	AllowedActionSelectProviderOption = "select_provider_option"
	AllowedActionSubmitAnswers        = "submit_answers"
	AllowedActionSubmitCustom         = "submit_custom"
	AllowedActionSkipInteraction      = "skip_interaction"
	AllowedActionCancelInteraction    = "cancel_interaction"
	MaxInterventionBatchItems         = 100
	MaxOperationJSONBytes             = 1 << 20
)

var operationStatuses = map[string]struct{}{
	OperationStatusIdle:             {},
	OperationStatusRunning:          {},
	OperationStatusWaitingForHuman:  {},
	OperationStatusWaitingForAsync:  {},
	OperationStatusWaitingForClient: {},
	OperationStatusDone:             {},
	OperationStatusError:            {},
	OperationStatusInterrupted:      {},
	OperationStatusAbandoned:        {},
}

var terminalOperationStatuses = map[string]struct{}{
	OperationStatusDone:        {},
	OperationStatusError:       {},
	OperationStatusInterrupted: {},
	OperationStatusAbandoned:   {},
}

var operationCompletionReasons = map[string]struct{}{
	OperationCompletionCostLimit:     {},
	OperationCompletionDone:          {},
	OperationCompletionError:         {},
	OperationCompletionInterrupted:   {},
	OperationCompletionLeaseExpired:  {},
	OperationCompletionMaxSteps:      {},
	OperationCompletionRepeatLimit:   {},
	OperationCompletionWaitingAsync:  {},
	OperationCompletionWaitingClient: {},
	OperationCompletionWaitingHuman:  {},
}

var interventionSources = map[string]struct{}{
	InterventionSourceRuntime:       {},
	InterventionSourceHeterogeneous: {},
	InterventionSourceMCP:           {},
}

var interventionKinds = map[string]struct{}{
	InterventionKindToolApproval: {},
	InterventionKindCustom:       {},
	InterventionKindQuestion:     {},
	InterventionKindPermission:   {},
	InterventionKindPlan:         {},
}

var interventionSurfaces = map[string]struct{}{
	InterventionSurfaceBinary: {},
	InterventionSurfaceForm:   {},
}

var interventionEligibilities = map[string]struct{}{
	InterventionEligibilityReviewOnly: {},
	InterventionEligibilitySafeSingle: {},
}

var interventionApprovalModes = map[string]struct{}{
	InterventionApprovalAutoRun:   {},
	InterventionApprovalAllowList: {},
	InterventionApprovalManual:    {},
	InterventionApprovalHeadless:  {},
}

var interventionStatuses = map[string]struct{}{
	InterventionStatusPending:      {},
	InterventionStatusResolving:    {},
	InterventionStatusPublished:    {},
	InterventionStatusResolved:     {},
	InterventionStatusCancelled:    {},
	InterventionStatusTimedOut:     {},
	InterventionStatusSessionEnded: {},
}

var interventionAllowedActions = map[string]struct{}{
	AllowedActionApprove:              {},
	AllowedActionApproveRemember:      {},
	AllowedActionRejectContinue:       {},
	AllowedActionStop:                 {},
	AllowedActionEditArguments:        {},
	AllowedActionSelectProviderOption: {},
	AllowedActionSubmitAnswers:        {},
	AllowedActionSubmitCustom:         {},
	AllowedActionSkipInteraction:      {},
	AllowedActionCancelInteraction:    {},
}

var resolutionScopes = map[string]struct{}{
	ResolutionScopeSingle:   {},
	ResolutionScopeSelected: {},
	ResolutionScopeAll:      {},
}

var resolutionStatuses = map[string]struct{}{
	ResolutionStatusResolving:    {},
	ResolutionStatusPublished:    {},
	ResolutionStatusAcknowledged: {},
	ResolutionStatusCompleted:    {},
	ResolutionStatusRolledBack:   {},
	ResolutionStatusTimedOut:     {},
	ResolutionStatusSessionEnded: {},
}

// InterventionValidationItem is the pure input needed to validate one sealed
// intervention item before persistence.
type InterventionValidationItem struct {
	AllowedActions      []string
	CanonicalToolKey    string
	InteractionKind     string
	Provider            string
	RequestRevisionHash string
	ReviewContext       map[string]any
	ReviewTokenHash     string
	Risk                any
	SanitizedRequest    map[string]any
	Surface             string
	ToolCallID          string
}

// InterventionBatchValidationInput is the pure input for validating a complete
// sealed intervention batch.
type InterventionBatchValidationInput struct {
	ActivityKey             string
	ApprovalMode            string
	BatchID                 string
	Deadline                time.Time
	Items                   []InterventionValidationItem
	OperationID             string
	Provider                string
	Source                  string
	StepIndex               int
	SystemActionEligibility string
}

// IsOperationStatus reports whether value is a persisted operation status.
func IsOperationStatus(value string) bool {
	_, ok := operationStatuses[value]
	return ok
}

// IsTerminalOperationStatus reports whether no further runtime progress is
// allowed from value.
func IsTerminalOperationStatus(value string) bool {
	_, ok := terminalOperationStatuses[value]
	return ok
}

// IsOperationCompletionReason reports whether value is a known completion
// reason.
func IsOperationCompletionReason(value string) bool {
	_, ok := operationCompletionReasons[value]
	return ok
}

// NormalizeOperationInitialStatus validates an initial create status and
// defaults an omitted value to running.
func NormalizeOperationInitialStatus(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return OperationStatusRunning, nil
	}
	if trimmed != OperationStatusIdle && trimmed != OperationStatusRunning {
		return "", validationErr("status", "must be idle or running for a new operation")
	}
	return trimmed, nil
}

// CanTransitionOperationStatus defines the persisted operation state machine.
func CanTransitionOperationStatus(from, to string) bool {
	if !IsOperationStatus(from) || !IsOperationStatus(to) {
		return false
	}
	if from == to {
		return true
	}
	if IsTerminalOperationStatus(from) {
		return false
	}
	if from == OperationStatusIdle {
		return to == OperationStatusRunning || IsTerminalOperationStatus(to)
	}
	if to == OperationStatusIdle {
		return false
	}
	return true
}

// DefaultOperationCompletionReason derives a stable reason for terminal
// statuses when the caller omitted one.
func DefaultOperationCompletionReason(status string) string {
	switch status {
	case OperationStatusDone:
		return OperationCompletionDone
	case OperationStatusError:
		return OperationCompletionError
	case OperationStatusInterrupted:
		return OperationCompletionInterrupted
	case OperationStatusAbandoned:
		return OperationCompletionLeaseExpired
	default:
		return ""
	}
}

// IsInterventionSource reports whether value is a persisted source.
func IsInterventionSource(value string) bool {
	_, ok := interventionSources[value]
	return ok
}

// IsInterventionKind reports whether value is a persisted interaction kind.
func IsInterventionKind(value string) bool {
	_, ok := interventionKinds[value]
	return ok
}

// IsInterventionSurface reports whether value is a persisted render surface.
func IsInterventionSurface(value string) bool {
	_, ok := interventionSurfaces[value]
	return ok
}

// IsInterventionSystemActionEligibility reports whether value is persisted.
func IsInterventionSystemActionEligibility(value string) bool {
	_, ok := interventionEligibilities[value]
	return ok
}

// IsInterventionApprovalMode reports whether value is a persisted approval
// mode.
func IsInterventionApprovalMode(value string) bool {
	_, ok := interventionApprovalModes[value]
	return ok
}

// IsInterventionStatus reports whether value is a persisted status.
func IsInterventionStatus(value string) bool {
	_, ok := interventionStatuses[value]
	return ok
}

// IsInterventionAllowedAction reports whether value is a known producer action.
func IsInterventionAllowedAction(value string) bool {
	_, ok := interventionAllowedActions[value]
	return ok
}

// IsResolutionScope reports whether value is a supported selection scope.
func IsResolutionScope(value string) bool {
	_, ok := resolutionScopes[value]
	return ok
}

// IsResolutionStatus reports whether value is a persisted resolution status.
func IsResolutionStatus(value string) bool {
	_, ok := resolutionStatuses[value]
	return ok
}

// ValidateHash checks a SHA-256 hex digest persisted in a 64-character column.
func ValidateHash(field, value string) error {
	if len(value) != 64 {
		return validationErr(field, "must be a 64-character lowercase hex digest")
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return validationErr(field, "must be a 64-character lowercase hex digest")
		}
	}
	return nil
}

// CanonicalJSONValue validates that value is finite JSON and returns a stable
// encoding suitable for equality checks.
func CanonicalJSONValue(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", validationErr("json", "must contain finite JSON values")
	}
	if len(encoded) > MaxOperationJSONBytes {
		return "", validationErr("json", "exceeds the maximum encoded size")
	}
	return string(encoded), nil
}

// ValidateJSONObject ensures value is a JSON-safe object with bounded size.
func ValidateJSONObject(field string, value map[string]any) error {
	if value == nil {
		return validationErr(field, "is required")
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return validationErr(field, "must contain finite JSON values")
	}
	if len(encoded) > MaxOperationJSONBytes {
		return validationErr(field, "exceeds the maximum encoded size")
	}
	return nil
}

// ValidateOptionalJSON ensures an optional JSON value is finite and bounded.
func ValidateOptionalJSON(field string, value any) error {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return validationErr(field, "must contain finite JSON values")
	}
	if len(encoded) > MaxOperationJSONBytes {
		return validationErr(field, "exceeds the maximum encoded size")
	}
	return nil
}

// ValidateFiniteNumber rejects NaN and infinity before a numeric column write.
func ValidateFiniteNumber(field string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return validationErr(field, "must be a finite number")
	}
	return nil
}

// ValidateInterventionBatch validates batch identity, hash constraints and
// sanitized request invariants.
func ValidateInterventionBatch(input InterventionBatchValidationInput) error {
	if strings.TrimSpace(input.OperationID) == "" {
		return validationErr("operationId", "is required")
	}
	if strings.TrimSpace(input.BatchID) == "" {
		return validationErr("batchId", "is required")
	}
	if strings.TrimSpace(input.ActivityKey) == "" {
		return validationErr("activityKey", "is required")
	}
	if input.StepIndex < 0 {
		return validationErr("stepIndex", "must not be negative")
	}
	if !IsInterventionSource(input.Source) {
		return validationErr("source", "must be runtime, heterogeneous or mcp")
	}
	if input.ApprovalMode != "" && !IsInterventionApprovalMode(input.ApprovalMode) {
		return validationErr("approvalMode", "is not supported")
	}
	if !IsInterventionSystemActionEligibility(input.SystemActionEligibility) {
		return validationErr("systemActionEligibility", "is not supported")
	}
	if input.Deadline.IsZero() {
		return validationErr("deadline", "is required")
	}
	if len(input.Items) == 0 {
		return validationErr("items", "must contain at least one intervention")
	}
	if len(input.Items) > MaxInterventionBatchItems {
		return validationErr("items", "must contain at most 100 interventions")
	}
	if input.SystemActionEligibility == InterventionEligibilitySafeSingle {
		if len(input.Items) != 1 || input.Source != InterventionSourceRuntime ||
			input.Items[0].Surface != InterventionSurfaceBinary {
			return validationErr("systemActionEligibility", "safe_single_binary requires one runtime binary item")
		}
	}
	toolCallIDs := make(map[string]struct{}, len(input.Items))
	reviewHashes := make(map[string]struct{}, len(input.Items))
	for index, item := range input.Items {
		if strings.TrimSpace(item.ToolCallID) == "" {
			return validationErr(fmt.Sprintf("items[%d].toolCallId", index), "is required")
		}
		if _, exists := toolCallIDs[item.ToolCallID]; exists {
			return validationErr("items", "tool call ids must be unique")
		}
		toolCallIDs[item.ToolCallID] = struct{}{}
		if err := ValidateHash(
			fmt.Sprintf("items[%d].requestRevisionHash", index),
			item.RequestRevisionHash,
		); err != nil {
			return err
		}
		if err := ValidateHash(
			fmt.Sprintf("items[%d].reviewTokenHash", index),
			item.ReviewTokenHash,
		); err != nil {
			return err
		}
		if _, exists := reviewHashes[item.ReviewTokenHash]; exists {
			return validationErr("items", "review token hashes must be unique")
		}
		reviewHashes[item.ReviewTokenHash] = struct{}{}
		if !IsInterventionKind(item.InteractionKind) {
			return validationErr(fmt.Sprintf("items[%d].interactionKind", index), "is not supported")
		}
		if !IsInterventionSurface(item.Surface) {
			return validationErr(fmt.Sprintf("items[%d].surface", index), "is not supported")
		}
		if len(item.AllowedActions) == 0 {
			return validationErr(fmt.Sprintf("items[%d].allowedActions", index), "must not be empty")
		}
		actions := make(map[string]struct{}, len(item.AllowedActions))
		for _, action := range item.AllowedActions {
			if !IsInterventionAllowedAction(action) {
				return validationErr(fmt.Sprintf("items[%d].allowedActions", index), "contains an unknown action")
			}
			if _, exists := actions[action]; exists {
				return validationErr(fmt.Sprintf("items[%d].allowedActions", index), "must not contain duplicates")
			}
			actions[action] = struct{}{}
			if action == AllowedActionApproveRemember &&
				strings.TrimSpace(item.CanonicalToolKey) == "" {
				return validationErr(fmt.Sprintf("items[%d].canonicalToolKey", index), "is required for approve_remember")
			}
		}
		if input.Source == InterventionSourceHeterogeneous &&
			strings.TrimSpace(item.Provider) == "" && strings.TrimSpace(input.Provider) == "" {
			return validationErr(fmt.Sprintf("items[%d].provider", index), "is required for heterogeneous interventions")
		}
		if err := ValidateJSONObject(
			fmt.Sprintf("items[%d].reviewContext", index),
			item.ReviewContext,
		); err != nil {
			return err
		}
		if err := ValidateJSONObject(
			fmt.Sprintf("items[%d].sanitizedRequest", index),
			item.SanitizedRequest,
		); err != nil {
			return err
		}
		if err := ValidateOptionalJSON(fmt.Sprintf("items[%d].risk", index), item.Risk); err != nil {
			return err
		}
		for _, forbidden := range []string{"arguments", "rawArguments", "metadata"} {
			if _, exists := item.SanitizedRequest[forbidden]; exists {
				return validationErr(
					fmt.Sprintf("items[%d].sanitizedRequest", index),
					"must not contain raw "+forbidden,
				)
			}
		}
		allowsFreeform := sanitizedRequestAllowsFreeform(item.SanitizedRequest)
		if allowsFreeform && item.InteractionKind != InterventionKindQuestion {
			return validationErr(
				fmt.Sprintf("items[%d].interactionKind", index),
				"freeform answers are only supported for questions",
			)
		}
	}
	return nil
}

func sanitizedRequestAllowsFreeform(request map[string]any) bool {
	if policy, ok := request["answerPolicy"].(map[string]any); ok {
		if allowed, _ := policy["allowFreeform"].(bool); allowed {
			return true
		}
		if allowed, _ := policy["allowSupplement"].(bool); allowed {
			return true
		}
	}
	questions, ok := request["questions"].([]any)
	if !ok {
		return false
	}
	for _, raw := range questions {
		question, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if allowed, _ := question["allowCustomAnswer"].(bool); allowed {
			return true
		}
	}
	return false
}

// ResolutionActionType extracts the discriminated action type from a JSON
// object.
func ResolutionActionType(action map[string]any) (string, error) {
	if action == nil {
		return "", validationErr("action", "is required")
	}
	raw, exists := action["type"]
	if !exists {
		return "", validationErr("action.type", "is required")
	}
	actionType, ok := raw.(string)
	if !ok || strings.TrimSpace(actionType) == "" {
		return "", validationErr("action.type", "must be a non-empty string")
	}
	if !IsInterventionAllowedAction(actionType) {
		return "", validationErr("action.type", "is not supported")
	}
	if actionType == AllowedActionApprove && action["editedArguments"] != nil {
		if _, ok := action["editedArguments"].(map[string]any); !ok {
			return "", validationErr("action.editedArguments", "must be a JSON object")
		}
	}
	if _, err := CanonicalJSONValue(action); err != nil {
		return "", validationErr("action", err.Error())
	}
	return actionType, nil
}

// ValidateResolutionAction verifies that every selected item allows the
// action and that action-specific requirements are met.
func ValidateResolutionAction(
	action map[string]any,
	targets []InterventionValidationItem,
) (string, error) {
	actionType, err := ResolutionActionType(action)
	if err != nil {
		return "", err
	}
	if len(targets) == 0 {
		return "", validationErr("selectedInterventionIds", "must select at least one intervention")
	}
	if actionType == AllowedActionStop {
		if haltScope, ok := action["haltScope"]; ok && haltScope != "operation" {
			return "", validationErr("action.haltScope", "must be operation")
		}
	}
	for _, target := range targets {
		allowed := false
		for _, candidate := range target.AllowedActions {
			if candidate == actionType {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", validationErr("action.type", "is not allowed for every selected intervention")
		}
		if actionType == AllowedActionApproveRemember &&
			strings.TrimSpace(target.CanonicalToolKey) == "" {
			return "", validationErr("canonicalToolKey", "is required for approve_remember")
		}
	}
	return actionType, nil
}

// TerminalInterventionStatusForAction maps a resolution action to the terminal
// intervention status committed with a completed decision.
func TerminalInterventionStatusForAction(actionType string) string {
	if actionType == AllowedActionStop || actionType == AllowedActionCancelInteraction {
		return InterventionStatusCancelled
	}
	return InterventionStatusResolved
}
