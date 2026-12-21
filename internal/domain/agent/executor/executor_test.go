package executor_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/executor"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	agentstore "github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

type harness struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	env       *redistest.Env
	queue     *queue.Client
	exec      *executor.StepExecutor
	llm       *fakeLLM
	ctxb      *fakeContextBuilder
	subAgents *fakeSubAgents
	billing   *fakeBilling
	registry  *tools.Registry
	echo      *fakeTool
	approval  *fakeTool
	failing   *fakeTool
	streams   *agentstream.Store
	states    *agentstate.Store
}

func newHarness(t *testing.T, mutate ...func(*executor.Config)) *harness {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, pgtest.TestDSN)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `TRUNCATE TABLE
		operation_messages,
		operation_runtime_states,
		operation_leases,
		agent_intervention_resolutions,
		agent_interventions,
		agent_operations,
		river_job,
		river_notification
		RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate executor tables: %v", err)
	}
	for _, fixture := range []string{
		`INSERT INTO users (id, username, full_name, avatar) VALUES ('user_1', 'user_1', 'User One', 'https://avatar/u1') ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ('ws_1', 'ws_1', 'Workspace One', 'user_1') ON CONFLICT (id) DO NOTHING`,
		`INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual, title) VALUES ('agent_1', 'user_1', 'ws_1', 'public', 'agent-1', false, 'Agent One') ON CONFLICT (id) DO NOTHING`,
	} {
		if _, err := pool.Exec(ctx, fixture); err != nil {
			t.Fatalf("insert fixture: %v", err)
		}
	}
	env := redistest.NewEnv(t)
	q, err := queue.New(queue.Config{Pool: pool})
	if err != nil {
		t.Fatalf("queue.New: %v", err)
	}
	echo := newFakeEchoTool()
	approval := newFakeApprovalTool()
	failing := newFakeFailingTool()
	registry := newTestRegistry(t, echo, approval, failing)
	llm := &fakeLLM{}
	ctxb := &fakeContextBuilder{}
	sub := &fakeSubAgents{}
	billing := &fakeBilling{allowed: true}
	cfg := executor.Config{
		Pool:          pool,
		Queue:         q,
		Redis:         env.Manager,
		ToolRegistry:  registry,
		Clock:         env.Clock.Now,
		LeaseTTL:      time.Minute,
		HumanTimeout:  time.Hour,
		DeviceTimeout: 10 * time.Minute,
		WorkerID:      "worker-a",
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Transports: runtime.RuntimeTransports{
			LLM:       llm,
			Context:   ctxb,
			SubAgents: sub,
			Billing:   billing,
		},
	}
	for _, fn := range mutate {
		if fn != nil {
			fn(&cfg)
		}
	}
	exec, err := executor.New(cfg)
	if err != nil {
		t.Fatalf("executor.New: %v", err)
	}
	return &harness{
		t: t, ctx: ctx, pool: pool, env: env, queue: q, exec: exec,
		llm: llm, ctxb: ctxb, subAgents: sub, billing: billing,
		registry: registry, echo: echo, approval: approval, failing: failing,
		streams: agentstream.New(env.Manager, agentstream.WithClock(env.Clock.Now)),
		states:  agentstate.New(env.Manager, agentstate.WithClock(env.Clock.Now)),
	}
}

func (h *harness) takeStepJob() (executor.StepJobArgs, bool) {
	h.t.Helper()
	var id int64
	var raw []byte
	err := h.pool.QueryRow(h.ctx, `
		SELECT id, args FROM river_job
		WHERE kind = $1 AND state = 'available'
		ORDER BY id LIMIT 1`, executor.JobKindStep,
	).Scan(&id, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return executor.StepJobArgs{}, false
	}
	if err != nil {
		h.t.Fatalf("take step job: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `DELETE FROM river_job WHERE id = $1`, id); err != nil {
		h.t.Fatalf("delete step job: %v", err)
	}
	var args executor.StepJobArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		h.t.Fatalf("decode step job %d: %v raw=%s", id, err, raw)
	}
	return args, true
}

func (h *harness) takeTimeoutJob() (executor.TimeoutJobArgs, bool) {
	h.t.Helper()
	var id int64
	var raw []byte
	err := h.pool.QueryRow(h.ctx, `
		SELECT id, args FROM river_job
		WHERE kind = $1 AND state = 'scheduled'
		ORDER BY id LIMIT 1`, executor.JobKindTimeout,
	).Scan(&id, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return executor.TimeoutJobArgs{}, false
	}
	if err != nil {
		h.t.Fatalf("take timeout job: %v", err)
	}
	if _, err := h.pool.Exec(h.ctx, `DELETE FROM river_job WHERE id = $1`, id); err != nil {
		h.t.Fatalf("delete timeout job: %v", err)
	}
	var args executor.TimeoutJobArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		h.t.Fatalf("decode timeout job %d: %v", id, err)
	}
	return args, true
}

func (h *harness) countJobs(kind, state string) int {
	h.t.Helper()
	var count int
	if err := h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM river_job WHERE kind = $1 AND state = $2`, kind, state,
	).Scan(&count); err != nil {
		h.t.Fatalf("count jobs: %v", err)
	}
	return count
}

