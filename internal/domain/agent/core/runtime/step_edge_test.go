package runtime

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

func TestStepRawUnresolvedToolFeedback(t *testing.T) {
	state := testRunningState()
	var instructions []Instruction
	for round := 1; round <= 3; round++ {
		state, instructions, _ = Step(state, StepInput{
			Kind: StepLLMResult,
			Now:  testNow,
			LLM: &LLMResult{
				AssistantMessageID:  fmt.Sprintf("assistant_%d", round),
				RawToolCallCount:    1,
				UnresolvedToolNames: []string{"missing____tool"},
			},
		})
		resolve := mustInstruction[ResolveBlockedTools](t, instructions)
		if !resolve.Payload.UnresolvedToolNames ||
			resolve.Payload.BlockedReason != "unresolved_tool_name" ||
			!strings.Contains(resolve.Payload.BlockedContent, "missing____tool") {
			t.Fatalf("round %d resolve payload = %+v", round, resolve.Payload)
		}
		if state.UnresolvedToolFeedbackRounds != round {
			t.Fatalf("round %d feedback rounds = %d", round, state.UnresolvedToolFeedbackRounds)
		}
		if round <= MaxUnresolvedToolFeedbackRounds {
			if state.Status != StatusRunning || !hasInstruction[CallLLM](instructions) ||
				hasInstruction[Finish](instructions) {
				t.Fatalf("round %d should retry: status=%q instructions=%v",
					round, state.Status, instructionTypes(instructions))
			}
			continue
		}
		finish := mustInstruction[Finish](t, instructions)
		if finish.Payload.Reason != FinishReasonToolNameUnresolved || state.Status != StatusDone {
			t.Fatalf("round %d finish = %+v status=%q", round, finish.Payload, state.Status)
		}
	}
}

func TestStepToolsBatchDeferredStopAndQueued(t *testing.T) {
	waiting := func() AgentState {
		state := testRunningState()
		state.Status = StatusWaitingForAsyncTool
		state.PendingTools = []model.ToolCall{
			{ID: "c1", Identifier: "tool"},
			{ID: "c2", Identifier: "tool"},
		}
		return state
	}

	deferred := waiting()
	deferred, instructions, events := Step(deferred, StepInput{
		Kind:  StepToolsBatchResult,
		Now:   testNow,
		Tools: &ToolsBatchResult{Deferred: true},
	})
	if len(instructions) != 0 || deferred.Status != StatusWaitingForAsyncTool ||
		len(deferred.PendingTools) != 2 {
		t.Fatalf("deferred batch changed state: %+v", deferred)
	}
	if event := mustEvent[ToolResultsEvent](t, events); !event.Deferred {
		t.Fatalf("deferred event = %+v", event)
	}

	partial := deferred
	partial, instructions, _ = Step(partial, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c1", Deferred: true},
			{ToolCallID: "c2", Content: "done c2", Success: true},
		}},
	})
	if len(instructions) != 0 || partial.Status != StatusWaitingForAsyncTool ||
		len(partial.PendingTools) != 1 || partial.PendingTools[0].ID != "c1" ||
		!hasToolMessage(partial, "done c2") {
		t.Fatalf("partial tool batch state = %+v", partial)
	}

	partial, instructions, _ = Step(partial, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c1", Content: "done c1", Success: true},
		}},
	})
	if !hasInstruction[CallLLM](instructions) || partial.Status != StatusRunning {
		t.Fatalf("completed batch instructions=%v status=%q", instructionTypes(instructions), partial.Status)
	}

	stop := waiting()
	stop, instructions, events = Step(stop, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c1", Content: "stop requested", Success: true, Stop: true, FinishReason: FinishReasonAgentDecision},
			{ToolCallID: "c2", Content: "ignored", Success: true},
		}},
	})
	if stop.Status != StatusDone {
		t.Fatalf("stop status = %q", stop.Status)
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonAgentDecision {
		t.Fatalf("stop finish = %+v", finish.Payload)
	}
	mustEvent[DoneEvent](t, events)

	queued := waiting()
	queued, instructions, events = Step(queued, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{
			Results: []ToolExecutionResult{
				{ToolCallID: "c1", Success: true, Content: "ok"},
				{ToolCallID: "c2", Success: true, Content: "ok"},
			},
			HasQueuedMessages: true,
		},
	})
	if queued.Status != StatusDone {
		t.Fatalf("queued status = %q", queued.Status)
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonQueuedMessageInterrupt {
		t.Fatalf("queued finish = %+v", finish.Payload)
	}
	mustEvent[DoneEvent](t, events)

	withSubAgent := waiting()
	withSubAgent, instructions, events = Step(withSubAgent, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{
				ToolCallID:    "c1",
				Content:       "spawned",
				Success:       true,
				SubAgentTasks: []model.SubAgentTask{{ID: "t1", Instruction: "do"}},
			},
			{ToolCallID: "c2", Content: "ok", Success: true},
		}},
	})
	if !hasInstruction[ExecSubAgents](instructions) ||
		withSubAgent.Status != StatusWaitingForAsyncTool ||
		len(withSubAgent.PendingSubAgents) != 1 ||
		withSubAgent.PendingSubAgentBatchTotal != 1 {
		t.Fatalf("tool-produced subagents instructions=%v state=%+v",
			instructionTypes(instructions), withSubAgent)
	}
	mustEvent[SubAgentsDispatchedEvent](t, events)
}

