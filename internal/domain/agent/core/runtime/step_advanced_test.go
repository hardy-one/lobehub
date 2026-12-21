package runtime

import (
	"reflect"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/hardy-one/lobehub-native/internal/domain/agent/context"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

func waitingHumanApprovalState(callIDs ...string) AgentState {
	state := testRunningState()
	state.Status = StatusWaitingForHuman
	state.StepCount = 3
	calls := make([]model.ToolCall, 0, len(callIDs))
	existing := make(map[string]string, len(callIDs))
	for _, id := range callIDs {
		calls = append(calls, model.ToolCall{ID: id, Identifier: "tool", APIName: "run"})
		existing[id] = "pending_msg_" + id
	}
	state.PendingApproval = &PendingApproval{
		BatchID:                "batch_1",
		ParentMessageID:        "assistant_1",
		Tools:                  calls,
		ExistingToolMessageIDs: existing,
	}
	return state
}

func TestStepSubAgentFanout(t *testing.T) {
	state := testRunningState()
	state, instructions, events := Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			SubAgentTasks: []model.SubAgentTask{
				{ID: "t1", Description: "first", Instruction: "do a"},
				{ID: "t2", Description: "second", Instruction: "do b"},
			},
		},
	})
	exec := mustInstruction[ExecSubAgents](t, instructions)
	if len(exec.Payload.Tasks) != 2 || state.Status != StatusWaitingForAsyncTool {
		t.Fatalf("exec = %+v status=%q", exec.Payload, state.Status)
	}
	if state.PendingSubAgentBatchTotal != 2 || len(state.PendingSubAgents) != 2 {
		t.Fatalf("pending subagents = %+v total=%d", state.PendingSubAgents, state.PendingSubAgentBatchTotal)
	}
	dispatched := mustEvent[SubAgentsDispatchedEvent](t, events)
	if !reflect.DeepEqual(dispatched.TaskIDs, []string{"t1", "t2"}) {
		t.Fatalf("task IDs = %v", dispatched.TaskIDs)
	}

	// Deferred result keeps the operation parked.
	state, instructions, _ = Step(state, StepInput{
		Kind:      StepSubAgentResult,
		Now:       testNow,
		SubAgents: &SubAgentsResult{Deferred: true},
	})
	if len(instructions) != 0 || state.Status != StatusWaitingForAsyncTool || len(state.PendingSubAgents) != 2 {
		t.Fatalf("deferred result changed state: status=%q instructions=%v", state.Status, instructionTypes(instructions))
	}

	// Partial completion keeps the missing task pending.
	state, instructions, _ = Step(state, StepInput{
		Kind: StepSubAgentResult,
		Now:  testNow,
		SubAgents: &SubAgentsResult{Results: []SubAgentExecutionResult{{
			TaskID: "t1", Status: "completed", Result: "a done",
		}}},
	})
	if len(instructions) != 0 || state.Status != StatusWaitingForAsyncTool ||
		len(state.PendingSubAgents) != 1 || state.PendingSubAgents[0].ID != "t2" {
		t.Fatalf("partial result state = %+v", state)
	}
	if !hasToolMessage(state, "a done") {
		t.Fatalf("partial result message missing: %+v", state.Messages)
	}

	// Final result releases the operation and injects the batch summary prompt.
	state, instructions, events = Step(state, StepInput{
		Kind: StepSubAgentResult,
		Now:  testNow,
		SubAgents: &SubAgentsResult{Results: []SubAgentExecutionResult{{
			TaskID: "t2", Status: "failed", Error: "b exploded",
		}}},
	})
	if !hasInstruction[CallLLM](instructions) || state.Status != StatusRunning {
		t.Fatalf("final result instructions=%v status=%q", instructionTypes(instructions), state.Status)
	}
	if len(state.PendingSubAgents) != 0 || state.PendingSubAgentBatchTotal != 0 {
		t.Fatalf("pending subagents not cleared: %+v", state.PendingSubAgents)
	}
	if !hasToolMessage(state, "b exploded") {
		t.Fatalf("failed sub-agent result missing: %+v", state.Messages)
	}
	if !hasUserMessage(state, "All tasks above have been completed.") {
		t.Fatalf("batch summary user message missing: %+v", state.Messages)
	}
	if state.Usage.SubAgentCalls != 2 {
		t.Fatalf("SubAgentCalls = %d, want 2", state.Usage.SubAgentCalls)
	}
	mustEvent[SubAgentsCompletedEvent](t, events)

	// A single sub-agent does not inject the batch summary prompt.
	single := testRunningState()
	single, _, _ = Step(single, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			SubAgentTasks:      []model.SubAgentTask{{ID: "solo", Instruction: "one"}},
		},
	})
	single, instructions, _ = Step(single, StepInput{
		Kind: StepSubAgentResult,
		Now:  testNow,
		SubAgents: &SubAgentsResult{Results: []SubAgentExecutionResult{{
			TaskID: "solo", Status: "completed", Result: "ok",
		}}},
	})
	if !hasInstruction[CallLLM](instructions) {
		t.Fatalf("single sub-agent instructions = %v", instructionTypes(instructions))
	}
	if hasUserMessage(single, "All tasks above have been completed.") {
		t.Fatalf("single sub-agent should not inject batch summary: %+v", single.Messages)
	}
}