func (h *harness) processAllSteps() int {
	h.t.Helper()
	processed := 0
	for i := 0; i < 20; i++ {
		job, ok := h.takeStepJob()
		if !ok {
			break
		}
		if err := h.exec.ProcessStep(h.ctx, job); err != nil {
			h.t.Fatalf("ProcessStep %s: %v", job.Input.Kind, err)
		}
		processed++
	}
	return processed
}

type operationRow struct {
	Status           string
	CompletionReason *string
	StepCount        *int
	MaxSteps         *int
	ForceFinish      *bool
	Interruption     []byte
	Error            []byte
	TotalCost        *float64
	TotalInput       *int64
	TotalOutput      *int64
	TotalTokens      *int64
	LLMCalls         *int
	ToolCalls        *int
	Usage            []byte
	StartedAt        *time.Time
	CompletedAt      *time.Time
}

func (h *harness) operationRow(operationID string) operationRow {
	h.t.Helper()
	var row operationRow
	err := h.pool.QueryRow(h.ctx, `
		SELECT status, completion_reason, step_count, max_steps, force_finish,
		       interruption, error, total_cost::double precision,
		       total_input_tokens, total_output_tokens, total_tokens,
		       llm_calls, tool_calls, usage, started_at, completed_at
		FROM agent_operations WHERE id = $1`, operationID,
	).Scan(
		&row.Status, &row.CompletionReason, &row.StepCount, &row.MaxSteps,
		&row.ForceFinish, &row.Interruption, &row.Error, &row.TotalCost,
		&row.TotalInput, &row.TotalOutput, &row.TotalTokens, &row.LLMCalls,
		&row.ToolCalls, &row.Usage, &row.StartedAt, &row.CompletedAt,
	)
	if err != nil {
		h.t.Fatalf("operationRow %s: %v", operationID, err)
	}
	return row
}

