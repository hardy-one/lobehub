package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeAcceptanceEvidencePort struct {
	scope       Scope
	criteria    []AcceptanceCriterion
	submitInput AcceptanceSubmitInput
	disputeIn   AcceptanceDisputeInput
	submitRes   AcceptanceSubmitResult
	disputeRes  AcceptanceDisputeResult
	err         error
	calls       int
}

func (f *fakeAcceptanceEvidencePort) ListCriteria(ctx context.Context, scope Scope) ([]AcceptanceCriterion, error) {
	f.calls++
	f.scope = scope
	if f.err != nil {
		return nil, f.err
	}
	return f.criteria, nil
}

func (f *fakeAcceptanceEvidencePort) SubmitEvidence(ctx context.Context, scope Scope, input AcceptanceSubmitInput) (AcceptanceSubmitResult, error) {
	f.calls++
	f.scope = scope
	f.submitInput = input
	if f.err != nil {
		return AcceptanceSubmitResult{}, f.err
	}
	return f.submitRes, nil
}

func (f *fakeAcceptanceEvidencePort) DisputeCriterion(ctx context.Context, scope Scope, input AcceptanceDisputeInput) (AcceptanceDisputeResult, error) {
	f.calls++
	f.scope = scope
	f.disputeIn = input
	if f.err != nil {
		return AcceptanceDisputeResult{}, f.err
	}
	return f.disputeRes, nil
}

func acceptanceScope() Scope {
	return Scope{
		UserID:      "user-1",
		WorkspaceID: "ws-1",
		AgentID:     "agent-1",
		OperationID: "op-7",
		Permissions: []string{PermissionAcceptanceEvidenceRead, PermissionAcceptanceEvidenceWrite},
	}
}

func TestAcceptanceEvidenceToolListSubmitDispute(t *testing.T) {
	port := &fakeAcceptanceEvidencePort{
		criteria: []AcceptanceCriterion{
			{
				ID: "c-1", Index: 0, Required: true, Title: "Works",
				RequiredEvidence:  []AcceptanceRequiredEvidence{{Type: "text"}},
				SubmittedEvidence: 2,
			},
		},
		submitRes:  AcceptanceSubmitResult{CheckItemTitle: "Works", Recorded: 1},
		disputeRes: AcceptanceDisputeResult{Success: true, Message: "Dispute filed.", DisputeID: "d-1"},
	}
	tool, err := NewAcceptanceEvidenceTool(port)
	if err != nil {
		t.Fatalf("NewAcceptanceEvidenceTool: %v", err)
	}
	registry := newToolRegistry(t, tool)
	scope := acceptanceScope()

	listed := executeOK(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustArgs(t, map[string]any{}),
		Scope:      scope,
	})
	if port.scope.OperationID != "op-7" || port.scope.UserID != "user-1" {
		t.Fatalf("scope not forwarded: %#v", port.scope)
	}
	if !strings.Contains(listed.Content, "- c-1 — Works (required), requires text, 2 evidence already submitted") {
		t.Fatalf("list content = %q", listed.Content)
	}
	criteria := outputMap(t, listed)["criteria"].([]map[string]any)
	if len(criteria) != 1 || criteria[0]["id"] != "c-1" || criteria[0]["submittedEvidence"] != 2 {
		t.Fatalf("criteria output = %#v", criteria)
	}

	submitted := executeOK(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustArgs(t, map[string]any{
			"checkItemId": "c-1",
			"evidence": []any{
				map[string]any{"type": "text", "content": "  observed  ", "description": " note "},
				map[string]any{"type": "screenshot", "fileId": " file-1 "},
			},
		}),
		Scope: scope,
	})
	if len(port.submitInput.Evidence) != 2 ||
		port.submitInput.Evidence[0].Content != "observed" ||
		port.submitInput.Evidence[0].Description != "note" ||
		port.submitInput.Evidence[1].FileID != "file-1" {
		t.Fatalf("submit input = %#v", port.submitInput)
	}
	if !strings.Contains(submitted.Content, `Recorded 1 evidence item(s) for "Works".`) {
		t.Fatalf("submit content = %q", submitted.Content)
	}

	disputed := executeOK(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier,
		Action:     "disputeCriterion",
		Arguments: mustArgs(t, map[string]any{
			"checkItemId": "c-1",
			"kind":        "missed_evidence",
			"reason":      "evidence exists",
			"evidenceIds": []any{"e-1", "  "},
		}),
		Scope: scope,
	})
	if port.disputeIn.Kind != "missed_evidence" || len(port.disputeIn.EvidenceIDs) != 1 ||
		port.disputeIn.EvidenceIDs[0] != "e-1" {
		t.Fatalf("dispute input = %#v", port.disputeIn)
	}
	if disputed.Content != "Dispute filed." || outputMap(t, disputed)["disputeId"] != "d-1" {
		t.Fatalf("dispute result = %#v", disputed)
	}
}

