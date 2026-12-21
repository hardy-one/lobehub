package core_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

func TestProjectCompletionAndBindingRules(t *testing.T) {
	if !core.CanRequestProjectCompletion(core.ProjectStatusActive) ||
		!core.CanRequestProjectCompletion(core.ProjectStatusPaused) {
		t.Fatal("active/paused should be requestable")
	}
	for _, status := range []string{
		core.ProjectStatusBacklog, core.ProjectStatusReviewing,
		core.ProjectStatusCompleted, core.ProjectStatusCanceled,
		core.ProjectStatusArchived, "bogus",
	} {
		if core.CanRequestProjectCompletion(status) {
			t.Errorf("CanRequestProjectCompletion(%q) = true", status)
		}
	}

	if !core.CanReopenProject(core.ProjectStatusCompleted, true) ||
		!core.CanReopenProject(core.ProjectStatusArchived, true) {
		t.Fatal("completed/archived with review should reopen")
	}
	if core.CanReopenProject(core.ProjectStatusCompleted, false) ||
		core.CanReopenProject(core.ProjectStatusActive, true) {
		t.Fatal("reopen guards failed")
	}

	if !core.CanWriteProjectContent(core.ProjectMemberRoleAdmin) ||
		!core.CanWriteProjectContent(core.ProjectMemberRoleMember) ||
		core.CanWriteProjectContent(core.ProjectMemberRoleViewer) ||
		core.CanWriteProjectContent("") {
		t.Fatal("project content write role rules failed")
	}

	if !core.CanManageProjectBindings("other", "actor", core.ProjectMemberRoleAdmin) ||
		!core.CanManageProjectBindings("actor", "actor", core.ProjectMemberRoleMember) ||
		core.CanManageProjectBindings("other", "actor", core.ProjectMemberRoleMember) ||
		core.CanManageProjectBindings("actor", "actor", core.ProjectMemberRoleViewer) {
		t.Fatal("project binding management rules failed")
	}

	if !core.IsProjectCompletionDecision("accepted") ||
		!core.IsProjectCompletionDecision("rejected") ||
		core.IsProjectCompletionDecision("approved") {
		t.Fatal("completion decision validation failed")
	}
	if !core.IsProjectSiteIDValid("psite_AbCdEf123456") ||
		core.IsProjectSiteIDValid("psite_short") ||
		core.IsProjectSiteIDValid("prj_AbCdEf123456") {
		t.Fatal("site id format validation failed")
	}
	blank := "  "
	if got := core.NormalizeOptionalBindingText(&blank); got != nil {
		t.Fatalf("blank binding text = %#v, want nil", got)
	}
	value := "  lead  "
	if got := core.NormalizeOptionalBindingText(&value); got == nil || *got != "lead" {
		t.Fatalf("trimmed binding text = %#v", got)
	}
}
