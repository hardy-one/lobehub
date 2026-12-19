package core

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Agent visibility values mirror packages/database/src/schemas/agent.ts
// (AGENT_VISIBILITY). `owner` is a legacy private-scoped value still accepted
// by the baseline ownership predicate and treated as creator-only.
const (
	AgentVisibilityPrivate = "private"
	AgentVisibilityPublic  = "public"
	AgentVisibilityOwner   = "owner"
)

// Workspace roles mirror workspace_members.role.
const (
	WorkspaceRoleOwner  = "owner"
	WorkspaceRoleAdmin  = "admin"
	WorkspaceRoleMember = "member"
	WorkspaceRoleViewer = "viewer"
)

// Builtin agent slugs mirror packages/builtin-agents/src/types.ts. Builtin
// rows cannot be deleted, change visibility, or be renamed away from their
// slug; user input must not claim a reserved slug at rename time.
const (
	InboxAgentSlug             = "inbox"
	PlatformAgentSlugPrefix    = "platform:"
	MaxAgentSlugLength         = 100
	MaxAgentTitleLength        = 255
	MaxAgentNameLength         = 255
	MaxAgentDescriptionLength  = 1000
	DefaultAgentVisibility     = AgentVisibilityPublic
	DefaultWorkspacePolicyName = "member"
)

var builtinAgentSlugs = map[string]struct{}{
	"agent-builder":               {},
	"group-agent-builder":         {},
	"group-supervisor":            {},
	"inbox":                       {},
	"nightly-review":              {},
	"onboarding-understanding":    {},
	"onboarding-task-recommender": {},
	"page-agent":                  {},
	"self-feedback-intent":        {},
	"self-reflection":             {},
	"skill-management":            {},
	"task-agent":                  {},
	"verify-agent":                {},
	"web-onboarding":              {},
}

// ValidationError is a caller-safe validation failure. Field and Reason are
// fixed English fragments; they never contain SQL or bound values.
type ValidationError struct {
	Field  string
	Reason string
}

// Error implements error.
func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	if e.Field == "" {
		return e.Reason
	}
	return fmt.Sprintf("%s %s", e.Field, e.Reason)
}

func validationErr(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason}
}

// IsBuiltinAgentSlug reports whether slug is one of the product's builtin
// slugs (BUILTIN_AGENT_SLUGS).
func IsBuiltinAgentSlug(slug string) bool {
	_, ok := builtinAgentSlugs[slug]
	return ok
}

// IsReservedAgentSlug mirrors RESERVED_AGENT_SLUGS, which is exactly the
// builtin slug set.
func IsReservedAgentSlug(slug string) bool {
	return IsBuiltinAgentSlug(slug)
}

// IsPlatformAgentSlug mirrors isPlatformAgentSlug: `platform:<id>` with a
// non-empty id.
func IsPlatformAgentSlug(slug string) bool {
	if !strings.HasPrefix(slug, PlatformAgentSlugPrefix) {
		return false
	}
	return len(slug) > len(PlatformAgentSlugPrefix)
}

// IsInboxSlug reports whether slug is the product inbox agent's slug.
func IsInboxSlug(slug string) bool {
	return slug == InboxAgentSlug
}

// NormalizeAgentSlug lowercases and trims a caller-supplied slug, matching
// AgentModel.updateSlug.
func NormalizeAgentSlug(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// ValidateAgentID rejects blank agent identifiers.
func ValidateAgentID(id string) error {
	if strings.TrimSpace(id) == "" {
		return validationErr("agentId", "is required")
	}
	return nil
}

// ValidateAgentSlug checks a rename target against the baseline
// AGENT_SLUG_PATTERN and varchar(100) column. The caller normalizes first.
func ValidateAgentSlug(slug string) error {
	if slug == "" {
		return validationErr("slug", "is required")
	}
	if utf8.RuneCountInString(slug) > MaxAgentSlugLength {
		return validationErr("slug", fmt.Sprintf("must be at most %d characters", MaxAgentSlugLength))
	}
	if !isLowerAlphaNumericHyphenSlug(slug) {
		return validationErr("slug", "must contain only lowercase letters, numbers and single hyphens")
	}
	return nil
}

func isLowerAlphaNumericHyphenSlug(value string) bool {
	if value == "" {
		return false
	}
	prevHyphen := true
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			prevHyphen = false
		case r == '-':
			if prevHyphen {
				return false
			}
			prevHyphen = true
		default:
			return false
		}
	}
	return !prevHyphen
}

