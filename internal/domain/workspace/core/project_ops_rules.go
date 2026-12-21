package core

import (
	"regexp"
	"strings"
)

const (
	// ProjectCompletionDecisionAccepted marks a human acceptance of the
	// project's completion criteria.
	ProjectCompletionDecisionAccepted = "accepted"
	// ProjectCompletionDecisionRejected marks a rejection that sends the project
	// back to active.
	ProjectCompletionDecisionRejected = "rejected"

	// ProjectSiteIDPrefix mirrors idGenerator('projectSites').
	ProjectSiteIDPrefix = "psite_"
	// ProjectSiteIDSize is the random suffix length of a generated site id.
	ProjectSiteIDSize = 12
	// ProjectSiteNameMax mirrors the zod varchar(255) name limit.
	ProjectSiteNameMax = 255
	// ProjectSiteOriginsMax mirrors the baseline site origins array limit.
	ProjectSiteOriginsMax = 20
	// ProjectSiteOriginMaxLength mirrors the baseline per-origin string limit.
	ProjectSiteOriginMaxLength = 512

	// ProjectBindingRoleMax mirrors the baseline project agent/chat group role
	// zod max length.
	ProjectBindingRoleMax = 100
	// ProjectBindingResponsibilityMax mirrors the baseline responsibility zod
	// max length.
	ProjectBindingResponsibilityMax = 1000
)

var projectSiteIDPattern = regexp.MustCompile(`^psite_[0-9A-Za-z]{12}$`)

// IsProjectCompletionDecision reports whether decision is an accepted
// completion review decision.
func IsProjectCompletionDecision(decision string) bool {
	return decision == ProjectCompletionDecisionAccepted ||
		decision == ProjectCompletionDecisionRejected
}

// IsProjectSiteIDValid mirrors the generated psite_<12> id format for
// caller-reserved site ids.
func IsProjectSiteIDValid(id string) bool {
	return projectSiteIDPattern.MatchString(id)
}

// CanRequestProjectCompletion mirrors ProjectModel.requestCompletion: only an
// active or paused project can move into reviewing.
func CanRequestProjectCompletion(status string) bool {
	return status == ProjectStatusActive || status == ProjectStatusPaused
}

// CanReopenProject mirrors ProjectModel.reopen: a completed or archived
// project with a recorded completion review can be reopened to active.
func CanReopenProject(status string, hasCompletedReview bool) bool {
	if !hasCompletedReview {
		return false
	}
	return status == ProjectStatusCompleted || status == ProjectStatusArchived
}

// CanWriteProjectContent reports whether an effective project role may create,
// update or delete project sites and completion reviews. Project members and
// admins may write; viewers stay read-only.
func CanWriteProjectContent(effectiveRole string) bool {
	return effectiveRole == ProjectMemberRoleAdmin ||
		effectiveRole == ProjectMemberRoleMember
}

// CanManageProjectBindings reports whether an effective project role may
// manage project agent/chat-group bindings: project admins always may, and the
// project creator may while holding a non-viewer role.
func CanManageProjectBindings(
	ownerUserID string,
	actorUserID string,
	effectiveRole string,
) bool {
	if effectiveRole == "" || effectiveRole == ProjectMemberRoleViewer {
		return false
	}
	if effectiveRole == ProjectMemberRoleAdmin {
		return true
	}
	return ownerUserID != "" && ownerUserID == actorUserID
}

// NormalizeOptionalBindingText trims nullable role/responsibility text and
// stores blank values as SQL NULL.
func NormalizeOptionalBindingText(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
