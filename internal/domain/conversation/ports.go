// Package conversation is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package conversation

import (
	"context"
	"errors"
)

// Errors a cross-domain trash adapter may return so the unified trash service
// can map them onto the same restore/purge failure codes as conversation
// resources.
var (
	// ErrTrashParentTrashed reports that restoring a root would place it under
	// a parent that is still in the recycle bin.
	ErrTrashParentTrashed = errors.New("conversation: trash parent is in the recycle bin")
	// ErrTrashNotFound reports that the requested trash root/resource is
	// missing, already restored/purged or outside caller scope.
	ErrTrashNotFound = errors.New("conversation: trash resource not found")
	// ErrTrashResourceInvalid reports that the resource id/type is malformed.
	ErrTrashResourceInvalid = errors.New("conversation: invalid trash resource")
	// ErrTrashPurgeBlocked reports that a root cannot be purged yet because a
	// related live resource or pending cleanup must be handled first.
	ErrTrashPurgeBlocked = errors.New("conversation: trash purge blocked")
)

// TrashResourceRef identifies one resource to move into the recycle bin.
type TrashResourceRef struct {
	ResourceType string
	ResourceID   string
}

// TrashRoot is the dependency-free snapshot of one trash_items root handed to
// a cross-domain adapter.
type TrashRoot struct {
	ItemID          string
	ResourceType    string
	ResourceID      string
	UserID          string
	WorkspaceID     *string
	DeletedByUserID *string
	ProjectID       *string
	Meta            map[string]any
}

// TrashChild is one registry row cascaded under a root.
type TrashChild struct {
	ItemID       string
	ResourceType string
	ResourceID   string
	Meta         map[string]any
}

// TrashDomainPort delegates recycle-bin operations for one or more resource
// kinds owned by another bounded context. Implementations must be scoped to
// the caller when constructed and reuse each domain's existing store cleanup.
type TrashDomainPort interface {
	// Supports reports whether this adapter handles resourceType.
	Supports(resourceType string) bool
	// TrashResources stamps the resources and registers their roots in
	// trash_items. Already-trashed resources owned by the caller are
	// idempotent.
	TrashResources(ctx context.Context, resources []TrashResourceRef) error
	// RestoreRoot clears the stamps for one root and its registered cascade.
	// A parent still in the recycle bin returns ErrTrashParentTrashed.
	RestoreRoot(ctx context.Context, root TrashRoot) error
	// PurgeRoot permanently removes one root and its cascade. The unified
	// service removes the registry rows after success.
	PurgeRoot(ctx context.Context, root TrashRoot, children []TrashChild) error
}

// TrashPortFactory builds a caller-scoped TrashDomainPort using the owning
// domain's database handle. The composition root constructs factories once.
type TrashPortFactory interface {
	NewPort(userID, workspaceID string) TrashDomainPort
}
