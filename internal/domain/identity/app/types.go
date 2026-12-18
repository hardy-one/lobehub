package app

import (
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// ActorContext is the authenticated caller plus the workspace facts used by
// the pure identity.PermissionEvaluator. Membership is the caller's
// workspace_members state (active/removed/non-member); PermissionCodes are the
// effective workspace permission codes. ResolveActor fills both from the
// database.
type ActorContext struct {
	UserID          string
	WorkspaceID     string
	Membership      identity.WorkspaceMembership
	PermissionCodes []string
}

// UserProfile mirrors the baseline UserProfile response shape
// (packages/openapi/src/types/workspace.type.ts). Nullable columns are pointers.
type UserProfile struct {
	Avatar   *string `json:"avatar"`
	Email    *string `json:"email"`
	FullName *string `json:"fullName"`
	ID       string  `json:"id"`
	Username *string `json:"username"`
}

// Collaborator mirrors the baseline Collaborator response shape
// (packages/openapi/src/types/collaborator.type.ts).
type Collaborator struct {
	AccessLevel identity.AccessLevel `json:"accessLevel"`
	CreatedAt   time.Time            `json:"createdAt"`
	User        *UserProfile         `json:"user"`
	UserID      string               `json:"userId"`
}

// GeneralAccess mirrors the baseline GeneralAccess response shape.
type GeneralAccess struct {
	AccessLevel identity.AccessLevel `json:"accessLevel"`
	CanManage   bool                 `json:"canManage"`
	CreatorID   string               `json:"creatorId"`
	Visibility  string               `json:"visibility"`
}

// AddedCollaborators mirrors the REST AddedCollaborators shape: the grants as
// they stand for the requested users after the add.
type AddedCollaborators struct {
	Items []Collaborator `json:"items"`
}

// DeletedResource mirrors the baseline DeletedResource shape returned by
// removeCollaborator.
type DeletedResource struct {
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
}

// AddCollaboratorsInput is the addCollaborators operation input.
type AddCollaboratorsInput struct {
	ResourceType identity.ResourceType
	ResourceID   string
	AccessLevel  identity.AccessLevel
	UserIDs      []string
}

// SetGeneralAccessInput is the setGeneralAccess operation input.
// AccessLevel and LegacyRole are both optional, but at least one must be
// present (bad request otherwise). When both are set, AccessLevel wins, matching
// the baseline `input.accessLevel ?? legacyRole` resolution.
type SetGeneralAccessInput struct {
	ResourceType identity.ResourceType
	ResourceID   string
	AccessLevel  *identity.AccessLevel
	LegacyRole   string // "editor" | "viewer"
}
