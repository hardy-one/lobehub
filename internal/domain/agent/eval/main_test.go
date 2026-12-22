package eval_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	"github.com/hardy-one/lobehub-native/internal/workflow"
)

const (
	evalUser      = "eval-user"
	evalOther     = "eval-other"
	evalWorkspace = "eval-ws"
)

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, "lobe_native_agent_eval_", "agent eval"))
}

type evalPortProxy struct {
	runner *eval.Runner
}

func (p *evalPortProxy) Execute(ctx context.Context, args workflow.AgentEvalRunArgs) error {
	return p.runner.Execute(ctx, args)
}

type harnessOptions struct {
	caseHandler func(context.Context, eval.CaseExecutionRequest) (eval.CaseExecutionResult, error)
	onCase      func(eval.CaseExecutionRequest)
	judge       eval.JudgePort
	external    eval.ExternalEvalAdapter
	pageSize    int
}

type evalHarness struct {
	t         *testing.T
	ctx       context.Context
	now       time.Time
	pool      *pgxpool.Pool
	client    *queue.Client
	engine    *workflow.Engine
	runner    *eval.Runner
	scheduler *eval.Scheduler
	executor  *recordingExecutor
	store     *store.AgentEvalStore
	importer  *eval.Importer
}

func newHarness(t *testing.T, opts harnessOptions) *evalHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	executor := &recordingExecutor{handler: opts.caseHandler, onCase: opts.onCase}
	judge := opts.judge
	if judge == nil {
		judge = &stubJudge{result: eval.JudgeResult{Score: 1, Passed: true, Reason: "ok"}}
	}
	external := opts.external
	if external == nil {
		external = eval.NewLocalExternalEvalAdapter(eval.NewScorer(judge), 1)
	}

	pool, err := pgxpool.New(ctx, pgtest.TestDSN)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	proxy := &evalPortProxy{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	engine, err := workflow.NewEngine(workflow.Config{
		Pool:       pool,
		Ports:      workflow.Ports{AgentEvalRun: proxy},
		Clock:      clock,
		LeaseTTL:   time.Minute,
		LeaseOwner: "eval-test-owner",
		Logger:     logger,
	})
	if err != nil {
		pool.Close()
		t.Fatalf("workflow.NewEngine: %v", err)
	}
	runner, err := eval.NewRunner(eval.RunnerConfig{
		Stores:   eval.NewPGStoreFactory(pgtest.DB, clock),
		Topics:   eval.NewPGTopicProvisioner(pgtest.DB, clock),
		Judge:    judge,
		Cases:    executor,
		External: external,
		Workflow: engine,
		Now:      clock,
		PageSize: opts.pageSize,
	})
	if err != nil {
		pool.Close()
		t.Fatalf("eval.NewRunner: %v", err)
	}
	proxy.runner = runner
	workers := queue.NewWorkers()
	if err := engine.RegisterWorkers(workers); err != nil {
		pool.Close()
		t.Fatalf("RegisterWorkers: %v", err)
	}
	client, err := queue.New(queue.Config{
		Pool: pool,
		Queues: map[string]queue.QueueConfig{
			workflow.QueueName: {MaxWorkers: 1, FetchCooldown: 5 * time.Millisecond, FetchPollInterval: 20 * time.Millisecond},
		},
		Workers:           workers,
		Logger:            logger,
		JobTimeout:        30 * time.Second,
		FetchCooldown:     5 * time.Millisecond,
		FetchPollInterval: 20 * time.Millisecond,
	})
	if err != nil {
		pool.Close()
		t.Fatalf("queue.New: %v", err)
	}
	if err := client.Start(ctx); err != nil {
		pool.Close()
		t.Fatalf("queue client Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		_ = client.Stop(stopCtx)
		pool.Close()
	})

	h := &evalHarness{
		t:         t,
		ctx:       ctx,
		now:       now,
		pool:      pool,
		client:    client,
		engine:    engine,
		runner:    runner,
		scheduler: eval.NewScheduler(engine),
		executor:  executor,
		store:     store.NewAgentEvalStore(pgtest.DB, store.AgentEvalStoreOptions{UserID: evalUser, Clock: clock}),
		importer:  eval.NewImporter(eval.NewPGStoreFactory(pgtest.DB, clock), clock),
	}
	h.reset()
	return h
}

func (h *evalHarness) exec(query string, args ...any) {
	h.t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		h.t.Fatalf("exec %q: %v", query, err)
	}
}

