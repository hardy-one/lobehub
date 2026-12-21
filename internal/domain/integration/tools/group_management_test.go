package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeGroupManagementPort struct {
	GroupManagementPort
	scope       Scope
	speakIn     GroupSpeakInput
	taskIn      GroupExecuteTaskInput
	broadcastIn GroupBroadcastInput
	err         error
}

func (f *fakeGroupManagementPort) Speak(_ context.Context, scope Scope, input GroupSpeakInput) (GroupOrchestrationReceipt, error) {
	f.scope, f.speakIn = scope, input
	return GroupOrchestrationReceipt{AgentID: input.AgentID, Deferred: true, Status: "pending"}, f.err
}

func (f *fakeGroupManagementPort) Broadcast(_ context.Context, scope Scope, input GroupBroadcastInput) (GroupOrchestrationReceipt, error) {
	f.scope, f.broadcastIn = scope, input
	return GroupOrchestrationReceipt{AgentIDs: input.AgentIDs, Deferred: true, Status: "pending"}, f.err
}

func (f *fakeGroupManagementPort) ExecuteAgentTask(_ context.Context, scope Scope, input GroupExecuteTaskInput) (GroupOrchestrationReceipt, error) {
	f.scope, f.taskIn = scope, input
	return GroupOrchestrationReceipt{TaskID: "task-1", Deferred: true, Status: "pending"}, f.err
}

func TestGroupManagementToolManifestAndExecution(t *testing.T) {
	port := &fakeGroupManagementPort{}
	tool, err := NewGroupManagementTool(port)
	if err != nil {
		t.Fatalf("NewGroupManagementTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 5 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	exec, _ := tool.Manifest().Action("executeAgentTask")
	if exec.Intervention.Mode != InterventionRequired || exec.Intervention.Type != "task_execution" {
		t.Fatalf("execute policy = %#v", exec.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", GroupID: "group-1", AgentID: "supervisor-1",
		Permissions: []string{PermissionGroupManagementOrch, PermissionGroupManagementExec},
	}
	speakCall := Call{
		Identifier: GroupManagementIdentifier, Action: "speak",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2", "instruction": "Give your view"}),
		Scope:     scope,
	}
	result := executeOK(t, registry, speakCall)
	if port.scope.GroupID != "group-1" || port.speakIn.AgentID != "agent-2" {
		t.Fatalf("speak forwarded = %#v / %#v", port.scope, port.speakIn)
	}
	if outputMap(t, result)["status"] != "pending" {
		t.Fatalf("speak output = %#v", result.Output)
	}
	executeOK(t, registry, Call{
		Identifier: GroupManagementIdentifier, Action: "broadcast",
		Arguments: mustArgs(t, map[string]any{"agentIds": []any{"agent-2", "agent-3"}}),
		Scope:     scope,
	})
	if len(port.broadcastIn.AgentIDs) != 2 {
		t.Fatalf("broadcast input = %#v", port.broadcastIn)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: GroupManagementIdentifier, Action: "broadcast",
		Arguments: mustArgs(t, map[string]any{"agentIds": []any{}}), Scope: scope,
	})

	taskCall := Call{
		Identifier: GroupManagementIdentifier, Action: "executeAgentTask",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2", "title": "Research", "instruction": "Find sources"}),
		Scope:     scope,
	}
	if errCode := executeErr(t, registry, taskCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("task approval code = %q", errCode)
	}
	taskCall.Approved = true
	executeOK(t, registry, taskCall)
	if port.taskIn.Timeout != 1_800_000 || port.taskIn.Title != "Research" {
		t.Fatalf("task input = %#v", port.taskIn)
	}

	noGroup := scope
	noGroup.GroupID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: GroupManagementIdentifier, Action: "speak",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2"}), Scope: noGroup,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing group code = %q", toolErr.Code)
	}

	// The baseline manifest exposes vote but the runtime explicitly rejects it.
	toolErr = executeErr(t, registry, Call{
		Identifier: GroupManagementIdentifier, Action: "vote",
		Arguments: mustArgs(t, map[string]any{
			"question": "Which option?",
			"options":  []any{map[string]any{"id": "a", "label": "A"}, map[string]any{"id": "b", "label": "B"}},
		}),
		Scope: scope,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition || !strings.Contains(toolErr.Message, "not yet implemented") {
		t.Fatalf("vote rejection = %#v", toolErr)
	}
	assertBatchPermissionDenied(t, registry, speakCall)
	assertBatchUnknownAction(t, registry, GroupManagementIdentifier, scope)

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, speakCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("dispatch secret")
	assertBatchInternalSanitized(t, registry, speakCall)
}
