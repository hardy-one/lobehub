package runtime

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// EventType identifies a pure runtime domain event.
type EventType string

const (
	EventStepStarted          EventType = "step_started"
	EventForceFinish          EventType = "force_finish"
	EventBudgetExceeded       EventType = "budget_exceeded"
	EventLLMResult            EventType = "llm_result"
	EventToolResults          EventType = "tool_results"
	EventHumanApproveRequired EventType = "human_approve_required"
	EventHumanApproveResolved EventType = "human_approve_resolved"
	EventHumanPromptRequired  EventType = "human_prompt_required"
	EventHumanPromptResolved  EventType = "human_prompt_resolved"
	EventHumanSelectRequired  EventType = "human_select_required"
	EventHumanSelectResolved  EventType = "human_select_resolved"
	EventSubAgentsDispatched  EventType = "sub_agents_dispatched"
	EventSubAgentsCompleted   EventType = "sub_agents_completed"
	EventCompressionRequired  EventType = "compression_required"
	EventCompressionCompleted EventType = "compression_completed"
	EventCompressionFailed    EventType = "compression_failed"
	EventError                EventType = "error"
	EventInterrupted          EventType = "interrupted"
	EventResumed              EventType = "resumed"
	EventDone                 EventType = "done"
)

// DomainEvent is the sealed event return type of Step.
type DomainEvent interface {
	EventType() EventType
	OccurredAt() time.Time
}

// EventBase carries the common event envelope.
type EventBase struct {
	Type        EventType `json:"type"`
	OperationID string    `json:"operationId,omitempty"`
	StepIndex   int       `json:"stepIndex"`
	At          time.Time `json:"at"`
}

// EventType implements DomainEvent.
func (b EventBase) EventType() EventType { return b.Type }

// OccurredAt implements DomainEvent.
func (b EventBase) OccurredAt() time.Time { return b.At }

// StepStartedEvent marks the beginning of one Step.
type StepStartedEvent struct {
	EventBase
	Kind StepKind `json:"kind"`
}

// ForceFinishEvent reports that a budget switched the run to force-finish mode.
type ForceFinishEvent struct {
	EventBase
	Reason      ForceFinishReason `json:"reason"`
	StepCount   int               `json:"stepCount"`
	MaxSteps    int               `json:"maxSteps,omitempty"`
	Deadline    *time.Time        `json:"deadline,omitempty"`
	TimeLimitMs int64             `json:"timeLimitMs,omitempty"`
}

// BudgetExceededEvent reports a soft budget threshold crossing.
type BudgetExceededEvent struct {
	EventBase
	Budget   string `json:"budget"`
	Limit    int64  `json:"limit"`
	Observed int64  `json:"observed"`
	Action   string `json:"action"`
}

// LLMResultEvent records the normalized LLM observation.
type LLMResultEvent struct {
	EventBase
	AssistantMessageID string      `json:"assistantMessageId,omitempty"`
	Content            string      `json:"content,omitempty"`
	ToolCallIDs        []string    `json:"toolCallIds,omitempty"`
	SubAgentTaskCount  int         `json:"subAgentTaskCount,omitempty"`
	Usage              model.Usage `json:"usage,omitempty"`
}

// ToolResultsEvent records the tool batch results.
type ToolResultsEvent struct {
	EventBase
	ParentMessageID string                `json:"parentMessageId,omitempty"`
	Results         []ToolExecutionResult `json:"results"`
	Deferred        bool                  `json:"deferred,omitempty"`
}

// HumanApproveRequiredEvent mirrors RequestHumanApprove.
type HumanApproveRequiredEvent struct {
	EventBase
	Request RequestHumanApprovePayload `json:"request"`
}

// HumanApproveResolvedEvent records approval decisions.
type HumanApproveResolvedEvent struct {
	EventBase
	Decisions []HumanApproveDecision `json:"decisions"`
}

// HumanPromptRequiredEvent mirrors RequestHumanPrompt.
type HumanPromptRequiredEvent struct {
	EventBase
	Request RequestHumanPromptPayload `json:"request"`
}

// HumanPromptResolvedEvent records a prompt answer.
type HumanPromptResolvedEvent struct {
	EventBase
	Answer string `json:"answer"`
}

// HumanSelectRequiredEvent mirrors RequestHumanSelect.
type HumanSelectRequiredEvent struct {
	EventBase
	Request RequestHumanSelectPayload `json:"request"`
}

// HumanSelectResolvedEvent records a selection answer.
type HumanSelectResolvedEvent struct {
	EventBase
	Selected []string `json:"selected,omitempty"`
	Custom   string   `json:"custom,omitempty"`
}

// SubAgentsDispatchedEvent records a fan-out dispatch.
type SubAgentsDispatchedEvent struct {
	EventBase
	ParentMessageID string               `json:"parentMessageId,omitempty"`
	TaskIDs         []string             `json:"taskIds,omitempty"`
	Tasks           []model.SubAgentTask `json:"tasks"`
}

