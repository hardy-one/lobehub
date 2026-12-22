package runtime

import (
	"encoding/json"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// InstructionType is the strict nine-value instruction discriminator.
type InstructionType string

const (
	InstructionCallLLM             InstructionType = "call_llm"
	InstructionCallToolsBatch      InstructionType = "call_tools_batch"
	InstructionCompressContext     InstructionType = "compress_context"
	InstructionRequestHumanApprove InstructionType = "request_human_approve"
	InstructionRequestHumanPrompt  InstructionType = "request_human_prompt"
	InstructionRequestHumanSelect  InstructionType = "request_human_select"
	InstructionExecSubAgents       InstructionType = "exec_sub_agents"
	InstructionResolveBlockedTools InstructionType = "resolve_blocked_tools"
	InstructionFinish              InstructionType = "finish"
)

var validInstructionTypes = map[InstructionType]struct{}{
	InstructionCallLLM:             {},
	InstructionCallToolsBatch:      {},
	InstructionCompressContext:     {},
	InstructionRequestHumanApprove: {},
	InstructionRequestHumanPrompt:  {},
	InstructionRequestHumanSelect:  {},
	InstructionExecSubAgents:       {},
	InstructionResolveBlockedTools: {},
	InstructionFinish:              {},
}

// IsValid reports whether t is one of the nine supported instructions.
func (t InstructionType) IsValid() bool {
	_, ok := validInstructionTypes[t]
	return ok
}

// Instruction is the sealed return type of the pure runtime Step.
type Instruction interface {
	InstructionType() InstructionType
}

func marshalInstruction(typ InstructionType, stepLabel string, payload any) ([]byte, error) {
	return json.Marshal(struct {
		Type      InstructionType `json:"type"`
		StepLabel string          `json:"stepLabel,omitempty"`
		Payload   any             `json:"payload"`
	}{
		Type:      typ,
		StepLabel: stepLabel,
		Payload:   payload,
	})
}

// CallLLMPayload requests one model turn.
type CallLLMPayload struct {
	Model              string             `json:"model,omitempty"`
	Provider           string             `json:"provider,omitempty"`
	ParentMessageID    string             `json:"parentMessageId,omitempty"`
	AssistantMessageID string             `json:"assistantMessageId,omitempty"`
	Messages           []model.Message    `json:"messages,omitempty"`
	StripTools         bool               `json:"stripTools,omitempty"`
	ForceFinish        bool               `json:"forceFinish,omitempty"`
	ForceFinishReason  ForceFinishReason  `json:"forceFinishReason,omitempty"`
	SummaryPrompt      string             `json:"summaryPrompt,omitempty"`
	CompressionBudget  *CompressionBudget `json:"compressionBudget,omitempty"`
}

// CallLLM is the model-call instruction.
type CallLLM struct {
	StepLabel string
	Payload   CallLLMPayload
}

// InstructionType implements Instruction.
func (CallLLM) InstructionType() InstructionType { return InstructionCallLLM }

// MarshalJSON implements json.Marshaler.
func (i CallLLM) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionCallLLM, i.StepLabel, i.Payload)
}

// NewCallLLM constructs a CallLLM instruction.
func NewCallLLM(payload CallLLMPayload) CallLLM {
	payload.Messages = model.CloneMessages(payload.Messages)
	if payload.CompressionBudget != nil {
		budget := *payload.CompressionBudget
		payload.CompressionBudget = &budget
	}
	return CallLLM{Payload: payload}
}

// CallToolsBatchPayload executes one or more tool calls in a single batch.
type CallToolsBatchPayload struct {
	ParentMessageID        string            `json:"parentMessageId,omitempty"`
	ToolsCalling           []model.ToolCall  `json:"toolsCalling"`
	ExistingToolMessageIDs map[string]string `json:"existingToolMessageIds,omitempty"`
	SkipCreateToolMessage  bool              `json:"skipCreateToolMessage,omitempty"`
}

// CallToolsBatch is the tool-batch instruction.
type CallToolsBatch struct {
	StepLabel string
	Payload   CallToolsBatchPayload
}

// InstructionType implements Instruction.
func (CallToolsBatch) InstructionType() InstructionType { return InstructionCallToolsBatch }

// MarshalJSON implements json.Marshaler.
func (i CallToolsBatch) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionCallToolsBatch, i.StepLabel, i.Payload)
}

// NewCallToolsBatch constructs a CallToolsBatch instruction.
func NewCallToolsBatch(payload CallToolsBatchPayload) CallToolsBatch {
	payload.ToolsCalling = model.CloneToolCalls(payload.ToolsCalling)
	payload.ExistingToolMessageIDs = cloneStringMap(payload.ExistingToolMessageIDs)
	return CallToolsBatch{Payload: payload}
}

