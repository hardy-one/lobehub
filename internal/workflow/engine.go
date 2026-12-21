package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

var (
	// ErrPortNotConfigured is returned when a workflow job has no business port
	// wired yet.
	ErrPortNotConfigured = errors.New("workflow: business port not configured")
	// ErrNilPool is returned when Config.Pool is nil.
	ErrNilPool = errors.New("workflow: nil PostgreSQL pool")
	// ErrNilArgs is returned when an enqueue call has no arguments.
	ErrNilArgs = errors.New("workflow: nil job args")
	// ErrNilTx is returned when EnqueueTx is called without a transaction.
	ErrNilTx = errors.New("workflow: nil PostgreSQL transaction")
)

const (
	defaultLeaseTTL = 2 * time.Minute
	defaultTimeout  = 2 * time.Minute
)

// Config configures an Engine.
type Config struct {
	// Pool is the PostgreSQL pool shared with River. Required.
	Pool *pgxpool.Pool
	// Ports holds the per-workflow business execution ports.
	Ports Ports
	// Clock is used for cron slots and run timestamps. Defaults to time.Now.
	Clock func() time.Time
	// LeaseTTL is how long a worker holds a run lease. Defaults to 2 minutes.
	LeaseTTL time.Duration
	// LeaseOwner identifies this engine instance for lease fencing. Defaults to
	// workflow-<pid>.
	LeaseOwner string
	// Logger receives lifecycle logs. Defaults to slog.Default().
	Logger *slog.Logger
	// QueueName overrides the River queue name (default "workflows").
	QueueName string
	// BackoffOverride replaces each workflow spec's backoff in NextRetry. It is
	// intended for tests and operational tuning; nil keeps the per-spec schedule.
	BackoffOverride *queue.Backoff
}

// Engine is the workflow scheduler and worker dispatcher.
type Engine struct {
	pool      *pgxpool.Pool
	client    *queue.Client
	store     *Store
	ports     Ports
	logger    *slog.Logger
	clock     func() time.Time
	leaseTTL  time.Duration
	owner     string
	queueName string
	backoff   *queue.Backoff
}

// NewEngine creates a workflow engine with an insert-only River client. Use
// RegisterWorkers with a queue.Workers registry to build a runner client.
func NewEngine(cfg Config) (*Engine, error) {
	if cfg.Pool == nil {
		return nil, ErrNilPool
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	leaseTTL := cfg.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = defaultLeaseTTL
	}
	owner := cfg.LeaseOwner
	if owner == "" {
		owner = fmt.Sprintf("workflow-%d", os.Getpid())
	}
	client, err := queue.New(queue.Config{Pool: cfg.Pool, Logger: logger})
	if err != nil {
		return nil, err
	}
	return &Engine{
		pool:      cfg.Pool,
		client:    client,
		store:     NewStore(cfg.Pool, WithStoreClock(clock)),
		ports:     cfg.Ports,
		logger:    logger,
		clock:     clock,
		leaseTTL:  leaseTTL,
		owner:     owner,
		queueName: QueueNameOrDefault(cfg.QueueName),
		backoff:   cfg.BackoffOverride,
	}, nil
}

// Store exposes the workflow state store (useful for inspection and tests).
func (e *Engine) Store() *Store { return e.store }

// Client exposes the insert-only River client used for enqueueing.
func (e *Engine) Client() *queue.Client { return e.client }

// EnqueueOptions customizes one enqueue call.
type EnqueueOptions struct {
	// MaxAttempts overrides the workflow spec's retry budget.
	MaxAttempts int
	// ScheduledAt delays execution.
	ScheduledAt time.Time
	// Queue overrides the workflow queue.
	Queue string
	// Priority is River priority (1 highest .. 4 lowest).
	Priority int
	// Tags are appended to the default workflow tags.
	Tags []string
	// ParentRunID links this run as a child of an existing workflow run.
	ParentRunID string
}

// EnqueueResult reports the created or deduplicated run/job.
type EnqueueResult struct {
	RunID     string
	JobID     int64
	State     queue.JobState
	Duplicate bool
}

