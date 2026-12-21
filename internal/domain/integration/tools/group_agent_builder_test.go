package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeGroupAgentBuilderPort struct {
	GroupAgentBuilderPort
	scope   Scope
	groupID string
	agentIn GroupAgentCreateInput
	groupIn GroupCreateInput
	batchIn []GroupAgentCreateInput
	invited string
	err     error
}

func (f *fakeGroupAgentBuilderPort) CreateGroup(_ context.Context, scope Scope, input GroupCreateInput) (map[string]any, error) {
	f.scope, f.groupIn = scope, input
	return map[string]any{"groupId": "group-new", "supervisorAgentId": "sup-1", "success": true}, f.err
}

func (f *fakeGroupAgentBuilderPort) CreateAgent(_ context.Context, scope Scope, groupID string, input GroupAgentCreateInput) (map[string]any, error) {
	f.scope, f.groupID, f.agentIn = scope, groupID, input
	return map[string]any{"agentId": "agent-new", "success": true}, f.err
}

func (f *fakeGroupAgentBuilderPort) InviteAgent(_ context.Context, scope Scope, groupID, agentID string) (map[string]any, error) {
	f.scope, f.groupID, f.invited = scope, groupID, agentID
	return map[string]any{"agentId": agentID, "success": true}, f.err
}

func (f *fakeGroupAgentBuilderPort) BatchCreateAgents(_ context.Context, scope Scope, groupID string, inputs []GroupAgentCreateInput) (map[string]any, error) {
	f.scope, f.groupID, f.batchIn = scope, groupID, inputs
	return map[string]any{"successCount": len(inputs), "failedCount": 0}, f.err
}

func TestGroupAgentBuilderToolManifestAndExecution(t *testing.T) {
	port := &fakeGroupAgentBuilderPort{}
	tool, err := NewGroupAgentBuilderTool(port)
	if err != nil {
		t.Fatalf("NewGroupAgentBuilderTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 14 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	createAgent, _ := tool.Manifest().Action("createAgent")
	if createAgent.Intervention.Mode != InterventionRequired || createAgent.Intervention.Type != "agent_create" {
		t.Fatalf("createAgent policy = %#v", createAgent.Intervention)
	}
	install, _ := tool.Manifest().Action("installPlugin")
	if install.Intervention.Mode != InterventionAlways || install.Intervention.Type != "plugin_install" {
		t.Fatalf("install policy = %#v", install.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", GroupID: "group-1",
		Permissions: []string{PermissionGroupAgentBuilderRead, PermissionGroupAgentBuilderWrite},
	}
	groupResult := executeOK(t, registry, Call{
		Identifier: GroupAgentBuilderIdentifier, Action: "createGroup",
		Arguments: mustArgs(t, map[string]any{"title": "Research team", "prompt": "Work together"}),
		Scope:     scope, Approved: true,
	})
	if port.groupIn.Title != "Research team" || port.scope.GroupID != "group-1" {
		t.Fatalf("createGroup = %#v / %#v", port.groupIn, port.scope)
	}
	if outputMap(t, groupResult)["groupId"] != "group-new" {
		t.Fatalf("group output = %#v", groupResult.Output)
	}
	createAgentCall := Call{
		Identifier: GroupAgentBuilderIdentifier, Action: "createAgent",
		Arguments: mustArgs(t, map[string]any{"title": "Writer", "systemRole": "Write clearly", "groupId": "group-custom"}),
		Scope:     scope, Approved: true,
	}
	executeOK(t, registry, createAgentCall)
	if port.groupID != "group-custom" || port.agentIn.SystemRole != "Write clearly" {
		t.Fatalf("createAgent forwarded = %s / %#v", port.groupID, port.agentIn)
	}
	inviteCall := Call{
		Identifier: GroupAgentBuilderIdentifier, Action: "inviteAgent",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2"}), Scope: scope,
	}
	executeOK(t, registry, inviteCall)
	if port.groupID != "group-1" || port.invited != "agent-2" {
		t.Fatalf("invite used scope group = %s / %s", port.groupID, port.invited)
	}

	// Missing group context is a precondition failure.
	noGroup := scope
	noGroup.GroupID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: GroupAgentBuilderIdentifier, Action: "inviteAgent",
		Arguments: mustArgs(t, map[string]any{"agentId": "agent-2"}), Scope: noGroup,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing group code = %q", toolErr.Code)
	}
	// Required approval gates batch creation.
	batchCall := Call{
		Identifier: GroupAgentBuilderIdentifier, Action: "batchCreateAgents",
		Arguments: mustArgs(t, map[string]any{"agents": []any{map[string]any{
			"avatar": "🤖", "title": "Writer", "description": "Writes", "systemRole": "Write",
		}}}),
		Scope: scope,
	}
	if errCode := executeErr(t, registry, batchCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("batch approval code = %q", errCode)
	}
	batchCall.Approved = true
	executeOK(t, registry, batchCall)
	batchCall.Approved = true
	batchCall.Arguments = mustArgs(t, map[string]any{"agents": []any{}})
	assertBatchInvalidArguments(t, registry, batchCall)

	assertBatchPermissionDenied(t, registry, inviteCall)
	assertBatchUnknownAction(t, registry, GroupAgentBuilderIdentifier, scope)
	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, inviteCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("group secret")
	assertBatchInternalSanitized(t, registry, inviteCall)
}
