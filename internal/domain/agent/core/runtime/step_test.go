package runtime

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

var testNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func testRunningState() AgentState {
	state := NewState("op_test", testNow.Add(-time.Minute))
	state.AgentID = "agent_1"
	state.TopicID = "topic_1"
	state.Model = "gpt-test"
	state.Provider = "openai"
	state.Status = StatusRunning
	state.StepCount = 1
	state.Messages = []model.Message{
		{ID: "user_1", Role: model.RoleUser, Content: "hello"},
		{ID: "assistant_1", Role: model.RoleAssistant, Content: "working"},
	}
	return state
}

func boolPointer(value bool) *bool { return &value }

func intPointer(value int) *int { return &value }

func instructionTypes(instructions []Instruction) []InstructionType {
	types := make([]InstructionType, 0, len(instructions))
	for _, instruction := range instructions {
		types = append(types, instruction.InstructionType())
	}
	return types
}

func eventTypes(events []DomainEvent) []EventType {
	types := make([]EventType, 0, len(events))
	for _, event := range events {
		types = append(types, event.EventType())
	}
	return types
}

func hasInstruction[T Instruction](instructions []Instruction) bool {
	for _, instruction := range instructions {
		if _, ok := instruction.(T); ok {
			return true
		}
	}
	return false
}

func mustInstruction[T Instruction](t *testing.T, instructions []Instruction) T {
	t.Helper()
	var zero T
	for _, instruction := range instructions {
		if typed, ok := instruction.(T); ok {
			return typed
		}
	}
	t.Fatalf("instruction %T not found; got %v", zero, instructionTypes(instructions))
	return zero
}

func mustEvent[T DomainEvent](t *testing.T, events []DomainEvent) T {
	t.Helper()
	var zero T
	for _, event := range events {
		if typed, ok := event.(T); ok {
			return typed
		}
	}
	t.Fatalf("event %T not found; got %v", zero, eventTypes(events))
	return zero
}

func mustMarshalRuntime(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return encoded
}

func TestStepInitAndUserInput(t *testing.T) {
	state := NewState("op_init", testNow.Add(-time.Minute))
	state.Model = "gpt-test"
	state.Provider = "openai"

	userMessage := model.Message{ID: "u1", Role: model.RoleUser, Content: "hi"}
	next, instructions, events := Step(state, StepInput{
		Kind:        StepInit,
		Now:         testNow,
		UserMessage: &userMessage,
	})
	if next.Status != StatusRunning || next.StepCount != 1 {
		t.Fatalf("init state = status %q step %d", next.Status, next.StepCount)
	}
	if len(next.Messages) != 1 || next.Messages[0].ID != "u1" {
		t.Fatalf("init messages = %+v", next.Messages)
	}
	call := mustInstruction[CallLLM](t, instructions)
	if call.Payload.ParentMessageID != "u1" || len(call.Payload.Messages) != 1 {
		t.Fatalf("init CallLLM payload = %+v", call.Payload)
	}
	if call.Payload.StripTools || call.Payload.ForceFinish {
		t.Fatalf("init should not force finish: %+v", call.Payload)
	}
	if got := eventTypes(events); !reflect.DeepEqual(got, []EventType{EventStepStarted}) {
		t.Fatalf("init events = %v", got)
	}

	nextUser := model.Message{ID: "u2", Role: model.RoleUser, Content: "follow up"}
	next, instructions, _ = Step(next, StepInput{
		Kind:        StepUserInput,
		Now:         testNow.Add(time.Second),
		UserMessage: &nextUser,
	})
	if next.StepCount != 2 || len(next.Messages) != 2 {
		t.Fatalf("user input state = step %d messages %d", next.StepCount, len(next.Messages))
	}
	call = mustInstruction[CallLLM](t, instructions)
	if call.Payload.ParentMessageID != "u2" || len(call.Payload.Messages) != 2 {
		t.Fatalf("user input CallLLM payload = %+v", call.Payload)
	}

	// Replaying the same user message id must not duplicate the row.
	next, _, _ = Step(next, StepInput{
		Kind:        StepUserInput,
		Now:         testNow.Add(2 * time.Second),
		UserMessage: &nextUser,
	})
	if len(next.Messages) != 2 {
		t.Fatalf("duplicate user message added: %d", len(next.Messages))
	}
}

