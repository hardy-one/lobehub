package queue

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// lockedBuffer is a concurrency-safe io.Writer for capturing slog output.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type recordedFinish struct {
	JobID    int64
	Kind     string
	Duration time.Duration
	Err      error
}

type recordingObserver struct {
	mu         sync.Mutex
	started    []int64
	finishes   []recordedFinish
	finishedCh chan recordedFinish
}

func newRecordingObserver() *recordingObserver {
	return &recordingObserver{finishedCh: make(chan recordedFinish, 16)}
}

func (o *recordingObserver) JobStarted(_ context.Context, job *JobRow) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.started = append(o.started, job.ID)
}

func (o *recordingObserver) JobFinished(_ context.Context, job *JobRow, duration time.Duration, err error) {
	finish := recordedFinish{JobID: job.ID, Kind: job.Kind, Duration: duration, Err: err}
	o.mu.Lock()
	o.finishes = append(o.finishes, finish)
	o.mu.Unlock()
	select {
	case o.finishedCh <- finish:
	default:
	}
}

func (o *recordingObserver) sawStarted(jobID int64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, id := range o.started {
		if id == jobID {
			return true
		}
	}
	return false
}

type riverJob struct {
	ID          int64
	State       string
	Attempt     int16
	MaxAttempts int16
	Kind        string
	Args        string
	Queue       string
	Priority    int16
	ScheduledAt time.Time
	ErrorsCount int32
	ErrorsText  string
	Tags        []string
	Finalized   bool
	Attempted   bool
}

const selectRiverJobSQL = `
SELECT id,
       state::text,
       attempt,
       max_attempts,
       kind,
       args::text,
       queue,
       priority,
       scheduled_at,
       COALESCE(array_length(errors, 1), 0) AS errors_count,
       COALESCE(errors::text, '') AS errors_text,
       tags,
       finalized_at IS NOT NULL AS finalized,
       attempted_at IS NOT NULL AS attempted
FROM river_job
WHERE id = $1`

func fetchRiverJob(ctx context.Context, id int64) (riverJob, error) {
	var job riverJob
	err := testPool.QueryRow(ctx, selectRiverJobSQL, id).Scan(
		&job.ID,
		&job.State,
		&job.Attempt,
		&job.MaxAttempts,
		&job.Kind,
		&job.Args,
		&job.Queue,
		&job.Priority,
		&job.ScheduledAt,
		&job.ErrorsCount,
		&job.ErrorsText,
		&job.Tags,
		&job.Finalized,
		&job.Attempted,
	)
	if err != nil {
		return riverJob{}, err
	}
	return job, nil
}

