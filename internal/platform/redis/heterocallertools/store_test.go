package heterocallertools_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/heterocallertools"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestHeteroCallerToolsPatientClientAndLuaLifecycle(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := heterocallertools.New(env.Manager)

	if !store.Available() {
		t.Fatalf("expected Available()=true")
	}

	// Open ScopeAgentRun circuit breaker: heteroCallerTools MUST still succeed because
	// it uses Manager.PatientClient (heteroCallerTools.ts:6-8).
	env.Manager.OpenCircuit(platformredis.ScopeAgentRun)
	if env.Manager.ServiceClient(ctx, platformredis.ScopeAgentRun) != nil {
		t.Fatalf("precondition: ServiceClient should be nil while circuit is open")
	}

	opID := "op_hct_1"
	call2 := heterocallertools.PendingCall{ID: "tc_2", Name: "writeFile", Arguments: `{"p":"b"}`, CreatedAt: 200}
	call1 := heterocallertools.PendingCall{ID: "tc_1", Name: "readFile", Arguments: `{"p":"a"}`, CreatedAt: 100}

	if err := store.Add(ctx, opID, call2); err != nil {
		t.Fatalf("Add call2: %v", err)
	}
	if err := store.Add(ctx, opID, call1); err != nil {
		t.Fatalf("Add call1: %v", err)
	}

	// List returns pending calls sorted ascending by CreatedAt.
	listed, err := store.List(ctx, opID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "tc_1" || listed[1].ID != "tc_2" {
		t.Fatalf("expected [tc_1, tc_2] sorted by createdAt, got %+v", listed)
	}

	// Verify pending hash key & 2h TTL.
	pendingPhys := env.FullKey(platformredis.ScopeAgentRun, "hetero_caller_tools:v1:"+opID)
	ttl, err := env.Raw.TTL(ctx, pendingPhys).Result()
	if err != nil || ttl < time.Hour || ttl > heterocallertools.KeyTTL {
		t.Fatalf("unexpected pending TTL %v (err=%v)", ttl, err)
	}

	// Take atomically moves tc_1 to settled and ignores nonexistent tc_missing.
	taken, err := store.Take(ctx, opID, []string{"tc_1", "tc_missing"})
	if err != nil || !reflect.DeepEqual(taken, []string{"tc_1"}) {
		t.Fatalf("Take: (%v, %v)", taken, err)
	}
	// Redelivered Add of already-settled tc_1 MUST be ignored (HEXISTS KEYS[2] == 1 -> return 0).
	if err := store.Add(ctx, opID, call1); err != nil {
		t.Fatalf("redelivered Add: %v", err)
	}
	listedAfterTake, err := store.List(ctx, opID)
	if err != nil || len(listedAfterTake) != 1 || listedAfterTake[0].ID != "tc_2" {
		t.Fatalf("expected settled tc_1 not to reappear, got (%+v, %v)", listedAfterTake, err)
	}

	// Restore moves tc_1 back from settled to pending.
	if err := store.Restore(ctx, opID, []heterocallertools.PendingCall{call1}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	listedAfterRestore, err := store.List(ctx, opID)
	if err != nil || len(listedAfterRestore) != 2 || listedAfterRestore[0].ID != "tc_1" {
		t.Fatalf("expected tc_1 restored, got (%+v, %v)", listedAfterRestore, err)
	}

	// Clear deletes both pending and settled keys.
	store.Clear(ctx, opID)
	settledPhys := env.FullKey(platformredis.ScopeAgentRun, "hetero_caller_tools:v1:"+opID+":settled")
	if exists, err := env.Raw.Exists(ctx, pendingPhys, settledPhys).Result(); err != nil || exists != 0 {
		t.Fatalf("expected both keys cleared, exists=%d err=%v", exists, err)
	}

	// Disabled Redis returns ErrNotConfigured on Add/List/Take/Restore and Available()=false.
	disabled := heterocallertools.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if disabled.Available() {
		t.Fatalf("expected Available()=false when disabled")
	}
	if err := disabled.Add(ctx, opID, call1); !errors.Is(err, heterocallertools.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}
