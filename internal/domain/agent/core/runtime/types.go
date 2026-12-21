// Package runtime contains the pure, 0-I/O AgentRuntime state machine and the
// RuntimeTransports boundary interfaces. Step never performs I/O, never reads
// globals, and never calls time.Now: the caller injects the clock reading.
package runtime

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// Status is the persisted agent-operation runtime status.
type Status string

const (
	StatusIdle                Status = "idle"
	StatusRunning             Status = "running"
	StatusWaitingForHuman     Status = "waiting_for_human"
	StatusWaitingForAsyncTool Status = "waiting_for_async_tool"
	StatusWaitingForClient    Status = "waiting_for_client"
	StatusDone                Status = "done"
	StatusError               Status = "error"
	StatusInterrupted         Status = "interrupted"
)

var validStatuses = map[Status]struct{}{
	StatusIdle:                {},
	StatusRunning:             {},
	StatusWaitingForHuman:     {},
	StatusWaitingForAsyncTool: {},
	StatusWaitingForClient:    {},
	StatusDone:                {},
	StatusError:               {},
	StatusInterrupted:         {},
}

// IsValid reports whether s is a known runtime status.
func (s Status) IsValid() bool {
	_, ok := validStatuses[s]
	return ok
}

// IsTerminal reports whether no further work may start from this status.
// Interrupted is resumable through StepResume and is therefore not terminal
// for the state machine, but normal observations may not advance it.
func (s Status) IsTerminal() bool {
	return s == StatusDone || s == StatusError || s == StatusInterrupted
}

// CanTransitionStatus reports whether the persisted status machine allows
// from -> to. Equality is always permitted for idempotent writes.
func CanTransitionStatus(from, to Status) bool {
	if !from.IsValid() || !to.IsValid() {
		return false
	}
	if from == to {
		return true
	}
	switch from {
	case StatusIdle:
		return to == StatusRunning || to == StatusInterrupted || to == StatusError
	case StatusRunning:
		return to == StatusWaitingForHuman || to == StatusWaitingForAsyncTool ||
			to == StatusWaitingForClient || to == StatusDone ||
			to == StatusInterrupted || to == StatusError
	case StatusWaitingForHuman:
		return to == StatusRunning || to == StatusWaitingForAsyncTool ||
			to == StatusDone || to == StatusInterrupted || to == StatusError
	case StatusWaitingForAsyncTool:
		return to == StatusRunning || to == StatusWaitingForHuman ||
			to == StatusDone || to == StatusInterrupted || to == StatusError
	case StatusWaitingForClient:
		return to == StatusRunning || to == StatusWaitingForHuman ||
			to == StatusDone || to == StatusInterrupted || to == StatusError
	case StatusInterrupted:
		return to == StatusRunning
	case StatusDone, StatusError:
		return false
	default:
		return false
	}
}

// ForceFinishReason identifies the budget that triggered force-finish mode.
type ForceFinishReason string

const (
	ForceFinishReasonStepLimit ForceFinishReason = "step_limit"
	ForceFinishReasonTimeLimit ForceFinishReason = "time_limit"
)

// FinishReason identifies why a Step emitted Finish.
type FinishReason string

const (
	FinishReasonCompleted              FinishReason = "completed"
	FinishReasonUserRequested          FinishReason = "user_requested"
	FinishReasonUserAborted            FinishReason = "user_aborted"
	FinishReasonMaxStepsExceeded       FinishReason = "max_steps_exceeded"
	FinishReasonMaxStepsCompleted      FinishReason = "max_steps_completed"
	FinishReasonCostLimitExceeded      FinishReason = "cost_limit_exceeded"
	FinishReasonTimeout                FinishReason = "timeout"
	FinishReasonAgentDecision          FinishReason = "agent_decision"
	FinishReasonQueuedMessageInterrupt FinishReason = "queued_message_interrupt"
	FinishReasonErrorRecovery          FinishReason = "error_recovery"
	FinishReasonToolNameUnresolved     FinishReason = "tool_name_unresolved"
	FinishReasonSystemShutdown         FinishReason = "system_shutdown"
)

