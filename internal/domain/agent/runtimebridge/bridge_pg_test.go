package runtimebridge_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/eval"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/executor"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

const (
	bridgeUser      = "bridge-user"
	bridgeOther     = "bridge-other"
	bridgeWorkspace = "bridge-ws"
)

func execSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := pgtest.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func resetBridgeTables(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE topics, chat_groups_agents, chat_groups, agents,
		workspace_members, workspaces, users CASCADE`)
	execSQL(t, `
		INSERT INTO users (id, username, full_name, avatar)
		VALUES ($1, 'bridge-user', 'Bridge User', 'https://avatar/bridge-user'),
		       ($2, 'bridge-other', 'Bridge Other', 'https://avatar/bridge-other')`,
		bridgeUser, bridgeOther)
	execSQL(t, `
		INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ($1, 'bridge-ws', 'Bridge Workspace', $2)`, bridgeWorkspace, bridgeUser)
	execSQL(t, `
		INSERT INTO workspace_members (workspace_id, user_id, role)
		VALUES ($1, $2, 'member')`, bridgeWorkspace, bridgeUser)
}

func seedAgent(t *testing.T, id, userID string, workspaceID *string, visibility, modelName, provider string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual, title, model, provider)
		VALUES ($1, $2, $3, $4, $1::text, false, $1::text, $5, $6)`,
		id, userID, workspaceID, visibility, modelName, provider)
}