// SubAgentsCompletedEvent records completed sub-agent results.
type SubAgentsCompletedEvent struct {
	EventBase
	Results []SubAgentExecutionResult `json:"results"`
}

// CompressionRequiredEvent records the compression trigger decision.
type CompressionRequiredEvent struct {
	EventBase
	CurrentTokenCount int  `json:"currentTokenCount"`
	Threshold         int  `json:"threshold,omitempty"`
	ExistingSummary   bool `json:"existingSummary,omitempty"`
}

// CompressionCompletedEvent records a successful/skipped compression result.
type CompressionCompletedEvent struct {
	EventBase
	Summary            string `json:"summary,omitempty"`
	CurrentTokenCount  int    `json:"currentTokenCount,omitempty"`
	Skipped            bool   `json:"skipped,omitempty"`
	CompressedMessages int    `json:"compressedMessages,omitempty"`
}

// CompressionFailedEvent records a compression failure that fell back to the
// uncompressed history.
type CompressionFailedEvent struct {
	EventBase
	Error string `json:"error"`
}

// ErrorEvent records a runtime, validation, or illegal-transition error.
type ErrorEvent struct {
	EventBase
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
	Cause     string `json:"cause,omitempty"`
}

// InterruptedEvent records cancellation/interruption.
type InterruptedEvent struct {
	EventBase
	Reason    string `json:"reason"`
	CanResume bool   `json:"canResume"`
}

// ResumedEvent records a resume transition.
type ResumedEvent struct {
	EventBase
	Reason          string `json:"reason,omitempty"`
	ResumedFromStep int    `json:"resumedFromStep"`
}

// DoneEvent records normal terminal completion.
type DoneEvent struct {
	EventBase
	Reason       FinishReason `json:"reason"`
	ReasonDetail string       `json:"reasonDetail,omitempty"`
}

func newEventBase(typ EventType, state AgentState, now time.Time) EventBase {
	return EventBase{
		Type:        typ,
		OperationID: state.OperationID,
		StepIndex:   state.StepCount,
		At:          now.UTC(),
	}
}

func newStepStartedEvent(state AgentState, kind StepKind, now time.Time) StepStartedEvent {
	return StepStartedEvent{
		EventBase: newEventBase(EventStepStarted, state, now),
		Kind:      kind,
	}
}

func newForceFinishEvent(state AgentState, reason ForceFinishReason, now time.Time) ForceFinishEvent {
	event := ForceFinishEvent{
		EventBase: newEventBase(EventForceFinish, state, now),
		Reason:    reason,
		StepCount: state.StepCount,
		MaxSteps:  state.MaxSteps,
	}
	if state.TimeLimit != nil {
		deadline := state.TimeLimit.Deadline.UTC()
		event.Deadline = &deadline
		event.TimeLimitMs = state.TimeLimit.TimeoutMs
	}
	return event
}

func newBudgetExceededEvent(
	state AgentState,
	budget string,
	limit int64,
	observed int64,
	action string,
	now time.Time,
) BudgetExceededEvent {
	return BudgetExceededEvent{
		EventBase: newEventBase(EventBudgetExceeded, state, now),
		Budget:    budget,
		Limit:     limit,
		Observed:  observed,
		Action:    action,
	}
}

func newLLMResultEvent(
	state AgentState,
	assistantMessageID string,
	content string,
	toolCallIDs []string,
	subAgentTaskCount int,
	usage model.Usage,
	now time.Time,
) LLMResultEvent {
	return LLMResultEvent{
		EventBase:          newEventBase(EventLLMResult, state, now),
		AssistantMessageID: assistantMessageID,
		Content:            content,
		ToolCallIDs:        append([]string(nil), toolCallIDs...),
		SubAgentTaskCount:  subAgentTaskCount,
		Usage:              usage,
	}
}

func newToolResultsEvent(
	state AgentState,
	parentMessageID string,
	results []ToolExecutionResult,
	deferred bool,
	now time.Time,
) ToolResultsEvent {
	return ToolResultsEvent{
		EventBase:       newEventBase(EventToolResults, state, now),
		ParentMessageID: parentMessageID,
		Results:         cloneToolExecutionResults(results),
		Deferred:        deferred,
	}
}

func newHumanApproveRequiredEvent(
	state AgentState,
	request RequestHumanApprovePayload,
	now time.Time,
) HumanApproveRequiredEvent {
	return HumanApproveRequiredEvent{
		EventBase: newEventBase(EventHumanApproveRequired, state, now),
		Request:   request.Clone(),
	}
}

func newHumanApproveResolvedEvent(
	state AgentState,
	decisions []HumanApproveDecision,
	now time.Time,
) HumanApproveResolvedEvent {
	return HumanApproveResolvedEvent{
		EventBase: newEventBase(EventHumanApproveResolved, state, now),
		Decisions: append([]HumanApproveDecision(nil), decisions...),
	}
}