var validFinishReasons = map[FinishReason]struct{}{
	FinishReasonCompleted:              {},
	FinishReasonUserRequested:          {},
	FinishReasonUserAborted:            {},
	FinishReasonMaxStepsExceeded:       {},
	FinishReasonMaxStepsCompleted:      {},
	FinishReasonCostLimitExceeded:      {},
	FinishReasonTimeout:                {},
	FinishReasonAgentDecision:          {},
	FinishReasonQueuedMessageInterrupt: {},
	FinishReasonErrorRecovery:          {},
	FinishReasonToolNameUnresolved:     {},
	FinishReasonSystemShutdown:         {},
}

// IsValid reports whether r is a known finish reason.
func (r FinishReason) IsValid() bool {
	_, ok := validFinishReasons[r]
	return ok
}

// ForceFinishToFinishReason maps the internal budget flag to the user-facing
// finish reason, matching GeneralChatAgent's forceFinishReason helper.
func ForceFinishToFinishReason(reason ForceFinishReason) FinishReason {
	if reason == ForceFinishReasonTimeLimit {
		return FinishReasonTimeout
	}
	return FinishReasonMaxStepsCompleted
}

// MaxUnresolvedToolFeedbackRounds is the number of consecutive unresolved-tool
// rejections allowed before the runtime stops retrying.
const MaxUnresolvedToolFeedbackRounds = 2

// CostLimitAction mirrors CostLimit.onExceeded in packages/agent-runtime.
const (
	CostLimitActionStop      = "stop"
	CostLimitActionInterrupt = "interrupt"
	CostLimitActionWarn      = "warn"
)

// Approval actions accepted on a human approval decision.
const (
	ApprovalActionApprove         = "approve"
	ApprovalActionApproveRemember = "approve_remember"
	ApprovalActionRejectContinue  = "reject_continue"
	ApprovalActionStop            = "stop"
)

// ForceFinishSummaryPrompt is injected into the final summary-only LLM call.
const ForceFinishSummaryPrompt = "The execution budget has been reached. Do not call any tools. Provide a concise final response that summarizes the work completed and clearly states any remaining items."

// TimeLimit is the wall-clock budget fixed at operation creation.
type TimeLimit struct {
	Deadline  time.Time `json:"deadline"`
	TimeoutMs int64     `json:"timeoutMs,omitempty"`
}

// Interruption records why a run was interrupted and whether it may resume.
type Interruption struct {
	Reason        string    `json:"reason"`
	InterruptedAt time.Time `json:"interruptedAt"`
	CanResume     bool      `json:"canResume"`
}

// RuntimeError is the pure serializable error carried by the state machine.
type RuntimeError struct {
	Code      string       `json:"code,omitempty"`
	Message   string       `json:"message"`
	Retryable bool         `json:"retryable,omitempty"`
	Attempts  int          `json:"attempts,omitempty"`
	Usage     *model.Usage `json:"usage,omitempty"`
}

// ApprovalSupersession tracks the batch replaced by a re-park.
type ApprovalSupersession struct {
	BatchID     string   `json:"batchId"`
	OperationID string   `json:"operationId"`
	ToolCallIDs []string `json:"toolCallIds"`
}

// PendingApproval is the parked human-approval request.
type PendingApproval struct {
	BatchID                string                `json:"batchId,omitempty"`
	ParentMessageID        string                `json:"parentMessageId,omitempty"`
	Tools                  []model.ToolCall      `json:"tools"`
	ExistingToolMessageIDs map[string]string     `json:"existingToolMessageIds,omitempty"`
	Reason                 string                `json:"reason,omitempty"`
	SkipCreateToolMessage  bool                  `json:"skipCreateToolMessage,omitempty"`
	Supersedes             *ApprovalSupersession `json:"supersedes,omitempty"`
	StepIndex              int                   `json:"stepIndex,omitempty"`
}

