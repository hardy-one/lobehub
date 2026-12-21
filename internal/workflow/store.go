package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	// ErrRunNotFound is returned when a workflow run row does not exist.
	ErrRunNotFound = errors.New("workflow: run not found")
	// ErrLeaseLost is returned when a lease owner tries to mutate a run whose
	// lease expired or was taken over (fencing).
	ErrLeaseLost = errors.New("workflow: lease lost")
)

// RunStatus is the persisted workflow run lifecycle state.
type RunStatus string

const (
	RunStatusQueued     RunStatus = "queued"
	RunStatusRunning    RunStatus = "running"
	RunStatusRetryable  RunStatus = "retryable"
	RunStatusSucceeded  RunStatus = "succeeded"
	RunStatusFailed     RunStatus = "failed"
	RunStatusDeadLetter RunStatus = "dead_letter"
	RunStatusCancelled  RunStatus = "cancelled"
	RunStatusOrphaned   RunStatus = "orphaned"
)

// Run is one row of workflow_runs: a durable workflow job execution with
// parent/child linkage, lease state, attempts and the payload needed to
// requeue it after lease/orphan recovery.
type Run struct {
	ID             string
	Workflow       WorkflowName
	JobKind        string
	Action         string
	ParentRunID    *string
	IdempotencyKey string
	Status         RunStatus
	Payload        []byte
	Attempts       int
	MaxAttempts    int
	RiverJobID     *int64
	LeaseOwner     *string
	LeaseExpiresAt *time.Time
	ScheduledAt    time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
	LastError      *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// DeadLetter is one row of workflow_dead_letters.
type DeadLetter struct {
	ID             int64
	RunID          string
	Workflow       WorkflowName
	JobKind        string
	Action         string
	IdempotencyKey string
	RiverJobID     *int64
	Attempts       int
	Payload        []byte
	Error          string
	DeadLetteredAt time.Time
	RedrivenAt     *time.Time
}

// CronTick is one row of workflow_cron_ticks.
type CronTick struct {
	Sweep      string
	Slot       string
	Status     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Result     []byte
}

// ReapDisposition describes what the lease reaper did with an expired run.
type ReapDisposition string

const (
	DispositionRequeue    ReapDisposition = "requeue"
	DispositionDeadLetter ReapDisposition = "dead_letter"
)

// ReapResult pairs a reaped run with its disposition.
type ReapResult struct {
	Run         Run
	Disposition ReapDisposition
	Reason      string
}

// Store is the PostgreSQL state store for the workflow scheduler.
type Store struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// StoreOption customizes a Store.
type StoreOption func(*Store)

// WithStoreClock overrides the Store clock (used by lease/reaper tests).
func WithStoreClock(now func() time.Time) StoreOption {
	return func(s *Store) {
		if now != nil {
			s.now = now
		}
	}
}

// NewStore builds a workflow state store over pool.
func NewStore(pool *pgxpool.Pool, opts ...StoreOption) *Store {
	s := &Store{pool: pool, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Store) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

const runColumns = `
	id, workflow, job_kind, action, parent_run_id, idempotency_key, status,
	payload, attempts, max_attempts, river_job_id, lease_owner, lease_expires_at,
	scheduled_at, started_at, finished_at, last_error, created_at, updated_at`

func scanRun(row pgx.Row) (Run, error) {
	var run Run
	err := row.Scan(
		&run.ID, &run.Workflow, &run.JobKind, &run.Action, &run.ParentRunID,
		&run.IdempotencyKey, &run.Status, &run.Payload, &run.Attempts,
		&run.MaxAttempts, &run.RiverJobID, &run.LeaseOwner, &run.LeaseExpiresAt,
		&run.ScheduledAt, &run.StartedAt, &run.FinishedAt, &run.LastError,
		&run.CreatedAt, &run.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Run{}, ErrRunNotFound
		}
		return Run{}, fmt.Errorf("workflow: scan run: %w", err)
	}
	return run, nil
}

func scanRuns(rows pgx.Rows, err error) ([]Run, error) {
	if err != nil {
		return nil, fmt.Errorf("workflow: query runs: %w", err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		run, scanErr := scanRun(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow: iterate runs: %w", err)
	}
	return out, nil
}

// InsertRunTx inserts run through tx. It returns an error rather than silently
// ignoring duplicate primary keys so enqueue bugs surface immediately.
func (s *Store) InsertRunTx(ctx context.Context, tx pgx.Tx, run Run) error {
	if tx == nil {
		return errors.New("workflow: nil transaction")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO workflow_runs (
			id, workflow, job_kind, action, parent_run_id, idempotency_key, status,
			payload, attempts, max_attempts, river_job_id, scheduled_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		run.ID, run.Workflow, run.JobKind, run.Action, run.ParentRunID,
		run.IdempotencyKey, run.Status, run.Payload, run.Attempts, run.MaxAttempts,
		run.RiverJobID, run.ScheduledAt, run.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("workflow: insert run %s: %w", run.ID, err)
	}
	return nil
}

// GetRun returns a run by id.
func (s *Store) GetRun(ctx context.Context, id string) (Run, error) {
	row := s.pool.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow_runs WHERE id = $1", id)
	return scanRun(row)
}

// FindRunByRiverJobTx returns the run linked to riverJobID through tx.
func (s *Store) FindRunByRiverJobTx(ctx context.Context, tx pgx.Tx, riverJobID int64) (Run, error) {
	row := tx.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow_runs WHERE river_job_id = $1 ORDER BY created_at DESC LIMIT 1", riverJobID)
	return scanRun(row)
}

// FindRunByRiverJob returns the run linked to riverJobID.
func (s *Store) FindRunByRiverJob(ctx context.Context, riverJobID int64) (Run, error) {
	row := s.pool.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow_runs WHERE river_job_id = $1 ORDER BY created_at DESC LIMIT 1", riverJobID)
	return scanRun(row)
}

// EnsureRunForJob returns the run linked to job, creating one when the job was
// inserted outside this Engine. args is serialised as the stored payload.
func (s *Store) EnsureRunForJob(ctx context.Context, jobID int64, kind string, args Args, maxAttempts int) (Run, error) {
	run, err := s.FindRunByRiverJob(ctx, jobID)
	if err == nil {
		return run, nil
	}
	if !errors.Is(err, ErrRunNotFound) {
		return Run{}, err
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return Run{}, fmt.Errorf("workflow: encode run payload: %w", err)
	}
	now := s.currentTime()
	runID := fmt.Sprintf("wfr_%d", jobID)
	run = Run{
		ID:             runID,
		Workflow:       args.WorkflowName(),
		JobKind:        kind,
		Action:         args.ActionName(),
		IdempotencyKey: args.ComputeKey(),
		Status:         RunStatusQueued,
		Payload:        payload,
		MaxAttempts:    maxAttempts,
		RiverJobID:     &jobID,
		ScheduledAt:    now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Run{}, fmt.Errorf("workflow: begin create run tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := s.InsertRunTx(ctx, tx, run); err != nil {
		return Run{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Run{}, fmt.Errorf("workflow: commit create run tx: %w", err)
	}
	return run, nil
}

// AcquireLease atomically starts a run attempt owned by owner for ttl. An
// active lease held by a different owner fails with ErrLeaseLost.
func (s *Store) AcquireLease(ctx context.Context, runID, owner string, ttl time.Duration, attempt int) (Run, error) {
	if owner == "" {
		return Run{}, errors.New("workflow: empty lease owner")
	}
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	now := s.currentTime()
	expires := now.Add(ttl)
	row := s.pool.QueryRow(ctx, `
		UPDATE workflow_runs
		SET status = 'running',
		    attempts = CASE WHEN $4 > 0 THEN $4 ELSE attempts + 1 END,
		    lease_owner = $2,
		    lease_expires_at = $3,
		    started_at = COALESCE(started_at, $5),
		    finished_at = NULL,
		    updated_at = $5
		WHERE id = $1
		  AND status IN ('queued', 'retryable', 'running')
		  AND (
		    lease_owner IS NULL
		    OR lease_owner = $2
		    OR lease_expires_at IS NULL
		    OR lease_expires_at < $5
		  )
		RETURNING `+runColumns,
		runID, owner, expires, attempt, now,
	)
	run, err := scanRun(row)
	if err == nil {
		return run, nil
	}
	// Distinguish a missing run from a run whose lease is held elsewhere or
	// whose status is already terminal.
	if _, getErr := s.GetRun(ctx, runID); getErr != nil {
		return Run{}, getErr
	}
	return Run{}, ErrLeaseLost
}

// HeartbeatLease extends the lease for an active owner.
func (s *Store) HeartbeatLease(ctx context.Context, runID, owner string, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	now := s.currentTime()
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET lease_expires_at = $3, updated_at = $4
		WHERE id = $1 AND lease_owner = $2 AND status = 'running'`,
		runID, owner, now.Add(ttl), now,
	)
	if err != nil {
		return fmt.Errorf("workflow: heartbeat lease %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		if _, getErr := s.GetRun(ctx, runID); getErr != nil {
			return getErr
		}
		return ErrLeaseLost
	}
	return nil
}

// CompleteRun marks a leased run succeeded (fenced by lease owner).
func (s *Store) CompleteRun(ctx context.Context, runID, owner string) error {
	now := s.currentTime()
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = 'succeeded', finished_at = $3, lease_owner = NULL,
		    lease_expires_at = NULL, updated_at = $3
		WHERE id = $1 AND lease_owner = $2 AND status = 'running'`,
		runID, owner, now,
	)
	if err != nil {
		return fmt.Errorf("workflow: complete run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		if _, getErr := s.GetRun(ctx, runID); getErr != nil {
			return getErr
		}
		return ErrLeaseLost
	}
	return nil
}

// CancelRun marks a leased run cancelled (worker returned queue.JobCancel).
func (s *Store) CancelRun(ctx context.Context, runID, owner, reason string) error {
	now := s.currentTime()
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET status = 'cancelled', finished_at = $3, lease_owner = NULL,
		    lease_expires_at = NULL, last_error = $4, updated_at = $3
		WHERE id = $1 AND lease_owner = $2 AND status = 'running'`,
		runID, owner, now, reason,
	)
	if err != nil {
		return fmt.Errorf("workflow: cancel run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		if _, getErr := s.GetRun(ctx, runID); getErr != nil {
			return getErr
		}
		return ErrLeaseLost
	}
	return nil
}

// RecordFailure records a failed attempt. When attempt >= maxAttempts (and
// dead-lettering is enabled by the caller via maxAttempts) the run becomes
// dead_letter and a workflow_dead_letters row is written atomically. Otherwise
// the run becomes retryable for River's next attempt.
func (s *Store) RecordFailure(
	ctx context.Context,
	runID, owner, errMsg string,
	attempt, maxAttempts int,
) (deadLettered bool, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("workflow: begin failure tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	row := tx.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow_runs WHERE id = $1 FOR UPDATE", runID)
	run, err := scanRun(row)
	if err != nil {
		return false, err
	}
	if run.Status != RunStatusRunning || run.LeaseOwner == nil || *run.LeaseOwner != owner {
		return false, ErrLeaseLost
	}
	now := s.currentTime()
	if attempt <= 0 {
		attempt = run.Attempts
	}
	if maxAttempts <= 0 {
		maxAttempts = run.MaxAttempts
	}
	if attempt >= maxAttempts {
		if _, err := tx.Exec(ctx, `
			UPDATE workflow_runs
			SET status = 'dead_letter', finished_at = $2, lease_owner = NULL,
			    lease_expires_at = NULL, last_error = $3, updated_at = $2
			WHERE id = $1`, runID, now, errMsg); err != nil {
			return false, fmt.Errorf("workflow: mark dead letter run %s: %w", runID, err)
		}
		run.Attempts = attempt
		if err := insertDeadLetterTx(ctx, tx, run, errMsg, now); err != nil {
			return false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("workflow: commit dead letter tx: %w", err)
		}
		return true, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE workflow_runs
		SET status = 'retryable', lease_owner = NULL, lease_expires_at = NULL,
		    last_error = $2, updated_at = $3
		WHERE id = $1`, runID, errMsg, now); err != nil {
		return false, fmt.Errorf("workflow: mark retryable run %s: %w", runID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("workflow: commit failure tx: %w", err)
	}
	return false, nil
}

func insertDeadLetterTx(ctx context.Context, tx pgx.Tx, run Run, errMsg string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO workflow_dead_letters (
			run_id, workflow, job_kind, action, idempotency_key, river_job_id,
			attempts, payload, error, dead_lettered_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (run_id) DO UPDATE SET
			error = EXCLUDED.error,
			attempts = EXCLUDED.attempts,
			river_job_id = EXCLUDED.river_job_id,
			payload = EXCLUDED.payload,
			dead_lettered_at = EXCLUDED.dead_lettered_at`,
		run.ID, run.Workflow, run.JobKind, run.Action, run.IdempotencyKey,
		run.RiverJobID, run.Attempts, run.Payload, errMsg, now,
	)
	if err != nil {
		return fmt.Errorf("workflow: insert dead letter for %s: %w", run.ID, err)
	}
	return nil
}

// ReapExpiredLeases reclaims runs stuck in running with an expired lease.
// Runs with remaining attempts become retryable; exhausted runs become
// dead_letter with a workflow_dead_letters row. The caller re-enqueues the
// retryable runs.
func (s *Store) ReapExpiredLeases(ctx context.Context, now time.Time) ([]ReapResult, error) {
	now = now.UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("workflow: begin reap tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	rows, err := tx.Query(ctx, `
		SELECT `+runColumns+`
		FROM workflow_runs
		WHERE status = 'running'
		  AND lease_expires_at IS NOT NULL
		  AND lease_expires_at < $1
		ORDER BY id
		FOR UPDATE SKIP LOCKED`, now)
	if err != nil {
		return nil, fmt.Errorf("workflow: select expired leases: %w", err)
	}
	var expired []Run
	for rows.Next() {
		run, scanErr := scanRun(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		expired = append(expired, run)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("workflow: iterate expired leases: %w", err)
	}
	rows.Close()

	results := make([]ReapResult, 0, len(expired))
	for _, run := range expired {
		updated := run
		updated.UpdatedAt = now
		updated.LeaseOwner = nil
		updated.LeaseExpiresAt = nil
		reason := "lease expired"
		if run.Attempts < run.MaxAttempts {
			updated.Status = RunStatusRetryable
			msg := reason
			updated.LastError = &msg
			if _, err := tx.Exec(ctx, `
				UPDATE workflow_runs
				SET status = 'retryable', lease_owner = NULL, lease_expires_at = NULL,
				    last_error = $2, updated_at = $3
				WHERE id = $1`, run.ID, reason, now); err != nil {
				return nil, fmt.Errorf("workflow: requeue expired lease %s: %w", run.ID, err)
			}
			results = append(results, ReapResult{Run: updated, Disposition: DispositionRequeue, Reason: reason})
			continue
		}
		updated.Status = RunStatusDeadLetter
		updated.FinishedAt = &now
		msg := "lease expired after max attempts"
		updated.LastError = &msg
		if _, err := tx.Exec(ctx, `
			UPDATE workflow_runs
			SET status = 'dead_letter', finished_at = $2, lease_owner = NULL,
			    lease_expires_at = NULL, last_error = $3, updated_at = $2
			WHERE id = $1`, run.ID, now, msg); err != nil {
			return nil, fmt.Errorf("workflow: dead-letter expired lease %s: %w", run.ID, err)
		}
		if err := insertDeadLetterTx(ctx, tx, updated, msg, now); err != nil {
			return nil, err
		}
		results = append(results, ReapResult{Run: updated, Disposition: DispositionDeadLetter, Reason: reason})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("workflow: commit reap tx: %w", err)
	}
	return results, nil
}

// ScanOrphans finds queued/retryable/running runs with no active River job
// backing them (the river_job row was deleted, or is already finalized) and
// older than grace. Runs with remaining attempts become retryable for
// re-enqueue; exhausted runs become dead_letter with a dead-letter row.
func (s *Store) ScanOrphans(ctx context.Context, now time.Time, grace time.Duration) ([]ReapResult, error) {
	now = now.UTC()
	cutoff := now.Add(-grace)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("workflow: begin orphan scan tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	rows, err := tx.Query(ctx, `
		SELECT `+runColumns+`
		FROM workflow_runs r
		WHERE r.status IN ('queued', 'retryable', 'running')
		  AND r.updated_at < $1
		  AND NOT EXISTS (
		    SELECT 1 FROM river_job j
		    WHERE j.id = r.river_job_id
		      AND j.state IN ('available', 'pending', 'running', 'retryable', 'scheduled')
		  )
		ORDER BY r.id
		FOR UPDATE OF r SKIP LOCKED`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("workflow: select orphans: %w", err)
	}
	var orphans []Run
	for rows.Next() {
		run, scanErr := scanRun(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		orphans = append(orphans, run)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("workflow: iterate orphans: %w", err)
	}
	rows.Close()

	results := make([]ReapResult, 0, len(orphans))
	for _, run := range orphans {
		updated := run
		updated.UpdatedAt = now
		updated.LeaseOwner = nil
		updated.LeaseExpiresAt = nil
		reason := "orphaned: no active river_job"
		if run.Attempts < run.MaxAttempts {
			updated.Status = RunStatusRetryable
			updated.LastError = &reason
			if _, err := tx.Exec(ctx, `
				UPDATE workflow_runs
				SET status = 'retryable', lease_owner = NULL, lease_expires_at = NULL,
				    last_error = $2, updated_at = $3
				WHERE id = $1`, run.ID, reason, now); err != nil {
				return nil, fmt.Errorf("workflow: requeue orphan %s: %w", run.ID, err)
			}
			results = append(results, ReapResult{Run: updated, Disposition: DispositionRequeue, Reason: reason})
			continue
		}
		updated.FinishedAt = &now
		msg := "orphaned after max attempts"
		updated.LastError = &msg
		if _, err := tx.Exec(ctx, `
			UPDATE workflow_runs
			SET status = 'dead_letter', finished_at = $2, lease_owner = NULL,
			    lease_expires_at = NULL, last_error = $3, updated_at = $2
			WHERE id = $1`, run.ID, now, msg); err != nil {
			return nil, fmt.Errorf("workflow: mark orphan dead %s: %w", run.ID, err)
		}
		updated.Status = RunStatusDeadLetter
		if err := insertDeadLetterTx(ctx, tx, updated, msg, now); err != nil {
			return nil, err
		}
		results = append(results, ReapResult{Run: updated, Disposition: DispositionDeadLetter, Reason: reason})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("workflow: commit orphan scan tx: %w", err)
	}
	return results, nil
}

// UpdateRunRequeuedTx updates a run after a new River job was inserted for it.
func (s *Store) UpdateRunRequeuedTx(
	ctx context.Context,
	tx pgx.Tx,
	runID string,
	newJobID int64,
	now time.Time,
) (Run, error) {
	row := tx.QueryRow(ctx, `
		UPDATE workflow_runs
		SET river_job_id = $2, status = 'queued', lease_owner = NULL,
		    lease_expires_at = NULL, updated_at = $3
		WHERE id = $1
		RETURNING `+runColumns,
		runID, newJobID, now.UTC(),
	)
	return scanRun(row)
}

// ListChildren returns all child runs of parentRunID in creation order.
func (s *Store) ListChildren(ctx context.Context, parentRunID string) ([]Run, error) {
	return scanRuns(s.pool.Query(ctx,
		"SELECT "+runColumns+" FROM workflow_runs WHERE parent_run_id = $1 ORDER BY created_at, id",
		parentRunID,
	))
}

// ListRunsByWorkflow returns runs for a workflow, newest first.
func (s *Store) ListRunsByWorkflow(ctx context.Context, workflow WorkflowName, limit int) ([]Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return scanRuns(s.pool.Query(ctx,
		"SELECT "+runColumns+" FROM workflow_runs WHERE workflow = $1 ORDER BY created_at DESC, id DESC LIMIT $2",
		workflow, limit,
	))
}

// ListDeadLetters returns dead-letter rows, optionally filtered by workflow.
func (s *Store) ListDeadLetters(ctx context.Context, workflow WorkflowName, limit int) ([]DeadLetter, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var (
		rows pgx.Rows
		err  error
	)
	if workflow == "" {
		rows, err = s.pool.Query(ctx, `
			SELECT id, run_id, workflow, job_kind, action, idempotency_key,
			       river_job_id, attempts, payload, error, dead_lettered_at, redriven_at
			FROM workflow_dead_letters
			ORDER BY dead_lettered_at DESC, id DESC LIMIT $1`, limit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, run_id, workflow, job_kind, action, idempotency_key,
			       river_job_id, attempts, payload, error, dead_lettered_at, redriven_at
			FROM workflow_dead_letters
			WHERE workflow = $1
			ORDER BY dead_lettered_at DESC, id DESC LIMIT $2`, workflow, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("workflow: query dead letters: %w", err)
	}
	defer rows.Close()
	var out []DeadLetter
	for rows.Next() {
		var dl DeadLetter
		if err := rows.Scan(
			&dl.ID, &dl.RunID, &dl.Workflow, &dl.JobKind, &dl.Action,
			&dl.IdempotencyKey, &dl.RiverJobID, &dl.Attempts, &dl.Payload,
			&dl.Error, &dl.DeadLetteredAt, &dl.RedrivenAt,
		); err != nil {
			return nil, fmt.Errorf("workflow: scan dead letter: %w", err)
		}
		out = append(out, dl)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow: iterate dead letters: %w", err)
	}
	return out, nil
}

// GetDeadLetterByRunID returns the dead-letter row for runID.
func (s *Store) GetDeadLetterByRunID(ctx context.Context, runID string) (DeadLetter, error) {
	var dl DeadLetter
	err := s.pool.QueryRow(ctx, `
		SELECT id, run_id, workflow, job_kind, action, idempotency_key,
		       river_job_id, attempts, payload, error, dead_lettered_at, redriven_at
		FROM workflow_dead_letters WHERE run_id = $1`, runID).Scan(
		&dl.ID, &dl.RunID, &dl.Workflow, &dl.JobKind, &dl.Action,
		&dl.IdempotencyKey, &dl.RiverJobID, &dl.Attempts, &dl.Payload,
		&dl.Error, &dl.DeadLetteredAt, &dl.RedrivenAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeadLetter{}, ErrRunNotFound
		}
		return DeadLetter{}, fmt.Errorf("workflow: get dead letter: %w", err)
	}
	return dl, nil
}

// StartCronTick inserts (sweep, slot) as running. It returns false when the
// slot was already claimed (idempotent duplicate tick).
func (s *Store) StartCronTick(ctx context.Context, sweep, slot string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO workflow_cron_ticks (sweep, slot, status, started_at)
		VALUES ($1, $2, 'running', $3)
		ON CONFLICT (sweep, slot) DO UPDATE SET
			status = 'running',
			started_at = EXCLUDED.started_at,
			finished_at = NULL
		WHERE workflow_cron_ticks.status = 'failed'`,
		sweep, slot, s.currentTime(),
	)
	if err != nil {
		return false, fmt.Errorf("workflow: start cron tick %s/%s: %w", sweep, slot, err)
	}
	return tag.RowsAffected() == 1, nil
}

// FinishCronTick records the outcome for a previously started tick.
func (s *Store) FinishCronTick(ctx context.Context, sweep, slot, status string, result []byte) error {
	if len(result) == 0 {
		result = []byte("{}")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflow_cron_ticks
		SET status = $3, finished_at = $4, result = $5
		WHERE sweep = $1 AND slot = $2`,
		sweep, slot, status, s.currentTime(), result,
	)
	if err != nil {
		return fmt.Errorf("workflow: finish cron tick %s/%s: %w", sweep, slot, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("workflow: cron tick %s/%s not started: %w", sweep, slot, ErrRunNotFound)
	}
	return nil
}

// GetCronTick returns a recorded cron tick.
func (s *Store) GetCronTick(ctx context.Context, sweep, slot string) (CronTick, error) {
	var tick CronTick
	err := s.pool.QueryRow(ctx, `
		SELECT sweep, slot, status, started_at, finished_at, result
		FROM workflow_cron_ticks WHERE sweep = $1 AND slot = $2`,
		sweep, slot,
	).Scan(&tick.Sweep, &tick.Slot, &tick.Status, &tick.StartedAt, &tick.FinishedAt, &tick.Result)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CronTick{}, ErrRunNotFound
		}
		return CronTick{}, fmt.Errorf("workflow: get cron tick: %w", err)
	}
	return tick, nil
}

// ListCronTicks returns ticks for a sweep ordered by start time.
func (s *Store) ListCronTicks(ctx context.Context, sweep string) ([]CronTick, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sweep, slot, status, started_at, finished_at, result
		FROM workflow_cron_ticks WHERE sweep = $1 ORDER BY started_at, slot`, sweep)
	if err != nil {
		return nil, fmt.Errorf("workflow: list cron ticks: %w", err)
	}
	defer rows.Close()
	var out []CronTick
	for rows.Next() {
		var tick CronTick
		if err := rows.Scan(&tick.Sweep, &tick.Slot, &tick.Status, &tick.StartedAt, &tick.FinishedAt, &tick.Result); err != nil {
			return nil, fmt.Errorf("workflow: scan cron tick: %w", err)
		}
		out = append(out, tick)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflow: iterate cron ticks: %w", err)
	}
	return out, nil
}
