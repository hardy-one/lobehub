package core

import "strings"

// TopicStatus mirrors ChatTopicStatus / TOPIC_STATUSES in
// packages/types/src/topic/topic.ts (TOPIC_STATUSES) and the text values
// written to public.topics.status.
type TopicStatus string

const (
	TopicStatusActive          TopicStatus = "active"
	TopicStatusRunning         TopicStatus = "running"
	TopicStatusWaitingForHuman TopicStatus = "waitingForHuman"
	TopicStatusScheduled       TopicStatus = "scheduled"
	TopicStatusFailed          TopicStatus = "failed"
	TopicStatusCompleted       TopicStatus = "completed"
	TopicStatusArchived        TopicStatus = "archived"
	TopicStatusUnread          TopicStatus = "unread"
)

var validTopicStatuses = map[TopicStatus]struct{}{
	TopicStatusActive:          {},
	TopicStatusRunning:         {},
	TopicStatusWaitingForHuman: {},
	TopicStatusScheduled:       {},
	TopicStatusFailed:          {},
	TopicStatusCompleted:       {},
	TopicStatusArchived:        {},
	TopicStatusUnread:          {},
}

// IsValidTopicStatus reports whether value is one of the baseline
// TOPIC_STATUSES values. The database column is plain text; validation here
// keeps native writes within the TypeScript schema's enum.
func IsValidTopicStatus(value string) bool {
	_, ok := validTopicStatuses[TopicStatus(value)]
	return ok
}

// TopicVisibility mirrors TOPIC_VISIBILITIES in
// packages/types/src/topic/topic.ts: 'private' | 'public'. The column is
// nullable and NULL follows the owning agent/group's visibility.
type TopicVisibility string

const (
	TopicVisibilityPrivate TopicVisibility = "private"
	TopicVisibilityPublic  TopicVisibility = "public"
)

// IsValidTopicVisibility reports whether value is one of the baseline
// TOPIC_VISIBILITIES values.
func IsValidTopicVisibility(value string) bool {
	switch TopicVisibility(value) {
	case TopicVisibilityPrivate, TopicVisibilityPublic:
		return true
	default:
		return false
	}
}

// TopicQuerySortBy mirrors TopicQuerySortBy in
// packages/types/src/topic/topic.ts: 'updatedAt' | 'status'.
type TopicQuerySortBy string

const (
	TopicQuerySortByUpdatedAt TopicQuerySortBy = "updatedAt"
	TopicQuerySortByStatus    TopicQuerySortBy = "status"
)

// NormalizeTopicQuerySortBy resolves an optional sortBy value. An empty value
// defaults to updatedAt, matching DocumentModel.query / TopicModel.query.
func NormalizeTopicQuerySortBy(value string) (TopicQuerySortBy, bool) {
	if strings.TrimSpace(value) == "" {
		return TopicQuerySortByUpdatedAt, true
	}
	switch TopicQuerySortBy(value) {
	case TopicQuerySortByUpdatedAt, TopicQuerySortByStatus:
		return TopicQuerySortBy(value), true
	default:
		return "", false
	}
}

// MergeTopicMetadata mirrors TopicModel.updateMetadata's merge:
//
//   - existing keys are preserved;
//   - patch keys replace or add values (nil becomes JSON null);
//   - when both sides carry an object under onboardingSession, that one key is
//     merged shallowly instead of replaced.
//
// Existing and patch are never mutated. The result is always a non-nil map
// because the baseline spreads both objects into a fresh object literal even
// when both inputs are absent.
func MergeTopicMetadata(existing, patch map[string]any) map[string]any {
	merged := make(map[string]any, len(existing)+len(patch))
	for key, value := range existing {
		merged[key] = value
	}
	for key, value := range patch {
		if key == "onboardingSession" {
			existingObject, existingOK := existing["onboardingSession"].(map[string]any)
			patchObject, patchOK := value.(map[string]any)
			if existingOK && patchOK {
				onboarding := make(map[string]any, len(existingObject)+len(patchObject))
				for k, v := range existingObject {
					onboarding[k] = v
				}
				for k, v := range patchObject {
					onboarding[k] = v
				}
				merged[key] = onboarding
				continue
			}
		}
		merged[key] = value
	}
	return merged
}