// PendingPrompt is the parked human prompt request.
type PendingPrompt struct {
	Prompt   string         `json:"prompt"`
	Reason   string         `json:"reason,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// PendingSelect is the parked human selection request.
type PendingSelect struct {
	Prompt   string               `json:"prompt,omitempty"`
	Reason   string               `json:"reason,omitempty"`
	Multi    bool                 `json:"multi,omitempty"`
	Options  []model.SelectOption `json:"options"`
	Metadata map[string]any       `json:"metadata,omitempty"`
}

// CompressionState tracks the pure compression lifecycle.
type CompressionState struct {
	Pending            bool   `json:"pending,omitempty"`
	SuppressBudgetOnce bool   `json:"suppressBudgetOnce,omitempty"`
	Triggered          bool   `json:"triggered,omitempty"`
	CurrentTokenCount  int    `json:"currentTokenCount,omitempty"`
	Threshold          int    `json:"threshold,omitempty"`
	KeepRecentTokens   int    `json:"keepRecentTokens,omitempty"`
	LastSummary        string `json:"lastSummary,omitempty"`
	LastError          string `json:"lastError,omitempty"`
	CompressionCount   int    `json:"compressionCount,omitempty"`
}

// CompressionBudget is carried by CallLLMInstruction so context building can
// re-evaluate compression against the assembled request.
type CompressionBudget struct {
	DriftMultiplier       float64 `json:"driftMultiplier,omitempty"`
	ExistingSummary       string  `json:"existingSummary,omitempty"`
	KeepRecentTokens      int     `json:"keepRecentTokens,omitempty"`
	MaxWindowTokens       int     `json:"maxWindowTokens,omitempty"`
	MinCompressibleTokens int     `json:"minCompressibleTokens,omitempty"`
	ThresholdRatio        float64 `json:"thresholdRatio,omitempty"`
}

// CostLimit stops or interrupts a run whose accumulated cost exceeds a cap.
type CostLimit struct {
	MaxTotalCostMicroUSD int64  `json:"maxTotalCostMicroUsd"`
	OnExceeded           string `json:"onExceeded,omitempty"`
}

// AgentState is the complete serializable state passport of one operation.
type AgentState struct {
	OperationID       string `json:"operationId"`
	ParentOperationID string `json:"parentOperationId,omitempty"`
	AgentID           string `json:"agentId,omitempty"`
	TopicID           string `json:"topicId,omitempty"`
	ThreadID          string `json:"threadId,omitempty"`
	UserID            string `json:"userId,omitempty"`
	WorkspaceID       string `json:"workspaceId,omitempty"`
	Model             string `json:"model,omitempty"`
	Provider          string `json:"provider,omitempty"`

	Status            Status            `json:"status"`
	StepCount         int               `json:"stepCount"`
	LLMCalls          int               `json:"llmCalls,omitempty"`
	MaxSteps          int               `json:"maxSteps,omitempty"`
	TimeLimit         *TimeLimit        `json:"timeLimit,omitempty"`
	ForceFinish       bool              `json:"forceFinish,omitempty"`
	ForceFinishReason ForceFinishReason `json:"forceFinishReason,omitempty"`

	Messages  []model.Message `json:"messages,omitempty"`
	Usage     model.Usage     `json:"usage,omitempty"`
	CostLimit *CostLimit      `json:"costLimit,omitempty"`

	PendingTools              []model.ToolCall     `json:"pendingTools,omitempty"`
	PendingApproval           *PendingApproval     `json:"pendingApproval,omitempty"`
	PendingPrompt             *PendingPrompt       `json:"pendingPrompt,omitempty"`
	PendingSelect             *PendingSelect       `json:"pendingSelect,omitempty"`
	PendingSubAgents          []model.SubAgentTask `json:"pendingSubAgents,omitempty"`
	PendingSubAgentBatchTotal int                  `json:"pendingSubAgentBatchTotal,omitempty"`
	DeferredHumanApproval     *RequestHumanApprove `json:"deferredHumanApproval,omitempty"`
	DeferredSubAgents         []model.SubAgentTask `json:"deferredSubAgents,omitempty"`
	PendingAssistantMessageID string               `json:"pendingAssistantMessageId,omitempty"`

	Compression       *CompressionState  `json:"compression,omitempty"`
	CompressionConfig *CompressionBudget `json:"compressionConfig,omitempty"`

	UnresolvedToolFeedbackRounds int `json:"unresolvedToolFeedbackRounds,omitempty"`

	Error        *RuntimeError  `json:"error,omitempty"`
	Interruption *Interruption  `json:"interruption,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
	LastModified time.Time      `json:"lastModified"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

// NewState constructs an idle initial state with deterministic timestamps.
func NewState(operationID string, now time.Time) AgentState {
	utc := now.UTC()
	return AgentState{
		OperationID:  operationID,
		Status:       StatusIdle,
		CreatedAt:    utc,
		LastModified: utc,
	}
}

// Clone deep-copies the state so Step can be pure for its caller.
func (s AgentState) Clone() AgentState {
	clone := s
	clone.Messages = model.CloneMessages(s.Messages)
	if s.TimeLimit != nil {
		timeLimit := *s.TimeLimit
		clone.TimeLimit = &timeLimit
	}
	if s.CostLimit != nil {
		costLimit := *s.CostLimit
		clone.CostLimit = &costLimit
	}
	clone.PendingTools = model.CloneToolCalls(s.PendingTools)
	clone.PendingApproval = clonePendingApproval(s.PendingApproval)
	clone.PendingPrompt = clonePendingPrompt(s.PendingPrompt)
	clone.PendingSelect = clonePendingSelect(s.PendingSelect)
	clone.PendingSubAgents = model.CloneSubAgentTasks(s.PendingSubAgents)
	clone.DeferredSubAgents = model.CloneSubAgentTasks(s.DeferredSubAgents)
	if s.DeferredHumanApproval != nil {
		deferred := s.DeferredHumanApproval.Clone()
		clone.DeferredHumanApproval = &deferred
	}
	if s.Compression != nil {
		compression := *s.Compression
		clone.Compression = &compression
	}
	if s.CompressionConfig != nil {
		compressionConfig := *s.CompressionConfig
		clone.CompressionConfig = &compressionConfig
	}
	if s.Error != nil {
		runtimeError := *s.Error
		if s.Error.Usage != nil {
			usage := *s.Error.Usage
			runtimeError.Usage = &usage
		}
		clone.Error = &runtimeError
	}
	if s.Interruption != nil {
		interruption := *s.Interruption
		clone.Interruption = &interruption
	}
	clone.Metadata = model.CloneMetadata(s.Metadata)
	return clone
}

// LastAssistantMessageID returns the newest assistant message ID, if any.
func (s AgentState) LastAssistantMessageID() string {
	for index := len(s.Messages) - 1; index >= 0; index-- {
		if s.Messages[index].Role == model.RoleAssistant {
			return s.Messages[index].ID
		}
	}
	return ""
}

// LLMParentMessageID returns the parent anchor for the next assistant message:
// the newest user or assistant message, skipping trailing tool results.
func (s AgentState) LLMParentMessageID() string {
	for index := len(s.Messages) - 1; index >= 0; index-- {
		message := s.Messages[index]
		switch message.Role {
		case model.RoleTool, model.RoleSystem, model.RoleCompressedGroup:
			continue
		case model.RoleAssistant, model.RoleUser:
			return message.ID
		}
	}
	return ""
}

func clonePendingApproval(pending *PendingApproval) *PendingApproval {
	if pending == nil {
		return nil
	}
	clone := *pending
	clone.Tools = model.CloneToolCalls(pending.Tools)
	clone.ExistingToolMessageIDs = cloneStringMap(pending.ExistingToolMessageIDs)
	if pending.Supersedes != nil {
		supersedes := *pending.Supersedes
		supersedes.ToolCallIDs = append([]string(nil), pending.Supersedes.ToolCallIDs...)
		clone.Supersedes = &supersedes
	}
	return &clone
}

func clonePendingPrompt(pending *PendingPrompt) *PendingPrompt {
	if pending == nil {
		return nil
	}
	clone := *pending
	clone.Metadata = model.CloneMetadata(pending.Metadata)
	return &clone
}

func clonePendingSelect(pending *PendingSelect) *PendingSelect {
	if pending == nil {
		return nil
	}
	clone := *pending
	clone.Options = model.CloneSelectOptions(pending.Options)
	clone.Metadata = model.CloneMetadata(pending.Metadata)
	return &clone
}

// StepKind identifies the observation/control fed into Step.
type StepKind string

const (
	StepInit                StepKind = "init"
	StepUserInput           StepKind = "user_input"
	StepPromptRequest       StepKind = "prompt_request"
	StepSelectRequest       StepKind = "select_request"
	StepLLMResult           StepKind = "llm_result"
	StepToolsBatchResult    StepKind = "tools_batch_result"
	StepCompressionRequired StepKind = "compression_required"
	StepCompressionResult   StepKind = "compression_result"
	StepHumanApproveResult  StepKind = "human_approve_result"
	StepHumanPromptResult   StepKind = "human_prompt_result"
	StepHumanSelectResult   StepKind = "human_select_result"
	StepSubAgentResult      StepKind = "sub_agent_result"
	StepResume              StepKind = "resume"
	StepCancel              StepKind = "cancel"
	StepError               StepKind = "error"
)

var validStepKinds = map[StepKind]struct{}{
	StepInit:                {},
	StepUserInput:           {},
	StepPromptRequest:       {},
	StepSelectRequest:       {},
	StepLLMResult:           {},
	StepToolsBatchResult:    {},
	StepCompressionRequired: {},
	StepCompressionResult:   {},
	StepHumanApproveResult:  {},
	StepHumanPromptResult:   {},
	StepHumanSelectResult:   {},
	StepSubAgentResult:      {},
	StepResume:              {},
	StepCancel:              {},
	StepError:               {},
}

// IsValid reports whether k is a known step kind.
func (k StepKind) IsValid() bool {
	_, ok := validStepKinds[k]
	return ok
}

// BlockedTool is one rejected/unresolvable tool call with its feedback text.
type BlockedTool struct {
	ToolCall   model.ToolCall `json:"toolCall"`
	Content    string         `json:"content,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	Unresolved bool           `json:"unresolved,omitempty"`
}