func (h *evalHarness) reset() {
	h.t.Helper()
	for _, table := range []string{
		"river_job", "workflow_runs", "workflow_dead_letters", "workflow_cron_ticks",
	} {
		h.exec("TRUNCATE TABLE " + table + " CASCADE")
	}
	h.exec("TRUNCATE TABLE users CASCADE")
	h.exec("TRUNCATE TABLE workspaces CASCADE")
	h.exec(`
		INSERT INTO users (id, username, full_name, avatar)
		VALUES ($1, 'eval-user', 'Eval User', 'https://avatar/eval-user'),
		       ($2, 'eval-other', 'Eval Other', 'https://avatar/eval-other')`,
		evalUser, evalOther,
	)
	h.exec(`
		INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, 'eval-ws', 'Eval Workspace', $2)`, evalWorkspace, evalUser)
	h.exec(`
		INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ($1, $2, 'member')`, evalWorkspace, evalUser)
}

type seedCase struct {
	ID            string
	Input         string
	Expected      string
	EvalMode      string
	EvalConfig    map[string]any
	Metadata      map[string]any
	EnvironmentID *string
	SortOrder     *int
}

func (h *evalHarness) seedDataset(
	benchmarkID string,
	rubrics []map[string]any,
	evalMode string,
	evalConfig map[string]any,
	cases []seedCase,
) string {
	h.t.Helper()
	if benchmarkID != "" {
		if _, err := h.store.CreateBenchmark(h.ctx, store.CreateAgentEvalBenchmarkInput{
			ID: benchmarkID, Identifier: benchmarkID, Name: "Benchmark " + benchmarkID, Rubrics: rubrics,
		}); err != nil {
			h.t.Fatalf("CreateBenchmark: %v", err)
		}
	}
	datasetID := "ds_" + benchmarkID
	if benchmarkID == "" {
		datasetID = "ds_default"
	}
	var benchmarkPtr *string
	if benchmarkID != "" {
		benchmarkPtr = &benchmarkID
	}
	var modePtr *string
	if evalMode != "" {
		mode := evalMode
		modePtr = &mode
	}
	if _, err := h.store.CreateDataset(h.ctx, store.CreateAgentEvalDatasetInput{
		ID:          datasetID,
		BenchmarkID: benchmarkPtr,
		Identifier:  datasetID,
		Name:        "Dataset " + datasetID,
		EvalMode:    modePtr,
		EvalConfig:  evalConfig,
	}); err != nil {
		h.t.Fatalf("CreateDataset: %v", err)
	}
	for index, item := range cases {
		var mode *string
		if item.EvalMode != "" {
			value := item.EvalMode
			mode = &value
		}
		sortOrder := index + 1
		if item.SortOrder != nil {
			sortOrder = *item.SortOrder
		}
		if _, err := h.store.CreateTestCase(h.ctx, store.CreateAgentEvalTestCaseInput{
			ID:            item.ID,
			DatasetID:     datasetID,
			EnvironmentID: item.EnvironmentID,
			Content: map[string]any{
				"input":    item.Input,
				"expected": item.Expected,
			},
			EvalMode:   mode,
			EvalConfig: item.EvalConfig,
			Metadata:   item.Metadata,
			SortOrder:  &sortOrder,
		}); err != nil {
			h.t.Fatalf("CreateTestCase %s: %v", item.ID, err)
		}
	}
	return datasetID
}

func (h *evalHarness) createRun(runID, datasetID string, config map[string]any) {
	h.t.Helper()
	if _, _, err := h.store.CreateRun(h.ctx, store.CreateAgentEvalRunInput{
		ID:        runID,
		DatasetID: datasetID,
		Status:    "idle",
		Config:    config,
	}); err != nil {
		h.t.Fatalf("CreateRun: %v", err)
	}
}

func (h *evalHarness) startRun(runID string, opts eval.StartOptions) {
	h.t.Helper()
	if _, err := h.scheduler.StartRun(h.ctx, eval.RunScope{
		UserID: evalUser, WorkspaceID: evalWorkspace,
	}, runID, opts); err != nil {
		h.t.Fatalf("StartRun: %v", err)
	}
}

func (h *evalHarness) startRunPersonal(runID string, opts eval.StartOptions) {
	h.t.Helper()
	if _, err := h.scheduler.StartRun(h.ctx, eval.RunScope{UserID: evalUser}, runID, opts); err != nil {
		h.t.Fatalf("StartRun: %v", err)
	}
}

