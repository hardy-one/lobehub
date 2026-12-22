package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSpecsCoverageMatchesMountedBaseline(t *testing.T) {
	specs := AllSpecs()
	if len(specs) != 14 {
		t.Fatalf("workflow specs = %d, want 14 mounted workflow families", len(specs))
	}

	// The frozen baseline mounts 14 workflow routes under
	// /api/workflows; the 15th directory is middlewares (QStash auth) and is
	// not a workflow (docs/development/native-backend-baseline-decisions.md §4).
	workflowDir := filepath.Join("..", "..", "apps", "server", "src", "router-hono", "workflows")
	indexBytes, err := os.ReadFile(filepath.Join(workflowDir, "index.ts"))
	if err != nil {
		t.Fatalf("read legacy workflow index: %v", err)
	}
	index := string(indexBytes)
	if got := strings.Count(index, "app.route("); got != 14 {
		t.Fatalf("legacy workflow index mounts %d routes, want 14", got)
	}
	if _, err := os.Stat(filepath.Join(workflowDir, "middlewares")); err != nil {
		t.Fatalf("legacy middlewares directory missing (the 15th directory): %v", err)
	}

	names := make(map[WorkflowName]bool, len(specs))
	kinds := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if names[spec.Name] {
			t.Errorf("duplicate workflow name %q", spec.Name)
		}
		names[spec.Name] = true
		if spec.JobKind == "" || kinds[spec.JobKind] {
			t.Errorf("workflow %s has empty or duplicate job kind %q", spec.Name, spec.JobKind)
		}
		kinds[spec.JobKind] = true
		if len(spec.Actions) == 0 {
			t.Errorf("workflow %s has no actions", spec.Name)
		}
		seenActions := make(map[string]bool, len(spec.Actions))
		for _, action := range spec.Actions {
			if seenActions[action] {
				t.Errorf("workflow %s duplicate action %q", spec.Name, action)
			}
			seenActions[action] = true
		}
		if spec.Trigger == "" || spec.MaxAttempts <= 0 || spec.Backoff.Base <= 0 || spec.Timeout <= 0 {
			t.Errorf("workflow %s has incomplete spec: %+v", spec.Name, spec)
		}
		if !spec.DeadLetter {
			t.Errorf("workflow %s must record dead letters", spec.Name)
		}
		if spec.IdempotencyScope == "" {
			t.Errorf("workflow %s must declare idempotency scope", spec.Name)
		}
		// Every legacy workflow directory has a matching spec.
		if info, err := os.Stat(filepath.Join(workflowDir, string(spec.Name))); err != nil || !info.IsDir() {
			t.Errorf("legacy workflow directory for %s missing: %v", spec.Name, err)
		}
	}

	for _, legacyName := range []string{
		"memory-user-memory", "topic-auto-summary", "agent-eval-run", "agent-signal",
		"inbound-webhook", "expertise-history", "expertise-rejection",
		"onboarding-understanding", "onboarding-task-recommendation", "goal",
		"task", "verify", "widget", "trash",
	} {
		if !names[WorkflowName(legacyName)] {
			t.Errorf("legacy workflow %q has no spec", legacyName)
		}
	}

	cronSpecs := CronSpecs()
	if len(cronSpecs) != 2 {
		t.Fatalf("cron workflow specs = %d, want 2 (trash, widget)", len(cronSpecs))
	}
	cronByName := map[WorkflowName]Spec{}
	for _, spec := range cronSpecs {
		if spec.Cron == nil || spec.Cron.Expression == "" || spec.Cron.Action == "" || spec.Cron.Slot <= 0 {
			t.Errorf("workflow %s has invalid cron spec", spec.Name)
		}
		if spec.Trigger != TriggerCron {
			t.Errorf("workflow %s trigger = %s, want river_cron", spec.Name, spec.Trigger)
		}
		cronByName[spec.Name] = spec
	}
	if _, ok := cronByName[WorkflowTrash]; !ok {
		t.Error("trash workflow missing River cron spec")
	}
	if _, ok := cronByName[WorkflowWidget]; !ok {
		t.Error("widget workflow missing River cron spec")
	}

	// Specs are returned in stable order.
	if got := Names(); len(got) != 14 || got[0] != WorkflowMemoryUserMemory || got[13] != WorkflowTrash {
		t.Errorf("Names() = %v", got)
	}
}

func TestActionCatalog(t *testing.T) {
	wantTotal := 0
	for _, spec := range AllSpecs() {
		wantTotal += len(spec.Actions)
	}
	if wantTotal < 48 {
		t.Fatalf("total workflow actions = %d, want at least 48 legacy endpoints", wantTotal)
	}
	if got := len(memoryUserMemoryActions()); got != 8 {
		t.Errorf("memory-user-memory actions = %d, want 8", got)
	}
	if got := len(agentEvalRunActions()); got != 10 {
		t.Errorf("agent-eval-run actions = %d, want 10", got)
	}
	if got := len(taskActions()); got != 7 {
		t.Errorf("task actions = %d, want 7", got)
	}
	if got := len(verifyActions()); got != 4 {
		t.Errorf("verify actions = %d, want 4", got)
	}
}

