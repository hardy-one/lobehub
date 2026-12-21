package runtime

import (
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

func handleInit(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	state.Status = StatusRunning
	if input.UserMessage != nil {
		upsertMessage(state, *input.UserMessage)
	}
	return nil, []Instruction{buildCallLLM(state)}
}

func handleUserInput(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	state.Status = StatusRunning
	if input.UserMessage != nil {
		upsertMessage(state, *input.UserMessage)
	}
	return nil, []Instruction{buildCallLLM(state)}
}

func handlePromptRequest(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	req := input.PromptRequest
	state.PendingPrompt = &PendingPrompt{
		Prompt:   req.Prompt,
		Reason:   req.Reason,
		Metadata: model.CloneMetadata(req.Metadata),
	}
	state.Status = StatusWaitingForHuman
	instruction := NewRequestHumanPrompt(RequestHumanPromptPayload{
		Prompt:   req.Prompt,
		Reason:   req.Reason,
		Metadata: model.CloneMetadata(req.Metadata),
	})
	event := newHumanPromptRequiredEvent(*state, instruction.Payload, now)
	return []DomainEvent{event}, []Instruction{instruction}
}

func handleSelectRequest(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	req := input.SelectRequest
	state.PendingSelect = &PendingSelect{
		Prompt:   req.Prompt,
		Reason:   req.Reason,
		Multi:    req.Multi,
		Options:  model.CloneSelectOptions(req.Options),
		Metadata: model.CloneMetadata(req.Metadata),
	}
	state.Status = StatusWaitingForHuman
	instruction := NewRequestHumanSelect(RequestHumanSelectPayload{
		Prompt:   req.Prompt,
		Reason:   req.Reason,
		Multi:    req.Multi,
		Options:  model.CloneSelectOptions(req.Options),
		Metadata: model.CloneMetadata(req.Metadata),
	})
	event := newHumanSelectRequiredEvent(*state, instruction.Payload, now)
	return []DomainEvent{event}, []Instruction{instruction}
}

func handleResume(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	resumedFrom := state.StepCount - 1
	if resumedFrom < 0 {
		resumedFrom = 0
	}
	reason := "user_resumed"
	if input.Resume != nil && strings.TrimSpace(input.Resume.Reason) != "" {
		reason = input.Resume.Reason
	}
	state.Interruption = nil
	state.Status = StatusRunning
	events := []DomainEvent{newResumedEvent(*state, reason, resumedFrom, now)}
	return events, []Instruction{buildCallLLM(state)}
}

func handleLLMResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	result := input.LLM
	events := make([]DomainEvent, 0, 4)

	usage := result.Usage
	calls := usage.LLMCalls
	if calls <= 0 {
		calls = 1
		usage.LLMCalls = 1
	}
	state.LLMCalls += calls
	state.Usage.Add(usage)

	canonicalCalls, approvalTools, blockedTools := canonicalizeToolCalls(result, state.StepCount)

	assistantID := strings.TrimSpace(result.AssistantMessageID)
	if assistantID == "" {
		assistantID = fmt.Sprintf("assistant:%s:%d", state.OperationID, state.StepCount)
	}
	assistant := model.Message{
		ID:           assistantID,
		Role:         model.RoleAssistant,
		Content:      result.Content,
		ContentParts: cloneContentParts(result.ContentParts),
		ToolCalls:    model.CloneToolCalls(canonicalCalls),
		ParentID:     result.ParentMessageID,
	}
	if result.Reasoning != "" {
		assistant.Metadata = map[string]any{"reasoning": result.Reasoning}
	}
	upsertMessage(state, assistant)
	state.PendingAssistantMessageID = ""

	toolCallIDs := make([]string, 0, len(canonicalCalls))
	for _, call := range canonicalCalls {
		toolCallIDs = append(toolCallIDs, call.ID)
	}
	events = append(events, newLLMResultEvent(
		*state,
		assistantID,
		result.Content,
		toolCallIDs,
		len(result.SubAgentTasks),
		usage,
		now,
	))

	if costEvents, costInstructions := applyCostLimit(state, now); len(costInstructions) > 0 {
		return append(events, costEvents...), costInstructions
	} else {
		events = append(events, costEvents...)
	}

	if state.ForceFinish {
		state.Status = StatusDone
		clearPending(state)
		state.PendingTools = nil
		reason := ForceFinishToFinishReason(state.ForceFinishReason)
		detail := forceFinishDetail(result, state.ForceFinishReason)
		events = append(events, newDoneEvent(*state, reason, detail, now))
		return events, []Instruction{NewFinish(reason, detail)}
	}

	if result.ApprovalMode == "headless" && len(approvalTools) > 0 {
		for _, call := range approvalTools {
			blockedTools = append(blockedTools, BlockedTool{
				ToolCall: call,
				Content:  "This run cannot wait for user interaction. Continue in a user-facing conversation to answer questions or approve tools.",
				Reason:   "human_intervention_unavailable",
			})
		}
		approvalTools = nil
	}

	blockedIDs := make(map[string]struct{}, len(blockedTools))
	for _, blocked := range blockedTools {
		if blocked.ToolCall.ID != "" {
			blockedIDs[blocked.ToolCall.ID] = struct{}{}
		}
	}
	approvalIDs := make(map[string]struct{}, len(approvalTools))
	for _, call := range approvalTools {
		if call.ID != "" {
			approvalIDs[call.ID] = struct{}{}
		}
	}
	executable := make([]model.ToolCall, 0, len(canonicalCalls))
	for _, call := range canonicalCalls {
		if _, blocked := blockedIDs[call.ID]; blocked {
			continue
		}
		if _, approval := approvalIDs[call.ID]; approval {
			continue
		}
		executable = append(executable, call)
	}

	subAgentTasks := model.CloneSubAgentTasks(result.SubAgentTasks)
	hasBlocked := len(blockedTools) > 0
	hasApproval := len(approvalTools) > 0
	hasExecutable := len(executable) > 0
	hasSubAgents := len(subAgentTasks) > 0

	if !hasBlocked && !hasApproval && !hasExecutable && !hasSubAgents && result.RawToolCallCount == 0 {
		state.Status = StatusDone
		detail := "LLM response completed without tool calls"
		events = append(events, newDoneEvent(*state, FinishReasonCompleted, detail, now))
		return events, []Instruction{NewFinish(FinishReasonCompleted, detail)}
	}

	unresolvedNow := false
	for _, blocked := range blockedTools {
		if blocked.Unresolved {
			unresolvedNow = true
		}
	}

	instructions := make([]Instruction, 0, 4)
	if hasBlocked {
		instructions = append(instructions, NewResolveBlockedTools(
			blockedToolsPayload(assistantID, blockedTools, "blocked"),
		))
	}

	if hasSubAgents && (hasExecutable || hasApproval) {
		state.DeferredSubAgents = append(state.DeferredSubAgents, subAgentTasks...)
		subAgentTasks = nil
		hasSubAgents = false
	}

	if hasApproval {
		approvalInstruction := NewRequestHumanApprove(RequestHumanApprovePayload{
			ParentMessageID:        assistantID,
			PendingToolsCalling:    model.CloneToolCalls(approvalTools),
			ExistingToolMessageIDs: cloneStringMap(result.ExistingToolMessageIDs),
			Reason:                 "human_intervention_required",
			SkipCreateToolMessage:  len(result.ExistingToolMessageIDs) > 0,
		})
		if hasExecutable {
			state.DeferredHumanApproval = &approvalInstruction
		} else {
			state.PendingApproval = pendingApprovalFromInstruction(
				&approvalInstruction,
				state.OperationID,
				state.StepCount,
			)
			state.Status = StatusWaitingForHuman
			events = append(events, newHumanApproveRequiredEvent(*state, approvalInstruction.Payload, now))
			instructions = append(instructions, approvalInstruction)
		}
	}

	if hasExecutable {
		state.PendingTools = model.CloneToolCalls(executable)
		state.Status = StatusWaitingForAsyncTool
		state.UnresolvedToolFeedbackRounds = 0
		instructions = append(instructions, NewCallToolsBatch(CallToolsBatchPayload{
			ParentMessageID:        assistantID,
			ToolsCalling:           executable,
			ExistingToolMessageIDs: cloneStringMap(result.ExistingToolMessageIDs),
		}))
	}

	if hasSubAgents {
		state.PendingSubAgents = model.CloneSubAgentTasks(subAgentTasks)
		state.PendingSubAgentBatchTotal = len(subAgentTasks)
		if state.Status != StatusWaitingForHuman {
			state.Status = StatusWaitingForAsyncTool
		}
		events = append(events, newSubAgentsDispatchedEvent(*state, assistantID, subAgentTasks, now))
		instructions = append(instructions, NewExecSubAgents(ExecSubAgentsPayload{
			ParentMessageID: assistantID,
			Tasks:           subAgentTasks,
		}))
	}

	if len(instructions) > 0 {
		if !hasExecutable && !hasApproval && !hasSubAgents {
			if unresolvedNow {
				state.UnresolvedToolFeedbackRounds++
				if state.UnresolvedToolFeedbackRounds > MaxUnresolvedToolFeedbackRounds {
					state.Status = StatusDone
					detail := fmt.Sprintf(
						"LLM returned %d unresolvable tool_calls after %d consecutive rejected rounds",
						max(result.RawToolCallCount, len(blockedTools)),
						MaxUnresolvedToolFeedbackRounds,
					)
					events = append(events, newDoneEvent(*state, FinishReasonToolNameUnresolved, detail, now))
					instructions = append(instructions, NewFinish(FinishReasonToolNameUnresolved, detail))
					return events, instructions
				}
			}
			state.Status = StatusRunning
			instructions = append(instructions, buildCallLLM(state))
		}
		return events, instructions
	}

	if result.RawToolCallCount > 0 {
		state.UnresolvedToolFeedbackRounds++
		rejection := NewResolveBlockedTools(ResolveBlockedToolsPayload{
			ParentMessageID:     assistantID,
			BlockedContent:      unresolvedToolContent(result.UnresolvedToolNames),
			BlockedReason:       "unresolved_tool_name",
			UnresolvedToolNames: true,
		})
		instructions = append(instructions, rejection)
		if state.UnresolvedToolFeedbackRounds > MaxUnresolvedToolFeedbackRounds {
			state.Status = StatusDone
			detail := fmt.Sprintf(
				"LLM returned %d unresolvable tool_calls after %d consecutive rejected rounds",
				result.RawToolCallCount,
				MaxUnresolvedToolFeedbackRounds,
			)
			events = append(events, newDoneEvent(*state, FinishReasonToolNameUnresolved, detail, now))
			instructions = append(instructions, NewFinish(FinishReasonToolNameUnresolved, detail))
			return events, instructions
		}
		state.Status = StatusRunning
		instructions = append(instructions, buildCallLLM(state))
		return events, instructions
	}

	state.Status = StatusDone
	detail := "LLM response completed without tool calls"
	events = append(events, newDoneEvent(*state, FinishReasonCompleted, detail, now))
	return events, []Instruction{NewFinish(FinishReasonCompleted, detail)}
}

func handleToolsBatchResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	batch := input.Tools
	events := make([]DomainEvent, 0, 4)
	if batch.Deferred {
		state.Status = StatusWaitingForAsyncTool
		events = append(events, newToolResultsEvent(*state, batch.ParentMessageID, batch.Results, true, now))
		return events, nil
	}

	remaining := make(map[string]model.ToolCall, len(state.PendingTools))
	for _, call := range state.PendingTools {
		remaining[call.ID] = call
	}

	for _, result := range batch.Results {
		if result.Deferred {
			continue
		}
		delete(remaining, result.ToolCallID)
		appendToolResultMessage(state, batch.ParentMessageID, result)
		accumulateToolUsage(state, result)
		if len(result.SubAgentTasks) > 0 {
			state.DeferredSubAgents = append(state.DeferredSubAgents, model.CloneSubAgentTasks(result.SubAgentTasks)...)
		}
	}

	if len(remaining) > 0 {
		ordered := make([]model.ToolCall, 0, len(remaining))
		for _, call := range state.PendingTools {
			if _, ok := remaining[call.ID]; ok {
				ordered = append(ordered, call)
			}
		}
		state.PendingTools = ordered
		state.Status = StatusWaitingForAsyncTool
		events = append(events, newToolResultsEvent(*state, batch.ParentMessageID, batch.Results, true, now))
		return events, nil
	}

	state.PendingTools = nil
	state.Status = StatusRunning
	events = append(events, newToolResultsEvent(*state, batch.ParentMessageID, batch.Results, false, now))

	if costEvents, costInstructions := applyCostLimit(state, now); len(costInstructions) > 0 {
		return append(events, costEvents...), costInstructions
	} else {
		events = append(events, costEvents...)
	}

	for _, result := range batch.Results {
		if !result.Stop {
			continue
		}
		reason := result.FinishReason
		if reason == "" {
			reason = FinishReasonCompleted
		}
		detail := result.Error
		if detail == "" {
			detail = "Tool requested the runtime to stop"
		}
		state.Status = StatusDone
		clearPending(state)
		state.PendingTools = nil
		events = append(events, newDoneEvent(*state, reason, detail, now))
		return events, []Instruction{NewFinish(reason, detail)}
	}

	contEvents, instructions := continueAfterTools(state, now, batch.HasQueuedMessages)
	events = append(events, contEvents...)
	return events, instructions
}