func hasToolMessage(state AgentState, content string) bool {
	for _, message := range state.Messages {
		if message.Role == model.RoleTool && message.Content == content {
			return true
		}
	}
	return false
}

func hasUserMessage(state AgentState, prefix string) bool {
	for _, message := range state.Messages {
		if message.Role == model.RoleUser && strings.HasPrefix(message.Content, prefix) {
			return true
		}
	}
	return false
}

func TestStepHumanApproval(t *testing.T) {
	state := testRunningState()
	state, instructions, _ := Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			ToolCalls: []model.ToolCall{
				{ID: "c1", Identifier: "tool", APIName: "safe"},
				{ID: "c2", Identifier: "tool", APIName: "risky"},
			},
			ApprovalTools:          []model.ToolCall{{ID: "c2", Identifier: "tool", APIName: "risky"}},
			ExistingToolMessageIDs: map[string]string{"c2": "pending_c2"},
		},
	})
	batch := mustInstruction[CallToolsBatch](t, instructions)
	if len(batch.Payload.ToolsCalling) != 1 || batch.Payload.ToolsCalling[0].ID != "c1" {
		t.Fatalf("executable batch = %+v", batch.Payload)
	}
	if state.Status != StatusWaitingForAsyncTool || state.DeferredHumanApproval == nil {
		t.Fatalf("expected deferred approval: status=%q deferred=%v", state.Status, state.DeferredHumanApproval)
	}
	if got := state.DeferredHumanApproval.Payload.ExistingToolMessageIDs["c2"]; got != "pending_c2" {
		t.Fatalf("deferred approval existing tool id = %q", got)
	}

	state, instructions, events := Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{{
			ToolCallID: "c1", Content: "safe result", Success: true,
		}}},
	})
	approval := mustInstruction[RequestHumanApprove](t, instructions)
	if len(approval.Payload.PendingToolsCalling) != 1 ||
		approval.Payload.PendingToolsCalling[0].ID != "c2" ||
		state.Status != StatusWaitingForHuman ||
		state.PendingApproval == nil ||
		state.PendingApproval.ExistingToolMessageIDs["c2"] != "pending_c2" {
		t.Fatalf("approval park = %+v state=%+v", approval.Payload, state.PendingApproval)
	}
	mustEvent[HumanApproveRequiredEvent](t, events)

	state, instructions, events = Step(state, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{{
			ToolCallID:        "c2",
			Action:            ApprovalActionApprove,
			ArgumentsOverride: `{"x":1}`,
		}}},
	})
	approvedBatch := mustInstruction[CallToolsBatch](t, instructions)
	if len(approvedBatch.Payload.ToolsCalling) != 1 ||
		approvedBatch.Payload.ToolsCalling[0].Arguments != `{"x":1}` ||
		state.Status != StatusWaitingForAsyncTool {
		t.Fatalf("approved batch = %+v status=%q", approvedBatch.Payload, state.Status)
	}
	mustEvent[HumanApproveResolvedEvent](t, events)

	state, instructions, _ = Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{{
			ToolCallID: "c2", Content: "risky result", Success: true,
		}}},
	})
	if !hasInstruction[CallLLM](instructions) || state.Status != StatusRunning {
		t.Fatalf("after approved tool: instructions=%v status=%q", instructionTypes(instructions), state.Status)
	}

	// Approval-only turn parks immediately without a tool batch.
	only := testRunningState()
	only, instructions, _ = Step(only, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			ToolCalls:          []model.ToolCall{{ID: "c1"}},
			ApprovalTools:      []model.ToolCall{{ID: "c1"}},
		},
	})
	if !hasInstruction[RequestHumanApprove](instructions) ||
		hasInstruction[CallToolsBatch](instructions) ||
		only.Status != StatusWaitingForHuman {
		t.Fatalf("approval-only instructions=%v status=%q", instructionTypes(instructions), only.Status)
	}

	// Headless mode resolves approval tools as blocked instead of parking.
	headless := testRunningState()
	headless, instructions, _ = Step(headless, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			ToolCalls:          []model.ToolCall{{ID: "c1"}},
			ApprovalTools:      []model.ToolCall{{ID: "c1"}},
			ApprovalMode:       "headless",
		},
	})
	if !hasInstruction[ResolveBlockedTools](instructions) || !hasInstruction[CallLLM](instructions) ||
		headless.Status != StatusRunning {
		t.Fatalf("headless instructions=%v status=%q", instructionTypes(instructions), headless.Status)
	}
	resolve := mustInstruction[ResolveBlockedTools](t, instructions)
	if resolve.Payload.BlockedReason != "human_intervention_unavailable" ||
		!strings.Contains(resolve.Payload.BlockedContent, "cannot wait for user interaction") {
		t.Fatalf("headless resolve = %+v", resolve.Payload)
	}
}

