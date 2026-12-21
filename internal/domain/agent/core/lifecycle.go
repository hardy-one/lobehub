package core

import (
	"strings"
	"time"
)

// Recycle-bin constants mirror packages/const/src/trash.ts and the trash
// registry's resource type literals.
const (
	TrashResourceTypeAgent   = "agent"
	TrashResourceTypeTopic   = "topic"
	TrashResourceTypeMessage = "message"

	TrashRetentionDays = 30
	TrashRetention     = TrashRetentionDays * 24 * time.Hour

	AgentCopyTitleSuffix  = " (Copy)"
	DefaultAgentCopyTitle = "Copy"

	MaxTransferAgents = 100

	DefaultTaskIdentifierPrefix = "T"

	GroupRoleSupervisor = "supervisor"
)

// TrashExpiresAt mirrors TrashModel.registerMany: a root deleted at deletedAt
// expires after the 30-day retention window.
func TrashExpiresAt(deletedAt time.Time) time.Time {
	return deletedAt.Add(TrashRetention)
}

func firstNonBlank(values ...*string) *string {
	for _, value := range values {
		if value == nil {
			continue
		}
		trimmed := strings.TrimSpace(*value)
		if trimmed != "" {
			return &trimmed
		}
	}
	return nil
}

// AgentTrashTitle mirrors agentDisplayName: the personal name wins over the
// role title and blank values are treated as absent. A row with neither has
// no registry title.
func AgentTrashTitle(name, title *string) *string {
	return firstNonBlank(name, title)
}

// CopyAgentTitle mirrors AgentModel.duplicate's title rule: an explicit
// non-empty newTitle wins, otherwise a non-empty source title gets the
// " (Copy)" suffix, otherwise the copy is titled "Copy".
func CopyAgentTitle(sourceTitle *string, requested *string) string {
	if requested != nil && *requested != "" {
		return *requested
	}
	if sourceTitle != nil && *sourceTitle != "" {
		return *sourceTitle + AgentCopyTitleSuffix
	}
	return DefaultAgentCopyTitle
}

// CanTransferAgent mirrors the baseline transfer authority: in workspace
// scope the creator may always transfer their own agent, while the workspace
// primary owner may move another member's shared (non-private) agent.
// Private rows stay creator-only even for the primary owner.
func CanTransferAgent(actorUserID, creatorUserID, visibility string, primaryOwner bool) bool {
	if strings.TrimSpace(actorUserID) == "" {
		return false
	}
	if actorUserID == creatorUserID {
		return true
	}
	if !primaryOwner {
		return false
	}
	return visibility != AgentVisibilityPrivate && visibility != AgentVisibilityOwner
}

// CanManageTrash reports whether a workspace role may manage another
// member's public recycle-bin roots (workspace owners and admins).
func CanManageTrash(role string) bool {
	return role == WorkspaceRoleOwner || role == WorkspaceRoleAdmin
}

// IsOwnedGroupMembership mirrors resolveGroupMembershipType without a DB
// lookup: a supervisor row, or a virtual member's row, binds the agent's
// lifecycle to the group unless the agent carries a reserved builtin slug.
func IsOwnedGroupMembership(role string, virtual bool, slug string) bool {
	if slug != "" && IsBuiltinAgentSlug(slug) {
		return false
	}
	return role == GroupRoleSupervisor || virtual
}

// ValidateTransferIDs validates and de-duplicates a transfer batch while
// preserving request order.
func ValidateTransferIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, validationErr("agentIds", "must contain at least one agent id")
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, validationErr("agentIds", "must not contain a blank id")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) > MaxTransferAgents {
		return nil, validationErr("agentIds", "must contain at most 100 agents")
	}
	return unique, nil
}
