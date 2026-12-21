package wiring

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// WithUploadSweepBatchSize overrides the per-scope claim/delete batch bound.
func WithUploadSweepBatchSize(batchSize int) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if batchSize > 0 {
			options.BatchSize = batchSize
		}
	}
}

// WithUploadSweepSessionTTL overrides the upload reservation TTL.
func WithUploadSweepSessionTTL(ttl time.Duration) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if ttl > 0 {
			options.SessionTTL = ttl
		}
	}
}

// WithUploadSweepCleanupLease overrides the cleaning lease used to retry a
// failed cleanup.
func WithUploadSweepCleanupLease(lease time.Duration) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if lease > 0 {
			options.CleanupLease = lease
		}
	}
}

// WithUploadSweepTerminalRetention overrides how long terminal upload rows are
// retained before pruning.
func WithUploadSweepTerminalRetention(retention time.Duration) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if retention > 0 {
			options.TerminalRetention = retention
		}
	}
}

// WithUploadSweepFailureHandler observes per-upload cleanup failures. The
// failed row stays in cleaning and the object is not dropped silently.
func WithUploadSweepFailureHandler(
	handler func(upload *store.FileUploadRecord, err error),
) UploadSweepOption {
	return func(options *UploadSweepOptions) {
		if handler != nil {
			options.OnFailure = handler
		}
	}
}

// UploadCleanupRunner is the callable worker/tick for expired upload cleanup.
// It discovers every user/workspace scope with expired active reservations,
// stale cleaning leases or terminal rows past retention and runs the
// actor-scoped SweepExpiredUploads pass for each with one shared injectable
// clock value. Periodic scheduling (River/cron/daemon) stays outside this
// layer; callers invoke Tick/RunOnce from their own scheduler.
//
// A tick is idempotent: repeated calls do not double-delete objects, failed
// object cleanups stay in cleaning until CleanupLease elapses, and terminal
// rows are bounded per scope by BatchSize.
type UploadCleanupRunner struct {
	db                *sql.DB
	objectStorage     ObjectStorage
	clock             func() time.Time
	batchSize         int
	sessionTTL        time.Duration
	cleanupLease      time.Duration
	terminalRetention time.Duration
	maxScopes         int
	logger            *slog.Logger
	onFailure         func(upload *store.FileUploadRecord, err error)
}

// UploadCleanupRunnerOption customizes an UploadCleanupRunner.
type UploadCleanupRunnerOption func(*UploadCleanupRunner)

// WithUploadCleanupClock injects the clock used for scope discovery and the
// cleanup pass. All scopes in one tick observe the same instant.
func WithUploadCleanupClock(clock func() time.Time) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if clock != nil {
			runner.clock = clock
		}
	}
}

// WithUploadCleanupBatchSize overrides the per-scope batch bound.
func WithUploadCleanupBatchSize(batchSize int) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if batchSize > 0 {
			runner.batchSize = batchSize
		}
	}
}

// WithUploadCleanupSessionTTL overrides the upload reservation TTL.
func WithUploadCleanupSessionTTL(ttl time.Duration) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if ttl > 0 {
			runner.sessionTTL = ttl
		}
	}
}

// WithUploadCleanupLease overrides the cleaning lease.
func WithUploadCleanupLease(lease time.Duration) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if lease > 0 {
			runner.cleanupLease = lease
		}
	}
}

// WithUploadCleanupTerminalRetention overrides terminal row retention.
func WithUploadCleanupTerminalRetention(retention time.Duration) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if retention > 0 {
			runner.terminalRetention = retention
		}
	}
}

// WithUploadCleanupMaxScopes bounds how many scopes one tick visits.
func WithUploadCleanupMaxScopes(maxScopes int) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if maxScopes > 0 {
			runner.maxScopes = maxScopes
		}
	}
}

// WithUploadCleanupLogger injects the logger used for cleanup failure reports.
func WithUploadCleanupLogger(logger *slog.Logger) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if logger != nil {
			runner.logger = logger
		}
	}
}

