package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentabort"
)

// ErrInvalidOperationState is returned when a control operation is not valid
// for the persisted AgentState status.
var ErrInvalidOperationState = errors.New("executor: invalid operation state")

// StartOperation creates a durable operation runtime state and enqueues the
// init step job atomically.
func (e *StepExecutor) StartOperation(
	ctx context.Context,
	input StartOperationInput,
) (runtime.AgentState, error) {
	if e == nil || e.store == nil {
		return runtime.AgentState{}, errors.New("executor: executor is not configured")
	}
	return e.store.StartOperation(ctx, input)
}

// EnqueueUserInput enqueues a user_input step for an existing operation.
func (e *StepExecutor) EnqueueUserInput(
	ctx context.Context,
	operationID string,
	message model.Message,
) (queue.InsertResult, error) {
	state, err := e.store.LoadState(ctx, operationID)
	if err != nil {
		return queue.InsertResult{}, err
	}
	if state.Status.IsTerminal() {
		return queue.InsertResult{}, ErrInvalidOperationState
	}
	return e.store.EnqueueStep(ctx, StepJobArgs{
		OperationID: operationID,
		Input: runtime.StepInput{
			Kind:        runtime.StepUserInput,
			UserMessage: &message,
		},
	}, false)
}

// AbortOperation persists an interrupted state (idempotently) and broadcasts
// `abort:<operationId>` on Redis Pub/Sub so the worker holding the step cancels
// its upstream LLM/tool context immediately.
func (e *StepExecutor) AbortOperation(
	ctx context.Context,
	operationID string,
	signal runtime.CancelSignal,
) (runtime.AgentState, error) {
	if e == nil || e.store == nil {
		return runtime.AgentState{}, errors.New("executor: executor is not configured")
	}
	if strings.TrimSpace(operationID) == "" {
		return runtime.AgentState{}, errors.New("executor: operationId is required")
	}
	now := e.clock().UTC()
	reason := strings.TrimSpace(signal.Reason)
	if reason == "" {
		reason = "user_abort"
		// keep signal reason consistent for the pure StepCancel payload
		signal.Reason = reason
	}

	var publishErr error
	if e.abort != nil {
		abortSignal := agentabort.Signal{
			OperationID: operationID,
			Reason:      reason,
			CanResume:   signal.CanResume,
			RequestedAt: now,
			Metadata:    signal.Metadata,
		}
		if _, err := e.abort.Publish(ctx, abortSignal); err != nil {
			publishErr = err
		}
	}

	tx, err := e.store.pool.Begin(ctx)
	if err != nil {
		return runtime.AgentState{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var raw []byte
	err = tx.QueryRow(ctx, `
		SELECT state FROM operation_runtime_states
		WHERE operation_id = $1 FOR UPDATE`, operationID,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return runtime.AgentState{}, ErrOperationNotFound
	}
	if err != nil {
		return runtime.AgentState{}, err
	}
	var state runtime.AgentState
	if err := json.Unmarshal(raw, &state); err != nil {
		return runtime.AgentState{}, err
	}
	if state.Status == runtime.StatusInterrupted {
		if err := tx.Commit(ctx); err != nil {
			return runtime.AgentState{}, err
		}
		e.publishEvents(ctx, operationID, []runtime.DomainEvent{
			runtime.InterruptedEvent{
				EventBase: runtime.EventBase{
					Type: runtime.EventInterrupted, OperationID: operationID,
					StepIndex: state.StepCount, At: now,
				},
				Reason: reason, CanResume: signal.Resumable(),
			},
		})
		return state, publishErr
	}
	if state.Status.IsTerminal() {
		if err := tx.Commit(ctx); err != nil {
			return runtime.AgentState{}, err
		}
		return state, publishErr
	}
	nextState, instructions, events := runtime.Step(state, runtime.StepInput{
		Kind:   runtime.StepCancel,
		Now:    now,
		Cancel: &signal,
	})
	outcome := e.runCancelInstructions(ctx, &nextState, instructions)
	completion := outcome.completionReason
	if completion == "" {
		completion = "interrupted"
	}
	encoded, err := json.Marshal(nextState)
	if err != nil {
		return runtime.AgentState{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE operation_runtime_states
		SET state = $2::jsonb, step_count = $3, status = $4,
		    wait_kind = NULL, wait_token = NULL, timeout_at = NULL, updated_at = $5
		WHERE operation_id = $1`,
		operationID, string(encoded), nextState.StepCount, string(nextState.Status), now,
	); err != nil {
		return runtime.AgentState{}, err
	}
	if err := e.store.syncOperationRowTx(ctx, tx, nextState, completion, now); err != nil {
		return runtime.AgentState{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_interventions
		SET status = 'cancelled', resolved_at = COALESCE(resolved_at, $2), updated_at = $2,
		    version = version + 1
		WHERE operation_id = $1 AND status IN ('pending', 'published', 'resolving')`,
		operationID, now,
	); err != nil {
		return runtime.AgentState{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return runtime.AgentState{}, err
	}
	e.store.mirrorState(ctx, nextState)
	e.publishEvents(ctx, operationID, events)
	return nextState, publishErr
}

// SuspendOperation parks an operation in waiting_for_human / waiting_device
// (waiting_for_client) / waiting_for_async_tool, persisting the wait timeout
// and scheduling its timeout job atomically.
func (e *StepExecutor) SuspendOperation(
	ctx context.Context,
	operationID, waitKind, reason string,
	deadline time.Time,
) (runtime.AgentState, error) {
	if e == nil || e.store == nil {
		return runtime.AgentState{}, errors.New("executor: executor is not configured")
	}
	waitKind = strings.TrimSpace(waitKind)
	var status runtime.Status
	switch waitKind {
	case WaitKindHuman:
		status = runtime.StatusWaitingForHuman
	case WaitKindDevice, WaitKindClient:
		waitKind = WaitKindDevice
		status = runtime.StatusWaitingForClient
	case WaitKindAsyncTool:
		status = runtime.StatusWaitingForAsyncTool
	default:
		return runtime.AgentState{}, fmt.Errorf("executor: unsupported wait kind %q", waitKind)
	}
	lease, err := e.store.AcquireLease(ctx, runtime.LeaseRequest{
		OperationID: operationID,
		OwnerID:     e.ownerID,
		TTL:         e.leaseTTL,
		Now:         e.clock().UTC(),
	})
	if errors.Is(err, ErrLeaseHeld) || errors.Is(err, ErrLeaseLost) {
		return runtime.AgentState{}, ErrLeaseHeld
	}
	if err != nil {
		return runtime.AgentState{}, err
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.store.ReleaseLease(releaseCtx, lease)
	}()
	state, err := e.store.LoadState(ctx, operationID)
	if err != nil {
		return runtime.AgentState{}, err
	}
	if state.Status.IsTerminal() {
		return runtime.AgentState{}, ErrInvalidOperationState
	}
	now := e.clock().UTC()
	if deadline.IsZero() {
		if status == runtime.StatusWaitingForHuman {
			deadline = now.Add(e.humanTimeout)
		} else {
			deadline = now.Add(e.deviceTTL)
		}
	}
	next := state.Clone()
	next.Status = status
	next.LastModified = now
	if next.Metadata == nil {
		next.Metadata = map[string]any{}
	}
	if reason != "" {
		next.Metadata["waitReason"] = reason
	}
	next.Metadata["waitKind"] = waitKind
	token := fmt.Sprintf("%s:%s:%d", operationID, waitKind, deadline.UTC().UnixNano())
	wait := &PendingWait{Kind: waitKind, Token: token, Deadline: deadline}
	timeoutJob := &TimeoutJobArgs{
		OperationID: operationID,
		WaitKind:    waitKind,
		WaitToken:   token,
		Deadline:    deadline,
	}
	commit := CommitStepInput{
		OperationID:       operationID,
		Lease:             lease,
		PreviousStepCount: state.StepCount,
		State:             next,
		Wait:              wait,
		TimeoutJob:        timeoutJob,
	}
	if err := e.store.CommitStep(ctx, commit); err != nil {
		return runtime.AgentState{}, err
	}
	_ = e.transports.Events.PublishEvent(ctx, runtime.StreamEvent{
		OperationID: operationID,
		StepIndex:   next.StepCount,
		Type:        "operation_suspended",
		Data: map[string]any{
			"operationId": operationID,
			"waitKind":    waitKind,
			"reason":      reason,
			"deadline":    deadline.UTC(),
			"waitToken":   token,
		},
	})
	return next, nil
}

// ResumeOperation enqueues a resume step for an interrupted or waiting_device
// operation and clears the wait token atomically.
func (e *StepExecutor) ResumeOperation(
	ctx context.Context,
	operationID string,
	signal runtime.ResumeSignal,
) (queue.InsertResult, error) {
	if e == nil || e.store == nil {
		return queue.InsertResult{}, errors.New("executor: executor is not configured")
	}
	state, err := e.store.LoadState(ctx, operationID)
	if err != nil {
		return queue.InsertResult{}, err
	}
	if state.Status != runtime.StatusInterrupted && state.Status != runtime.StatusWaitingForClient {
		return queue.InsertResult{}, ErrInvalidOperationState
	}
	return e.store.EnqueueStep(ctx, StepJobArgs{
		OperationID: operationID,
		Input: runtime.StepInput{
			Kind:   runtime.StepResume,
			Resume: &signal,
		},
	}, true)
}

// ReapExpiredWaits harvests every waiting operation whose timeout elapsed.
func (e *StepExecutor) ReapExpiredWaits(ctx context.Context, now time.Time) (int, error) {
	if e == nil || e.store == nil {
		return 0, errors.New("executor: executor is not configured")
	}
	if now.IsZero() {
		now = e.clock().UTC()
	}
	items, err := e.store.ListExpiredWaits(ctx, now, 100)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range items {
		err := e.ProcessTimeout(ctx, TimeoutJobArgs{
			OperationID: item.OperationID,
			WaitKind:    item.WaitKind,
			WaitToken:   item.WaitToken,
			Deadline:    item.TimeoutAt,
		})
		if err != nil {
			var snooze *queue.JobSnoozeError
			if errors.As(err, &snooze) {
				continue
			}
			return processed, err
		}
		processed++
	}
	return processed, nil
}

// ReapExpiredLeases removes expired operation lease rows.
func (e *StepExecutor) ReapExpiredLeases(ctx context.Context, now time.Time) (int64, error) {
	if e == nil || e.store == nil {
		return 0, errors.New("executor: executor is not configured")
	}
	if now.IsZero() {
		now = e.clock().UTC()
	}
	return e.store.Leases().DeleteExpiredLeases(ctx, now)
}

// HandleInterventionResolved is the application hook that turns a committed
// intervention resolution into the matching human_*_result step job.
func (e *StepExecutor) HandleInterventionResolved(
	ctx context.Context,
	event app.InterventionResolutionEvent,
) error {
	if e == nil || e.store == nil || event.OperationID == "" {
		return nil
	}
	state, err := e.store.LoadState(ctx, event.OperationID)
	if errors.Is(err, ErrOperationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if state.Status != runtime.StatusWaitingForHuman {
		return nil
	}
	kind := ""
	if len(event.Items) > 0 {
		kind = event.Items[0].InteractionKind
	}
	var input runtime.StepInput
	if kind == core.InterventionKindToolApproval {
		decisions := approvalDecisions(event)
		input = runtime.StepInput{
			Kind:         runtime.StepHumanApproveResult,
			HumanApprove: &runtime.HumanApproveResult{Decisions: decisions},
		}
	} else if state.PendingSelect != nil {
		selected, custom := selectResult(event.Action)
		input = runtime.StepInput{
			Kind:        runtime.StepHumanSelectResult,
			HumanSelect: &runtime.HumanSelectResult{Selected: selected, Custom: custom},
		}
	} else {
		answer := promptResult(event.Action)
		input = runtime.StepInput{
			Kind:        runtime.StepHumanPromptResult,
			HumanPrompt: &runtime.HumanPromptResult{Answer: answer},
		}
	}
	_, err = e.store.EnqueueStep(ctx, StepJobArgs{
		OperationID: event.OperationID,
		Input:       input,
	}, true)
	return err
}

// HandleInterventionCancelled maps an intervention cancellation into a
// reject_continue/stop decision so a parked operation does not hang forever.
func (e *StepExecutor) HandleInterventionCancelled(
	ctx context.Context,
	event app.InterventionResolutionEvent,
) error {
	if e == nil || e.store == nil || event.OperationID == "" || len(event.Items) == 0 {
		return nil
	}
	state, err := e.store.LoadState(ctx, event.OperationID)
	if errors.Is(err, ErrOperationNotFound) || err != nil {
		return err
	}
	if state.Status != runtime.StatusWaitingForHuman {
		return nil
	}
	item := event.Items[0]
	var input runtime.StepInput
	if item.InteractionKind == core.InterventionKindToolApproval {
		decisions := make([]runtime.HumanApproveDecision, 0, len(event.Items))
		for _, current := range event.Items {
			decisions = append(decisions, runtime.HumanApproveDecision{
				ToolCallID: current.ToolCallID,
				Action:     runtime.ApprovalActionRejectContinue,
				Reason:     "intervention_cancelled",
			})
		}
		input = runtime.StepInput{
			Kind:         runtime.StepHumanApproveResult,
			HumanApprove: &runtime.HumanApproveResult{Decisions: decisions},
		}
	} else if state.PendingSelect != nil {
		input = runtime.StepInput{
			Kind:        runtime.StepHumanSelectResult,
			HumanSelect: &runtime.HumanSelectResult{},
		}
	} else {
		input = runtime.StepInput{
			Kind:        runtime.StepHumanPromptResult,
			HumanPrompt: &runtime.HumanPromptResult{Answer: ""},
		}
	}
	_, err = e.store.EnqueueStep(ctx, StepJobArgs{
		OperationID: event.OperationID,
		Input:       input,
	}, true)
	return err
}

func approvalDecisions(event app.InterventionResolutionEvent) []runtime.HumanApproveDecision {
	actionType := stringValue(event.Action["type"])
	editedArguments := encodedArguments(event.Action["editedArguments"])
	reason := stringValue(event.Action["reason"])
	decisions := make([]runtime.HumanApproveDecision, 0, len(event.Items))
	for _, item := range event.Items {
		decision := runtime.HumanApproveDecision{
			ToolCallID: item.ToolCallID,
			Reason:     reason,
		}
		switch actionType {
		case "", core.AllowedActionApprove:
			decision.Action = runtime.ApprovalActionApprove
			decision.Approved = true
		case core.AllowedActionApproveRemember:
			decision.Action = runtime.ApprovalActionApproveRemember
			decision.Approved = true
			decision.Remember = true
		case core.AllowedActionEditArguments:
			decision.Action = runtime.ApprovalActionApprove
			decision.Approved = true
			decision.ArgumentsOverride = editedArguments
		case core.AllowedActionRejectContinue:
			decision.Action = runtime.ApprovalActionRejectContinue
		case core.AllowedActionStop, core.AllowedActionCancelInteraction:
			decision.Action = runtime.ApprovalActionStop
		default:
			decision.Action = runtime.ApprovalActionRejectContinue
		}
		if decision.ArgumentsOverride == "" {
			decision.ArgumentsOverride = editedArguments
		}
		decisions = append(decisions, decision)
	}
	return decisions
}

func promptResult(action map[string]any) string {
	for _, key := range []string{"answer", "text", "custom", "value"} {
		if value := stringValue(action[key]); value != "" {
			return value
		}
	}
	switch value := action["answers"].(type) {
	case string:
		return value
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if text := stringValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			if text := stringValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func selectResult(action map[string]any) ([]string, string) {
	selected := stringSliceValue(action["selected"])
	if len(selected) == 0 {
		selected = stringSliceValue(action["values"])
	}
	if len(selected) == 0 {
		selected = stringSliceValue(action["answers"])
	}
	custom := stringValue(action["custom"])
	if custom == "" {
		custom = stringValue(action["answer"])
	}
	return selected, custom
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func stringSliceValue(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := stringValue(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func encodedArguments(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}