func TestStepExecutorFlowAtomicEnqueueUsageAndStreamEnvelope(t *testing.T) {
	h := newHarness(t)
	call := 0
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		call++
		if err := onChunk(runtime.LLMChunk{Text: "chunk"}); err != nil {
			return runtime.LLMResponse{}, err
		}
		if call == 1 {
			return runtime.LLMResponse{
				Content: "calling tool",
				ToolCalls: []model.ToolCall{{
					ID: "call_1", Identifier: "test-tool", APIName: "echo", Arguments: `{"message":"hi"}`,
				}},
				Usage: model.Usage{
					LLMCalls: 1, PromptTokens: 10, CompletionTokens: 5,
					TotalTokens: 15, CostMicroUSD: 1000,
				},
			}, nil
		}
		return runtime.LLMResponse{
			Content: "done",
			Usage: model.Usage{
				LLMCalls: 1, PromptTokens: 20, CompletionTokens: 10,
				TotalTokens: 30, CostMicroUSD: 2000,
			},
		}, nil
	}

	state, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_flow", UserID: "user_1", WorkspaceID: "ws_1",
		AgentID: "agent_1", Model: "test-model", Provider: "test-provider", MaxSteps: 5,
		UserMessage: &model.Message{ID: "user_1", Role: model.RoleUser, Content: "hello"},
	})
	if err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	if state.Status != runtime.StatusIdle {
		t.Fatalf("initial state status = %s, want idle", state.Status)
	}
	if h.countJobs(executor.JobKindStep, "available") != 1 {
		t.Fatalf("init step job not enqueued atomically")
	}
	if cached, ok, err := h.states.LoadState(h.ctx, "op_flow"); err != nil || !ok || len(cached) == 0 {
		t.Fatalf("AgentStateManager cache missing after StartOperation: ok=%v err=%v", ok, err)
	}

	// init -> executes LLM #1 and atomically enqueues llm_result.
	job, ok := h.takeStepJob()
	if !ok || job.Input.Kind != runtime.StepInit {
		t.Fatalf("init job = %+v ok=%v", job, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, job); err != nil {
		t.Fatalf("ProcessStep init: %v", err)
	}
	next, ok := h.takeStepJob()
	if !ok || next.Input.Kind != runtime.StepLLMResult {
		t.Fatalf("next job after init = %+v ok=%v", next, ok)
	}
	var stateRowStatus string
	if err := h.pool.QueryRow(h.ctx,
		`SELECT status FROM operation_runtime_states WHERE operation_id = $1`, "op_flow",
	).Scan(&stateRowStatus); err != nil || stateRowStatus != "running" {
		t.Fatalf("state row after init = %q err=%v", stateRowStatus, err)
	}
	if err := h.exec.ProcessStep(h.ctx, next); err != nil {
		t.Fatalf("ProcessStep llm_result #1: %v", err)
	}
	toolJob, ok := h.takeStepJob()
	if !ok || toolJob.Input.Kind != runtime.StepToolsBatchResult {
		t.Fatalf("next job after tool LLM = %+v ok=%v", toolJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, toolJob); err != nil {
		t.Fatalf("ProcessStep tools_batch_result: %v", err)
	}
	finalLLMJob, ok := h.takeStepJob()
	if !ok || finalLLMJob.Input.Kind != runtime.StepLLMResult {
		t.Fatalf("next job after tools = %+v ok=%v", finalLLMJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, finalLLMJob); err != nil {
		t.Fatalf("ProcessStep llm_result #2: %v", err)
	}
	if _, ok := h.takeStepJob(); ok {
		t.Fatal("terminal operation unexpectedly enqueued another step")
	}
	if h.echo.callCount() != 1 {
		t.Fatalf("tool call count = %d, want 1", h.echo.callCount())
	}
	if h.llm.callCount() != 2 {
		t.Fatalf("llm call count = %d, want 2", h.llm.callCount())
	}

	row := h.operationRow("op_flow")
	if row.Status != "done" || row.CompletionReason == nil || *row.CompletionReason != "done" {
		t.Fatalf("operation row status=%s reason=%v", row.Status, row.CompletionReason)
	}
	if row.TotalTokens == nil || *row.TotalTokens != 45 ||
		row.TotalInput == nil || *row.TotalInput != 30 ||
		row.TotalOutput == nil || *row.TotalOutput != 15 ||
		row.LLMCalls == nil || *row.LLMCalls != 2 ||
		row.ToolCalls == nil || *row.ToolCalls != 1 ||
		row.TotalCost == nil || *row.TotalCost < 0.002999 || *row.TotalCost > 0.003001 {
		t.Fatalf("operation row totals = %+v", row)
	}
	if row.CompletedAt == nil || row.StartedAt == nil {
		t.Fatalf("operation timestamps missing: %+v", row)
	}
	var usage map[string]any
	if err := json.Unmarshal(row.Usage, &usage); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	if usage["costMicroUsd"].(float64) != 3000 || usage["totalTokens"].(float64) != 45 {
		t.Fatalf("usage json = %#v", usage)
	}

	finalState, err := h.exec.Store().LoadState(h.ctx, "op_flow")
	if err != nil || finalState.Status != runtime.StatusDone {
		t.Fatalf("final state = %+v err=%v", finalState, err)
	}
	var toolMessages int
	for _, message := range finalState.Messages {
		if message.Role == model.RoleTool && strings.Contains(message.Content, "echo:hi") {
			toolMessages++
		}
	}
	if toolMessages != 1 {
		t.Fatalf("final state tool messages = %d, want 1", toolMessages)
	}
	cached, ok, err := h.states.LoadState(h.ctx, "op_flow")
	if err != nil || !ok {
		t.Fatalf("Redis state cache = ok:%v err:%v", ok, err)
	}
	var cachedState runtime.AgentState
	if err := json.Unmarshal(cached, &cachedState); err != nil || cachedState.Status != runtime.StatusDone {
		t.Fatalf("cached state = %+v err=%v", cachedState, err)
	}
	meta, ok, err := h.states.LoadMetadata(h.ctx, "op_flow")
	if err != nil || !ok || meta["status"] != "done" {
		t.Fatalf("cached metadata = %#v ok=%v err=%v", meta, ok, err)
	}

	events, err := h.streams.Replay(h.ctx, "op_flow", 0, 0)
	if err != nil {
		t.Fatalf("stream Replay: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("stream events missing")
	}
	var previous uint64
	hasChunk := false
	hasDone := false
	for _, event := range events {
		if event.SeqID != previous+1 {
			t.Fatalf("non-monotonic seq: prev=%d got=%d", previous, event.SeqID)
		}
		previous = event.SeqID
		if event.Envelope == nil || event.Envelope.GetStreamId() != "op_flow" ||
			event.Envelope.GetSeqId() != event.SeqID || event.Envelope.GetEmittedAt() == nil {
			t.Fatalf("bad StreamEnvelope = %+v", event.Envelope)
		}
		if event.Type == "stream_chunk" {
			hasChunk = true
		}
		if event.Type == string(runtime.EventDone) {
			hasDone = true
		}
	}
	if !hasChunk || !hasDone {
		t.Fatalf("stream missing chunk/done: chunk=%v done=%v", hasChunk, hasDone)
	}
	replayAfter, err := h.streams.Replay(h.ctx, "op_flow", previous-1, 0)
	if err != nil || len(replayAfter) != 1 || replayAfter[0].SeqID != previous {
		t.Fatalf("replay after last-1 = %+v err=%v", replayAfter, err)
	}
	if len(h.billing.records) < 2 {
		t.Fatalf("billing usage records = %d, want >= 2", len(h.billing.records))
	}
}

func TestStepExecutorToolErrorMappedBackToStateMachine(t *testing.T) {
	h := newHarness(t)
	call := 0
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		call++
		if call == 1 {
			return runtime.LLMResponse{
				Content: "calling failing tool",
				ToolCalls: []model.ToolCall{{
					ID: "call_fail", Identifier: "failing-tool", APIName: "boom", Arguments: `{}`,
				}},
				Usage: model.Usage{LLMCalls: 1, TotalTokens: 1},
			}, nil
		}
		return runtime.LLMResponse{Content: "recovered", Usage: model.Usage{LLMCalls: 1, TotalTokens: 1}}, nil
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_tool_err", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "run"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	if processed := h.processAllSteps(); processed != 4 {
		t.Fatalf("processed steps = %d, want 4", processed)
	}
	state, err := h.exec.Store().LoadState(h.ctx, "op_tool_err")
	if err != nil || state.Status != runtime.StatusDone {
		t.Fatalf("state = %+v err=%v", state, err)
	}
	foundError := false
	for _, message := range state.Messages {
		if message.Role == model.RoleTool && message.ToolCallID == "call_fail" &&
			strings.Contains(message.Content, "permission_denied") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("tool error result was not mapped back into state messages: %+v", state.Messages)
	}
	row := h.operationRow("op_tool_err")
	if row.Status != "done" || row.ToolCalls == nil || *row.ToolCalls != 1 {
		t.Fatalf("operation row = %+v", row)
	}
}

func TestStepExecutorWaitingHumanApprovalResolveAndContinue(t *testing.T) {
	h := newHarness(t)
	call := 0
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		call++
		if call == 1 {
			return runtime.LLMResponse{
				Content: "need approval",
				ToolCalls: []model.ToolCall{{
					ID: "approve_1", Identifier: "approval-tool", APIName: "danger", Arguments: `{}`,
				}},
				Usage: model.Usage{LLMCalls: 1, PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
			}, nil
		}
		return runtime.LLMResponse{Content: "approved done", Usage: model.Usage{LLMCalls: 1, TotalTokens: 2}}, nil
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_human", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "danger"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	// init -> llm_result
	job, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, job); err != nil {
		t.Fatalf("ProcessStep init: %v", err)
	}
	llmJob, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, llmJob); err != nil {
		t.Fatalf("ProcessStep llm_result: %v", err)
	}
	state, err := h.exec.Store().LoadState(h.ctx, "op_human")
	if err != nil || state.Status != runtime.StatusWaitingForHuman || state.PendingApproval == nil {
		t.Fatalf("state after approval request = %+v err=%v", state, err)
	}
	row := h.operationRow("op_human")
	if row.Status != "waiting_for_human" {
		t.Fatalf("operation status = %s, want waiting_for_human", row.Status)
	}
	if h.countJobs(executor.JobKindTimeout, "scheduled") != 1 {
		t.Fatalf("timeout job not scheduled while waiting_for_human")
	}
	if _, ok := h.takeStepJob(); ok {
		t.Fatal("unexpected immediate step job while waiting_for_human")
	}
	meta, err := h.exec.Store().LoadRuntimeMeta(h.ctx, "op_human")
	if err != nil || meta.WaitKind != executor.WaitKindHuman || meta.WaitToken == "" || meta.TimeoutAt == nil {
		t.Fatalf("runtime meta = %+v err=%v", meta, err)
	}

	var interventionID, requestHash string
	var version int
	if err := h.pool.QueryRow(h.ctx, `
		SELECT id::text, request_revision_hash, version
		FROM agent_interventions WHERE operation_id = $1`, "op_human",
	).Scan(&interventionID, &requestHash, &version); err != nil {
		t.Fatalf("query intervention: %v", err)
	}
	var kind string
	if err := h.pool.QueryRow(h.ctx,
		`SELECT interaction_kind FROM agent_interventions WHERE id = $1::uuid`, interventionID,
	).Scan(&kind); err != nil || kind != "tool_approval" {
		t.Fatalf("intervention kind = %q err=%v", kind, err)
	}

	// Resolve via the real application service + hook.
	service := app.NewInterventionService(pgtest.DB,
		app.WithResourceClock(h.env.Clock.Now),
		app.WithInterventionResolvedHook(h.exec.HandleInterventionResolved),
	)
	items, resolution, idempotent, err := service.ResolveBatch(h.ctx, app.Actor{UserID: "user_1"}, agentstore.ResolveAgentInterventionBatchInput{
		OperationID:                   "op_human",
		BatchID:                       state.PendingApproval.BatchID,
		ResolutionRequestID:           "11111111-1111-1111-1111-111111111111",
		Scope:                         "single",
		SelectedInterventionIDs:       []string{interventionID},
		ExpectedItemCount:             1,
		ExpectedVersions:              map[string]int{interventionID: version},
		ExpectedRequestRevisionHashes: map[string]string{interventionID: requestHash},
		Action:                        map[string]any{"type": "approve"},
	})
	if err != nil || idempotent || len(items) != 1 || resolution == nil {
		t.Fatalf("ResolveBatch items=%d resolution=%v idem=%v err=%v", len(items), resolution, idempotent, err)
	}
	if items[0].Status != "resolved" {
		t.Fatalf("resolved intervention status = %s", items[0].Status)
	}
	humanJob, ok := h.takeStepJob()
	if !ok || humanJob.Input.Kind != runtime.StepHumanApproveResult {
		t.Fatalf("human approval job = %+v ok=%v", humanJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, humanJob); err != nil {
		t.Fatalf("ProcessStep human_approve_result: %v", err)
	}
	// approval -> executes CallToolsBatch -> tools_batch_result -> CallLLM -> llm_result -> done
	if processed := h.processAllSteps(); processed < 2 {
		t.Fatalf("continuation processed = %d, want >= 2", processed)
	}
	if h.approval.callCount() != 1 {
		t.Fatalf("approval tool calls = %d, want 1", h.approval.callCount())
	}
	finalState, err := h.exec.Store().LoadState(h.ctx, "op_human")
	if err != nil || finalState.Status != runtime.StatusDone {
		t.Fatalf("final state = %+v err=%v", finalState, err)
	}
	row = h.operationRow("op_human")
	if row.Status != "done" {
		t.Fatalf("final operation status = %s, want done", row.Status)
	}
}

func TestStepExecutorWaitingHumanTimeoutHarvest(t *testing.T) {
	h := newHarness(t)
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		return runtime.LLMResponse{
			Content: "need approval",
			ToolCalls: []model.ToolCall{{
				ID: "approve_timeout", Identifier: "approval-tool", APIName: "danger", Arguments: `{}`,
			}},
		}, nil
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_timeout", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "danger"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	job, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, job); err != nil {
		t.Fatalf("init: %v", err)
	}
	llmJob, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, llmJob); err != nil {
		t.Fatalf("llm_result: %v", err)
	}
	timeoutJob, ok := h.takeTimeoutJob()
	if !ok || timeoutJob.WaitKind != executor.WaitKindHuman {
		t.Fatalf("timeout job = %+v ok=%v", timeoutJob, ok)
	}
	// Not due yet: reaping does nothing.
	if count, err := h.exec.ReapExpiredWaits(h.ctx, h.env.Clock.Now()); err != nil || count != 0 {
		t.Fatalf("premature ReapExpiredWaits count=%d err=%v", count, err)
	}
	h.env.Clock.Advance(time.Hour + time.Second)
	count, err := h.exec.ReapExpiredWaits(h.ctx, h.env.Clock.Now())
	if err != nil || count != 1 {
		t.Fatalf("ReapExpiredWaits count=%d err=%v", count, err)
	}
	finalState, err := h.exec.Store().LoadState(h.ctx, "op_timeout")
	if err != nil || finalState.Status != runtime.StatusError || finalState.Error == nil ||
		finalState.Error.Code != "timeout" {
		t.Fatalf("timed out state = %+v err=%v", finalState, err)
	}
	row := h.operationRow("op_timeout")
	if row.Status != "error" || row.Error == nil || !strings.Contains(string(row.Error), "timeout") {
		t.Fatalf("timed out operation = %+v error=%s", row, row.Error)
	}
	var interventionStatus string
	if err := h.pool.QueryRow(h.ctx,
		`SELECT status FROM agent_interventions WHERE operation_id = $1`, "op_timeout",
	).Scan(&interventionStatus); err != nil || interventionStatus != "timed_out" {
		t.Fatalf("intervention status = %q err=%v", interventionStatus, err)
	}
	// The scheduled job arriving later is fenced by wait token / terminal state.
	if err := h.exec.ProcessTimeout(h.ctx, timeoutJob); err != nil {
		t.Fatalf("late ProcessTimeout: %v", err)
	}
}