func TestStepHumanApprovalPartialAndStop(t *testing.T) {
	partial := waitingHumanApprovalState("c1", "c2")
	partial, instructions, _ := Step(partial, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{{
			ToolCallID: "c1", Action: ApprovalActionApprove,
		}}},
	})
	batch := mustInstruction[CallToolsBatch](t, instructions)
	if len(batch.Payload.ToolsCalling) != 1 || batch.Payload.ToolsCalling[0].ID != "c1" {
		t.Fatalf("partial approved batch = %+v", batch.Payload)
	}
	if partial.Status != StatusWaitingForAsyncTool || partial.DeferredHumanApproval == nil ||
		len(partial.DeferredHumanApproval.Payload.PendingToolsCalling) != 1 ||
		partial.DeferredHumanApproval.Payload.PendingToolsCalling[0].ID != "c2" {
		t.Fatalf("partial repark = %+v", partial.DeferredHumanApproval)
	}
	if partial.DeferredHumanApproval.Payload.Supersedes == nil ||
		partial.DeferredHumanApproval.Payload.Supersedes.BatchID != "batch_1" {
		t.Fatalf("partial repark supersedes = %+v", partial.DeferredHumanApproval.Payload.Supersedes)
	}

	partial, instructions, _ = Step(partial, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{{
			ToolCallID: "c1", Content: "c1 result", Success: true,
		}}},
	})
	repark := mustInstruction[RequestHumanApprove](t, instructions)
	if partial.Status != StatusWaitingForHuman || len(repark.Payload.PendingToolsCalling) != 1 ||
		repark.Payload.PendingToolsCalling[0].ID != "c2" {
		t.Fatalf("repark = %+v status=%q", repark.Payload, partial.Status)
	}

	partial, instructions, _ = Step(partial, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{{
			ToolCallID: "c2", Action: ApprovalActionRejectContinue, Reason: "not now",
		}}},
	})
	if !hasInstruction[ResolveBlockedTools](instructions) || !hasInstruction[CallLLM](instructions) ||
		partial.Status != StatusRunning {
		t.Fatalf("reject instructions=%v status=%q", instructionTypes(instructions), partial.Status)
	}
	resolve := mustInstruction[ResolveBlockedTools](t, instructions)
	if resolve.Payload.BlockedReason != "not now" {
		t.Fatalf("reject resolve = %+v", resolve.Payload)
	}

	stopped := waitingHumanApprovalState("c1", "c2")
	stopped, instructions, events := Step(stopped, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{
			{ToolCallID: "c1", Action: ApprovalActionApprove},
			{ToolCallID: "c2", Action: ApprovalActionStop},
		}},
	})
	if stopped.Status != StatusDone || !hasInstruction[ResolveBlockedTools](instructions) ||
		!hasInstruction[Finish](instructions) {
		t.Fatalf("stop state=%q instructions=%v", stopped.Status, instructionTypes(instructions))
	}
	stopResolve := mustInstruction[ResolveBlockedTools](t, instructions)
	if len(stopResolve.Payload.ToolsCalling) != 2 {
		t.Fatalf("stop should settle every pending call, got %d", len(stopResolve.Payload.ToolsCalling))
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonUserRequested {
		t.Fatalf("stop finish = %+v", finish.Payload)
	}
	mustEvent[DoneEvent](t, events)
}

