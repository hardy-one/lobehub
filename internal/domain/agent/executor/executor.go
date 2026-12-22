package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	agentcontext "github.com/hardy-one/lobehub-native/internal/domain/agent/context"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentabort"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentlease"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream"
)

// Config configures a StepExecutor. Pool and Queue are required; Redis enables
// the AgentStateManager mirror, StreamEnvelope Redis Streams, abort Pub/Sub and
// the Redis lease fast path. Transports supplies the nine RuntimeTransports
// ports; real implementations are filled in for Store/Events/Approvals/Clock
// when omitted.
type Config struct {
	Pool   *pgxpool.Pool
	Queue  *queue.Client
	Redis  *platformredis.Manager
	Logger *slog.Logger

	Transports   runtime.RuntimeTransports
	ToolRegistry *tools.Registry

	Clock         func() time.Time
	LeaseTTL      time.Duration
	HumanTimeout  time.Duration
	DeviceTimeout time.Duration
	WorkerID      string

	StateManager *agentstate.Store
	StreamStore  *agentstream.Store
	AbortStore   *agentabort.Store
	LeaseRedis   *agentlease.Store
	Operation    *PGOperationStore
	Approvals    *PGApprovalTransport
}

// StepExecutor drives AgentRuntime.Step on River workers, executes its
// instructions through RuntimeTransports, persists state/fencing atomically,
// and exposes Abort/suspension/timeout/recovery controls.
type StepExecutor struct {
	cfg          Config
	store        *PGOperationStore
	transports   runtime.RuntimeTransports
	clock        func() time.Time
	logger       *slog.Logger
	ownerID      string
	leaseTTL     time.Duration
	humanTimeout time.Duration
	deviceTTL    time.Duration
	abort        *agentabort.Store
	streamStore  *agentstream.Store
}

type runtimeClock struct{ now func() time.Time }

func (c runtimeClock) Now() time.Time { return c.now() }

// New validates dependencies and constructs a StepExecutor.
func New(cfg Config) (*StepExecutor, error) {
	if cfg.Pool == nil {
		return nil, errors.New("executor: PostgreSQL pool is required")
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	leaseTTL := cfg.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = DefaultLeaseTTL
	}
	humanTimeout := cfg.HumanTimeout
	if humanTimeout <= 0 {
		humanTimeout = DefaultHumanTimeout
	}
	deviceTTL := cfg.DeviceTimeout
	if deviceTTL <= 0 {
		deviceTTL = DefaultDeviceTimeout
	}
	owner := strings.TrimSpace(cfg.WorkerID)
	if owner == "" {
		owner = fmt.Sprintf("%s-%d-%d", DefaultInstanceID, os.Getpid(), time.Now().UnixNano())
	}
	stateManager := cfg.StateManager
	streamStore := cfg.StreamStore
	abortStore := cfg.AbortStore
	leaseRedis := cfg.LeaseRedis
	if cfg.Redis != nil {
		if stateManager == nil {
			stateManager = agentstate.New(cfg.Redis, agentstate.WithClock(clock))
		}
		if streamStore == nil {
			streamStore = agentstream.New(cfg.Redis, agentstream.WithClock(clock))
		}
		if abortStore == nil {
			abortStore = agentabort.New(cfg.Redis)
		}
		if leaseRedis == nil {
			leaseRedis = agentlease.New(cfg.Redis)
		}
	}
	store := cfg.Operation
	if store == nil {
		leases := NewLeaseStore(cfg.Pool, leaseRedis, clock, leaseTTL)
		store = NewPGOperationStore(cfg.Pool, cfg.Queue, leases, stateManager, clock, logger)
	}
	store.humanTimeout = humanTimeout
	store.deviceTimeout = deviceTTL

	transports := cfg.Transports
	if transports.Store == nil {
		transports.Store = store
	}
	if transports.Events == nil && streamStore != nil {
		transports.Events = NewRedisStreamSink(streamStore, clock)
	}
	if transports.Clock == nil {
		transports.Clock = runtimeClock{now: clock}
	}
	if transports.Tools == nil && cfg.ToolRegistry != nil {
		transports.Tools = NewRegistryToolDispatcher(cfg.ToolRegistry)
	}
	approvals := cfg.Approvals
	if approvals == nil {
		approvals = NewPGApprovalTransport(cfg.Pool, clock, humanTimeout)
	}
	if transports.Approvals == nil {
		transports.Approvals = approvals
	}
	if err := transports.Validate(); err != nil {
		return nil, fmt.Errorf("executor: %w", err)
	}
	return &StepExecutor{
		cfg:          cfg,
		store:        store,
		transports:   transports,
		clock:        clock,
		logger:       logger,
		ownerID:      owner,
		leaseTTL:     leaseTTL,
		humanTimeout: humanTimeout,
		deviceTTL:    deviceTTL,
		abort:        abortStore,
		streamStore:  streamStore,
	}, nil
}

