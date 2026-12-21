package store

import (
	"database/sql"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
)

const (
	// DefaultTrashListLimit is the recycle-bin page size when the caller omits
	// limit.
	DefaultTrashListLimit = 20
	// MaxTrashListLimit matches the baseline trashRouter list cap.
	MaxTrashListLimit = 200
	// DefaultEmptyTrashLimit is the default number of roots emptied in one
	// batch.
	DefaultEmptyTrashLimit = 200
	// MaxEmptyTrashLimit caps a single EmptyTrash call.
	MaxEmptyTrashLimit = 1000
	// MaxTrashBatchSize matches the baseline restore/purge ids cap.
	MaxTrashBatchSize = 200
)

// TrashStoreOptions configures a per-request TrashStore.
type TrashStoreOptions struct {
	// UserID is the authenticated caller. Personal scope lists roots the
	// caller deleted (workspace_id IS NULL); workspace scope lists roots the
	// caller deleted inside the actor's verified workspace.
	UserID string
	// WorkspaceID selects workspace mode when non-nil and non-blank. nil or a
	// blank value selects personal mode.
	WorkspaceID *string
	// WorkspaceRole is the caller's active role in WorkspaceID ("owner",
	// "admin", "member", "viewer"). Owners/admins manage public roots other
	// members deleted; private roots always stay with their deleter.
	WorkspaceRole string
	// SupportedTypes lists the resource kinds this store may list/restore/
	// purge. Empty defaults to the conversation resource types so direct
	// callers keep the conversation-only behavior.
	SupportedTypes []string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// TrashItemRecord mirrors one row of public.trash_items
// (db/schema.sql:4950-4966).
type TrashItemRecord struct {
	ID              string
	ResourceType    string
	ResourceID      string
	Title           *string
	Meta            map[string]any
	RootID          *string
	UserID          string
	WorkspaceID     *string
	DeletedByUserID *string
	DeletedAt       time.Time
	ExpiresAt       time.Time
	CreatedAt       time.Time
	ProjectID       *string
}

// TrashCursor is the (deleted_at, id) keyset position for List.
type TrashCursor struct {
	DeletedAt time.Time
	ID        string
}

// TrashListParams configures TrashStore.List. ResourceTypes nil or empty
// selects every supported resource type; a non-empty list restricts the
// result to those types. Visibility selects one side of a workspace bin;
// empty restricts workspace lists to the caller's own deletions.
type TrashListParams struct {
	ResourceTypes []string
	Cursor        *TrashCursor
	Limit         int
	Visibility    string
}

// TrashListResult is one recycle-bin page plus the matching total before
// cursor/limit.
type TrashListResult struct {
	Items      []*TrashItemRecord
	Total      int64
	NextCursor *TrashCursor
}

// TrashResourceSpec identifies one conversation resource to move into the
// recycle bin.
type TrashResourceSpec struct {
	ResourceType string
	ResourceID   string
}

// TrashPurgeResult reports one atomic purge batch.
type TrashPurgeResult struct {
	RemovedItemIDs     []string
	RemovedResourceIDs []string
}

// EmptyTrashParams configures EmptyTrash. ExpiredOnly restricts the sweep to
// roots whose expires_at is at or before the store clock.
type EmptyTrashParams struct {
	ResourceTypes []string
	ExpiredOnly   bool
	Limit         int
	Visibility    string
}

// EmptyTrashResult reports one EmptyTrash batch.
type EmptyTrashResult struct {
	RemovedItemIDs []string
	PurgedCount    int64
	HasMore        bool
}

const trashItemColumns = `id::text, resource_type, resource_id, title, meta,
	root_id::text, user_id, workspace_id, deleted_by_user_id, deleted_at,
	expires_at, created_at, project_id`

type trashEntry struct {
	ResourceType string
	ResourceID   string
	Title        *string
	Meta         map[string]any
	ProjectID    *string
}

func validateTrashEntry(entry trashEntry) error {
	if _, ok := core.NormalizeTrashResourceType(entry.ResourceType); !ok {
		return invalidInputError("register trash item", "resource type is not a known conversation trash type")
	}
	if strings.TrimSpace(entry.ResourceID) == "" {
		return invalidInputError("register trash item", "resource id is required")
	}
	return nil
}

func scanTrashItem(row rowScanner) (*TrashItemRecord, error) {
	var (
		rec             TrashItemRecord
		title           sql.NullString
		metaRaw         []byte
		rootID          sql.NullString
		workspaceID     sql.NullString
		deletedByUserID sql.NullString
		projectID       sql.NullString
	)
	if err := row.Scan(
		&rec.ID,
		&rec.ResourceType,
		&rec.ResourceID,
		&title,
		&metaRaw,
		&rootID,
		&rec.UserID,
		&workspaceID,
		&deletedByUserID,
		&rec.DeletedAt,
		&rec.ExpiresAt,
		&rec.CreatedAt,
		&projectID,
	); err != nil {
		return nil, err
	}
	meta, err := decodeJSONObject(metaRaw)
	if err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Meta = meta
	rec.RootID = nullableString(rootID)
	rec.WorkspaceID = nullableString(workspaceID)
	rec.DeletedByUserID = nullableString(deletedByUserID)
	rec.ProjectID = nullableString(projectID)
	return &rec, nil
}

func scanTrashItemRows(rows *sql.Rows) ([]*TrashItemRecord, error) {
	items := make([]*TrashItemRecord, 0)
	for rows.Next() {
		item, err := scanTrashItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func conversationTrashResourceTypes(types []string) ([]string, error) {
	if len(types) == 0 {
		return core.ConversationTrashResourceTypes(), nil
	}
	seen := make(map[string]struct{}, len(types))
	result := make([]string, 0, len(types))
	for _, raw := range types {
		normalized, ok := core.NormalizeTrashResourceType(raw)
		if !ok {
			return nil, invalidInputError("validate trash resource types", "resource type is not a known conversation trash type")
		}
		if _, duplicate := seen[normalized]; duplicate {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

func normalizeTrashIDs(ids []string, op string) ([]string, error) {
	seen := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, invalidInputError(op, "ids must not contain a blank value")
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result, nil
}

// trashItemScopeSQL renders the caller's recycle-bin registry scope. Rows are
// owned by the member who pressed delete (`deleted_by_user_id`) with the same
// personal/workspace compat rules as content tables.
func trashItemScopeSQL(b *queryBuilder, userID, workspaceID string) string {
	conditions := []string{
		"COALESCE(trash_items.deleted_by_user_id, trash_items.user_id) = " + b.add(userID),
	}
	if workspaceID == "" {
		conditions = append(conditions,
			"trash_items.user_id = "+b.add(userID),
			"trash_items.workspace_id IS NULL",
		)
	} else {
		conditions = append(conditions, "trash_items.workspace_id = "+b.add(workspaceID))
	}
	return "(" + strings.Join(conditions, " AND ") + ")"
}

func trashRowUserWorkspaceScopeSQL(b *queryBuilder, userID, workspaceID string) string {
	if workspaceID == "" {
		return "(trash_items.user_id = " + b.add(userID) + " AND trash_items.workspace_id IS NULL)"
	}
	return "(trash_items.workspace_id = " + b.add(workspaceID) + ")"
}