func TestStepHumanApprovalForceFinish(t *testing.T) {
	state := waitingHumanApprovalState("c1")
	state.MaxSteps = 1
	state.StepCount = 1
	state, instructions, _ := Step(state, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{{
			ToolCallID: "c1", Action: ApprovalActionApprove,
		}}},
	})
	if !state.ForceFinish || state.ForceFinishReason != ForceFinishReasonStepLimit {
		t.Fatalf("force finish = %v reason=%q", state.ForceFinish, state.ForceFinishReason)
	}
	if !hasInstruction[ResolveBlockedTools](instructions) || !hasInstruction[CallLLM](instructions) ||
		state.Status != StatusRunning {
		t.Fatalf("force finish approval instructions=%v status=%q", instructionTypes(instructions), state.Status)
	}
	resolve := mustInstruction[ResolveBlockedTools](t, instructions)
	if resolve.Payload.BlockedReason != "force_finish" || len(resolve.Payload.ToolsCalling) != 1 {
		t.Fatalf("force finish resolve = %+v", resolve.Payload)
	}
	call := mustInstruction[CallLLM](t, instructions)
	if !call.Payload.StripTools || !call.Payload.ForceFinish {
		t.Fatalf("force finish CallLLM = %+v", call.Payload)
	}
}

func TestStepHumanPromptAndSelect(t *testing.T) {
	state := testRunningState()
	state, instructions, events := Step(state, StepInput{
		Kind:          StepPromptRequest,
		Now:           testNow,
		PromptRequest: &HumanPromptRequest{Prompt: "Name?", Reason: "missing name"},
	})
	prompt := mustInstruction[RequestHumanPrompt](t, instructions)
	if prompt.Payload.Prompt != "Name?" || state.Status != StatusWaitingForHuman || state.PendingPrompt == nil {
		t.Fatalf("prompt request = %+v status=%q", prompt.Payload, state.Status)
	}
	mustEvent[HumanPromptRequiredEvent](t, events)

	state, instructions, events = Step(state, StepInput{
		Kind:        StepHumanPromptResult,
		Now:         testNow,
		HumanPrompt: &HumanPromptResult{Answer: "Lobe"},
	})
	if !hasInstruction[CallLLM](instructions) || state.Status != StatusRunning {
		t.Fatalf("prompt result instructions=%v status=%q", instructionTypes(instructions), state.Status)
	}
	last := state.Messages[len(state.Messages)-1]
	if last.Role != model.RoleUser || last.Content != "Lobe" || last.Metadata["prompt"] != "Name?" {
		t.Fatalf("prompt answer message = %+v", last)
	}
	mustEvent[HumanPromptResolvedEvent](t, events)

	state, instructions, events = Step(state, StepInput{
		Kind: StepSelectRequest,
		Now:  testNow,
		SelectRequest: &HumanSelectRequest{
			Prompt:  "Pick options",
			Multi:   true,
			Options: []model.SelectOption{{Label: "A", Value: "a"}, {Label: "B", Value: "b"}},
		},
	})
	selectRequest := mustInstruction[RequestHumanSelect](t, instructions)
	if len(selectRequest.Payload.Options) != 2 || !selectRequest.Payload.Multi ||
		state.Status != StatusWaitingForHuman || state.PendingSelect == nil {
		t.Fatalf("select request = %+v status=%q", selectRequest.Payload, state.Status)
	}
	mustEvent[HumanSelectRequiredEvent](t, events)

	state, instructions, events = Step(state, StepInput{
		Kind:        StepHumanSelectResult,
		Now:         testNow,
		HumanSelect: &HumanSelectResult{Selected: []string{"a", "b"}, Custom: "extra"},
	})
	if !hasInstruction[CallLLM](instructions) || state.Status != StatusRunning {
		t.Fatalf("select result instructions=%v status=%q", instructionTypes(instructions), state.Status)
	}
	last = state.Messages[len(state.Messages)-1]
	if last.Content != "a, b\nextra" || last.Metadata["multi"] != true {
		t.Fatalf("select answer message = %+v", last)
	}
	mustEvent[HumanSelectResolvedEvent](t, events)
}

