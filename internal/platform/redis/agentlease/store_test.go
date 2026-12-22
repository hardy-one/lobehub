package agentlease_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentlease"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestOperationLeaseRedisContentionRenewReleaseAndExpiry(t *testing.T) {
	env := redistest.NewEnv(t)
	store := agentlease.New(env.Manager)
	ctx := context.Background()
	operationID := "op_lease_1"

	acquired, err := store.Acquire(ctx, operationID, "worker-a", 1, time.Minute)
	if err != nil || !acquired {
		t.Fatalf("Acquire a = %v err=%v", acquired, err)
	}
	acquired, err = store.Acquire(ctx, operationID, "worker-b", 2, time.Minute)
	if err != nil || acquired {
		t.Fatalf("Acquire b while held = %v err=%v", acquired, err)
	}
	renewed, err := store.Renew(ctx, operationID, "worker-a", 1, time.Minute)
	if err != nil || !renewed {
		t.Fatalf("Renew a = %v err=%v", renewed, err)
	}
	renewed, err = store.Renew(ctx, operationID, "worker-a", 2, time.Minute)
	if err != nil || renewed {
		t.Fatalf("Renew mismatched fencing token = %v err=%v", renewed, err)
	}
	released, err := store.Release(ctx, operationID, "worker-b", 2)
	if err != nil || released {
		t.Fatalf("Release wrong owner = %v err=%v", released, err)
	}
	released, err = store.Release(ctx, operationID, "worker-a", 1)
	if err != nil || !released {
		t.Fatalf("Release a = %v err=%v", released, err)
	}
	acquired, err = store.Acquire(ctx, operationID, "worker-b", 2, time.Minute)
	if err != nil || !acquired {
		t.Fatalf("Acquire b after release = %v err=%v", acquired, err)
	}
	released, err = store.Release(ctx, operationID, "worker-b", 2)
	if err != nil || !released {
		t.Fatalf("Release b = %v err=%v", released, err)
	}

	// Expiry takeover: after the TTL elapses another owner can claim the key.
	if acquired, err = store.Acquire(ctx, operationID, "worker-c", 3, 60*time.Millisecond); err != nil || !acquired {
		t.Fatalf("Acquire c = %v err=%v", acquired, err)
	}
	time.Sleep(100 * time.Millisecond)
	acquired, err = store.Acquire(ctx, operationID, "worker-d", 4, time.Minute)
	if err != nil || !acquired {
		t.Fatalf("Acquire d after expiry = %v err=%v", acquired, err)
	}
}