func validArgsForEachWorkflow() []Args {
	return []Args{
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
}

func TestArgsValidationIdempotencyAndDecode(t *testing.T) {
	seen := make(map[WorkflowName]bool)
	for _, args := range validArgsForEachWorkflow() {
		spec, ok := SpecFor(args.WorkflowName())
		if !ok {
			t.Fatalf("missing spec for %s", args.WorkflowName())
		}
		seen[args.WorkflowName()] = true
		if err := args.Validate(); err != nil {
			t.Errorf("%s %s Validate: %v", spec.Name, args.ActionName(), err)
		}
		if key := args.ComputeKey(); key == "" {
			t.Errorf("%s %s empty key", spec.Name, args.ActionName())
		}
		withKey := args.WithKey("k1")
		payload, err := json.Marshal(withKey)
		if err != nil {
			t.Fatalf("marshal %s: %v", spec.Name, err)
		}
		if !strings.Contains(string(payload), `"uniqueKey":"k1"`) {
			t.Errorf("%s payload missing uniqueKey: %s", spec.Name, payload)
		}
		decoded, err := DecodeArgs(spec.JobKind, payload)
		if err != nil {
			t.Fatalf("DecodeArgs %s: %v", spec.Name, err)
		}
		if decoded.WorkflowName() != spec.Name || decoded.ActionName() != args.ActionName() ||
			decoded.ComputeKey() != args.ComputeKey() {
			t.Errorf("decoded %s = %s/%s/%s, want %s/%s/%s",
				spec.Name, decoded.WorkflowName(), decoded.ActionName(), decoded.ComputeKey(),
				spec.Name, args.ActionName(), args.ComputeKey())
		}
	}
	if len(seen) != 14 {
		t.Fatalf("valid args covered %d workflows, want 14", len(seen))
	}

	// Validation errors.
	invalid := []Args{
		MemoryUserMemoryArgs{Action: "nope"},
		TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute},
		MemoryUserMemoryArgs{Action: ActionMemoryProcessTopic},
		ExpertiseRejectionArgs{Action: ActionExpertiseRejectionRun, AcceptanceID: "acc"},
		GoalArgs{Action: ActionGoalAdvance, GoalID: "g1"},
		TaskArgs{Action: ActionTaskOnTopicComplete, TaskID: "t1", UserID: "u1"},
		WidgetArgs{Action: ActionWidgetTick},
		TrashArgs{Action: "boom"},
	}
	for _, args := range invalid {
		if err := args.Validate(); err == nil {
			t.Errorf("expected validation error for %+v", args)
		}
	}

	// Topic debounce keys: same topic shares a key regardless of other fields
	// and user; different topics differ.
	t1 := TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_1", UserID: "u1"}
	t2 := TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_1", UserID: "u2", Force: true}
	t3 := TopicAutoSummaryArgs{Action: ActionTopicAutoSummaryExecute, TopicID: "tpc_2", UserID: "u1"}
	if t1.ComputeKey() != t2.ComputeKey() {
		t.Errorf("topic auto-summary keys differ for same topic: %q vs %q", t1.ComputeKey(), t2.ComputeKey())
	}
	if t1.ComputeKey() == t3.ComputeKey() {
		t.Errorf("topic auto-summary keys collide across topics: %q", t1.ComputeKey())
	}
	m1 := MemoryUserMemoryArgs{Action: ActionMemoryProcessTopic, TopicID: "tpc_1", UserID: "u1"}
	m2 := MemoryUserMemoryArgs{Action: ActionMemoryProcessTopic, TopicID: "tpc_1", UserID: "u2"}
	if m1.ComputeKey() != m2.ComputeKey() || !strings.Contains(m1.ComputeKey(), "tpc_1") {
		t.Errorf("memory process-topic key not scoped by topic: %q vs %q", m1.ComputeKey(), m2.ComputeKey())
	}
	// External event dedupe keys ignore payload differences.
	s1 := AgentSignalArgs{Action: ActionAgentSignalRun, UserID: "u1", DedupeKey: "evt_1", SourceEventID: "a"}
	s2 := AgentSignalArgs{Action: ActionAgentSignalRun, UserID: "u2", DedupeKey: "evt_1", SourceEventID: "b"}
	if s1.ComputeKey() != s2.ComputeKey() {
		t.Errorf("agent-signal dedupe keys differ: %q vs %q", s1.ComputeKey(), s2.ComputeKey())
	}
	// Onboarding single-user unique keys.
	o1 := OnboardingTaskRecommendationArgs{Action: ActionOnboardingTaskRecommendationProcess, UserID: "u1", Fingerprint: "fp"}
	o2 := OnboardingTaskRecommendationArgs{Action: ActionOnboardingTaskRecommendationProcess, UserID: "u1", Fingerprint: "fp"}
	o3 := OnboardingTaskRecommendationArgs{Action: ActionOnboardingTaskRecommendationProcess, UserID: "u2", Fingerprint: "fp"}
	if o1.ComputeKey() != o2.ComputeKey() || o1.ComputeKey() == o3.ComputeKey() {
		t.Errorf("onboarding task keys not user-scoped: %q %q %q", o1.ComputeKey(), o2.ComputeKey(), o3.ComputeKey())
	}
	// Trash slot key.
	tr1 := TrashArgs{Action: ActionTrashPurge, SweepSlot: "2026-12-22T06:00:00Z"}
	tr2 := TrashArgs{Action: ActionTrashPurge, SweepSlot: "2026-12-22T07:00:00Z"}
	if tr1.ComputeKey() == tr2.ComputeKey() {
		t.Errorf("trash cron keys collide across slots: %q", tr1.ComputeKey())
	}
}

