package core

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Agent document policy enums mirror the baseline agent-templates values.
const (
	PolicyLoadAlways      = "always"
	PolicyLoadProgressive = "progressive"
	PolicyLoadDisabled    = "disabled"

	DocumentLoadFormatRaw  = "raw"
	DocumentLoadFormatFile = "file"

	DocumentLoadRuleAlways      = "always"
	DocumentLoadRuleByKeywords  = "by-keywords"
	DocumentLoadRuleByRegexp    = "by-regexp"
	DocumentLoadRuleByTimeRange = "by-time-range"

	DocumentLoadPositionBeforeFirstUser = "before-first-user"

	AgentDocumentFileTypeDefault   = "agent/document"
	AgentDocumentSourceTypeDefault = "agent"

	AgentShareVisibilityPrivate = "private"
	AgentShareVisibilityLink    = "link"
	AgentShareVisibilityCard    = "card"

	// Default share config values mirror packages/const/src/agentShare.ts and
	// packages/database/src/models/agentShare/index.ts.
	AgentShareDefaultMaxMessagesPerVisitor = 100
	AgentShareDefaultMonthlySpendLimit     = 10
	AgentShareDefaultMaxFileStorage        = 512 * 1024 * 1024
)

var (
	labelColorPattern = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	shareSlugPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
	uuidLikePattern   = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

	reservedAgentShareSlugs = map[string]struct{}{
		"admin": {}, "api": {}, "edit": {}, "index": {}, "new": {}, "profile": {},
		"settings": {}, "share": {},
		"agent-builder": {}, "group-agent-builder": {}, "group-supervisor": {},
		"inbox": {}, "nightly-review": {}, "onboarding-understanding": {},
		"onboarding-task-recommender": {}, "page-agent": {}, "self-feedback-intent": {},
		"self-reflection": {}, "skill-management": {}, "task-agent": {},
		"verify-agent": {}, "web-onboarding": {},
	}
)

// ValidatePolicyLoad validates agent_documents.policy_load values.
func ValidatePolicyLoad(value string) error {
	switch value {
	case PolicyLoadAlways, PolicyLoadProgressive, PolicyLoadDisabled:
		return nil
	default:
		return validationErr("policyLoad", "must be always, progressive or disabled")
	}
}

// ValidateDocumentLoadFormat validates policy_load_format values.
func ValidateDocumentLoadFormat(value string) error {
	switch value {
	case DocumentLoadFormatRaw, DocumentLoadFormatFile:
		return nil
	default:
		return validationErr("policyLoadFormat", "must be raw or file")
	}
}

// ValidateDocumentLoadRule validates policy_load_rule values.
func ValidateDocumentLoadRule(value string) error {
	switch value {
	case DocumentLoadRuleAlways, DocumentLoadRuleByKeywords,
		DocumentLoadRuleByRegexp, DocumentLoadRuleByTimeRange:
		return nil
	default:
		return validationErr("policyLoadRule", "must be always, by-keywords, by-regexp or by-time-range")
	}
}

// ValidateDocumentLoadPosition validates policy_load_position values.
func ValidateDocumentLoadPosition(value string) error {
	switch value {
	case "after-first-user", "after-knowledge", "before-first-user", "before-knowledge",
		"before-system", "context-end", "manual", "on-demand", "system-append", "system-replace":
		return nil
	default:
		return validationErr("policyLoadPosition", "is not a supported load position")
	}
}

// ValidateDocumentAccess validates a 5-bit AgentAccess bitmask.
func ValidateDocumentAccess(value int32) error {
	if value < 0 || value > 31 {
		return validationErr("access", "must be a 5-bit mask between 0 and 31")
	}
	return nil
}

// ValidateDocumentTemplateID validates optional template_id length.
func ValidateDocumentTemplateID(value string) error {
	if len(value) > 100 {
		return validationErr("templateId", "must be at most 100 characters")
	}
	return nil
}

// ValidateDocumentFilename validates an agent document filename segment.
func ValidateDocumentFilename(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return validationErr("filename", "is required")
	}
	if strings.ContainsAny(trimmed, "/\\") {
		return validationErr("filename", "must be a single path segment")
	}
	if len(trimmed) > 255 {
		return validationErr("filename", "must be at most 255 characters")
	}
	return nil
}

// ValidateLabelName validates an agent label display name.
func ValidateLabelName(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("name", "is required")
	}
	return nil
}

