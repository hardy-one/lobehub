package core

import "testing"

func TestProjectValidationRules(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"prj_abc123DEF456", "prj_000000000000"} {
		if !IsProjectIDValid(id) {
			t.Errorf("IsProjectIDValid(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"", "prj_short", "prj_abc123DEF4567", "bad_abc123DEF456"} {
		if IsProjectIDValid(id) {
			t.Errorf("IsProjectIDValid(%q) = true, want false", id)
		}
	}
	for _, identifier := range []string{"LOBE", "ABC123", "A1B"} {
		if !IsProjectIdentifierFormatValid(identifier) || !IsProjectIdentifierLengthValid(identifier) {
			t.Errorf("identifier %q should be valid", identifier)
		}
	}
	for _, identifier := range []string{"AB", "ABCDEFG", "1ABC", "AB-C", ""} {
		if IsProjectIdentifierFormatValid(identifier) {
			t.Errorf("IsProjectIdentifierFormatValid(%q) = true, want false", identifier)
		}
	}
	if got := NormalizeProjectIdentifier("  lobe  "); got != "LOBE" {
		t.Fatalf("NormalizeProjectIdentifier = %q, want LOBE", got)
	}
	for _, slug := range []string{"acme", "acme-labs", "a_b-c9"} {
		if !IsProjectSlugValid(slug) {
			t.Errorf("slug %q should be valid", slug)
		}
	}
	for _, slug := range []string{"", "Acme", "-acme", "acme-", "a--b", "a/b", string(make([]byte, 101))} {
		if IsProjectSlugValid(slug) {
			t.Errorf("slug %q should be invalid", slug)
		}
	}
}

func TestProjectStatusAndRoleRules(t *testing.T) {
	t.Parallel()

	for _, status := range []string{
		ProjectStatusBacklog, ProjectStatusActive, ProjectStatusPaused,
		ProjectStatusReviewing, ProjectStatusCompleted, ProjectStatusCanceled,
		ProjectStatusArchived,
	} {
		if !IsProjectStatus(status) {
			t.Errorf("IsProjectStatus(%q) = false", status)
		}
	}
	if IsProjectStatus("unknown") {
		t.Fatal("unknown status accepted")
	}
	if IsDirectProjectStatusUpdate(ProjectStatusReviewing) || IsDirectProjectStatusUpdate(ProjectStatusCompleted) {
		t.Fatal("reviewing/completed must not be direct updates")
	}
	if !CanUpdateProjectStatus(ProjectStatusBacklog, ProjectStatusActive, false) {
		t.Fatal("backlog -> active should be allowed")
	}
	if CanUpdateProjectStatus(ProjectStatusReviewing, ProjectStatusActive, false) {
		t.Fatal("reviewing -> active should be rejected")
	}
	if CanUpdateProjectStatus(ProjectStatusCompleted, ProjectStatusActive, true) {
		t.Fatal("completed -> active should be rejected")
	}
	if !CanUpdateProjectStatus(ProjectStatusCompleted, ProjectStatusArchived, true) {
		t.Fatal("completed -> archived should be allowed")
	}
	if CanUpdateProjectStatus(ProjectStatusArchived, ProjectStatusActive, true) {
		t.Fatal("archived with completed review -> active should be rejected")
	}
	if !CanUpdateProjectStatus(ProjectStatusArchived, ProjectStatusArchived, true) {
		t.Fatal("archived -> archived should be allowed")
	}
	if CanUpdateProjectStatus(ProjectStatusActive, ProjectStatusCompleted, false) {
		t.Fatal("completed must not be a direct update")
	}

	if !CanReadProject(ProjectVisibilityPublic, "creator", "other") ||
		CanReadProject(ProjectVisibilityPrivate, "creator", "other") ||
		!CanReadProject(ProjectVisibilityPrivate, "creator", "creator") {
		t.Fatal("visibility rule mismatch")
	}
	if !CanEditProjects("owner") || !CanEditProjects("admin") || !CanEditProjects("member") || CanEditProjects("viewer") {
		t.Fatal("workspace edit permission mismatch")
	}
	if !CanManageProjectMembers("creator", "creator", "viewer") ||
		!CanManageProjectMembers("creator", "other", "owner") ||
		!CanManageProjectMembers("creator", "other", "admin") ||
		CanManageProjectMembers("creator", "other", "member") {
		t.Fatal("project member management permission mismatch")
	}
	if got := ResolveProjectRole("owner", ""); got != ProjectMemberRoleAdmin {
		t.Fatalf("owner resolves to %q", got)
	}
	if got := ResolveProjectRole("admin", "viewer"); got != ProjectMemberRoleViewer {
		t.Fatalf("override viewer resolves to %q", got)
	}
	if got := ResolveProjectRole("member", "admin"); got != ProjectMemberRoleAdmin {
		t.Fatalf("override admin resolves to %q", got)
	}
	if got := ResolveProjectRole("unknown", ""); got != "" {
		t.Fatalf("unknown role resolves to %q", got)
	}
	if !IsProjectVisibleValueForTest() {
		t.Fatal("visibility validation mismatch")
	}
	if IsProjectMemberRole("owner") || !IsProjectMemberRole("viewer") {
		t.Fatal("project member role validation mismatch")
	}
	if !IsProjectWorkingDirectoryPermission("readOnly") ||
		!IsProjectWorkingDirectoryPermission("readWrite") ||
		IsProjectWorkingDirectoryPermission("write") {
		t.Fatal("working directory permission validation mismatch")
	}
}

func IsProjectVisibleValueForTest() bool {
	return IsProjectVisibility("public") && IsProjectVisibility("private") && !IsProjectVisibility("shared")
}
