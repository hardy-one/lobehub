package workflow

import (
	"context"
	"errors"

	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func newQueueWorkers() *queue.Workers {
	return queue.NewWorkers()
}

func newRunnerClient(
	t *testing.T,
	workers *queue.Workers,
	periodics []queue.PeriodicJob,
	backoff *queue.Backoff,
) (*queue.Client, error) {
	t.Helper()
	cfg := queue.Config{
		Pool:              testPool,
		Queues:            map[string]queue.QueueConfig{QueueName: {MaxWorkers: 4}},
		Workers:           workers,
		PeriodicJobs:      periodics,
		Logger:            quietLogger(),
		JobTimeout:        10 * time.Second,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 30 * time.Millisecond,
	}
	if backoff != nil {
		cfg.RetryPolicy = *backoff
	}
	return queue.New(cfg)
}

func startRunner(t *testing.T, engine *Engine, backoff *queue.Backoff) *queue.Client {
	t.Helper()
	workers := queue.NewWorkers()
	if err := engine.RegisterWorkers(workers); err != nil {
		t.Fatalf("register workers: %v", err)
	}
	client, err := newRunnerClient(t, workers, nil, backoff)
	if err != nil {
		t.Fatalf("new runner client: %v", err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatalf("start runner client: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	return client
}

func testEngine(t *testing.T, ports Ports, opts ...func(*Config)) *Engine {
	t.Helper()
	cfg := Config{
		Pool:       testPool,
		Ports:      ports,
		Logger:     quietLogger(),
		LeaseTTL:   time.Minute,
		LeaseOwner: "test-owner",
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	engine, err := NewEngine(cfg)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	return engine
}

func countRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var count int
	if err := testPool.QueryRow(context.Background(), sql, args...).Scan(&count); err != nil {
		t.Fatalf("count query %q: %v", sql, err)
	}
	return count
}

func TestEnqueueTxRollbackAndCommitAtomicity(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	if _, err := testPool.Exec(ctx, `CREATE TABLE IF NOT EXISTS workflow_test_business_rows (id text PRIMARY KEY)`); err != nil {
		t.Fatalf("create business test table: %v", err)
	}
	if _, err := testPool.Exec(ctx, "TRUNCATE TABLE workflow_test_business_rows"); err != nil {
		t.Fatalf("truncate business test table: %v", err)
	}
	engine := testEngine(t, Ports{})

	if _, err := engine.EnqueueTx(ctx, nil, TopicAutoSummaryArgs{}, nil); !errors.Is(err, ErrNilTx) {
		t.Fatalf("EnqueueTx nil tx error = %v, want ErrNilTx", err)
	}

	args := TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_rollback", UserID: "usr_1"}

	tx, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin rollback tx: %v", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO workflow_test_business_rows (id) VALUES ($1)", "rollback"); err != nil {
		t.Fatalf("insert business row in tx: %v", err)
	}
	res, err := engine.EnqueueTx(ctx, tx, args, nil)
	if err != nil {
		t.Fatalf("EnqueueTx: %v", err)
	}
	if res.RunID == "" || res.JobID == 0 || res.Duplicate {
		t.Fatalf("enqueue result = %+v", res)
	}
	// Visible inside the transaction (must query through tx, not the pool).
	var rowsInTx int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM workflow_test_business_rows WHERE id = 'rollback'").Scan(&rowsInTx); err != nil {
		t.Fatalf("count business row in tx: %v", err)
	}
	if rowsInTx != 1 {
		t.Fatalf("business rows in tx before commit = %d, want 1", rowsInTx)
	}
	var jobsInTx, runsInTx int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM river_job").Scan(&jobsInTx); err != nil {
		t.Fatalf("count river_job in tx: %v", err)
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM workflow_runs").Scan(&runsInTx); err != nil {
		t.Fatalf("count workflow_runs in tx: %v", err)
	}
	if jobsInTx != 1 || runsInTx != 1 {
		t.Fatalf("rows visible in tx: river_job=%d workflow_runs=%d, want 1/1", jobsInTx, runsInTx)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback tx: %v", err)
	}
	// Everything rolls back together: business row, River job and workflow run.
	if got := countRows(t, "SELECT count(*) FROM workflow_test_business_rows"); got != 0 {
		t.Fatalf("business rows after rollback = %d, want 0", got)
	}
	if got := countRows(t, "SELECT count(*) FROM river_job"); got != 0 {
		t.Fatalf("river_job rows after rollback = %d, want 0", got)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_runs"); got != 0 {
		t.Fatalf("workflow_runs rows after rollback = %d, want 0", got)
	}

	commitArgs := TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_commit", UserID: "usr_1"}
	tx2, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin commit tx: %v", err)
	}
	if _, err := tx2.Exec(ctx, "INSERT INTO workflow_test_business_rows (id) VALUES ($1)", "commit"); err != nil {
		t.Fatalf("insert business row in commit tx: %v", err)
	}
	committed, err := engine.EnqueueTx(ctx, tx2, commitArgs, nil)
	if err != nil {
		t.Fatalf("EnqueueTx commit: %v", err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_test_business_rows WHERE id = 'commit'"); got != 1 {
		t.Fatalf("business row after commit = %d, want 1", got)
	}
	if got := countRows(t, "SELECT count(*) FROM river_job WHERE id = $1", committed.JobID); got != 1 {
		t.Fatalf("river_job row after commit = %d, want 1", got)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_runs WHERE id = $1", committed.RunID); got != 1 {
		t.Fatalf("workflow_runs row after commit = %d, want 1", got)
	}
	run, err := engine.Store().GetRun(ctx, committed.RunID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != RunStatusQueued || run.Workflow != WorkflowTopicAutoSummary ||
		run.Action != ActionTopicAutoSummaryExecute || run.IdempotencyKey != "topic:tpc_commit" ||
		run.RiverJobID == nil || *run.RiverJobID != committed.JobID {
		t.Fatalf("committed run = %+v", run)
	}
	var kind string
	if err := testPool.QueryRow(ctx, "SELECT kind FROM river_job WHERE id = $1", committed.JobID).Scan(&kind); err != nil {
		t.Fatalf("query river job kind: %v", err)
	}
	if kind != KindTopicAutoSummary {
		t.Fatalf("river_job kind = %q, want %q", kind, KindTopicAutoSummary)
	}
	t.Logf("[atomicity] rolled-back tx left 0 business/job/run rows; committed tx left business=1 job=%d run=%s",
		committed.JobID, committed.RunID)
}

func TestEnqueueUniqueKeyDebounce(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	engine := testEngine(t, Ports{})

	first, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_1", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("first enqueue: %v", err)
	}
	if first.Duplicate || first.JobID == 0 || first.RunID == "" {
		t.Fatalf("first enqueue = %+v", first)
	}
	second, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_1", UserID: "usr_2", Force: true,
	}, nil)
	if err != nil {
		t.Fatalf("second enqueue: %v", err)
	}
	if !second.Duplicate || second.JobID != first.JobID || second.RunID != first.RunID {
		t.Fatalf("second enqueue = %+v, want duplicate of job %d run %s", second, first.JobID, first.RunID)
	}
	if got := countRows(t, "SELECT count(*) FROM river_job WHERE kind = $1", KindTopicAutoSummary); got != 1 {
		t.Fatalf("river_job rows for topic debounce = %d, want 1", got)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_runs WHERE workflow = $1", WorkflowTopicAutoSummary); got != 1 {
		t.Fatalf("workflow_runs rows for topic debounce = %d, want 1", got)
	}

	other, err := engine.Enqueue(ctx, TopicAutoSummaryArgs{
		Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_2", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("other topic enqueue: %v", err)
	}
	if other.Duplicate || other.JobID == first.JobID {
		t.Fatalf("different topic enqueue = %+v, want distinct job", other)
	}

	// Single-user onboarding unique job.
	onboarding := OnboardingTaskRecommendationArgs{
		Action: ActionOnboardingTaskRecommendationProcess, UserID: "usr_9", Fingerprint: "fp_1",
	}
	o1, err := engine.Enqueue(ctx, onboarding, nil)
	if err != nil {
		t.Fatalf("onboarding enqueue: %v", err)
	}
	o2, err := engine.Enqueue(ctx, onboarding, nil)
	if err != nil {
		t.Fatalf("onboarding duplicate enqueue: %v", err)
	}
	if !o2.Duplicate || o2.JobID != o1.JobID {
		t.Fatalf("onboarding duplicate = %+v, want duplicate of %d", o2, o1.JobID)
	}
	otherUser := onboarding
	otherUser.UserID = "usr_10"
	o3, err := engine.Enqueue(ctx, otherUser, nil)
	if err != nil {
		t.Fatalf("onboarding other user enqueue: %v", err)
	}
	if o3.Duplicate || o3.JobID == o1.JobID {
		t.Fatalf("onboarding other user = %+v, want distinct job", o3)
	}
	t.Logf("[unique] duplicate topic job debounced to job %d; distinct topic job %d; onboarding duplicate -> %d",
		first.JobID, other.JobID, o2.JobID)
}

