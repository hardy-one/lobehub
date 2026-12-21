package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeSkillsPort struct {
	SkillsPort
	scope     Scope
	commandIn SkillRunCommandInput
	createIn  AgentSkillCreateInput
	activated ActivatedSkill
	created   AgentSkillWriteResult
	err       error
}

func (f *fakeSkillsPort) ActivateSkill(_ context.Context, scope Scope, name string) (ActivatedSkill, error) {
	f.scope = scope
	result := f.activated
	if result.Name == "" {
		result.Name = name
	}
	return result, f.err
}

func (f *fakeSkillsPort) RunCommand(_ context.Context, scope Scope, input SkillRunCommandInput) (SkillCommandResult, error) {
	f.scope, f.commandIn = scope, input
	exit := 0
	return SkillCommandResult{Command: input.Command, Output: "ok", ExitCode: &exit}, f.err
}

func (f *fakeSkillsPort) CreateSkill(_ context.Context, scope Scope, input AgentSkillCreateInput) (AgentSkillWriteResult, error) {
	f.scope, f.createIn = scope, input
	result := f.created
	if result.Name == "" {
		result = AgentSkillWriteResult{ID: "skill-1", Name: input.Name, Version: 1, Files: []string{}}
	}
	return result, f.err
}

func TestSkillsToolManifestAndExecution(t *testing.T) {
	port := &fakeSkillsPort{activated: ActivatedSkill{ID: "skill-1", Name: "weekly-report", HasResources: true}}
	tool, err := NewSkillsTool(port)
	if err != nil {
		t.Fatalf("NewSkillsTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if !registry.Has(LegacySkillsIdentifier) {
		t.Fatal("legacy lobe-skills alias not registered")
	}
	if len(tool.Manifest().Actions) != 10 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	runAction, _ := tool.Manifest().Action("runCommand")
	if runAction.Intervention.Mode != InterventionRequired || runAction.Intervention.Type != "command_execution" {
		t.Fatalf("runCommand policy = %#v", runAction.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1",
		Permissions: []string{PermissionSkillsRead, PermissionSkillsExecute, PermissionSkillsWrite},
	}
	activateCall := Call{
		Identifier: SkillsIdentifier, Action: "activateSkill",
		Arguments: mustArgs(t, map[string]any{"name": "weekly-report"}), Scope: scope,
	}
	result := executeOK(t, registry, activateCall)
	if port.scope.AgentID != "agent-1" || outputMap(t, result)["name"] != "weekly-report" {
		t.Fatalf("activate = %#v / %#v", port.scope, result.Output)
	}
	// Alias resolves to the canonical identifier.
	aliasResult := executeOK(t, registry, Call{
		Identifier: LegacySkillsIdentifier, Action: "activateSkill",
		Arguments: mustArgs(t, map[string]any{"name": "weekly-report"}), Scope: scope,
	})
	if aliasResult.ToolIdentifier != SkillsIdentifier {
		t.Fatalf("alias ToolIdentifier = %q", aliasResult.ToolIdentifier)
	}

	runCall := Call{
		Identifier: SkillsIdentifier, Action: "runCommand",
		Arguments: mustArgs(t, map[string]any{"command": "echo hi", "description": "Print hi", "timeout": 5000}),
		Scope:     scope,
	}
	if errCode := executeErr(t, registry, runCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("run approval code = %q", errCode)
	}
	runCall.Approved = true
	executeOK(t, registry, runCall)
	if port.commandIn.Command != "echo hi" || port.commandIn.Timeout != 5000 {
		t.Fatalf("run input = %#v", port.commandIn)
	}
	runCall.Approved = true
	runCall.Arguments = mustArgs(t, map[string]any{"command": "echo hi", "timeout": 700000})
	assertBatchInvalidArguments(t, registry, runCall)

	createCall := Call{
		Identifier: SkillsIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, map[string]any{
			"name": "weekly-report", "description": "Generate weekly report", "body": "## Steps",
			"note":  "initial version",
			"files": []any{map[string]any{"path": "scripts/run.py", "content": "print('x')"}},
		}),
		Scope: scope,
	}
	executeOK(t, registry, createCall)
	if port.createIn.Name != "weekly-report" || len(port.createIn.Files) != 1 || port.createIn.Note != "initial version" {
		t.Fatalf("create input = %#v", port.createIn)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillsIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, map[string]any{
			"name": "Bad Name", "description": "x", "body": "y", "note": "z",
		}),
		Scope: scope,
	})
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillsIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, map[string]any{
			"name": "valid-name", "description": "x", "body": "y", "note": "z",
			"files": []any{map[string]any{"path": "SKILL.md", "content": "no"}},
		}),
		Scope: scope,
	})
	noAgent := scope
	noAgent.AgentID = ""
	if errCode := executeErr(t, registry, Call{
		Identifier: SkillsIdentifier, Action: "listSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: noAgent,
	}).Code; errCode != ErrorCodeFailedPrecondition {
		t.Fatalf("list missing agent code = %q", errCode)
	}
	assertBatchPermissionDenied(t, registry, activateCall)
	assertBatchUnknownAction(t, registry, SkillsIdentifier, scope)

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, activateCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("skills db secret")
	assertBatchInternalSanitized(t, registry, activateCall)
}