// Store exposes the durable operation runtime store.
func (e *StepExecutor) Store() *PGOperationStore {
	if e == nil {
		return nil
	}
	return e.store
}

// StreamStore exposes the Redis Streams StreamEnvelope store (may be nil).
func (e *StepExecutor) StreamStore() *agentstream.Store {
	if e == nil {
		return nil
	}
	return e.streamStore
}

// Transports exposes the wired RuntimeTransports.
func (e *StepExecutor) Transports() runtime.RuntimeTransports {
	if e == nil {
		return runtime.RuntimeTransports{}
	}
	return e.transports
}

// RegisterWorkers registers the step and timeout River workers.
func (e *StepExecutor) RegisterWorkers(workers *queue.Workers) error {
	if workers == nil {
		return errors.New("executor: nil workers registry")
	}
	if err := queue.AddWorker[StepJobArgs](workers, &stepWorker{engine: e}, queue.WorkerOptions{Timeout: 5 * time.Minute}); err != nil {
		return err
	}
	return queue.AddWorker[TimeoutJobArgs](workers, &timeoutWorker{engine: e}, queue.WorkerOptions{Timeout: time.Minute})
}

type stepWorker struct {
	queue.WorkerDefaults[StepJobArgs]
	engine *StepExecutor
}

func (w *stepWorker) Work(ctx context.Context, job *queue.Job[StepJobArgs]) error {
	return w.engine.ProcessStep(ctx, job.Args)
}

type timeoutWorker struct {
	queue.WorkerDefaults[TimeoutJobArgs]
	engine *StepExecutor
}

func (w *timeoutWorker) Work(ctx context.Context, job *queue.Job[TimeoutJobArgs]) error {
	return w.engine.ProcessTimeout(ctx, job.Args)
}

type abortTracker struct {
	canceled atomic.Bool
	mu       sync.Mutex
	signal   *agentabort.Signal
}

func (a *abortTracker) set(signal agentabort.Signal) {
	a.mu.Lock()
	copied := signal
	a.signal = &copied
	a.mu.Unlock()
	a.canceled.Store(true)
}

func (a *abortTracker) aborted() bool {
	return a != nil && a.canceled.Load()
}

func (a *abortTracker) get() *agentabort.Signal {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signal == nil {
		return nil
	}
	copied := *a.signal
	return &copied
}

// ProcessStep runs one AgentRuntime Step job.
func (e *StepExecutor) ProcessStep(ctx context.Context, args StepJobArgs) error {
	if e == nil || e.store == nil {
		return errors.New("executor: executor is not configured")
	}
	if strings.TrimSpace(args.OperationID) == "" {
		return errors.New("executor: step job operationId is required")
	}
	input := args.Input
	return e.process(ctx, args.OperationID, &input, args.WaitToken, false)
}

// ProcessTimeout harvests one expired waiting suspension.
func (e *StepExecutor) ProcessTimeout(ctx context.Context, args TimeoutJobArgs) error {
	if e == nil || e.store == nil {
		return errors.New("executor: executor is not configured")
	}
	if strings.TrimSpace(args.OperationID) == "" {
		return errors.New("executor: timeout job operationId is required")
	}
	return e.process(ctx, args.OperationID, nil, args.WaitToken, true)
}