func TestStepToolsBatchForceFinishClearsDeferredWork(t *testing.T) {
	state := testRunningState()
	state.Status = StatusWaitingForAsyncTool
	state.MaxSteps = 1
	state.StepCount = 1
	state.PendingTools = []model.ToolCall{{ID: "c1"}}
	deferredApproval := NewRequestHumanApprove(RequestHumanApprovePayload{
		ParentMessageID:     "assistant_1",
		PendingToolsCalling: []model.ToolCall{{ID: "c2"}},
	})
	state.DeferredHumanApproval = &deferredApproval
	state.DeferredSubAgents = []model.SubAgentTask{{ID: "t1", Instruction: "later"}}

	var instructions []Instruction
	state, instructions, _ = Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{{
			ToolCallID: "c1", Content: "finished", Success: true,
		}}},
	})
	if !state.ForceFinish || state.ForceFinishReason != ForceFinishReasonStepLimit {
		t.Fatalf("force finish = %v reason=%q", state.ForceFinish, state.ForceFinishReason)
	}
	if state.DeferredHumanApproval != nil || len(state.DeferredSubAgents) != 0 ||
		len(state.PendingSubAgents) != 0 {
		t.Fatalf("deferred work not cleared: %+v", state)
	}
	call := mustInstruction[CallLLM](t, instructions)
	if !call.Payload.StripTools || !call.Payload.ForceFinish {
		t.Fatalf("force finish CallLLM = %+v", call.Payload)
	}
}

