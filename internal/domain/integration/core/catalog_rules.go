package core

import (
	"fmt"
	"strings"
)

// Installed plugin constants mirror packages/database/src/schemas/connector.ts
// and the legacy user_installed_plugins table.
const (
	PluginTypePlugin       = "plugin"
	PluginTypeCustomPlugin = "customPlugin"

	PluginSourceAgentEval = "agent-eval"

	MaxPluginSourceLength = 255

	DefaultCatalogListLimit = 50
	MaxCatalogListLimit     = 200
)

// Skill registry constants mirror packages/types/src/skill/index.ts and the
// public.agent_skills / agent_skill_versions / agent_skill_bindings schema.
const (
	SkillSourceBuiltin = "builtin"
	SkillSourceMarket  = "market"
	SkillSourceUser    = "user"

	SkillVisibilityPrivate = "private"
	SkillVisibilityPublic  = "public"

	SkillVersionPolicyLatest = "latest"
	SkillVersionPolicyPinned = "pinned"

	AgentSkillIdentifierPrefix = "agent-skills:"

	MaxAgentSkillNameLength = 80
)

// ValidatePluginIdentifier enforces the baseline non-empty identifier.
func ValidatePluginIdentifier(identifier string) error {
	if strings.TrimSpace(identifier) == "" {
		return validationErr("identifier", "is required")
	}
	return nil
}

// ValidatePluginType validates plugin / customPlugin.
func ValidatePluginType(value string) error {
	switch value {
	case PluginTypePlugin, PluginTypeCustomPlugin:
		return nil
	default:
		return validationErr("type", "must be plugin or customPlugin")
	}
}

// ValidateOptionalPluginSource enforces the varchar(255) source column when a
// source is supplied.
func ValidateOptionalPluginSource(source *string) error {
	if source == nil {
		return nil
	}
	if len(*source) > MaxPluginSourceLength {
		return validationErr("source", fmt.Sprintf("must be at most %d characters", MaxPluginSourceLength))
	}
	return nil
}

// ValidateListPagination applies the shared default/max list page size and
// rejects negative limits or offsets.
func ValidateListPagination(limit, offset int) (int, int, error) {
	if limit == 0 {
		limit = DefaultCatalogListLimit
	}
	if limit < 0 {
		return 0, 0, validationErr("limit", "must not be negative")
	}
	if limit > MaxCatalogListLimit {
		return 0, 0, validationErr("limit", fmt.Sprintf("must be at most %d", MaxCatalogListLimit))
	}
	if offset < 0 {
		return 0, 0, validationErr("offset", "must not be negative")
	}
	return limit, offset, nil
}

// PluginEnabled derives the reported enabled flag from settings.enabled. The
// legacy user_installed_plugins table has no enabled column, so an unset or
// non-boolean value defaults to true.
func PluginEnabled(settings map[string]any) bool {
	if settings == nil {
		return true
	}
	value, ok := settings["enabled"].(bool)
	if !ok {
		return true
	}
	return value
}

// SetPluginEnabled returns a shallow copy of settings with enabled merged in.
func SetPluginEnabled(settings map[string]any, enabled bool) map[string]any {
	merged := make(map[string]any, len(settings)+1)
	for key, value := range settings {
		merged[key] = value
	}
	merged["enabled"] = enabled
	return merged
}

// MergeServerComposioParams mirrors apps/server/src/routers/lambda/plugin.ts
// withServerComposio: customParams.composio is server-owned. Client input
// drops its own block; a block already stored on the row is preserved.
func MergeServerComposioParams(clientParams, stored map[string]any) map[string]any {
	var rest map[string]any
	if clientParams != nil {
		rest = make(map[string]any, len(clientParams)+1)
		for key, value := range clientParams {
			if key == "composio" {
				continue
			}
			rest[key] = value
		}
	}
	if stored != nil {
		if composio, ok := stored["composio"]; ok {
			if rest == nil {
				rest = make(map[string]any, 1)
			}
			rest["composio"] = composio
		}
	}
	return rest
}