func newHumanPromptRequiredEvent(
	state AgentState,
	request RequestHumanPromptPayload,
	now time.Time,
) HumanPromptRequiredEvent {
	request.Metadata = model.CloneMetadata(request.Metadata)
	return HumanPromptRequiredEvent{
		EventBase: newEventBase(EventHumanPromptRequired, state, now),
		Request:   request,
	}
}

func newHumanPromptResolvedEvent(state AgentState, answer string, now time.Time) HumanPromptResolvedEvent {
	return HumanPromptResolvedEvent{
		EventBase: newEventBase(EventHumanPromptResolved, state, now),
		Answer:    answer,
	}
}

func newHumanSelectRequiredEvent(
	state AgentState,
	request RequestHumanSelectPayload,
	now time.Time,
) HumanSelectRequiredEvent {
	request.Options = model.CloneSelectOptions(request.Options)
	request.Metadata = model.CloneMetadata(request.Metadata)
	return HumanSelectRequiredEvent{
		EventBase: newEventBase(EventHumanSelectRequired, state, now),
		Request:   request,
	}
}

func newHumanSelectResolvedEvent(
	state AgentState,
	selected []string,
	custom string,
	now time.Time,
) HumanSelectResolvedEvent {
	return HumanSelectResolvedEvent{
		EventBase: newEventBase(EventHumanSelectResolved, state, now),
		Selected:  append([]string(nil), selected...),
		Custom:    custom,
	}
}

func newSubAgentsDispatchedEvent(
	state AgentState,
	parentMessageID string,
	tasks []model.SubAgentTask,
	now time.Time,
) SubAgentsDispatchedEvent {
	taskIDs := make([]string, 0, len(tasks))
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
	}
	return SubAgentsDispatchedEvent{
		EventBase:       newEventBase(EventSubAgentsDispatched, state, now),
		ParentMessageID: parentMessageID,
		TaskIDs:         taskIDs,
		Tasks:           model.CloneSubAgentTasks(tasks),
	}
}

func newSubAgentsCompletedEvent(
	state AgentState,
	results []SubAgentExecutionResult,
	now time.Time,
) SubAgentsCompletedEvent {
	return SubAgentsCompletedEvent{
		EventBase: newEventBase(EventSubAgentsCompleted, state, now),
		Results:   append([]SubAgentExecutionResult(nil), results...),
	}
}

func newCompressionRequiredEvent(
	state AgentState,
	currentTokenCount int,
	threshold int,
	existingSummary bool,
	now time.Time,
) CompressionRequiredEvent {
	return CompressionRequiredEvent{
		EventBase:         newEventBase(EventCompressionRequired, state, now),
		CurrentTokenCount: currentTokenCount,
		Threshold:         threshold,
		ExistingSummary:   existingSummary,
	}
}

func newCompressionCompletedEvent(
	state AgentState,
	summary string,
	currentTokenCount int,
	skipped bool,
	compressedMessages int,
	now time.Time,
) CompressionCompletedEvent {
	return CompressionCompletedEvent{
		EventBase:          newEventBase(EventCompressionCompleted, state, now),
		Summary:            summary,
		CurrentTokenCount:  currentTokenCount,
		Skipped:            skipped,
		CompressedMessages: compressedMessages,
	}
}

func newCompressionFailedEvent(state AgentState, message string, now time.Time) CompressionFailedEvent {
	return CompressionFailedEvent{
		EventBase: newEventBase(EventCompressionFailed, state, now),
		Error:     message,
	}
}

func newErrorEvent(
	state AgentState,
	code string,
	message string,
	retryable bool,
	cause string,
	now time.Time,
) ErrorEvent {
	return ErrorEvent{
		EventBase: newEventBase(EventError, state, now),
		Code:      code,
		Message:   message,
		Retryable: retryable,
		Cause:     cause,
	}
}

func newInterruptedEvent(state AgentState, reason string, canResume bool, now time.Time) InterruptedEvent {
	return InterruptedEvent{
		EventBase: newEventBase(EventInterrupted, state, now),
		Reason:    reason,
		CanResume: canResume,
	}
}

func newResumedEvent(state AgentState, reason string, resumedFromStep int, now time.Time) ResumedEvent {
	return ResumedEvent{
		EventBase:       newEventBase(EventResumed, state, now),
		Reason:          reason,
		ResumedFromStep: resumedFromStep,
	}
}

func newDoneEvent(state AgentState, reason FinishReason, detail string, now time.Time) DoneEvent {
	return DoneEvent{
		EventBase:    newEventBase(EventDone, state, now),
		Reason:       reason,
		ReasonDetail: detail,
	}
}

func cloneToolExecutionResults(results []ToolExecutionResult) []ToolExecutionResult {
	if results == nil {
		return nil
	}
	cloned := make([]ToolExecutionResult, len(results))
	for index, result := range results {
		cloned[index] = result
		cloned[index].SubAgentTasks = model.CloneSubAgentTasks(result.SubAgentTasks)
	}
	return cloned
}
