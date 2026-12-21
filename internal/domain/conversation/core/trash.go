package core

import (
	"strings"
	"time"
)

// Conversation recycle-bin resource types mirror the polymorphic
// trash_items.resource_type literals used by this bounded context.
const (
	TrashResourceTypeTopic         = "topic"
	TrashResourceTypeMessage       = "message"
	TrashResourceTypeThread        = "thread"
	TrashResourceTypeTopicComment  = "topicComment"
	TrashResourceTypeTopicDocument = "topicDocument"

	// Cross-domain root kinds delegated to their owning bounded contexts by
	// the unified TrashService.
	TrashResourceTypeAgent         = "agent"
	TrashResourceTypeDocument      = "document"
	TrashResourceTypeFile          = "file"
	TrashResourceTypeKnowledgeBase = "knowledgeBase"
	TrashResourceTypeChannel       = "channel"
	TrashResourceTypeChannelThread = "channelThread"

	// TrashVisibilityPublic and TrashVisibilityPrivate select one side of a
	// workspace recycle bin. Personal bins have no sides.
	TrashVisibilityPublic  = "public"
	TrashVisibilityPrivate = "private"

	// TrashRetentionDays mirrors TRASH_RETENTION_DAYS (30 days).
	TrashRetentionDays = 30
	// TrashRetention is the recycle-bin retention window.
	TrashRetention = TrashRetentionDays * 24 * time.Hour
	// TrashMessageTitleLength mirrors MESSAGE_TITLE_LENGTH in the baseline
	// trash handler.
	TrashMessageTitleLength = 120

	topicDocumentResourceSeparator = ":"
)

var conversationTrashResourceTypes = []string{
	TrashResourceTypeTopic,
	TrashResourceTypeMessage,
	TrashResourceTypeThread,
	TrashResourceTypeTopicComment,
	TrashResourceTypeTopicDocument,
}

var unifiedTrashResourceTypes = []string{
	TrashResourceTypeTopic,
	TrashResourceTypeMessage,
	TrashResourceTypeThread,
	TrashResourceTypeTopicComment,
	TrashResourceTypeTopicDocument,
	TrashResourceTypeAgent,
	TrashResourceTypeDocument,
	TrashResourceTypeFile,
	TrashResourceTypeKnowledgeBase,
	TrashResourceTypeChannel,
	TrashResourceTypeChannelThread,
}

// ConversationTrashResourceTypes returns the supported conversation-domain
// resource types in canonical order.
func ConversationTrashResourceTypes() []string {
	out := make([]string, len(conversationTrashResourceTypes))
	copy(out, conversationTrashResourceTypes)
	return out
}

// IsValidTrashResourceType reports whether value is a conversation trash
// resource type.
func IsValidTrashResourceType(value string) bool {
	switch value {
	case TrashResourceTypeTopic,
		TrashResourceTypeMessage,
		TrashResourceTypeThread,
		TrashResourceTypeTopicComment,
		TrashResourceTypeTopicDocument:
		return true
	default:
		return false
	}
}

// NormalizeTrashResourceType trims value and validates it against the
// supported conversation trash resource types.
func NormalizeTrashResourceType(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if !IsValidTrashResourceType(trimmed) {
		return "", false
	}
	return trimmed, true
}

// UnifiedTrashResourceTypes returns the resource kinds the unified recycle
// bin understands, in canonical order.
func UnifiedTrashResourceTypes() []string {
	out := make([]string, len(unifiedTrashResourceTypes))
	copy(out, unifiedTrashResourceTypes)
	return out
}

// IsUnifiedTrashResourceType reports whether value is a known unified trash
// resource kind (conversation kinds plus cross-domain roots).
func IsUnifiedTrashResourceType(value string) bool {
	if IsValidTrashResourceType(value) {
		return true
	}
	switch value {
	case TrashResourceTypeAgent,
		TrashResourceTypeDocument,
		TrashResourceTypeFile,
		TrashResourceTypeKnowledgeBase,
		TrashResourceTypeChannel,
		TrashResourceTypeChannelThread:
		return true
	default:
		return false
	}
}

// NormalizeUnifiedTrashResourceType trims and validates value against the
// unified trash resource kinds.
func NormalizeUnifiedTrashResourceType(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if !IsUnifiedTrashResourceType(trimmed) {
		return "", false
	}
	return trimmed, true
}

// IsConversationTrashResourceType reports whether value is a resource kind
// owned by the conversation bounded context.
func IsConversationTrashResourceType(value string) bool {
	return IsValidTrashResourceType(value)
}

// TrashExpiresAt mirrors TrashModel.registerMany: a root trashed at deletedAt
// expires after the 30-day retention window.
func TrashExpiresAt(deletedAt time.Time) time.Time {
	return deletedAt.Add(TrashRetention)
}

// TrashTitle trims value and, when limit > 0, truncates it to at most limit
// runes. Blank values produce nil (SQL NULL).
func TrashTitle(value *string, limit int) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	if limit > 0 {
		runes := []rune(trimmed)
		if len(runes) > limit {
			trimmed = string(runes[:limit])
		}
	}
	return &trimmed
}

// TrashMessageTitle mirrors the baseline message trash title: trimmed content
// truncated to 120 runes, or SQL NULL for blank content.
func TrashMessageTitle(content *string) *string {
	return TrashTitle(content, TrashMessageTitleLength)
}

// TopicDocumentResourceID encodes a topic-document association key into the
// polymorphic trash_items.resource_id text column.
func TopicDocumentResourceID(topicID, documentID string) string {
	return strings.TrimSpace(topicID) + topicDocumentResourceSeparator + strings.TrimSpace(documentID)
}

// ParseTopicDocumentResourceID decodes TopicDocumentResourceID.
func ParseTopicDocumentResourceID(resourceID string) (topicID, documentID string, ok bool) {
	parts := strings.SplitN(resourceID, topicDocumentResourceSeparator, 2)
	if len(parts) != 2 {
		return "", "", false
	}
	topicID = strings.TrimSpace(parts[0])
	documentID = strings.TrimSpace(parts[1])
	if topicID == "" || documentID == "" {
		return "", "", false
	}
	return topicID, documentID, true
}
