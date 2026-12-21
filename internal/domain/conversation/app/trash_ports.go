package app

import (
	"context"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TrashRepository is the persistence port consumed by TrashService. The
// PostgreSQL implementation is store.TrashStore; tests may substitute fakes.
type TrashRepository interface {
	List(ctx context.Context, params store.TrashListParams) (store.TrashListResult, error)
	CountByType(ctx context.Context, resourceTypes []string, visibility string) (map[string]int64, error)
	Restore(ctx context.Context, ids []string) ([]*store.TrashItemRecord, error)
	Purge(ctx context.Context, ids []string) (store.TrashPurgeResult, error)
	Empty(ctx context.Context, params store.EmptyTrashParams) (store.EmptyTrashResult, error)
	TrashResources(ctx context.Context, resources []store.TrashResourceSpec) ([]*store.TrashItemRecord, error)
	FindRootsInScope(ctx context.Context, ids []string) ([]*store.TrashItemRecord, error)
	FindPrivateRootIDs(ctx context.Context, ids []string) (map[string]bool, error)
	FindManageableRootIDs(ctx context.Context, ids []string) (map[string]bool, error)
	FindChildrenByRootID(ctx context.Context, rootID string) ([]*store.TrashItemRecord, error)
	FindRootByResource(ctx context.Context, resourceType, resourceID string) (*store.TrashItemRecord, error)
	RemoveRootByID(ctx context.Context, itemID string) error
	CheckEmptyAccess(ctx context.Context, visibility string) error
	ListRootCandidates(
		ctx context.Context,
		resourceTypes []string,
		visibility string,
		expiredOnly bool,
		limit int,
	) ([]*store.TrashItemRecord, error)
}

// TrashFailure reports one root that failed in a partially successful batch.
// Code values mirror the public TrashFailure proto codes.
type TrashFailure struct {
	ItemID  string
	Code    string
	Message string
}

// TrashRestoreOutcome reports restored roots plus per-root failures.
type TrashRestoreOutcome struct {
	Items    []*store.TrashItemRecord
	Failures []TrashFailure
}

// TrashPurgeOutcome reports purged roots plus per-root failures.
type TrashPurgeOutcome struct {
	Result   store.TrashPurgeResult
	Failures []TrashFailure
}

// TrashEmptyOutcome reports one bounded empty-trash batch.
type TrashEmptyOutcome struct {
	RemovedItemIDs []string
	PurgedCount    int64
	HasMore        bool
	Failures       []TrashFailure
}

// TrashResourcesOutcome reports registered roots plus per-resource failures.
type TrashResourcesOutcome struct {
	Items    []*store.TrashItemRecord
	Failures []TrashFailure
}

// TrashSweepRepository is the global (cross-scope) registry port used by the
// background sweep worker. The PostgreSQL implementation reads expired roots
// across every actor and prunes orphan registry rows.
type TrashSweepRepository interface {
	ListExpiredRoots(
		ctx context.Context,
		now time.Time,
		limit int,
		resourceTypes []string,
	) ([]*store.TrashItemRecord, error)
	PruneOrphans(ctx context.Context, resourceTypes []string) (int64, error)
}

// SweepScopeFactory builds a service scoped to the root's owner/deleter so
// the sweep can purge each root under that actor's scope.
type SweepScopeFactory interface {
	ForRoot(root *store.TrashItemRecord) (*TrashService, error)
}

// PortFactory builds a caller-scoped TrashDomainPort.
type PortFactory = conversation.TrashPortFactory
