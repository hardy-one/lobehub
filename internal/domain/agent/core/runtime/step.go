package runtime

import (
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// Step advances the pure AgentRuntime state machine by one observation or
// control signal. The returned state is a deep copy; the input state is never
// mutated. No I/O, globals, or wall-clock reads occur: input.Now is the only
// clock source.
func Step(state AgentState, input StepInput) (AgentState, []Instruction, []DomainEvent) {
	if input.Now.IsZero() {
		event := newErrorEvent(state, "invalid_input", "step input now is required", false, "", state.LastModified.UTC())
		return state.Clone(), nil, []DomainEvent{event}
	}
	now := input.Now.UTC()

	if !input.Kind.IsValid() {
		event := newErrorEvent(state, "invalid_input", fmt.Sprintf("unknown step kind %q", input.Kind), false, "", now)
		return state.Clone(), nil, []DomainEvent{event}
	}

	if err := validateInputPayload(input); err != nil {
		event := newErrorEvent(state, err.Code, err.Message, err.Retryable, "", now)
		return state.Clone(), nil, []DomainEvent{event}
	}

	next := state.Clone()
	if next.CreatedAt.IsZero() {
		next.CreatedAt = now
	} else {
		next.CreatedAt = next.CreatedAt.UTC()
	}
	if next.LastModified.IsZero() {
		next.LastModified = now
	} else {
		next.LastModified = next.LastModified.UTC()
	}

	if err := validateStateForStep(next, input); err != nil {
		event := newErrorEvent(next, err.Code, err.Message, err.Retryable, "", now)
		return next, nil, []DomainEvent{event}
	}

	switch input.Kind {
	case StepCancel:
		return handleCancel(next, input, now)
	case StepError:
		return handleError(next, input, now)
	}

	next.StepCount++
	next.LastModified = now

	events := []DomainEvent{newStepStartedEvent(next, input.Kind, now)}

	inFlightAtEntry := next.Status == StatusWaitingForAsyncTool &&
		((input.Kind == StepToolsBatchResult && len(next.PendingTools) > 0) ||
			(input.Kind == StepSubAgentResult && len(next.PendingSubAgents) > 0))

	if next.Status != StatusWaitingForAsyncTool {
		next.Status = StatusRunning
	}
	if input.Kind == StepResume {
		next.Status = StatusRunning
	}

	if !inFlightAtEntry {
		events = append(events, applyBudget(&next, now)...)
	}

	var handlerEvents []DomainEvent
	var instructions []Instruction
	switch input.Kind {
	case StepInit:
		handlerEvents, instructions = handleInit(&next, input, now)
	case StepUserInput:
		handlerEvents, instructions = handleUserInput(&next, input, now)
	case StepPromptRequest:
		handlerEvents, instructions = handlePromptRequest(&next, input, now)
	case StepSelectRequest:
		handlerEvents, instructions = handleSelectRequest(&next, input, now)
	case StepResume:
		handlerEvents, instructions = handleResume(&next, input, now)
	case StepLLMResult:
		handlerEvents, instructions = handleLLMResult(&next, input, now)
	case StepToolsBatchResult:
		handlerEvents, instructions = handleToolsBatchResult(&next, input, now)
	case StepCompressionRequired:
		handlerEvents, instructions = handleCompressionRequired(&next, input, now)
	case StepCompressionResult:
		handlerEvents, instructions = handleCompressionResult(&next, input, now)
	case StepHumanApproveResult:
		handlerEvents, instructions = handleHumanApproveResult(&next, input, now)
	case StepHumanPromptResult:
		handlerEvents, instructions = handleHumanPromptResult(&next, input, now)
	case StepHumanSelectResult:
		handlerEvents, instructions = handleHumanSelectResult(&next, input, now)
	case StepSubAgentResult:
		handlerEvents, instructions = handleSubAgentResult(&next, input, now)
	}

	events = append(events, handlerEvents...)
	if containsFinishInstruction(instructions) && next.StepCount > 0 {
		next.StepCount--
	}
	next.LastModified = now
	return next, instructions, events
}

func validateInputPayload(input StepInput) *RuntimeError {
	invalid := func(message string) *RuntimeError {
		return &RuntimeError{Code: "invalid_input", Message: message}
	}
	switch input.Kind {
	case StepPromptRequest:
		if input.PromptRequest == nil {
			return invalid("prompt_request requires a promptRequest payload")
		}
	case StepSelectRequest:
		if input.SelectRequest == nil {
			return invalid("select_request requires a selectRequest payload")
		}
	case StepLLMResult:
		if input.LLM == nil {
			return invalid("llm_result requires an llm payload")
		}
		if input.LLM.RawToolCallCount < 0 {
			return invalid("llm_result rawToolCallCount must be non-negative")
		}
	case StepToolsBatchResult:
		if input.Tools == nil {
			return invalid("tools_batch_result requires a tools payload")
		}
	case StepCompressionRequired:
		if input.CompressionRequired == nil {
			return invalid("compression_required requires a compressionRequired payload")
		}
		if input.CompressionRequired.CurrentTokenCount < 0 {
			return invalid("compressionRequired currentTokenCount must be non-negative")
		}
	case StepCompressionResult:
		if input.CompressionResult == nil {
			return invalid("compression_result requires a compressionResult payload")
		}
	case StepHumanApproveResult:
		if input.HumanApprove == nil {
			return invalid("human_approve_result requires a humanApprove payload")
		}
	case StepHumanPromptResult:
		if input.HumanPrompt == nil {
			return invalid("human_prompt_result requires a humanPrompt payload")
		}
	case StepHumanSelectResult:
		if input.HumanSelect == nil {
			return invalid("human_select_result requires a humanSelect payload")
		}
	case StepSubAgentResult:
		if input.SubAgents == nil {
			return invalid("sub_agent_result requires a subAgents payload")
		}
	case StepError:
		if input.Error == nil {
			return invalid("error step requires an error payload")
		}
	case StepInit, StepUserInput, StepResume, StepCancel:
	}
	return nil
}

func validateStateForStep(state AgentState, input StepInput) *RuntimeError {
	if !state.Status.IsValid() {
		return &RuntimeError{
			Code:    "invalid_state",
			Message: fmt.Sprintf("unknown agent status %q", state.Status),
		}
	}

	switch input.Kind {
	case StepCancel, StepError:
		if state.Status == StatusDone || state.Status == StatusError || state.Status == StatusInterrupted {
			return invalidTransition(state.Status, input.Kind)
		}
		return nil
	case StepResume:
		switch state.Status {
		case StatusInterrupted:
			if state.Interruption != nil && !state.Interruption.CanResume {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "cannot resume: interruption is not resumable",
				}
			}
			return nil
		case StatusWaitingForClient:
			return nil
		default:
			return invalidTransition(state.Status, input.Kind)
		}
	}

	if state.Status == StatusDone || state.Status == StatusError || state.Status == StatusInterrupted {
		return invalidTransition(state.Status, input.Kind)
	}

	switch state.Status {
	case StatusIdle:
		if input.Kind != StepInit && input.Kind != StepUserInput {
			return invalidTransition(state.Status, input.Kind)
		}
	case StatusWaitingForHuman:
		switch input.Kind {
		case StepHumanApproveResult:
			if state.PendingApproval == nil {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "no pending approval to resolve",
				}
			}
			if err := validateApprovalDecisions(state.PendingApproval, input.HumanApprove); err != nil {
				return err
			}
		case StepHumanPromptResult:
			if state.PendingPrompt == nil {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "no pending human prompt to resolve",
				}
			}
		case StepHumanSelectResult:
			if state.PendingSelect == nil {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "no pending human select to resolve",
				}
			}
		default:
			return invalidTransition(state.Status, input.Kind)
		}
	case StatusWaitingForAsyncTool:
		switch input.Kind {
		case StepToolsBatchResult:
			if len(state.PendingTools) == 0 {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "no pending tool batch to resolve",
				}
			}
		case StepSubAgentResult:
			if len(state.PendingSubAgents) == 0 {
				return &RuntimeError{
					Code:    "invalid_state_transition",
					Message: "no pending sub-agents to resolve",
				}
			}
		default:
			return invalidTransition(state.Status, input.Kind)
		}
	case StatusWaitingForClient:
		return invalidTransition(state.Status, input.Kind)
	case StatusRunning:
		switch input.Kind {
		case StepUserInput, StepPromptRequest, StepSelectRequest, StepLLMResult, StepToolsBatchResult,
			StepCompressionRequired, StepCompressionResult, StepSubAgentResult:
		default:
			return invalidTransition(state.Status, input.Kind)
		}
	default:
		return invalidTransition(state.Status, input.Kind)
	}

	if input.Kind == StepLLMResult {
		if err := validateLLMResultShape(input.LLM); err != nil {
			return err
		}
	}
	return nil
}

