package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

var (
	// ErrNilPool is returned when Config.Pool is nil.
	ErrNilPool = errors.New("queue: nil PostgreSQL pool")
	// ErrNilTx is returned when EnqueueTx is called without a transaction.
	ErrNilTx = errors.New("queue: nil PostgreSQL transaction")
	// ErrNilArgs is returned when a job is enqueued without arguments.
	ErrNilArgs = errors.New("queue: nil job args")
)

// QueueConfig configures one River queue consumed by this client. Zero values
// inherit River's defaults, except MaxWorkers which River requires (>= 1).
type QueueConfig struct {
	FetchCooldown     time.Duration
	FetchPollInterval time.Duration
	MaxWorkers        int
}

// Config configures the River client wrapper.
type Config struct {
	// Pool is the PostgreSQL pool River uses. Required.
	Pool *pgxpool.Pool

	// Queues declares the queues this client works. Leave empty for an
	// insert-only client (one that enqueues jobs without running workers).
	Queues map[string]QueueConfig

	// Workers holds the workers registered before New is called. Leave nil
	// for an insert-only client (Queues must then be empty); River validates
	// inserted job kinds against registered workers whenever Workers is set.
	Workers *Workers

	// PeriodicJobs are recurring jobs scheduled by the elected leader.
	PeriodicJobs []PeriodicJob

	// Logger receives lifecycle logs and is passed to River. Defaults to
	// slog.Default().
	Logger *slog.Logger

	// Observer receives job lifecycle callbacks. Optional; when nil no
	// observer middleware is installed.
	Observer Observer

	// MaxAttempts is the default retry budget for inserted jobs (River
	// default 25 when zero). Per-insert InsertOpts.MaxAttempts overrides it.
	MaxAttempts int

	// JobTimeout bounds each job attempt. Zero uses River's default (1
	// minute); -1 disables the timeout. WorkerOptions.Timeout overrides it per
	// worker.
	JobTimeout time.Duration

	// RescueStuckJobsAfter lets River's leader rescuer recover jobs whose
	// worker crashed while state was running. Zero uses River's default (1
	// hour, or JobTimeout + 1 hour when that is larger). Must be >=
	// JobTimeout when both are set.
	RescueStuckJobsAfter time.Duration

	// SoftStopTimeout is the grace period before Stop cancels in-flight job
	// contexts, matching River's soft stop semantics. Zero waits
	// indefinitely for in-flight jobs.
	SoftStopTimeout time.Duration

	// FetchCooldown and FetchPollInterval tune River's fetch loop. Zero values
	// use River's defaults.
	FetchCooldown     time.Duration
	FetchPollInterval time.Duration

	// Schema optionally targets a non-default PostgreSQL schema.
	Schema string

	// LeaderElectionDisabled disables River's leader election. Useful for
	// tests and single-process deployments; River rejects PeriodicJobs in
	// that mode.
	LeaderElectionDisabled bool

	// RetryPolicy overrides River's default retry schedule (attempt^4).
	RetryPolicy ClientRetryPolicy

	// ErrorHandler overrides River's default failure handling.
	ErrorHandler ErrorHandler

	// Hooks are passed through to River.
	Hooks []Hook
}

// Client is a thin lifecycle and enqueue wrapper around River.
type Client struct {
	river      *river.Client[pgx.Tx]
	logger     *slog.Logger
	queueCount int
}

