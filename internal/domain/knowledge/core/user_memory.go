package core

import (
	"fmt"
	"strings"
	"time"
)

// User memory layer names mirror LayersEnum in
// packages/types/src/userMemory/shared.ts.
const (
	UserMemoryLayerActivity   = "activity"
	UserMemoryLayerContext    = "context"
	UserMemoryLayerExperience = "experience"
	UserMemoryLayerIdentity   = "identity"
	UserMemoryLayerPreference = "preference"
)

// User memory lifecycle states mirror UserMemoryState in
// packages/types/src/userMemory/structure.ts.
const (
	UserMemoryStateHypothesis = "hypothesis"
	UserMemoryStateActive     = "active"
	UserMemoryStateSuperseded = "superseded"
	UserMemoryStateRejected   = "rejected"
)

// UserMemoryPageSizeMax mirrors the baseline query procedures' z.number().max(100).
const UserMemoryPageSizeMax = 100

// UserMemoryListLimitMax caps the coarse get-* list RPCs.
const UserMemoryListLimitMax = 100

// UserMemoryExtractionTimeoutPerTopic mirrors
// USER_MEMORY_EXTRACTION_TIMEOUT_PER_TOPIC_MS in
// apps/server/src/routers/lambda/userMemory.ts.
const UserMemoryExtractionTimeoutPerTopic = 5 * time.Minute

const (
	userMemoryLayerActivity   = UserMemoryLayerActivity
	userMemoryLayerContext    = UserMemoryLayerContext
	userMemoryLayerExperience = UserMemoryLayerExperience
	userMemoryLayerIdentity   = UserMemoryLayerIdentity
	userMemoryLayerPreference = UserMemoryLayerPreference
)

var validUserMemoryLayers = map[string]struct{}{
	userMemoryLayerActivity:   {},
	userMemoryLayerContext:    {},
	userMemoryLayerExperience: {},
	userMemoryLayerIdentity:   {},
	userMemoryLayerPreference: {},
}

var validUserMemoryStates = map[string]struct{}{
	UserMemoryStateHypothesis: {},
	UserMemoryStateActive:     {},
	UserMemoryStateSuperseded: {},
	UserMemoryStateRejected:   {},
}

var validIdentityRelationships = map[string]struct{}{
	"aunt": {}, "brother": {}, "classmate": {}, "colleague": {}, "couple": {},
	"coworker": {}, "daughter": {}, "father": {}, "friend": {}, "granddaughter": {},
	"grandfather": {}, "grandmother": {}, "grandson": {}, "husband": {}, "manager": {},
	"mentee": {}, "mentor": {}, "mother": {}, "nephew": {}, "niece": {}, "other": {},
	"partner": {}, "self": {}, "sibling": {}, "sister": {}, "son": {}, "spouse": {},
	"teammate": {}, "uncle": {}, "wife": {},
}

var validIdentityTypes = map[string]struct{}{
	"demographic":  {},
	"personal":     {},
	"professional": {},
}

// NormalizeUserMemoryLayer validates and canonicalizes one layer name. Empty
// input is returned unchanged so callers can apply a default.
func NormalizeUserMemoryLayer(value string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return "", true
	}
	_, ok := validUserMemoryLayers[normalized]
	return normalized, ok
}

// IsValidUserMemoryLayer reports whether value is a known non-empty layer.
func IsValidUserMemoryLayer(value string) bool {
	_, ok := validUserMemoryLayers[strings.ToLower(strings.TrimSpace(value))]
	return ok
}

// NormalizeUserMemoryState validates and canonicalizes one state value. Empty
// input is returned unchanged so callers can represent SQL NULL.
func NormalizeUserMemoryState(value string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return "", true
	}
	_, ok := validUserMemoryStates[normalized]
	return normalized, ok
}

// IsVisibleUserMemoryState mirrors visibleMemoryState in
// packages/database/src/utils/memoryVisibility.ts: NULL, hypothesis and active
// rows are visible; superseded and rejected rows are hidden.
func IsVisibleUserMemoryState(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	return normalized == "" ||
		normalized == UserMemoryStateHypothesis ||
		normalized == UserMemoryStateActive
}

// NormalizeIdentityRelationship mirrors normalizeRelationshipValue in
// packages/database/src/models/userMemory/model/identities.ts. Unknown or
// empty input becomes NULL (nil).
func NormalizeIdentityRelationship(value string) *string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if _, ok := validIdentityRelationships[normalized]; !ok {
		return nil
	}
	return &normalized
}

// NormalizeIdentityType mirrors normalizeIdentityTypeValue in
// packages/database/src/models/userMemory/model/identities.ts.
func NormalizeIdentityType(value string) *string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if _, ok := validIdentityTypes[normalized]; !ok {
		return nil
	}
	return &normalized
}

// NormalizeUserMemoryPaging mirrors the baseline query procedures:
// page >= 1, pageSize defaults to 20 and clamps to [1, 100].
func NormalizeUserMemoryPaging(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > UserMemoryPageSizeMax {
		pageSize = UserMemoryPageSizeMax
	}
	return page, pageSize
}

