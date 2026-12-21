package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// TrashRepository is the persistence port consumed by TrashService. The
// PostgreSQL implementation is store.TrashStore; tests may substitute fakes.
type TrashRepository interface {
	List(ctx context.Context, params store.TrashListParams) (store.TrashListResult, error)
	CountByType(ctx context.Context, resourceTypes []string) (map[string]int64, error)
	Restore(ctx context.Context, ids []string) ([]*store.TrashItemRecord, error)
	Purge(ctx context.Context, ids []string) (store.TrashPurgeResult, error)
	Empty(ctx context.Context, params store.EmptyTrashParams) (store.EmptyTrashResult, error)
	TrashResources(ctx context.Context, resources []store.TrashResourceSpec) ([]*store.TrashItemRecord, error)
}