func continueAfterTools(state *AgentState, now time.Time, hasQueued bool) ([]DomainEvent, []Instruction) {
	events := applyBudget(state, now)
	if state.ForceFinish {
		state.DeferredHumanApproval = nil
		state.DeferredSubAgents = nil
		state.PendingSubAgents = nil
		state.Status = StatusRunning
		return events, []Instruction{buildCallLLM(state)}
	}
	if state.DeferredHumanApproval != nil {
		instruction := state.DeferredHumanApproval.Clone()
		state.DeferredHumanApproval = nil
		state.PendingApproval = pendingApprovalFromInstruction(
			&instruction,
			state.OperationID,
			state.StepCount,
		)
		state.Status = StatusWaitingForHuman
		events = append(events, newHumanApproveRequiredEvent(*state, instruction.Payload, now))
		return events, []Instruction{instruction}
	}
	if len(state.DeferredSubAgents) > 0 {
		tasks := state.DeferredSubAgents
		state.DeferredSubAgents = nil
		state.PendingSubAgents = model.CloneSubAgentTasks(tasks)
		state.PendingSubAgentBatchTotal = len(tasks)
		state.Status = StatusWaitingForAsyncTool
		parentID := state.LastAssistantMessageID()
		events = append(events, newSubAgentsDispatchedEvent(*state, parentID, tasks, now))
		return events, []Instruction{NewExecSubAgents(ExecSubAgentsPayload{
			ParentMessageID: parentID,
			Tasks:           tasks,
		})}
	}
	if hasQueued {
		state.Status = StatusDone
		clearPending(state)
		state.PendingTools = nil
		finish := NewFinish(FinishReasonQueuedMessageInterrupt, "Queued user message interrupted execution")
		events = append(events, newDoneEvent(*state, finish.Payload.Reason, finish.Payload.ReasonDetail, now))
		return events, []Instruction{finish}
	}
	state.Status = StatusRunning
	return events, []Instruction{buildCallLLM(state)}
}

