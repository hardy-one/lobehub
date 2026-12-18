package identity

import "testing"

func TestPermissionEvaluatorPortExposesPureCore(t *testing.T) {
	var evaluator PermissionEvaluator = NewPermissionEvaluator()

	req := PermissionRequest{
		Actor: Actor{UserID: "alice"},
		Resource: ResourceMeta{
			Type:        ResourceDocument,
			OwnerID:     "alice",
			WorkspaceID: "",
			Visibility:  VisibilityPrivate,
		},
		Action: ActionView,
	}
	got := evaluator.Evaluate(req)
	if !got.Allowed || got.Reason != ReasonAllowPersonalOwner {
		t.Fatalf("decision = %+v, want allow_personal_owner", got)
	}

	// Package-level helper and aliases must expose the same behavior.
	got = EvaluatePermission(req)
	if !got.Allowed || got.Reason != ReasonAllowPersonalOwner {
		t.Fatalf("package EvaluatePermission = %+v, want allow_personal_owner", got)
	}

	if got := AccessLevelsFor(ResourceKnowledgeBase); len(got) != 2 || got[0] != AccessUse || got[1] != AccessEdit {
		t.Fatalf("knowledge base levels = %v, want [use edit]", got)
	}
	if got := DefaultAccessLevel; got == nil {
		t.Fatal("DefaultAccessLevel alias must be set")
	}
	if got := WorkspaceRolePermissionCodes(WorkspaceRoleViewer); len(got) == 0 {
		t.Fatal("viewer role codes must not be empty")
	}
}
