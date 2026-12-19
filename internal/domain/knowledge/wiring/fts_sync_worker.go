package wiring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
	"google.golang.org/grpc/codes"
)

const (
	// FtsSyncDrainJobKind is the River job kind for one bounded FTS outbox
	// drain.
	FtsSyncDrainJobKind = "knowledge_fts_sync_drain"

	// FtsSyncMaxClaimLimit mirrors FTS_SEARCH_SYNC_CLAIM_LIMIT and the Rust
	// worker's FtsSyncDrain validation (1..=100).
	FtsSyncMaxClaimLimit = 100

	// DefaultFtsSyncDrainTimeout bounds one drain attempt. It stays below the
	// Rust worker's 300s server cap so the client deadline wins cleanly.
	DefaultFtsSyncDrainTimeout = 2 * time.Minute
	// DefaultFtsSyncDrainMaxAttempts is the recommended River retry budget for
	// drain jobs (transient failures only; permanent failures cancel at once).
	DefaultFtsSyncDrainMaxAttempts = 8
	// DefaultFtsSyncDrainRetryBackoffBase and DefaultFtsSyncDrainRetryBackoffCap
	// bound the job-level exponential backoff between attempts.
	DefaultFtsSyncDrainRetryBackoffBase = 15 * time.Second
	DefaultFtsSyncDrainRetryBackoffCap  = 15 * time.Minute
)

var (
	// ErrFtsSyncDrainerRequired is returned as a cancelled job error when the
	// worker has no drainer configured.
	ErrFtsSyncDrainerRequired = errors.New("knowledge/wiring: fts sync drainer is required")
	// ErrInvalidFtsSyncDrainArgs marks invalid job arguments. The job is
	// cancelled without an RPC and is not retried.
	ErrInvalidFtsSyncDrainArgs = errors.New("knowledge/wiring: invalid fts sync drain args")
	// ErrNilQueueClient is returned by EnqueueFtsSyncDrain when client is nil.
	ErrNilQueueClient = errors.New("knowledge/wiring: nil queue client")
)

// FtsSyncDrainArgs is the River payload for one bounded FtsSyncDrain RPC.
//
// Nil ClaimLimit omits the proto field, which lets the Rust worker use its
// default of 100. Explicit values must be in 1..=100. RequestTimeoutMS is an
// optional per-RPC RequestOptions.timeout_ms value (must be positive); when
// absent, the worker relies on the job context deadline / server default.
type FtsSyncDrainArgs struct {
	ClaimLimit       *int   `json:"claim_limit,omitempty"`
	RequestTimeoutMS *int64 `json:"request_timeout_ms,omitempty"`
}

// Kind implements queue.JobArgs.
func (FtsSyncDrainArgs) Kind() string { return FtsSyncDrainJobKind }

// Validate checks argument bounds before a job is inserted or executed.
func (a FtsSyncDrainArgs) Validate() error {
	if a.ClaimLimit != nil {
		if *a.ClaimLimit < 1 || *a.ClaimLimit > FtsSyncMaxClaimLimit {
			return fmt.Errorf(
				"%w: claim_limit must be between 1 and %d, got %d",
				ErrInvalidFtsSyncDrainArgs,
				FtsSyncMaxClaimLimit,
				*a.ClaimLimit,
			)
		}
	}
	if a.RequestTimeoutMS != nil && *a.RequestTimeoutMS <= 0 {
		return fmt.Errorf(
			"%w: request_timeout_ms must be greater than zero, got %d",
			ErrInvalidFtsSyncDrainArgs,
			*a.RequestTimeoutMS,
		)
	}
	return nil
}

// Request builds the WorkerService.FtsSyncDrain request for a job.
func (a FtsSyncDrainArgs) Request() (*internalv1.FtsSyncDrainRequest, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	req := &internalv1.FtsSyncDrainRequest{}
	if a.ClaimLimit != nil {
		limit := uint32(*a.ClaimLimit)
		req.ClaimLimit = &limit
	}
	if a.RequestTimeoutMS != nil {
		timeoutMs := uint64(*a.RequestTimeoutMS)
		req.RequestOptions = &internalv1.RequestOptions{TimeoutMs: &timeoutMs}
	}
	return req, nil
}

// FtsSyncDrainer is the narrow RPC port used by FtsSyncDrainWorker.
// *workerclient.Client implements it.
type FtsSyncDrainer interface {
	FtsSyncDrain(
		ctx context.Context,
		req *internalv1.FtsSyncDrainRequest,
		opts ...workerclient.CallOption,
	) (*internalv1.FtsSyncDrainResponse, error)
}

var _ FtsSyncDrainer = (*workerclient.Client)(nil)

