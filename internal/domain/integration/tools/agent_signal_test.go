package tools

import (
	"context"
	"errors"
	"testing"
)

type fakeAgentSignalPort struct {
	AgentSignalPort
	scope     Scope
	action    string
	input     map[string]any
	mutations int
	err       error
}

func (f *fakeAgentSignalPort) ListManagedSkills(_ context.Context, scope Scope) (map[string]any, error) {
	f.scope, f.action = scope, "listManagedSkills"
	return map[string]any{"skills": []any{}}, f.err
}

func (f *fakeAgentSignalPort) WriteMemory(_ context.Context, scope Scope, input map[string]any) (map[string]any, error) {
	f.scope, f.action, f.input = scope, "writeMemory", input
	f.mutations++
	return map[string]any{"memoryId": "memory-1"}, f.err
}

func (f *fakeAgentSignalPort) CreateSelfReviewProposal(_ context.Context, scope Scope, input map[string]any) (map[string]any, error) {
	f.scope, f.action, f.input = scope, "createSelfReviewProposal", input
	f.mutations++
	return map[string]any{"proposalId": "proposal-1"}, f.err
}

func TestAgentSignalModesAndExecution(t *testing.T) {
	port := &fakeAgentSignalPort{}
	tools, err := NewAgentSignalTools(port)
	if err != nil {
		t.Fatalf("NewAgentSignalTools: %v", err)
	}
	registry, err := NewRegistry(tools...)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	wantActions := map[string]int{
		AgentSignalReviewIdentifier:     12,
		AgentSignalReflectionIdentifier: 7,
		AgentSignalFeedbackIdentifier:   7,
		AgentSignalSkillMgrIdentifier:   4,
	}
	if len(registry.List()) != 4 {
		t.Fatalf("agent-signal modes = %d", len(registry.List()))
	}
	for _, manifest := range registry.List() {
		if len(manifest.Actions) != wantActions[manifest.Identifier] {
			t.Fatalf("%s actions = %d, want %d", manifest.Identifier, len(manifest.Actions), wantActions[manifest.Identifier])
		}
	}

	scope := Scope{
		UserID: "user-1", WorkspaceID: "ws-1", AgentID: "agent-1", OperationID: "op-1",
		Permissions: []string{PermissionAgentSignalRead, PermissionAgentSignalWrite},
	}
	result := executeOK(t, registry, Call{
		Identifier: AgentSignalReviewIdentifier, Action: "writeMemory",
		Arguments: mustArgs(t, map[string]any{
			"idempotencyKey": "idem-1",
			"content":        "Prefer concise replies",
			"evidenceRefs":   []any{map[string]any{"id": "msg-1", "type": "message"}},
		}),
		Scope: scope,
	})
	if port.scope.AgentID != "agent-1" || port.scope.OperationID != "op-1" ||
		port.action != "writeMemory" || port.mutations != 1 {
		t.Fatalf("port call = %#v / %s / %d", port.scope, port.action, port.mutations)
	}
	output := outputMap(t, result)
	if output["apiName"] != "writeMemory" || output["kind"] != "mutation" || output["memoryId"] != "memory-1" {
		t.Fatalf("mutation output = %#v", output)
	}

	// Artifact recorders intentionally echo their input without a port call.
	before := port.mutations
	artifact := executeOK(t, registry, Call{
		Identifier: AgentSignalReviewIdentifier, Action: "recordSelfReviewIdea",
		Arguments: mustArgs(t, map[string]any{
			"idempotencyKey": "idem-2",
			"rationale":      "Batch similar checks",
			"risk":           "low",
			"evidenceRefs":   []any{map[string]any{"id": "op-1", "type": "operation"}},
		}),
		Scope: scope,
	})
	if port.mutations != before {
		t.Fatal("artifact recorder invoked a durable port mutation")
	}
	artifactOut := outputMap(t, artifact)
	if artifactOut["apiName"] != "recordSelfReviewIdea" || artifactOut["kind"] != "artifact" {
		t.Fatalf("artifact output = %#v", artifactOut)
	}

	// Review proposal mutation is classified and forwards scope.
	executeOK(t, registry, Call{
		Identifier: AgentSignalReviewIdentifier, Action: "createSelfReviewProposal",
		Arguments: mustArgs(t, map[string]any{
			"idempotencyKey": "idem-3", "proposalKey": "proposal-key-1", "summary": "Refine prompt",
			"actions": []any{map[string]any{"actionType": "refine_prompt"}},
		}),
		Scope: scope,
	})
	if port.action != "createSelfReviewProposal" || port.input["proposalKey"] != "proposal-key-1" {
		t.Fatalf("proposal call = %s / %#v", port.action, port.input)
	}

	// Review mode requires the current operation.
	noOp := scope
	noOp.OperationID = ""
	toolErr := executeErr(t, registry, Call{
		Identifier: AgentSignalReviewIdentifier, Action: "listManagedSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: noOp,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing operation code = %q", toolErr.Code)
	}
	// Skill-management mode intentionally does not expose writeMemory.
	toolErr = executeErr(t, registry, Call{
		Identifier: AgentSignalSkillMgrIdentifier, Action: "writeMemory",
		Arguments: mustArgs(t, map[string]any{"idempotencyKey": "x", "content": "y", "evidenceRefs": []any{}}),
		Scope:     scope,
	})
	if toolErr.Code != ErrorCodeUnknownAction {
		t.Fatalf("unsupported mode action = %#v", toolErr)
	}
	assertBatchPermissionDenied(t, registry, Call{
		Identifier: AgentSignalReflectionIdentifier, Action: "listManagedSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	assertBatchInvalidArguments(t, registry, Call{
		Identifier: AgentSignalReflectionIdentifier, Action: "recordSelfFeedbackIntent",
		Arguments: mustArgs(t, map[string]any{"idempotencyKey": "x"}), Scope: scope,
	})

	port.err = ErrUnavailable
	toolErr = executeErr(t, registry, Call{
		Identifier: AgentSignalReflectionIdentifier, Action: "listManagedSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeUnavailable {
		t.Fatalf("port unavailable = %#v", toolErr)
	}
	port.err = errors.New("signal db secret")
	assertBatchInternalSanitized(t, registry, Call{
		Identifier: AgentSignalReflectionIdentifier, Action: "listManagedSkills",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
}
