package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeGoalPort struct {
	scope  Scope
	called bool
	input  GoalCreateInput
	result GoalCreateResult
	err    error
}

func (f *fakeGoalPort) CreateGoal(ctx context.Context, scope Scope, input GoalCreateInput) (GoalCreateResult, error) {
	f.called = true
	f.scope = scope
	f.input = input
	if f.err != nil {
		return GoalCreateResult{}, f.err
	}
	return f.result, nil
}

func goalScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		Permissions: []string{PermissionGoalWrite},
	}
}

func validGoalArgs() map[string]any {
	return map[string]any{
		"name":        "Launch v2",
		"instruction": "Ship the v2 backend",
		"criteria": []any{
			map[string]any{
				"title":          "Tests pass",
				"description":    "All unit tests are green",
				"instruction":    "Run the test suite",
				"onFail":         "auto_repair",
				"required":       true,
				"verifierType":   "program",
				"verifierConfig": map[string]any{"command": "go test ./..."},
			},
			map[string]any{"title": "Docs updated"},
		},
		"deadline":      "2026-12-31",
		"maxIterations": 3,
		"maxTotalCost":  12.5,
	}
}

func TestGoalToolRequiresInterventionApproval(t *testing.T) {
	port := &fakeGoalPort{
		result: GoalCreateResult{
			GoalID: "goal_1", TaskID: "task_1", Name: "Launch v2", StartedAt: "2026-12-21T12:00:00Z",
		},
	}
	tool, err := NewGoalTool(port)
	if err != nil {
		t.Fatalf("NewGoalTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	call := Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, validGoalArgs()),
		Scope:      goalScope(),
	}
	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired {
		t.Fatalf("unapproved code = %q (%s)", toolErr.Code, toolErr.Message)
	}
	if toolErr.Intervention == nil || toolErr.Intervention.Mode != InterventionAlways ||
		toolErr.Intervention.Type != "goal_creation" || toolErr.Intervention.Reason == "" {
		t.Fatalf("intervention metadata = %#v", toolErr.Intervention)
	}
	if port.called {
		t.Fatal("executor ran without approval")
	}

	// Permission is still checked before approval.
	callNoPerm := call
	callNoPerm.Scope = Scope{UserID: "user-1", AgentID: "agent-1"}
	toolErr = executeErr(t, registry, callNoPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("missing permission code = %q", toolErr.Code)
	}

	// Approved call executes and forwards the typed input.
	call.Approved = true
	result := executeOK(t, registry, call)
	if !port.called {
		t.Fatal("approved goal did not invoke port")
	}
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	input := port.input
	if input.AgentID != "agent-1" || input.Name != "Launch v2" || input.Instruction != "Ship the v2 backend" {
		t.Fatalf("goal input = %#v", input)
	}
	if len(input.Criteria) != 2 || input.Criteria[0].Title != "Tests pass" ||
		input.Criteria[0].OnFail != "auto_repair" || input.Criteria[0].VerifierType != "program" ||
		input.Criteria[0].Required == nil || !*input.Criteria[0].Required ||
		input.Criteria[0].VerifierConfig["command"] != "go test ./..." ||
		input.Criteria[1].Title != "Docs updated" {
		t.Fatalf("criteria conversion = %#v", input.Criteria)
	}
	if input.Deadline == nil || *input.Deadline != "2026-12-31" {
		t.Fatalf("deadline = %v", input.Deadline)
	}
	if input.MaxIterations == nil || *input.MaxIterations != 3 {
		t.Fatalf("maxIterations = %v", input.MaxIterations)
	}
	if input.MaxTotalCost == nil || *input.MaxTotalCost != 12.5 {
		t.Fatalf("maxTotalCost = %v", input.MaxTotalCost)
	}
	output := outputMap(t, result)
	if output["goalId"] != "goal_1" || output["taskId"] != "task_1" ||
		output["name"] != "Launch v2" || output["startedAt"] != "2026-12-21T12:00:00Z" ||
		output["success"] != true {
		t.Fatalf("goal output = %#v", output)
	}
	if !strings.Contains(result.Content, `"Launch v2" created with 2 acceptance criteria`) {
		t.Fatalf("goal content = %q", result.Content)
	}

	// Legacy identifier alias resolves to the canonical tool.
	aliasCall := call
	aliasCall.Identifier = LegacyGoalIdentifier
	aliasResult := executeOK(t, registry, aliasCall)
	if aliasResult.ToolIdentifier != GoalIdentifier {
		t.Fatalf("alias ToolIdentifier = %q", aliasResult.ToolIdentifier)
	}
}

func TestGoalToolValidationAndErrors(t *testing.T) {
	port := &fakeGoalPort{result: GoalCreateResult{GoalID: "goal_2", Name: "Fallback"}}
	tool, err := NewGoalTool(port)
	if err != nil {
		t.Fatalf("NewGoalTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	approvedScope := goalScope()

	// Missing agent is a failed precondition before validation.
	toolErr := executeErr(t, registry, Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, validGoalArgs()),
		Scope:      Scope{UserID: "user-1", Permissions: []string{PermissionGoalWrite}},
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing agent code = %q (%s)", toolErr.Code, toolErr.Message)
	}

	invalidCases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing name", func(args map[string]any) { delete(args, "name") }},
		{"blank name", func(args map[string]any) { args["name"] = "  " }},
		{"blank instruction", func(args map[string]any) { args["instruction"] = " " }},
		{"empty criteria", func(args map[string]any) { args["criteria"] = []any{} }},
		{"criteria item missing title", func(args map[string]any) {
			args["criteria"] = []any{map[string]any{"description": "no title"}}
		}},
		{"criteria item blank title", func(args map[string]any) {
			args["criteria"] = []any{map[string]any{"title": " "}}
		}},
		{"invalid onFail", func(args map[string]any) {
			args["criteria"] = []any{map[string]any{"title": "x", "onFail": "ignore"}}
		}},
		{"invalid verifierType", func(args map[string]any) {
			args["criteria"] = []any{map[string]any{"title": "x", "verifierType": "magic"}}
		}},
		{"extra property", func(args map[string]any) { args["extra"] = true }},
		{"invalid deadline", func(args map[string]any) { args["deadline"] = "tomorrow" }},
		{"blank deadline", func(args map[string]any) { args["deadline"] = " " }},
		{"maxIterations too low", func(args map[string]any) { args["maxIterations"] = 1 }},
		{"maxIterations non-integer", func(args map[string]any) { args["maxIterations"] = 2.5 }},
		{"negative cost", func(args map[string]any) { args["maxTotalCost"] = -1 }},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			args := validGoalArgs()
			tc.mutate(args)
			port.called = false
			toolErr := executeErr(t, registry, Call{
				Identifier: GoalIdentifier,
				Action:     "createGoal",
				Arguments:  mustArgs(t, args),
				Scope:      approvedScope,
				Approved:   true,
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("code = %q (%s)", toolErr.Code, toolErr.Message)
			}
			if port.called {
				t.Fatal("port called with invalid args")
			}
		})
	}

	// Valid variants: RFC3339 deadline, null optional fields, min iterations/cost.
	port.called = false
	args := validGoalArgs()
	args["deadline"] = "2026-12-31T23:59:59Z"
	args["maxIterations"] = 2
	args["maxTotalCost"] = 0
	args["criteria"] = []any{map[string]any{"title": "Only criterion"}}
	executeOK(t, registry, Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, args),
		Scope:      approvedScope,
		Approved:   true,
	})
	if !port.called || port.input.Deadline == nil || *port.input.Deadline != "2026-12-31T23:59:59Z" ||
		port.input.MaxIterations == nil || *port.input.MaxIterations != 2 ||
		port.input.MaxTotalCost == nil || *port.input.MaxTotalCost != 0 {
		t.Fatalf("variant input = %#v", port.input)
	}
	// Port result with empty StartedAt still produces a startedAt.
	output := outputMap(t, executeOK(t, registry, Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, validGoalArgs()),
		Scope:      approvedScope,
		Approved:   true,
	}))
	if started, _ := output["startedAt"].(string); started == "" {
		t.Fatalf("startedAt missing: %#v", output)
	}

	// Port error classification.
	port.err = ErrUnavailable
	toolErr = executeErr(t, registry, Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, validGoalArgs()),
		Scope:      approvedScope,
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("port unavailable = %#v", toolErr)
	}
	port.err = errors.New("goal scheduler exploded with secret")
	toolErr = executeErr(t, registry, Call{
		Identifier: GoalIdentifier,
		Action:     "createGoal",
		Arguments:  mustArgs(t, validGoalArgs()),
		Scope:      approvedScope,
		Approved:   true,
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("port internal = %#v", toolErr)
	}
}