func (e *Engine) prepareArgs(args Args) (Spec, Args, string, error) {
	if args == nil {
		return Spec{}, nil, "", ErrNilArgs
	}
	spec, ok := SpecFor(args.WorkflowName())
	if !ok {
		return Spec{}, nil, "", fmt.Errorf("workflow: unknown workflow %q", args.WorkflowName())
	}
	if err := args.Validate(); err != nil {
		return Spec{}, nil, "", err
	}
	key := args.ComputeKey()
	if key == "" {
		return Spec{}, nil, "", fmt.Errorf("workflow %s %s: empty idempotency key", spec.Name, args.ActionName())
	}
	return spec, args.WithKey(key), key, nil
}

func (e *Engine) insertOpts(spec Spec, args Args, opts *EnqueueOptions) *queue.InsertOpts {
	maxAttempts := spec.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	queueName := e.queueName
	priority := 0
	tags := []string{"workflow", string(spec.Name), args.ActionName()}
	var scheduledAt time.Time
	if opts != nil {
		if opts.MaxAttempts > 0 {
			maxAttempts = opts.MaxAttempts
		}
		if opts.Queue != "" {
			queueName = opts.Queue
		}
		priority = opts.Priority
		tags = append(tags, opts.Tags...)
		scheduledAt = opts.ScheduledAt
	}
	unique := &queue.UniqueOpts{ByArgs: true, ByPeriod: spec.UniquePeriod}
	return &queue.InsertOpts{
		MaxAttempts: maxAttempts,
		Priority:    priority,
		Queue:       queueName,
		ScheduledAt: scheduledAt,
		Tags:        tags,
		Unique:      unique,
	}
}