func TestSpecBackoffExponential(t *testing.T) {
	for _, spec := range AllSpecs() {
		d1 := spec.Backoff.DelayForAttempt(1)
		d2 := spec.Backoff.DelayForAttempt(2)
		d3 := spec.Backoff.DelayForAttempt(3)
		if d1 != spec.Backoff.Base {
			t.Errorf("%s attempt1 delay = %s, want base %s", spec.Name, d1, spec.Backoff.Base)
		}
		if d2 < d1 || d3 < d2 {
			t.Errorf("%s delays not monotonically increasing: %s %s %s", spec.Name, d1, d2, d3)
		}
		if d2 != 2*d1 {
			t.Errorf("%s attempt2 delay = %s, want %s (2x)", spec.Name, d2, 2*d1)
		}
		if spec.Backoff.Max > 0 {
			for attempt := 1; attempt <= 30; attempt++ {
				if got := spec.Backoff.DelayForAttempt(attempt); got > spec.Backoff.Max {
					t.Errorf("%s delay attempt %d = %s exceeds max %s", spec.Name, attempt, got, spec.Backoff.Max)
				}
			}
		}
	}

	fixed := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	b := specForTest(t, WorkflowGoal).Backoff
	b.Now = func() time.Time { return fixed }
	job := &queueJobRow{}
	_ = job
	next := b.NextRetry(nil)
	if !next.Equal(fixed.Add(b.Base)) {
		t.Fatalf("NextRetry(nil) = %s, want %s", next, fixed.Add(b.Base))
	}
}

// queueJobRow is a local alias-free placeholder to keep NextRetry(nil) in the
// test above readable without importing river types here.
type queueJobRow struct{}

func specForTest(t *testing.T, name WorkflowName) Spec {
	t.Helper()
	spec, ok := SpecFor(name)
	if !ok {
		t.Fatalf("missing spec %s", name)
	}
	return spec
}

func TestPeriodicJobsBuild(t *testing.T) {
	engine, err := NewEngine(Config{
		Pool:   testPool,
		Logger: quietLogger(),
		Clock:  func() time.Time { return time.Date(2026, 12, 22, 6, 30, 5, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	periodics, err := engine.PeriodicJobs()
	if err != nil {
		t.Fatalf("PeriodicJobs: %v", err)
	}
	if len(periodics) != 2 {
		t.Fatalf("periodic jobs = %d, want 2", len(periodics))
	}
	ids := map[string]bool{}
	for _, job := range periodics {
		ids[job.ID] = true
		args, opts := job.NewArgs()
		if args == nil || opts == nil {
			t.Fatalf("periodic job %s returned nil args/opts", job.ID)
		}
		if opts.Queue != QueueName || opts.Unique == nil || !opts.Unique.ByArgs {
			t.Errorf("periodic job %s opts = %+v", job.ID, opts)
		}
		payload, _ := json.Marshal(args)
		wantSlot := "2026-12-22T06:00:00Z"
		if job.ID == "workflow-widget" {
			wantSlot = "2026-12-22T06:30:00Z"
		}
		if !strings.Contains(string(payload), wantSlot) {
			t.Errorf("periodic job %s slot not truncated to scheduled window: %s", job.ID, payload)
		}
	}
	if !ids["workflow-widget"] || !ids["workflow-trash"] {
		t.Errorf("periodic job IDs = %v, want workflow-widget and workflow-trash", ids)
	}

	// River accepts the periodic jobs with workers registered.
	workers := newQueueWorkers()
	if err := engine.RegisterWorkers(workers); err != nil {
		t.Fatalf("RegisterWorkers: %v", err)
	}
	client, err := newRunnerClient(t, workers, periodics, nil)
	if err != nil {
		t.Fatalf("newRunnerClient with periodic jobs: %v", err)
	}
	if client == nil {
		t.Fatal("nil River client")
	}
}

func TestMissingPortReturnsError(t *testing.T) {
	engine, err := NewEngine(Config{Pool: testPool, Logger: quietLogger()})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	err = engine.executePort(context.Background(), GoalArgs{Action: ActionGoalAdvance, GoalID: "g1", UserID: "u1"})
	if err == nil || err.Error() != ErrPortNotConfigured.Error() {
		t.Fatalf("executePort error = %v, want ErrPortNotConfigured", err)
	}
}
