package core

import (
	"strings"
	"unicode/utf8"
)

const (
	// WorkDefaultVisibility is used when a create request leaves visibility
	// unset. Registration paths in the baseline pass the backing resource's
	// visibility explicitly; generic native creates default to owner-only.
	WorkDefaultVisibility = "private"
	// WorkDefaultChangeType is used when a create-version request leaves the
	// change type unspecified, matching a first registration event.
	WorkDefaultChangeType = "created"
	// WorkDefaultPageLimit mirrors WORKSPACE_WORK_LIMIT in the baseline
	// WorkModel.listByWorkspace.
	WorkDefaultPageLimit = 30
	// WorkMaxPageLimit bounds a single ListWorks page.
	WorkMaxPageLimit = 100
	// WorkVersionDefaultPageLimit and WorkVersionMaxPageLimit bound
	// ListWorkVersions pages.
	WorkVersionDefaultPageLimit = 50
	WorkVersionMaxPageLimit     = 100
	// ProjectRelationDefaultPageLimit and ProjectRelationMaxPageLimit bound
	// the project Work and knowledge base binding lists.
	ProjectRelationDefaultPageLimit = 50
	ProjectRelationMaxPageLimit     = 100
	// WorkDescriptionPreviewLength mirrors WORK_DESCRIPTION_PREVIEW_LENGTH in
	// packages/database/src/models/work/internal.ts. Native CRUD stores full
	// snapshots; the preview cap is documented as a presentation concern.
	WorkDescriptionPreviewLength = 120
	// WorkContentMaxLength mirrors WORK_CONTENT_MAX_LENGTH in the baseline.
	WorkContentMaxLength = 65536
)

// IsWorkVisibility reports whether visibility is a valid public.works.visibility
// value.
func IsWorkVisibility(visibility string) bool {
	return visibility == "private" || visibility == "public"
}

// NormalizeWorkVisibility trims and defaults an empty visibility to the
// owner-only default.
func NormalizeWorkVisibility(visibility string) string {
	trimmed := strings.TrimSpace(visibility)
	if trimmed == "" {
		return WorkDefaultVisibility
	}
	return trimmed
}

// IsWorkVersionChangeType reports whether changeType is a valid
// public.work_versions.change_type value.
func IsWorkVersionChangeType(changeType string) bool {
	return changeType == "created" || changeType == "updated"
}

// NormalizeWorkVersionChangeType trims and defaults an empty change type to
// "created".
func NormalizeWorkVersionChangeType(changeType string) string {
	trimmed := strings.TrimSpace(changeType)
	if trimmed == "" {
		return WorkDefaultChangeType
	}
	return trimmed
}

// IsUserKnowledgeBaseType reports whether a knowledge_bases.type value belongs
// to the user-curated registry. The baseline isUserKnowledgeBase predicate
// keeps NULL types and drops libraries dedicated to an agent or project
// (DEDICATED_KNOWLEDGE_BASE_TYPES).
func IsUserKnowledgeBaseType(knowledgeBaseType *string) bool {
	if knowledgeBaseType == nil {
		return true
	}
	trimmed := strings.TrimSpace(*knowledgeBaseType)
	return trimmed != "agent" && trimmed != "project"
}

// WorkMaxTextLengths documents the frozen schema's unbounded text columns.
// The store persists full values, so only required-field presence and
// identifier sizing are enforced here.
const (
	// WorkMaxIdentifierLength is a defensive bound for API-provided
	// identifiers; the schema column is unbounded text.
	WorkMaxIdentifierLength = 255
	// WorkMaxTypeLength bounds provider type tokens accepted by the RPC.
	WorkMaxTypeLength = 64
	// WorkMaxResourceTypeLength bounds resource type tokens.
	WorkMaxResourceTypeLength = 128
	// WorkMaxToolNameLength bounds tool name tokens.
	WorkMaxToolNameLength = 128
	// WorkMaxToolIdentifierLength bounds tool/plugin identifier tokens.
	WorkMaxToolIdentifierLength = 255
	// WorkMaxCumulativeCostLength bounds numeric(20,6) decimal strings.
	WorkMaxCumulativeCostLength = 32
	// WorkMaxResourceIDLength bounds resource identity values.
	WorkMaxResourceIDLength = 1024
	// WorkMaxURLLength bounds canonical open targets.
	WorkMaxURLLength = 2048
	// WorkMaxVersionIDLength bounds the version uuid text form.
	WorkMaxVersionIDLength = 36
)

// WithinRuneLimit reports whether value holds at most limit Unicode code
// points. An empty value always fits.
func WithinRuneLimit(value string, limit int) bool {
	return utf8.RuneCountInString(value) <= limit
}