func TestParentChildRunsAndRollbackOnMissingParent(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	engine := testEngine(t, Ports{})

	parent, err := engine.Enqueue(ctx, GoalArgs{
		Action: ActionGoalAdvance, GoalID: "goal_1", UserID: "usr_1", Trigger: "created",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue parent: %v", err)
	}
	child, err := engine.EnqueueChild(ctx, parent.RunID, AgentEvalRunArgs{
		Action: ActionAgentEvalRunBenchmark, RunID: "run_1", UserID: "usr_1",
	}, nil)
	if err != nil {
		t.Fatalf("enqueue child: %v", err)
	}
	childRun, err := engine.Store().GetRun(ctx, child.RunID)
	if err != nil {
		t.Fatalf("get child run: %v", err)
	}
	if childRun.ParentRunID == nil || *childRun.ParentRunID != parent.RunID {
		t.Fatalf("child parent_run_id = %v, want %s", childRun.ParentRunID, parent.RunID)
	}
	children, err := engine.Store().ListChildren(ctx, parent.RunID)
	if err != nil {
		t.Fatalf("list children: %v", err)
	}
	if len(children) != 1 || children[0].ID != child.RunID {
		t.Fatalf("children = %+v, want [%s]", children, child.RunID)
	}

	jobsBefore := countRows(t, "SELECT count(*) FROM river_job")
	runsBefore := countRows(t, "SELECT count(*) FROM workflow_runs")
	if _, err := engine.EnqueueChild(ctx, "wfr_missing", VerifyArgs{
		Action: ActionVerifyOnEvidenceComplete, UserID: "usr_1", ParentOperationID: "op_1",
	}, nil); err == nil {
		t.Fatal("EnqueueChild with missing parent succeeded, want FK error")
	}
	if got := countRows(t, "SELECT count(*) FROM river_job"); got != jobsBefore {
		t.Fatalf("river_job rows after failed child enqueue = %d, want %d", got, jobsBefore)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_runs"); got != runsBefore {
		t.Fatalf("workflow_runs rows after failed child enqueue = %d, want %d", got, runsBefore)
	}
	t.Logf("[parent-child] parent=%s child=%s linked; missing parent rolled back job insert", parent.RunID, child.RunID)
}

func TestWorkerDispatchesEveryWorkflowPort(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	fakes := newFakePorts()
	engine := testEngine(t, fakes.ports())

	allArgs := []Args{
		MemoryUserMemoryArgs{Action: ActionMemoryProcessTopic, TopicID: "tpc_mem"},
		TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_1", UserID: "usr_1"},
		AgentEvalRunArgs{Action: ActionAgentEvalRunBenchmark, RunID: "run_1", UserID: "usr_1"},
		AgentSignalArgs{Action: ActionAgentSignalRun, UserID: "usr_1", DedupeKey: "evt_1"},
		InboundWebhookArgs{Action: ActionInboundWebhookWake, WebhookID: "wh_1"},
		ExpertiseHistoryArgs{Action: ActionExpertiseHistoryTopic, UserID: "usr_1", AgentID: "agt_1", TopicID: "tpc_1"},
		ExpertiseRejectionArgs{Action: ActionExpertiseRejectionRun, AcceptanceID: "acc_1", VerifyRunID: "vrun_1", UserID: "usr_1"},
		OnboardingUnderstandingArgs{Action: ActionOnboardingUnderstandingProcessProviders, UserID: "usr_1", Fingerprint: "fp_1"},
		OnboardingTaskRecommendationArgs{Action: ActionOnboardingTaskRecommendationProcess, UserID: "usr_1", Fingerprint: "fp_1"},
		GoalArgs{Action: ActionGoalAdvance, GoalID: "goal_1", UserID: "usr_1", Trigger: "created"},
		TaskArgs{Action: ActionTaskHeartbeatTick, TaskID: "task_1", UserID: "usr_1"},
		VerifyArgs{Action: ActionVerifyOnEvidenceComplete, UserID: "usr_1", ParentOperationID: "op_1"},
		WidgetArgs{Action: ActionWidgetRunWidget, WidgetID: "wdg_1"},
		TrashArgs{Action: ActionTrashPurge, SweepSlot: "2026-12-22T06:00:00Z"},
	}
	results := make(map[WorkflowName]EnqueueResult, len(allArgs))
	for _, args := range allArgs {
		res, err := engine.Enqueue(ctx, args, nil)
		if err != nil {
			t.Fatalf("enqueue %s: %v", args.WorkflowName(), err)
		}
		results[args.WorkflowName()] = res
	}
	startRunner(t, engine, nil)

	waitFor(t, 20*time.Second, "all workflow runs succeeded", func() bool {
		return countRows(t, "SELECT count(*) FROM workflow_runs WHERE status = 'succeeded'") == len(allArgs) &&
			countRows(t, "SELECT count(*) FROM river_job WHERE state = 'completed'") == len(allArgs)
	})

	counts := map[WorkflowName]int{
		WorkflowMemoryUserMemory:             fakes.memory.log.count(),
		WorkflowTopicAutoSummary:             fakes.topic.log.count(),
		WorkflowAgentEvalRun:                 fakes.agentEval.log.count(),
		WorkflowAgentSignal:                  fakes.agentSignal.log.count(),
		WorkflowInboundWebhook:               fakes.inbound.log.count(),
		WorkflowExpertiseHistory:             fakes.expertiseHistory.log.count(),
		WorkflowExpertiseRejection:           fakes.expertiseRejection.log.count(),
		WorkflowOnboardingUnderstanding:      fakes.onboardingUnderstanding.log.count(),
		WorkflowOnboardingTaskRecommendation: fakes.onboardingRecommendation.log.count(),
		WorkflowGoal:                         fakes.goal.log.count(),
		WorkflowTask:                         fakes.task.log.count(),
		WorkflowVerify:                       fakes.verify.log.count(),
		WorkflowWidget:                       fakes.widget.log.count(),
		WorkflowTrash:                        fakes.trash.log.count(),
	}
	for workflow, count := range counts {
		if count != 1 {
			t.Errorf("workflow %s port calls = %d, want 1", workflow, count)
		}
		run, err := engine.Store().GetRun(ctx, results[workflow].RunID)
		if err != nil {
			t.Fatalf("get run %s: %v", workflow, err)
		}
		if run.Status != RunStatusSucceeded || run.Attempts != 1 || run.LeaseOwner != nil ||
			run.FinishedAt == nil || run.StartedAt == nil {
			t.Errorf("workflow %s run after success = %+v", workflow, run)
		}
	}
	if got := countRows(t, "SELECT count(*) FROM river_job WHERE state = 'completed'"); got != len(allArgs) {
		t.Fatalf("completed river jobs = %d, want %d", got, len(allArgs))
	}
	// Trash purge goes through the per-slot cron guard.
	tick, err := engine.Store().GetCronTick(ctx, "trash", "2026-12-22T06:00:00Z")
	if err != nil {
		t.Fatalf("get trash cron tick: %v", err)
	}
	if tick.Status != "succeeded" || tick.FinishedAt == nil {
		t.Fatalf("trash cron tick = %+v, want succeeded", tick)
	}
	t.Logf("[dispatch] all 14 workflow ports invoked once; %d runs succeeded; trash cron tick succeeded",
		len(allArgs))
}

func TestEnqueueValidationErrors(t *testing.T) {
	ctx := testContext(t)
	resetWorkflowTables(t)
	engine := testEngine(t, Ports{})
	cases := []Args{
		nil,
		MemoryUserMemoryArgs{Action: ActionMemoryProcessTopic},
		TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute},
		GoalArgs{Action: ActionGoalAdvance, GoalID: "g1"},
	}
	for _, args := range cases {
		if _, err := engine.Enqueue(ctx, args, nil); err == nil {
			t.Errorf("Enqueue(%+v) succeeded, want validation error", args)
		}
	}
	if got := countRows(t, "SELECT count(*) FROM river_job"); got != 0 {
		t.Fatalf("river_job rows after validation failures = %d, want 0", got)
	}
	if got := countRows(t, "SELECT count(*) FROM workflow_runs"); got != 0 {
		t.Fatalf("workflow_runs rows after validation failures = %d, want 0", got)
	}
}