func TestStepAllNineInstructionTypes(t *testing.T) {
	state := testRunningState()
	state.CompressionConfig = &CompressionBudget{
		MaxWindowTokens:  1000,
		ThresholdRatio:   0.5,
		KeepRecentTokens: 50,
	}
	seen := make(map[InstructionType]bool)
	record := func(instructions []Instruction) {
		for _, instruction := range instructions {
			seen[instruction.InstructionType()] = true
		}
	}

	state, instructions, events := Step(state, StepInput{
		Kind:          StepPromptRequest,
		Now:           testNow,
		PromptRequest: &HumanPromptRequest{Prompt: "What next?", Reason: "need input"},
	})
	record(instructions)
	promptInstruction := mustInstruction[RequestHumanPrompt](t, instructions)
	if promptInstruction.Payload.Prompt != "What next?" || state.Status != StatusWaitingForHuman {
		t.Fatalf("prompt request = %+v status=%q", promptInstruction.Payload, state.Status)
	}
	if !strings.Contains(string(mustMarshalRuntime(t, events)), `"human_prompt_required"`) {
		t.Fatalf("missing human_prompt_required event: %v", eventTypes(events))
	}

	state, instructions, _ = Step(state, StepInput{
		Kind:        StepHumanPromptResult,
		Now:         testNow,
		HumanPrompt: &HumanPromptResult{Answer: "next step"},
	})
	record(instructions)
	call := mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget == nil {
		t.Fatal("expected compression budget on normal CallLLM")
	}
	if state.Messages[len(state.Messages)-1].Content != "next step" {
		t.Fatalf("prompt answer not appended: %+v", state.Messages)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind:          StepSelectRequest,
		Now:           testNow,
		SelectRequest: &HumanSelectRequest{Prompt: "Pick", Multi: true, Options: []model.SelectOption{{Label: "A", Value: "a"}}},
	})
	record(instructions)
	selectInstruction := mustInstruction[RequestHumanSelect](t, instructions)
	if len(selectInstruction.Payload.Options) != 1 || state.Status != StatusWaitingForHuman {
		t.Fatalf("select request = %+v status=%q", selectInstruction.Payload, state.Status)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind:        StepHumanSelectResult,
		Now:         testNow,
		HumanSelect: &HumanSelectResult{Selected: []string{"a"}},
	})
	record(instructions)
	if state.Messages[len(state.Messages)-1].Content != "a" {
		t.Fatalf("select answer not appended: %+v", state.Messages)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			Content:            "calling tools",
			ToolCalls: []model.ToolCall{
				{ID: "c1", Identifier: "tool", APIName: "one"},
				{ID: "c2", Identifier: "tool", APIName: "two"},
			},
			ApprovalTools: []model.ToolCall{{ID: "c2", Identifier: "tool", APIName: "two"}},
			Usage:         model.Usage{LLMCalls: 1, PromptTokens: 10, CostMicroUSD: 5},
		},
	})
	record(instructions)
	toolBatch := mustInstruction[CallToolsBatch](t, instructions)
	if len(toolBatch.Payload.ToolsCalling) != 1 || toolBatch.Payload.ToolsCalling[0].ID != "c1" {
		t.Fatalf("executable tool batch = %+v", toolBatch.Payload)
	}
	if state.Status != StatusWaitingForAsyncTool || state.DeferredHumanApproval == nil {
		t.Fatalf("expected deferred approval, status=%q deferred=%v", state.Status, state.DeferredHumanApproval)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c1", Content: "tool one result", Success: true},
		}},
	})
	record(instructions)
	approval := mustInstruction[RequestHumanApprove](t, instructions)
	if len(approval.Payload.PendingToolsCalling) != 1 ||
		approval.Payload.PendingToolsCalling[0].ID != "c2" ||
		state.Status != StatusWaitingForHuman {
		t.Fatalf("approval instruction = %+v status=%q", approval.Payload, state.Status)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepHumanApproveResult,
		Now:  testNow,
		HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{
			{ToolCallID: "c2", Action: ApprovalActionApprove},
		}},
	})
	record(instructions)
	if batch := mustInstruction[CallToolsBatch](t, instructions); len(batch.Payload.ToolsCalling) != 1 {
		t.Fatalf("approved tool batch = %+v", batch.Payload)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c2", Content: "tool two result", Success: true},
		}},
	})
	record(instructions)
	mustInstruction[CallLLM](t, instructions)

	state, instructions, _ = Step(state, StepInput{
		Kind: StepCompressionRequired,
		Now:  testNow,
		CompressionRequired: &CompressionRequest{
			CurrentTokenCount: 900,
			Threshold:         500,
			ExistingSummary:   "old summary",
			KeepRecentTokens:  100,
		},
	})
	record(instructions)
	compress := mustInstruction[CompressContext](t, instructions)
	if compress.Payload.CurrentTokenCount != 900 || compress.Payload.ExistingSummary != "old summary" {
		t.Fatalf("compress instruction = %+v", compress.Payload)
	}

	compressedMessages := model.CloneMessages(state.Messages)
	compressedMessages = append(compressedMessages, model.Message{
		ID:      "summary_1",
		Role:    model.RoleCompressedGroup,
		Content: "compressed summary",
	})
	state, instructions, _ = Step(state, StepInput{
		Kind: StepCompressionResult,
		Now:  testNow,
		CompressionResult: &CompressionResult{
			Messages:          compressedMessages,
			Summary:           "compressed summary",
			CurrentTokenCount: 120,
		},
	})
	record(instructions)
	call = mustInstruction[CallLLM](t, instructions)
	if call.Payload.CompressionBudget != nil {
		t.Fatalf("post-compression CallLLM should suppress budget once: %+v", call.Payload.CompressionBudget)
	}
	if state.Compression == nil || !state.Compression.Triggered || state.Compression.CompressionCount != 1 {
		t.Fatalf("compression state = %+v", state.Compression)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_3",
			BlockedTools: []BlockedTool{{
				ToolCall: model.ToolCall{ID: "blocked_1", Identifier: "tool", APIName: "bad"},
				Content:  "blocked by policy",
				Reason:   "policy",
			}},
		},
	})
	record(instructions)
	if !hasInstruction[ResolveBlockedTools](instructions) || !hasInstruction[CallLLM](instructions) {
		t.Fatalf("blocked tool instructions = %v", instructionTypes(instructions))
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_4",
			SubAgentTasks: []model.SubAgentTask{
				{ID: "sa1", Instruction: "do a"},
				{ID: "sa2", Instruction: "do b"},
			},
		},
	})
	record(instructions)
	exec := mustInstruction[ExecSubAgents](t, instructions)
	if len(exec.Payload.Tasks) != 2 || state.Status != StatusWaitingForAsyncTool {
		t.Fatalf("sub-agent instruction = %+v status=%q", exec.Payload, state.Status)
	}

	state, instructions, _ = Step(state, StepInput{
		Kind: StepSubAgentResult,
		Now:  testNow,
		SubAgents: &SubAgentsResult{Results: []SubAgentExecutionResult{
			{TaskID: "sa1", Status: "completed", Result: "a done"},
			{TaskID: "sa2", Status: "completed", Result: "b done"},
		}},
	})
	record(instructions)
	mustInstruction[CallLLM](t, instructions)

	state, instructions, events = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_5", Content: "final answer"},
	})
	record(instructions)
	finish := mustInstruction[Finish](t, instructions)
	if finish.Payload.Reason != FinishReasonCompleted || state.Status != StatusDone {
		t.Fatalf("finish = %+v status=%q", finish.Payload, state.Status)
	}
	if !strings.Contains(string(mustMarshalRuntime(t, events)), `"done"`) {
		t.Fatalf("missing done event: %v", eventTypes(events))
	}

	allTypes := []InstructionType{
		InstructionCallLLM,
		InstructionCallToolsBatch,
		InstructionCompressContext,
		InstructionRequestHumanApprove,
		InstructionRequestHumanPrompt,
		InstructionRequestHumanSelect,
		InstructionExecSubAgents,
		InstructionResolveBlockedTools,
		InstructionFinish,
	}
	for _, instructionType := range allTypes {
		if !seen[instructionType] {
			t.Errorf("instruction type %q was never emitted", instructionType)
		}
	}
}

