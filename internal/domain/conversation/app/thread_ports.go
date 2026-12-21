package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ThreadRepository is the persistence port consumed by ThreadService. The
// PostgreSQL implementation is store.ThreadStore; tests may substitute fakes.
type ThreadRepository interface {
	Create(ctx context.Context, input store.CreateThreadInput) (*store.ThreadRecord, error)
	FindByID(ctx context.Context, id string) (*store.ThreadRecord, error)
	Query(ctx context.Context, params store.QueryThreadsParams) (store.QueryThreadsResult, error)
	Update(ctx context.Context, id string, patch store.ThreadUpdate) (*store.ThreadRecord, error)
	Delete(ctx context.Context, id string) (int64, error)
	DeleteAll(ctx context.Context) (int64, error)
}