func (h *evalHarness) waitIdle() {
	h.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var activeJobs, activeRuns int
		if err := pgtest.DB.QueryRowContext(h.ctx, `
			SELECT COUNT(*) FROM river_job
			WHERE state NOT IN ('completed', 'cancelled', 'discarded')`).Scan(&activeJobs); err != nil {
			h.t.Fatalf("count river_job: %v", err)
		}
		if err := pgtest.DB.QueryRowContext(h.ctx, `
			SELECT COUNT(*) FROM workflow_runs
			WHERE status IN ('queued', 'running', 'retryable')`).Scan(&activeRuns); err != nil {
			h.t.Fatalf("count workflow_runs: %v", err)
		}
		if activeJobs == 0 && activeRuns == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	h.t.Fatalf("eval workflow did not become idle within 30s")
}

func (h *evalHarness) getRun(runID string) *store.AgentEvalRunRecord {
	h.t.Helper()
	run, err := h.store.GetRun(h.ctx, runID)
	if err != nil {
		h.t.Fatalf("GetRun: %v", err)
	}
	return run
}

func (h *evalHarness) getRunTopic(runID, topicID string) *store.AgentEvalRunTopicRecord {
	h.t.Helper()
	topic, err := h.store.GetRunTopic(h.ctx, runID, topicID)
	if err != nil {
		h.t.Fatalf("GetRunTopic: %v", err)
	}
	return topic
}

func (h *evalHarness) listRunTopics(runID string) []*store.AgentEvalRunTopicRecord {
	h.t.Helper()
	items, _, err := h.store.ListRunTopics(h.ctx, store.ListAgentEvalRunTopicsParams{
		RunID: &runID, Limit: 100,
	})
	if err != nil {
		h.t.Fatalf("ListRunTopics: %v", err)
	}
	return items
}

func (h *evalHarness) listMemories(runID string) []*store.AgentEvalMemoryRecord {
	h.t.Helper()
	items, _, err := h.store.ListMemories(h.ctx, store.ListAgentEvalMemoriesParams{
		RunID: &runID, IncludeRemoved: true, Limit: 100,
	})
	if err != nil {
		h.t.Fatalf("ListMemories: %v", err)
	}
	return items
}

type recordingExecutor struct {
	mu      sync.Mutex
	calls   []eval.CaseExecutionRequest
	handler func(context.Context, eval.CaseExecutionRequest) (eval.CaseExecutionResult, error)
	onCase  func(eval.CaseExecutionRequest)
}

func (e *recordingExecutor) ExecuteCase(
	ctx context.Context,
	request eval.CaseExecutionRequest,
) (eval.CaseExecutionResult, error) {
	e.mu.Lock()
	e.calls = append(e.calls, request)
	e.mu.Unlock()
	if e.onCase != nil {
		e.onCase(request)
	}
	if e.handler != nil {
		return e.handler(ctx, request)
	}
	return defaultCaseResult(request)
}

func (e *recordingExecutor) CallCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.calls)
}

func (e *recordingExecutor) Calls() []eval.CaseExecutionRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]eval.CaseExecutionRequest(nil), e.calls...)
}

func defaultCaseResult(request eval.CaseExecutionRequest) (eval.CaseExecutionResult, error) {
	base := eval.CaseExecutionResult{
		Usage: model.Usage{
			LLMCalls: 1, ToolCalls: 1,
			PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150,
			CostMicroUSD: 12_345,
		},
		Steps: 2, ToolCalls: 1, LLMCalls: 1, DurationMs: 120, Status: "completed",
	}
	switch request.Input {
	case "correct":
		base.Content = request.Expected
		base.Memories = []eval.MemoryDraft{{
			Layer:   "preference",
			Summary: "prefers concise answers",
			Payload: map[string]any{"withPreference": map[string]any{"directives": "be concise"}},
		}}
	case "flaky":
		if request.Attempt == 1 {
			base.Content = "wrong on first attempt"
		} else {
			base.Content = request.Expected
		}
	case "wrong":
		base.Content = "totally wrong answer"
	case "error":
		return eval.CaseExecutionResult{}, errors.New("model provider failed")
	case "timeout":
		return eval.CaseExecutionResult{}, context.DeadlineExceeded
	case "empty":
		base.Content = ""
	default:
		base.Content = request.Input
	}
	return base, nil
}
