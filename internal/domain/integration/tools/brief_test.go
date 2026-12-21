package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeBriefPort struct {
	scope      Scope
	created    BriefCreateInput
	checkpoint BriefCheckpointInput
	resultID   string
	err        error
	calls      int
}

func (f *fakeBriefPort) CreateBrief(ctx context.Context, scope Scope, input BriefCreateInput) (BriefCreateResult, error) {
	f.calls++
	f.scope = scope
	f.created = input
	if f.err != nil {
		return BriefCreateResult{}, f.err
	}
	id := f.resultID
	if id == "" {
		id = "brief-1"
	}
	return BriefCreateResult{ID: id}, nil
}

func (f *fakeBriefPort) RequestCheckpoint(ctx context.Context, scope Scope, input BriefCheckpointInput) (BriefCheckpointResult, error) {
	f.calls++
	f.scope = scope
	f.checkpoint = input
	if f.err != nil {
		return BriefCheckpointResult{}, f.err
	}
	id := f.resultID
	if id == "" {
		id = "brief-2"
	}
	return BriefCheckpointResult{ID: id}, nil
}

func briefScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TaskID:      "task-1",
		Permissions: []string{PermissionBriefWrite},
	}
}

func TestBriefToolCreateBriefAndNormalization(t *testing.T) {
	port := &fakeBriefPort{resultID: "brief-42"}
	tool, err := NewBriefTool(port)
	if err != nil {
		t.Fatalf("NewBriefTool: %v", err)
	}
	registry := newToolRegistry(t, tool)

	result := executeOK(t, registry, Call{
		Identifier: BriefIdentifier,
		Action:     "createBrief",
		Arguments: mustArgs(t, map[string]any{
			"type":              "decision",
			"title":             "Choose rollout",
			"summary":           "We need a decision",
			"recommendedAction": "approve",
			"suggestion":        "Approve canary",
			"draft":             map[string]any{"label": "Reply", "text": "Approved"},
			"refs": []any{
				map[string]any{
					"title": "Customer quote",
					"type":  "link",
					"url":   "https://example.com/report",
					"stats": []any{map[string]any{"label": "CI 12/12", "tone": "ok"}},
				},
				map[string]any{"title": "Bad link", "url": "//evil.example"},
			},
		}),
		Scope: briefScope(),
	})
	if port.scope.UserID != "user-1" || port.scope.WorkspaceID != "ws-1" ||
		port.scope.AgentID != "agent-1" || port.scope.TaskID != "task-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if port.created.Priority != "info" || len(port.created.Actions) != 2 ||
		port.created.Actions[0].Key != "approve" || port.created.Actions[1].Type != "comment" {
		t.Fatalf("create input = %#v", port.created)
	}
	decision := port.created.Decision
	if decision == nil || decision.RecommendedAction != "approve" ||
		decision.Suggestion != "Approve canary" || decision.Draft == nil || decision.Draft.Text != "Approved" {
		t.Fatalf("decision = %#v", decision)
	}
	if len(decision.Refs) != 2 || decision.Refs[0].Type != "link" ||
		decision.Refs[0].URL != "https://example.com/report" ||
		len(decision.Refs[0].Stats) != 1 || decision.Refs[1].URL != "" {
		t.Fatalf("refs = %#v", decision.Refs)
	}
	if !strings.Contains(result.Content, `Brief created (decision, info):`) ||
		!strings.Contains(result.Content, "Brief ID: brief-42") {
		t.Fatalf("content = %q", result.Content)
	}
	if outputMap(t, result)["id"] != "brief-42" {
		t.Fatalf("output = %#v", result.Output)
	}

	// result briefs ignore custom actions and carry no decision metadata.
	executeOK(t, registry, Call{
		Identifier: BriefIdentifier,
		Action:     "createBrief",
		Arguments: mustArgs(t, map[string]any{
			"type":       "result",
			"title":      "Done",
			"summary":    "Delivered",
			"actions":    []any{map[string]any{"key": "x", "label": "X", "type": "resolve"}},
			"suggestion": "ignored",
		}),
		Scope: briefScope(),
	})
	if len(port.created.Actions) != 0 || port.created.Decision != nil {
		t.Fatalf("result brief input = %#v", port.created)
	}

	// insight gets the default acknowledge action.
	executeOK(t, registry, Call{
		Identifier: BriefIdentifier,
		Action:     "createBrief",
		Arguments:  mustArgs(t, map[string]any{"type": "insight", "title": "Note", "summary": "Observed"}),
		Scope:      briefScope(),
	})
	if len(port.created.Actions) != 1 || port.created.Actions[0].Key != "acknowledge" {
		t.Fatalf("insight actions = %#v", port.created.Actions)
	}

	// recommendedAction that names no button is dropped.
	executeOK(t, registry, Call{
		Identifier: BriefIdentifier,
		Action:     "createBrief",
		Arguments: mustArgs(t, map[string]any{
			"type": "decision", "title": "T", "summary": "S", "recommendedAction": "nope",
		}),
		Scope: briefScope(),
	})
	if port.created.Decision != nil {
		t.Fatalf("unexpected decision = %#v", port.created.Decision)
	}
}

func TestBriefToolCheckpointInterventionAndErrors(t *testing.T) {
	port := &fakeBriefPort{resultID: "brief-9"}
	tool, _ := NewBriefTool(port)
	registry := newToolRegistry(t, tool)
	call := Call{
		Identifier: BriefIdentifier,
		Action:     "requestCheckpoint",
		Arguments:  mustArgs(t, map[string]any{"reason": "Please review"}),
		Scope:      briefScope(),
	}

	toolErr := executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInterventionRequired || toolErr.Intervention == nil ||
		toolErr.Intervention.Mode != InterventionRequired ||
		toolErr.Intervention.Type != InterventionTypeBriefCheckpoint {
		t.Fatalf("unapproved checkpoint = %#v", toolErr)
	}
	if port.calls != 0 {
		t.Fatal("checkpoint port called without approval")
	}

	// Permission is checked before intervention.
	noPerm := call
	noPerm.Scope = Scope{UserID: "user-1"}
	toolErr = executeErr(t, registry, noPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	call.Approved = true
	result := executeOK(t, registry, call)
	if port.checkpoint.Reason != "Please review" || port.scope.AgentID != "agent-1" {
		t.Fatalf("checkpoint input/scope = %#v / %#v", port.checkpoint, port.scope)
	}
	if !strings.Contains(result.Content, "Checkpoint created") {
		t.Fatalf("content = %q", result.Content)
	}

	// Invalid arguments.
	toolErr = executeErr(t, registry, Call{
		Identifier: BriefIdentifier,
		Action:     "createBrief",
		Arguments:  mustArgs(t, map[string]any{"type": "decision", "title": "T"}),
		Scope:      briefScope(),
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("invalid args code = %q", toolErr.Code)
	}

	// Raw port error sanitized.
	port.err = errors.New("brief store secret leaked")
	toolErr = executeErr(t, registry, call)
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