func TestStepCompressionLifecycle(t *testing.T) {
	state := testRunningState()
	state.CompressionConfig = &CompressionBudget{
		MaxWindowTokens:       1000,
		ThresholdRatio:        0.5,
		KeepRecentTokens:      100,
		MinCompressibleTokens: 50,
	}

	state, instructions, events := Step(state, StepInput{
		Kind: StepCompressionRequired,
		Now:  testNow,
		CompressionRequired: &CompressionRequest{
			CurrentTokenCount: 600,
			Threshold:         500,
			ExistingSummary:   "prior summary",
			KeepRecentTokens:  100,
			CheapModelOnly:    true,
		},
	})
	compress := mustInstruction[CompressContext](t, instructions)
	if compress.Payload.CurrentTokenCount != 600 || compress.Payload.Threshold != 500 ||
		compress.Payload.ExistingSummary != "prior summary" || !compress.Payload.CheapModelOnly ||
		state.Compression == nil || !state.Compression.Pending {
		t.Fatalf("compress instruction = %+v state=%+v", compress.Payload, state.Compression)
	}
	mustEvent[CompressionRequiredEvent](t, events)

	compressedMessages := []model.Message{
		{ID: "summary_1", Role: model.RoleCompressedGroup, Content: "compressed summary"},
		{ID: "user_2", Role: model.RoleUser, Content: "latest"},
	}
	state, instructions, events = Step(state, StepInput{
		Kind: StepCompressionResult,
		Now:  testNow,
		CompressionResult: &CompressionResult{
			Messages:          compressedMessages,
			Summary:           "compressed summary",
			CurrentTokenCount: 90,
		},
	})
	call := mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget != nil {
		t.Fatalf("post-compression CallLLM should suppress the budget once: %+v", call.Payload.CompressionBudget)
	}
	if state.Compression == nil || state.Compression.Pending || !state.Compression.Triggered ||
		state.Compression.CompressionCount != 1 || state.Compression.LastSummary != "compressed summary" ||
		len(state.Messages) != 2 {
		t.Fatalf("post-compression state = %+v messages=%d", state.Compression, len(state.Messages))
	}
	completed := mustEvent[CompressionCompletedEvent](t, events)
	if completed.Skipped || completed.CompressedMessages != 2 {
		t.Fatalf("compression completed event = %+v", completed)
	}

	// A later CallLLM (here triggered by a blocked tool resolution) sees the
	// compression budget again and carries the existing summary.
	state, instructions, _ = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			BlockedTools: []BlockedTool{{
				ToolCall: model.ToolCall{ID: "blocked_1"},
				Reason:   "policy",
			}},
		},
	})
	call = mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget == nil ||
		call.Payload.CompressionBudget.ExistingSummary != "compressed summary" {
		t.Fatalf("next CallLLM budget = %+v", call.Payload.CompressionBudget)
	}

	skipped := testRunningState()
	skipped, _, _ = Step(skipped, StepInput{
		Kind:                StepCompressionRequired,
		Now:                 testNow,
		CompressionRequired: &CompressionRequest{CurrentTokenCount: 600},
	})
	skipped, instructions, events = Step(skipped, StepInput{
		Kind: StepCompressionResult,
		Now:  testNow,
		CompressionResult: &CompressionResult{
			Skipped: true, CurrentTokenCount: 600,
		},
	})
	call = mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget != nil {
		t.Fatalf("skipped compression should suppress budget: %+v", call.Payload.CompressionBudget)
	}
	if event := mustEvent[CompressionCompletedEvent](t, events); !event.Skipped {
		t.Fatalf("skipped event = %+v", event)
	}

	failed := testRunningState()
	failed, _, _ = Step(failed, StepInput{
		Kind:                StepCompressionRequired,
		Now:                 testNow,
		CompressionRequired: &CompressionRequest{CurrentTokenCount: 600},
	})
	failed, instructions, events = Step(failed, StepInput{
		Kind:              StepCompressionResult,
		Now:               testNow,
		CompressionResult: &CompressionResult{Error: "summarizer unavailable"},
	})
	call = mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget != nil {
		t.Fatalf("failed compression should suppress budget: %+v", call.Payload.CompressionBudget)
	}
	if failed.Compression == nil || failed.Compression.LastError != "summarizer unavailable" {
		t.Fatalf("failed compression state = %+v", failed.Compression)
	}
	mustEvent[CompressionFailedEvent](t, events)

	forced := testRunningState()
	forced.MaxSteps = 1
	forced.StepCount = 1
	forced, instructions, _ = Step(forced, StepInput{
		Kind:                StepCompressionRequired,
		Now:                 testNow,
		CompressionRequired: &CompressionRequest{CurrentTokenCount: 600},
	})
	if hasInstruction[CompressContext](instructions) || !hasInstruction[CallLLM](instructions) ||
		!forced.ForceFinish {
		t.Fatalf("force-finish compression instructions=%v force=%v", instructionTypes(instructions), forced.ForceFinish)
	}
	call = mustInstruction[CallLLM](t, instructions)
	if !call.Payload.StripTools || !call.Payload.ForceFinish {
		t.Fatalf("force-finish compression CallLLM = %+v", call.Payload)
	}
}