func TestStepMaxStepsForceFinishAfterInFlightTools(t *testing.T) {
	state := testRunningState()
	state.MaxSteps = 2
	state.StepCount = 1

	state, instructions, _ := Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			Content:            "calling a tool",
			ToolCalls:          []model.ToolCall{{ID: "c1", Identifier: "tool", APIName: "run"}},
		},
	})
	if state.ForceFinish {
		t.Fatal("force finish set before maxSteps was exceeded")
	}
	if !hasInstruction[CallToolsBatch](instructions) || state.Status != StatusWaitingForAsyncTool {
		t.Fatalf("unexpected tool instruction/state: %v %q", instructionTypes(instructions), state.Status)
	}
	if state.StepCount != 2 {
		t.Fatalf("StepCount = %d, want 2", state.StepCount)
	}

	state, instructions, events := Step(state, StepInput{
		Kind: StepToolsBatchResult,
		Now:  testNow,
		Tools: &ToolsBatchResult{Results: []ToolExecutionResult{
			{ToolCallID: "c1", Content: "completed result", Success: true},
		}},
	})
	if !state.ForceFinish || state.ForceFinishReason != ForceFinishReasonStepLimit {
		t.Fatalf("forceFinish = %v reason=%q", state.ForceFinish, state.ForceFinishReason)
	}
	if !containsToolResultContent(state, "completed result") {
		t.Fatal("in-flight tool result must complete before force finish")
	}
	if got := eventTypes(events); !reflect.DeepEqual(got, []EventType{
		EventStepStarted, EventToolResults, EventForceFinish,
	}) {
		t.Fatalf("event order = %v", got)
	}
	call := mustInstruction[CallLLM](t, instructions)
	if !call.Payload.StripTools || !call.Payload.ForceFinish ||
		call.Payload.ForceFinishReason != ForceFinishReasonStepLimit ||
		call.Payload.SummaryPrompt == "" {
		t.Fatalf("force-finish CallLLM payload = %+v", call.Payload)
	}
	if state.StepCount != 3 {
		t.Fatalf("StepCount = %d, want 3", state.StepCount)
	}

	state, instructions, events = Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_3", Content: "final summary"},
	})
	finish := mustInstruction[Finish](t, instructions)
	if finish.Payload.Reason != FinishReasonMaxStepsCompleted || state.Status != StatusDone {
		t.Fatalf("finish = %+v status=%q", finish.Payload, state.Status)
	}
	if state.StepCount != 3 {
		t.Fatalf("finish step must not count; StepCount = %d, want 3", state.StepCount)
	}
	mustEvent[DoneEvent](t, events)
}