// LLMResult is the observation returned by the LLM transport for one turn.
type LLMResult struct {
	AssistantMessageID     string               `json:"assistantMessageId,omitempty"`
	ParentMessageID        string               `json:"parentMessageId,omitempty"`
	Content                string               `json:"content,omitempty"`
	ContentParts           []model.ContentPart  `json:"contentParts,omitempty"`
	Reasoning              string               `json:"reasoning,omitempty"`
	ToolCalls              []model.ToolCall     `json:"toolCalls,omitempty"`
	ApprovalTools          []model.ToolCall     `json:"approvalTools,omitempty"`
	BlockedTools           []BlockedTool        `json:"blockedTools,omitempty"`
	SubAgentTasks          []model.SubAgentTask `json:"subAgentTasks,omitempty"`
	RawToolCallCount       int                  `json:"rawToolCallCount,omitempty"`
	UnresolvedToolNames    []string             `json:"unresolvedToolNames,omitempty"`
	ExistingToolMessageIDs map[string]string    `json:"existingToolMessageIds,omitempty"`
	ApprovalMode           string               `json:"approvalMode,omitempty"`
	Usage                  model.Usage          `json:"usage,omitempty"`
}

// ToolExecutionResult is the result of one tool call in a batch.
type ToolExecutionResult struct {
	ToolCallID    string               `json:"toolCallId"`
	Content       string               `json:"content,omitempty"`
	Success       bool                 `json:"success"`
	Error         string               `json:"error,omitempty"`
	Deferred      bool                 `json:"deferred,omitempty"`
	Stop          bool                 `json:"stop,omitempty"`
	FinishReason  FinishReason         `json:"finishReason,omitempty"`
	Usage         model.Usage          `json:"usage,omitempty"`
	SubAgentTasks []model.SubAgentTask `json:"subAgentTasks,omitempty"`
}