func TestStepCompressionLegacySystemSummary(t *testing.T) {
	state := testRunningState()
	state.Messages = []model.Message{
		{
			ID:       "sys_summary",
			Role:     model.RoleSystem,
			Content:  "legacy summary",
			Metadata: map[string]any{"compressionSummary": true},
		},
		{ID: "user_1", Role: model.RoleUser, Content: "hello"},
	}
	state.CompressionConfig = &CompressionBudget{MaxWindowTokens: 4096, ThresholdRatio: 0.5}

	state, instructions, _ := Step(state, StepInput{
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
	call := mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget == nil ||
		call.Payload.CompressionBudget.ExistingSummary != "legacy summary" {
		t.Fatalf("legacy summary budget = %+v", call.Payload.CompressionBudget)
	}
}

func TestStepLLMResultValidation(t *testing.T) {
	cases := []struct {
		name string
		llm  *LLMResult
	}{
		{
			name: "duplicate tool call id",
			llm: &LLMResult{ToolCalls: []model.ToolCall{
				{ID: "dup"}, {ID: "dup"},
			}},
		},
		{
			name: "duplicate approval id",
			llm: &LLMResult{
				ToolCalls:     []model.ToolCall{{ID: "c1"}},
				ApprovalTools: []model.ToolCall{{ID: "c1"}, {ID: "c1"}},
			},
		},
		{
			name: "approval and blocked conflict",
			llm: &LLMResult{
				ToolCalls:     []model.ToolCall{{ID: "c1"}},
				ApprovalTools: []model.ToolCall{{ID: "c1"}},
				BlockedTools:  []BlockedTool{{ToolCall: model.ToolCall{ID: "c1"}}},
			},
		},
		{
			name: "duplicate blocked id",
			llm: &LLMResult{BlockedTools: []BlockedTool{
				{ToolCall: model.ToolCall{ID: "b1"}},
				{ToolCall: model.ToolCall{ID: "b1"}},
			}},
		},
		{
			name: "negative raw tool call count",
			llm:  &LLMResult{RawToolCallCount: -1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := testRunningState()
			before := mustMarshalRuntime(t, state)
			next, instructions, events := Step(state, StepInput{
				Kind: StepLLMResult,
				Now:  testNow,
				LLM:  tc.llm,
			})
			if len(instructions) != 0 {
				t.Fatalf("instructions = %v", instructionTypes(instructions))
			}
			if code := mustEvent[ErrorEvent](t, events).Code; code != "invalid_input" {
				t.Fatalf("error code = %q", code)
			}
			if string(before) != string(mustMarshalRuntime(t, next)) {
				t.Fatal("invalid LLM result mutated state")
			}
		})
	}
}

func TestStepPayloadValidation(t *testing.T) {
	kinds := []StepKind{
		StepCompressionRequired,
		StepHumanPromptResult,
		StepHumanSelectResult,
		StepSubAgentResult,
		StepError,
		StepPromptRequest,
		StepSelectRequest,
	}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			state := testRunningState()
			input := StepInput{Kind: kind, Now: testNow}
			_, instructions, events := Step(state, input)
			if len(instructions) != 0 {
				t.Fatalf("instructions = %v", instructionTypes(instructions))
			}
			if code := mustEvent[ErrorEvent](t, events).Code; code != "invalid_input" {
				t.Fatalf("error code = %q", code)
			}
		})
	}
}

func TestStepCanonicalizesEmptyToolCallIDs(t *testing.T) {
	state := testRunningState()
	state, instructions, _ := Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			ToolCalls: []model.ToolCall{
				{Identifier: "tool", APIName: "one"},
				{Identifier: "tool", APIName: "two"},
			},
		},
	})
	batch := mustInstruction[CallToolsBatch](t, instructions)
	if len(batch.Payload.ToolsCalling) != 2 {
		t.Fatalf("batch = %+v", batch.Payload)
	}
	if batch.Payload.ToolsCalling[0].ID == "" || batch.Payload.ToolsCalling[1].ID == "" ||
		batch.Payload.ToolsCalling[0].ID == batch.Payload.ToolsCalling[1].ID {
		t.Fatalf("empty tool call IDs not canonicalized: %+v", batch.Payload.ToolsCalling)
	}
}