func containsToolResultContent(state AgentState, content string) bool {
	for _, message := range state.Messages {
		if message.Role == model.RoleTool && message.Content == content {
			return true
		}
	}
	return false
}

func TestStepWallClockForceFinish(t *testing.T) {
	state := testRunningState()
	state.TimeLimit = &TimeLimit{Deadline: testNow, TimeoutMs: 1000}

	next, instructions, events := Step(state, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_2", Content: "late"},
	})
	if !next.ForceFinish || next.ForceFinishReason != ForceFinishReasonTimeLimit {
		t.Fatalf("forceFinish = %v reason=%q", next.ForceFinish, next.ForceFinishReason)
	}
	finish := mustInstruction[Finish](t, instructions)
	if finish.Payload.Reason != FinishReasonTimeout || next.Status != StatusDone {
		t.Fatalf("finish = %+v status=%q", finish.Payload, next.Status)
	}
	if !strings.Contains(string(mustMarshalRuntime(t, events)), `"force_finish"`) {
		t.Fatalf("missing force_finish event: %v", eventTypes(events))
	}

	beforeDeadline := testRunningState()
	beforeDeadline.TimeLimit = &TimeLimit{Deadline: testNow.Add(time.Minute), TimeoutMs: 60_000}
	next, instructions, _ = Step(beforeDeadline, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{AssistantMessageID: "assistant_2", Content: "on time"},
	})
	if next.ForceFinish {
		t.Fatal("force finish set before deadline")
	}
	if finish := mustInstruction[Finish](t, instructions); finish.Payload.Reason != FinishReasonCompleted {
		t.Fatalf("finish = %+v", finish.Payload)
	}

	both := testRunningState()
	both.MaxSteps = 1
	both.StepCount = 1
	both.TimeLimit = &TimeLimit{Deadline: testNow.Add(-time.Second), TimeoutMs: 1000}
	next, _, _ = Step(both, StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM:  &LLMResult{Content: "both exceeded"},
	})
	if next.ForceFinishReason != ForceFinishReasonStepLimit {
		t.Fatalf("maxSteps must win over time limit, got %q", next.ForceFinishReason)
	}
}

