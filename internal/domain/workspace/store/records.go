package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Optional distinguishes an omitted patch field from a provided value,
// including an explicit SQL NULL for pointer fields.
type Optional[T any] struct {
	Set   bool
	Value T
}

// SetOptional marks value as provided in a patch.
func SetOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// ClearOptional marks a nullable field as explicitly provided with SQL NULL.
func ClearOptional[T any]() Optional[T] {
	return Optional[T]{Set: true}
}

// WorkspaceStoreOptions configures a per-request WorkspaceStore.
type WorkspaceStoreOptions struct {
	// UserID is the authenticated caller. Create assigns it as primary owner;
	// list/count operations scope by its active memberships; update requires
	// an active Admin/Owner membership; delete and ownership transfer require
	// the primary owner.
	UserID string
	// WorkspaceID optionally pins single-workspace operations to one
	// workspace. nil or a blank value leaves the store unscoped.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// WorkspaceRecord mirrors one row of public.workspaces. Nullable columns are
// represented with pointers. Settings is decoded when the JSONB value is an
// object; SQL NULL, JSON null, and non-object JSON values yield nil.
type WorkspaceRecord struct {
	ID             string
	Slug           string
	Name           string
	Description    *string
	Avatar         *string
	PrimaryOwnerID string
	Settings       map[string]any
	Frozen         bool
	FrozenReason   *string
	FrozenAt       *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// UserWorkspace is a workspace joined with the caller's membership role, as
// returned by WorkspaceModel.listUserWorkspaces.
type UserWorkspace struct {
	WorkspaceRecord
	Role string
}

// CreateWorkspaceInput is the create payload. ID and Settings are optional
// native extensions: an empty ID generates a 16-character NanoID matching the
// schema default, and nil Settings stores the schema default '{}'.
type CreateWorkspaceInput struct {
	ID          string
	Name        string
	Slug        string
	Description *string
	Avatar      *string
	Settings    map[string]any
}

// WorkspaceUpdate is the patch accepted by WorkspaceStore.Update. It mirrors
// the editable columns accepted by WorkspaceModel.update.
type WorkspaceUpdate struct {
	Avatar      Optional[*string]
	Description Optional[*string]
	Name        Optional[string]
	Slug        Optional[string]
}

// TransferOwnershipResult mirrors WorkspaceModel.transferPrimaryOwnership.
type TransferOwnershipResult struct {
	WorkspaceID                string
	PreviousPrimaryOwnerUserID string
	NewPrimaryOwnerUserID      string
	UpdatedAt                  time.Time
}

// WorkspaceMemberStoreOptions configures a per-request WorkspaceMemberStore.
type WorkspaceMemberStoreOptions struct {
	// UserID is the authenticated actor used for permission checks.
	UserID string
	// WorkspaceID optionally pins every operation to one workspace. nil or a
	// blank value allows an explicit workspace ID per call.
	WorkspaceID *string
	// Clock supplies timestamps written by the store. Nil means time.Now.
	Clock func() time.Time
}

// WorkspaceMemberRecord mirrors one row of public.workspace_members.
// DeletedAt is the membership tombstone (deleted_at IS NULL means active).
// Config is decoded when the JSONB value is an object.
type WorkspaceMemberRecord struct {
	WorkspaceID      string
	UserID           string
	Role             string
	Title            *string
	Responsibilities *string
	Config           map[string]any
	JoinedAt         time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
}

// AddMemberInput is the payload accepted by WorkspaceMemberStore.AddMember.
// An empty Role defaults to "member".
type AddMemberInput struct {
	WorkspaceID string
	UserID      string
	Role        string
}

// ListMembersOptions controls whether soft-deleted memberships are returned.
type ListMembersOptions struct {
	IncludeDeleted bool
}

// MemberProfileUpdate is a patch for title, responsibilities, and the two
// WorkspaceMemberConfig keys. A nil pointer clears the field or removes the
// config key; an omitted (Set=false) field stays unchanged.
type MemberProfileUpdate struct {
	Title            Optional[*string]
	Responsibilities Optional[*string]
	Nickname         Optional[*string]
	BadgeColor       Optional[*string]
}

// RemoveMemberResult reports a member removal (or leave) and the rows cleaned
// across domain-owned tables in the same transaction.
type RemoveMemberResult struct {
	Removed                    bool
	TeamMembershipsRemoved     int64
	RemovedDeviceIDs           []string
	ResourcePermissionsRemoved int64
	ProjectMembersRemoved      int64
	TaskAssignmentsCleared     int64
}

const workspaceColumns = `id, slug, name, description, avatar, primary_owner_id,
	settings, frozen, frozen_reason, frozen_at, created_at, updated_at`

const joinedWorkspaceColumns = `w.id, w.slug, w.name, w.description, w.avatar,
	w.primary_owner_id, w.settings, w.frozen, w.frozen_reason, w.frozen_at,
	w.created_at, w.updated_at`

const memberColumns = `workspace_id, user_id, role, title, responsibilities,
	config, joined_at, updated_at, deleted_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func normalizeWorkspaceID(workspaceID *string) string {
	if workspaceID == nil {
		return ""
	}
	return strings.TrimSpace(*workspaceID)
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time
	return &v
}

func nullableStringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func encodeJSONObject(value map[string]any) (string, error) {
	if value == nil {
		value = map[string]any{}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal json object: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONObject(raw []byte) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("unmarshal json object: %w", err)
	}
	object, _ := value.(map[string]any)
	return object, nil
}

func scanWorkspace(row rowScanner) (*WorkspaceRecord, error) {
	var (
		rec          WorkspaceRecord
		description  sql.NullString
		avatar       sql.NullString
		settingsRaw  []byte
		frozenReason sql.NullString
		frozenAt     sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Slug,
		&rec.Name,
		&description,
		&avatar,
		&rec.PrimaryOwnerID,
		&settingsRaw,
		&rec.Frozen,
		&frozenReason,
		&frozenAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return nil, err
	}
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.Settings = settings
	rec.FrozenReason = nullableString(frozenReason)
	rec.FrozenAt = nullableTime(frozenAt)
	return &rec, nil
}

func scanUserWorkspace(row rowScanner) (*UserWorkspace, error) {
	var (
		rec          UserWorkspace
		description  sql.NullString
		avatar       sql.NullString
		settingsRaw  []byte
		frozenReason sql.NullString
		frozenAt     sql.NullTime
	)
	if err := row.Scan(
		&rec.ID,
		&rec.Slug,
		&rec.Name,
		&description,
		&avatar,
		&rec.PrimaryOwnerID,
		&settingsRaw,
		&rec.Frozen,
		&frozenReason,
		&frozenAt,
		&rec.CreatedAt,
		&rec.UpdatedAt,
		&rec.Role,
	); err != nil {
		return nil, err
	}
	settings, err := decodeJSONObject(settingsRaw)
	if err != nil {
		return nil, err
	}
	rec.Description = nullableString(description)
	rec.Avatar = nullableString(avatar)
	rec.Settings = settings
	rec.FrozenReason = nullableString(frozenReason)
	rec.FrozenAt = nullableTime(frozenAt)
	return &rec, nil
}

func scanWorkspaceMember(row rowScanner) (*WorkspaceMemberRecord, error) {
	var (
		rec              WorkspaceMemberRecord
		title            sql.NullString
		responsibilities sql.NullString
		configRaw        []byte
		deletedAt        sql.NullTime
	)
	if err := row.Scan(
		&rec.WorkspaceID,
		&rec.UserID,
		&rec.Role,
		&title,
		&responsibilities,
		&configRaw,
		&rec.JoinedAt,
		&rec.UpdatedAt,
		&deletedAt,
	); err != nil {
		return nil, err
	}
	config, err := decodeJSONObject(configRaw)
	if err != nil {
		return nil, err
	}
	rec.Title = nullableString(title)
	rec.Responsibilities = nullableString(responsibilities)
	rec.Config = config
	rec.DeletedAt = nullableTime(deletedAt)
	return &rec, nil
}