// NormalizeUserMemoryListLimit validates an optional positive get-list limit
// and applies fallback when unset. Zero means unset.
func NormalizeUserMemoryListLimit(limit, fallback int) (int, error) {
	if limit < 0 {
		return 0, fmt.Errorf("limit must be non-negative")
	}
	if limit > UserMemoryListLimitMax {
		return 0, fmt.Errorf("limit must be at most %d", UserMemoryListLimitMax)
	}
	if limit == 0 {
		return fallback, nil
	}
	return limit, nil
}

// NormalizePersonaProfile mirrors the baseline profile default.
func NormalizePersonaProfile(profile string) string {
	trimmed := strings.TrimSpace(profile)
	if trimmed == "" {
		return "default"
	}
	return trimmed
}

// ValidatePersonaHistoryID mirrors the router's
// z.string().trim().min(1).max(255) restore input.
func ValidatePersonaHistoryID(id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return "", fmt.Errorf("historyId is required")
	}
	if len(trimmed) > 255 {
		return "", fmt.Errorf("historyId must be at most 255 characters")
	}
	return trimmed, nil
}

// ValidateMemoryExtractionRange mirrors requestMemoryFromChatTopic's
// `fromDate > toDate` guard.
func ValidateMemoryExtractionRange(from, to *time.Time) error {
	if from != nil && to != nil && from.After(*to) {
		return fmt.Errorf("`fromDate` cannot be later than `toDate`")
	}
	return nil
}

// UserMemoryExtractionTimeout returns the dynamic timeout budget from the
// baseline: five minutes per topic, or zero when there are no topics.
func UserMemoryExtractionTimeout(totalTopics int) time.Duration {
	if totalTopics <= 0 {
		return 0
	}
	return time.Duration(totalTopics) * UserMemoryExtractionTimeoutPerTopic
}

// BuildMemoryExtractionTimeoutError mirrors the AsyncTaskError built by
// getMemoryExtractionTask when an active extraction exceeds its budget.
func BuildMemoryExtractionTimeoutError(totalTopics int) (name, detail string) {
	if totalTopics < 0 {
		totalTopics = 0
	}
	minutes := totalTopics * 5
	return "TaskTimeout", fmt.Sprintf(
		"User memory extraction timed out after %d minutes for %d topics (estimated at 5 minutes per topic). Please retry.",
		minutes,
		totalTopics,
	)
}

// IsActiveAsyncTaskStatus reports whether status is pending or processing.
func IsActiveAsyncTaskStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "processing":
		return true
	default:
		return false
	}
}

// NormalizeMemoryExtractionMetadata mirrors
// initUserMemoryExtractionMetadata in packages/database/src/models/asyncTask.ts.
func NormalizeMemoryExtractionMetadata(metadata map[string]any) map[string]any {
	progress := map[string]any{
		"completedTopics": 0,
		"totalTopics":     nil,
	}
	if sourceProgress, ok := asMap(metadata["progress"]); ok {
		if completed, ok := asInt(sourceProgress["completedTopics"]); ok {
			progress["completedTopics"] = completed
		}
		if total, ok := asInt(sourceProgress["totalTopics"]); ok {
			progress["totalTopics"] = total
		}
	}

	out := map[string]any{
		"progress": progress,
		"source":   "chat_topic",
	}
	if source, ok := metadata["source"].(string); ok && strings.TrimSpace(source) != "" {
		out["source"] = source
	}
	if value, ok := metadata["range"]; ok && value != nil {
		out["range"] = value
	}
	if control, ok := asMap(metadata["control"]); ok {
		out["control"] = normalizeExtractionControl(control)
	}
	return out
}

// MemoryExtractionTotalTopics extracts progress.totalTopics from raw task
// metadata. A missing or non-numeric value returns ok=false.
func MemoryExtractionTotalTopics(metadata map[string]any) (int, bool) {
	progress, ok := asMap(metadata["progress"])
	if !ok {
		return 0, false
	}
	return asInt(progress["totalTopics"])
}

// ResolveDossierStatus mirrors toStatus in
// packages/database/src/models/userMemory/contextStory.ts.
func ResolveDossierStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active":
		return "active"
	case "dormant":
		return "dormant"
	case "closed":
		return "closed"
	default:
		return "closed"
	}
}

func normalizeExtractionControl(control map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{"cancelReason", "cancelRequestedAt", "cancelledBy"} {
		if value, ok := control[key]; ok && value != nil {
			out[key] = value
		}
	}
	if upstash, ok := asMap(control["upstash"]); ok {
		normalized := map[string]any{}
		if value, ok := upstash["entryWorkflowRunId"]; ok && value != nil {
			normalized["entryWorkflowRunId"] = value
		}
		if values, ok := upstash["workflowRunIds"]; ok && values != nil {
			normalized["workflowRunIds"] = values
		} else {
			normalized["workflowRunIds"] = []any{}
		}
		out["upstash"] = normalized
	}
	return out
}

func asMap(value any) (map[string]any, bool) {
	typed, ok := value.(map[string]any)
	return typed, ok
}

func asInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float32:
		return int(typed), true
	case float64:
		return int(typed), true
	default:
		return 0, false
	}
}