func handleCompressionRequired(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	request := input.CompressionRequired
	if state.ForceFinish {
		state.Status = StatusRunning
		return nil, []Instruction{buildCallLLM(state)}
	}
	if state.Compression == nil {
		state.Compression = &CompressionState{}
	}
	state.Compression.Pending = true
	state.Compression.CurrentTokenCount = request.CurrentTokenCount
	state.Compression.Threshold = request.Threshold
	state.Compression.KeepRecentTokens = request.KeepRecentTokens
	state.Status = StatusRunning

	existingSummary := request.ExistingSummary
	if existingSummary == "" {
		if summary, ok := findExistingCompressionSummary(state.Messages); ok {
			existingSummary = summary
		}
	}
	messages := request.Messages
	if messages == nil {
		messages = state.Messages
	}
	parentID := request.ParentMessageID
	if parentID == "" {
		parentID = state.LastAssistantMessageID()
	}
	event := newCompressionRequiredEvent(
		*state,
		request.CurrentTokenCount,
		request.Threshold,
		existingSummary != "",
		now,
	)
	instruction := NewCompressContext(CompressContextPayload{
		ParentMessageID:   parentID,
		CurrentTokenCount: request.CurrentTokenCount,
		Threshold:         request.Threshold,
		ExistingSummary:   existingSummary,
		KeepRecentTokens:  request.KeepRecentTokens,
		Messages:          model.CloneMessages(messages),
		CheapModelOnly:    request.CheapModelOnly,
	})
	return []DomainEvent{event}, []Instruction{instruction}
}

func handleCompressionResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	result := input.CompressionResult
	if state.Compression == nil {
		state.Compression = &CompressionState{}
	}
	state.Compression.Pending = false
	state.Compression.SuppressBudgetOnce = true
	state.Status = StatusRunning

	if result.Error != "" || result.Skipped {
		state.Compression.LastError = result.Error
		if result.Error != "" {
			return []DomainEvent{newCompressionFailedEvent(*state, result.Error, now)}, []Instruction{buildCallLLM(state)}
		}
		event := newCompressionCompletedEvent(*state, "", result.CurrentTokenCount, true, 0, now)
		return []DomainEvent{event}, []Instruction{buildCallLLM(state)}
	}

	if len(result.Messages) > 0 {
		state.Messages = model.CloneMessages(result.Messages)
	}
	state.Compression.Triggered = true
	state.Compression.CompressionCount++
	state.Compression.LastSummary = result.Summary
	state.Compression.CurrentTokenCount = result.CurrentTokenCount
	state.Compression.LastError = ""
	event := newCompressionCompletedEvent(
		*state,
		result.Summary,
		result.CurrentTokenCount,
		false,
		len(result.Messages),
		now,
	)
	return []DomainEvent{event}, []Instruction{buildCallLLM(state)}
}

func handleHumanApproveResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	pending := state.PendingApproval
	if pending == nil {
		return nil, nil
	}
	state.PendingApproval = nil
	events := []DomainEvent{newHumanApproveResolvedEvent(*state, input.HumanApprove.Decisions, now)}

	if state.ForceFinish {
		blocked := make([]BlockedTool, 0, len(pending.Tools))
		for _, call := range pending.Tools {
			blocked = append(blocked, BlockedTool{
				ToolCall: call,
				Content:  "Execution budget exceeded; tool call was not executed.",
				Reason:   "force_finish",
			})
		}
		state.DeferredHumanApproval = nil
		state.DeferredSubAgents = nil
		state.PendingTools = nil
		state.Status = StatusRunning
		instructions := []Instruction{
			NewResolveBlockedTools(blockedToolsPayload(pending.ParentMessageID, blocked, "force_finish")),
			buildCallLLM(state),
		}
		return events, instructions
	}

	decisionsByID := make(map[string]HumanApproveDecision, len(input.HumanApprove.Decisions))
	for _, decision := range input.HumanApprove.Decisions {
		decisionsByID[decision.ToolCallID] = decision
	}

	approved := make([]model.ToolCall, 0, len(pending.Tools))
	rejected := make([]BlockedTool, 0, len(pending.Tools))
	remaining := make([]model.ToolCall, 0, len(pending.Tools))
	stopRequested := false

	for _, call := range pending.Tools {
		decision, ok := decisionsByID[call.ID]
		if !ok {
			remaining = append(remaining, call)
			continue
		}
		action := decision.Action
		if action == "" {
			if decision.Approved {
				action = ApprovalActionApprove
			} else {
				action = ApprovalActionRejectContinue
			}
		}
		switch action {
		case ApprovalActionStop:
			stopRequested = true
			rejected = append(rejected, BlockedTool{
				ToolCall: call,
				Content:  "Operation cancelled by user.",
				Reason:   "user_stopped",
			})
		case ApprovalActionApprove, ApprovalActionApproveRemember:
			if decision.ArgumentsOverride != "" {
				call.Arguments = decision.ArgumentsOverride
			}
			approved = append(approved, call)
		default:
			reason := decision.Reason
			if reason == "" {
				reason = "human_rejected"
			}
			rejected = append(rejected, BlockedTool{
				ToolCall: call,
				Content:  "Tool call rejected by user.",
				Reason:   reason,
			})
		}
	}

	if stopRequested {
		allRejected := make([]BlockedTool, 0, len(pending.Tools))
		for _, call := range pending.Tools {
			reason := "user_stopped"
			if decision, ok := decisionsByID[call.ID]; ok && decision.Reason != "" {
				reason = decision.Reason
			}
			allRejected = append(allRejected, BlockedTool{
				ToolCall: call,
				Content:  "Operation cancelled by user.",
				Reason:   reason,
			})
		}
		state.DeferredHumanApproval = nil
		state.DeferredSubAgents = nil
		state.PendingTools = nil
		state.Status = StatusDone
		instructions := make([]Instruction, 0, 2)
		if len(allRejected) > 0 {
			instructions = append(instructions, NewResolveBlockedTools(
				blockedToolsPayload(pending.ParentMessageID, allRejected, "user_stopped"),
			))
		}
		finish := NewFinish(FinishReasonUserRequested, "Operation stopped by user intervention")
		events = append(events, newDoneEvent(*state, finish.Payload.Reason, finish.Payload.ReasonDetail, now))
		instructions = append(instructions, finish)
		return events, instructions
	}

	if len(approved) > 0 {
		state.PendingTools = model.CloneToolCalls(approved)
		state.Status = StatusWaitingForAsyncTool
		instructions := make([]Instruction, 0, 2)
		if len(rejected) > 0 {
			instructions = append(instructions, NewResolveBlockedTools(
				blockedToolsPayload(pending.ParentMessageID, rejected, "human_rejected"),
			))
		}
		instructions = append(instructions, NewCallToolsBatch(CallToolsBatchPayload{
			ParentMessageID:        pending.ParentMessageID,
			ToolsCalling:           approved,
			ExistingToolMessageIDs: cloneStringMap(pending.ExistingToolMessageIDs),
		}))
		if len(remaining) > 0 {
			repark := RequestHumanApprove{
				Payload: RequestHumanApprovePayload{
					ParentMessageID:        pending.ParentMessageID,
					PendingToolsCalling:    model.CloneToolCalls(remaining),
					ExistingToolMessageIDs: cloneStringMap(pending.ExistingToolMessageIDs),
					Reason:                 "Some tools still pending approval",
					SkipCreateToolMessage:  true,
					BatchID:                fmt.Sprintf("batch:%s:%d", state.OperationID, state.StepCount),
					Supersedes: &ApprovalSupersession{
						BatchID:     pending.BatchID,
						OperationID: state.OperationID,
						ToolCallIDs: pendingToolCallIDs(pending.Tools),
					},
				},
			}
			state.DeferredHumanApproval = &repark
		}
		return events, instructions
	}

	instructions := make([]Instruction, 0, 2)
	if len(rejected) > 0 {
		instructions = append(instructions, NewResolveBlockedTools(
			blockedToolsPayload(pending.ParentMessageID, rejected, "human_rejected"),
		))
	}
	if len(remaining) > 0 {
		repark := RequestHumanApprove{
			Payload: RequestHumanApprovePayload{
				ParentMessageID:        pending.ParentMessageID,
				PendingToolsCalling:    model.CloneToolCalls(remaining),
				ExistingToolMessageIDs: cloneStringMap(pending.ExistingToolMessageIDs),
				Reason:                 "Some tools still pending approval",
				SkipCreateToolMessage:  true,
				BatchID:                fmt.Sprintf("batch:%s:%d", state.OperationID, state.StepCount),
				Supersedes: &ApprovalSupersession{
					BatchID:     pending.BatchID,
					OperationID: state.OperationID,
					ToolCallIDs: pendingToolCallIDs(pending.Tools),
				},
			},
		}
		state.PendingApproval = pendingApprovalFromInstruction(&repark, state.OperationID, state.StepCount)
		state.Status = StatusWaitingForHuman
		events = append(events, newHumanApproveRequiredEvent(*state, repark.Payload, now))
		instructions = append(instructions, repark)
		return events, instructions
	}

	contEvents, contInstructions := continueAfterTools(state, now, false)
	events = append(events, contEvents...)
	instructions = append(instructions, contInstructions...)
	return events, instructions
}

func handleHumanPromptResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	pending := state.PendingPrompt
	state.PendingPrompt = nil
	answer := input.HumanPrompt.Answer
	metadata := model.CloneMetadata(input.HumanPrompt.Metadata)
	if metadata == nil {
		metadata = make(map[string]any)
	}
	if pending != nil && pending.Prompt != "" {
		if _, exists := metadata["prompt"]; !exists {
			metadata["prompt"] = pending.Prompt
		}
	}
	if len(metadata) == 0 {
		metadata = nil
	}
	upsertMessage(state, model.Message{
		ID:       fmt.Sprintf("user:human_prompt:%s:%d", state.OperationID, state.StepCount),
		Role:     model.RoleUser,
		Content:  answer,
		Metadata: metadata,
	})
	state.Status = StatusRunning
	events := []DomainEvent{newHumanPromptResolvedEvent(*state, answer, now)}
	return events, []Instruction{buildCallLLM(state)}
}

func handleHumanSelectResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	pending := state.PendingSelect
	state.PendingSelect = nil
	selected := append([]string(nil), input.HumanSelect.Selected...)
	custom := input.HumanSelect.Custom
	content := strings.Join(selected, ", ")
	if custom != "" {
		if content != "" {
			content += "\n"
		}
		content += custom
	}
	metadata := model.CloneMetadata(input.HumanSelect.Metadata)
	if metadata == nil {
		metadata = make(map[string]any)
	}
	if pending != nil {
		if pending.Prompt != "" {
			if _, exists := metadata["prompt"]; !exists {
				metadata["prompt"] = pending.Prompt
			}
		}
		metadata["multi"] = pending.Multi
	}
	if len(metadata) == 0 {
		metadata = nil
	}
	upsertMessage(state, model.Message{
		ID:       fmt.Sprintf("user:human_select:%s:%d", state.OperationID, state.StepCount),
		Role:     model.RoleUser,
		Content:  content,
		Metadata: metadata,
	})
	state.Status = StatusRunning
	events := []DomainEvent{newHumanSelectResolvedEvent(*state, selected, custom, now)}
	return events, []Instruction{buildCallLLM(state)}
}

func handleSubAgentResult(state *AgentState, input StepInput, now time.Time) ([]DomainEvent, []Instruction) {
	result := input.SubAgents
	events := make([]DomainEvent, 0, 3)
	if result.Deferred {
		state.Status = StatusWaitingForAsyncTool
		return events, nil
	}

	batchMultiple := state.PendingSubAgentBatchTotal > 1 || len(result.Results) > 1
	remaining := make(map[string]model.SubAgentTask, len(state.PendingSubAgents))
	for _, task := range state.PendingSubAgents {
		remaining[task.ID] = task
	}
	completed := 0
	for _, subResult := range result.Results {
		taskID := subResult.TaskID
		if taskID == "" && len(state.PendingSubAgents) == 1 {
			taskID = state.PendingSubAgents[0].ID
		}
		if taskID == "" {
			taskID = fmt.Sprintf("subagent:%d", completed)
		}
		delete(remaining, taskID)
		completed++
		appendSubAgentResultMessage(state, taskID, subResult)
		accumulateSubAgentUsage(state, subResult)
	}

	if len(remaining) > 0 {
		ordered := make([]model.SubAgentTask, 0, len(remaining))
		for _, task := range state.PendingSubAgents {
			if _, ok := remaining[task.ID]; ok {
				ordered = append(ordered, task)
			}
		}
		state.PendingSubAgents = ordered
		state.Status = StatusWaitingForAsyncTool
		events = append(events, newSubAgentsCompletedEvent(*state, result.Results, now))
		return events, nil
	}

	state.PendingSubAgents = nil
	state.PendingSubAgentBatchTotal = 0
	state.Status = StatusRunning
	if batchMultiple {
		upsertMessage(state, model.Message{
			ID:   fmt.Sprintf("user:subagents_summary:%s:%d", state.OperationID, state.StepCount),
			Role: model.RoleUser,
			Content: "All tasks above have been completed. Please summarize the results or " +
				"continue with your response following user query language.",
		})
	}
	events = append(events, newSubAgentsCompletedEvent(*state, result.Results, now))

	if costEvents, costInstructions := applyCostLimit(state, now); len(costInstructions) > 0 {
		return append(events, costEvents...), costInstructions
	} else {
		events = append(events, costEvents...)
	}
	events = append(events, applyBudget(state, now)...)

	if result.HasQueuedMessages {
		state.Status = StatusDone
		clearPending(state)
		state.PendingTools = nil
		finish := NewFinish(FinishReasonQueuedMessageInterrupt, "Queued user message interrupted execution")
		events = append(events, newDoneEvent(*state, finish.Payload.Reason, finish.Payload.ReasonDetail, now))
		return events, []Instruction{finish}
	}
	return events, []Instruction{buildCallLLM(state)}
}