func TestAcceptanceEvidenceValidationAndErrors(t *testing.T) {
	port := &fakeAcceptanceEvidencePort{}
	tool, _ := NewAcceptanceEvidenceTool(port)
	registry := newToolRegistry(t, tool)
	scope := acceptanceScope()

	// No plan attached.
	port.criteria = nil
	toolErr := executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "listCriteria",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("empty plan code = %q", toolErr.Code)
	}

	// Missing operation context.
	toolErr = executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "listCriteria",
		Arguments: mustArgs(t, map[string]any{}),
		Scope:     Scope{UserID: "user-1", Permissions: scope.Permissions},
	})
	if toolErr.Code != ErrorCodeFailedPrecondition {
		t.Fatalf("missing operation code = %q", toolErr.Code)
	}

	// Permission denied.
	toolErr = executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "submitEvidence",
		Arguments: mustArgs(t, map[string]any{
			"checkItemId": "c-1",
			"evidence":    []any{map[string]any{"type": "text", "content": "x"}},
		}),
		Scope: Scope{UserID: "user-1", OperationID: "op-7", Permissions: []string{PermissionAcceptanceEvidenceRead}},
	})
	if toolErr.Code != ErrorCodePermissionDenied {
		t.Fatalf("permission code = %q", toolErr.Code)
	}

	invalidEvidence := []struct {
		name string
		item map[string]any
	}{
		{"no payload", map[string]any{"type": "text"}},
		{"both refs", map[string]any{"type": "text", "documentId": "d", "fileId": "f"}},
		{"unbacked screenshot", map[string]any{"type": "screenshot", "content": "looks good"}},
		{"unbacked gif", map[string]any{"type": "gif", "content": "x"}},
		{"unbacked video", map[string]any{"type": "video", "content": "x"}},
		{"bad type", map[string]any{"type": "audio", "content": "x"}},
		{"blank content", map[string]any{"type": "text", "content": "  "}},
	}
	for _, tc := range invalidEvidence {
		t.Run(tc.name, func(t *testing.T) {
			port.calls = 0
			toolErr := executeErr(t, registry, Call{
				Identifier: AcceptanceEvidenceIdentifier,
				Action:     "submitEvidence",
				Arguments: mustArgs(t, map[string]any{
					"checkItemId": "c-1",
					"evidence":    []any{tc.item},
				}),
				Scope: scope,
			})
			if toolErr.Code != ErrorCodeInvalidArguments {
				t.Fatalf("code = %q (%s)", toolErr.Code, toolErr.Message)
			}
			if port.calls != 0 {
				t.Fatal("port called with invalid evidence")
			}
		})
	}

	// Empty evidence array rejected.
	toolErr = executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "submitEvidence",
		Arguments: mustArgs(t, map[string]any{"checkItemId": "c-1", "evidence": []any{}}),
		Scope:     scope,
	})
	if toolErr.Code != ErrorCodeInvalidArguments {
		t.Fatalf("empty evidence code = %q", toolErr.Code)
	}

	// Rejected dispute maps to failed_precondition.
	port.disputeRes = AcceptanceDisputeResult{Success: false, Message: "already ruled"}
	toolErr = executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "disputeCriterion",
		Arguments: mustArgs(t, map[string]any{
			"checkItemId": "c-1", "kind": "invalid_criterion", "reason": "wrong",
		}),
		Scope: scope,
	})
	if toolErr.Code != ErrorCodeFailedPrecondition || toolErr.Message != "already ruled" {
		t.Fatalf("rejected dispute = %#v", toolErr)
	}

	// Raw port error sanitized.
	port.err = errors.New("evidence store secret leaked")
	toolErr = executeErr(t, registry, Call{
		Identifier: AcceptanceEvidenceIdentifier, Action: "listCriteria",
		Arguments: mustArgs(t, map[string]any{}), Scope: scope,
	})
	if toolErr.Code != ErrorCodeInternal || toolErr.Message != "tool execution failed" {
		t.Fatalf("raw error = %#v", toolErr)
	}
}