// SanitizePluginCustomParams mirrors redactForeignComposioLinks: a pending
// hosted OAuth redirect URL is a live capability of whoever started it, so
// workspace readers other than its linkedByUserId do not receive it. Other
// customParams fields are returned unchanged (dashboard parity).
func SanitizePluginCustomParams(
	customParams map[string]any,
	actorUserID, workspaceID string,
) map[string]any {
	if customParams == nil || strings.TrimSpace(workspaceID) == "" {
		return customParams
	}
	composio, ok := customParams["composio"].(map[string]any)
	if !ok || composio == nil {
		return customParams
	}
	redirectURL, hasRedirect := composio["redirectUrl"]
	if !hasRedirect || redirectURL == nil {
		return customParams
	}
	linkedBy, _ := composio["linkedByUserId"].(string)
	if linkedBy == actorUserID {
		return customParams
	}
	sanitizedComposio := make(map[string]any, len(composio))
	for key, value := range composio {
		if key == "redirectUrl" {
			continue
		}
		sanitizedComposio[key] = value
	}
	sanitized := make(map[string]any, len(customParams))
	for key, value := range customParams {
		sanitized[key] = value
	}
	sanitized["composio"] = sanitizedComposio
	return sanitized
}

// CanManageInstalledPlugin mirrors assertWorkspaceRowManageable for installed
// plugins: personal rows belong to their creator; in a workspace the creator or
// the workspace owner may mutate a row (admins do not gain other-member rows).
func CanManageInstalledPlugin(role, actorUserID, creatorUserID string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	return role == WorkspaceRoleOwner || actorUserID == creatorUserID
}

// ValidateAgentSkillName enforces the baseline validateSkillName pattern for
// agent-owned skills: lowercase letters, digits and single hyphens up to 80.
func ValidateAgentSkillName(value string) error {
	name := strings.TrimSpace(value)
	if name == "" {
		return validationErr("name", "is required")
	}
	if len(name) > MaxAgentSkillNameLength {
		return validationErr("name", fmt.Sprintf("must be at most %d characters", MaxAgentSkillNameLength))
	}
	prevHyphen := true
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			prevHyphen = false
		case r == '-':
			if prevHyphen {
				return validationErr("name", "must be lowercase letters, digits and single hyphens")
			}
			prevHyphen = true
		default:
			return validationErr("name", "must be lowercase letters, digits and single hyphens")
		}
	}
	if prevHyphen {
		return validationErr("name", "must be lowercase letters, digits and single hyphens")
	}
	return nil
}

// ValidateLibrarySkillName enforces the baseline non-empty library skill name.
func ValidateLibrarySkillName(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("name", "is required")
	}
	return nil
}

// ValidateSkillDescription enforces the baseline min(1) description.
func ValidateSkillDescription(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("description", "is required")
	}
	return nil
}

// ValidateSkillIdentifier requires a non-empty identifier.
func ValidateSkillIdentifier(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("identifier", "is required")
	}
	return nil
}

// ValidateSkillSource validates builtin/market/user.
func ValidateSkillSource(value string) error {
	switch value {
	case SkillSourceBuiltin, SkillSourceMarket, SkillSourceUser:
		return nil
	default:
		return validationErr("source", "must be builtin, market or user")
	}
}

// ValidateSkillVisibility validates private/public.
func ValidateSkillVisibility(value string) error {
	switch value {
	case SkillVisibilityPrivate, SkillVisibilityPublic:
		return nil
	default:
		return validationErr("visibility", "must be private or public")
	}
}

// ValidateSkillVersionPolicy validates latest/pinned.
func ValidateSkillVersionPolicy(value string) error {
	switch value {
	case SkillVersionPolicyLatest, SkillVersionPolicyPinned:
		return nil
	default:
		return validationErr("versionPolicy", "must be latest or pinned")
	}
}

// CanManageSkillRow mirrors assertWorkspaceRowManageable for library skills:
// personal rows belong to their creator; in a workspace the creator or owner
// may update or delete the row.
func CanManageSkillRow(role, actorUserID, creatorUserID string) bool {
	if role == "" {
		return actorUserID == creatorUserID
	}
	return role == WorkspaceRoleOwner || actorUserID == creatorUserID
}

// BuildAgentSkillIdentifier mirrors buildAgentSkillIdentifier in
// packages/const/src/skill.ts.
func BuildAgentSkillIdentifier(name string) string {
	return AgentSkillIdentifierPrefix + strings.TrimSpace(name)
}