func waitForRiverJob(ctx context.Context, t *testing.T, id int64, predicate func(riverJob) bool) riverJob {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last riverJob
	for {
		job, err := fetchRiverJob(ctx, id)
		switch {
		case err == nil:
			last = job
			if predicate(job) {
				return job
			}
		case !errors.Is(err, pgx.ErrNoRows):
			t.Fatalf("fetch river job %d: %v", id, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for river job %d; last=%+v", id, last)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context done waiting for river job %d: %v; last=%+v", id, ctx.Err(), last)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func countRiverJobs(ctx context.Context, t *testing.T, kind string) int {
	t.Helper()
	var count int
	if err := testPool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = $1", kind).Scan(&count); err != nil {
		t.Fatalf("count river jobs for kind %q: %v", kind, err)
	}
	return count
}

type runtimeJobArgs struct {
	Value string `json:"value"`
}

func (runtimeJobArgs) Kind() string { return "test_runtime_job" }

type runtimeWorker struct {
	WorkerDefaults[runtimeJobArgs]
	completed chan runtimeJobArgs
}

func (w *runtimeWorker) Work(_ context.Context, job *Job[runtimeJobArgs]) error {
	select {
	case w.completed <- job.Args:
	default:
	}
	return nil
}

type uniqueJobArgs struct {
	TopicID string `json:"topic_id" river:"unique"`
	TraceID string `json:"trace_id"`
}

func (uniqueJobArgs) Kind() string { return "test_unique_job" }

type retryJobArgs struct {
	Name string `json:"name"`
}

func (retryJobArgs) Kind() string { return "test_retry_job" }

type flakyWorker struct {
	WorkerDefaults[retryJobArgs]
	mu        sync.Mutex
	calls     int
	failures  int
	completed chan int
}

func (w *flakyWorker) Work(_ context.Context, _ *Job[retryJobArgs]) error {
	w.mu.Lock()
	w.calls++
	call := w.calls
	w.mu.Unlock()
	if call <= w.failures {
		return fmt.Errorf("planned failure on attempt %d", call)
	}
	if w.completed != nil {
		select {
		case w.completed <- call:
		default:
		}
	}
	return nil
}

func (w *flakyWorker) callCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls
}

// fastRetryPolicy retries shortly after each failure. The delay must be after
// now (River rejects retry times before now) but within the scheduler interval
// so the job becomes available immediately.
type fastRetryPolicy struct{}

func (fastRetryPolicy) NextRetry(*JobRow) time.Time {
	return time.Now().UTC().Add(50 * time.Millisecond)
}

type timeoutJobArgs struct {
	Name string `json:"name"`
}

func (timeoutJobArgs) Kind() string { return "test_timeout_job" }

type blockingWorker struct {
	WorkerDefaults[timeoutJobArgs]
	deadlines chan time.Time
}

func (w *blockingWorker) Work(ctx context.Context, _ *Job[timeoutJobArgs]) error {
	if deadline, ok := ctx.Deadline(); ok {
		select {
		case w.deadlines <- deadline:
		default:
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

type gateJobArgs struct {
	Label string `json:"label"`
}

func (gateJobArgs) Kind() string { return "test_gate_job" }

type gateWorker struct {
	WorkerDefaults[gateJobArgs]
	started chan struct{}
	release chan struct{}
}

func (w *gateWorker) Work(ctx context.Context, _ *Job[gateJobArgs]) error {
	select {
	case w.started <- struct{}{}:
	default:
	}
	select {
	case <-w.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestRiverMigrationAndClientRuntime(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	tables := riverTables(ctx, t, testPool)
	expectTables := []string{"river_job", "river_leader", "river_migration", "river_notification", "river_queue"}
	if strings.Join(tables, ",") != strings.Join(expectTables, ",") {
		t.Fatalf("river tables = %v, want %v", tables, expectTables)
	}
	versions := riverMigrationVersions(ctx, t, testPool)
	if len(versions) != 8 {
		t.Fatalf("river_migration rows = %v, want versions 1..8", versions)
	}

	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	observer := newRecordingObserver()
	worker := &runtimeWorker{completed: make(chan runtimeJobArgs, 4)}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}

	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 2}},
		Workers:           workers,
		Logger:            logger,
		Observer:          observer,
		JobTimeout:        5 * time.Second,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})

	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}
	result, err := client.Enqueue(ctx, runtimeJobArgs{Value: "hello queue"}, nil)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if result.JobID == 0 || result.Duplicate || result.State != JobStateAvailable {
		t.Fatalf("unexpected enqueue result: %+v", result)
	}

	select {
	case args := <-worker.completed:
		if args.Value != "hello queue" {
			t.Fatalf("worker args = %+v, want value %q", args, "hello queue")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not receive the enqueued job")
	}

	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateCompleted)
	})
	if job.Attempt != 1 || job.Kind != "test_runtime_job" || !job.Finalized || !job.Attempted {
		t.Fatalf("completed job = %+v", job)
	}
	if !strings.Contains(job.Args, `"hello queue"`) {
		t.Fatalf("job args = %s, want hello queue payload", job.Args)
	}

	select {
	case finish := <-observer.finishedCh:
		if finish.JobID != result.JobID || finish.Kind != "test_runtime_job" || finish.Err != nil {
			t.Fatalf("observer finish = %+v", finish)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("observer did not receive JobFinished")
	}
	if !observer.sawStarted(result.JobID) {
		t.Fatal("observer did not receive JobStarted")
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop client: %v", err)
	}
	stopped = true
	select {
	case <-client.Stopped():
	case <-time.After(2 * time.Second):
		t.Fatal("Stopped channel did not close after Stop")
	}
	logText := logs.String()
	if !strings.Contains(logText, "queue: client started") || !strings.Contains(logText, "queue: client stopped") {
		t.Fatalf("captured logs missing lifecycle entries:\n%s", logText)
	}
	t.Logf("[runtime] job id=%d kind=%s state=%s attempt=%d; tables=%v; migration versions=%v",
		result.JobID, job.Kind, job.State, job.Attempt, tables, versions)
}

