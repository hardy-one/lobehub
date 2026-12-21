package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeSelfIterationPort struct {
	scope Scope
	input SelfIterationInput
	res   SelfIterationResult
	err   error
	calls int
}

func (f *fakeSelfIterationPort) DeclareIntent(ctx context.Context, scope Scope, input SelfIterationInput) (SelfIterationResult, error) {
	f.calls++
	f.scope = scope
	f.input = input
	if f.err != nil {
		return SelfIterationResult{}, f.err
	}
	return f.res, nil
}

func selfIterationScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		TopicID:     "topic-1",
		OperationID: "op-1",
		ToolCallID:  "call-1",
		Permissions: []string{PermissionSelfIterationDeclare},
	}
}

func TestSelfIterationToolDeclareIntent(t *testing.T) {
	port := &fakeSelfIterationPort{res: SelfIterationResult{
		Accepted: true, SourceID: "self-feedback-intent:source-1", Strength: "strong",
	}}
	tool, err := NewSelfIterationTool(port)
	if err != nil {
		t.Fatalf("NewSelfIterationTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	result := executeOK(t, registry, Call{
		Identifier: SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments: mustArgs(t, map[string]any{
			"action":     "refine",
			"kind":       "skill",
			"confidence": 0.91,
			"summary":    "Refine release workflow",
			"reason":     "The correction should be reusable.",
			"evidenceRefs": []any{
				map[string]any{"id": "msg-1", "type": "message", "summary": "feedback"},
			},
			"skillId": "skill-1",
		}),
		Scope: selfIterationScope(),
	})
	if port.calls != 1 || port.scope.AgentID != "agent-1" || port.scope.UserID != "user-1" ||
		port.scope.TopicID != "topic-1" || port.scope.ToolCallID != "call-1" ||
		port.scope.WorkspaceID != "ws-1" {
		t.Fatalf("scope = %#v", port.scope)
	}
	if port.input.Action != "refine" || port.input.Kind != "skill" || port.input.Confidence != 0.91 ||
		port.input.Summary != "Refine release workflow" || port.input.SkillID != "skill-1" ||
		len(port.input.EvidenceRefs) != 1 || port.input.EvidenceRefs[0].ID != "msg-1" {
		t.Fatalf("input = %#v", port.input)
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(result.Content), &state); err != nil {
		t.Fatalf("content not JSON: %v (%q)", err, result.Content)
	}
	if state["accepted"] != true || state["sourceId"] != "self-feedback-intent:source-1" ||
		state["strength"] != "strong" || state["reason"] != nil {
		t.Fatalf("state = %#v", state)
	}

	// Rejected declarations still return success with accepted=false and a reason.
	port.res = SelfIterationResult{Accepted: false, Reason: "rate_limited", Strength: "weak"}
	result = executeOK(t, registry, Call{
		Identifier: SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments: mustArgs(t, map[string]any{
			"action": "proposal", "kind": "gap", "confidence": 0.5,
			"summary": "s", "reason": "r",
		}),
		Scope: selfIterationScope(),
	})
	state = outputMap(t, result)
	if state["accepted"] != false || state["reason"] != "rate_limited" || state["sourceId"] != nil {
		t.Fatalf("rejected state = %#v", state)
	}
}

func TestSelfIterationToolErrorsAndValidation(t *testing.T) {
	port := &fakeSelfIterationPort{}
	tool, _ := NewSelfIterationTool(port)
	registry := newToolRegistry(t, tool)
	base := Call{
		Identifier: SelfIterationIdentifier,
		Action:     "declareSelfFeedbackIntent",
		Arguments: mustArgs(t, map[string]any{
			"action": "write", "kind": "memory", "confidence": 0.8,
			"summary": "s", "reason": "r",
		}),
		Scope: selfIterationScope(),
	}

	// Missing identity context.
	noCtx := base
	noCtx.Scope = Scope{UserID: "user-1", Permissions: []string{PermissionSelfIterationDeclare}}
	toolErr := executeErr(t, registry, noCtx)
	if toolErr.Code != ErrorCodeFailedPrecondition || port.calls != 0 {
		t.Fatalf("missing context = %#v calls=%d", toolErr, port.calls)
	}

	// Permission denied.
	noPerm := base
	noPerm.Scope = Scope{UserID: "user-1", AgentID: "agent-1", TopicID: "topic-1"}
	toolErr = executeErr(t, registry, noPerm)
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	// Schema rejects unknown fields and invalid confidence.
	extra := base
	extra.Arguments = mustArgs(t, map[string]any{
		"action": "write", "kind": "memory", "confidence": 0.8,
		"summary": "s", "reason": "r", "userId": "forged",
	})
	toolErr = executeErr(t, registry, extra)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("extra field code = %q", toolErr.Code)
	}
	badConfidence := base
	badConfidence.Arguments = mustArgs(t, map[string]any{
		"action": "write", "kind": "memory", "confidence": 1.5,
		"summary": "s", "reason": "r",
	})
	toolErr = executeErr(t, registry, badConfidence)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("confidence code = %q", toolErr.Code)
	}

	// Blank summary rejected.
	blank := base
	blank.Arguments = mustArgs(t, map[string]any{
		"action": "write", "kind": "memory", "confidence": 0.8,
		"summary": "  ", "reason": "r",
	})
	toolErr = executeErr(t, registry, blank)
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("blank summary code = %q", toolErr.Code)
	}

	// Raw port error is sanitized and never appears in content.
	port.err = errors.New("enqueue failed secret-token")
	toolErr = executeErr(t, registry, base)
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
	if strings.Contains(toolErr.Error(), "secret") {
		t.Fatalf("error leaked cause: %q", toolErr.Error())
	}
}
