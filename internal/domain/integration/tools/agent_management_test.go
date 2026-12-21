package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeAgentManagementPort struct {
	AgentManagementPort
	scope     Scope
	createIn  AgentCreateInput
	callIn    CallAgentInput
	searchIn  AgentSearchInput
	callCount int
	err       error
}

func (f *fakeAgentManagementPort) CreateAgent(_ context.Context, scope Scope, input AgentCreateInput) (map[string]any, error) {
	f.scope, f.createIn = scope, input
	return map[string]any{"agentId": "agent-new", "success": true}, f.err
}

func (f *fakeAgentManagementPort) DeleteAgent(_ context.Context, scope Scope, _ string) error {
	f.scope = scope
	f.callCount++
	return f.err
}

func (f *fakeAgentManagementPort) CallAgent(_ context.Context, scope Scope, input CallAgentInput) (CallAgentResult, error) {
	f.scope, f.callIn = scope, input
	return CallAgentResult{AgentID: input.AgentID, Instruction: input.Instruction, Mode: "task", TaskID: "task-1"}, f.err
}

func (f *fakeAgentManagementPort) SearchAgent(_ context.Context, scope Scope, input AgentSearchInput) (AgentSearchResult, error) {
	f.scope, f.searchIn = scope, input
	return AgentSearchResult{Source: input.Source, TotalCount: 1}, f.err
}

func TestAgentManagementToolManifestAndExecution(t *testing.T) {
	port := &fakeAgentManagementPort{}
	tool, err := NewAgentManagementTool(port)
	if err != nil {
		t.Fatalf("NewAgentManagementTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 10 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	deleteAction, _ := tool.Manifest().Action("deleteAgent")
	if deleteAction.Intervention.Mode != InterventionRequired || deleteAction.Intervention.Type != "agent_delete" {
		t.Fatalf("delete policy = %#v", deleteAction.Intervention)
	}
	installAction, _ := tool.Manifest().Action("installPlugin")
	if installAction.Intervention.Mode != InterventionAlways || installAction.Intervention.Type != "plugin_install" {
		t.Fatalf("install policy = %#v", installAction.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "caller-agent",
		Permissions: []string{
			PermissionAgentManagementRead, PermissionAgentManagementWrite, PermissionAgentManagementCall,
		},
	}
	call := Call{
		Identifier: AgentManagementIdentifier, Action: "createAgent",
		Arguments: mustArgs(t, map[string]any{"title": "Researcher", "model": "gpt-4o"}), Scope: scope,
	}
	executeOK(t, registry, call)
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" || port.createIn.Title != "Researcher" {
		t.Fatalf("create forwarded = %#v / %#v", port.scope, port.createIn)
	}
	assertBatchPermissionDenied(t, registry, call)
	assertBatchUnknownAction(t, registry, AgentManagementIdentifier, scope)
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentManagementIdentifier, Action: "createAgent",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})

	deleteCall := Call{
		Identifier: AgentManagementIdentifier, Action: "deleteAgent",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-1"}), Scope: scope,
	}
	if errCode := executeErr(t, registry, deleteCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("delete approval code = %q", errCode)
	}
	deleteCall.Approved = true
	executeOK(t, registry, deleteCall)
	if port.callCount != 1 {
		t.Fatalf("delete port calls = %d", port.callCount)
	}

	callAgent := Call{
		Identifier: AgentManagementIdentifier, Action: "callAgent",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2", "instruction": "Do the task", "runInBackground": true}),
		Scope:     scope,
	}
	result := executeOK(t, registry, callAgent)
	if !port.callIn.RunInBackground || port.callIn.AgentID != "agent-2" {
		t.Fatalf("call input = %#v", port.callIn)
	}
	if outputMap(t, result)["taskId"] != "task-1" {
		t.Fatalf("call output = %#v", result.Output)
	}
	noCaller := scope
	noCaller.AgentID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: AgentManagementIdentifier, Action: "callAgent",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2", "instruction": "Do it"}), Scope: noCaller,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("caller precondition = %#v", toolErr)
	}

	searchCall := Call{
		Identifier: AgentManagementIdentifier, Action: "searchAgent",
		Arguments: mustArgs(t, map[string]any{"keyword": "research"}), Scope: scope,
	}
	executeOK(t, registry, searchCall)
	if port.searchIn.Source != "all" || port.searchIn.Limit != 10 {
		t.Fatalf("search defaults = %#v", port.searchIn)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentManagementIdentifier, Action: "searchAgent",
		Arguments: mustArgs(t, map[string]any{"source": "nope"}), Scope: scope,
	})

	port.err = ErrNotFound
	toolErr = executeErr(t, registry, Call{
		Identifier: AgentManagementIdentifier, Action: "createAgent",
		Arguments: mustArgs(t, map[string]any{"title": "x"}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeNotFound {
		t.Fatalf("port not_found = %#v", toolErr)
	}
	port.err = errors.New("agent db secret")
	assertBatchInternalSanitized(t, registry, Call{
		Identifier: AgentManagementIdentifier, Action: "createAgent",
		Arguments: mustArgs(t, map[string]any{"title": "x"}), Scope: scope,
	})
}