// ValidateLabelColor validates the hex color accepted by the baseline router.
func ValidateLabelColor(value string) error {
	if !labelColorPattern.MatchString(value) {
		return validationErr("color", "must be a hex color")
	}
	return nil
}

// ValidateAgentShareVisibility validates share visibility values.
func ValidateAgentShareVisibility(value string) error {
	switch value {
	case AgentShareVisibilityPrivate, AgentShareVisibilityLink, AgentShareVisibilityCard:
		return nil
	default:
		return validationErr("visibility", "must be private, link or card")
	}
}

// IsReservedAgentShareSlug reports whether slug is reserved by the baseline.
func IsReservedAgentShareSlug(slug string) bool {
	_, ok := reservedAgentShareSlugs[slug]
	return ok
}

// IsUUIDLike reports whether value looks like a canonical UUID string.
func IsUUIDLike(value string) bool {
	return uuidLikePattern.MatchString(value)
}

// ValidateAgentShareSlug validates a custom share slug matching the baseline
// AGENT_SHARE_SLUG_PATTERN plus UUID and reserved word exclusions.
func ValidateAgentShareSlug(slug string) error {
	if !shareSlugPattern.MatchString(slug) || IsUUIDLike(slug) {
		return validationErr("slug", "is invalid")
	}
	if IsReservedAgentShareSlug(slug) {
		return validationErr("slug", "is reserved")
	}
	return nil
}

// DefaultAgentShareConfig returns a fresh copy of the baseline default share
// configuration persisted when a share is created.
func DefaultAgentShareConfig() map[string]any {
	return map[string]any{
		"allowCreatorViewSessions": false,
		"allowReadMemory":          false,
		"demoCases":                []any{},
		"deviceAccess":             "none",
		"deviceAllowUserIds":       []any{},
		"featuredWorkIds":          []any{},
		"maxFileStorage":           float64(AgentShareDefaultMaxFileStorage),
		"maxMessagesPerVisitor":    float64(AgentShareDefaultMaxMessagesPerVisitor),
		"monthlySpendLimit":        float64(AgentShareDefaultMonthlySpendLimit),
		"tipsEnabled":              true,
		"toolGrants":               []any{},
	}
}

// NormalizeAgentShareConfig fills fields missing from persisted share config
// rows with the baseline defaults. Existing values are preserved as-is.
func NormalizeAgentShareConfig(config map[string]any) map[string]any {
	normalized := DefaultAgentShareConfig()
	for key, value := range config {
		normalized[key] = value
	}
	return normalized
}

// DefaultDocumentTitle mirrors the baseline fallback: the filename without its
// final extension.
func DefaultDocumentTitle(filename string) string {
	lastDot := strings.LastIndex(filename, ".")
	if lastDot <= 0 {
		return filename
	}
	return filename[:lastDot]
}

// DocumentStats returns total character (rune) and line counts mirroring
// getDocumentStats in the baseline agentDocument utils.
func DocumentStats(content string) (charCount, lineCount int) {
	if content == "" {
		return 0, 0
	}
	return utf8.RuneCountInString(content), strings.Count(content, "\n") + 1
}

// SanitizeDocumentMetadata strips top-level agentShare provenance mirroring
// stripAgentShareDocumentProvenance, returning a shallow copy.
func SanitizeDocumentMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	filtered := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if key == "agentShare" {
			continue
		}
		filtered[key] = value
	}
	return filtered
}

// DocumentDescriptionFromMetadata mirrors getMetadataDescription.
func DocumentDescriptionFromMetadata(metadata map[string]any) *string {
	if metadata == nil {
		return nil
	}
	if description, ok := metadata["description"].(string); ok {
		return &description
	}
	skill, ok := metadata["skill"].(map[string]any)
	if !ok {
		return nil
	}
	frontmatter, ok := skill["frontmatter"].(map[string]any)
	if !ok {
		return nil
	}
	if description, ok := frontmatter["description"].(string); ok {
		return &description
	}
	return nil
}

