package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	agentcontext "github.com/hardy-one/lobehub-native/internal/domain/agent/context"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// LLMRequest is the pure input to LLMTransport.
type LLMRequest struct {
	OperationID        string
	StepIndex          int
	Model              string
	Provider           string
	ParentMessageID    string
	AssistantMessageID string
	Messages           []model.Message
	Tools              []model.ToolManifest
	StripTools         bool
	ForceFinish        bool
	ForceFinishReason  ForceFinishReason
	SummaryPrompt      string
}

// LLMChunk is one incremental model stream chunk.
type LLMChunk struct {
	Text       string
	Reasoning  string
	ToolCallID string
}

// LLMResponse is the normalized result of one LLM attempt.
type LLMResponse struct {
	Content       string
	ContentParts  []model.ContentPart
	Reasoning     string
	ToolCalls     []model.ToolCall
	SubAgentTasks []model.SubAgentTask
	Usage         model.Usage
	FinishReason  string
}

// LLMTransport performs the model call. The implementation is I/O; Step never
// calls it directly.
type LLMTransport interface {
	Call(ctx context.Context, request LLMRequest, onChunk func(LLMChunk) error) (LLMResponse, error)
}

// ToolDispatchRequest executes one or more tool calls.
type ToolDispatchRequest struct {
	OperationID            string
	StepIndex              int
	ParentMessageID        string
	Calls                  []model.ToolCall
	ExistingToolMessageIDs map[string]string
	SkipCreateToolMessage  bool
	State                  AgentState
}

// ToolDispatcher executes tool batches and persists blocked-tool results.
type ToolDispatcher interface {
	DispatchBatch(ctx context.Context, request ToolDispatchRequest) (ToolsBatchResult, error)
	ResolveBlocked(ctx context.Context, request ResolveBlockedToolsPayload) error
}

// SubAgentDispatchRequest fans out one or more child agent runs.
type SubAgentDispatchRequest struct {
	OperationID     string
	StepIndex       int
	ParentMessageID string
	Tasks           []model.SubAgentTask
	State           AgentState
}

// SubAgentDispatcher forks child runs and reports their results back to Step.
type SubAgentDispatcher interface {
	Dispatch(ctx context.Context, request SubAgentDispatchRequest) (SubAgentsResult, error)
}

// BlobResolver resolves a stored blob reference to an externally usable URL.
type BlobResolver interface {
	ResolveBlob(ctx context.Context, ref model.BlobRef) (model.ResolvedBlob, error)
}

// CompressionTransport summarizes/compresses context through the model path.
type CompressionTransport interface {
	Compress(ctx context.Context, input agentcontext.CompressionInput) (agentcontext.CompressionOutput, error)
}

// ContextBuilder is the Context/Memory/Knowledge port. It composes the pure
// ContextEngine with the host's pre-resolution of memory, knowledge, documents
// and blobs. It embeds the spec §6.3 CompressionTransport and BlobResolver
// capabilities.
type ContextBuilder interface {
	Build(ctx context.Context, input agentcontext.Input) (agentcontext.Output, error)
	CompressionTransport
	BlobResolver
}

// MessageQuery filters persisted messages for an operation/topic.
type MessageQuery struct {
	OperationID string
	TopicID     string
	ThreadID    string
	Limit       int
}

// MessageStore persists and reads conversation messages.
type MessageStore interface {
	AppendMessage(ctx context.Context, operationID string, message model.Message) error
	UpsertMessage(ctx context.Context, operationID string, message model.Message) error
	QueryMessages(ctx context.Context, query MessageQuery) ([]model.Message, error)
}

// LeaseRequest claims the per-operation single-step execution lease.
type LeaseRequest struct {
	OperationID string
	OwnerID     string
	TTL         time.Duration
	Now         time.Time
}

// Lease is the fencing token returned by OperationStore.AcquireLease.
type Lease struct {
	OperationID  string
	OwnerID      string
	FencingToken int64
	ExpiresAt    time.Time
}

// OperationStore is the State/Persistence port. It owns operation state,
// step leases, and message persistence (MessageStore).
type OperationStore interface {
	MessageStore
	LoadState(ctx context.Context, operationID string) (AgentState, error)
	SaveState(ctx context.Context, state AgentState, expectedStepCount int) error
	AcquireLease(ctx context.Context, request LeaseRequest) (Lease, error)
	ReleaseLease(ctx context.Context, lease Lease) error
}

// StreamChunk is one incremental streaming delta.
type StreamChunk struct {
	OperationID string
	StepIndex   int
	Text        string
	Reasoning   string
	ToolCallID  string
	Metadata    map[string]any
}