// ProcessStepJob is an alias for tests/tools invoking a step synchronously.
func (e *StepExecutor) ProcessStepJob(ctx context.Context, args StepJobArgs) error {
	return e.ProcessStep(ctx, args)
}

func (e *StepExecutor) process(
	ctx context.Context,
	operationID string,
	stepInput *runtime.StepInput,
	waitToken string,
	isTimeout bool,
) error {
	workCtx := ctx
	var cancel context.CancelFunc
	tracker := &abortTracker{}
	if e.abort != nil {
		workCtx, cancel = context.WithCancel(ctx)
		defer cancel()
		sub, err := e.abort.Subscribe(ctx, operationID)
		if err != nil {
			e.logger.WarnContext(ctx, "executor: abort subscribe failed", "operation_id", operationID, "error", err)
		} else {
			defer func() { _ = sub.Close() }()
			go func() {
				signal, waitErr := sub.Wait(workCtx)
				if waitErr != nil {
					return
				}
				tracker.set(signal)
				cancel()
			}()
		}
	}

	lease, err := e.store.AcquireLease(ctx, runtime.LeaseRequest{
		OperationID: operationID,
		OwnerID:     e.ownerID,
		TTL:         e.leaseTTL,
		Now:         e.clock().UTC(),
	})
	if errors.Is(err, ErrLeaseHeld) || errors.Is(err, ErrLeaseLost) {
		return queue.JobSnooze(500 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer releaseCancel()
		if releaseErr := e.store.ReleaseLease(releaseCtx, lease); releaseErr != nil && !errors.Is(releaseErr, ErrLeaseLost) {
			e.logger.WarnContext(releaseCtx, "executor: release lease failed", "operation_id", operationID, "error", releaseErr)
		}
	}
	defer release()

	state, err := e.store.LoadState(ctx, operationID)
	if err != nil {
		return err
	}
	meta, err := e.store.LoadRuntimeMeta(ctx, operationID)
	if err != nil {
		return err
	}
	if state.Status.IsTerminal() {
		return nil
	}
	if isTimeout {
		return e.processTimeout(ctx, workCtx, lease, state, meta, waitToken)
	}
	if stepInput == nil {
		return errors.New("executor: step input is required")
	}
	input := *stepInput
	input.Now = e.clock().UTC()

	nextState, instructions, events := runtime.Step(state, input)
	outcome, fatalErr := e.runInstructions(workCtx, ctx, &nextState, instructions, tracker)
	if fatalErr != nil {
		if tracker.aborted() {
			nextState, instructions, events = e.applyAbort(nextState, tracker.get(), events)
			outcome = e.runCancelInstructions(ctx, &nextState, instructions)
		} else {
			return fatalErr
		}
	}
	if tracker.aborted() && nextState.Status != runtime.StatusInterrupted && !nextState.Status.IsTerminal() {
		nextState, instructions, events = e.applyAbort(nextState, tracker.get(), events)
		outcome = e.runCancelInstructions(ctx, &nextState, instructions)
	}
	if outcome.errorInput != nil {
		nextInput := runtime.StepInput{
			Kind:  runtime.StepError,
			Now:   e.clock().UTC(),
			Error: outcome.errorInput,
		}
		outcome.nextInput = &nextInput
	}

	wait, timeoutJob, nextJob := e.planContinuation(operationID, nextState, outcome)
	commit := CommitStepInput{
		OperationID:                operationID,
		Lease:                      lease,
		PreviousStepCount:          state.StepCount,
		State:                      nextState,
		CompletionReason:           outcome.completionReason,
		Wait:                       wait,
		Interventions:              outcome.plans,
		NextJob:                    nextJob,
		TimeoutJob:                 timeoutJob,
		TerminalInterventionStatus: outcome.terminalInterventionStatus,
	}
	if err := e.store.CommitStep(ctx, commit); err != nil {
		if errors.Is(err, ErrLeaseLost) {
			e.logger.WarnContext(ctx, "executor: lease lost before commit", "operation_id", operationID)
			return nil
		}
		return err
	}
	release()
	e.publishEvents(ctx, operationID, events)
	return nil
}

func (e *StepExecutor) processTimeout(
	ctx, workCtx context.Context,
	lease runtime.Lease,
	state runtime.AgentState,
	meta RuntimeMeta,
	waitToken string,
) error {
	if waitToken != "" && meta.WaitToken != "" && waitToken != meta.WaitToken {
		return nil
	}
	now := e.clock().UTC()
	if meta.TimeoutAt != nil && meta.TimeoutAt.After(now) {
		return nil
	}
	waitKind := meta.WaitKind
	if waitKind == "" {
		waitKind = WaitKindHuman
	}
	input := runtime.StepInput{
		Kind: runtime.StepError,
		Now:  now,
		Error: &runtime.RuntimeError{
			Code:      "timeout",
			Message:   fmt.Sprintf("operation timed out while waiting for %s", waitKind),
			Retryable: false,
		},
	}
	nextState, instructions, events := runtime.Step(state, input)
	if _, err := e.runInstructions(workCtx, ctx, &nextState, instructions, &abortTracker{}); err != nil {
		return err
	}
	commit := CommitStepInput{
		OperationID:                state.OperationID,
		Lease:                      lease,
		PreviousStepCount:          state.StepCount,
		State:                      nextState,
		CompletionReason:           "error",
		TerminalInterventionStatus: "timed_out",
	}
	if err := e.store.CommitStep(ctx, commit); err != nil {
		if errors.Is(err, ErrLeaseLost) {
			return nil
		}
		return err
	}
	e.publishEvents(ctx, state.OperationID, events)
	e.logger.InfoContext(ctx, "executor: waiting timeout harvested",
		"operation_id", state.OperationID, "wait_kind", waitKind)
	return nil
}

type instructionOutcome struct {
	nextInput                  *runtime.StepInput
	plans                      []InterventionPlan
	waitKind                   string
	waitDeadline               time.Time
	completionReason           string
	terminalInterventionStatus string
	errorInput                 *runtime.RuntimeError
}

func (e *StepExecutor) runInstructions(
	workCtx, parentCtx context.Context,
	state *runtime.AgentState,
	instructions []runtime.Instruction,
	tracker *abortTracker,
) (instructionOutcome, error) {
	var outcome instructionOutcome
	for _, instruction := range instructions {
		if tracker.aborted() || workCtx.Err() != nil {
			if tracker.aborted() {
				return outcome, nil
			}
		}
		switch ins := instruction.(type) {
		case runtime.CallLLM:
			if tracker.aborted() {
				return outcome, nil
			}
			if e.transports.Billing != nil {
				decision, err := e.transports.Billing.CheckQuota(workCtx, runtime.QuotaCheckRequest{
					OperationID: state.OperationID,
					WorkspaceID: state.WorkspaceID,
					UserID:      state.UserID,
					AgentID:     state.AgentID,
					Provider:    state.Provider,
					Model:       state.Model,
				})
				if err != nil {
					outcome.errorInput = &runtime.RuntimeError{Code: "billing_error", Message: err.Error(), Retryable: true}
					return outcome, nil
				}
				if !decision.Allowed {
					outcome.errorInput = &runtime.RuntimeError{Code: "cost_limit_exceeded", Message: decision.Reason, Retryable: false}
					return outcome, nil
				}
			}
			request := buildLLMRequest(state, ins.Payload)
			response, err := e.transports.LLM.Call(workCtx, request, func(chunk runtime.LLMChunk) error {
				return e.transports.Events.PublishChunk(parentCtx, runtime.StreamChunk{
					OperationID: state.OperationID,
					StepIndex:   state.StepCount,
					Text:        chunk.Text,
					Reasoning:   chunk.Reasoning,
					ToolCallID:  chunk.ToolCallID,
				})
			})
			if err != nil {
				if tracker.aborted() {
					return outcome, nil
				}
				if workCtx.Err() != nil {
					return outcome, workCtx.Err()
				}
				outcome.errorInput = &runtime.RuntimeError{Code: "llm_error", Message: err.Error(), Retryable: true}
				return outcome, nil
			}
			if tracker.aborted() {
				return outcome, nil
			}
			executableCalls, approvalCalls := PartitionApprovalTools(e.cfg.ToolRegistry, response.ToolCalls)
			llmResult := runtime.LLMResult{
				ParentMessageID:    ins.Payload.ParentMessageID,
				AssistantMessageID: ins.Payload.AssistantMessageID,
				Content:            response.Content,
				ContentParts:       response.ContentParts,
				Reasoning:          response.Reasoning,
				ToolCalls:          executableCalls,
				ApprovalTools:      approvalCalls,
				SubAgentTasks:      response.SubAgentTasks,
				RawToolCallCount:   len(response.ToolCalls),
				Usage:              response.Usage,
			}
			if mode, ok := state.Metadata["approvalMode"].(string); ok {
				llmResult.ApprovalMode = mode
			}
			next := runtime.StepInput{Kind: runtime.StepLLMResult, LLM: &llmResult}
			outcome.nextInput = &next
			if e.transports.Billing != nil {
				_ = e.transports.Billing.RecordUsage(parentCtx, runtime.UsageRecord{
					OperationID:    state.OperationID,
					WorkspaceID:    state.WorkspaceID,
					UserID:         state.UserID,
					AgentID:        state.AgentID,
					Provider:       state.Provider,
					Model:          state.Model,
					Usage:          response.Usage,
					RecordedAt:     e.clock().UTC(),
					IdempotencyKey: fmt.Sprintf("%s:step:%d:llm", state.OperationID, state.StepCount),
				})
			}
		case runtime.CallToolsBatch:
			if tracker.aborted() {
				return outcome, nil
			}
			request := runtime.ToolDispatchRequest{
				OperationID:            state.OperationID,
				StepIndex:              state.StepCount,
				ParentMessageID:        ins.Payload.ParentMessageID,
				Calls:                  ins.Payload.ToolsCalling,
				ExistingToolMessageIDs: ins.Payload.ExistingToolMessageIDs,
				SkipCreateToolMessage:  ins.Payload.SkipCreateToolMessage,
				State:                  *state,
			}
			batch, err := e.transports.Tools.DispatchBatch(workCtx, request)
			if err != nil {
				if tracker.aborted() {
					return outcome, nil
				}
				if workCtx.Err() != nil {
					return outcome, workCtx.Err()
				}
				outcome.errorInput = &runtime.RuntimeError{Code: "tool_dispatch_error", Message: err.Error(), Retryable: true}
				return outcome, nil
			}
			if tracker.aborted() {
				return outcome, nil
			}
			next := runtime.StepInput{Kind: runtime.StepToolsBatchResult, Tools: &batch}
			outcome.nextInput = &next
			if e.transports.Billing != nil {
				usage := model.Usage{}
				for _, result := range batch.Results {
					usage.Add(result.Usage)
				}
				if usage.ToolCalls > 0 || usage.CostMicroUSD > 0 {
					_ = e.transports.Billing.RecordUsage(parentCtx, runtime.UsageRecord{
						OperationID: state.OperationID, WorkspaceID: state.WorkspaceID,
						UserID: state.UserID, AgentID: state.AgentID,
						Provider: state.Provider, Model: state.Model,
						Usage: usage, RecordedAt: e.clock().UTC(),
						IdempotencyKey: fmt.Sprintf("%s:step:%d:tools", state.OperationID, state.StepCount),
					})
				}
			}
		case runtime.CompressContext:
			if tracker.aborted() {
				return outcome, nil
			}
			compressed, err := e.transports.Context.Compress(workCtx, agentcontext.CompressionInput{
				ParentMessageID:   ins.Payload.ParentMessageID,
				CurrentTokenCount: ins.Payload.CurrentTokenCount,
				Threshold:         ins.Payload.Threshold,
				ExistingSummary:   ins.Payload.ExistingSummary,
				KeepRecentTokens:  ins.Payload.KeepRecentTokens,
				Messages:          ins.Payload.Messages,
				CheapModelOnly:    ins.Payload.CheapModelOnly,
			})
			if err != nil {
				if tracker.aborted() {
					return outcome, nil
				}
				if workCtx.Err() != nil {
					return outcome, workCtx.Err()
				}
				outcome.errorInput = &runtime.RuntimeError{Code: "compress_error", Message: err.Error(), Retryable: true}
				return outcome, nil
			}
			if tracker.aborted() {
				return outcome, nil
			}
			result := runtime.CompressionResult{
				ParentMessageID:   compressed.ParentMessageID,
				Messages:          compressed.Messages,
				Summary:           compressed.Summary,
				CurrentTokenCount: compressed.CurrentTokenCount,
				Skipped:           compressed.Skipped,
				Error:             compressed.Error,
			}
			if result.ParentMessageID == "" {
				result.ParentMessageID = ins.Payload.ParentMessageID
			}
			next := runtime.StepInput{Kind: runtime.StepCompressionResult, CompressionResult: &result}
			outcome.nextInput = &next
		case runtime.RequestHumanApprove:
			now := e.clock().UTC()
			deadline := now.Add(e.humanTimeout)
			plan := approvalPlan(state.OperationID, state.StepCount, ins.Payload, deadline)
			outcome.plans = append(outcome.plans, plan)
			outcome.waitKind = WaitKindHuman
			outcome.waitDeadline = deadline
			incrementHumanInterventions(state)
		case runtime.RequestHumanPrompt:
			now := e.clock().UTC()
			deadline := now.Add(e.humanTimeout)
			plan := promptPlan(state.OperationID, state.StepCount, ins.Payload, deadline)
			outcome.plans = append(outcome.plans, plan)
			outcome.waitKind = WaitKindHuman
			outcome.waitDeadline = deadline
			incrementHumanInterventions(state)
		case runtime.RequestHumanSelect:
			now := e.clock().UTC()
			deadline := now.Add(e.humanTimeout)
			plan := selectPlan(state.OperationID, state.StepCount, ins.Payload, deadline)
			outcome.plans = append(outcome.plans, plan)
			outcome.waitKind = WaitKindHuman
			outcome.waitDeadline = deadline
			incrementHumanInterventions(state)
		case runtime.ExecSubAgents:
			if tracker.aborted() {
				return outcome, nil
			}
			result, err := e.transports.SubAgents.Dispatch(workCtx, runtime.SubAgentDispatchRequest{
				OperationID:     state.OperationID,
				StepIndex:       state.StepCount,
				ParentMessageID: ins.Payload.ParentMessageID,
				Tasks:           ins.Payload.Tasks,
				State:           *state,
			})
			if err != nil {
				if tracker.aborted() {
					return outcome, nil
				}
				if workCtx.Err() != nil {
					return outcome, workCtx.Err()
				}
				outcome.errorInput = &runtime.RuntimeError{Code: "subagent_error", Message: err.Error(), Retryable: true}
				return outcome, nil
			}
			if tracker.aborted() {
				return outcome, nil
			}
			next := runtime.StepInput{Kind: runtime.StepSubAgentResult, SubAgents: &result}
			outcome.nextInput = &next
			if e.transports.Billing != nil {
				usage := model.Usage{}
				for _, sub := range result.Results {
					usage.Add(sub.Usage)
				}
				if usage.SubAgentCalls > 0 || usage.CostMicroUSD > 0 {
					_ = e.transports.Billing.RecordUsage(parentCtx, runtime.UsageRecord{
						OperationID: state.OperationID, WorkspaceID: state.WorkspaceID,
						UserID: state.UserID, AgentID: state.AgentID,
						Provider: state.Provider, Model: state.Model,
						Usage: usage, RecordedAt: e.clock().UTC(),
						IdempotencyKey: fmt.Sprintf("%s:step:%d:subagents", state.OperationID, state.StepCount),
					})
				}
			}
		case runtime.ResolveBlockedTools:
			if err := e.transports.Tools.ResolveBlocked(workCtx, ins.Payload); err != nil {
				if tracker.aborted() {
					return outcome, nil
				}
				if workCtx.Err() != nil {
					return outcome, workCtx.Err()
				}
				outcome.errorInput = &runtime.RuntimeError{Code: "resolve_blocked_error", Message: err.Error(), Retryable: true}
				return outcome, nil
			}
			appendBlockedToolMessages(state, ins.Payload)
		case runtime.Finish:
			outcome.completionReason = completionReasonFromFinish(ins.Payload.Reason)
			if ins.Payload.Reason == runtime.FinishReasonUserAborted {
				outcome.completionReason = "interrupted"
			}
		}
	}
	return outcome, nil
}

func (e *StepExecutor) planContinuation(
	operationID string,
	state runtime.AgentState,
	outcome instructionOutcome,
) (*PendingWait, *TimeoutJobArgs, *StepJobArgs) {
	if state.Status.IsTerminal() {
		return nil, nil, nil
	}
	// An executed instruction (LLM/tool/sub-agent/compression) produced an
	// observation; enqueue it as the next River step even when the Step state
	// is temporarily waiting_for_async_tool (the observation resolves it).
	if outcome.nextInput != nil {
		job := &StepJobArgs{OperationID: operationID, Input: *outcome.nextInput}
		return nil, nil, job
	}
	switch state.Status {
	case runtime.StatusWaitingForHuman, runtime.StatusWaitingForClient, runtime.StatusWaitingForAsyncTool:
		waitKind := outcome.waitKind
		if waitKind == "" {
			switch state.Status {
			case runtime.StatusWaitingForHuman:
				waitKind = WaitKindHuman
			case runtime.StatusWaitingForClient:
				waitKind = WaitKindDevice
			default:
				waitKind = WaitKindAsyncTool
			}
		}
		deadline := outcome.waitDeadline
		if deadline.IsZero() {
			switch state.Status {
			case runtime.StatusWaitingForHuman:
				deadline = e.clock().UTC().Add(e.humanTimeout)
			default:
				deadline = e.clock().UTC().Add(e.deviceTTL)
			}
		}
		token := fmt.Sprintf("%s:%s:%d", operationID, waitKind, deadline.UTC().UnixNano())
		wait := &PendingWait{Kind: waitKind, Token: token, Deadline: deadline}
		timeoutJob := &TimeoutJobArgs{
			OperationID: operationID,
			WaitKind:    waitKind,
			WaitToken:   token,
			Deadline:    deadline,
		}
		return wait, timeoutJob, nil
	}
	return nil, nil, nil
}

func (e *StepExecutor) runCancelInstructions(
	ctx context.Context,
	state *runtime.AgentState,
	instructions []runtime.Instruction,
) instructionOutcome {
	outcome := instructionOutcome{completionReason: "interrupted"}
	for _, instruction := range instructions {
		switch ins := instruction.(type) {
		case runtime.ResolveBlockedTools:
			_ = e.transports.Tools.ResolveBlocked(ctx, ins.Payload)
			appendBlockedToolMessages(state, ins.Payload)
		case runtime.Finish:
			if ins.Payload.Reason == runtime.FinishReasonUserAborted {
				outcome.completionReason = "interrupted"
			}
		}
	}
	return outcome
}

func (e *StepExecutor) applyAbort(
	state runtime.AgentState,
	signal *agentabort.Signal,
	events []runtime.DomainEvent,
) (runtime.AgentState, []runtime.Instruction, []runtime.DomainEvent) {
	if state.Status.IsTerminal() {
		return state, nil, events
	}
	cancelSignal := &runtime.CancelSignal{Reason: "user_abort"}
	if signal != nil {
		if signal.Reason != "" {
			cancelSignal.Reason = signal.Reason
		}
		cancelSignal.CanResume = signal.CanResume
		cancelSignal.Metadata = signal.Metadata
	}
	next, instructions, cancelEvents := runtime.Step(state, runtime.StepInput{
		Kind:   runtime.StepCancel,
		Now:    e.clock().UTC(),
		Cancel: cancelSignal,
	})
	if len(cancelEvents) > 0 {
		events = append(events, cancelEvents...)
		_ = instructions
		return next, instructions, events
	}
	// If Step rejected the transition (e.g. state had just become terminal),
	// keep the original state but force an interrupted copy for persistence.
	next = state.Clone()
	next.Status = runtime.StatusInterrupted
	next.Interruption = &runtime.Interruption{
		Reason:        cancelSignal.Reason,
		InterruptedAt: e.clock().UTC(),
		CanResume:     cancelSignal.Resumable(),
	}
	return next, nil, events
}

func (e *StepExecutor) publishEvents(ctx context.Context, operationID string, events []runtime.DomainEvent) {
	if e.transports.Events == nil {
		return
	}
	for _, event := range events {
		eventOpID := operationID
		stepIndex := 0
		if encoded, err := json.Marshal(event); err == nil {
			var meta map[string]any
			if unmarshalErr := json.Unmarshal(encoded, &meta); unmarshalErr == nil {
				if value, ok := meta["operationId"].(string); ok && value != "" {
					eventOpID = value
				}
				if value, ok := meta["stepIndex"].(float64); ok {
					stepIndex = int(value)
				}
			}
		}
		if err := e.transports.Events.PublishEvent(ctx, runtime.StreamEvent{
			OperationID: eventOpID,
			StepIndex:   stepIndex,
			Type:        string(event.EventType()),
			Data:        event,
		}); err != nil {
			e.logger.WarnContext(ctx, "executor: publish stream event failed",
				"operation_id", operationID, "type", event.EventType(), "error", err)
		}
	}
}

func buildLLMRequest(state *runtime.AgentState, payload runtime.CallLLMPayload) runtime.LLMRequest {
	modelName := payload.Model
	if modelName == "" {
		modelName = state.Model
	}
	provider := payload.Provider
	if provider == "" {
		provider = state.Provider
	}
	messages := payload.Messages
	if messages == nil {
		messages = state.Messages
	}
	return runtime.LLMRequest{
		OperationID:        state.OperationID,
		StepIndex:          state.StepCount,
		Model:              modelName,
		Provider:           provider,
		ParentMessageID:    payload.ParentMessageID,
		AssistantMessageID: payload.AssistantMessageID,
		Messages:           messages,
		StripTools:         payload.StripTools,
		ForceFinish:        payload.ForceFinish,
		ForceFinishReason:  payload.ForceFinishReason,
		SummaryPrompt:      payload.SummaryPrompt,
	}
}

func completionReasonFromFinish(reason runtime.FinishReason) string {
	switch reason {
	case runtime.FinishReasonUserAborted:
		return "interrupted"
	case runtime.FinishReasonCostLimitExceeded:
		return "cost_limit"
	case runtime.FinishReasonMaxStepsExceeded, runtime.FinishReasonMaxStepsCompleted,
		runtime.FinishReasonTimeout, runtime.FinishReasonSystemShutdown:
		return "max_steps"
	case runtime.FinishReasonToolNameUnresolved:
		return "tool_call_repeat_limit"
	case runtime.FinishReasonErrorRecovery:
		return "error"
	default:
		return "done"
	}
}

func incrementHumanInterventions(state *runtime.AgentState) {
	if state.Metadata == nil {
		state.Metadata = map[string]any{}
	}
	state.Metadata["humanInterventions"] = humanInterventionCount(*state) + 1
}

func appendBlockedToolMessages(state *runtime.AgentState, payload runtime.ResolveBlockedToolsPayload) {
	parentID := payload.ParentMessageID
	if parentID == "" {
		parentID = state.LastAssistantMessageID()
	}
	for _, call := range payload.ToolsCalling {
		content := payload.BlockedContent
		if payload.BlockedContentByCallID != nil {
			if value, ok := payload.BlockedContentByCallID[call.ID]; ok && value != "" {
				content = value
			}
		}
		if content == "" {
			content = "Blocked by security/privacy."
		}
		metadata := map[string]any{"success": false}
		if payload.BlockedReason != "" {
			metadata["reason"] = payload.BlockedReason
		}
		upsertStateMessage(state, model.Message{
			ID:         fmt.Sprintf("tool:%s:%s", parentID, call.ID),
			Role:       model.RoleTool,
			ToolCallID: call.ID,
			Content:    content,
			ParentID:   parentID,
			Metadata:   metadata,
		})
	}
}

func upsertStateMessage(state *runtime.AgentState, message model.Message) {
	if message.ID != "" {
		for index := range state.Messages {
			if state.Messages[index].ID == message.ID {
				state.Messages[index] = model.CloneMessage(message)
				return
			}
		}
	}
	state.Messages = append(state.Messages, model.CloneMessage(message))
}