func TestStepExecutorDeviceSuspendResumeAndTimeoutReaper(t *testing.T) {
	h := newHarness(t)
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		return runtime.LLMResponse{Content: "resumed done", Usage: model.Usage{LLMCalls: 1, TotalTokens: 3}}, nil
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_device", UserID: "user_1",
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	// Remove init job so we exercise suspend/resume deterministically.
	if _, ok := h.takeStepJob(); !ok {
		t.Fatal("missing init job")
	}
	deadline := h.env.Clock.Now().Add(2 * time.Minute)
	state, err := h.exec.SuspendOperation(h.ctx, "op_device", executor.WaitKindDevice, "waiting device", deadline)
	if err != nil || state.Status != runtime.StatusWaitingForClient {
		t.Fatalf("SuspendOperation state=%+v err=%v", state, err)
	}
	row := h.operationRow("op_device")
	if row.Status != "waiting_for_client" {
		t.Fatalf("operation status = %s, want waiting_for_client", row.Status)
	}
	if h.countJobs(executor.JobKindTimeout, "scheduled") != 1 {
		t.Fatal("device timeout job not scheduled")
	}
	if _, err := h.exec.ResumeOperation(h.ctx, "op_device", runtime.ResumeSignal{Reason: "device_ready"}); err != nil {
		t.Fatalf("ResumeOperation: %v", err)
	}
	resumeJob, ok := h.takeStepJob()
	if !ok || resumeJob.Input.Kind != runtime.StepResume {
		t.Fatalf("resume job = %+v ok=%v", resumeJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, resumeJob); err != nil {
		t.Fatalf("ProcessStep resume: %v", err)
	}
	// resume -> llm_result -> done
	h.processAllSteps()
	finalState, err := h.exec.Store().LoadState(h.ctx, "op_device")
	if err != nil || finalState.Status != runtime.StatusDone {
		t.Fatalf("resumed final state = %+v err=%v", finalState, err)
	}

	// Second operation: device suspension reaped by timeout.
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_device_timeout", UserID: "user_1",
	}); err != nil {
		t.Fatalf("StartOperation 2: %v", err)
	}
	_, _ = h.takeStepJob()
	if _, err := h.exec.SuspendOperation(
		h.ctx, "op_device_timeout", executor.WaitKindDevice, "waiting device",
		h.env.Clock.Now().Add(30*time.Second),
	); err != nil {
		t.Fatalf("SuspendOperation 2: %v", err)
	}
	h.env.Clock.Advance(time.Minute)
	processed, err := h.exec.ReapExpiredWaits(h.ctx, h.env.Clock.Now())
	if err != nil || processed != 1 {
		t.Fatalf("ReapExpiredWaits device processed=%d err=%v", processed, err)
	}
	timedOut, err := h.exec.Store().LoadState(h.ctx, "op_device_timeout")
	if err != nil || timedOut.Status != runtime.StatusError {
		t.Fatalf("device timeout state = %+v err=%v", timedOut, err)
	}
}

