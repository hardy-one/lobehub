package threadstartfence

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

const (
	// FenceTTL matches FENCE_TTL_MS = 30s in apps/server/src/services/redis/threadStartFence.ts.
	FenceTTL = 30 * time.Second
	// RetryDelay matches RETRY_DELAY_MS = 100ms in threadStartFence.ts.
	RetryDelay = 100 * time.Millisecond
)

// Status is the outcome of Acquire.
type Status string

const (
	StatusHeld        Status = "held"
	StatusBusy        Status = "busy"
	StatusUnavailable Status = "unavailable"
)

var releaseScript = platformredis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end
return 0
`)

// Key builds the relative Redis key `thread_start:v1:{threadId}` under scope agentSteer.
func Key(threadID string) string {
	return "thread_start:v1:" + threadID
}

// Store implements the threadStartFence Redis domain (apps/server/src/services/redis/threadStartFence.ts).
type Store struct {
	mgr        *platformredis.Manager
	retryDelay time.Duration
}

// New creates a threadStartFence Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{
		mgr:        mgr,
		retryDelay: RetryDelay,
	}
}

// Acquire waits up to wait for the thread start fence using SET NX PX 30s.
// Returns StatusHeld when acquired, StatusBusy when held by another owner for the full wait,
// or StatusUnavailable when Redis is unavailable or returns an error.
func (s *Store) Acquire(ctx context.Context, threadID, owner string, wait time.Duration) Status {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return StatusUnavailable
	}

	key := Key(threadID)
	deadline := s.mgr.Clock().Now().Add(wait)
	for {
		ok, err := client.SetNX(ctx, key, owner, FenceTTL)
		if err != nil {
			return StatusUnavailable
		}
		if ok {
			return StatusHeld
		}
		if !s.mgr.Clock().Now().Before(deadline) {
			return StatusBusy
		}
		timer := time.NewTimer(s.retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return StatusUnavailable
		case <-timer.C:
		}
	}
}

// Release releases the fence only if its stored owner matches owner (best effort).
func (s *Store) Release(ctx context.Context, threadID, owner string) {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentSteer)
	if client == nil {
		return
	}
	_, _ = client.EvalScript(ctx, releaseScript, []string{Key(threadID)}, owner)
}