// WithUploadCleanupFailureHandler injects a failure observer. It takes
// precedence over the logger for per-upload cleanup failures.
func WithUploadCleanupFailureHandler(
	handler func(upload *store.FileUploadRecord, err error),
) UploadCleanupRunnerOption {
	return func(runner *UploadCleanupRunner) {
		if handler != nil {
			runner.onFailure = handler
		}
	}
}

// UploadCleanupTickResult summarizes one runner tick. Scopes is the number of
// caller scopes visited; the embedded UploadSweepResult aggregates their
// counts.
type UploadCleanupTickResult struct {
	Scopes int
	UploadSweepResult
}

// NewUploadCleanupRunner builds the expired upload cleanup runner.
func NewUploadCleanupRunner(
	db *sql.DB,
	objectStorage ObjectStorage,
	options ...UploadCleanupRunnerOption,
) *UploadCleanupRunner {
	runner := &UploadCleanupRunner{
		db:            db,
		objectStorage: objectStorage,
		clock:         time.Now,
		batchSize:     500,
		maxScopes:     1000,
		logger:        slog.Default(),
	}
	for _, option := range options {
		if option != nil {
			option(runner)
		}
	}
	return runner
}

// Tick runs one bounded cleanup pass. It is an alias for RunOnce.
func (r *UploadCleanupRunner) Tick(ctx context.Context) (UploadCleanupTickResult, error) {
	return r.RunOnce(ctx)
}

// RunOnce discovers eligible caller scopes and sweeps each one. Repeated calls
// are idempotent; per-upload failures are counted, reported to the failure
// handler/logger, and leave the row in cleaning for retry after the lease.
func (r *UploadCleanupRunner) RunOnce(ctx context.Context) (UploadCleanupTickResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return UploadCleanupTickResult{}, err
	}
	if r == nil || r.db == nil {
		return UploadCleanupTickResult{}, store.ErrNilDB
	}
	if r.objectStorage == nil {
		return UploadCleanupTickResult{}, ErrObjectStorageDisabled
	}
	now := r.clock().UTC()
	lease := r.cleanupLease
	if lease <= 0 {
		lease = store.DefaultFileUploadCleanupLease
	}
	retention := r.terminalRetention
	if retention <= 0 {
		retention = store.DefaultFileUploadTerminalRetention
	}
	scopes, err := store.ListFileUploadCleanupScopes(ctx, r.db, store.FileUploadCleanupScopeQuery{
		Now:               now,
		CleanupLease:      lease,
		TerminalRetention: retention,
		Limit:             r.maxScopes,
	})
	if err != nil {
		return UploadCleanupTickResult{}, err
	}
	result := UploadCleanupTickResult{Scopes: len(scopes)}
	failureHandler := func(upload *store.FileUploadRecord, failure error) {
		if upload == nil || failure == nil {
			return
		}
		if r.onFailure != nil {
			r.onFailure(upload, failure)
			return
		}
		if r.logger != nil {
			r.logger.Warn(
				"upload cleanup failed",
				"upload_id", upload.ID,
				"pathname", upload.Pathname,
				"error", failure,
			)
		}
	}
	for _, scope := range scopes {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		scopeResult, sweepErr := SweepExpiredUploads(
			ctx,
			r.db,
			app.Actor{UserID: scope.UserID, WorkspaceID: scope.WorkspaceID},
			r.objectStorage,
			WithUploadSweepClock(func() time.Time { return now }),
			WithUploadSweepBatchSize(r.batchSize),
			WithUploadSweepSessionTTL(r.sessionTTL),
			WithUploadSweepCleanupLease(lease),
			WithUploadSweepTerminalRetention(retention),
			WithUploadSweepFailureHandler(failureHandler),
		)
		result.Claimed += scopeResult.Claimed
		result.Expired += scopeResult.Expired
		result.Failed += scopeResult.Failed
		result.Deleted += scopeResult.Deleted
		if sweepErr != nil {
			return result, fmt.Errorf("knowledge/wiring: sweep expired uploads: %w", sweepErr)
		}
	}
	return result, nil
}