// ToolsBatchResult is the observation returned by the tool dispatcher.
type ToolsBatchResult struct {
	ParentMessageID   string                `json:"parentMessageId,omitempty"`
	Results           []ToolExecutionResult `json:"results"`
	Deferred          bool                  `json:"deferred,omitempty"`
	HasQueuedMessages bool                  `json:"hasQueuedMessages,omitempty"`
}

// CompressionRequest is the context-evaluation trigger for compression.
type CompressionRequest struct {
	ParentMessageID   string          `json:"parentMessageId,omitempty"`
	CurrentTokenCount int             `json:"currentTokenCount"`
	Threshold         int             `json:"threshold,omitempty"`
	ExistingSummary   string          `json:"existingSummary,omitempty"`
	KeepRecentTokens  int             `json:"keepRecentTokens,omitempty"`
	Messages          []model.Message `json:"messages,omitempty"`
	CheapModelOnly    bool            `json:"cheapModelOnly,omitempty"`
}

// CompressionResult is the observation returned by the compression transport.
type CompressionResult struct {
	ParentMessageID   string          `json:"parentMessageId,omitempty"`
	Messages          []model.Message `json:"messages,omitempty"`
	Summary           string          `json:"summary,omitempty"`
	CurrentTokenCount int             `json:"currentTokenCount,omitempty"`
	Skipped           bool            `json:"skipped,omitempty"`
	Error             string          `json:"error,omitempty"`
}