func seedGroup(t *testing.T, id, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO chat_groups (id, title, user_id, workspace_id, visibility)
		VALUES ($1, $1, $2, $3, 'public')`, id, userID, workspaceID)
}

func seedGroupMember(t *testing.T, groupID, agentID, userID string, workspaceID *string, enabled bool) {
	t.Helper()
	execSQL(t, `
		INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, enabled, workspace_id)
		VALUES ($1, $2, $3, $4, $5)`, groupID, agentID, userID, enabled, workspaceID)
}

type fakeInvoker struct {
	mu           sync.Mutex
	starts       []runtimebridge.InvokeRequest
	invokes      []runtimebridge.InvokeRequest
	startErr     error
	invokeErr    error
	invokeResult runtimebridge.InvokeResult
}

func (f *fakeInvoker) Start(
	_ context.Context,
	request runtimebridge.InvokeRequest,
) (runtimebridge.InvokeReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, request)
	if f.startErr != nil {
		return runtimebridge.InvokeReceipt{}, f.startErr
	}
	return runtimebridge.InvokeReceipt{
		OperationID: request.OperationID, TopicID: request.TopicID, Status: "running",
	}, nil
}

func (f *fakeInvoker) Invoke(
	_ context.Context,
	request runtimebridge.InvokeRequest,
) (runtimebridge.InvokeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invokes = append(f.invokes, request)
	if f.invokeErr != nil {
		return runtimebridge.InvokeResult{}, f.invokeErr
	}
	result := f.invokeResult
	if result.OperationID == "" {
		result.OperationID = request.OperationID
	}
	if result.TopicID == "" {
		result.TopicID = request.TopicID
	}
	return result, nil
}

func (f *fakeInvoker) counts() (starts, invokes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts), len(f.invokes)
}

func TestCallAgentSuccessPermissionsAndFailClosed(t *testing.T) {
	resetBridgeTables(t)
	seedAgent(t, "agent_1", bridgeUser, nil, "private", "gpt-4o", "openai")
	seedAgent(t, "agent_hidden", bridgeOther, nil, "private", "gpt-4o", "openai")
	invoker := &fakeInvoker{invokeResult: runtimebridge.InvokeResult{Status: "completed"}}
	dispatcher, err := runtimebridge.NewDispatcher(pgtest.DB, invoker)
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	ctx := context.Background()

	result, err := dispatcher.CallAgent(ctx, tools.Scope{UserID: bridgeUser}, tools.CallAgentInput{
		AgentID: "agent_1", Instruction: "summarize the report",
	})
	if err != nil {
		t.Fatalf("CallAgent: %v", err)
	}
	if result.AgentID != "agent_1" || result.Mode != "sync" || result.TaskID == "" {
		t.Fatalf("CallAgent result = %+v", result)
	}
	if starts, invokes := invoker.counts(); starts != 0 || invokes != 1 {
		t.Fatalf("sync invoker counts starts=%d invokes=%d", starts, invokes)
	}
	request := invoker.invokes[0]
	if request.Model != "gpt-4o" || request.Provider != "openai" ||
		request.UserID != bridgeUser || request.AgentID != "agent_1" {
		t.Fatalf("invoke request = %+v", request)
	}
	var topicCount int
	if err := pgtest.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM topics WHERE id = $1 AND agent_id = 'agent_1' AND user_id = $2`,
		request.TopicID, bridgeUser).Scan(&topicCount); err != nil || topicCount != 1 {
		t.Fatalf("call agent topic count=%d err=%v", topicCount, err)
	}

	background, err := dispatcher.CallAgent(ctx, tools.Scope{UserID: bridgeUser}, tools.CallAgentInput{
		AgentID: "agent_1", Instruction: "run in background", RunInBackground: true,
	})
	if err != nil || background.Mode != "background" || background.TaskID == "" {
		t.Fatalf("background CallAgent = %+v err=%v", background, err)
	}
	if starts, _ := invoker.counts(); starts != 1 {
		t.Fatalf("background invoker starts = %d, want 1", starts)
	}

	// Cross-user and unknown agents are denied without touching the runtime.
	if _, err := dispatcher.CallAgent(ctx, tools.Scope{UserID: bridgeUser}, tools.CallAgentInput{
		AgentID: "agent_hidden", Instruction: "read secrets",
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("hidden agent err = %v, want permission denied", err)
	}
	if _, err := dispatcher.CallAgent(ctx, tools.Scope{UserID: bridgeOther}, tools.CallAgentInput{
		AgentID: "agent_1", Instruction: "read secrets",
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("cross-user agent err = %v, want permission denied", err)
	}
	if _, err := dispatcher.CallAgent(ctx, tools.Scope{UserID: bridgeUser}, tools.CallAgentInput{
		AgentID: "agent_1", Instruction: "  ",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("blank instruction err = %v, want invalid input", err)
	}
	if _, err := runtimebridge.NewDispatcher(pgtest.DB, nil); err == nil {
		t.Fatalf("NewDispatcher with nil invoker succeeded")
	}
}

func TestGroupDispatchSuccessAndPermissions(t *testing.T) {
	resetBridgeTables(t)
	seedAgent(t, "agent_a", bridgeUser, nil, "private", "m", "p")
	seedAgent(t, "agent_b", bridgeUser, nil, "private", "m", "p")
	seedAgent(t, "agent_disabled", bridgeUser, nil, "private", "m", "p")
	seedGroup(t, "group_1", bridgeUser, nil)
	seedGroupMember(t, "group_1", "agent_a", bridgeUser, nil, true)
	seedGroupMember(t, "group_1", "agent_b", bridgeUser, nil, true)
	seedGroupMember(t, "group_1", "agent_disabled", bridgeUser, nil, false)
	invoker := &fakeInvoker{}
	dispatcher, err := runtimebridge.NewDispatcher(pgtest.DB, invoker)
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	ctx := context.Background()
	scope := tools.Scope{UserID: bridgeUser, GroupID: "group_1", OperationID: "op_parent"}

	receipt, err := dispatcher.Speak(ctx, scope, tools.GroupSpeakInput{
		AgentID: "agent_a", Instruction: "report progress",
	})
	if err != nil || receipt.AgentID != "agent_a" || receipt.TaskID == "" || !receipt.Deferred {
		t.Fatalf("Speak = %+v err=%v", receipt, err)
	}
	broadcast, err := dispatcher.Broadcast(ctx, scope, tools.GroupBroadcastInput{
		AgentIDs: []string{"agent_a", "agent_b", "agent_a"}, Instruction: "stand up",
	})
	if err != nil || len(broadcast.AgentIDs) != 2 || broadcast.TaskID == "" {
		t.Fatalf("Broadcast = %+v err=%v", broadcast, err)
	}
	task, err := dispatcher.ExecuteAgentTask(ctx, scope, tools.GroupExecuteTaskInput{
		AgentID: "agent_a", Title: "task one", Instruction: "do task one", Timeout: 5000,
	})
	if err != nil || task.TaskID == "" || task.AgentID != "agent_a" {
		t.Fatalf("ExecuteAgentTask = %+v err=%v", task, err)
	}
	tasks, err := dispatcher.ExecuteAgentTasks(ctx, scope, tools.GroupExecuteTasksInput{
		Tasks: []tools.GroupExecuteTaskInput{
			{AgentID: "agent_a", Title: "ta", Instruction: "ia"},
			{AgentID: "agent_b", Title: "tb", Instruction: "ib"},
		},
	})
	if err != nil || len(tasks.AgentIDs) != 2 || tasks.TaskID == "" {
		t.Fatalf("ExecuteAgentTasks = %+v err=%v", tasks, err)
	}
	starts, invokes := invoker.counts()
	if starts != 6 || invokes != 0 {
		t.Fatalf("group invoker counts starts=%d invokes=%d, want 6/0", starts, invokes)
	}
	for _, request := range invoker.starts {
		if request.Metadata["groupId"] != "group_1" {
			t.Fatalf("group request metadata = %+v", request.Metadata)
		}
	}
	// Operation topics carry the group id.
	var groupTopics int
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM topics WHERE group_id = 'group_1' AND user_id = $1`,
		bridgeUser).Scan(&groupTopics); err != nil || groupTopics != 6 {
		t.Fatalf("group topic count = %d err=%v", groupTopics, err)
	}

	// Permissions: non-member, disabled member, missing group and missing group scope.
	if _, err := dispatcher.Speak(ctx, scope, tools.GroupSpeakInput{
		AgentID: "agent_missing", Instruction: "x",
	}); err == nil {
		t.Fatalf("non-member Speak succeeded")
	} else if !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("non-member Speak err = %v, want not found", err)
	}
	if _, err := dispatcher.Speak(ctx, scope, tools.GroupSpeakInput{
		AgentID: "agent_disabled", Instruction: "x",
	}); !errors.Is(err, tools.ErrFailedPrecondition) {
		t.Fatalf("disabled member Speak err = %v", err)
	}
	if _, err := dispatcher.Speak(ctx, tools.Scope{UserID: bridgeUser, GroupID: "missing_group"},
		tools.GroupSpeakInput{AgentID: "agent_a"}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("missing group Speak err = %v", err)
	}
	if _, err := dispatcher.Speak(ctx, tools.Scope{UserID: bridgeUser},
		tools.GroupSpeakInput{AgentID: "agent_a"}); !errors.Is(err, tools.ErrFailedPrecondition) {
		t.Fatalf("missing group scope err = %v", err)
	}
	if _, err := dispatcher.ExecuteAgentTask(ctx, scope, tools.GroupExecuteTaskInput{
		AgentID: "agent_a", Instruction: "no title",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("blank title err = %v", err)
	}

	// Invoker failures propagate instead of reporting success.
	invoker.startErr = errors.New("runtime unavailable")
	if _, err := dispatcher.Speak(ctx, scope, tools.GroupSpeakInput{AgentID: "agent_a"}); err == nil {
		t.Fatalf("Speak with failing invoker succeeded")
	}
}

func TestEvalCaseExecutorMapsRuntimeResult(t *testing.T) {
	resetBridgeTables(t)
	invoker := &fakeInvoker{invokeResult: runtimebridge.InvokeResult{
		Status:  "completed",
		Content: "the answer is 42",
		Usage: model.Usage{
			PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150,
			LLMCalls: 1, ToolCalls: 2, CostMicroUSD: 9000,
		},
		Steps: 3, DurationMs: 250,
	}}
	exec, err := runtimebridge.NewEvalCaseExecutor(invoker)
	if err != nil {
		t.Fatalf("NewEvalCaseExecutor: %v", err)
	}
	request := eval.CaseExecutionRequest{
		Scope:       eval.RunScope{UserID: bridgeUser, WorkspaceID: bridgeWorkspace},
		RunID:       "run_1",
		TestCaseID:  "case_1",
		Attempt:     2,
		TopicID:     "tpc_eval_x",
		AgentID:     "agent_1",
		Instruction: "what is 6*7?",
		Model:       "m",
		Provider:    "p",
		MaxSteps:    8,
		Timeout:     30 * time.Second,
		Environment: map[string]any{"envPrompt": "be concise"},
	}
	result, err := exec.ExecuteCase(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteCase: %v", err)
	}
	if result.Content != "the answer is 42" || result.Status != "completed" ||
		result.Steps != 3 || result.DurationMs != 250 ||
		result.Usage.PromptTokens != 100 || result.ToolCalls != 2 || result.LLMCalls != 1 {
		t.Fatalf("ExecuteCase result = %+v", result)
	}
	if len(invoker.invokes) != 1 {
		t.Fatalf("invoker invokes = %d", len(invoker.invokes))
	}
	invokeRequest := invoker.invokes[0]
	if len(invokeRequest.OperationID) <= len("op_eval_") || invokeRequest.OperationID[:8] != "op_eval_" {
		t.Fatalf("operation id = %q", invokeRequest.OperationID)
	}
	if invokeRequest.Metadata["evalRunId"] != "run_1" ||
		invokeRequest.Metadata["evalEnvironmentPrompt"] != "be concise" {
		t.Fatalf("eval metadata = %+v", invokeRequest.Metadata)
	}

	// Runtime failures map to a failed case outcome, not a transport error.
	invoker.invokeErr = errors.New("upstream down")
	failed, err := exec.ExecuteCase(context.Background(), request)
	if err != nil || failed.Status != "error" || failed.Error != "upstream down" {
		t.Fatalf("failed ExecuteCase = %+v err=%v", failed, err)
	}
}

type fakeOperationSource struct {
	mu         sync.Mutex
	startInput executor.StartOperationInput
	states     []runtime.AgentState
	loads      int
}

func (f *fakeOperationSource) StartOperation(
	_ context.Context,
	input executor.StartOperationInput,
) (runtime.AgentState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startInput = input
	return runtime.AgentState{
		OperationID: input.OperationID,
		TopicID:     input.TopicID,
		Status:      runtime.StatusRunning,
	}, nil
}

func (f *fakeOperationSource) LoadState(
	_ context.Context,
	operationID string,
) (runtime.AgentState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	index := f.loads
	f.loads++
	if index >= len(f.states) {
		index = len(f.states) - 1
	}
	if index < 0 {
		return runtime.AgentState{OperationID: operationID, Status: runtime.StatusRunning}, nil
	}
	return f.states[index], nil
}

func TestStepExecutorInvokerStartsAndWaits(t *testing.T) {
	source := &fakeOperationSource{states: []runtime.AgentState{
		{OperationID: "op_9", Status: runtime.StatusRunning, StepCount: 1},
		{
			OperationID: "op_9", Status: runtime.StatusDone, StepCount: 3,
			Usage: model.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, LLMCalls: 1},
			Messages: []model.Message{
				{Role: model.RoleUser, Content: "question"},
				{Role: model.RoleAssistant, Content: "final answer"},
			},
		},
	}}
	invoker, err := runtimebridge.NewStepExecutorInvoker(source, time.Millisecond)
	if err != nil {
		t.Fatalf("NewStepExecutorInvoker: %v", err)
	}
	result, err := invoker.Invoke(context.Background(), runtimebridge.InvokeRequest{
		OperationID: "op_9",
		UserID:      bridgeUser,
		AgentID:     "agent_1",
		TopicID:     "tpc_1",
		Instruction: "question",
		Timeout:     time.Minute,
	})
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if result.Status != "completed" || result.Content != "final answer" ||
		result.Steps != 3 || result.Usage.TotalTokens != 15 {
		t.Fatalf("Invoke result = %+v", result)
	}
	if source.startInput.OperationID != "op_9" || source.startInput.UserMessage == nil ||
		source.startInput.UserMessage.Content != "question" ||
		source.startInput.TimeLimit == nil {
		t.Fatalf("StartOperation input = %+v", source.startInput)
	}

	// Missing user fails before touching the source.
	if _, err := invoker.Start(context.Background(), runtimebridge.InvokeRequest{
		OperationID: "op_missing_user",
	}); err == nil {
		t.Fatalf("Start without user succeeded")
	}

	// Waiting honors context deadlines.
	neverDone := &fakeOperationSource{states: []runtime.AgentState{
		{OperationID: "op_wait", Status: runtime.StatusRunning},
	}}
	waiting, err := runtimebridge.NewStepExecutorInvoker(neverDone, time.Millisecond)
	if err != nil {
		t.Fatalf("NewStepExecutorInvoker waiting: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	timeoutResult, err := waiting.Invoke(ctx, runtimebridge.InvokeRequest{
		OperationID: "op_wait", UserID: bridgeUser,
	})
	if !errors.Is(err, context.DeadlineExceeded) || timeoutResult.Status != "timeout" {
		t.Fatalf("waiting Invoke = %+v err=%v", timeoutResult, err)
	}
}
