package taskrundelivery_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/taskrundelivery"
)

func TestTaskRunDeliveryStateMachine(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := taskrundelivery.New(env.Manager)

	opID := "op_delivery_1"
	physKey := env.FullKey(platformredis.ScopeAgentRun, "task_run_delivery:v1:"+opID)

	// 1. First claim acquires 10m settling lease.
	if got := store.Claim(ctx, opID); got != taskrundelivery.ClaimClaimed {
		t.Fatalf("first claim: got %q, want claimed", got)
	}
	leaseTTL, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || leaseTTL < 9*time.Minute || leaseTTL > taskrundelivery.LeaseTTL {
		t.Fatalf("unexpected settling TTL %v (err=%v)", leaseTTL, err)
	}

	// 2. Concurrent redelivery sees in-progress.
	if got := store.Claim(ctx, opID); got != taskrundelivery.ClaimInProgress {
		t.Fatalf("second claim while settling: got %q, want in-progress", got)
	}

	// 3. Release frees the lease so another delivery can claim it.
	store.Release(ctx, opID)
	if got := store.Claim(ctx, opID); got != taskrundelivery.ClaimClaimed {
		t.Fatalf("claim after release: got %q, want claimed", got)
	}

	// 4. MarkSettled sets 3d settled marker; later claims return settled.
	store.MarkSettled(ctx, opID)
	if got := store.Claim(ctx, opID); got != taskrundelivery.ClaimSettled {
		t.Fatalf("claim after MarkSettled: got %q, want settled", got)
	}
	settledTTL, err := env.Raw.PTTL(ctx, physKey).Result()
	if err != nil || settledTTL < 71*time.Hour || settledTTL > taskrundelivery.SettledTTL {
		t.Fatalf("unexpected settled TTL %v (err=%v)", settledTTL, err)
	}

	// 5. Disabled Redis returns unavailable.
	disabled := taskrundelivery.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if got := disabled.Claim(ctx, opID); got != taskrundelivery.ClaimUnavailable {
		t.Fatalf("disabled claim: got %q, want unavailable", got)
	}
}