// ValidateCreateAgentSlug checks the column length for a create-time slug;
// create does not enforce the rename pattern in the baseline, so only the
// varchar(100) limit is enforced here.
func ValidateCreateAgentSlug(slug string) error {
	if utf8.RuneCountInString(slug) > MaxAgentSlugLength {
		return validationErr("slug", fmt.Sprintf("must be at most %d characters", MaxAgentSlugLength))
	}
	return nil
}

// ValidateOptionalStringLength enforces a varchar cap on a nullable string.
func ValidateOptionalStringLength(field string, value *string, maxLength int) error {
	if value == nil {
		return nil
	}
	if utf8.RuneCountInString(*value) > maxLength {
		return validationErr(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return nil
}

// ValidateAgentTitle enforces varchar(255).
func ValidateAgentTitle(value *string) error {
	return ValidateOptionalStringLength("title", value, MaxAgentTitleLength)
}

// ValidateAgentName enforces varchar(255).
func ValidateAgentName(value *string) error {
	return ValidateOptionalStringLength("name", value, MaxAgentNameLength)
}

// ValidateAgentDescription enforces varchar(1000).
func ValidateAgentDescription(value *string) error {
	return ValidateOptionalStringLength("description", value, MaxAgentDescriptionLength)
}

// ValidateAgentVisibility validates private/public.
func ValidateAgentVisibility(value string) error {
	switch value {
	case AgentVisibilityPrivate, AgentVisibilityPublic:
		return nil
	default:
		return validationErr("visibility", "must be private or public")
	}
}

// ApplyWorkspaceAgencyDefaults mirrors withWorkspaceSelectionPolicyDefaults:
// new workspace agents persist the selection policy defaults explicitly
// instead of relying on the legacy missing-value fallbacks. The input map is
// copied; existing keys win.
func ApplyWorkspaceAgencyDefaults(agencyConfig map[string]any) map[string]any {
	merged := map[string]any{
		"executionTargetSelectionPolicy": DefaultWorkspacePolicyName,
		"modelSelectionPolicy":           DefaultWorkspacePolicyName,
		"topicSharePolicy":               DefaultWorkspacePolicyName,
	}
	for key, value := range agencyConfig {
		merged[key] = value
	}
	return merged
}

// IsActiveWorkspaceRole reports whether role is one of the four built-in roles.
func IsActiveWorkspaceRole(role string) bool {
	switch role {
	case WorkspaceRoleOwner, WorkspaceRoleAdmin, WorkspaceRoleMember, WorkspaceRoleViewer:
		return true
	default:
		return false
	}
}

// CanWriteWorkspace reports whether an active workspace member may perform
// member-level writes (every built-in role except viewer).
func CanWriteWorkspace(role string) bool {
	return IsActiveWorkspaceRole(role) && role != WorkspaceRoleViewer
}

// CanEditAgent is the coarse-grained edit rule for agent mutation and
// account writes. The creator always owns their row; workspace owners and
// admins may also curate other members' visible agents. Resource-permission
// ACL entries (agent:update) are not modelled in this layer, so members other
// than the creator are denied.
func CanEditAgent(role, actorUserID, creatorUserID string) bool {
	if actorUserID == "" {
		return false
	}
	if actorUserID == creatorUserID {
		return true
	}
	switch role {
	case WorkspaceRoleOwner, WorkspaceRoleAdmin:
		return true
	default:
		return false
	}
}

// CanDeleteAgent mirrors the coarse delete authority: the creator, or a
// workspace owner/admin deleting a visible (non-private-to-someone-else) row.
func CanDeleteAgent(role, actorUserID, creatorUserID string) bool {
	return CanEditAgent(role, actorUserID, creatorUserID)
}

// CanChangeAgentVisibility mirrors the baseline visibility rules: only the
// agent's creator may publish a private agent or pull a published agent back
// to private. Builtin slugs and personal agents are rejected by the app layer.
func CanChangeAgentVisibility(actorUserID, creatorUserID string) bool {
	return actorUserID != "" && actorUserID == creatorUserID
}

// IsTrashed reports whether the agents.is_deleted column marks a row as
// trashed (only rows in the recycle bin are stamped true; live rows leave it
// NULL).
func IsTrashed(isDeleted *bool) bool {
	return isDeleted != nil && *isDeleted
}