// FtsSyncDrainWorkerConfig configures one River worker registration.
type FtsSyncDrainWorkerConfig struct {
	// Drainer performs WorkerService.FtsSyncDrain. Nil makes every job fail
	// permanently with ErrFtsSyncDrainerRequired.
	Drainer FtsSyncDrainer
	// Timeout bounds one attempt. Zero uses DefaultFtsSyncDrainTimeout; a
	// negative value disables the worker-level timeout and inherits River's
	// client timeout.
	Timeout time.Duration
	// RetryBackoffBase and RetryBackoffCap bound job-level exponential backoff.
	// Zero uses the package defaults; a cap below the base is raised to base.
	RetryBackoffBase time.Duration
	RetryBackoffCap  time.Duration
	// Logger receives sanitized drain lifecycle logs. Defaults to slog.Default().
	Logger *slog.Logger
	// Now overrides the clock used by NextRetry (tests); defaults to time.Now.
	Now func() time.Time
}

// FtsSyncDrainError is the sanitized, typed failure returned by
// FtsSyncDrainWorker. Error() never contains request payloads or credentials
// redacted from the underlying transport message.
type FtsSyncDrainError struct {
	Code      codes.Code
	Retryable bool
	Message   string
	cause     error
}

// Error implements error.
func (e *FtsSyncDrainError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return fmt.Sprintf("knowledge/wiring: fts sync drain failed: code = %s", e.Code)
	}
	return fmt.Sprintf(
		"knowledge/wiring: fts sync drain failed: code = %s desc = %s",
		e.Code,
		e.Message,
	)
}

// Unwrap returns the sanitized cause so errors.Is works for workerclient
// sentinels and context errors.
func (e *FtsSyncDrainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// FtsSyncDrainWorker runs one bounded FtsSyncDrain RPC per River job.
//
// Transient failures (Unavailable, DeadlineExceeded, ResourceExhausted and
// Aborted) are returned to River for retry with exponential backoff. Permanent
// failures (InvalidArgument, FailedPrecondition, Unimplemented, Canceled,
// Internal, Unknown and invalid job args) are cancelled at once with
// queue.JobCancel. The response's HasMore flag is reported in the success log;
// scheduling the next drain remains the caller's responsibility.
type FtsSyncDrainWorker struct {
	queue.WorkerDefaults[FtsSyncDrainArgs]

	drainer   FtsSyncDrainer
	timeout   time.Duration
	retryBase time.Duration
	retryCap  time.Duration
	logger    *slog.Logger
	now       func() time.Time
}

// NewFtsSyncDrainWorker resolves cfg defaults into a worker. Register it with
// queue.AddWorker (or RegisterFtsSyncDrainWorker) before creating the River
// client.
func NewFtsSyncDrainWorker(cfg FtsSyncDrainWorkerConfig) *FtsSyncDrainWorker {
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = DefaultFtsSyncDrainTimeout
	}
	retryBase := cfg.RetryBackoffBase
	if retryBase <= 0 {
		retryBase = DefaultFtsSyncDrainRetryBackoffBase
	}
	retryCap := cfg.RetryBackoffCap
	if retryCap <= 0 {
		retryCap = DefaultFtsSyncDrainRetryBackoffCap
	}
	if retryCap < retryBase {
		retryCap = retryBase
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &FtsSyncDrainWorker{
		drainer:   cfg.Drainer,
		timeout:   timeout,
		retryBase: retryBase,
		retryCap:  retryCap,
		logger:    logger,
		now:       now,
	}
}

// RegisterFtsSyncDrainWorker builds and registers the worker on workers.
func RegisterFtsSyncDrainWorker(
	workers *queue.Workers,
	cfg FtsSyncDrainWorkerConfig,
) (*FtsSyncDrainWorker, error) {
	worker := NewFtsSyncDrainWorker(cfg)
	if err := queue.AddWorker(workers, worker); err != nil {
		return nil, err
	}
	return worker, nil
}

// Timeout implements queue.Worker and bounds one attempt.
func (w *FtsSyncDrainWorker) Timeout(*queue.Job[FtsSyncDrainArgs]) time.Duration {
	if w == nil {
		return 0
	}
	return w.timeout
}

// NextRetry implements queue.Worker with capped exponential backoff.
func (w *FtsSyncDrainWorker) NextRetry(job *queue.Job[FtsSyncDrainArgs]) time.Time {
	base := DefaultFtsSyncDrainRetryBackoffBase
	capDelay := DefaultFtsSyncDrainRetryBackoffCap
	now := time.Now
	if w != nil {
		if w.retryBase > 0 {
			base = w.retryBase
		}
		if w.retryCap > 0 {
			capDelay = w.retryCap
		}
		if w.now != nil {
			now = w.now
		}
	}
	if capDelay < base {
		capDelay = base
	}
	attempt := 1
	if job != nil && job.JobRow != nil && job.Attempt > 0 {
		attempt = job.Attempt
	}
	delay := base
	for i := 1; i < attempt && delay < capDelay; i++ {
		if delay > capDelay/2 {
			delay = capDelay
			break
		}
		delay *= 2
	}
	if delay > capDelay {
		delay = capDelay
	}
	return now().UTC().Add(delay)
}

// Work implements queue.Worker.
func (w *FtsSyncDrainWorker) Work(
	ctx context.Context,
	job *queue.Job[FtsSyncDrainArgs],
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || w.drainer == nil {
		return queue.JobCancel(ErrFtsSyncDrainerRequired)
	}

	var args FtsSyncDrainArgs
	attempt := 1
	if job != nil {
		args = job.Args
		if job.JobRow != nil && job.Attempt > 0 {
			attempt = job.Attempt
		}
	}
	req, err := args.Request()
	if err != nil {
		w.logFailure(attempt, err, codes.InvalidArgument, false)
		return queue.JobCancel(err)
	}

	resp, err := w.drainer.FtsSyncDrain(ctx, req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			code := codes.Canceled
			retryable := false
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				code = codes.DeadlineExceeded
				retryable = true
			}
			w.logFailure(attempt, ctxErr, code, retryable)
			return ctxErr
		}
		mapped := mapFtsSyncDrainError(err)
		w.logFailure(attempt, mapped, mapped.Code, mapped.Retryable)
		if mapped.Retryable {
			return mapped
		}
		return queue.JobCancel(mapped)
	}

	w.logger.Info(
		"knowledge/wiring: fts sync drain completed",
		"attempt", attempt,
		"claimed", resp.GetClaimed(),
		"acknowledged", resp.GetAcknowledged(),
		"released", resp.GetReleased(),
		"failed", resp.GetFailed(),
		"dead", resp.GetDead(),
		"bulk_bytes", resp.GetBulkBytes(),
		"bulk_items", resp.GetBulkItems(),
		"bulk_requests", resp.GetBulkRequests(),
		"has_more", resp.GetHasMore(),
	)
	return nil
}

