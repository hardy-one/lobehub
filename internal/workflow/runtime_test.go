package workflow

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func TestRetryBackoffSchedulesNextAttempt(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	fakes := newFakePorts()
	fakes.goal.log.setErr(errors.New("planned failure"))
	backoff := &queue.Backoff{Base: time.Hour, Max: 2 * time.Hour, Multiplier: 2}
	engine := testEngine(t, fakes.ports(), func(c *Config) {
		c.BackoffOverride = backoff
	})
	startRunner(t, engine, backoff)

	res, err := engine.Enqueue(ctx, GoalArgs{
		Action: ActionGoalAdvance, GoalID: "goal_retry", UserID: "usr_1", Trigger: "created",
	}, &EnqueueOptions{MaxAttempts: 3})
	if err != nil {
		t.Fatalf("enqueue goal: %v", err)
	}

	var state string
	var attempt, maxAttempts, errorsCount int
	var scheduledAt time.Time
	waitFor(t, 15*time.Second, "goal job retryable with exponential scheduled_at", func() bool {
		run, runErr := engine.Store().GetRun(ctx, res.RunID)
		if runErr != nil || run.Status != RunStatusRetryable {
			return false
		}
		err := testPool.QueryRow(ctx, `
			SELECT state::text, attempt, max_attempts,
			       COALESCE(array_length(errors, 1), 0), scheduled_at
			FROM river_job WHERE id = $1`, res.JobID).Scan(
			&state, &attempt, &maxAttempts, &errorsCount, &scheduledAt)
		if err != nil {
			return false
		}
		return state == "retryable" && errorsCount == 1
	})
	if attempt != 1 || maxAttempts != 3 {
		t.Fatalf("river job attempt/max_attempts = %d/%d, want 1/3", attempt, maxAttempts)
	}
	// Backoff attempt 1 = Base = 1 hour.
	delay := scheduledAt.Sub(time.Now().UTC())
	if delay < 50*time.Minute || delay > 65*time.Minute {
		t.Fatalf("scheduled_at = %s (delay %s from now), want ~1h exponential backoff", scheduledAt, delay)
	}
	if calls := fakes.goal.log.count(); calls != 1 {
		t.Fatalf("goal port calls after first failure = %d, want 1", calls)
	}
	run, err := engine.Store().GetRun(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get retryable run: %v", err)
	}
	if run.Attempts != 1 || run.Status != RunStatusRetryable || run.LastError == nil ||
		!strings.Contains(*run.LastError, "planned failure") {
		t.Fatalf("retryable run = %+v", run)
	}
	t.Logf("[backoff] job %d scheduled retry at %s (~1h from now) after attempt %d; run status=%s",
		res.JobID, scheduledAt.Format(time.RFC3339), attempt, run.Status)
}

