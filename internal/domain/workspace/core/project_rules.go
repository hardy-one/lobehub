package core

import (
	"regexp"
	"strings"
)

const (
	// ProjectStatusBacklog is the schema default project status.
	ProjectStatusBacklog = "backlog"
	ProjectStatusActive  = "active"
	ProjectStatusPaused  = "paused"
	// ProjectStatusReviewing is entered through the completion review flow
	// rather than a direct status update.
	ProjectStatusReviewing = "reviewing"
	// ProjectStatusCompleted is settled by an accepted completion review.
	ProjectStatusCompleted = "completed"
	ProjectStatusCanceled  = "canceled"
	ProjectStatusArchived  = "archived"

	ProjectVisibilityPrivate = "private"
	ProjectVisibilityPublic  = "public"

	ProjectMemberRoleViewer = "viewer"
	ProjectMemberRoleMember = "member"
	ProjectMemberRoleAdmin  = "admin"

	ProjectWorkingDirectoryPermissionReadOnly  = "readOnly"
	ProjectWorkingDirectoryPermissionReadWrite = "readWrite"

	// ProjectIDPrefix mirrors idGenerator('projects').
	ProjectIDPrefix = "prj_"
	// ProjectIDSize is the random suffix length of a generated project id.
	ProjectIDSize = 12
	// ProjectIdentifierMin and ProjectIdentifierMax mirror
	// PROJECT_IDENTIFIER_REGEX / normalizeProjectIdentifier.
	ProjectIdentifierMin = 3
	ProjectIdentifierMax = 6
	// ProjectSlugMax mirrors the projectSlugInput zod max length.
	ProjectSlugMax = 100
	// ProjectNameMax mirrors the project name zod max length.
	ProjectNameMax = 255
)

var (
	projectIDPattern         = regexp.MustCompile(`^prj_[0-9A-Za-z]{12}$`)
	projectIdentifierPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{2,5}$`)
	projectSlugPattern       = regexp.MustCompile(`^[a-z0-9]+(?:[-_][a-z0-9]+)*$`)
)

// IsProjectStatus reports whether status is one of the frozen schema statuses.
func IsProjectStatus(status string) bool {
	switch status {
	case ProjectStatusBacklog, ProjectStatusActive, ProjectStatusPaused,
		ProjectStatusReviewing, ProjectStatusCompleted, ProjectStatusCanceled,
		ProjectStatusArchived:
		return true
	default:
		return false
	}
}

// IsDirectProjectStatusUpdate reports whether a direct UpdateProjectStatus
// call may name status. reviewing and completed belong to the completion
// review workflow and are rejected by the baseline updateStatus router schema.
func IsDirectProjectStatusUpdate(status string) bool {
	switch status {
	case ProjectStatusBacklog, ProjectStatusActive, ProjectStatusPaused,
		ProjectStatusCanceled, ProjectStatusArchived:
		return true
	default:
		return false
	}
}

// CanUpdateProjectStatus mirrors the guards in ProjectModel.updateStatus:
//   - the current project must not be awaiting review;
//   - a completed project can only move to archived;
//   - an archived completed project (completed_review_id still set) can only
//     move to archived until it is reopened through the review workflow.
func CanUpdateProjectStatus(current, next string, hasCompletedReview bool) bool {
	if !IsProjectStatus(current) || !IsDirectProjectStatusUpdate(next) {
		return false
	}
	if current == ProjectStatusReviewing {
		return false
	}
	if current == ProjectStatusCompleted && next != ProjectStatusArchived {
		return false
	}
	if hasCompletedReview && next != ProjectStatusArchived {
		return false
	}
	return true
}

// IsProjectVisibility reports whether visibility is a supported project
// visibility value.
func IsProjectVisibility(visibility string) bool {
	return visibility == ProjectVisibilityPrivate || visibility == ProjectVisibilityPublic
}

// CanReadProject mirrors the project visibility branch of buildWorkspaceWhere:
// public projects are visible to the whole scope; private projects only to
// their creator. Callers enforce workspace membership or personal ownership
// separately.
func CanReadProject(visibility, ownerUserID, actorUserID string) bool {
	if visibility == ProjectVisibilityPublic {
		return true
	}
	return ownerUserID == actorUserID
}

// IsProjectMemberRole reports whether role is an assignable project member
// override role (viewer, member or admin).
func IsProjectMemberRole(role string) bool {
	switch role {
	case ProjectMemberRoleViewer, ProjectMemberRoleMember, ProjectMemberRoleAdmin:
		return true
	default:
		return false
	}
}

// ResolveProjectRole mirrors resolveProjectReviewRole: a project member
// override wins over the workspace role, and owner/admin labels resolve to
// admin. Unsupported roles resolve to "" (no project access).
func ResolveProjectRole(workspaceRole, overrideRole string) string {
	role := workspaceRole
	if overrideRole != "" {
		role = overrideRole
	}
	switch role {
	case RoleOwner, RoleAdmin:
		return ProjectMemberRoleAdmin
	case ProjectMemberRoleMember, ProjectMemberRoleViewer:
		return role
	default:
		return ""
	}
}

// CanEditProjects reports whether a normalized active workspace role may
// create, update, change status of, or delete workspace projects. Viewers are
// read-only; owner, admin and member may edit projects visible to them.
func CanEditProjects(normalizedWorkspaceRole string) bool {
	return normalizedWorkspaceRole == RoleOwner ||
		normalizedWorkspaceRole == RoleAdmin ||
		normalizedWorkspaceRole == RoleMember
}

// CanManageProjectMembers reports whether the actor may manage project member
// overrides for a workspace project: the project creator or an active
// workspace Admin/Owner (baseline ProjectModel.membersManageable with
// canManageAllMembers).
func CanManageProjectMembers(ownerUserID, actorUserID, normalizedWorkspaceRole string) bool {
	if ownerUserID == actorUserID {
		return true
	}
	return IsManagerRole(normalizedWorkspaceRole)
}

// IsProjectWorkingDirectoryPermission reports whether permission is one of the
// frozen schema permission values.
func IsProjectWorkingDirectoryPermission(permission string) bool {
	return permission == ProjectWorkingDirectoryPermissionReadOnly ||
		permission == ProjectWorkingDirectoryPermissionReadWrite
}

// IsProjectIdentifierLengthValid mirrors normalizeProjectIdentifier's 3-6
// character bound.
func IsProjectIdentifierLengthValid(identifier string) bool {
	return len(identifier) >= ProjectIdentifierMin && len(identifier) <= ProjectIdentifierMax
}

// NormalizeProjectIdentifier trims and upper-cases an identifier, mirroring
// normalizeProjectIdentifier.
func NormalizeProjectIdentifier(identifier string) string {
	return strings.ToUpper(strings.TrimSpace(identifier))
}

// IsProjectIdentifierFormatValid mirrors the API zod regex
// PROJECT_IDENTIFIER_REGEX over an already-normalized identifier.
func IsProjectIdentifierFormatValid(identifier string) bool {
	return projectIdentifierPattern.MatchString(identifier)
}

// IsProjectIDValid mirrors PROJECT_ID_REGEX for caller-reserved project ids.
func IsProjectIDValid(id string) bool {
	return projectIDPattern.MatchString(id)
}

// IsProjectSlugValid mirrors the project slug zod schema: lower-case
// alphanumeric segments separated by single hyphen or underscore, at most 100
// characters.
func IsProjectSlugValid(slug string) bool {
	if len(slug) == 0 || len(slug) > ProjectSlugMax {
		return false
	}
	return projectSlugPattern.MatchString(slug)
}