func buildCallLLM(state *AgentState) CallLLM {
	payload := CallLLMPayload{
		Model:              state.Model,
		Provider:           state.Provider,
		ParentMessageID:    state.LLMParentMessageID(),
		AssistantMessageID: state.PendingAssistantMessageID,
		Messages:           model.CloneMessages(state.Messages),
	}
	if state.ForceFinish {
		payload.StripTools = true
		payload.ForceFinish = true
		payload.ForceFinishReason = state.ForceFinishReason
		payload.SummaryPrompt = ForceFinishSummaryPrompt
	}
	if state.CompressionConfig != nil {
		suppress := state.Compression != nil && state.Compression.SuppressBudgetOnce
		if suppress {
			state.Compression.SuppressBudgetOnce = false
		} else {
			budget := *state.CompressionConfig
			if budget.ExistingSummary == "" {
				if summary, ok := findExistingCompressionSummary(state.Messages); ok {
					budget.ExistingSummary = summary
				}
			}
			payload.CompressionBudget = &budget
		}
	}
	return NewCallLLM(payload)
}

func canonicalizeToolCalls(
	result *LLMResult,
	stepCount int,
) (calls []model.ToolCall, approval []model.ToolCall, blocked []BlockedTool) {
	calls = model.CloneToolCalls(result.ToolCalls)
	seen := make(map[string]int, len(calls))
	for index := range calls {
		if calls[index].ID == "" {
			calls[index].ID = fmt.Sprintf("call:%d:%d", stepCount, index)
		}
		seen[calls[index].ID] = index
	}
	approval = model.CloneToolCalls(result.ApprovalTools)
	for index := range approval {
		if approval[index].ID == "" {
			approval[index].ID = fmt.Sprintf("approval:%d:%d", stepCount, index)
		}
		if _, exists := seen[approval[index].ID]; !exists {
			calls = append(calls, approval[index])
			seen[approval[index].ID] = len(calls) - 1
		}
	}
	blocked = make([]BlockedTool, 0, len(result.BlockedTools))
	for index, item := range result.BlockedTools {
		call := item.ToolCall
		if call.ID == "" {
			call.ID = fmt.Sprintf("blocked:%d:%d", stepCount, index)
		}
		item.ToolCall = call
		blocked = append(blocked, item)
	}
	return calls, approval, blocked
}

func forceFinishDetail(result *LLMResult, reason ForceFinishReason) string {
	limit := forceFinishLimit(reason)
	count := max(len(result.ToolCalls), result.RawToolCallCount)
	count = max(count, len(result.SubAgentTasks))
	if count > 0 {
		return fmt.Sprintf("Force finish: LLM returned %d tool_calls after %s", count, limit)
	}
	return fmt.Sprintf("Force finish: LLM produced final text response after %s", limit)
}

func forceFinishLimit(reason ForceFinishReason) string {
	if reason == ForceFinishReasonTimeLimit {
		return "its time limit"
	}
	return "max steps"
}

func unresolvedToolContent(names []string) string {
	if len(names) == 0 {
		return "Tool call rejected: no callable tool name was returned."
	}
	return "Tool call rejected: unknown tool(s) " +
		strings.Join(names, ", ") +
		". Use a tool name from the available tool manifest."
}

func blockedToolsPayload(parentMessageID string, blocked []BlockedTool, fallbackReason string) ResolveBlockedToolsPayload {
	payload := ResolveBlockedToolsPayload{
		ParentMessageID: parentMessageID,
		ToolsCalling:    make([]model.ToolCall, 0, len(blocked)),
		BlockedReason:   fallbackReason,
	}
	perCallContent := make(map[string]string, len(blocked))
	firstContent := ""
	sameContent := true
	firstReason := ""
	unresolved := false
	for index, item := range blocked {
		payload.ToolsCalling = append(payload.ToolsCalling, item.ToolCall)
		content := item.Content
		if content == "" {
			content = "Blocked by security/privacy."
		}
		perCallContent[item.ToolCall.ID] = content
		if index == 0 {
			firstContent = content
		} else if content != firstContent {
			sameContent = false
		}
		if firstReason == "" && item.Reason != "" {
			firstReason = item.Reason
		}
		if item.Unresolved {
			unresolved = true
		}
	}
	if sameContent && firstContent != "" {
		payload.BlockedContent = firstContent
	} else if len(perCallContent) > 0 {
		payload.BlockedContentByCallID = perCallContent
	}
	if firstReason != "" {
		payload.BlockedReason = firstReason
	}
	payload.UnresolvedToolNames = unresolved
	return payload
}