func TestRiverEnqueueTxRollbackAndCommit(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	client, err := New(Config{Pool: testPool})
	if err != nil {
		t.Fatalf("new insert-only client: %v", err)
	}

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	rolledBack, err := client.EnqueueTx(ctx, tx, runtimeJobArgs{Value: "rolled-back"}, nil)
	if err != nil {
		t.Fatalf("enqueue tx: %v", err)
	}
	var inTx int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE id = $1", rolledBack.JobID).Scan(&inTx); err != nil {
		t.Fatalf("count inside tx: %v", err)
	}
	if inTx != 1 {
		t.Fatalf("job visible inside tx = %d, want 1", inTx)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback tx: %v", err)
	}
	if count := countRiverJobs(ctx, t, runtimeJobArgs{}.Kind()); count != 0 {
		t.Fatalf("river_job rows after rollback = %d, want 0", count)
	}

	tx2, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin commit tx: %v", err)
	}
	t.Cleanup(func() { _ = tx2.Rollback(context.Background()) })
	committed, err := client.EnqueueTx(ctx, tx2, runtimeJobArgs{Value: "committed"}, nil)
	if err != nil {
		t.Fatalf("enqueue commit tx: %v", err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}
	job, err := fetchRiverJob(ctx, committed.JobID)
	if err != nil {
		t.Fatalf("fetch committed job: %v", err)
	}
	if job.State != string(JobStateAvailable) || job.Attempt != 0 || job.Finalized ||
		!strings.Contains(job.Args, `"committed"`) {
		t.Fatalf("committed job = %+v", job)
	}
	if count := countRiverJobs(ctx, t, runtimeJobArgs{}.Kind()); count != 1 {
		t.Fatalf("river_job rows after commit = %d, want 1", count)
	}
	t.Logf("[enqueue-tx] rolled-back job %d left 0 rows; committed job %d state=%s attempt=%d",
		rolledBack.JobID, committed.JobID, job.State, job.Attempt)
}

func TestRiverUniqueOptsDedup(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	client, err := New(Config{Pool: testPool})
	if err != nil {
		t.Fatalf("new insert-only client: %v", err)
	}
	opts := &InsertOpts{Unique: &UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}

	first, err := client.Enqueue(ctx, uniqueJobArgs{TopicID: "tpc_1", TraceID: "first"}, opts)
	if err != nil {
		t.Fatalf("first unique enqueue: %v", err)
	}
	if first.Duplicate {
		t.Fatalf("first enqueue reported duplicate: %+v", first)
	}
	second, err := client.Enqueue(ctx, uniqueJobArgs{TopicID: "tpc_1", TraceID: "second"}, opts)
	if err != nil {
		t.Fatalf("second unique enqueue: %v", err)
	}
	if !second.Duplicate || second.JobID != first.JobID {
		t.Fatalf("second enqueue = %+v, want duplicate of job %d", second, first.JobID)
	}
	if count := countRiverJobs(ctx, t, uniqueJobArgs{}.Kind()); count != 1 {
		t.Fatalf("unique job rows = %d, want 1", count)
	}

	other, err := client.Enqueue(ctx, uniqueJobArgs{TopicID: "tpc_2", TraceID: "first"}, opts)
	if err != nil {
		t.Fatalf("other topic enqueue: %v", err)
	}
	if other.Duplicate || other.JobID == first.JobID {
		t.Fatalf("different topic enqueue = %+v, want a distinct job", other)
	}
	if count := countRiverJobs(ctx, t, uniqueJobArgs{}.Kind()); count != 2 {
		t.Fatalf("unique job rows after distinct topic = %d, want 2", count)
	}
	t.Logf("[unique] job %d debounced duplicate (same job id); distinct topic job %d inserted; rows=2",
		first.JobID, other.JobID)
}