func TestStepCancelAndResume(t *testing.T) {
	state := testRunningState()
	state.Status = StatusWaitingForAsyncTool
	state.StepCount = 3
	state.PendingTools = []model.ToolCall{
		{ID: "c1", Identifier: "tool"},
		{ID: "c2", Identifier: "tool"},
	}

	canceled, instructions, events := Step(state, StepInput{
		Kind:   StepCancel,
		Now:    testNow,
		Cancel: &CancelSignal{Reason: "user pressed stop", CanResume: boolPointer(true)},
	})
	if canceled.Status != StatusInterrupted || canceled.Interruption == nil ||
		!canceled.Interruption.CanResume || canceled.StepCount != 3 {
		t.Fatalf("canceled state = %+v", canceled)
	}
	if len(canceled.PendingTools) != 0 {
		t.Fatalf("pending tools not cleared: %+v", canceled.PendingTools)
	}
	if got := instructionTypes(instructions); !reflect.DeepEqual(got, []InstructionType{
		InstructionResolveBlockedTools, InstructionFinish,
	}) {
		t.Fatalf("cancel instructions = %v", got)
	}
	resolve := mustInstruction[ResolveBlockedTools](t, instructions)
	if len(resolve.Payload.ToolsCalling) != 2 || resolve.Payload.BlockedReason != "user_aborted" ||
		resolve.Payload.ParentMessageID != "assistant_1" {
		t.Fatalf("cancel resolve payload = %+v", resolve.Payload)
	}
	finish := mustInstruction[Finish](t, instructions)
	if finish.Payload.Reason != FinishReasonUserAborted {
		t.Fatalf("cancel finish = %+v", finish.Payload)
	}
	if got := eventTypes(events); !reflect.DeepEqual(got, []EventType{EventInterrupted}) {
		t.Fatalf("cancel events = %v", got)
	}

	resumed, instructions, events := Step(canceled, StepInput{
		Kind:   StepResume,
		Now:    testNow.Add(time.Second),
		Resume: &ResumeSignal{Reason: "try again"},
	})
	if resumed.Status != StatusRunning || resumed.Interruption != nil || resumed.StepCount != 4 {
		t.Fatalf("resumed state = %+v", resumed)
	}
	if got := eventTypes(events); !reflect.DeepEqual(got, []EventType{EventStepStarted, EventResumed}) {
		t.Fatalf("resume events = %v", got)
	}
	resumedEvent := mustEvent[ResumedEvent](t, events)
	if resumedEvent.ResumedFromStep != 3 || resumedEvent.Reason != "try again" {
		t.Fatalf("resumed event = %+v", resumedEvent)
	}
	mustInstruction[CallLLM](t, instructions)

	nonResumable, _, _ := Step(testRunningState(), StepInput{
		Kind:   StepCancel,
		Now:    testNow,
		Cancel: &CancelSignal{CanResume: boolPointer(false)},
	})
	if nonResumable.Status != StatusInterrupted || nonResumable.Interruption == nil ||
		nonResumable.Interruption.CanResume {
		t.Fatalf("non-resumable cancel state = %+v", nonResumable)
	}
	before := mustMarshalRuntime(t, nonResumable)
	after, instructions, events := Step(nonResumable, StepInput{Kind: StepResume, Now: testNow})
	if len(instructions) != 0 {
		t.Fatalf("resume of non-resumable run returned instructions: %v", instructionTypes(instructions))
	}
	errorEvent := mustEvent[ErrorEvent](t, events)
	if errorEvent.Code != "invalid_state_transition" {
		t.Fatalf("resume error code = %q", errorEvent.Code)
	}
	if !bytes.Equal(before, mustMarshalRuntime(t, after)) {
		t.Fatal("invalid resume mutated state")
	}
}