// CompressContextPayload asks the host to summarize older history.
type CompressContextPayload struct {
	ParentMessageID   string          `json:"parentMessageId,omitempty"`
	CurrentTokenCount int             `json:"currentTokenCount"`
	Threshold         int             `json:"threshold,omitempty"`
	ExistingSummary   string          `json:"existingSummary,omitempty"`
	KeepRecentTokens  int             `json:"keepRecentTokens,omitempty"`
	Messages          []model.Message `json:"messages"`
	CheapModelOnly    bool            `json:"cheapModelOnly,omitempty"`
}

// CompressContext is the compression instruction.
type CompressContext struct {
	StepLabel string
	Payload   CompressContextPayload
}

// InstructionType implements Instruction.
func (CompressContext) InstructionType() InstructionType { return InstructionCompressContext }

// MarshalJSON implements json.Marshaler.
func (i CompressContext) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionCompressContext, i.StepLabel, i.Payload)
}

// NewCompressContext constructs a CompressContext instruction.
func NewCompressContext(payload CompressContextPayload) CompressContext {
	payload.Messages = model.CloneMessages(payload.Messages)
	return CompressContext{Payload: payload}
}

// RequestHumanApprovePayload parks the operation for tool approval.
type RequestHumanApprovePayload struct {
	ParentMessageID        string                `json:"parentMessageId,omitempty"`
	PendingToolsCalling    []model.ToolCall      `json:"pendingToolsCalling"`
	ExistingToolMessageIDs map[string]string     `json:"existingToolMessageIds,omitempty"`
	Reason                 string                `json:"reason,omitempty"`
	SkipCreateToolMessage  bool                  `json:"skipCreateToolMessage,omitempty"`
	Supersedes             *ApprovalSupersession `json:"supersedes,omitempty"`
	BatchID                string                `json:"batchId,omitempty"`
}

// RequestHumanApprove is the human-approval instruction.
type RequestHumanApprove struct {
	StepLabel string
	Payload   RequestHumanApprovePayload
}

// InstructionType implements Instruction.
func (RequestHumanApprove) InstructionType() InstructionType {
	return InstructionRequestHumanApprove
}

// MarshalJSON implements json.Marshaler.
func (i RequestHumanApprove) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionRequestHumanApprove, i.StepLabel, i.Payload)
}

// NewRequestHumanApprove constructs a RequestHumanApprove instruction.
func NewRequestHumanApprove(payload RequestHumanApprovePayload) RequestHumanApprove {
	return RequestHumanApprove{Payload: payload.Clone()}
}

// Clone deep-copies the instruction.
func (i RequestHumanApprove) Clone() RequestHumanApprove {
	return RequestHumanApprove{StepLabel: i.StepLabel, Payload: i.Payload.Clone()}
}

// Clone deep-copies the approval payload.
func (p RequestHumanApprovePayload) Clone() RequestHumanApprovePayload {
	clone := p
	clone.PendingToolsCalling = model.CloneToolCalls(p.PendingToolsCalling)
	clone.ExistingToolMessageIDs = cloneStringMap(p.ExistingToolMessageIDs)
	if p.Supersedes != nil {
		supersedes := *p.Supersedes
		supersedes.ToolCallIDs = append([]string(nil), p.Supersedes.ToolCallIDs...)
		clone.Supersedes = &supersedes
	}
	return clone
}

