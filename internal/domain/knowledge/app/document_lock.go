package app

import (
	"context"
	"time"
)

// DocumentLockResult mirrors DocumentLockResult in the baseline document
// service: it reports the caller-visible lease state without exposing the
// storage key.
type DocumentLockResult struct {
	ExpiresAt     *time.Time
	HolderID      string
	LockedByOther bool
	OwnerID       string
}

// ActiveEditLock is the raw stored lease payload used by the lock guards.
type ActiveEditLock struct {
	ExpiresAt *time.Time
	OwnerID   string
	UserID    string
}

// DocumentEditLockStore is the Redis-backed collaborative edit-lease port.
// The default adapter is wiring.EditLockStore over platform/redis/editlock;
// implementations must be fail-open at the handler boundary (Redis errors
// report an unlocked state), matching EditLockService in the baseline.
type DocumentEditLockStore interface {
	AcquireEditLock(
		ctx context.Context,
		userID string,
		resourceType string,
		resourceID string,
		ownerID string,
	) (DocumentLockResult, error)
	GetActiveEditLock(
		ctx context.Context,
		resourceType string,
		resourceID string,
	) (*ActiveEditLock, error)
	ReleaseEditLock(
		ctx context.Context,
		userID string,
		resourceType string,
		resourceID string,
		ownerID string,
	) (bool, error)
}