func TestStepErrorAndIllegalTransitions(t *testing.T) {
	state := testRunningState()
	state.StepCount = 2
	state.PendingTools = []model.ToolCall{{ID: "c1"}}
	next, instructions, events := Step(state, StepInput{
		Kind: StepError,
		Now:  testNow,
		Error: &RuntimeError{
			Code:      "llm_timeout",
			Message:   "upstream timed out",
			Retryable: true,
			Usage:     &model.Usage{LLMCalls: 1, PromptTokens: 100, CostMicroUSD: 25},
		},
	})
	if next.Status != StatusError || next.StepCount != 2 || next.Error == nil ||
		next.Error.Code != "llm_timeout" {
		t.Fatalf("error state = %+v", next)
	}
	if len(next.PendingTools) != 0 {
		t.Fatal("pending tools not cleared on error")
	}
	if next.Usage.PromptTokens != 100 || next.Usage.CostMicroUSD != 25 || next.LLMCalls != 1 {
		t.Fatalf("error usage not accumulated: %+v llmCalls=%d", next.Usage, next.LLMCalls)
	}
	finish := mustInstruction[Finish](t, instructions)
	if finish.Payload.Reason != FinishReasonErrorRecovery {
		t.Fatalf("error finish = %+v", finish.Payload)
	}
	errorEvent := mustEvent[ErrorEvent](t, events)
	if errorEvent.Code != "llm_timeout" || !errorEvent.Retryable {
		t.Fatalf("error event = %+v", errorEvent)
	}

	before := mustMarshalRuntime(t, next)
	after, instructions, events := Step(next, StepInput{
		Kind:        StepUserInput,
		Now:         testNow.Add(time.Second),
		UserMessage: &model.Message{ID: "u2", Role: model.RoleUser, Content: "again"},
	})
	if len(instructions) != 0 {
		t.Fatalf("step after error returned instructions: %v", instructionTypes(instructions))
	}
	if code := mustEvent[ErrorEvent](t, events).Code; code != "invalid_state_transition" {
		t.Fatalf("step after error code = %q", code)
	}
	if !bytes.Equal(before, mustMarshalRuntime(t, after)) {
		t.Fatal("illegal step after error mutated state")
	}

	cases := []struct {
		name     string
		state    AgentState
		input    StepInput
		wantCode string
	}{
		{
			name:     "done cannot accept user input",
			state:    func() AgentState { s := testRunningState(); s.Status = StatusDone; return s }(),
			input:    StepInput{Kind: StepUserInput, Now: testNow, UserMessage: &model.Message{Role: model.RoleUser, Content: "x"}},
			wantCode: "invalid_state_transition",
		},
		{
			name:     "idle cannot accept llm result",
			state:    func() AgentState { s := testRunningState(); s.Status = StatusIdle; return s }(),
			input:    StepInput{Kind: StepLLMResult, Now: testNow, LLM: &LLMResult{Content: "x"}},
			wantCode: "invalid_state_transition",
		},
		{
			name:     "running cannot init",
			state:    testRunningState(),
			input:    StepInput{Kind: StepInit, Now: testNow},
			wantCode: "invalid_state_transition",
		},
		{
			name: "waiting_for_human without pending approval",
			state: func() AgentState {
				s := testRunningState()
				s.Status = StatusWaitingForHuman
				return s
			}(),
			input:    StepInput{Kind: StepHumanApproveResult, Now: testNow, HumanApprove: &HumanApproveResult{}},
			wantCode: "invalid_state_transition",
		},
		{
			name: "waiting_for_async_tool without pending tools",
			state: func() AgentState {
				s := testRunningState()
				s.Status = StatusWaitingForAsyncTool
				return s
			}(),
			input:    StepInput{Kind: StepToolsBatchResult, Now: testNow, Tools: &ToolsBatchResult{}},
			wantCode: "invalid_state_transition",
		},
		{
			name:     "missing compression payload",
			state:    testRunningState(),
			input:    StepInput{Kind: StepCompressionResult, Now: testNow},
			wantCode: "invalid_input",
		},
		{
			name:     "missing llm payload",
			state:    testRunningState(),
			input:    StepInput{Kind: StepLLMResult, Now: testNow},
			wantCode: "invalid_input",
		},
		{
			name:     "unknown step kind",
			state:    testRunningState(),
			input:    StepInput{Kind: StepKind("bogus"), Now: testNow},
			wantCode: "invalid_input",
		},
		{
			name:     "zero injected clock",
			state:    testRunningState(),
			input:    StepInput{Kind: StepUserInput},
			wantCode: "invalid_input",
		},
		{
			name: "unknown approval decision",
			state: func() AgentState {
				s := testRunningState()
				s.Status = StatusWaitingForHuman
				s.PendingApproval = &PendingApproval{
					BatchID: "b1",
					Tools:   []model.ToolCall{{ID: "c1"}},
				}
				return s
			}(),
			input: StepInput{
				Kind: StepHumanApproveResult,
				Now:  testNow,
				HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{
					{ToolCallID: "unknown", Action: ApprovalActionApprove},
				}},
			},
			wantCode: "invalid_input",
		},
		{
			name: "duplicate approval decision",
			state: func() AgentState {
				s := testRunningState()
				s.Status = StatusWaitingForHuman
				s.PendingApproval = &PendingApproval{
					BatchID: "b1",
					Tools:   []model.ToolCall{{ID: "c1"}},
				}
				return s
			}(),
			input: StepInput{
				Kind: StepHumanApproveResult,
				Now:  testNow,
				HumanApprove: &HumanApproveResult{Decisions: []HumanApproveDecision{
					{ToolCallID: "c1", Action: ApprovalActionApprove},
					{ToolCallID: "c1", Action: ApprovalActionRejectContinue},
				}},
			},
			wantCode: "invalid_input",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := mustMarshalRuntime(t, tc.state)
			next, instructions, events := Step(tc.state, tc.input)
			if len(instructions) != 0 {
				t.Fatalf("instructions = %v, want none", instructionTypes(instructions))
			}
			if len(events) != 1 {
				t.Fatalf("events = %v, want one error", eventTypes(events))
			}
			errorEvent := mustEvent[ErrorEvent](t, events)
			if errorEvent.Code != tc.wantCode {
				t.Fatalf("error code = %q, want %q", errorEvent.Code, tc.wantCode)
			}
			if !bytes.Equal(before, mustMarshalRuntime(t, next)) {
				t.Fatal("illegal step mutated the state")
			}
		})
	}
}

