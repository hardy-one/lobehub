// Package runtimebridge connects Tier 1 runtime-dependent tool actions and
// eval cases to the L4A-3 StepExecutor / AgentRuntime. Every entry point goes
// through an injectable Invoker so tests use local fakes and deployments
// without a runtime keep existing fail-closed behavior.
package runtimebridge

import (
	"context"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// InvokeRequest describes one durable agent operation.
type InvokeRequest struct {
	OperationID string
	UserID      string
	WorkspaceID string
	AgentID     string
	TopicID     string
	ThreadID    string
	Instruction string
	Model       string
	Provider    string
	MaxSteps    int
	Timeout     time.Duration
	Metadata    map[string]any
}

// InvokeReceipt confirms a started operation.
type InvokeReceipt struct {
	OperationID string
	TopicID     string
	Status      string
}

// InvokeResult is the final outcome of one operation.
type InvokeResult struct {
	OperationID string
	TopicID     string
	Status      string
	Content     string
	Reasoning   string
	Error       string
	Usage       model.Usage
	Steps       int
	DurationMs  int64
}

// Invoker starts and waits for durable agent operations. Start is used by
// background tool actions; Invoke waits until the operation reaches a
// terminal state (used by synchronous callAgent and eval trajectories).
type Invoker interface {
	Start(ctx context.Context, request InvokeRequest) (InvokeReceipt, error)
	Invoke(ctx context.Context, request InvokeRequest) (InvokeResult, error)
}