func TestInstructionStatusAndEventHelpers(t *testing.T) {
	for _, typ := range []InstructionType{
		InstructionCallLLM,
		InstructionCallToolsBatch,
		InstructionCompressContext,
		InstructionRequestHumanApprove,
		InstructionRequestHumanPrompt,
		InstructionRequestHumanSelect,
		InstructionExecSubAgents,
		InstructionResolveBlockedTools,
		InstructionFinish,
	} {
		if !typ.IsValid() {
			t.Errorf("instruction type %q should be valid", typ)
		}
	}
	if InstructionType("bogus").IsValid() {
		t.Fatal("bogus instruction type should be invalid")
	}

	for _, status := range []Status{StatusDone, StatusError, StatusInterrupted} {
		if !status.IsTerminal() {
			t.Errorf("status %q should be terminal", status)
		}
	}
	for _, status := range []Status{StatusIdle, StatusRunning, StatusWaitingForHuman} {
		if status.IsTerminal() {
			t.Errorf("status %q should not be terminal", status)
		}
	}

	_, _, events := Step(NewState("op_time", testNow.Add(-1)), StepInput{Kind: StepInit, Now: testNow})
	if len(events) != 1 || !events[0].OccurredAt().Equal(testNow) {
		t.Fatalf("event time = %v", events)
	}

	state := AgentState{Messages: []model.Message{
		{ID: "sys", Role: model.RoleSystem},
		{ID: "user", Role: model.RoleUser},
		{ID: "assistant", Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1"}}},
		{ID: "tool", Role: model.RoleTool, ToolCallID: "c1"},
	}}
	if got := state.LLMParentMessageID(); got != "assistant" {
		t.Fatalf("LLMParentMessageID = %q, want assistant", got)
	}
	if got := (AgentState{}).LLMParentMessageID(); got != "" {
		t.Fatalf("empty LLMParentMessageID = %q", got)
	}

	var nilCancel *CancelSignal
	if !nilCancel.Resumable() {
		t.Fatal("nil cancel should default to resumable")
	}
	if !(&CancelSignal{}).Resumable() {
		t.Fatal("omitted CanResume should default to true")
	}
	if (&CancelSignal{CanResume: boolPointer(false)}).Resumable() {
		t.Fatal("explicit CanResume=false should disable resume")
	}
}

func TestStepWaitingForClientAndMismatchedHumanPayloads(t *testing.T) {
	waitingClient := testRunningState()
	waitingClient.Status = StatusWaitingForClient
	next, instructions, events := Step(waitingClient, StepInput{
		Kind:   StepResume,
		Now:    testNow,
		Resume: &ResumeSignal{Reason: "device reconnected"},
	})
	if next.Status != StatusRunning || !hasInstruction[CallLLM](instructions) {
		t.Fatalf("client resume status=%q instructions=%v", next.Status, instructionTypes(instructions))
	}
	if got := eventTypes(events); !reflect.DeepEqual(got, []EventType{EventStepStarted, EventResumed}) {
		t.Fatalf("client resume events = %v", got)
	}

	invalid := []StepInput{
		{Kind: StepUserInput, Now: testNow, UserMessage: &model.Message{Role: model.RoleUser, Content: "x"}},
	}
	for _, input := range invalid {
		_, instructions, events := Step(waitingClient, input)
		if len(instructions) != 0 || mustEvent[ErrorEvent](t, events).Code != "invalid_state_transition" {
			t.Fatalf("waiting_for_client accepted %+v", input)
		}
	}

	waitingHuman := testRunningState()
	waitingHuman.Status = StatusWaitingForHuman
	_, instructions, events = Step(waitingHuman, StepInput{
		Kind:        StepHumanPromptResult,
		Now:         testNow,
		HumanPrompt: &HumanPromptResult{Answer: "x"},
	})
	if len(instructions) != 0 || mustEvent[ErrorEvent](t, events).Code != "invalid_state_transition" {
		t.Fatalf("human prompt accepted without pending prompt: %v", instructionTypes(instructions))
	}
	_, instructions, events = Step(waitingHuman, StepInput{
		Kind:        StepHumanSelectResult,
		Now:         testNow,
		HumanSelect: &HumanSelectResult{Selected: []string{"a"}},
	})
	if len(instructions) != 0 || mustEvent[ErrorEvent](t, events).Code != "invalid_state_transition" {
		t.Fatalf("human select accepted without pending select: %v", instructionTypes(instructions))
	}
}