func TestStepCostLimit(t *testing.T) {
	stop := testRunningState()
	stop.CostLimit = &CostLimit{MaxTotalCostMicroUSD: 100, OnExceeded: CostLimitActionStop}
	stop, instructions, events := Step(stop, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			Content:            "expensive",
			Usage:              model.Usage{CostMicroUSD: 250},
		},
	})
	if stop.Status != StatusDone {
		t.Fatalf("cost stop status = %q", stop.Status)
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonCostLimitExceeded {
		t.Fatalf("cost stop finish = %+v", finish.Payload)
	}
	done := mustEvent[DoneEvent](t, events)
	if done.Reason != FinishReasonCostLimitExceeded {
		t.Fatalf("cost stop done event = %+v", done)
	}

	interrupt := testRunningState()
	interrupt.CostLimit = &CostLimit{MaxTotalCostMicroUSD: 100, OnExceeded: CostLimitActionInterrupt}
	interrupt, instructions, events = Step(interrupt, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_2", Usage: model.Usage{CostMicroUSD: 250}},
	})
	if interrupt.Status != StatusInterrupted || interrupt.Interruption == nil ||
		interrupt.Interruption.Reason != "cost_limit_exceeded" ||
		!interrupt.Interruption.CanResume {
		t.Fatalf("cost interrupt state = %+v", interrupt)
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonCostLimitExceeded {
		t.Fatalf("cost interrupt finish = %+v", finish.Payload)
	}
	mustEvent[InterruptedEvent](t, events)

	warn := testRunningState()
	warn.CostLimit = &CostLimit{MaxTotalCostMicroUSD: 100, OnExceeded: CostLimitActionWarn}
	warn, instructions, events = Step(warn, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_2", Content: "ok", Usage: model.Usage{CostMicroUSD: 250}},
	})
	if warn.Status != StatusDone {
		t.Fatalf("warn status = %q", warn.Status)
	}
	warnEvent := mustEvent[BudgetExceededEvent](t, events)
	if warnEvent.Budget != "cost_limit" || warnEvent.Action != CostLimitActionWarn {
		t.Fatalf("warn event = %+v", warnEvent)
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonCompleted {
		t.Fatalf("warn should continue to completion, got %+v", finish.Payload)
	}
}

type allTransports struct {
	LLMTransport
	ToolDispatcher
	SubAgentDispatcher
	ContextBuilder
	OperationStore
	StreamSink
	Clock
	ApprovalTransport
	BillingTransport
}

var (
	_ LLMTransport       = allTransports{}
	_ ToolDispatcher     = allTransports{}
	_ SubAgentDispatcher = allTransports{}
	_ ContextBuilder     = allTransports{}
	_ OperationStore     = allTransports{}
	_ StreamSink         = allTransports{}
	_ Clock              = allTransports{}
	_ ApprovalTransport  = allTransports{}
	_ BillingTransport   = allTransports{}
	_                    = agentcontext.CompressionInput{}
)

func TestRuntimeTransportsValidate(t *testing.T) {
	emptyErr := (RuntimeTransports{}).Validate()
	if emptyErr == nil {
		t.Fatal("empty RuntimeTransports should fail validation")
	}
	for _, name := range []string{
		"LLM", "Tools", "SubAgents", "Context", "Store",
		"Events", "Clock", "Approvals", "Billing",
	} {
		if !strings.Contains(emptyErr.Error(), name) {
			t.Errorf("validation error %q missing %s", emptyErr.Error(), name)
		}
	}

	all := allTransports{}
	transports := RuntimeTransports{
		LLM:       all,
		Tools:     all,
		SubAgents: all,
		Context:   all,
		Store:     all,
		Events:    all,
		Clock:     all,
		Approvals: all,
		Billing:   all,
	}
	if err := transports.Validate(); err != nil {
		t.Fatalf("complete RuntimeTransports should validate: %v", err)
	}
}

var _ = time.Second