func TestDeadLetterRecordedAfterRetriesExhausted(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	fakes := newFakePorts()
	fakes.trash.log.setErr(errors.New("purge exploded"))
	backoff := &queue.Backoff{Base: 20 * time.Millisecond, Max: 60 * time.Millisecond, Multiplier: 2}
	ports := fakes.ports()
	ports.Verify = nil // exercise the missing-port dead-letter path below
	engine := testEngine(t, ports, func(c *Config) {
		c.BackoffOverride = backoff
	})
	startRunner(t, engine, backoff)

	slot := "2026-12-22T06:00:00Z"
	res, err := engine.Enqueue(ctx, TrashArgs{Action: ActionTrashPurge, SweepSlot: slot}, &EnqueueOptions{MaxAttempts: 2})
	if err != nil {
		t.Fatalf("enqueue trash purge: %v", err)
	}
	waitFor(t, 20*time.Second, "trash run dead-lettered", func() bool {
		run, runErr := engine.Store().GetRun(ctx, res.RunID)
		if runErr != nil || run.Status != RunStatusDeadLetter {
			return false
		}
		var state string
		if err := testPool.QueryRow(ctx, "SELECT state::text FROM river_job WHERE id = $1", res.JobID).Scan(&state); err != nil {
			return false
		}
		return state == "discarded"
	})
	run, err := engine.Store().GetRun(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get dead-letter run: %v", err)
	}
	if run.Attempts != 2 || run.FinishedAt == nil || run.LeaseOwner != nil ||
		run.LastError == nil || !strings.Contains(*run.LastError, "purge exploded") {
		t.Fatalf("dead-letter run = %+v", run)
	}
	var state string
	var attempt, maxAttempts, errorsCount int
	if err := testPool.QueryRow(ctx, `
		SELECT state::text, attempt, max_attempts, COALESCE(array_length(errors, 1), 0)
		FROM river_job WHERE id = $1`, res.JobID).Scan(&state, &attempt, &maxAttempts, &errorsCount); err != nil {
		t.Fatalf("query river job: %v", err)
	}
	if state != "discarded" || attempt != 2 || maxAttempts != 2 || errorsCount != 2 {
		t.Fatalf("river job after exhaustion = state %s attempt %d/%d errors %d", state, attempt, maxAttempts, errorsCount)
	}
	dl, err := engine.Store().GetDeadLetterByRunID(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get dead letter: %v", err)
	}
	if dl.Workflow != WorkflowTrash || dl.Action != ActionTrashPurge || dl.Attempts != 2 ||
		dl.RiverJobID == nil || *dl.RiverJobID != res.JobID ||
		!strings.Contains(dl.Error, "purge exploded") || len(dl.Payload) == 0 {
		t.Fatalf("dead letter row = %+v", dl)
	}
	if calls := fakes.trash.log.count(); calls != 2 {
		t.Fatalf("trash port calls = %d, want 2", calls)
	}
	tick, err := engine.Store().GetCronTick(ctx, "trash", slot)
	if err != nil {
		t.Fatalf("get cron tick: %v", err)
	}
	if tick.Status != "failed" || !strings.Contains(string(tick.Result), "purge exploded") {
		t.Fatalf("cron tick after failed purge = %+v (result %s)", tick, tick.Result)
	}
	t.Logf("[dead-letter] run %s dead-lettered after %d attempts; river job discarded; tick status=%s",
		run.ID, run.Attempts, tick.Status)

	// A missing business port also follows the dead-letter path.
	res2, err := engine.Enqueue(ctx, VerifyArgs{
		Action: ActionVerifyOnEvidenceComplete, UserID: "usr_no_port", ParentOperationID: "op_missing",
	}, &EnqueueOptions{MaxAttempts: 1})
	if err != nil {
		t.Fatalf("enqueue verify without port: %v", err)
	}
	waitFor(t, 15*time.Second, "missing-port run dead-lettered", func() bool {
		r, runErr := engine.Store().GetRun(ctx, res2.RunID)
		return runErr == nil && r.Status == RunStatusDeadLetter
	})
	dl2, err := engine.Store().GetDeadLetterByRunID(ctx, res2.RunID)
	if err != nil {
		t.Fatalf("get missing-port dead letter: %v", err)
	}
	if !strings.Contains(dl2.Error, ErrPortNotConfigured.Error()) {
		t.Fatalf("missing-port dead letter error = %q, want %q", dl2.Error, ErrPortNotConfigured.Error())
	}
}

