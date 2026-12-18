package core

import (
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func roleCodes(rawRole string, primary bool) []string {
	return ResolveWorkspacePermissionCodes(rawRole, primary, nil, testNow)
}

func actorFor(userID, rawRole string, primary bool) Actor {
	return Actor{UserID: userID, PermissionCodes: roleCodes(rawRole, primary)}
}

// activeRequest builds a team-workspace request for an active member.
func activeRequest(userID, rawRole string, primary bool, resource ResourceMeta, action Action) PermissionRequest {
	return PermissionRequest{
		Actor: actorFor(userID, rawRole, primary),
		Workspace: WorkspaceContext{
			WorkspaceID: resource.WorkspaceID,
			Membership: WorkspaceMembership{
				State:          MembershipStateActive,
				RawRole:        rawRole,
				IsPrimaryOwner: primary,
			},
		},
		Resource: resource,
		Action:   action,
	}
}

func teamResource(resourceType ResourceType, owner string) ResourceMeta {
	return ResourceMeta{
		Type:        resourceType,
		OwnerID:     owner,
		WorkspaceID: "ws-1",
		Visibility:  VisibilityPublic,
	}
}

func levelPtr(level AccessLevel) *AccessLevel {
	return &level
}

func assertDecision(
	t *testing.T,
	got PermissionDecision,
	allowed bool,
	reason ReasonCode,
	required AccessLevel,
	effective AccessLevel,
) {
	t.Helper()
	if got.Allowed != allowed {
		t.Fatalf("Allowed = %v, want %v (decision=%+v)", got.Allowed, allowed, got)
	}
	if got.Reason != reason {
		t.Fatalf("Reason = %q, want %q (decision=%+v)", got.Reason, reason, got)
	}
	if got.RequiredAccessLevel != required {
		t.Fatalf("RequiredAccessLevel = %q, want %q (decision=%+v)", got.RequiredAccessLevel, required, got)
	}
	if got.EffectiveAccessLevel != effective {
		t.Fatalf("EffectiveAccessLevel = %q, want %q (decision=%+v)", got.EffectiveAccessLevel, effective, got)
	}
}
