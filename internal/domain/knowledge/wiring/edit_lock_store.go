package wiring

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/editlock"
)

var _ app.DocumentEditLockStore = (*EditLockStore)(nil)

// editLockBackend is the platform/redis/editlock surface used by the adapter.
type editLockBackend interface {
	Acquire(
		ctx context.Context,
		userID string,
		resourceType string,
		resourceID string,
		ownerID string,
	) (editlock.Result, error)
	GetActive(
		ctx context.Context,
		resourceType string,
		resourceID string,
	) (*editlock.ActiveLock, error)
	Release(
		ctx context.Context,
		userID string,
		resourceType string,
		resourceID string,
		ownerID string,
	) (bool, error)
}

// EditLockStore adapts platform/redis/editlock to the knowledge app port.
// Errors are returned to the API handler, which applies the baseline
// fail-open policy (Redis outage reports unlocked).
type EditLockStore struct {
	backend editLockBackend
}

// NewEditLockStore wraps a concrete editlock backend (used by tests with a
// real Redis manager).
func NewEditLockStore(backend editLockBackend) *EditLockStore {
	return &EditLockStore{backend: backend}
}

// NewEditLockStoreFromManager builds the default adapter over the supplied
// Redis manager.
func NewEditLockStoreFromManager(mgr *redis.Manager) *EditLockStore {
	return NewEditLockStore(editlock.New(mgr))
}

// NewEditLockStoreFromEnv builds the default adapter from REDIS_* env.
func NewEditLockStoreFromEnv() *EditLockStore {
	return NewEditLockStoreFromManager(redis.NewManager(redis.ConfigFromEnv()))
}

func (s *EditLockStore) AcquireEditLock(
	ctx context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (app.DocumentLockResult, error) {
	if s == nil || s.backend == nil {
		return app.DocumentLockResult{}, nil
	}
	result, err := s.backend.Acquire(ctx, userID, resourceType, resourceID, ownerID)
	if err != nil {
		return app.DocumentLockResult{}, err
	}
	return app.DocumentLockResult{
		ExpiresAt:     result.ExpiresAt,
		HolderID:      result.HolderID,
		LockedByOther: result.LockedByOther,
		OwnerID:       result.OwnerID,
	}, nil
}

func (s *EditLockStore) GetActiveEditLock(
	ctx context.Context,
	resourceType string,
	resourceID string,
) (*app.ActiveEditLock, error) {
	if s == nil || s.backend == nil {
		return nil, nil
	}
	active, err := s.backend.GetActive(ctx, resourceType, resourceID)
	if err != nil || active == nil {
		return nil, err
	}
	return &app.ActiveEditLock{
		ExpiresAt: active.ExpiresAt,
		OwnerID:   active.OwnerID,
		UserID:    active.UserID,
	}, nil
}

func (s *EditLockStore) ReleaseEditLock(
	ctx context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (bool, error) {
	if s == nil || s.backend == nil {
		return false, nil
	}
	return s.backend.Release(ctx, userID, resourceType, resourceID, ownerID)
}
