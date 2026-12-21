package wiring

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// DocumentEditLockKey mirrors lockKey('document', id) in
// apps/server/src/services/editLock/index.ts.
func DocumentEditLockKey(documentID string) string {
	return "editlock:document:" + documentID
}

// AllowAllDocumentEditLock is the fail-open default used when no lock backend
// is configured. The baseline EditLockService behaves the same when Redis is
// unavailable.
type AllowAllDocumentEditLock struct{}

// CanWriteDocument always allows the write.
func (AllowAllDocumentEditLock) CanWriteDocument(
	context.Context,
	app.Actor,
	string,
	*string,
) (bool, error) {
	return true, nil
}

// RedisDocumentEditLock mirrors EditLockService.canWrite for documents over
// the unprefixed AgentRuntime Redis client. Infrastructure failures fail open
// so a Redis outage never blocks saving.
type RedisDocumentEditLock struct {
	mgr *platformredis.Manager
}

// NewRedisDocumentEditLock builds the Redis-backed edit-lock checker. A nil
// manager behaves like Redis being disabled.
func NewRedisDocumentEditLock(mgr *platformredis.Manager) *RedisDocumentEditLock {
	return &RedisDocumentEditLock{mgr: mgr}
}

var (
	defaultEditLockOnce sync.Once
	defaultEditLock     app.DocumentEditLockChecker
)

func defaultDocumentEditLock() app.DocumentEditLockChecker {
	defaultEditLockOnce.Do(func() {
		defaultEditLock = NewRedisDocumentEditLock(
			platformredis.NewManager(platformredis.ConfigFromEnv()),
		)
	})
	return defaultEditLock
}

type storedEditLock struct {
	userID  string
	ownerID *string
}

func parseStoredEditLock(raw string) storedEditLock {
	var parsed struct {
		UserID  any `json:"userId"`
		OwnerID any `json:"ownerId"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		if userID, ok := parsed.UserID.(string); ok {
			holder := storedEditLock{userID: userID}
			if ownerID, ok := parsed.OwnerID.(string); ok {
				holder.ownerID = &ownerID
			}
			return holder
		}
	}
	return storedEditLock{userID: raw}
}

// CanWriteDocument mirrors EditLockService.canWrite:
//   - Redis disabled/unavailable -> true (fail-open);
//   - no lock -> allowed only when the caller did not supply ownerId;
//   - another member holds the lock -> false;
//   - an owner-scoped lock matches only the same ownerId.
func (l *RedisDocumentEditLock) CanWriteDocument(
	ctx context.Context,
	actor app.Actor,
	documentID string,
	lockOwnerID *string,
) (bool, error) {
	if l == nil || l.mgr == nil {
		return true, nil
	}
	client := l.mgr.AgentRuntimeClient(ctx)
	if client == nil {
		return true, nil
	}
	raw, ok, err := client.Get(ctx, DocumentEditLockKey(documentID))
	if err != nil {
		return true, nil
	}
	if !ok || raw == "" {
		return lockOwnerID == nil || *lockOwnerID == "", nil
	}
	holder := parseStoredEditLock(raw)
	if holder.userID != actor.UserID {
		return false, nil
	}
	if holder.ownerID != nil && *holder.ownerID != "" {
		return lockOwnerID != nil && *holder.ownerID == *lockOwnerID, nil
	}
	return true, nil
}