func TestLeaseHeartbeatReapAndFencing(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	baseNow := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	now := baseNow
	engine := testEngine(t, Ports{}, func(c *Config) {
		c.Clock = func() time.Time { return now }
		backoff := &queue.Backoff{Base: time.Second, Max: time.Minute, Multiplier: 2}
		c.BackoffOverride = backoff
	})
	store := engine.Store()

	res, err := engine.Enqueue(ctx, GoalArgs{
		Action: ActionGoalAdvance, GoalID: "goal_lease", UserID: "usr_1", Trigger: "created",
	}, &EnqueueOptions{MaxAttempts: 3})
	if err != nil {
		t.Fatalf("enqueue goal: %v", err)
	}
	run, err := store.AcquireLease(ctx, res.RunID, "worker-a", time.Minute, 1)
	if err != nil {
		t.Fatalf("AcquireLease worker-a: %v", err)
	}
	if run.Status != RunStatusRunning || run.Attempts != 1 || run.LeaseOwner == nil || *run.LeaseOwner != "worker-a" {
		t.Fatalf("leased run = %+v", run)
	}
	if run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.Equal(baseNow.Add(time.Minute)) {
		t.Fatalf("lease expiry = %v, want %s", run.LeaseExpiresAt, baseNow.Add(time.Minute))
	}

	if err := store.HeartbeatLease(ctx, res.RunID, "worker-a", 10*time.Minute); err != nil {
		t.Fatalf("HeartbeatLease: %v", err)
	}
	run, err = store.GetRun(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get run after heartbeat: %v", err)
	}
	if run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.Equal(baseNow.Add(10*time.Minute)) {
		t.Fatalf("lease expiry after heartbeat = %v, want %s", run.LeaseExpiresAt, baseNow.Add(10*time.Minute))
	}
	if _, err := store.AcquireLease(ctx, res.RunID, "worker-b", time.Minute, 2); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("AcquireLease by other owner error = %v, want ErrLeaseLost", err)
	}
	if report, err := engine.ReapExpiredLeases(ctx, baseNow.Add(5*time.Minute)); err != nil || report.Recovered != 0 {
		t.Fatalf("ReapExpiredLeases before expiry = report %+v err %v, want recovered 0", report, err)
	}

	// Expire and reap -> retryable run re-enqueued with a fresh River job.
	reapNow := baseNow.Add(11 * time.Minute)
	report, err := engine.ReapExpiredLeases(ctx, reapNow)
	if err != nil {
		t.Fatalf("ReapExpiredLeases: %v", err)
	}
	if report.Recovered != 1 || report.Requeued != 1 || report.DeadLettered != 0 {
		t.Fatalf("reap report = %+v, want recovered 1 requeued 1", report)
	}
	reaped := report.Runs[0].Run
	if reaped.Status != RunStatusQueued || reaped.LeaseOwner != nil || reaped.LeaseExpiresAt != nil ||
		reaped.RiverJobID == nil || *reaped.RiverJobID == res.JobID {
		t.Fatalf("reaped run = %+v (old job %d)", reaped, res.JobID)
	}
	var newJobArgs string
	if err := testPool.QueryRow(ctx, "SELECT args::text FROM river_job WHERE id = $1", *reaped.RiverJobID).Scan(&newJobArgs); err != nil {
		t.Fatalf("query requeued job args: %v", err)
	}
	if !strings.Contains(newJobArgs, "#requeue:1") {
		t.Fatalf("requeued job args missing requeue key suffix: %s", newJobArgs)
	}

	// Fencing: old owner can no longer complete or fail the run.
	if err := store.CompleteRun(ctx, res.RunID, "worker-a"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale CompleteRun error = %v, want ErrLeaseLost", err)
	}
	if err := store.HeartbeatLease(ctx, res.RunID, "worker-a", time.Minute); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale HeartbeatLease error = %v, want ErrLeaseLost", err)
	}
	if _, err := store.RecordFailure(ctx, res.RunID, "worker-a", "stale", 1, 3); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale RecordFailure error = %v, want ErrLeaseLost", err)
	}

	// Exhausted attempts: lease expiry dead-letters the run.
	if _, err := store.AcquireLease(ctx, res.RunID, "worker-c", time.Minute, 3); err != nil {
		t.Fatalf("AcquireLease worker-c: %v", err)
	}
	report2, err := engine.ReapExpiredLeases(ctx, reapNow.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ReapExpiredLeases exhausted: %v", err)
	}
	if report2.Recovered != 1 || report2.DeadLettered != 1 || report2.Requeued != 0 {
		t.Fatalf("exhausted reap report = %+v", report2)
	}
	run, err = store.GetRun(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get dead run: %v", err)
	}
	if run.Status != RunStatusDeadLetter || run.FinishedAt == nil || run.LeaseOwner != nil {
		t.Fatalf("dead-lettered leased run = %+v", run)
	}
	dl, err := store.GetDeadLetterByRunID(ctx, res.RunID)
	if err != nil {
		t.Fatalf("get lease dead letter: %v", err)
	}
	if !strings.Contains(dl.Error, "lease expired after max attempts") {
		t.Fatalf("lease dead letter error = %q", dl.Error)
	}
	t.Logf("[lease] heartbeat extended lease; expiry requeued job %d -> %d; stale owner fenced; exhausted run dead-lettered",
		res.JobID, *reaped.RiverJobID)
}

