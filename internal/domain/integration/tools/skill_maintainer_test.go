package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeSkillMaintainerPort struct {
	SkillMaintainerPort
	scope     Scope
	createIn  SkillMaintainerCreateInput
	replaceIn SkillMaintainerReplaceInput
	result    map[string]any
	err       error
}

func (f *fakeSkillMaintainerPort) ListSkills(_ context.Context, scope Scope) ([]map[string]any, error) {
	f.scope = scope
	return []map[string]any{{"name": "weekly-report"}}, f.err
}

func (f *fakeSkillMaintainerPort) CreateSkill(_ context.Context, scope Scope, input SkillMaintainerCreateInput) (map[string]any, error) {
	f.scope, f.createIn = scope, input
	return map[string]any{"name": input.Name, "bundle": map[string]any{"agentDocumentId": "doc-1"}}, f.err
}

func (f *fakeSkillMaintainerPort) ReplaceSkillIndex(_ context.Context, scope Scope, input SkillMaintainerReplaceInput) (map[string]any, error) {
	f.scope, f.replaceIn = scope, input
	return f.result, f.err
}

func TestSkillMaintainerToolManifestAndExecution(t *testing.T) {
	port := &fakeSkillMaintainerPort{result: map[string]any{"name": "weekly-report"}}
	tool, err := NewSkillMaintainerTool(port)
	if err != nil {
		t.Fatalf("NewSkillMaintainerTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 5 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1",
		Permissions: []string{PermissionSkillMaintainerRead, PermissionSkillMaintainerWrite},
	}
	listCall := Call{
		Identifier: SkillMaintainerIdentifier, Action: "listSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	}
	result := executeOK(t, registry, listCall)
	if port.scope.AgentID != "agent-1" || len(outputMap(t, result)["skills"].([]map[string]any)) != 1 {
		t.Fatalf("list forwarded = %#v / %#v", port.scope, result.Output)
	}
	noAgent := scope
	noAgent.AgentID = ""
	if errCode := executeErr(t, registry, Call{
		Identifier: SkillMaintainerIdentifier, Action: "listSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: noAgent,
	}).Code; errCode != ErrorCodeFailedPrecondition {
		t.Fatalf("missing agent code = %q", errCode)
	}

	createArgs := map[string]any{
		"name": "weekly-report", "title": "Weekly Report", "description": "Writes the weekly report",
		"bodyMarkdown": "## Steps\n\nDo it.\n\n## Self-update\n\nTrigger: new format.",
	}
	executeOK(t, registry, Call{
		Identifier: SkillMaintainerIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, createArgs), Scope: scope,
	})
	if port.createIn.Name != "weekly-report" || port.createIn.Title != "Weekly Report" {
		t.Fatalf("create input = %#v", port.createIn)
	}
	missingSelfUpdate := map[string]any{
		"name": "weekly-report", "title": "Weekly Report", "description": "x", "bodyMarkdown": "## Steps",
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillMaintainerIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, missingSelfUpdate), Scope: scope,
	})
	// Converting an existing document may keep its original body.
	converted := copyMap(missingSelfUpdate)
	converted["sourceAgentDocumentId"] = "doc-source"
	executeOK(t, registry, Call{
		Identifier: SkillMaintainerIdentifier, Action: "createSkill",
		Arguments: mustArgs(t, converted), Scope: scope,
	})

	replaceCall := Call{
		Identifier: SkillMaintainerIdentifier, Action: "replaceSkillIndex",
		Arguments: mustArgs(t, map[string]any{"name": "weekly-report", "bodyMarkdown": "## New"}), Scope: scope,
	}
	executeOK(t, registry, replaceCall)
	if port.replaceIn.Name != "weekly-report" || port.replaceIn.BodyMarkdown != "## New" {
		t.Fatalf("replace input = %#v", port.replaceIn)
	}
	port.result = map[string]any{}
	if errCode := executeErr(t, registry, replaceCall).Code; errCode != ErrorCodeNotFound {
		t.Fatalf("replace empty code = %q", errCode)
	}
	port.result = map[string]any{"name": "weekly-report"}

	assertBatchInvalidArguments(t, registry, Call{
		Identifier: SkillMaintainerIdentifier, Action: "renameSkill",
		Arguments: mustArgs(t, map[string]any{"name": "weekly-report", "newName": "Bad Name"}),
		Scope:     scope,
	})
	assertBatchPermissionDenied(t, registry, listCall)
	assertBatchUnknownAction(t, registry, SkillMaintainerIdentifier, scope)

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, listCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("skill maintainer secret")
	assertBatchInternalSanitized(t, registry, listCall)
}
