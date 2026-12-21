package ftsoutbox

import (
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

// HasSearchableText mirrors the baseline SEARCHABLE_TEXT_SQL_PATTERN predicate
// used by capture_fts_search_sync_change for messages: at least one rune that
// is not whitespace (or the Unicode characters the baseline treats as blank).
func HasSearchableText(value *string) bool {
	if value == nil {
		return false
	}
	for _, r := range *value {
		if !baselineBlank(r) {
			return true
		}
	}
	return false
}

func baselineBlank(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ',
		'\u00A0', '\u1680', '\u2028', '\u2029', '\u202F', '\u205F', '\u3000', '\uFEFF':
		return true
	}
	return r >= '\u2000' && r <= '\u200A'
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func equalStringPtr(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

// MessageSnapshot holds the message columns referenced by the baseline
// fts_search_sync_messages trigger.
type MessageSnapshot struct {
	Role        string
	Content     *string
	Summary     *string
	AgentID     *string
	GroupID     *string
	SessionID   *string
	ThreadID    *string
	TopicID     *string
	UserID      string
	WorkspaceID *string
}

// MessageSnapshotFromNulls builds a snapshot from database/sql scan values.
func MessageSnapshotFromNulls(
	role sql.NullString,
	content, summary, agentID, groupID, sessionID, threadID, topicID, userID, workspaceID sql.NullString,
) MessageSnapshot {
	return MessageSnapshot{
		Role:        role.String,
		Content:     nullableString(content),
		Summary:     nullableString(summary),
		AgentID:     nullableString(agentID),
		GroupID:     nullableString(groupID),
		SessionID:   nullableString(sessionID),
		ThreadID:    nullableString(threadID),
		TopicID:     nullableString(topicID),
		UserID:      userID.String,
		WorkspaceID: nullableString(workspaceID),
	}
}

// MessageSearchable mirrors the baseline eligibility check for messages.
func MessageSearchable(snapshot MessageSnapshot) bool {
	return snapshot.Role != "tool" &&
		(HasSearchableText(snapshot.Content) || HasSearchableText(snapshot.Summary))
}

// MessageInsertItem returns the outbox item for an eligible message INSERT.
func MessageInsertItem(id string, snapshot MessageSnapshot) (Item, bool) {
	if !MessageSearchable(snapshot) {
		return Item{}, false
	}
	return Item{
		Entity:   EntityMessages,
		ID:       id,
		Priority: queue.OutboxPriorityDefault,
	}, true
}

// MessageUpdateItem mirrors capture_fts_search_sync_change for messages:
// updates enqueue only when at least one searched source column actually
// changed and the row was or became searchable. Ownership changes use the
// destructive priority.
func MessageUpdateItem(id string, old, next MessageSnapshot) (Item, bool) {
	if !MessageSearchable(old) && !MessageSearchable(next) {
		return Item{}, false
	}
	if old.Role == next.Role &&
		equalStringPtr(old.Content, next.Content) &&
		equalStringPtr(old.Summary, next.Summary) &&
		equalStringPtr(old.AgentID, next.AgentID) &&
		equalStringPtr(old.GroupID, next.GroupID) &&
		equalStringPtr(old.SessionID, next.SessionID) &&
		equalStringPtr(old.ThreadID, next.ThreadID) &&
		equalStringPtr(old.TopicID, next.TopicID) &&
		old.UserID == next.UserID &&
		equalStringPtr(old.WorkspaceID, next.WorkspaceID) {
		return Item{}, false
	}
	priority := queue.OutboxPriorityDefault
	if old.UserID != next.UserID || !equalStringPtr(old.WorkspaceID, next.WorkspaceID) {
		priority = queue.OutboxPriorityDestructive
	}
	return Item{Entity: EntityMessages, ID: id, Priority: priority}, true
}

// TopicSnapshot holds the topic columns referenced by the baseline
// fts_search_sync_topics trigger.
type TopicSnapshot struct {
	AgentID     *string
	Content     *string
	Description *string
	GroupID     *string
	SessionID   *string
	Status      *string
	Title       *string
	UserID      string
	WorkspaceID *string
}

// TopicSnapshotFromNulls builds a snapshot from database/sql scan values.
func TopicSnapshotFromNulls(
	agentID, content, description, groupID, sessionID, status, title, userID, workspaceID sql.NullString,
) TopicSnapshot {
	return TopicSnapshot{
		AgentID:     nullableString(agentID),
		Content:     nullableString(content),
		Description: nullableString(description),
		GroupID:     nullableString(groupID),
		SessionID:   nullableString(sessionID),
		Status:      nullableString(status),
		Title:       nullableString(title),
		UserID:      userID.String,
		WorkspaceID: nullableString(workspaceID),
	}
}

// TopicUpdateItem mirrors capture_fts_search_sync_change for topics: updates
// enqueue only when a searched source column actually changed; ownership
// changes use the destructive priority.
func TopicUpdateItem(id string, old, next TopicSnapshot) (Item, bool) {
	if equalStringPtr(old.AgentID, next.AgentID) &&
		equalStringPtr(old.Content, next.Content) &&
		equalStringPtr(old.Description, next.Description) &&
		equalStringPtr(old.GroupID, next.GroupID) &&
		equalStringPtr(old.SessionID, next.SessionID) &&
		equalStringPtr(old.Status, next.Status) &&
		equalStringPtr(old.Title, next.Title) &&
		old.UserID == next.UserID &&
		equalStringPtr(old.WorkspaceID, next.WorkspaceID) {
		return Item{}, false
	}
	priority := queue.OutboxPriorityDefault
	if old.UserID != next.UserID || !equalStringPtr(old.WorkspaceID, next.WorkspaceID) {
		priority = queue.OutboxPriorityDestructive
	}
	return Item{Entity: EntityTopics, ID: id, Priority: priority}, true
}
