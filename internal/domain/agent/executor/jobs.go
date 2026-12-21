package executor

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
)

const (
	// JobKindStep is the River job kind for one AgentRuntime step execution.
	JobKindStep = "agent_operation_step"
	// JobKindTimeout is the River job kind for waiting timeout harvesting.
	JobKindTimeout = "agent_operation_timeout"

	// DefaultLeaseTTL bounds one step execution lease.
	DefaultLeaseTTL = 45 * time.Second
	// DefaultHumanTimeout parks waiting_for_human operations for 24h by default.
	DefaultHumanTimeout = 24 * time.Hour
	// DefaultDeviceTimeout parks waiting_device/waiting_for_client operations for 30m.
	DefaultDeviceTimeout = 30 * time.Minute
	// DefaultInstanceID identifies this executor process for lease ownership.
	DefaultInstanceID = "lobe-core"
)

// StepJobArgs is the durable River job payload for one Step execution. The
// observation/control input is carried in Input; the executor runs Step on the
// current persisted AgentState, executes the resulting instructions, and
// atomically persists the new state plus the next step job.
type StepJobArgs struct {
	OperationID string            `json:"operationId"`
	Input       runtime.StepInput `json:"input"`
	// WaitToken fences timeout jobs against a newer wait on the same operation.
	WaitToken string `json:"waitToken,omitempty"`
	// SkipLeaseResume marks jobs that do not change AgentState (timeouts use
	// their own job kind).
}

// Kind implements queue.JobArgs.
func (StepJobArgs) Kind() string { return JobKindStep }

// TimeoutJobArgs is the scheduled River job that harvests an expired
// waiting_for_human / waiting_device suspension.
type TimeoutJobArgs struct {
	OperationID string    `json:"operationId"`
	WaitKind    string    `json:"waitKind"`
	WaitToken   string    `json:"waitToken"`
	Deadline    time.Time `json:"deadline"`
}

// Kind implements queue.JobArgs.
func (TimeoutJobArgs) Kind() string { return JobKindTimeout }

// WaitKind constants persisted in operation_runtime_states.wait_kind.
const (
	WaitKindHuman     = "human"
	WaitKindDevice    = "device"
	WaitKindAsyncTool = "async_tool"
	WaitKindClient    = "client"
)

// RuntimeMeta is the non-state metadata stored alongside operation runtime state.
type RuntimeMeta struct {
	OperationID string
	StepCount   int
	Status      runtime.Status
	WaitKind    string
	WaitToken   string
	TimeoutAt   *time.Time
	LeaseOwner  string
	Fencing     int64
	UpdatedAt   time.Time
}

// StartOperationInput configures a new durable AgentRuntime operation.
type StartOperationInput struct {
	OperationID string
	UserID      string
	WorkspaceID string
	AgentID     string
	TopicID     string
	ThreadID    string
	Model       string
	Provider    string
	MaxSteps    int
	TimeLimit   *runtime.TimeLimit
	CostLimit   *runtime.CostLimit
	Metadata    map[string]any
	UserMessage *model.Message
}
