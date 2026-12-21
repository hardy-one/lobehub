package executor_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/executor"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
)

func TestToolDispatcherMapsErrorsAndCancellation(t *testing.T) {
	echo := newFakeEchoTool()
	approval := newFakeApprovalTool()
	failing := newFakeFailingTool()
	registry := newTestRegistry(t, echo, approval, failing)
	dispatcher := executor.NewRegistryToolDispatcher(registry)
	state := runtime.AgentState{OperationID: "op_dispatch", UserID: "user_1", Status: runtime.StatusRunning}
	batch, err := dispatcher.DispatchBatch(context.Background(), runtime.ToolDispatchRequest{
		OperationID: "op_dispatch",
		State:       state,
		Calls: []model.ToolCall{
			{ID: "c_unknown", Identifier: "missing-tool", APIName: "run", Arguments: `{}`},
			{ID: "c_invalid", Identifier: "test-tool", APIName: "echo", Arguments: `{not-json`},
			{ID: "c_denied", Identifier: "failing-tool", APIName: "boom", Arguments: `{}`},
			{ID: "c_approval", Identifier: "approval-tool", APIName: "danger", Arguments: `{}`},
			{ID: "c_ok", Identifier: "test-tool", APIName: "echo", Arguments: `{"message":"hello"}`},
		},
	})
	if err != nil {
		t.Fatalf("DispatchBatch returned fatal error for tool failures: %v", err)
	}
	if len(batch.Results) != 5 {
		t.Fatalf("results = %d, want 5", len(batch.Results))
	}
	if batch.Results[0].Success || !strings.Contains(batch.Results[0].Error, "unknown_tool") {
		t.Fatalf("unknown tool result = %+v", batch.Results[0])
	}
	if batch.Results[1].Success || !strings.Contains(batch.Results[1].Error, "invalid_arguments") {
		t.Fatalf("invalid args result = %+v", batch.Results[1])
	}
	if batch.Results[2].Success || !strings.Contains(batch.Results[2].Error, "permission_denied") {
		t.Fatalf("failing tool result = %+v", batch.Results[2])
	}
	if batch.Results[3].Success || !strings.Contains(batch.Results[3].Error, "intervention_required") {
		t.Fatalf("unapproved tool result = %+v", batch.Results[3])
	}
	if !batch.Results[4].Success || batch.Results[4].Content != "echo:hello" || batch.Results[4].Usage.ToolCalls != 1 {
		t.Fatalf("echo result = %+v", batch.Results[4])
	}

	// Approved pending tool executes once human approval has moved it to pending tools.
	approvedState := state.Clone()
	approvedState.Metadata = map[string]any{"toolPermissions": []any{"*"}}
	approvedState.PendingTools = []model.ToolCall{{ID: "c_approval"}}
	approvedState.PendingApproval = nil
	approvedBatch, err := dispatcher.DispatchBatch(context.Background(), runtime.ToolDispatchRequest{
		OperationID: "op_dispatch",
		State:       approvedState,
		Calls: []model.ToolCall{
			{ID: "c_approval", Identifier: "approval-tool", APIName: "danger", Arguments: `{}`},
		},
	})
	if err != nil || len(approvedBatch.Results) != 1 || !approvedBatch.Results[0].Success ||
		approvedBatch.Results[0].Content != "approved-ok" {
		t.Fatalf("approved dispatch = %+v err=%v", approvedBatch, err)
	}

	// Already-canceled context propagates context.Canceled.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dispatcher.DispatchBatch(canceledCtx, runtime.ToolDispatchRequest{
		OperationID: "op_dispatch",
		State:       state,
		Calls:       []model.ToolCall{{ID: "c_ok", Identifier: "test-tool", APIName: "echo", Arguments: `{"message":"x"}`}},
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled DispatchBatch err = %v, want context.Canceled", err)
	}

}

func TestPartitionApprovalToolsAndResolveBlocked(t *testing.T) {
	echo := newFakeEchoTool()
	approval := newFakeApprovalTool()
	failing := newFakeFailingTool()
	registry := newTestRegistry(t, echo, approval, failing)
	executable, approvalCalls := executor.PartitionApprovalTools(registry, []model.ToolCall{
		{ID: "c1", Identifier: "test-tool", APIName: "echo", Arguments: `{"message":"hi"}`},
		{ID: "c2", Identifier: "approval-tool", APIName: "danger", Arguments: `{}`},
		{ID: "c3", Identifier: "unknown", APIName: "x", Arguments: `{}`},
	})
	if len(executable) != 2 || executable[0].ID != "c1" || executable[1].ID != "c3" {
		t.Fatalf("executable = %+v", executable)
	}
	if len(approvalCalls) != 1 || approvalCalls[0].ID != "c2" {
		t.Fatalf("approval = %+v", approvalCalls)
	}

	dispatcher := executor.NewRegistryToolDispatcher(registry)
	if err := dispatcher.ResolveBlocked(context.Background(), runtime.ResolveBlockedToolsPayload{
		ParentMessageID: "assistant:1",
		ToolsCalling:    []model.ToolCall{{ID: "c1"}},
		BlockedContent:  "Blocked",
		BlockedReason:   "policy",
	}); err != nil {
		t.Fatalf("ResolveBlocked: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := dispatcher.ResolveBlocked(canceled, runtime.ResolveBlockedToolsPayload{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ResolveBlocked err = %v", err)
	}
}

func TestToolDispatcherContextCancellationDuringExecution(t *testing.T) {
	started := make(chan struct{})
	custom := &fakeTool{
		manifest: echoToolManifest(),
		execFn: func(ctx context.Context, _ tools.Invocation) (tools.ToolOutput, error) {
			close(started)
			<-ctx.Done()
			return tools.ToolOutput{}, ctx.Err()
		},
	}
	registry, err := tools.NewRegistry(custom)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	dispatcher := executor.NewRegistryToolDispatcher(registry)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, dispatchErr := dispatcher.DispatchBatch(ctx, runtime.ToolDispatchRequest{
			OperationID: "op_cancel",
			State:       runtime.AgentState{OperationID: "op_cancel", UserID: "user_1", Status: runtime.StatusRunning},
			Calls:       []model.ToolCall{{ID: "c1", Identifier: "test-tool", APIName: "echo", Arguments: `{"message":"x"}`}},
		})
		done <- dispatchErr
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("tool did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("DispatchBatch canceled err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("DispatchBatch did not return after cancel")
	}
}