// RequestHumanPromptPayload asks the user for a free-form answer.
type RequestHumanPromptPayload struct {
	Prompt   string         `json:"prompt"`
	Reason   string         `json:"reason,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// RequestHumanPrompt is the human-prompt instruction.
type RequestHumanPrompt struct {
	StepLabel string
	Payload   RequestHumanPromptPayload
}

// InstructionType implements Instruction.
func (RequestHumanPrompt) InstructionType() InstructionType {
	return InstructionRequestHumanPrompt
}

// MarshalJSON implements json.Marshaler.
func (i RequestHumanPrompt) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionRequestHumanPrompt, i.StepLabel, i.Payload)
}

// NewRequestHumanPrompt constructs a RequestHumanPrompt instruction.
func NewRequestHumanPrompt(payload RequestHumanPromptPayload) RequestHumanPrompt {
	payload.Metadata = model.CloneMetadata(payload.Metadata)
	return RequestHumanPrompt{Payload: payload}
}

// RequestHumanSelectPayload asks the user to pick one or more options.
type RequestHumanSelectPayload struct {
	Prompt   string               `json:"prompt,omitempty"`
	Reason   string               `json:"reason,omitempty"`
	Multi    bool                 `json:"multi,omitempty"`
	Options  []model.SelectOption `json:"options"`
	Metadata map[string]any       `json:"metadata,omitempty"`
}

// RequestHumanSelect is the human-selection instruction.
type RequestHumanSelect struct {
	StepLabel string
	Payload   RequestHumanSelectPayload
}

// InstructionType implements Instruction.
func (RequestHumanSelect) InstructionType() InstructionType {
	return InstructionRequestHumanSelect
}

// MarshalJSON implements json.Marshaler.
func (i RequestHumanSelect) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionRequestHumanSelect, i.StepLabel, i.Payload)
}

// NewRequestHumanSelect constructs a RequestHumanSelect instruction.
func NewRequestHumanSelect(payload RequestHumanSelectPayload) RequestHumanSelect {
	payload.Options = model.CloneSelectOptions(payload.Options)
	payload.Metadata = model.CloneMetadata(payload.Metadata)
	return RequestHumanSelect{Payload: payload}
}

// ExecSubAgentsPayload dispatches one or more sub-agents.
type ExecSubAgentsPayload struct {
	ParentMessageID string               `json:"parentMessageId,omitempty"`
	Tasks           []model.SubAgentTask `json:"tasks"`
}

// ExecSubAgents is the sub-agent fan-out instruction.
type ExecSubAgents struct {
	StepLabel string
	Payload   ExecSubAgentsPayload
}

// InstructionType implements Instruction.
func (ExecSubAgents) InstructionType() InstructionType { return InstructionExecSubAgents }

// MarshalJSON implements json.Marshaler.
func (i ExecSubAgents) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionExecSubAgents, i.StepLabel, i.Payload)
}

// NewExecSubAgents constructs an ExecSubAgents instruction.
func NewExecSubAgents(payload ExecSubAgentsPayload) ExecSubAgents {
	payload.Tasks = model.CloneSubAgentTasks(payload.Tasks)
	return ExecSubAgents{Payload: payload}
}

// ResolveBlockedToolsPayload writes rejected tool results so the model can
// recover with well-formed history.
type ResolveBlockedToolsPayload struct {
	ParentMessageID        string            `json:"parentMessageId,omitempty"`
	ToolsCalling           []model.ToolCall  `json:"toolsCalling"`
	BlockedContent         string            `json:"blockedContent,omitempty"`
	BlockedContentByCallID map[string]string `json:"blockedContentByCallId,omitempty"`
	BlockedReason          string            `json:"blockedReason,omitempty"`
	ParentNote             string            `json:"parentNote,omitempty"`
	UnresolvedToolNames    bool              `json:"unresolvedToolNames,omitempty"`
}

// ResolveBlockedTools is the blocked-tool resolution instruction.
type ResolveBlockedTools struct {
	StepLabel string
	Payload   ResolveBlockedToolsPayload
}

// InstructionType implements Instruction.
func (ResolveBlockedTools) InstructionType() InstructionType {
	return InstructionResolveBlockedTools
}

// MarshalJSON implements json.Marshaler.
func (i ResolveBlockedTools) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionResolveBlockedTools, i.StepLabel, i.Payload)
}

// NewResolveBlockedTools constructs a ResolveBlockedTools instruction.
func NewResolveBlockedTools(payload ResolveBlockedToolsPayload) ResolveBlockedTools {
	payload.ToolsCalling = model.CloneToolCalls(payload.ToolsCalling)
	payload.BlockedContentByCallID = cloneStringMap(payload.BlockedContentByCallID)
	return ResolveBlockedTools{Payload: payload}
}

// FinishPayload terminates the current step loop.
type FinishPayload struct {
	Reason       FinishReason `json:"reason"`
	ReasonDetail string       `json:"reasonDetail,omitempty"`
}

// Finish is the terminal instruction.
type Finish struct {
	StepLabel string
	Payload   FinishPayload
}

// InstructionType implements Instruction.
func (Finish) InstructionType() InstructionType { return InstructionFinish }

// MarshalJSON implements json.Marshaler.
func (i Finish) MarshalJSON() ([]byte, error) {
	return marshalInstruction(InstructionFinish, i.StepLabel, i.Payload)
}

// NewFinish constructs a Finish instruction.
func NewFinish(reason FinishReason, detail string) Finish {
	return Finish{Payload: FinishPayload{Reason: reason, ReasonDetail: detail}}
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}
