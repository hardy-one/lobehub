package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeLobeAgentPort struct {
	LobeAgentPort
	scope   Scope
	mediaIn LobeAnalyzeMediaInput
	planIn  LobePlanCreateInput
	subIn   LobeSubAgentInput
	adds    []string
	err     error
}

func (f *fakeLobeAgentPort) AnalyzeMedia(_ context.Context, scope Scope, input LobeAnalyzeMediaInput) (map[string]any, error) {
	f.scope, f.mediaIn = scope, input
	return map[string]any{"model": "vision-model"}, f.err
}

func (f *fakeLobeAgentPort) CreatePlan(_ context.Context, scope Scope, input LobePlanCreateInput) (map[string]any, error) {
	f.scope, f.planIn = scope, input
	return map[string]any{"plan": map[string]any{"id": "plan-1"}}, f.err
}

func (f *fakeLobeAgentPort) CreateTodos(_ context.Context, scope Scope, adds []string) (map[string]any, error) {
	f.scope, f.adds = scope, adds
	return map[string]any{"todos": map[string]any{"items": adds}}, f.err
}

func (f *fakeLobeAgentPort) CallSubAgent(_ context.Context, scope Scope, input LobeSubAgentInput) (map[string]any, error) {
	f.scope, f.subIn = scope, input
	return map[string]any{"threadId": "thread-1", "status": "completed"}, f.err
}

func TestLobeAgentToolManifestAndExecution(t *testing.T) {
	port := &fakeLobeAgentPort{}
	tool, err := NewLobeAgentTool(port)
	if err != nil {
		t.Fatalf("NewLobeAgentTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	if len(tool.Manifest().Actions) != 10 {
		t.Fatalf("actions = %d", len(tool.Manifest().Actions))
	}
	planAction, _ := tool.Manifest().Action("createPlan")
	if planAction.Intervention.Mode != InterventionRequired || planAction.Intervention.Type != "plan_create" {
		t.Fatalf("plan policy = %#v", planAction.Intervention)
	}
	askAction, _ := tool.Manifest().Action("askUserQuestion")
	if askAction.Intervention.Mode != InterventionAlways || askAction.Intervention.Type != "user_question" {
		t.Fatalf("ask policy = %#v", askAction.Intervention)
	}
	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1", TopicID: "topic-1",
		Permissions: []string{PermissionLobeAgentRead, PermissionLobeAgentWrite},
	}
	mediaCall := Call{
		Identifier: LobeAgentIdentifier, Action: "analyzeMedia",
		Arguments: mustArgs(t, map[string]any{
			"question": "What is in this image?",
			"urls":     []any{"https://example.com/image.png"},
		}),
		Scope: scope,
	}
	executeOK(t, registry, mediaCall)
	if port.scope.AgentID != "agent-1" || port.mediaIn.Question == "" || len(port.mediaIn.URLs) != 1 {
		t.Fatalf("media forwarded = %#v / %#v", port.scope, port.mediaIn)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: LobeAgentIdentifier, Action: "analyzeMedia",
		Arguments: mustArgs(t, map[string]any{"question": "q", "urls": []any{"file:///tmp/x.png"}}),
		Scope:     scope,
	})
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: LobeAgentIdentifier, Action: "analyzeMedia",
		Arguments: mustArgs(t, map[string]any{"question": "q"}), Scope: scope,
	})

	planCall := Call{
		Identifier: LobeAgentIdentifier, Action: "createPlan",
		Arguments: mustArgs(t, map[string]any{"goal": "Ship", "description": "Ship it", "context": "Constraints"}),
		Scope:     scope,
	}
	if errCode := executeErr(t, registry, planCall).Code; errCode != ErrorCodeInterventionRequired {
		t.Fatalf("plan approval code = %q", errCode)
	}
	planCall.Approved = true
	executeOK(t, registry, planCall)
	if port.planIn.Goal != "Ship" || port.scope.TopicID != "topic-1" {
		t.Fatalf("plan forwarded = %#v / %#v", port.planIn, port.scope)
	}
	noTopic := scope
	noTopic.TopicID = ""
	if errCode := executeErr(t, registry, Call{
		Identifier: LobeAgentIdentifier, Action: "createPlan",
		Arguments: planCall.Arguments, Scope: noTopic, Approved: true,
	}).Code; errCode != ErrorCodeFailedPrecondition {
		t.Fatalf("plan missing topic code = %q", errCode)
	}

	todoCall := Call{
		Identifier: LobeAgentIdentifier, Action: "createTodos",
		Arguments: mustArgs(t, map[string]any{"adds": []any{"Write code", "Run tests"}}),
		Scope:     scope, Approved: true,
	}
	executeOK(t, registry, todoCall)
	if len(port.adds) != 2 || port.adds[1] != "Run tests" {
		t.Fatalf("todo adds = %#v", port.adds)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: LobeAgentIdentifier, Action: "updateTodos",
		Arguments: mustArgs(t, map[string]any{"operations": []any{map[string]any{"type": "remove"}}}),
		Scope:     scope,
	})

	subCall := Call{
		Identifier: LobeAgentIdentifier, Action: "callSubAgent",
		Arguments: mustArgs(t, map[string]any{"description": "Investigate", "instruction": "Find the cause"}),
		Scope:     scope,
	}
	executeOK(t, registry, subCall)
	if port.subIn.Timeout != lobeDefaultSubAgentTimeoutMS || port.subIn.Description != "Investigate" {
		t.Fatalf("sub-agent input = %#v", port.subIn)
	}
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: LobeAgentIdentifier, Action: "callSubAgent",
		Arguments: mustArgs(t, map[string]any{"description": "x", "instruction": "y", "timeout": 1000}),
		Scope:     scope,
	})
	assertBatchPermissionDenied(t, registry, mediaCall)
	assertBatchUnknownAction(t, registry, LobeAgentIdentifier, scope)

	port.err = ErrUnavailable
	if errCode := executeErr(t, registry, mediaCall).Code; errCode != ErrorCodeUnavailable {
		t.Fatalf("port unavailable code = %q", errCode)
	}
	port.err = errors.New("runtime secret")
	assertBatchInternalSanitized(t, registry, mediaCall)
}
