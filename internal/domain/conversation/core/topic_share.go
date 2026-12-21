package core

import "strings"

// TopicShareVisibility mirrors ShareVisibility in
// packages/types/src/topic/topic.ts: 'private' (owner only) | 'link' (anyone
// with the link).
type TopicShareVisibility string

const (
	TopicShareVisibilityPrivate TopicShareVisibility = "private"
	TopicShareVisibilityLink    TopicShareVisibility = "link"
)

// IsValidTopicShareVisibility reports whether value is one of the baseline
// ShareVisibility values.
func IsValidTopicShareVisibility(value string) bool {
	switch TopicShareVisibility(value) {
	case TopicShareVisibilityPrivate, TopicShareVisibilityLink:
		return true
	default:
		return false
	}
}

// ResolveTopicShareVisibility resolves an optional enable-sharing visibility.
// Absent or blank defaults to private (baseline TopicShareModel.create default);
// an explicit value must be private or link.
func ResolveTopicShareVisibility(value *string) (string, bool) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return string(TopicShareVisibilityPrivate), true
	}
	if !IsValidTopicShareVisibility(*value) {
		return "", false
	}
	return *value, true
}

// CanAccessTopicShare mirrors TopicShareModel.findByShareIdWithAccessCheck:
// the share owner can always read the share, any caller can read a link share,
// and a private share is denied to everyone else (including anonymous callers).
// callerUserID may be empty for anonymous access.
func CanAccessTopicShare(visibility, ownerID, callerUserID string) bool {
	if callerUserID != "" && callerUserID == ownerID {
		return true
	}
	return visibility == string(TopicShareVisibilityLink)
}