func TestOrphanScanRecoversAndDeadLetters(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	engine := testEngine(t, Ports{})
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)

	orphanRequeue, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_orphan_requeue", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue orphan requeue: %v", err)
	}
	orphanDead, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_orphan_dead", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue orphan dead: %v", err)
	}
	healthy, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_healthy", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue healthy: %v", err)
	}
	// Remove the backing River jobs for the two orphans, leaving the run rows
	// with dangling river_job_ids; the healthy run keeps its active job.
	if _, err := testPool.Exec(ctx, "DELETE FROM river_job WHERE id IN ($1, $2)", orphanRequeue.JobID, orphanDead.JobID); err != nil {
		t.Fatalf("delete orphan river jobs: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE workflow_runs SET updated_at = $2 WHERE id IN ($1, $3, $4)`,
		orphanRequeue.RunID, now.Add(-2*time.Hour), orphanDead.RunID, healthy.RunID); err != nil {
		t.Fatalf("backdate run updated_at: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE workflow_runs SET attempts = max_attempts WHERE id = $1`, orphanDead.RunID); err != nil {
		t.Fatalf("exhaust orphan attempts: %v", err)
	}

	report, err := engine.ScanOrphans(ctx, now, 15*time.Minute)
	if err != nil {
		t.Fatalf("ScanOrphans: %v", err)
	}
	if report.Recovered != 2 || report.Requeued != 1 || report.DeadLettered != 1 {
		t.Fatalf("orphan report = %+v, want recovered 2 requeued 1 dead 1", report)
	}
	requeued, err := engine.Store().GetRun(ctx, orphanRequeue.RunID)
	if err != nil {
		t.Fatalf("get requeued orphan: %v", err)
	}
	if requeued.Status != RunStatusQueued || requeued.RiverJobID == nil || *requeued.RiverJobID == orphanRequeue.JobID {
		t.Fatalf("requeued orphan = %+v", requeued)
	}
	if got := countRows(t, "SELECT count(*) FROM river_job WHERE id = $1 AND state = 'available'", *requeued.RiverJobID); got != 1 {
		t.Fatalf("new river job for requeued orphan count = %d, want 1 available", got)
	}
	dead, err := engine.Store().GetRun(ctx, orphanDead.RunID)
	if err != nil {
		t.Fatalf("get dead orphan: %v", err)
	}
	if dead.Status != RunStatusDeadLetter || dead.FinishedAt == nil {
		t.Fatalf("dead orphan = %+v", dead)
	}
	dl, err := engine.Store().GetDeadLetterByRunID(ctx, orphanDead.RunID)
	if err != nil {
		t.Fatalf("get orphan dead letter: %v", err)
	}
	if !strings.Contains(dl.Error, "orphaned after max attempts") {
		t.Fatalf("orphan dead letter error = %q", dl.Error)
	}
	healthyRun, err := engine.Store().GetRun(ctx, healthy.RunID)
	if err != nil {
		t.Fatalf("get healthy run: %v", err)
	}
	if healthyRun.Status != RunStatusQueued || healthyRun.RiverJobID == nil || *healthyRun.RiverJobID != healthy.JobID {
		t.Fatalf("healthy run was touched by orphan scan: %+v", healthyRun)
	}
	t.Logf("[orphan] 2 dangling runs recovered (1 requeued -> job %d, 1 dead-lettered); active job left untouched",
		*requeued.RiverJobID)
}

func TestCronSweepMutualExclusionAndIdempotency(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	engineA := testEngine(t, Ports{}, func(c *Config) { c.LeaseOwner = "cron-a" })
	engineB := testEngine(t, Ports{}, func(c *Config) { c.LeaseOwner = "cron-b" })

	var calls int32
	started := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan struct {
		result CronResult
		err    error
	}, 1)
	go func() {
		result, err := engineA.RunCronSweep(ctx, "trash", "2026-12-22T06:00:00Z", func(context.Context) error {
			atomic.AddInt32(&calls, 1)
			close(started)
			<-release
			return nil
		})
		firstDone <- struct {
			result CronResult
			err    error
		}{result, err}
	}()
	<-started

	// Second instance while first holds the advisory lock: busy, not executed.
	busyResult, err := engineB.RunCronSweep(ctx, "trash", "2026-12-22T06:00:00Z", func(context.Context) error {
		atomic.AddInt32(&calls, 1)
		return nil
	})
	if err != nil {
		t.Fatalf("busy RunCronSweep error: %v", err)
	}
	if busyResult.Locked || busyResult.Executed || busyResult.Duplicate {
		t.Fatalf("busy cron result = %+v, want locked=false executed=false duplicate=false", busyResult)
	}
	close(release)
	first := <-firstDone
	if first.err != nil {
		t.Fatalf("first RunCronSweep error: %v", first.err)
	}
	if !first.result.Locked || !first.result.Executed || first.result.Duplicate {
		t.Fatalf("first cron result = %+v, want locked+executed", first.result)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("cron callback calls after concurrent attempt = %d, want 1", got)
	}

	// Same slot again after success: idempotent duplicate, callback not run.
	dupResult, err := engineB.RunCronSweep(ctx, "trash", "2026-12-22T06:00:00Z", func(context.Context) error {
		atomic.AddInt32(&calls, 1)
		return nil
	})
	if err != nil {
		t.Fatalf("duplicate RunCronSweep error: %v", err)
	}
	if !dupResult.Locked || dupResult.Executed || !dupResult.Duplicate {
		t.Fatalf("duplicate cron result = %+v, want locked duplicate skipped", dupResult)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("cron callback calls after duplicate tick = %d, want 1", got)
	}

	// A new slot executes once under the global mutex.
	nextResult, err := engineB.RunCronSweep(ctx, "trash", "2026-12-22T07:00:00Z", func(context.Context) error {
		atomic.AddInt32(&calls, 1)
		return nil
	})
	if err != nil || !nextResult.Executed || nextResult.Duplicate {
		t.Fatalf("next slot cron result = %+v err %v, want executed", nextResult, err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("cron callback calls after next slot = %d, want 2", got)
	}
	ticks, err := engineA.Store().ListCronTicks(ctx, "trash")
	if err != nil {
		t.Fatalf("list cron ticks: %v", err)
	}
	if len(ticks) != 2 {
		t.Fatalf("cron ticks = %d, want 2", len(ticks))
	}
	for _, tick := range ticks {
		if tick.Status != "succeeded" || tick.FinishedAt == nil {
			t.Errorf("cron tick %s = %+v, want succeeded", tick.Slot, tick)
		}
	}

	// A failed tick may be retried by a later worker instance.
	failSlot := "2026-12-22T08:00:00Z"
	failResult, failErr := engineA.RunCronSweep(ctx, "trash", failSlot, func(context.Context) error {
		atomic.AddInt32(&calls, 1)
		return errors.New("sweep failed")
	})
	if failErr == nil || !failResult.Executed {
		t.Fatalf("failed cron result = %+v err %v, want executed with error", failResult, failErr)
	}
	tick, err := engineA.Store().GetCronTick(ctx, "trash", failSlot)
	if err != nil || tick.Status != "failed" {
		t.Fatalf("failed tick = %+v err %v, want failed", tick, err)
	}
	retryResult, retryErr := engineB.RunCronSweep(ctx, "trash", failSlot, func(context.Context) error {
		atomic.AddInt32(&calls, 1)
		return nil
	})
	if retryErr != nil || !retryResult.Executed || retryResult.Duplicate {
		t.Fatalf("retry cron result = %+v err %v, want executed", retryResult, retryErr)
	}
	tick, err = engineB.Store().GetCronTick(ctx, "trash", failSlot)
	if err != nil || tick.Status != "succeeded" {
		t.Fatalf("retried tick = %+v err %v, want succeeded", tick, err)
	}
	t.Logf("[cron] concurrent instance skipped by advisory mutex; duplicate slot skipped; failed slot reclaimed; total callback calls=%d",
		atomic.LoadInt32(&calls))

	// Validation errors.
	if _, err := engineA.RunCronSweep(ctx, "", "slot", func(context.Context) error { return nil }); err == nil {
		t.Error("empty sweep accepted")
	}
	if _, err := engineA.RunCronSweep(ctx, "trash", "slot", nil); err == nil {
		t.Error("nil cron callback accepted")
	}

}