func TestStepExecutorAbortCancelsUpstreamAndPersistsInterrupted(t *testing.T) {
	h := newHarness(t)
	started := make(chan struct{})
	var once sync.Once
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return runtime.LLMResponse{}, ctx.Err()
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_abort", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "long run"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	job, ok := h.takeStepJob()
	if !ok {
		t.Fatal("init job missing")
	}
	done := make(chan error, 1)
	go func() {
		done <- h.exec.ProcessStep(h.ctx, job)
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("LLM call did not start")
	}
	canResume := true
	abortedState, err := h.exec.AbortOperation(h.ctx, "op_abort", runtime.CancelSignal{
		Reason: "user_stop", CanResume: &canResume, Metadata: map[string]any{"by": "test"},
	})
	if err != nil {
		t.Fatalf("AbortOperation: %v", err)
	}
	if abortedState.Status != runtime.StatusInterrupted || abortedState.Interruption == nil ||
		abortedState.Interruption.Reason != "user_stop" {
		t.Fatalf("aborted state = %+v", abortedState)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ProcessStep after abort: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ProcessStep did not stop after abort")
	}
	if !h.llm.wasAborted() {
		t.Fatal("upstream LLM context was not canceled by abort Pub/Sub")
	}
	finalState, err := h.exec.Store().LoadState(h.ctx, "op_abort")
	if err != nil || finalState.Status != runtime.StatusInterrupted {
		t.Fatalf("final state = %+v err=%v", finalState, err)
	}
	row := h.operationRow("op_abort")
	if row.Status != "interrupted" || row.CompletionReason == nil || *row.CompletionReason != "interrupted" {
		t.Fatalf("aborted operation row = %+v", row)
	}
	if !strings.Contains(string(row.Interruption), "user_stop") {
		t.Fatalf("operation interruption = %s", row.Interruption)
	}
	events, err := h.streams.Replay(h.ctx, "op_abort", 0, 0)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	hasInterrupted := false
	for _, event := range events {
		if event.Type == string(runtime.EventInterrupted) {
			hasInterrupted = true
		}
	}
	if !hasInterrupted {
		t.Fatal("stream missing interrupted event after abort")
	}
}