// StreamEvent is one live stream/domain event pushed to clients.
type StreamEvent struct {
	OperationID string
	StepIndex   int
	Type        string
	Data        any
}

// StreamSink publishes domain/stream events.
type StreamSink interface {
	PublishEvent(ctx context.Context, event StreamEvent) error
	PublishChunk(ctx context.Context, chunk StreamChunk) error
}

// Clock is the injected wall-clock source. It is structurally identical to
// internal/kernel.Clock, so kernel clocks satisfy this port.
type Clock interface {
	Now() time.Time
}

// ApprovalTicket is the durable handle for a parked approval/prompt/select.
type ApprovalTicket struct {
	ID          string
	OperationID string
	Kind        string
	BatchID     string
	ExpiresAt   time.Time
	Status      string
}

// ApprovalResolution reports how a parked human request was resolved.
type ApprovalResolution struct {
	TicketID    string
	OperationID string
	ResolvedAt  time.Time
	Status      string
	Metadata    map[string]any
}

// ApprovalExpiry reports a timed-out human request.
type ApprovalExpiry struct {
	TicketID    string
	OperationID string
	ExpiredAt   time.Time
	Reason      string
}

// ApprovalTransport persists and resumes human approval/intervention requests.
type ApprovalTransport interface {
	RequestApproval(ctx context.Context, operationID string, request RequestHumanApprovePayload) (ApprovalTicket, error)
	RequestPrompt(ctx context.Context, operationID string, request RequestHumanPromptPayload) (ApprovalTicket, error)
	RequestSelect(ctx context.Context, operationID string, request RequestHumanSelectPayload) (ApprovalTicket, error)
	Resolve(ctx context.Context, resolution ApprovalResolution) error
	Expire(ctx context.Context, expiry ApprovalExpiry) error
}

// QuotaCheckRequest asks whether an operation may spend more.
type QuotaCheckRequest struct {
	OperationID           string
	WorkspaceID           string
	UserID                string
	AgentID               string
	Provider              string
	Model                 string
	EstimatedCostMicroUSD int64
}

// QuotaDecision is the fail-closed billing/quota verdict.
type QuotaDecision struct {
	Allowed           bool
	Reason            string
	RemainingMicroUSD int64
	ResetAt           *time.Time
}

// UsageRecord persists the observed cost/usage for an operation.
type UsageRecord struct {
	OperationID string
	WorkspaceID string
	UserID      string
	AgentID     string
	Provider    string
	Model       string
	Usage       model.Usage
	RecordedAt  time.Time
	// IdempotencyKey deduplicates a retried usage record. Billing adapters
	// persist it as the ledger external_event_id; empty falls back to the
	// operation/time compound.
	IdempotencyKey string
}

// BillingTransport enforces quota and records usage/cost.
type BillingTransport interface {
	CheckQuota(ctx context.Context, request QuotaCheckRequest) (QuotaDecision, error)
	RecordUsage(ctx context.Context, record UsageRecord) error
}

// RuntimeTransports aggregates the nine I/O ports that surround the pure
// AgentRuntime. The nine ports cover all spec §6.3 capabilities:
//   - LLMTransport
//   - ToolDispatcher
//   - SubAgentDispatcher
//   - ContextBuilder (embeds CompressionTransport + BlobResolver)
//   - OperationStore (embeds MessageStore)
//   - StreamSink
//   - Clock
//   - ApprovalTransport
//   - BillingTransport
type RuntimeTransports struct {
	LLM       LLMTransport
	Tools     ToolDispatcher
	SubAgents SubAgentDispatcher
	Context   ContextBuilder
	Store     OperationStore
	Events    StreamSink
	Clock     Clock
	Approvals ApprovalTransport
	Billing   BillingTransport
}

// Validate reports every missing port so L4A-3 wiring fails fast.
func (t RuntimeTransports) Validate() error {
	missing := make([]string, 0, 9)
	if t.LLM == nil {
		missing = append(missing, "LLM")
	}
	if t.Tools == nil {
		missing = append(missing, "Tools")
	}
	if t.SubAgents == nil {
		missing = append(missing, "SubAgents")
	}
	if t.Context == nil {
		missing = append(missing, "Context")
	}
	if t.Store == nil {
		missing = append(missing, "Store")
	}
	if t.Events == nil {
		missing = append(missing, "Events")
	}
	if t.Clock == nil {
		missing = append(missing, "Clock")
	}
	if t.Approvals == nil {
		missing = append(missing, "Approvals")
	}
	if t.Billing == nil {
		missing = append(missing, "Billing")
	}
	if len(missing) > 0 {
		return fmt.Errorf("runtime: missing transports: %s", strings.Join(missing, ", "))
	}
	return nil
}