func TestRiverScheduledAtPriorityAndTags(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	client, err := New(Config{Pool: testPool})
	if err != nil {
		t.Fatalf("new insert-only client: %v", err)
	}
	scheduledAt := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Microsecond)
	scheduled, err := client.Enqueue(ctx, runtimeJobArgs{Value: "scheduled"}, &InsertOpts{
		Priority:    4,
		MaxAttempts: 7,
		ScheduledAt: scheduledAt,
		Tags:        []string{"sched-tag"},
	})
	if err != nil {
		t.Fatalf("scheduled enqueue: %v", err)
	}
	job, err := fetchRiverJob(ctx, scheduled.JobID)
	if err != nil {
		t.Fatalf("fetch scheduled job: %v", err)
	}
	if job.State != string(JobStateScheduled) {
		t.Fatalf("scheduled job state = %s, want scheduled", job.State)
	}
	if job.Priority != 4 || job.MaxAttempts != 7 {
		t.Fatalf("scheduled job priority/max_attempts = %d/%d, want 4/7", job.Priority, job.MaxAttempts)
	}
	if delta := job.ScheduledAt.Sub(scheduledAt); delta < -time.Second || delta > time.Second {
		t.Fatalf("scheduled_at = %s, want ~%s", job.ScheduledAt, scheduledAt)
	}
	if len(job.Tags) != 1 || job.Tags[0] != "sched-tag" {
		t.Fatalf("tags = %v, want [sched-tag]", job.Tags)
	}

	immediate, err := client.Enqueue(ctx, runtimeJobArgs{Value: "immediate"}, nil)
	if err != nil {
		t.Fatalf("immediate enqueue: %v", err)
	}
	immediateJob, err := fetchRiverJob(ctx, immediate.JobID)
	if err != nil {
		t.Fatalf("fetch immediate job: %v", err)
	}
	if immediateJob.State != string(JobStateAvailable) ||
		immediateJob.Priority != int16(PriorityDefault) ||
		immediateJob.Queue != QueueDefault ||
		immediateJob.MaxAttempts != int16(MaxAttemptsDefault) {
		t.Fatalf("immediate job defaults = %+v", immediateJob)
	}
	t.Logf("[options] scheduled job %d state=%s priority=%d max_attempts=%d scheduled_at=%s tags=%v; default job %d priority=%d queue=%s",
		scheduled.JobID, job.State, job.Priority, job.MaxAttempts, job.ScheduledAt.Format(time.RFC3339), job.Tags,
		immediate.JobID, immediateJob.Priority, immediateJob.Queue)
}

func TestRiverRetriesThenSucceeds(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	worker := &flakyWorker{failures: 2, completed: make(chan int, 4)}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            quietLogger(),
		RetryPolicy:       fastRetryPolicy{},
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
		JobTimeout:        5 * time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}

	result, err := client.Enqueue(ctx, retryJobArgs{Name: "flaky"}, &InsertOpts{MaxAttempts: 3})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	select {
	case call := <-worker.completed:
		if call != 3 {
			t.Fatalf("successful attempt = %d, want 3", call)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("worker did not succeed; calls=%d", worker.callCount())
	}
	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateCompleted)
	})
	if job.Attempt != 3 || job.ErrorsCount != 2 || !job.Finalized {
		t.Fatalf("job after retries = %+v", job)
	}
	if !strings.Contains(job.ErrorsText, "planned failure on attempt 1") ||
		!strings.Contains(job.ErrorsText, "planned failure on attempt 2") {
		t.Fatalf("job errors = %s", job.ErrorsText)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped = true
	t.Logf("[retry] job %d completed after %d attempts (errors=%d)", result.JobID, job.Attempt, job.ErrorsCount)
}

func TestRiverRetriesExhaustedDiscards(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	worker := &flakyWorker{failures: 1000}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            quietLogger(),
		RetryPolicy:       fastRetryPolicy{},
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
		JobTimeout:        5 * time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}

	result, err := client.Enqueue(ctx, retryJobArgs{Name: "doomed"}, &InsertOpts{MaxAttempts: 2})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateDiscarded)
	})
	if job.Attempt != 2 || job.MaxAttempts != 2 || job.ErrorsCount != 2 || !job.Finalized {
		t.Fatalf("discarded job = %+v", job)
	}
	if !strings.Contains(job.ErrorsText, "planned failure on attempt 2") {
		t.Fatalf("job errors = %s", job.ErrorsText)
	}
	time.Sleep(200 * time.Millisecond)
	if calls := worker.callCount(); calls != 2 {
		t.Fatalf("worker calls after discard = %d, want 2", calls)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped = true
	t.Logf("[retry-exhausted] job %d state=%s attempts=%d/%d errors=%d",
		result.JobID, job.State, job.Attempt, job.MaxAttempts, job.ErrorsCount)
}