// New validates cfg and constructs a River client. Workers must already be
// registered on Config.Workers; periodic jobs are validated here.
func New(cfg Config) (*Client, error) {
	if cfg.Pool == nil {
		return nil, ErrNilPool
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	var queues map[string]river.QueueConfig
	if len(cfg.Queues) > 0 {
		queues = make(map[string]river.QueueConfig, len(cfg.Queues))
		for name, queue := range cfg.Queues {
			queues[name] = river.QueueConfig{
				FetchCooldown:     queue.FetchCooldown,
				FetchPollInterval: queue.FetchPollInterval,
				MaxWorkers:        queue.MaxWorkers,
			}
		}
	}

	periodicJobs, err := buildPeriodicJobs(cfg.PeriodicJobs)
	if err != nil {
		return nil, err
	}

	var riverWorkers *river.Workers
	if cfg.Workers != nil {
		riverWorkers = cfg.Workers.river
	}

	riverCfg := &river.Config{
		ErrorHandler:           cfg.ErrorHandler,
		FetchCooldown:          cfg.FetchCooldown,
		FetchPollInterval:      cfg.FetchPollInterval,
		Hooks:                  cfg.Hooks,
		JobTimeout:             cfg.JobTimeout,
		RescueStuckJobsAfter:   cfg.RescueStuckJobsAfter,
		LeaderElectionDisabled: cfg.LeaderElectionDisabled,
		Logger:                 logger,
		MaxAttempts:            cfg.MaxAttempts,
		PeriodicJobs:           periodicJobs,
		Queues:                 queues,
		RetryPolicy:            cfg.RetryPolicy,
		Schema:                 cfg.Schema,
		SoftStopTimeout:        cfg.SoftStopTimeout,
		Workers:                riverWorkers,
	}
	if cfg.Observer != nil {
		riverCfg.Middleware = []rivertype.Middleware{&observerMiddleware{observer: cfg.Observer}}
	}

	riverClient, err := river.NewClient[pgx.Tx](riverpgxv5.New(cfg.Pool), riverCfg)
	if err != nil {
		return nil, fmt.Errorf("queue: create River client: %w", err)
	}

	return &Client{
		river:      riverClient,
		logger:     logger,
		queueCount: len(queues),
	}, nil
}

// ID returns River's client identifier.
func (c *Client) ID() string { return c.river.ID() }

// River exposes the underlying River client for operations this wrapper does
// not cover (job listing, cancellation, queue controls).
func (c *Client) River() *river.Client[pgx.Tx] { return c.river }

// Start starts fetching and working jobs. The client runs in background
// goroutines until Stop is called or ctx is cancelled.
func (c *Client) Start(ctx context.Context) error {
	c.logger.Info("queue: client starting", "client_id", c.river.ID(), "queues", c.queueCount)
	if err := c.river.Start(ctx); err != nil {
		c.logger.Error("queue: client start failed", "client_id", c.river.ID(), "error", err)
		return fmt.Errorf("queue: start client: %w", err)
	}
	c.logger.Info("queue: client started", "client_id", c.river.ID())
	return nil
}

// Stop gracefully stops the client: it stops fetching new jobs and waits for
// in-flight jobs to finish, bounded by ctx and Config.SoftStopTimeout.
func (c *Client) Stop(ctx context.Context) error {
	c.logger.Info("queue: client stopping", "client_id", c.river.ID())
	if err := c.river.Stop(ctx); err != nil {
		c.logger.Error("queue: client stop failed", "client_id", c.river.ID(), "error", err)
		return fmt.Errorf("queue: stop client: %w", err)
	}
	c.logger.Info("queue: client stopped", "client_id", c.river.ID())
	return nil
}

// StopAndCancel stops the client immediately, cancelling the contexts of
// in-flight jobs.
func (c *Client) StopAndCancel(ctx context.Context) error {
	c.logger.Info("queue: client force stopping", "client_id", c.river.ID())
	if err := c.river.StopAndCancel(ctx); err != nil {
		c.logger.Error("queue: client force stop failed", "client_id", c.river.ID(), "error", err)
		return fmt.Errorf("queue: cancel client: %w", err)
	}
	c.logger.Info("queue: client stopped", "client_id", c.river.ID())
	return nil
}

// Stopped is closed once the client has fully stopped.
func (c *Client) Stopped() <-chan struct{} { return c.river.Stopped() }

// InsertOpts are per-insert overrides mapped onto River's InsertOpts.
type InsertOpts struct {
	// MaxAttempts is the retry budget for this job. Zero uses the client
	// default.
	MaxAttempts int

	// Priority is 1 (highest) through 4 (lowest). Zero uses the default (1).
	Priority int

	// Queue selects the River queue. Empty uses the default queue.
	Queue string

	// ScheduledAt delays the job until the given time. Zero runs immediately.
	// The job is inserted in the scheduled state.
	ScheduledAt time.Time

	// Tags are searchable labels attached to the job.
	Tags []string

	// Unique enables River unique jobs for debouncing and idempotency.
	Unique *UniqueOpts
}

// UniqueOpts configures River unique job keys. An empty struct defers to the
// job args' own InsertOpts; set at least one dimension (ByArgs, ByPeriod,
// ByQueue) to enforce uniqueness for a kind.
type UniqueOpts struct {
	// ByArgs includes the encoded job args in the unique key. Fields can be
	// narrowed with `river:"unique"` struct tags.
	ByArgs bool
	// ByPeriod debounces within the period containing the job's scheduled
	// time (UTC-aligned).
	ByPeriod time.Duration
	// ByQueue scopes uniqueness per queue.
	ByQueue bool
	// ByState limits which job states participate in the uniqueness check.
	// Nil uses River's default; see river.UniqueOpts.ByState.
	ByState []JobState
	// ExcludeKind omits the job kind from the unique key.
	ExcludeKind bool
}

func (o *InsertOpts) toRiver() *river.InsertOpts {
	if o == nil {
		return nil
	}
	opts := &river.InsertOpts{
		MaxAttempts: o.MaxAttempts,
		Priority:    o.Priority,
		Queue:       o.Queue,
		ScheduledAt: o.ScheduledAt,
		Tags:        o.Tags,
	}
	if o.Unique != nil {
		opts.UniqueOpts = river.UniqueOpts{
			ByArgs:      o.Unique.ByArgs,
			ByPeriod:    o.Unique.ByPeriod,
			ByQueue:     o.Unique.ByQueue,
			ByState:     o.Unique.ByState,
			ExcludeKind: o.Unique.ExcludeKind,
		}
	}
	return opts
}

// InsertResult reports the persisted job returned by Enqueue or EnqueueTx.
type InsertResult struct {
	// JobID is the River job ID. For a unique duplicate it is the existing
	// job's ID.
	JobID int64
	// State is the job state right after insertion (available or scheduled).
	State JobState
	// Duplicate is true when a unique job already existed and no new job was
	// inserted.
	Duplicate bool
}

func newInsertResult(res *rivertype.JobInsertResult) InsertResult {
	return InsertResult{
		JobID:     res.Job.ID,
		State:     res.Job.State,
		Duplicate: res.UniqueSkippedAsDuplicate,
	}
}

// Enqueue inserts a job using the pool.
func (c *Client) Enqueue(ctx context.Context, args JobArgs, opts *InsertOpts) (InsertResult, error) {
	if args == nil {
		return InsertResult{}, ErrNilArgs
	}
	res, err := c.river.Insert(ctx, args, opts.toRiver())
	if err != nil {
		return InsertResult{}, fmt.Errorf("queue: enqueue %s: %w", args.Kind(), err)
	}
	return newInsertResult(res), nil
}

// EnqueueTx inserts a job through the caller's transaction so it commits or
// rolls back atomically with the business changes.
func (c *Client) EnqueueTx(ctx context.Context, tx pgx.Tx, args JobArgs, opts *InsertOpts) (InsertResult, error) {
	if tx == nil {
		return InsertResult{}, ErrNilTx
	}
	if args == nil {
		return InsertResult{}, ErrNilArgs
	}
	res, err := c.river.InsertTx(ctx, tx, args, opts.toRiver())
	if err != nil {
		return InsertResult{}, fmt.Errorf("queue: enqueue %s in transaction: %w", args.Kind(), err)
	}
	return newInsertResult(res), nil
}