// HumanApproveDecision resolves one pending tool approval.
type HumanApproveDecision struct {
	ToolCallID        string `json:"toolCallId"`
	Action            string `json:"action,omitempty"`
	Approved          bool   `json:"approved,omitempty"`
	ArgumentsOverride string `json:"argumentsOverride,omitempty"`
	Reason            string `json:"reason,omitempty"`
	Remember          bool   `json:"remember,omitempty"`
}

// HumanApproveResult resolves one or more pending tool approvals.
type HumanApproveResult struct {
	Decisions []HumanApproveDecision `json:"decisions"`
}

// HumanPromptResult answers a pending human prompt.
type HumanPromptResult struct {
	Answer   string         `json:"answer"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// HumanSelectResult answers a pending human selection.
type HumanSelectResult struct {
	Selected []string       `json:"selected,omitempty"`
	Custom   string         `json:"custom,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// SubAgentExecutionResult reports one sub-agent result.
type SubAgentExecutionResult struct {
	TaskID   string      `json:"taskId,omitempty"`
	ThreadID string      `json:"threadId,omitempty"`
	Status   string      `json:"status"`
	Result   string      `json:"result,omitempty"`
	Error    string      `json:"error,omitempty"`
	Usage    model.Usage `json:"usage,omitempty"`
}

// SubAgentsResult reports one or more completed sub-agent runs.
type SubAgentsResult struct {
	ParentMessageID   string                    `json:"parentMessageId,omitempty"`
	Results           []SubAgentExecutionResult `json:"results"`
	Deferred          bool                      `json:"deferred,omitempty"`
	HasQueuedMessages bool                      `json:"hasQueuedMessages,omitempty"`
}

// CancelSignal aborts an operation. CanResume defaults to true when omitted.
type CancelSignal struct {
	Reason    string         `json:"reason,omitempty"`
	CanResume *bool          `json:"canResume,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// Resumable reports whether the interrupted operation can be resumed.
func (c *CancelSignal) Resumable() bool {
	if c == nil || c.CanResume == nil {
		return true
	}
	return *c.CanResume
}

// ResumeSignal resumes an interrupted operation.
type ResumeSignal struct {
	Reason   string         `json:"reason,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// HumanPromptRequest asks the runtime to park for a free-form human answer.
type HumanPromptRequest struct {
	Prompt   string         `json:"prompt"`
	Reason   string         `json:"reason,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// HumanSelectRequest asks the runtime to park for a human selection.
type HumanSelectRequest struct {
	Prompt   string               `json:"prompt,omitempty"`
	Reason   string               `json:"reason,omitempty"`
	Multi    bool                 `json:"multi,omitempty"`
	Options  []model.SelectOption `json:"options"`
	Metadata map[string]any       `json:"metadata,omitempty"`
}

// StepInput carries the injected clock, one observation/control signal, and
// its typed payload. Step reads nothing else from the environment.
type StepInput struct {
	Kind                StepKind            `json:"kind"`
	Now                 time.Time           `json:"now"`
	UserMessage         *model.Message      `json:"userMessage,omitempty"`
	PromptRequest       *HumanPromptRequest `json:"promptRequest,omitempty"`
	SelectRequest       *HumanSelectRequest `json:"selectRequest,omitempty"`
	LLM                 *LLMResult          `json:"llm,omitempty"`
	Tools               *ToolsBatchResult   `json:"tools,omitempty"`
	CompressionRequired *CompressionRequest `json:"compressionRequired,omitempty"`
	CompressionResult   *CompressionResult  `json:"compressionResult,omitempty"`
	HumanApprove        *HumanApproveResult `json:"humanApprove,omitempty"`
	HumanPrompt         *HumanPromptResult  `json:"humanPrompt,omitempty"`
	HumanSelect         *HumanSelectResult  `json:"humanSelect,omitempty"`
	SubAgents           *SubAgentsResult    `json:"subAgents,omitempty"`
	Cancel              *CancelSignal       `json:"cancel,omitempty"`
	Resume              *ResumeSignal       `json:"resume,omitempty"`
	Error               *RuntimeError       `json:"error,omitempty"`
}