func pendingApprovalFromInstruction(
	instruction *RequestHumanApprove,
	operationID string,
	stepIndex int,
) *PendingApproval {
	if instruction == nil {
		return nil
	}
	payload := instruction.Payload.Clone()
	batchID := payload.BatchID
	if batchID == "" {
		batchID = fmt.Sprintf("batch:%s:%d", operationID, stepIndex)
	}
	return &PendingApproval{
		BatchID:                batchID,
		ParentMessageID:        payload.ParentMessageID,
		Tools:                  payload.PendingToolsCalling,
		ExistingToolMessageIDs: payload.ExistingToolMessageIDs,
		Reason:                 payload.Reason,
		SkipCreateToolMessage:  payload.SkipCreateToolMessage,
		Supersedes:             payload.Supersedes,
		StepIndex:              stepIndex,
	}
}

func pendingToolCallIDs(calls []model.ToolCall) []string {
	ids := make([]string, 0, len(calls))
	for _, call := range calls {
		ids = append(ids, call.ID)
	}
	return ids
}

func appendToolResultMessage(state *AgentState, parentMessageID string, result ToolExecutionResult) {
	parentID := parentMessageID
	if parentID == "" {
		parentID = state.LastAssistantMessageID()
	}
	content := result.Content
	if content == "" && result.Error != "" {
		content = result.Error
	}
	metadata := map[string]any{"success": result.Success}
	if result.Error != "" {
		metadata["error"] = result.Error
	}
	upsertMessage(state, model.Message{
		ID:         fmt.Sprintf("tool:%s:%s", parentID, result.ToolCallID),
		Role:       model.RoleTool,
		ToolCallID: result.ToolCallID,
		Content:    content,
		ParentID:   parentID,
		Metadata:   metadata,
	})
}

func appendSubAgentResultMessage(state *AgentState, taskID string, result SubAgentExecutionResult) {
	parentID := state.LastAssistantMessageID()
	toolCallID := "subagent:" + taskID
	content := result.Result
	if content == "" && result.Error != "" {
		content = result.Error
	}
	metadata := map[string]any{
		"status":  result.Status,
		"success": result.Status == "completed",
	}
	if result.ThreadID != "" {
		metadata["threadId"] = result.ThreadID
	}
	if result.Error != "" {
		metadata["error"] = result.Error
	}
	upsertMessage(state, model.Message{
		ID:         fmt.Sprintf("tool:%s:%s", parentID, toolCallID),
		Role:       model.RoleTool,
		ToolCallID: toolCallID,
		Content:    content,
		ParentID:   parentID,
		Metadata:   metadata,
	})
}

func accumulateToolUsage(state *AgentState, result ToolExecutionResult) {
	usage := result.Usage
	if usage.ToolCalls == 0 {
		usage.ToolCalls = 1
	}
	if usage.LLMCalls > 0 {
		state.LLMCalls += usage.LLMCalls
	}
	state.Usage.Add(usage)
}

func accumulateSubAgentUsage(state *AgentState, result SubAgentExecutionResult) {
	usage := result.Usage
	if usage.SubAgentCalls == 0 {
		usage.SubAgentCalls = 1
	}
	if usage.LLMCalls > 0 {
		state.LLMCalls += usage.LLMCalls
	}
	state.Usage.Add(usage)
}

func upsertMessage(state *AgentState, message model.Message) {
	if message.ID != "" {
		for index := range state.Messages {
			if state.Messages[index].ID == message.ID {
				state.Messages[index] = model.CloneMessage(message)
				return
			}
		}
	}
	state.Messages = append(state.Messages, model.CloneMessage(message))
}

func cloneContentParts(parts []model.ContentPart) []model.ContentPart {
	if parts == nil {
		return nil
	}
	cloned := make([]model.ContentPart, len(parts))
	for index, part := range parts {
		cloned[index] = model.CloneContentPart(part)
	}
	return cloned
}

func findExistingCompressionSummary(messages []model.Message) (string, bool) {
	summaries := make([]string, 0, 1)
	for _, message := range messages {
		if message.Role == model.RoleCompressedGroup && strings.TrimSpace(message.Content) != "" {
			summaries = append(summaries, message.Content)
		}
	}
	if len(summaries) > 0 {
		return strings.Join(summaries, "\n\n"), true
	}
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != model.RoleSystem {
			continue
		}
		if marker, ok := message.Metadata["compressionSummary"]; ok && metadataTruthy(marker) &&
			strings.TrimSpace(message.Content) != "" {
			return message.Content, true
		}
	}
	return "", false
}

func metadataTruthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		trimmed := strings.TrimSpace(typed)
		return trimmed != "" && trimmed != "false"
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	default:
		return value != nil
	}
}