func TestStepDeterminismAndInputImmutability(t *testing.T) {
	state := testRunningState()
	state.Metadata = map[string]any{
		"nested": map[string]any{"items": []any{"a", "b"}},
	}
	state.CompressionConfig = &CompressionBudget{MaxWindowTokens: 4096, ThresholdRatio: 0.5}
	state.Messages = append(state.Messages, model.Message{
		ID:      "m3",
		Role:    model.RoleUser,
		Content: "with image",
		ContentParts: []model.ContentPart{{
			Type: model.ContentPartImage,
			Blob: &model.BlobRef{FileID: "file_1"},
		}},
	})
	input := StepInput{
		Kind: StepLLMResult,
		Now:  testNow,
		LLM: &LLMResult{
			AssistantMessageID: "assistant_2",
			Content:            "calling tools",
			ToolCalls: []model.ToolCall{
				{ID: "c1", Identifier: "tool", APIName: "one"},
				{ID: "c2", Identifier: "tool", APIName: "two"},
			},
			ApprovalTools:          []model.ToolCall{{ID: "c2", Identifier: "tool", APIName: "two"}},
			ExistingToolMessageIDs: map[string]string{"c2": "msg_pending"},
			Usage:                  model.Usage{LLMCalls: 1, PromptTokens: 20},
		},
	}
	stateBefore := mustMarshalRuntime(t, state)
	inputBefore := mustMarshalRuntime(t, input)

	firstState, firstInstructions, firstEvents := Step(state, input)
	secondState, secondInstructions, secondEvents := Step(state, input)

	if !bytes.Equal(mustMarshalRuntime(t, firstState), mustMarshalRuntime(t, secondState)) {
		t.Fatal("state output is not deterministic")
	}
	if !bytes.Equal(mustMarshalRuntime(t, firstInstructions), mustMarshalRuntime(t, secondInstructions)) {
		t.Fatal("instruction output is not deterministic")
	}
	if !bytes.Equal(mustMarshalRuntime(t, firstEvents), mustMarshalRuntime(t, secondEvents)) {
		t.Fatal("event output is not deterministic")
	}
	if !bytes.Equal(stateBefore, mustMarshalRuntime(t, state)) {
		t.Fatal("Step mutated the input state")
	}
	if !bytes.Equal(inputBefore, mustMarshalRuntime(t, input)) {
		t.Fatal("Step mutated the input StepInput")
	}
}

