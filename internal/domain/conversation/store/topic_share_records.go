package store

import (
	"database/sql"
	"time"
)

// TopicShareStoreOptions configures a per-request TopicShareStore.
type TopicShareStoreOptions struct {
	// UserID is the authenticated caller. Management operations scope shares by
	// topic_shares.user_id = UserID AND workspace_id IS NULL in personal mode,
	// or workspace_id = ws in workspace mode, plus a visible live parent-topic
	// fence. FindByShareID/IncrementPageView are keyed by the public share id.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank/whitespace-only value selects personal mode.
	WorkspaceID *string
	// IncludeShareVisitor opts in to shares attached to an agent-share visitor
	// topic. Creator-facing share management excludes visitor topics by default.
	IncludeShareVisitor bool
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TopicShareRecord mirrors one row of public.topic_shares
// (db/schema.sql:4890-4900). Visibility is share semantics ('private'|'link'),
// not workspace row visibility. WorkspaceID is nullable; personal shares carry
// SQL NULL.
type TopicShareRecord struct {
	ID            string
	TopicID       string
	UserID        string
	Visibility    string
	PageViewCount int32
	AccessedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WorkspaceID   *string
}

// TopicShareAccessRecord is the public-link access projection returned by
// FindByShareID: the share row joined with its live, non-trashed topic's title
// and agent/group ids, mirroring TopicShareModel.findByShareId.
type TopicShareAccessRecord struct {
	ShareID       string
	TopicID       string
	OwnerID       string
	Visibility    string
	PageViewCount int32
	WorkspaceID   *string
	Title         *string
	AgentID       *string
	GroupID       *string
}

// topicShareColumns is the full public.topic_shares projection shared by
// SELECT and RETURNING scans.
const topicShareColumns = `id, topic_id, user_id, visibility, page_view_count,
	accessed_at, created_at, updated_at, workspace_id`

func scanTopicShare(row rowScanner) (*TopicShareRecord, error) {
	var (
		rec         TopicShareRecord
		workspaceID sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.TopicID,
		&rec.UserID,
		&rec.Visibility,
		&rec.PageViewCount,
		&rec.AccessedAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&workspaceID,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	return &rec, nil
}

func scanTopicShareAccess(row rowScanner) (*TopicShareAccessRecord, error) {
	var (
		rec         TopicShareAccessRecord
		workspaceID sql.NullString
		title       sql.NullString
		agentID     sql.NullString
		groupID     sql.NullString
	)
	if err := row.Scan(
		&rec.ShareID,
		&rec.TopicID,
		&rec.OwnerID,
		&rec.Visibility,
		&rec.PageViewCount,
		&workspaceID,
		&title,
		&agentID,
		&groupID,
	); err != nil {
		return nil, err
	}
	rec.WorkspaceID = nullableString(workspaceID)
	rec.Title = nullableString(title)
	rec.AgentID = nullableString(agentID)
	rec.GroupID = nullableString(groupID)
	return &rec, nil
}
