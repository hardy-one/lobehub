package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func goalScope(userID, workspaceID, agentID string) tools.Scope {
	return tools.Scope{
		UserID:      userID,
		WorkspaceID: workspaceID,
		AgentID:     agentID,
		Permissions: []string{tools.PermissionGoalWrite},
	}
}

func floatPtr(value float64) *float64 {
	return &value
}

func TestGoalPortRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	addWorkspaceMember(t, wsOne, bobID, "member")
	addWorkspaceMember(t, wsOne, carolID, "viewer")
	seedWorkspace(t, wsTwo, daveID)
	seedAgent(t, agentOneID, aliceID, ptrString(wsOne), "public")
	seedAgent(t, agentTwoID, daveID, ptrString(wsTwo), "public")

	ctx := context.Background()
	deps, err := toolswiring.NewBuiltinDependencies(pgtest.DB)
	if err != nil {
		t.Fatalf("NewBuiltinDependencies: %v", err)
	}
	port := deps.Goal
	alice := goalScope(aliceID, wsOne, agentOneID)
	carol := goalScope(carolID, wsOne, agentOneID)
	dave := goalScope(daveID, wsOne, agentOneID)

	created, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID:     agentOneID,
		Name:        "Ship the release",
		Instruction: "Deliver the release safely",
		Criteria: []tools.GoalCriterion{
			{
				Title:       "Build succeeds",
				Description: "CI build passes",
				Instruction: "Run the build job",
			},
			{
				Title:       "Tests pass",
				Description: "All tests pass",
			},
		},
		Deadline:      ptrString("2026-12-31"),
		MaxIterations: intPtr(4),
		MaxTotalCost:  floatPtr(0),
	})
	if err != nil || created.GoalID == "" || created.Name != "Ship the release" {
		t.Fatalf("CreateGoal = %#v, %v", created, err)
	}

	var (
		title, agentID, requirement, attempts, deadline string
	)
	if err := pgtest.DB.QueryRowContext(ctx, `
		SELECT title, COALESCE(agent_id, ''), COALESCE(requirement, ''),
			COALESCE(config->'recovery'->>'maxAttemptsPerTask', ''),
			COALESCE(config->'schedule'->>'deadline', '')
		FROM goals WHERE id = $1`, created.GoalID,
	).Scan(&title, &agentID, &requirement, &attempts, &deadline); err != nil {
		t.Fatalf("query created goal: %v", err)
	}
	if title != "Ship the release" || agentID != agentOneID || attempts != "4" ||
		deadline != "2026-12-31T00:00:00Z" {
		t.Fatalf("goal row = title:%q agent:%q attempts:%q deadline:%q",
			title, agentID, attempts, deadline)
	}
	if !strings.Contains(requirement, "**Acceptance criteria**") ||
		!strings.Contains(requirement, "**Build succeeds**") ||
		!strings.Contains(requirement, "**Scope:** Deliver the release safely") {
		t.Fatalf("goal requirement = %q", requirement)
	}
	if count := queryCount(t,
		`SELECT count(*) FROM goal_nodes WHERE goal_id = $1 AND kind = 'problem'`,
		created.GoalID,
	); count != 1 {
		t.Fatalf("goal problem nodes = %d, want 1", count)
	}

	// Tool-level execution with approval.
	registry, err := toolswiring.NewRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	unapproved, err := registry.Execute(ctx, tools.Call{
		Identifier: tools.GoalIdentifier,
		Action:     "createGoal",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":        "Approval Gate Goal",
			"instruction": "Verify approval gate",
			"criteria":    []any{map[string]any{"title": "Approved"}},
		}),
		Scope: alice,
	})
	if err == nil {
		t.Fatalf("unapproved createGoal succeeded: %#v", unapproved)
	}
	if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeInterventionRequired {
		t.Fatalf("unapproved createGoal code = %s, want %s", code, tools.ErrorCodeInterventionRequired)
	}
	approved := executeToolOK(t, registry, tools.Call{
		Identifier: tools.GoalIdentifier,
		Action:     "createGoal",
		Arguments: mustJSONArgs(t, map[string]any{
			"name":          "Approved Goal",
			"instruction":   "Run approved goal",
			"criteria":      []any{map[string]any{"title": "Approved outcome"}},
			"maxIterations": 3,
		}),
		Scope:    alice,
		Approved: true,
	})
	if approved.ToolIdentifier != tools.GoalIdentifier || approved.Output == nil {
		t.Fatalf("approved createGoal result = %#v", approved)
	}

	// Permission and scope failures.
	if _, err := port.CreateGoal(ctx, carol, tools.GoalCreateInput{
		AgentID: agentOneID, Name: "Viewer", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("CreateGoal(viewer) err = %v, want ErrPermissionDenied", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodePermissionDenied {
		t.Fatalf("CreateGoal(viewer) code = %s", code)
	}
	if _, err := port.CreateGoal(ctx, dave, tools.GoalCreateInput{
		AgentID: agentOneID, Name: "Outsider", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
	}); !errors.Is(err, tools.ErrPermissionDenied) {
		t.Fatalf("CreateGoal(outside workspace) err = %v, want ErrPermissionDenied", err)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: agentTwoID, Name: "Wrong Agent", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
	}); !errors.Is(err, tools.ErrNotFound) {
		t.Fatalf("CreateGoal(cross-workspace agent) err = %v, want ErrNotFound", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeNotFound {
		t.Fatalf("CreateGoal(cross-workspace agent) code = %s", code)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: "", Name: "No Agent", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
	}); !errors.Is(err, tools.ErrFailedPrecondition) {
		t.Fatalf("CreateGoal(no agent) err = %v, want ErrFailedPrecondition", err)
	} else if code := tools.ErrorCategory(err).Code; code != tools.ErrorCodeFailedPrecondition {
		t.Fatalf("no-agent error code = %s, want %s", code, tools.ErrorCodeFailedPrecondition)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: agentOneID, Name: " ", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("CreateGoal(blank name) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: agentOneID, Name: "No Criteria", Instruction: "nope",
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("CreateGoal(no criteria) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: agentOneID, Name: "Bad Deadline", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: "x"}},
		Deadline: ptrString("not-a-date"),
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("CreateGoal(bad deadline) err = %v, want ErrInvalidInput", err)
	}
	if _, err := port.CreateGoal(ctx, alice, tools.GoalCreateInput{
		AgentID: agentOneID, Name: "Bad Criterion", Instruction: "nope",
		Criteria: []tools.GoalCriterion{{Title: " "}},
	}); !errors.Is(err, tools.ErrInvalidInput) {
		t.Fatalf("CreateGoal(blank criterion) err = %v, want ErrInvalidInput", err)
	}
}