func (w *FtsSyncDrainWorker) logFailure(
	attempt int,
	err error,
	code codes.Code,
	retryable bool,
) {
	message := ""
	if err != nil {
		message = workerclient.RedactSensitiveText(err.Error())
	}
	w.logger.Warn(
		"knowledge/wiring: fts sync drain failed",
		"attempt", attempt,
		"code", code.String(),
		"retryable", retryable,
		"error", message,
	)
}

// FtsSyncDrainInsertOpts returns the recommended River insert options for a
// drain job: a bounded retry budget; permanent errors still cancel at once.
func FtsSyncDrainInsertOpts() *queue.InsertOpts {
	return &queue.InsertOpts{MaxAttempts: DefaultFtsSyncDrainMaxAttempts}
}

// EnqueueFtsSyncDrain validates args and inserts one drain job using the
// recommended defaults unless opts overrides them.
func EnqueueFtsSyncDrain(
	ctx context.Context,
	client *queue.Client,
	args FtsSyncDrainArgs,
	opts ...*queue.InsertOpts,
) (queue.InsertResult, error) {
	if client == nil {
		return queue.InsertResult{}, ErrNilQueueClient
	}
	if err := args.Validate(); err != nil {
		return queue.InsertResult{}, err
	}
	insertOpts := FtsSyncDrainInsertOpts()
	if len(opts) > 0 && opts[0] != nil {
		insertOpts = opts[0]
	}
	return client.Enqueue(ctx, args, insertOpts)
}

func mapFtsSyncDrainError(err error) *FtsSyncDrainError {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		message := workerclient.RedactSensitiveText(err.Error())
		return &FtsSyncDrainError{
			Code:      codes.DeadlineExceeded,
			Retryable: true,
			Message:   message,
			cause:     context.DeadlineExceeded,
		}
	}
	if errors.Is(err, context.Canceled) {
		message := workerclient.RedactSensitiveText(err.Error())
		return &FtsSyncDrainError{
			Code:      codes.Canceled,
			Retryable: false,
			Message:   message,
			cause:     context.Canceled,
		}
	}

	var wcErr *workerclient.Error
	if errors.As(err, &wcErr) {
		message := workerclient.RedactSensitiveText(wcErr.Message)
		var cause error = wcErr
		if message != wcErr.Message {
			cause = &workerclient.Error{
				Op:      wcErr.Op,
				Code:    wcErr.Code,
				Message: message,
			}
		}
		return &FtsSyncDrainError{
			Code:      wcErr.Code,
			Retryable: ftsSyncRetryableCode(wcErr.Code),
			Message:   message,
			cause:     cause,
		}
	}

	code := workerclient.Code(err)
	message := workerclient.RedactSensitiveText(err.Error())
	return &FtsSyncDrainError{
		Code:      code,
		Retryable: ftsSyncRetryableCode(code),
		Message:   message,
		cause:     errors.New(message),
	}
}

func ftsSyncRetryableCode(code codes.Code) bool {
	switch code {
	case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Aborted:
		return true
	default:
		return false
	}
}
