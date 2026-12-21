// Package editlock implements the baseline EditLockService Redis domain
// (apps/server/src/services/editLock/index.ts): a 30-second advisory lease per
// resource stored under `editlock:<type>:<id>` on the AgentRuntime Redis
// client. Every operation is fail-open at the caller; Redis errors are
// returned to the adapter caller, which maps them to the unlocked state.
package editlock

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// TTLSeconds mirrors EDIT_LOCK_TTL_SECONDS in the baseline service.
const TTLSeconds = 30

// LeaseTTL is the Duration form of TTLSeconds.
const LeaseTTL = TTLSeconds * time.Second

// Key builds the unprefixed AgentRuntime key `editlock:<type>:<id>`.
func Key(resourceType, resourceID string) string {
	return "editlock:" + resourceType + ":" + resourceID
}

// Result mirrors EditLockResult.
type Result struct {
	ExpiresAt     *time.Time
	HolderID      string
	LockedByOther bool
	OwnerID       string
}

// ActiveLock mirrors ActiveEditLock.
type ActiveLock struct {
	ExpiresAt *time.Time
	OwnerID   string
	UserID    string
}

// Store is the Redis-backed edit lease store.
type Store struct {
	mgr   *platformredis.Manager
	clock func() time.Time
}

// Option customizes a Store.
type Option func(*Store)

// WithClock overrides the clock used to stamp lease expiries.
func WithClock(clock func() time.Time) Option {
	return func(s *Store) {
		if clock != nil {
			s.clock = clock
		}
	}
}

// New builds an edit lock store over mgr. A nil manager behaves as disabled
// Redis (all operations report unlocked).
func New(mgr *platformredis.Manager, opts ...Option) *Store {
	store := &Store{mgr: mgr, clock: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(store)
		}
	}
	return store
}

type storedLock struct {
	ExpiresAt string `json:"expiresAt"`
	OwnerID   string `json:"ownerId"`
	UserID    string `json:"userId"`
}

var releaseScript = platformredis.NewScript(`
local raw = redis.call('get', KEYS[1])
if not raw then
  return 0
end
if raw == ARGV[2] then
  return redis.call('del', KEYS[1])
end
local ok, decoded = pcall(cjson.decode, raw)
if ok and decoded["userId"] == ARGV[2] and decoded["ownerId"] == ARGV[1] then
  return redis.call('del', KEYS[1])
end
return 0
`)

func (s *Store) now() time.Time {
	if s != nil && s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

func (s *Store) serialize(ownerID string) (string, time.Time) {
	expiresAt := s.now().UTC().Add(LeaseTTL)
	encoded, _ := json.Marshal(storedLock{
		ExpiresAt: expiresAt.Format(time.RFC3339Nano),
		OwnerID:   ownerID,
		UserID:    "",
	})
	return string(encoded), expiresAt
}

func serializeFor(userID, ownerID string, expiresAt time.Time) string {
	encoded, _ := json.Marshal(storedLock{
		ExpiresAt: expiresAt.Format(time.RFC3339Nano),
		OwnerID:   ownerID,
		UserID:    userID,
	})
	return string(encoded)
}

func parseStored(raw string) ActiveLock {
	var parsed struct {
		ExpiresAt any `json:"expiresAt"`
		OwnerID   any `json:"ownerId"`
		UserID    any `json:"userId"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		if userID, ok := parsed.UserID.(string); ok {
			lock := ActiveLock{UserID: userID}
			if ownerID, ok := parsed.OwnerID.(string); ok && ownerID != "" {
				lock.OwnerID = ownerID
			}
			if expires, ok := parsed.ExpiresAt.(string); ok && expires != "" {
				if parsedTime, err := time.Parse(time.RFC3339Nano, expires); err == nil {
					lock.ExpiresAt = &parsedTime
				}
			}
			return lock
		}
	}
	// Rolling-deploy compatibility: legacy deployments stored a bare user id.
	return ActiveLock{UserID: raw}
}

func (s *Store) held(userID, ownerID string, expiresAt time.Time) Result {
	expiry := expiresAt
	return Result{ExpiresAt: &expiry, HolderID: userID, OwnerID: ownerID}
}

func (s *Store) client(ctx context.Context) *platformredis.ScopedClient {
	if s == nil || s.mgr == nil {
		return nil
	}
	return s.mgr.AgentRuntimeClient(ctx)
}

// Acquire claims or refreshes the lease for one resource. The same user always
// refreshes/takes over with the new owner id, matching the baseline ghost-tab
// behavior; a different user receives LockedByOther with the current holder.
func (s *Store) Acquire(
	ctx context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (Result, error) {
	client := s.client(ctx)
	if client == nil {
		return Result{}, nil
	}
	key := Key(resourceType, resourceID)
	expiresAt := s.now().UTC().Add(LeaseTTL)
	nextLock := serializeFor(userID, ownerID, expiresAt)

	claimed, err := client.SetNX(ctx, key, nextLock, LeaseTTL)
	if err != nil {
		return Result{}, err
	}
	if claimed {
		return s.held(userID, ownerID, expiresAt), nil
	}

	raw, ok, err := client.Get(ctx, key)
	if err != nil {
		return Result{}, err
	}
	if ok {
		holder := parseStored(raw)
		if holder.UserID == userID {
			if err := client.Set(ctx, key, nextLock, LeaseTTL); err != nil {
				return Result{}, err
			}
			return s.held(userID, ownerID, expiresAt), nil
		}
		return Result{
			ExpiresAt:     holder.ExpiresAt,
			HolderID:      holder.UserID,
			LockedByOther: true,
			OwnerID:       holder.OwnerID,
		}, nil
	}

	// Freed between the NX and the GET — try once more, matching baseline.
	reclaimed, err := client.SetNX(ctx, key, nextLock, LeaseTTL)
	if err != nil {
		return Result{}, err
	}
	if reclaimed {
		return s.held(userID, ownerID, expiresAt), nil
	}
	return Result{}, nil
}

// GetActive returns the stored lease or nil when unlocked / missing.
func (s *Store) GetActive(
	ctx context.Context,
	resourceType string,
	resourceID string,
) (*ActiveLock, error) {
	client := s.client(ctx)
	if client == nil {
		return nil, nil
	}
	raw, ok, err := client.Get(ctx, Key(resourceType, resourceID))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	lock := parseStored(raw)
	return &lock, nil
}

// Release compare-and-deletes the lease only when caller userID still owns it
// (and, for JSON leases, the ownerID matches). It returns whether a lease was
// deleted.
func (s *Store) Release(
	ctx context.Context,
	userID string,
	resourceType string,
	resourceID string,
	ownerID string,
) (bool, error) {
	client := s.client(ctx)
	if client == nil {
		return false, nil
	}
	key := Key(resourceType, resourceID)
	result, err := client.EvalScript(ctx, releaseScript, []string{key}, ownerID, userID)
	if err != nil {
		return false, err
	}
	deleted, ok := result.(int64)
	if !ok {
		return false, nil
	}
	return deleted == 1, nil
}

// IsLegacyUserID reports whether raw looks like a bare user id rather than a
// JSON lease payload. Exposed for tests and diagnostics.
func IsLegacyUserID(raw string) bool {
	return !strings.HasPrefix(strings.TrimSpace(raw), "{")
}
