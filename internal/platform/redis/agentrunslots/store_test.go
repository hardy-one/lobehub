package agentrunslots_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentrunslots"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func intPtr(v int) *int { return &v }

func TestAgentRunSlotsRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentrunslots.New(env.Manager)
	ttl := 60 * time.Second

	slotsKey := func(userID string) string {
		return env.FullKey(platformredis.ScopeAgentRun, agentrunslots.Key(userID))
	}

	t.Run("enforces limit and re-admits after release", func(t *testing.T) {
		r1 := store.Acquire(ctx, "u1", "op-a", agentrunslots.AcquireOptions{Limit: intPtr(2), TTL: ttl})
		if r1.Status != agentrunslots.StatusAcquired || r1.InFlight != 1 {
			t.Fatalf("unexpected r1: %+v", r1)
		}
		r2 := store.Acquire(ctx, "u1", "op-b", agentrunslots.AcquireOptions{Limit: intPtr(2), TTL: ttl})
		if r2.Status != agentrunslots.StatusAcquired || r2.InFlight != 2 {
			t.Fatalf("unexpected r2: %+v", r2)
		}
		r3 := store.Acquire(ctx, "u1", "op-c", agentrunslots.AcquireOptions{Limit: intPtr(2), TTL: ttl})
		if r3.Status != agentrunslots.StatusFull || r3.InFlight != 2 {
			t.Fatalf("unexpected r3: %+v", r3)
		}

		store.Release(ctx, "u1", "op-a")
		r4 := store.Acquire(ctx, "u1", "op-c", agentrunslots.AcquireOptions{Limit: intPtr(2), TTL: ttl})
		if r4.Status != agentrunslots.StatusAcquired || r4.InFlight != 2 {
			t.Fatalf("unexpected r4: %+v", r4)
		}
	})

	t.Run("repeated acquire by same holder counts as one slot", func(t *testing.T) {
		store.Acquire(ctx, "u2", "op-a", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		r := store.Acquire(ctx, "u2", "op-a", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		if r.Status != agentrunslots.StatusAcquired || r.InFlight != 1 {
			t.Fatalf("unexpected repeated acquire: %+v", r)
		}
		hlen, err := env.Raw.HLen(ctx, slotsKey("u2")).Result()
		if err != nil || hlen != 1 {
			t.Fatalf("expected hlen=1, got (%d, %v)", hlen, err)
		}
	})

	t.Run("drops lapsed leases before counting", func(t *testing.T) {
		staleExp := strconv.FormatInt(env.Clock.Now().UnixMilli()-1, 10)
		if err := env.Raw.HSet(ctx, slotsKey("u3"), "op-stale", staleExp).Err(); err != nil {
			t.Fatalf("seed stale: %v", err)
		}
		r := store.Acquire(ctx, "u3", "op-new", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		if r.Status != agentrunslots.StatusAcquired || r.InFlight != 1 {
			t.Fatalf("unexpected acquire after stale cleanup: %+v", r)
		}
		exists, err := env.Raw.HExists(ctx, slotsKey("u3"), "op-stale").Result()
		if err != nil || exists {
			t.Fatalf("expected op-stale deleted, exists=%v err=%v", exists, err)
		}
	})

	t.Run("unchecked lease (nil limit) counts without refusing", func(t *testing.T) {
		store.Acquire(ctx, "u4", "op-a", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		r := store.Acquire(ctx, "u4", "op-resume", agentrunslots.AcquireOptions{Limit: nil, TTL: ttl})
		if r.Status != agentrunslots.StatusAcquired || r.InFlight != 2 {
			t.Fatalf("unexpected unchecked acquire: %+v", r)
		}
		rFull := store.Acquire(ctx, "u4", "op-c", agentrunslots.AcquireOptions{Limit: intPtr(2), TTL: ttl})
		if rFull.Status != agentrunslots.StatusFull || rFull.InFlight != 2 {
			t.Fatalf("expected full at 2, got %+v", rFull)
		}
	})

	t.Run("renews only existing lease and rebinds provisional holder", func(t *testing.T) {
		store.Renew(ctx, "u5", "op-missing", ttl)
		exists, _ := env.Raw.Exists(ctx, slotsKey("u5")).Result()
		if exists != 0 {
			t.Fatalf("renew on missing holder must not create key")
		}

		store.Acquire(ctx, "u5", "pending-1", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		store.Rebind(ctx, "u5", "pending-1", "op-real", ttl)
		keys, _ := env.Raw.HKeys(ctx, slotsKey("u5")).Result()
		if len(keys) != 1 || keys[0] != "op-real" {
			t.Fatalf("expected hkeys [op-real], got %v", keys)
		}

		// Rebind missing holder does nothing.
		store.Rebind(ctx, "u5", "nonexistent", "op-ghost", ttl)
		keys, _ = env.Raw.HKeys(ctx, slotsKey("u5")).Result()
		if len(keys) != 1 || keys[0] != "op-real" {
			t.Fatalf("rebind missing must not create op-ghost, got %v", keys)
		}

		beforeStr, _ := env.Raw.HGet(ctx, slotsKey("u5"), "op-real").Result()
		before, _ := strconv.ParseInt(beforeStr, 10, 64)
		env.Clock.Advance(500 * time.Millisecond)
		store.Renew(ctx, "u5", "op-real", ttl)
		afterStr, _ := env.Raw.HGet(ctx, slotsKey("u5"), "op-real").Result()
		after, _ := strconv.ParseInt(afterStr, 10, 64)
		if after <= before {
			t.Fatalf("expected renewed expiry %d > %d", after, before)
		}
		pttl, _ := env.Raw.PTTL(ctx, slotsKey("u5")).Result()
		if pttl <= ttl-5*time.Second {
			t.Fatalf("expected pttl close to %v, got %v", ttl, pttl)
		}
	})

	t.Run("returns unavailable when Redis is disabled", func(t *testing.T) {
		disabled := agentrunslots.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
		r := disabled.Acquire(ctx, "u6", "op-a", agentrunslots.AcquireOptions{Limit: intPtr(1), TTL: ttl})
		if r.Status != agentrunslots.StatusUnavailable {
			t.Fatalf("expected unavailable, got %+v", r)
		}
	})
}