// Enqueue inserts a workflow job and its workflow_runs row atomically in its
// own transaction. Unique-key duplicates return the existing job/run with
// Duplicate=true.
func (e *Engine) Enqueue(ctx context.Context, args Args, opts *EnqueueOptions) (EnqueueResult, error) {
	if e == nil || e.pool == nil {
		return EnqueueResult{}, ErrNilPool
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return EnqueueResult{}, fmt.Errorf("workflow: begin enqueue tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	res, err := e.EnqueueTx(ctx, tx, args, opts)
	if err != nil {
		return EnqueueResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return EnqueueResult{}, fmt.Errorf("workflow: commit enqueue tx: %w", err)
	}
	return res, nil
}

// EnqueueTx inserts a workflow job and its workflow_runs row through the
// caller's transaction so business writes and the job commit/rollback
// atomically.
func (e *Engine) EnqueueTx(ctx context.Context, tx pgx.Tx, args Args, opts *EnqueueOptions) (EnqueueResult, error) {
	if e == nil || e.client == nil {
		return EnqueueResult{}, ErrNilPool
	}
	if tx == nil {
		return EnqueueResult{}, ErrNilTx
	}
	spec, prepared, key, err := e.prepareArgs(args)
	if err != nil {
		return EnqueueResult{}, err
	}
	insertOpts := e.insertOpts(spec, prepared, opts)
	res, err := e.client.EnqueueTx(ctx, tx, prepared, insertOpts)
	if err != nil {
		return EnqueueResult{}, err
	}
	if res.Duplicate {
		existing, findErr := e.store.FindRunByRiverJobTx(ctx, tx, res.JobID)
		if findErr != nil && !errors.Is(findErr, ErrRunNotFound) {
			return EnqueueResult{}, findErr
		}
		result := EnqueueResult{JobID: res.JobID, State: res.State, Duplicate: true}
		if findErr == nil {
			result.RunID = existing.ID
		}
		return result, nil
	}
	now := e.clock().UTC()
	scheduledAt := now
	if opts != nil && !opts.ScheduledAt.IsZero() {
		scheduledAt = opts.ScheduledAt.UTC()
	}
	payload, err := json.Marshal(prepared)
	if err != nil {
		return EnqueueResult{}, fmt.Errorf("workflow: encode args: %w", err)
	}
	maxAttempts := insertOpts.MaxAttempts
	var parentRunID *string
	if opts != nil && opts.ParentRunID != "" {
		parent := opts.ParentRunID
		parentRunID = &parent
	}
	run := Run{
		ID:             fmt.Sprintf("wfr_%d", res.JobID),
		Workflow:       spec.Name,
		JobKind:        spec.JobKind,
		Action:         prepared.ActionName(),
		ParentRunID:    parentRunID,
		IdempotencyKey: key,
		Status:         RunStatusQueued,
		Payload:        payload,
		MaxAttempts:    maxAttempts,
		RiverJobID:     &res.JobID,
		ScheduledAt:    scheduledAt,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := e.store.InsertRunTx(ctx, tx, run); err != nil {
		return EnqueueResult{}, err
	}
	return EnqueueResult{RunID: run.ID, JobID: res.JobID, State: res.State}, nil
}

// EnqueueChild enqueues a child workflow run tracked under parentRunID.
func (e *Engine) EnqueueChild(ctx context.Context, parentRunID string, args Args, opts *EnqueueOptions) (EnqueueResult, error) {
	if parentRunID == "" {
		return EnqueueResult{}, errors.New("workflow: empty parent run id")
	}
	childOpts := EnqueueOptions{}
	if opts != nil {
		childOpts = *opts
	}
	childOpts.ParentRunID = parentRunID
	return e.Enqueue(ctx, args, &childOpts)
}

// workflowWorker adapts Engine to River's generic Worker contract.
type workflowWorker[T Args] struct {
	queue.WorkerDefaults[T]
	engine *Engine
}

func (w *workflowWorker[T]) Work(ctx context.Context, job *queue.Job[T]) error {
	return w.engine.handle(ctx, job.JobRow, job.Args)
}

func (w *workflowWorker[T]) NextRetry(job *queue.Job[T]) time.Time {
	spec, ok := SpecFor(Args(job.Args).WorkflowName())
	if !ok {
		return time.Time{}
	}
	backoff := spec.Backoff
	if w.engine.backoff != nil {
		backoff = *w.engine.backoff
	}
	return backoff.NextRetry(job.JobRow)
}

func registerWorker[T Args](workers *queue.Workers, engine *Engine, spec Spec) error {
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return queue.AddWorker(workers, &workflowWorker[T]{engine: engine}, queue.WorkerOptions{Timeout: timeout})
}

// RegisterWorkers registers the typed River worker for every workflow family.
func (e *Engine) RegisterWorkers(workers *queue.Workers) error {
	registrations := []struct {
		spec Spec
		err  error
	}{
		{MustSpecFor(WorkflowMemoryUserMemory), registerWorker[MemoryUserMemoryArgs](workers, e, MustSpecFor(WorkflowMemoryUserMemory))},
		{MustSpecFor(WorkflowTopicAutoSummary), registerWorker[TopicAutoSummaryArgs](workers, e, MustSpecFor(WorkflowTopicAutoSummary))},
		{MustSpecFor(WorkflowAgentEvalRun), registerWorker[AgentEvalRunArgs](workers, e, MustSpecFor(WorkflowAgentEvalRun))},
		{MustSpecFor(WorkflowAgentSignal), registerWorker[AgentSignalArgs](workers, e, MustSpecFor(WorkflowAgentSignal))},
		{MustSpecFor(WorkflowInboundWebhook), registerWorker[InboundWebhookArgs](workers, e, MustSpecFor(WorkflowInboundWebhook))},
		{MustSpecFor(WorkflowExpertiseHistory), registerWorker[ExpertiseHistoryArgs](workers, e, MustSpecFor(WorkflowExpertiseHistory))},
		{MustSpecFor(WorkflowExpertiseRejection), registerWorker[ExpertiseRejectionArgs](workers, e, MustSpecFor(WorkflowExpertiseRejection))},
		{MustSpecFor(WorkflowOnboardingUnderstanding), registerWorker[OnboardingUnderstandingArgs](workers, e, MustSpecFor(WorkflowOnboardingUnderstanding))},
		{MustSpecFor(WorkflowOnboardingTaskRecommendation), registerWorker[OnboardingTaskRecommendationArgs](workers, e, MustSpecFor(WorkflowOnboardingTaskRecommendation))},
		{MustSpecFor(WorkflowGoal), registerWorker[GoalArgs](workers, e, MustSpecFor(WorkflowGoal))},
		{MustSpecFor(WorkflowTask), registerWorker[TaskArgs](workers, e, MustSpecFor(WorkflowTask))},
		{MustSpecFor(WorkflowVerify), registerWorker[VerifyArgs](workers, e, MustSpecFor(WorkflowVerify))},
		{MustSpecFor(WorkflowWidget), registerWorker[WidgetArgs](workers, e, MustSpecFor(WorkflowWidget))},
		{MustSpecFor(WorkflowTrash), registerWorker[TrashArgs](workers, e, MustSpecFor(WorkflowTrash))},
	}
	for _, reg := range registrations {
		if reg.err != nil {
			return fmt.Errorf("workflow: register %s worker: %w", reg.spec.Name, reg.err)
		}
	}
	return nil
}

// PeriodicJobs builds River periodic jobs for the two Cron workflow specs
// (widget tick every minute, trash purge hourly). The leader-elected River
// scheduler triggers them; RunCronSweep adds a PostgreSQL advisory mutex and
// per-slot idempotency on top so multiple instances still execute once.
func (e *Engine) PeriodicJobs() ([]queue.PeriodicJob, error) {
	var jobs []queue.PeriodicJob
	for _, spec := range CronSpecs() {
		if spec.Cron == nil {
			continue
		}
		schedule, err := queue.CronSchedule(spec.Cron.Expression)
		if err != nil {
			return nil, err
		}
		cronSpec := spec
		newArgs := func() (queue.JobArgs, *queue.InsertOpts) {
			slot := e.clock().UTC().Truncate(cronSpec.Cron.Slot).Format(time.RFC3339)
			args := buildCronArgs(cronSpec, slot)
			args = args.WithKey(args.ComputeKey())
			return args, e.insertOpts(cronSpec, args, nil)
		}
		jobs = append(jobs, queue.NewPeriodicJob("workflow-"+string(spec.Name), schedule, newArgs, false))
	}
	return jobs, nil
}

func buildCronArgs(spec Spec, slot string) Args {
	switch spec.Name {
	case WorkflowWidget:
		return WidgetArgs{Action: spec.Cron.Action, Slot: slot}
	case WorkflowTrash:
		return TrashArgs{Action: spec.Cron.Action, SweepSlot: slot}
	default:
		return nil
	}
}

// handle is the River worker body for every typed workflow job.
func (e *Engine) handle(ctx context.Context, job *queue.JobRow, raw any) (err error) {
	args, ok := raw.(Args)
	if !ok {
		return fmt.Errorf("workflow: job %d has unexpected args type %T", job.ID, raw)
	}
	spec, prepared, _, prepErr := e.prepareArgs(args)
	if prepErr != nil {
		return prepErr
	}
	run, err := e.store.EnsureRunForJob(ctx, job.ID, job.Kind, prepared, int(job.MaxAttempts))
	if err != nil {
		return err
	}
	if run.Status == RunStatusSucceeded || run.Status == RunStatusCancelled {
		return nil
	}
	leased, err := e.store.AcquireLease(ctx, run.ID, e.owner, e.leaseTTL, int(job.Attempt))
	if err != nil {
		if errors.Is(err, ErrLeaseLost) {
			e.logger.WarnContext(ctx, "workflow: lease held elsewhere, skipping job",
				"run_id", run.ID, "job_id", job.ID, "workflow", spec.Name)
			return nil
		}
		return err
	}
	run = leased

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("workflow: panic in %s: %v", spec.Name, r)
		}
		if err == nil {
			if cerr := e.store.CompleteRun(ctx, run.ID, e.owner); cerr != nil {
				if errors.Is(cerr, ErrLeaseLost) {
					e.logger.WarnContext(ctx, "workflow: lease lost before completion",
						"run_id", run.ID, "job_id", job.ID, "workflow", spec.Name)
					return
				}
				err = cerr
			}
			return
		}
		var cancelErr *queue.JobCancelError
		if errors.As(err, &cancelErr) {
			if cerr := e.store.CancelRun(ctx, run.ID, e.owner, err.Error()); cerr != nil && !errors.Is(cerr, ErrLeaseLost) {
				err = errors.Join(err, cerr)
			}
			return
		}
		dead, ferr := e.store.RecordFailure(ctx, run.ID, e.owner, err.Error(), int(job.Attempt), int(job.MaxAttempts))
		if ferr != nil {
			if errors.Is(ferr, ErrLeaseLost) {
				e.logger.WarnContext(ctx, "workflow: lease lost before failure record",
					"run_id", run.ID, "job_id", job.ID, "workflow", spec.Name)
				return
			}
			err = errors.Join(err, ferr)
			return
		}
		if dead {
			e.logger.WarnContext(ctx, "workflow: job dead-lettered",
				"run_id", run.ID, "job_id", job.ID, "workflow", spec.Name,
				"action", prepared.ActionName(), "attempts", job.Attempt, "error", err.Error())
		}
	}()

	err = e.executePort(ctx, prepared)
	return err
}

func (e *Engine) executePort(ctx context.Context, args Args) error {
	switch a := args.(type) {
	case MemoryUserMemoryArgs:
		if e.ports.MemoryUserMemory == nil {
			return ErrPortNotConfigured
		}
		return e.ports.MemoryUserMemory.Execute(ctx, a)
	case TopicAutoSummaryArgs:
		if e.ports.TopicAutoSummary == nil {
			return ErrPortNotConfigured
		}
		return e.ports.TopicAutoSummary.Execute(ctx, a)
	case AgentEvalRunArgs:
		if e.ports.AgentEvalRun == nil {
			return ErrPortNotConfigured
		}
		return e.ports.AgentEvalRun.Execute(ctx, a)
	case AgentSignalArgs:
		if e.ports.AgentSignal == nil {
			return ErrPortNotConfigured
		}
		return e.ports.AgentSignal.Execute(ctx, a)
	case InboundWebhookArgs:
		if e.ports.InboundWebhook == nil {
			return ErrPortNotConfigured
		}
		return e.ports.InboundWebhook.Execute(ctx, a)
	case ExpertiseHistoryArgs:
		if e.ports.ExpertiseHistory == nil {
			return ErrPortNotConfigured
		}
		return e.ports.ExpertiseHistory.Execute(ctx, a)
	case ExpertiseRejectionArgs:
		if e.ports.ExpertiseRejection == nil {
			return ErrPortNotConfigured
		}
		return e.ports.ExpertiseRejection.Execute(ctx, a)
	case OnboardingUnderstandingArgs:
		if e.ports.OnboardingUnderstanding == nil {
			return ErrPortNotConfigured
		}
		return e.ports.OnboardingUnderstanding.Execute(ctx, a)
	case OnboardingTaskRecommendationArgs:
		if e.ports.OnboardingTaskRecommendation == nil {
			return ErrPortNotConfigured
		}
		return e.ports.OnboardingTaskRecommendation.Execute(ctx, a)
	case GoalArgs:
		if e.ports.Goal == nil {
			return ErrPortNotConfigured
		}
		return e.ports.Goal.Execute(ctx, a)
	case TaskArgs:
		if e.ports.Task == nil {
			return ErrPortNotConfigured
		}
		return e.ports.Task.Execute(ctx, a)
	case VerifyArgs:
		if e.ports.Verify == nil {
			return ErrPortNotConfigured
		}
		return e.ports.Verify.Execute(ctx, a)
	case WidgetArgs:
		if e.ports.Widget == nil {
			return ErrPortNotConfigured
		}
		if a.Action == ActionWidgetTick {
			slot := a.Slot
			if slot == "" {
				slot = e.clock().UTC().Truncate(time.Minute).Format(time.RFC3339)
			}
			_, err := e.RunCronSweep(ctx, "widget", slot, func(cronCtx context.Context) error {
				return e.ports.Widget.Execute(cronCtx, a)
			})
			return err
		}
		return e.ports.Widget.Execute(ctx, a)
	case TrashArgs:
		if e.ports.Trash == nil {
			return ErrPortNotConfigured
		}
		if a.Action == ActionTrashPurge {
			slot := a.SweepSlot
			if slot == "" {
				slot = e.clock().UTC().Truncate(time.Hour).Format(time.RFC3339)
			}
			_, err := e.RunCronSweep(ctx, "trash", slot, func(cronCtx context.Context) error {
				return e.ports.Trash.Execute(cronCtx, a)
			})
			return err
		}
		return e.ports.Trash.Execute(ctx, a)
	default:
		return fmt.Errorf("workflow: no port for args type %T", args)
	}
}

// RecoveryReport summarizes lease reaping or orphan scanning.
type RecoveryReport struct {
	Recovered    int
	Requeued     int
	DeadLettered int
	Runs         []ReapResult
}

func (e *Engine) applyRecovery(ctx context.Context, results []ReapResult, now time.Time) (RecoveryReport, error) {
	report := RecoveryReport{Recovered: len(results), Runs: make([]ReapResult, 0, len(results))}
	for _, result := range results {
		if result.Disposition == DispositionRequeue {
			updated, err := e.requeueRun(ctx, result.Run, now)
			if err != nil {
				return report, err
			}
			result.Run = updated
			report.Requeued++
		} else {
			report.DeadLettered++
		}
		report.Runs = append(report.Runs, result)
	}
	return report, nil
}

func (e *Engine) requeueRun(ctx context.Context, run Run, now time.Time) (Run, error) {
	args, err := DecodeArgs(run.JobKind, run.Payload)
	if err != nil {
		return Run{}, err
	}
	spec, ok := SpecFor(run.Workflow)
	if !ok {
		return Run{}, fmt.Errorf("workflow: unknown workflow %q", run.Workflow)
	}
	requeueKey := fmt.Sprintf("%s#requeue:%d", args.ComputeKey(), run.Attempts)
	args = args.WithKey(requeueKey)
	if err := args.Validate(); err != nil {
		return Run{}, err
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return Run{}, fmt.Errorf("workflow: begin requeue tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	res, err := e.client.EnqueueTx(ctx, tx, args, e.insertOpts(spec, args, &EnqueueOptions{MaxAttempts: run.MaxAttempts}))
	if err != nil {
		return Run{}, err
	}
	updated, err := e.store.UpdateRunRequeuedTx(ctx, tx, run.ID, res.JobID, now)
	if err != nil {
		return Run{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, fmt.Errorf("workflow: commit requeue tx: %w", err)
	}
	return updated, nil
}

// ReapExpiredLeases reclaims expired run leases and re-enqueues retryable
// runs (or records dead letters for exhausted ones).
func (e *Engine) ReapExpiredLeases(ctx context.Context, now time.Time) (RecoveryReport, error) {
	results, err := e.store.ReapExpiredLeases(ctx, now)
	if err != nil {
		return RecoveryReport{}, err
	}
	return e.applyRecovery(ctx, results, now)
}

// ScanOrphans finds runs with no active backing River job and recovers them.
func (e *Engine) ScanOrphans(ctx context.Context, now time.Time, grace time.Duration) (RecoveryReport, error) {
	results, err := e.store.ScanOrphans(ctx, now, grace)
	if err != nil {
		return RecoveryReport{}, err
	}
	return e.applyRecovery(ctx, results, now)
}

// CronResult reports the outcome of one RunCronSweep call.
type CronResult struct {
	Sweep     string
	Slot      string
	Locked    bool
	Executed  bool
	Duplicate bool
}

// RunCronSweep runs fn for (sweep, slot) under a PostgreSQL session advisory
// lock and a per-slot workflow_cron_ticks row. Concurrent instances in
// different processes get Locked=false; a repeated slot after success gets
// Duplicate=true; failed slots may be retried.
func (e *Engine) RunCronSweep(
	ctx context.Context,
	sweep, slot string,
	fn func(context.Context) error,
) (CronResult, error) {
	result := CronResult{Sweep: sweep, Slot: slot}
	if sweep == "" || slot == "" {
		return result, errors.New("workflow: sweep and slot are required")
	}
	if fn == nil {
		return result, errors.New("workflow: nil cron callback")
	}
	acquired, err := queue.WithAdvisoryLock(ctx, e.pool, "workflow:cron:"+sweep, func(lockCtx context.Context) error {
		started, startErr := e.store.StartCronTick(lockCtx, sweep, slot)
		if startErr != nil {
			return startErr
		}
		if !started {
			result.Duplicate = true
			return nil
		}
		result.Executed = true
		runErr := fn(lockCtx)
		status := "succeeded"
		payload := []byte("{}")
		if runErr != nil {
			status = "failed"
			if encoded, marshalErr := json.Marshal(map[string]string{"error": runErr.Error()}); marshalErr == nil {
				payload = encoded
			}
		}
		finishErr := e.store.FinishCronTick(lockCtx, sweep, slot, status, payload)
		if finishErr != nil {
			return errors.Join(runErr, finishErr)
		}
		return runErr
	})
	result.Locked = acquired
	if !acquired {
		return result, err
	}
	return result, err
}
