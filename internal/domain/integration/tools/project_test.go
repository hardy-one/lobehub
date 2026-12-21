package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeProjectPort struct {
	ProjectPort
	scope Scope
	state ProjectRunnerState
	addIn ProjectAddRunnerInput
	env   ProjectEnvironment
	err   error
}

func (f *fakeProjectPort) ListRunners(_ context.Context, scope Scope) (ProjectRunnerState, error) {
	f.scope = scope
	return f.state, f.err
}

func (f *fakeProjectPort) GetEnvironment(_ context.Context, scope Scope) (ProjectEnvironment, error) {
	f.scope = scope
	return f.env, f.err
}

func (f *fakeProjectPort) AddRunner(_ context.Context, scope Scope, input ProjectAddRunnerInput) (ProjectRunner, error) {
	f.scope, f.addIn = scope, input
	return ProjectRunner{ID: "runner_1", Kind: "device", DeviceID: input.DeviceID, Path: input.Path}, f.err
}

func (f *fakeProjectPort) RemoveRunner(_ context.Context, scope Scope, runnerID string) error {
	f.scope = scope
	return f.err
}

func TestProjectToolManifestAndExecution(t *testing.T) {
	port := &fakeProjectPort{
		state: ProjectRunnerState{Runners: []ProjectRunner{{ID: "sandbox", Kind: "sandbox", Current: true}}},
		env:   ProjectEnvironment{Repositories: []ProjectRepository{{URL: "https://github.com/acme/repo"}}, EnvNames: []string{"TOKEN"}},
	}
	tool, err := NewProjectTool(port)
	if err != nil {
		t.Fatalf("NewProjectTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 8 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	update, ok := tool.Manifest().Action("updateEnvironment")
	if !ok || update.Intervention.Mode != InterventionRequired || update.Intervention.Type != "project_change" {
		t.Fatalf("updateEnvironment policy = %#v", update.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", ProjectID: "project-1",
		Permissions: []string{PermissionProjectRead, PermissionProjectWrite},
	}
	call := Call{
		Identifier: ProjectIdentifier, Action: "listRunners",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	}
	executeOK(t, registry, call)
	if port.scope.ProjectID != "project-1" || port.scope.UserID != "user-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	assertBatchUnknownAction(t, registry, ProjectIdentifier, scope)
	assertBatchPermissionDenied(t, registry, call)

	// Missing project scope is an explicit precondition failure.
	noProjectScope := scope
	noProjectScope.ProjectID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: ProjectIdentifier, Action: "listRunners",
		Arguments: mustArgs(t, map[string]any{}), Scope: noProjectScope,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing project code = %q", toolErr.Code)
	}

	addCall := Call{
		Identifier: ProjectIdentifier, Action: "addRunner",
		Arguments: mustArgs(t, map[string]any{"deviceId": "dev-1", "path": "/work/repo"}),
		Scope:     scope, Approved: true,
	}
	executeOK(t, registry, addCall)
	if port.addIn.DeviceID != "dev-1" || port.addIn.Path != "/work/repo" {
		t.Fatalf("add input = %#v", port.addIn)
	}
	// Approval gates mutations before the executor.
	addCall.Approved = false
	if errCode := executeErr(t, registry, addCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("approval code = %q", errCode)
	}
	addCall.Approved = true
	addCall.Arguments = mustArgs(t, map[string]any{"deviceId": "dev-1", "path": "relative"})
	assertBatchInvalidArguments(t, registry, addCall)

	removeSandbox := Call{
		Identifier: ProjectIdentifier, Action: "removeRunner",
		Arguments: mustArgs(t, map[string]any{"runnerId": "sandbox"}),
		Scope:     scope, Approved: true,
	}
	if errCode := executeErr(t, registry, removeSandbox).Code; errCode != ErrorCodeFailedPrecondition {
		t.Fatalf("sandbox removal code = %q", errCode)
	}

	port.err = ErrUnavailable
	toolErr = executeErr(t, registry, Call{
		Identifier: ProjectIdentifier, Action: "getEnvironment",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("port unavailable = %#v", toolErr)
	}
	port.err = errors.New("project db exploded")
	assertBatchInternalSanitized(t, registry, Call{
		Identifier: ProjectIdentifier, Action: "getEnvironment",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
}