// NormalizeAgentDocumentPolicy merges optional policy JSON with explicit load
// projection fields, filling the baseline context defaults. It returns the
// normalized policy plus the projected position/format/rule values.
func NormalizeAgentDocumentPolicy(
	policy any,
	position, format, rule string,
) (map[string]any, string, string, string, error) {
	if position == "" {
		position = DocumentLoadPositionBeforeFirstUser
	}
	if err := ValidateDocumentLoadPosition(position); err != nil {
		return nil, "", "", "", err
	}
	if format == "" {
		format = DocumentLoadFormatRaw
	}
	if err := ValidateDocumentLoadFormat(format); err != nil {
		return nil, "", "", "", err
	}
	if rule == "" {
		rule = DocumentLoadRuleAlways
	}
	if err := ValidateDocumentLoadRule(rule); err != nil {
		return nil, "", "", "", err
	}

	source := map[string]any{}
	if policy != nil {
		object, ok := policy.(map[string]any)
		if !ok {
			return nil, "", "", "", validationErr("policy", "must be a JSON object")
		}
		for key, value := range object {
			source[key] = value
		}
	}
	contextValue, ok := source["context"].(map[string]any)
	if !ok || contextValue == nil {
		contextValue = map[string]any{}
	} else {
		copied := make(map[string]any, len(contextValue))
		for key, value := range contextValue {
			copied[key] = value
		}
		contextValue = copied
	}
	if _, ok := contextValue["policyLoadFormat"]; !ok {
		contextValue["policyLoadFormat"] = format
	}
	if _, ok := contextValue["position"]; !ok {
		contextValue["position"] = position
	}
	if _, ok := contextValue["rule"]; !ok {
		contextValue["rule"] = rule
	}
	source["context"] = contextValue

	projectedPosition := position
	if value, ok := contextValue["position"].(string); ok && value != "" {
		projectedPosition = value
	}
	projectedFormat := format
	if value, ok := contextValue["policyLoadFormat"].(string); ok && value != "" {
		projectedFormat = value
	}
	projectedRule := rule
	if value, ok := contextValue["rule"].(string); ok && value != "" {
		projectedRule = value
	}
	if err := ValidateDocumentLoadPosition(projectedPosition); err != nil {
		return nil, "", "", "", err
	}
	if err := ValidateDocumentLoadFormat(projectedFormat); err != nil {
		return nil, "", "", "", err
	}
	if err := ValidateDocumentLoadRule(projectedRule); err != nil {
		return nil, "", "", "", err
	}
	return source, projectedPosition, projectedFormat, projectedRule, nil
}

// ValidateShareConfigPatch validates a top-level share config patch object. A
// nil patch is a no-op. Numeric fields are validated for sanity only; unknown
// keys are preserved to stay compatible with the extensible JSON column.
func ValidateShareConfigPatch(patch map[string]any) error {
	if patch == nil {
		return nil
	}
	if value, ok := patch["maxMessagesPerVisitor"]; ok {
		if err := validateNonNegativeInt(value); err != nil {
			return validationErr("shareConfig.maxMessagesPerVisitor", "must be a non-negative integer")
		}
	}
	if value, ok := patch["monthlySpendLimit"]; ok {
		if err := validateNonNegativeNumber(value); err != nil {
			return validationErr("shareConfig.monthlySpendLimit", "must be a non-negative number")
		}
	}
	if value, ok := patch["maxFileStorage"]; ok {
		if err := validateNonNegativeNumber(value); err != nil {
			return validationErr("shareConfig.maxFileStorage", "must be a non-negative number")
		}
	}
	if value, ok := patch["tipsEnabled"]; ok {
		if _, ok := value.(bool); !ok {
			return validationErr("shareConfig.tipsEnabled", "must be a boolean")
		}
	}
	return nil
}

func validateNonNegativeInt(value any) error {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || math.Trunc(typed) != typed {
			return validationErr("value", "must be a non-negative integer")
		}
		return nil
	case int:
		if typed < 0 {
			return validationErr("value", "must be a non-negative integer")
		}
		return nil
	case int64:
		if typed < 0 {
			return validationErr("value", "must be a non-negative integer")
		}
		return nil
	default:
		return validationErr("value", "must be a non-negative integer")
	}
}

func validateNonNegativeNumber(value any) error {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 {
			return validationErr("value", "must be a non-negative number")
		}
		return nil
	case int:
		if typed < 0 {
			return validationErr("value", "must be a non-negative number")
		}
		return nil
	case int64:
		if typed < 0 {
			return validationErr("value", "must be a non-negative number")
		}
		return nil
	default:
		return validationErr("value", "must be a non-negative number")
	}
}