func TestStatusMachineAndFinishReasons(t *testing.T) {
	allowed := []struct {
		from Status
		to   Status
		want bool
	}{
		{StatusIdle, StatusRunning, true},
		{StatusIdle, StatusDone, false},
		{StatusRunning, StatusWaitingForHuman, true},
		{StatusRunning, StatusWaitingForAsyncTool, true},
		{StatusRunning, StatusDone, true},
		{StatusRunning, StatusError, true},
		{StatusRunning, StatusInterrupted, true},
		{StatusWaitingForHuman, StatusRunning, true},
		{StatusWaitingForHuman, StatusInterrupted, true},
		{StatusWaitingForAsyncTool, StatusRunning, true},
		{StatusWaitingForClient, StatusRunning, true},
		{StatusInterrupted, StatusRunning, true},
		{StatusInterrupted, StatusDone, false},
		{StatusDone, StatusRunning, false},
		{StatusError, StatusRunning, false},
		{StatusRunning, StatusRunning, true},
		{Status("bogus"), StatusRunning, false},
	}
	for _, tc := range allowed {
		if got := CanTransitionStatus(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionStatus(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
	if !FinishReasonCompleted.IsValid() || FinishReason("bogus").IsValid() {
		t.Fatal("FinishReason.IsValid is wrong")
	}
	if got := ForceFinishToFinishReason(ForceFinishReasonTimeLimit); got != FinishReasonTimeout {
		t.Fatalf("time limit finish = %q", got)
	}
	if got := ForceFinishToFinishReason(ForceFinishReasonStepLimit); got != FinishReasonMaxStepsCompleted {
		t.Fatalf("step limit finish = %q", got)
	}
}

// Keep the intPointer helper referenced even when individual test cases are
// edited; it is used by the lead-in fixtures and advanced tests.
var _ = intPointer
