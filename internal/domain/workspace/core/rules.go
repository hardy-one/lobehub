package core

import (
	"regexp"
	"strings"
)

const (
	// RoleOwner is the unique primary workspace owner role.
	RoleOwner = "owner"
	// RoleAdmin may manage workspace members and configuration.
	RoleAdmin = "admin"
	// RoleMember is the default member role.
	RoleMember = "member"
	// RoleViewer is the read-only workspace member role.
	RoleViewer = "viewer"

	// DefaultTeamIdentifier mirrors DEFAULT_TEAM_IDENTIFIER in
	// packages/database/src/models/workspaceTeam.ts.
	DefaultTeamIdentifier = "TEAM"
	// MaxTeamIdentifierLength mirrors the slice(0, 7) in
	// deriveTeamIdentifier.
	MaxTeamIdentifierLength = 7

	// WorkspaceSlugMin mirrors WORKSPACE_SLUG_MIN in
	// packages/const/src/workspace.ts.
	WorkspaceSlugMin = 3
	// WorkspaceSlugMax mirrors WORKSPACE_SLUG_MAX in
	// packages/const/src/workspace.ts.
	WorkspaceSlugMax = 32
)

var workspaceSlugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// IsWorkspaceSlugValid mirrors isWorkspaceSlugFormatValid plus the length
// bounds used by the workspace router schema. The store persists what the
// database accepts (varchar(100)); route/API layers apply this format rule.
func IsWorkspaceSlugValid(slug string) bool {
	if len(slug) < WorkspaceSlugMin || len(slug) > WorkspaceSlugMax {
		return false
	}
	return workspaceSlugPattern.MatchString(slug)
}

// IsAssignableMemberRole reports whether role may be passed to AddMember,
// UpdateMemberRole, or RestoreRemovedMember. The owner role changes only
// through primary-ownership transfer.
func IsAssignableMemberRole(role string) bool {
	switch role {
	case RoleAdmin, RoleMember, RoleViewer:
		return true
	default:
		return false
	}
}

// IsBuiltInRole reports whether role is one of the built-in membership roles.
func IsBuiltInRole(role string) bool {
	return role == RoleOwner || IsAssignableMemberRole(role)
}

// IsManagerRole reports whether a normalized active role may manage
// workspace membership and configuration.
func IsManagerRole(role string) bool {
	return role == RoleOwner || role == RoleAdmin
}

// IsEditorRole reports whether a normalized active role may write workspace
// content such as tasks and labels. Viewers keep read-only access.
func IsEditorRole(role string) bool {
	switch role {
	case RoleOwner, RoleAdmin, RoleMember:
		return true
	default:
		return false
	}
}

// NormalizeActiveRole mirrors getActiveWorkspaceMembershipRole: an "owner"
// label that is not bound to workspaces.primary_owner_id is a legacy
// co-owner label and counts as Admin everywhere.
func NormalizeActiveRole(role string, isPrimaryOwner bool) string {
	if role == RoleOwner && !isPrimaryOwner {
		return RoleAdmin
	}
	return role
}

// DeriveTeamIdentifier mirrors deriveTeamIdentifier in
// packages/database/src/models/workspaceTeam.ts:
//
//   - uppercase, drop everything before the first A-Z
//   - split on non-alphanumeric separators
//   - use initials for multi-word names, otherwise the first three chars
//   - cap at MaxTeamIdentifierLength
//
// An empty result means the caller falls back to DefaultTeamIdentifier.
func DeriveTeamIdentifier(name string) string {
	upper := strings.ToUpper(name)

	start := 0
	for start < len(upper) && !isUpperLetter(upper[start]) {
		start++
	}
	if start == len(upper) {
		return ""
	}

	remainder := upper[start:]
	words := make([]string, 0, 4)
	wordStart := -1
	for i := 0; i <= len(remainder); i++ {
		valid := i < len(remainder) && isAlphaNumeric(remainder[i])
		if valid && wordStart == -1 {
			wordStart = i
		}
		if !valid && wordStart != -1 {
			words = append(words, remainder[wordStart:i])
			wordStart = -1
		}
	}
	if len(words) == 0 {
		return ""
	}

	var raw string
	if len(words) > 1 {
		var builder strings.Builder
		for _, word := range words {
			builder.WriteByte(word[0])
		}
		raw = builder.String()
	} else {
		raw = words[0]
		if len(raw) > 3 {
			raw = raw[:3]
		}
	}
	if len(raw) > MaxTeamIdentifierLength {
		raw = raw[:MaxTeamIdentifierLength]
	}
	return raw
}

// TeamIdentifierForName derives a team identifier and falls back to
// DefaultTeamIdentifier for names without usable Latin characters.
func TeamIdentifierForName(name string) string {
	if identifier := DeriveTeamIdentifier(name); identifier != "" {
		return identifier
	}
	return DefaultTeamIdentifier
}

func isUpperLetter(value byte) bool {
	return value >= 'A' && value <= 'Z'
}

func isAlphaNumeric(value byte) bool {
	return isUpperLetter(value) || (value >= '0' && value <= '9')
}
