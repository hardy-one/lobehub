package runtimebridge

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/executor"
)

// OperationSource abstracts the StepExecutor operations needed by the
// invoker: starting a durable operation and reading its persisted state.
type OperationSource interface {
	StartOperation(ctx context.Context, input executor.StartOperationInput) (runtime.AgentState, error)
	LoadState(ctx context.Context, operationID string) (runtime.AgentState, error)
}

type stepExecutorSource struct {
	executor *executor.StepExecutor
}

func (s *stepExecutorSource) StartOperation(
	ctx context.Context,
	input executor.StartOperationInput,
) (runtime.AgentState, error) {
	return s.executor.StartOperation(ctx, input)
}

func (s *stepExecutorSource) LoadState(
	ctx context.Context,
	operationID string,
) (runtime.AgentState, error) {
	return s.executor.Store().LoadState(ctx, operationID)
}

// NewStepExecutorSource adapts the real L4A-3 StepExecutor to OperationSource.
func NewStepExecutorSource(stepExecutor *executor.StepExecutor) (OperationSource, error) {
	if stepExecutor == nil {
		return nil, errors.New("runtimebridge: step executor is required")
	}
	return &stepExecutorSource{executor: stepExecutor}, nil
}

// StepExecutorInvoker implements Invoker over the durable L4A-3 operation
// store. Start only enqueues work (River workers run the steps); Invoke waits
// by polling the persisted AgentState until terminal.
type StepExecutorInvoker struct {
	source       OperationSource
	pollInterval time.Duration
}

// NewStepExecutorInvoker builds an invoker over source.
func NewStepExecutorInvoker(source OperationSource, pollInterval time.Duration) (*StepExecutorInvoker, error) {
	if source == nil {
		return nil, errors.New("runtimebridge: operation source is required")
	}
	if pollInterval <= 0 {
		pollInterval = 50 * time.Millisecond
	}
	return &StepExecutorInvoker{source: source, pollInterval: pollInterval}, nil
}

func (i *StepExecutorInvoker) startInput(request InvokeRequest) (executor.StartOperationInput, error) {
	if strings.TrimSpace(request.UserID) == "" {
		return executor.StartOperationInput{}, errors.New("runtimebridge: user id is required")
	}
	operationID := strings.TrimSpace(request.OperationID)
	if operationID == "" {
		operationID = "op_" + uuid.NewString()
	}
	input := executor.StartOperationInput{
		OperationID: operationID,
		UserID:      strings.TrimSpace(request.UserID),
		WorkspaceID: strings.TrimSpace(request.WorkspaceID),
		AgentID:     strings.TrimSpace(request.AgentID),
		TopicID:     strings.TrimSpace(request.TopicID),
		ThreadID:    strings.TrimSpace(request.ThreadID),
		Model:       strings.TrimSpace(request.Model),
		Provider:    strings.TrimSpace(request.Provider),
		MaxSteps:    request.MaxSteps,
		Metadata:    request.Metadata,
	}
	if request.Timeout > 0 {
		input.TimeLimit = &runtime.TimeLimit{
			Deadline:  time.Now().UTC().Add(request.Timeout),
			TimeoutMs: request.Timeout.Milliseconds(),
		}
	}
	if instruction := strings.TrimSpace(request.Instruction); instruction != "" {
		input.UserMessage = &model.Message{
			ID:      "msg_" + uuid.NewString(),
			Role:    model.RoleUser,
			Content: instruction,
		}
	}
	return input, nil
}

// Start creates the durable operation and enqueues its init step.
func (i *StepExecutorInvoker) Start(ctx context.Context, request InvokeRequest) (InvokeReceipt, error) {
	if i == nil || i.source == nil {
		return InvokeReceipt{}, errors.New("runtimebridge: invoker is not configured")
	}
	input, err := i.startInput(request)
	if err != nil {
		return InvokeReceipt{}, err
	}
	state, err := i.source.StartOperation(ctx, input)
	if err != nil {
		return InvokeReceipt{}, err
	}
	return InvokeReceipt{
		OperationID: state.OperationID,
		TopicID:     firstNonEmptyString(state.TopicID, input.TopicID),
		Status:      string(state.Status),
	}, nil
}

// Invoke starts the operation and waits for its terminal state.
func (i *StepExecutorInvoker) Invoke(ctx context.Context, request InvokeRequest) (InvokeResult, error) {
	receipt, err := i.Start(ctx, request)
	if err != nil {
		return InvokeResult{}, err
	}
	startedAt := time.Now()
	for {
		state, loadErr := i.source.LoadState(ctx, receipt.OperationID)
		if loadErr == nil && state.Status.IsTerminal() {
			return invokeResultFromState(state, time.Since(startedAt)), nil
		}
		if loadErr != nil && !isTransientLoadError(loadErr) {
			return InvokeResult{}, loadErr
		}
		select {
		case <-ctx.Done():
			return InvokeResult{
				OperationID: receipt.OperationID,
				TopicID:     receipt.TopicID,
				Status:      "timeout",
				Error:       ctx.Err().Error(),
			}, ctx.Err()
		case <-time.After(i.pollInterval):
		}
	}
}

func isTransientLoadError(err error) bool {
	// A just-created operation may not be visible yet; keep polling only for
	// the not-found sentinel and surface any real storage error immediately.
	return errors.Is(err, executor.ErrOperationNotFound)
}

func invokeResultFromState(state runtime.AgentState, elapsed time.Duration) InvokeResult {
	result := InvokeResult{
		OperationID: state.OperationID,
		TopicID:     state.TopicID,
		Usage:       state.Usage,
		Steps:       state.StepCount,
		DurationMs:  elapsed.Milliseconds(),
		Status:      string(state.Status),
	}
	if state.Status == runtime.StatusDone {
		result.Status = "completed"
	}
	for index := len(state.Messages) - 1; index >= 0; index-- {
		message := state.Messages[index]
		if message.Role != model.RoleAssistant {
			continue
		}
		result.Content = message.Content
		break
	}
	if state.Error != nil {
		result.Error = state.Error.Message
		if result.Status == "completed" {
			result.Status = "error"
		}
	}
	if state.Interruption != nil && result.Error == "" {
		result.Error = state.Interruption.Reason
		result.Status = "error"
	}
	return result
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

var _ Invoker = (*StepExecutorInvoker)(nil)