func TestRiverWorkerTimeout(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	worker := &blockingWorker{deadlines: make(chan time.Time, 1)}
	workers := NewWorkers()
	if err := AddWorker(workers, worker, WorkerOptions{Timeout: 100 * time.Millisecond}); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            quietLogger(),
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
		JobTimeout:        30 * time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}

	start := time.Now()
	result, err := client.Enqueue(ctx, timeoutJobArgs{Name: "slow"}, &InsertOpts{MaxAttempts: 1})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateDiscarded)
	})
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("worker timeout took %s, want ~100ms (worker override, not 30s client timeout)", elapsed)
	}
	if job.Attempt != 1 || job.ErrorsCount != 1 || !strings.Contains(job.ErrorsText, "context deadline exceeded") {
		t.Fatalf("timed-out job = %+v", job)
	}
	select {
	case deadline := <-worker.deadlines:
		if remaining := deadline.Sub(start); remaining > 2*time.Second {
			t.Fatalf("worker deadline %s after start = %s, want ~100ms", remaining, deadline)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not observe a context deadline")
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped = true
	t.Logf("[timeout] job %d discarded after %s; errors contain context deadline exceeded", result.JobID, elapsed.Round(time.Millisecond))
}

func TestRiverGracefulStop(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	worker := &gateWorker{started: make(chan struct{}, 1), release: make(chan struct{})}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		Logger:            logger,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
		JobTimeout:        10 * time.Second,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(worker.release) }) }
	stopped := false
	t.Cleanup(func() {
		release()
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}
	result, err := client.Enqueue(ctx, gateJobArgs{Label: "in-flight"}, nil)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	select {
	case <-worker.started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start the job")
	}

	stopDone := make(chan error, 1)
	go func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		stopDone <- client.Stop(stopCtx)
	}()

	select {
	case err := <-stopDone:
		t.Fatalf("Stop returned while a job was still in flight: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	release()
	select {
	case err := <-stopDone:
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return after the in-flight job finished")
	}
	stopped = true
	select {
	case <-client.Stopped():
	case <-time.After(2 * time.Second):
		t.Fatal("Stopped channel did not close after graceful stop")
	}

	job := waitForRiverJob(ctx, t, result.JobID, func(j riverJob) bool {
		return j.State == string(JobStateCompleted)
	})
	if job.Attempt != 1 {
		t.Fatalf("graceful stop job = %+v", job)
	}

	afterStop, err := client.Enqueue(ctx, gateJobArgs{Label: "after-stop"}, nil)
	if err != nil {
		t.Fatalf("enqueue after stop: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	untouched, err := fetchRiverJob(ctx, afterStop.JobID)
	if err != nil {
		t.Fatalf("fetch job after stop: %v", err)
	}
	if untouched.State != string(JobStateAvailable) || untouched.Attempt != 0 {
		t.Fatalf("job enqueued after Stop was worked: %+v", untouched)
	}
	if logText := logs.String(); !strings.Contains(logText, "queue: client started") || !strings.Contains(logText, "queue: client stopped") {
		t.Fatalf("captured logs missing lifecycle entries:\n%s", logText)
	}
	t.Logf("[graceful-stop] in-flight job %d completed (%s) before Stop returned; job %d enqueued after stop stayed %s",
		result.JobID, job.State, afterStop.JobID, untouched.State)
}

func TestRiverPeriodicJobRunOnStart(t *testing.T) {
	ctx := testContext(t)
	resetRiver(t)

	worker := &runtimeWorker{completed: make(chan runtimeJobArgs, 4)}
	workers := NewWorkers()
	if err := AddWorker(workers, worker); err != nil {
		t.Fatalf("register worker: %v", err)
	}
	periodic := NewPeriodicJob(
		"periodic-runtime-test",
		PeriodicInterval(time.Hour),
		func() (JobArgs, *InsertOpts) {
			return runtimeJobArgs{Value: "periodic-run-on-start"}, &InsertOpts{Priority: 2, Tags: []string{"periodic"}}
		},
		true,
	)
	client, err := New(Config{
		Pool:              testPool,
		Queues:            map[string]QueueConfig{QueueDefault: {MaxWorkers: 1}},
		Workers:           workers,
		PeriodicJobs:      []PeriodicJob{periodic},
		Logger:            quietLogger(),
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new periodic client: %v", err)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start client: %v", err)
	}

	select {
	case args := <-worker.completed:
		if args.Value != "periodic-run-on-start" {
			t.Fatalf("periodic job args = %+v", args)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("RunOnStart periodic job was not worked")
	}
	var jobID int64
	if err := testPool.QueryRow(ctx,
		"SELECT id FROM river_job WHERE kind = $1 ORDER BY id DESC LIMIT 1",
		runtimeJobArgs{}.Kind()).Scan(&jobID); err != nil {
		t.Fatalf("query periodic job: %v", err)
	}
	job := waitForRiverJob(ctx, t, jobID, func(j riverJob) bool {
		return j.State == string(JobStateCompleted)
	})
	if job.Priority != 2 {
		t.Fatalf("periodic job priority = %d, want 2", job.Priority)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("stop periodic client: %v", err)
	}
	stopped = true
	t.Logf("[periodic] RunOnStart periodic job %d completed (priority=%d)", job.ID, job.Priority)
}