func invalidTransition(from Status, kind StepKind) *RuntimeError {
	return &RuntimeError{
		Code:    "invalid_state_transition",
		Message: fmt.Sprintf("cannot apply step %q while status is %q", kind, from),
	}
}

func validateApprovalDecisions(pending *PendingApproval, result *HumanApproveResult) *RuntimeError {
	if pending == nil || result == nil {
		return nil
	}
	pendingIDs := make(map[string]struct{}, len(pending.Tools))
	for _, call := range pending.Tools {
		pendingIDs[call.ID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(result.Decisions))
	for _, decision := range result.Decisions {
		if _, ok := pendingIDs[decision.ToolCallID]; !ok {
			return &RuntimeError{
				Code:    "invalid_input",
				Message: fmt.Sprintf("approval decision references unknown tool call %q", decision.ToolCallID),
			}
		}
		if _, duplicate := seen[decision.ToolCallID]; duplicate {
			return &RuntimeError{
				Code:    "invalid_input",
				Message: fmt.Sprintf("duplicate approval decision for tool call %q", decision.ToolCallID),
			}
		}
		seen[decision.ToolCallID] = struct{}{}
	}
	return nil
}

func validateLLMResultShape(result *LLMResult) *RuntimeError {
	if result == nil {
		return nil
	}
	toolIDs := make(map[string]struct{}, len(result.ToolCalls))
	for _, call := range result.ToolCalls {
		if call.ID == "" {
			continue
		}
		if _, duplicate := toolIDs[call.ID]; duplicate {
			return &RuntimeError{
				Code:    "invalid_input",
				Message: fmt.Sprintf("duplicate tool call id %q", call.ID),
			}
		}
		toolIDs[call.ID] = struct{}{}
	}
	approvalIDs := make(map[string]struct{}, len(result.ApprovalTools))
	for _, call := range result.ApprovalTools {
		if call.ID != "" {
			if _, duplicate := approvalIDs[call.ID]; duplicate {
				return &RuntimeError{
					Code:    "invalid_input",
					Message: fmt.Sprintf("duplicate approval tool call id %q", call.ID),
				}
			}
			approvalIDs[call.ID] = struct{}{}
		}
	}
	blockedIDs := make(map[string]struct{}, len(result.BlockedTools))
	for _, item := range result.BlockedTools {
		id := item.ToolCall.ID
		if id == "" {
			continue
		}
		if _, duplicate := blockedIDs[id]; duplicate {
			return &RuntimeError{
				Code:    "invalid_input",
				Message: fmt.Sprintf("duplicate blocked tool call id %q", id),
			}
		}
		if _, conflict := approvalIDs[id]; conflict {
			return &RuntimeError{
				Code:    "invalid_input",
				Message: fmt.Sprintf("tool call %q cannot be both approval and blocked", id),
			}
		}
		blockedIDs[id] = struct{}{}
	}
	return nil
}

func handleCancel(state AgentState, input StepInput, now time.Time) (AgentState, []Instruction, []DomainEvent) {
	reason := "user_aborted"
	canResume := true
	if input.Cancel != nil {
		if strings.TrimSpace(input.Cancel.Reason) != "" {
			reason = input.Cancel.Reason
		}
		canResume = input.Cancel.Resumable()
	}
	tools := collectPendingTools(state)

	state.Status = StatusInterrupted
	state.Interruption = &Interruption{
		Reason:        reason,
		InterruptedAt: now,
		CanResume:     canResume,
	}
	state.Error = nil
	clearPending(&state)
	state.PendingTools = nil
	state.LastModified = now

	events := []DomainEvent{newInterruptedEvent(state, reason, canResume, now)}
	instructions := make([]Instruction, 0, 2)
	if len(tools) > 0 {
		instructions = append(instructions, NewResolveBlockedTools(ResolveBlockedToolsPayload{
			ParentMessageID: state.LastAssistantMessageID(),
			ToolsCalling:    tools,
			BlockedContent:  "Operation cancelled by user.",
			BlockedReason:   "user_aborted",
		}))
	}
	instructions = append(instructions, NewFinish(FinishReasonUserAborted, reason))
	return state, instructions, events
}

func handleError(state AgentState, input StepInput, now time.Time) (AgentState, []Instruction, []DomainEvent) {
	state.Status = StatusError
	runtimeErr := *input.Error
	if input.Error.Usage != nil {
		usage := *input.Error.Usage
		runtimeErr.Usage = &usage
		if usage.LLMCalls > 0 {
			state.LLMCalls += usage.LLMCalls
		}
		state.Usage.Add(usage)
	}
	state.Error = &runtimeErr
	clearPending(&state)
	state.PendingTools = nil
	state.LastModified = now

	code := runtimeErr.Code
	if code == "" {
		code = "runtime_error"
	}
	events := []DomainEvent{newErrorEvent(state, code, runtimeErr.Message, runtimeErr.Retryable, "", now)}
	instructions := []Instruction{NewFinish(FinishReasonErrorRecovery, runtimeErr.Message)}
	return state, instructions, events
}

func applyBudget(state *AgentState, now time.Time) []DomainEvent {
	if state == nil || state.ForceFinish {
		return nil
	}
	if state.MaxSteps > 0 && state.StepCount > state.MaxSteps {
		state.ForceFinish = true
		state.ForceFinishReason = ForceFinishReasonStepLimit
		return []DomainEvent{newForceFinishEvent(*state, ForceFinishReasonStepLimit, now)}
	}
	if state.TimeLimit != nil && !state.TimeLimit.Deadline.IsZero() &&
		!now.Before(state.TimeLimit.Deadline.UTC()) {
		state.ForceFinish = true
		state.ForceFinishReason = ForceFinishReasonTimeLimit
		return []DomainEvent{newForceFinishEvent(*state, ForceFinishReasonTimeLimit, now)}
	}
	return nil
}

func applyCostLimit(state *AgentState, now time.Time) ([]DomainEvent, []Instruction) {
	if state == nil || state.CostLimit == nil {
		return nil, nil
	}
	if state.Usage.CostMicroUSD <= state.CostLimit.MaxTotalCostMicroUSD {
		return nil, nil
	}
	action := state.CostLimit.OnExceeded
	if action == "" {
		action = CostLimitActionStop
	}
	detail := fmt.Sprintf(
		"Cost limit exceeded: %d micro-USD > %d micro-USD",
		state.Usage.CostMicroUSD,
		state.CostLimit.MaxTotalCostMicroUSD,
	)
	if action == CostLimitActionWarn {
		if state.Metadata != nil {
			if warnedStep, ok := state.Metadata["costLimitWarnedStep"].(int); ok && warnedStep == state.StepCount {
				return nil, nil
			}
		}
		if state.Metadata == nil {
			state.Metadata = make(map[string]any)
		}
		state.Metadata["costLimitWarnedStep"] = state.StepCount
		event := newBudgetExceededEvent(
			*state,
			"cost_limit",
			state.CostLimit.MaxTotalCostMicroUSD,
			state.Usage.CostMicroUSD,
			CostLimitActionWarn,
			now,
		)
		return []DomainEvent{event}, nil
	}
	finish := NewFinish(FinishReasonCostLimitExceeded, detail)
	clearPending(state)
	state.PendingTools = nil
	if action == CostLimitActionInterrupt {
		state.Status = StatusInterrupted
		state.Interruption = &Interruption{
			Reason:        "cost_limit_exceeded",
			InterruptedAt: now,
			CanResume:     true,
		}
		event := newInterruptedEvent(*state, "cost_limit_exceeded", true, now)
		return []DomainEvent{event}, []Instruction{finish}
	}
	state.Status = StatusDone
	event := newDoneEvent(*state, finish.Payload.Reason, detail, now)
	return []DomainEvent{event}, []Instruction{finish}
}

func clearPending(state *AgentState) {
	if state == nil {
		return
	}
	state.PendingApproval = nil
	state.PendingPrompt = nil
	state.PendingSelect = nil
	state.PendingSubAgents = nil
	state.PendingSubAgentBatchTotal = 0
	state.DeferredHumanApproval = nil
	state.DeferredSubAgents = nil
	if state.Compression != nil {
		state.Compression.Pending = false
	}
}

func collectPendingTools(state AgentState) []model.ToolCall {
	if len(state.PendingTools) > 0 {
		return model.CloneToolCalls(state.PendingTools)
	}
	if state.PendingApproval != nil {
		return model.CloneToolCalls(state.PendingApproval.Tools)
	}
	if state.DeferredHumanApproval != nil {
		return model.CloneToolCalls(state.DeferredHumanApproval.Payload.PendingToolsCalling)
	}
	return nil
}

func containsFinishInstruction(instructions []Instruction) bool {
	for _, instruction := range instructions {
		if _, ok := instruction.(Finish); ok {
			return true
		}
	}
	return false
}
