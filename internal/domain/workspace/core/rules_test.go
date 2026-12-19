package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

func TestDeriveTeamIdentifier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{name: "Acme Labs", want: "AL"},
		{name: "Engineering", want: "ENG"},
		{name: "123Engineering", want: "ENG"},
		{name: "研发中心", want: ""},
		{name: "  ---", want: ""},
		{name: "A very long multi word workspace name", want: "AVLMWWN"},
	}
	for _, tt := range tests {
		if got := core.DeriveTeamIdentifier(tt.name); got != tt.want {
			t.Errorf("DeriveTeamIdentifier(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestTeamIdentifierForName(t *testing.T) {
	t.Parallel()

	if got := core.TeamIdentifierForName("研发中心"); got != core.DefaultTeamIdentifier {
		t.Fatalf("TeamIdentifierForName fallback = %q, want %q", got, core.DefaultTeamIdentifier)
	}
	if got := core.TeamIdentifierForName("Acme Labs"); got != "AL" {
		t.Fatalf("TeamIdentifierForName derived = %q, want AL", got)
	}
}

func TestRoleRules(t *testing.T) {
	t.Parallel()

	for _, role := range []string{core.RoleAdmin, core.RoleMember, core.RoleViewer} {
		if !core.IsAssignableMemberRole(role) {
			t.Errorf("IsAssignableMemberRole(%q) = false, want true", role)
		}
	}
	if core.IsAssignableMemberRole(core.RoleOwner) {
		t.Error("owner must not be assignable through member writes")
	}
	if !core.IsBuiltInRole(core.RoleOwner) || core.IsBuiltInRole("custom") {
		t.Error("IsBuiltInRole mismatch")
	}
	if !core.IsManagerRole(core.RoleOwner) || !core.IsManagerRole(core.RoleAdmin) ||
		core.IsManagerRole(core.RoleMember) || core.IsManagerRole(core.RoleViewer) {
		t.Error("IsManagerRole mismatch")
	}
	if got := core.NormalizeActiveRole(core.RoleOwner, false); got != core.RoleAdmin {
		t.Fatalf("legacy owner normalization = %q, want admin", got)
	}
	if got := core.NormalizeActiveRole(core.RoleOwner, true); got != core.RoleOwner {
		t.Fatalf("primary owner normalization = %q, want owner", got)
	}
}

func TestIsWorkspaceSlugValid(t *testing.T) {
	t.Parallel()

	valid := []string{"abc", "a-b", "acme-labs", "a1-b2", "ab--c", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, slug := range valid {
		if !core.IsWorkspaceSlugValid(slug) {
			t.Errorf("IsWorkspaceSlugValid(%q) = false, want true", slug)
		}
	}
	invalid := []string{"", "ab", "Acme", "-abc", "abc-", "abc_def", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, slug := range invalid {
		if core.IsWorkspaceSlugValid(slug) {
			t.Errorf("IsWorkspaceSlugValid(%q) = true, want false", slug)
		}
	}
}