func TestStepExecutorStateRecoveryFromRedisAndPG(t *testing.T) {
	h := newHarness(t)
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_recover", UserID: "user_1", WorkspaceID: "ws_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "hello"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	job, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, job); err != nil {
		t.Fatalf("handled with context: %v", err)
	}
	expected, err := h.exec.Store().LoadState(h.ctx, "op_recover")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	// Drop the Redis cache; reading PG must restore the cache.
	client := h.env.Manager.AgentRuntimeClient(h.ctx)
	if _, err := client.Del(h.ctx, agentstate.StateKey("op_recover")); err != nil {
		t.Fatalf("delete Redis state key: %v", err)
	}
	recovered, err := h.exec.Store().LoadState(h.ctx, "op_recover")
	if err != nil || recovered.StepCount != expected.StepCount ||
		recovered.Status != expected.Status || len(recovered.Messages) != len(expected.Messages) {
		t.Fatalf("recovered state = %+v err=%v", recovered, err)
	}
	if cached, ok, cacheErr := h.states.LoadState(h.ctx, "op_recover"); cacheErr != nil || !ok || len(cached) == 0 {
		t.Fatalf("LoadState did not repopulate Redis cache: ok=%v err=%v", ok, cacheErr)
	}
}

func TestStepExecutorAtomicCommitRollbackOnEnqueueFailure(t *testing.T) {
	h := newHarness(t)
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_atomic", UserID: "user_1",
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	// Remove init job to inspect rollback cleanly.
	_, _ = h.takeStepJob()
	before, err := h.exec.Store().LoadState(h.ctx, "op_atomic")
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	lease, err := h.exec.Store().AcquireLease(h.ctx, runtime.LeaseRequest{
		OperationID: "op_atomic", OwnerID: "worker-a", TTL: time.Minute, Now: h.env.Clock.Now(),
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	// Store variant without a queue client so the next-job insert fails.
	broken := executor.NewPGOperationStore(h.pool, nil, h.exec.Store().Leases(), h.states, h.env.Clock.Now, nil)
	next := before.Clone()
	next.Status = runtime.StatusRunning
	next.StepCount++
	nextInput := runtime.StepInput{Kind: runtime.StepLLMResult, LLM: &runtime.LLMResult{Content: "x"}}
	err = broken.CommitStep(h.ctx, executor.CommitStepInput{
		OperationID: "op_atomic", Lease: lease, PreviousStepCount: before.StepCount,
		State: next, NextJob: &executor.StepJobArgs{OperationID: "op_atomic", Input: nextInput},
	})
	if err == nil {
		t.Fatal("CommitStep with nil queue client should fail")
	}
	after, err := h.exec.Store().LoadState(h.ctx, "op_atomic")
	if err != nil || after.StepCount != before.StepCount || after.Status != before.Status {
		t.Fatalf("state changed after rollback: before=%+v after=%+v err=%v", before, after, err)
	}
	if h.countJobs(executor.JobKindStep, "available") != 0 {
		t.Fatal("river_job row survived rollback")
	}
	row := h.operationRow("op_atomic")
	if row.Status != "idle" {
		t.Fatalf("agent_operations changed after rollback: status=%s", row.Status)
	}
	if err := h.exec.Store().ReleaseLease(h.ctx, lease); err != nil {
		t.Fatalf("ReleaseLease: %v", err)
	}
}

func TestStepExecutorBillingDeniedMapsToErrorStep(t *testing.T) {
	h := newHarness(t)
	h.billing.denyMsg = "quota exhausted"
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_billing", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "hello"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	job, _ := h.takeStepJob()
	if err := h.exec.ProcessStep(h.ctx, job); err != nil {
		t.Fatalf("ProcessStep init: %v", err)
	}
	// The quota denial is enqueued as a StepError observation.
	errorJob, ok := h.takeStepJob()
	if !ok || errorJob.Input.Kind != runtime.StepError || errorJob.Input.Error == nil ||
		errorJob.Input.Error.Code != "cost_limit_exceeded" {
		t.Fatalf("error job = %+v ok=%v", errorJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, errorJob); err != nil {
		t.Fatalf("ProcessStep error: %v", err)
	}
	row := h.operationRow("op_billing")
	if row.Status != "error" || row.CompletionReason == nil || *row.CompletionReason != "error" {
		t.Fatalf("billing error operation row = %+v", row)
	}
}

var (
	_ = platformredis.Config{}
	_ = agentstore.AgentInterventionRecord{}
)

func TestStepExecutorRiverWorkerEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		return runtime.LLMResponse{
			Content: "river done",
			Usage:   model.Usage{LLMCalls: 1, PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6},
		}, nil
	}
	workers := queue.NewWorkers()
	if err := h.exec.RegisterWorkers(workers); err != nil {
		t.Fatalf("RegisterWorkers: %v", err)
	}
	runner, err := queue.New(queue.Config{
		Pool:                   h.pool,
		Workers:                workers,
		Queues:                 map[string]queue.QueueConfig{queue.QueueDefault: {MaxWorkers: 2}},
		LeaderElectionDisabled: true,
		FetchPollInterval:      10 * time.Millisecond,
		FetchCooldown:          10 * time.Millisecond,
		Logger:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("runner queue.New: %v", err)
	}
	runCtx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	if err := runner.Start(runCtx); err != nil {
		t.Fatalf("runner.Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = runner.Stop(stopCtx)
	})

	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_river", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "hello river"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var state runtime.AgentState
	for time.Now().Before(deadline) {
		loaded, err := h.exec.Store().LoadState(h.ctx, "op_river")
		if err == nil {
			state = loaded
			if loaded.Status == runtime.StatusDone {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if state.Status != runtime.StatusDone {
		t.Fatalf("river-driven state status = %s, want done (state=%+v)", state.Status, state)
	}
	row := h.operationRow("op_river")
	if row.Status != "done" || row.TotalTokens == nil || *row.TotalTokens != 6 {
		t.Fatalf("river-driven operation row = %+v", row)
	}
}

func TestStepExecutorWaitingPromptResolveAndContinue(t *testing.T) {
	h := newHarness(t)
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		return runtime.LLMResponse{Content: "prompt done", Usage: model.Usage{LLMCalls: 1, TotalTokens: 2}}, nil
	}
	initial, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_prompt", UserID: "user_1",
	})
	if err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	_, _ = h.takeStepJob()
	running := initial.Clone()
	running.Status = runtime.StatusRunning
	running.StepCount = 1
	if err := h.exec.Store().SaveState(h.ctx, running, initial.StepCount); err != nil {
		t.Fatalf("SaveState running: %v", err)
	}
	if _, err := h.exec.Store().EnqueueStep(h.ctx, executor.StepJobArgs{
		OperationID: "op_prompt",
		Input: runtime.StepInput{
			Kind:          runtime.StepPromptRequest,
			PromptRequest: &runtime.HumanPromptRequest{Prompt: "What is your name?"},
		},
	}, false); err != nil {
		t.Fatalf("EnqueueStep prompt: %v", err)
	}
	promptJob, ok := h.takeStepJob()
	if !ok || promptJob.Input.Kind != runtime.StepPromptRequest {
		t.Fatalf("prompt job = %+v ok=%v", promptJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, promptJob); err != nil {
		t.Fatalf("ProcessStep prompt: %v", err)
	}
	state, err := h.exec.Store().LoadState(h.ctx, "op_prompt")
	if err != nil || state.Status != runtime.StatusWaitingForHuman || state.PendingPrompt == nil {
		t.Fatalf("state after prompt = %+v err=%v", state, err)
	}
	var id, hash, batchID string
	var version int
	if err := h.pool.QueryRow(h.ctx, `
		SELECT id::text, request_revision_hash, version, batch_id
		FROM agent_interventions WHERE operation_id = $1`, "op_prompt",
	).Scan(&id, &hash, &version, &batchID); err != nil {
		t.Fatalf("query prompt intervention: %v", err)
	}
	service := app.NewInterventionService(pgtest.DB,
		app.WithResourceClock(h.env.Clock.Now),
		app.WithInterventionResolvedHook(h.exec.HandleInterventionResolved),
	)
	_, _, _, err = service.ResolveBatch(h.ctx, app.Actor{UserID: "user_1"}, agentstore.ResolveAgentInterventionBatchInput{
		OperationID:                   "op_prompt",
		BatchID:                       batchID,
		ResolutionRequestID:           "22222222-2222-2222-2222-222222222222",
		Scope:                         "single",
		SelectedInterventionIDs:       []string{id},
		ExpectedItemCount:             1,
		ExpectedVersions:              map[string]int{id: version},
		ExpectedRequestRevisionHashes: map[string]string{id: hash},
		Action:                        map[string]any{"type": "submit_answers", "answer": "Alice"},
	})
	if err != nil {
		t.Fatalf("ResolveBatch prompt: %v", err)
	}
	humanJob, ok := h.takeStepJob()
	if !ok || humanJob.Input.Kind != runtime.StepHumanPromptResult {
		t.Fatalf("human prompt job = %+v ok=%v", humanJob, ok)
	}
	if err := h.exec.ProcessStep(h.ctx, humanJob); err != nil {
		t.Fatalf("ProcessStep human prompt: %v", err)
	}
	h.processAllSteps()
	finalState, err := h.exec.Store().LoadState(h.ctx, "op_prompt")
	if err != nil || finalState.Status != runtime.StatusDone {
		t.Fatalf("prompt final state = %+v err=%v", finalState, err)
	}
	foundAnswer := false
	for _, message := range finalState.Messages {
		if message.Role == model.RoleUser && strings.Contains(message.Content, "Alice") {
			foundAnswer = true
		}
	}
	if !foundAnswer {
		t.Fatalf("human prompt answer not injected into messages: %+v", finalState.Messages)
	}
}

func TestStepExecutorSubAgentUsageRollup(t *testing.T) {
	h := newHarness(t)
	call := 0
	h.llm.callFn = func(ctx context.Context, req runtime.LLMRequest, onChunk func(runtime.LLMChunk) error) (runtime.LLMResponse, error) {
		call++
		if call == 1 {
			return runtime.LLMResponse{
				Content: "delegating",
				SubAgentTasks: []model.SubAgentTask{{
					ID: "task_1", TargetAgentID: "agent_1", Instruction: "help",
				}},
				Usage: model.Usage{LLMCalls: 1, PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3},
			}, nil
		}
		return runtime.LLMResponse{
			Content: "all done",
			Usage:   model.Usage{LLMCalls: 1, PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
		}, nil
	}
	h.subAgents.dispatchFn = func(ctx context.Context, request runtime.SubAgentDispatchRequest) (runtime.SubAgentsResult, error) {
		return runtime.SubAgentsResult{
			ParentMessageID: request.ParentMessageID,
			Results: []runtime.SubAgentExecutionResult{{
				TaskID: "task_1", Status: "completed", Result: "sub result",
				Usage: model.Usage{
					SubAgentCalls: 1, LLMCalls: 1, PromptTokens: 5, CompletionTokens: 2,
					TotalTokens: 7, CostMicroUSD: 500,
				},
			}},
		}, nil
	}
	if _, err := h.exec.StartOperation(h.ctx, executor.StartOperationInput{
		OperationID: "op_subagent", UserID: "user_1",
		UserMessage: &model.Message{ID: "u1", Role: model.RoleUser, Content: "delegate"},
	}); err != nil {
		t.Fatalf("StartOperation: %v", err)
	}
	if processed := h.processAllSteps(); processed != 4 {
		t.Fatalf("processed steps = %d, want 4", processed)
	}
	row := h.operationRow("op_subagent")
	if row.Status != "done" || row.TotalTokens == nil || *row.TotalTokens != 12 ||
		row.TotalCost == nil || *row.TotalCost < 0.000499 || *row.TotalCost > 0.000501 {
		t.Fatalf("sub-agent rollup operation row = %+v", row)
	}
	var usage map[string]any
	if err := json.Unmarshal(row.Usage, &usage); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	if usage["subAgentCalls"].(float64) != 1 || usage["costMicroUsd"].(float64) != 500 {
		t.Fatalf("usage json = %#v", usage)
	}
	state, err := h.exec.Store().LoadState(h.ctx, "op_subagent")
	if err != nil || state.Status != runtime.StatusDone || state.Usage.SubAgentCalls != 1 ||
		state.Usage.TotalTokens != 12 {
		t.Fatalf("sub-agent state = %+v err=%v", state, err)
	}
}
