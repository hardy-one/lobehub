package agentavailability_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentavailability"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentAvailabilityDevicesAndQuotas(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentavailability.New(env.Manager)

	// Device presence batch write & MGET read with missing/malformed entries.
	store.RememberDevices(ctx, "ws-1", map[string]agentavailability.CachedDevicePresence{
		"dev-1": {Online: true, ManagedPhase: agentavailability.PhaseRunning},
		"dev-2": {Online: false, ManagedPhase: agentavailability.PhaseSuspended},
	})

	// Seed a corrupt entry directly in Redis to ensure parse failure yields nil.
	corruptKey := env.FullKey(platformredis.ScopeAgentAvailability, agentavailability.DeviceKey("ws-1", "dev-corrupt"))
	if err := env.Raw.Set(ctx, corruptKey, "{bad-json", 30*time.Second).Err(); err != nil {
		t.Fatalf("seed corrupt: %v", err)
	}

	gotDevices := store.ReadDevices(ctx, "ws-1", []string{"dev-1", "dev-missing", "dev-corrupt", "dev-2"})
	if len(gotDevices) != 4 {
		t.Fatalf("expected 4 results, got %d", len(gotDevices))
	}
	if gotDevices[0] == nil || !gotDevices[0].Online || gotDevices[0].ManagedPhase != agentavailability.PhaseRunning {
		t.Fatalf("unexpected dev-1: %+v", gotDevices[0])
	}
	if gotDevices[1] != nil || gotDevices[2] != nil {
		t.Fatalf("expected nil for missing and corrupt devices, got %+v %+v", gotDevices[1], gotDevices[2])
	}
	if gotDevices[3] == nil || gotDevices[3].Online || gotDevices[3].ManagedPhase != agentavailability.PhaseSuspended {
		t.Fatalf("unexpected dev-2: %+v", gotDevices[3])
	}

	// Verify exact physical key and 30s TTL.
	devTTL, err := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeAgentAvailability, "device:v1:ws-1:dev-1")).Result()
	if err != nil || devTTL <= 0 || devTTL > agentavailability.DeviceTTL {
		t.Fatalf("unexpected device TTL %v (err=%v)", devTTL, err)
	}

	// Quota verdicts: normal (60s), exhausted with reset in 3m (3m), exhausted with reset in 30m (clamped to 10m),
	// and empty deviceId normalized to "none".
	now := env.Clock.Now()
	reset3m := now.Add(3 * time.Minute).UnixMilli()
	reset30m := now.Add(30 * time.Minute).UnixMilli()
	store.RememberQuotas(ctx, "u1", "personal", []agentavailability.AgentQuotaEntry{
		{AgentID: "agt-ok", Quota: agentavailability.CachedAgentQuota{Exhausted: false}},
		{AgentID: "agt-3m", DeviceID: "dev-1", Quota: agentavailability.CachedAgentQuota{Exhausted: true, ResetsAt: &reset3m}},
		{AgentID: "agt-cap", DeviceID: "dev-2", Quota: agentavailability.CachedAgentQuota{Exhausted: true, ResetsAt: &reset30m}},
	}, now)

	gotQuotas := store.ReadQuotas(ctx, "u1", "personal", []agentavailability.AgentQuotaKey{
		{AgentID: "agt-ok"},
		{AgentID: "agt-3m", DeviceID: "dev-1"},
		{AgentID: "agt-cap", DeviceID: "dev-2"},
		{AgentID: "agt-missing"},
	})
	if gotQuotas[0] == nil || gotQuotas[0].Exhausted {
		t.Fatalf("unexpected agt-ok: %+v", gotQuotas[0])
	}
	if gotQuotas[1] == nil || !gotQuotas[1].Exhausted || gotQuotas[1].ResetsAt == nil || *gotQuotas[1].ResetsAt != reset3m {
		t.Fatalf("unexpected agt-3m: %+v", gotQuotas[1])
	}
	if gotQuotas[2] == nil || !gotQuotas[2].Exhausted {
		t.Fatalf("unexpected agt-cap: %+v", gotQuotas[2])
	}
	if gotQuotas[3] != nil {
		t.Fatalf("expected nil for missing quota, got %+v", gotQuotas[3])
	}

	// Check key templates and TTL boundaries directly in Redis.
	ttlOk, err := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeAgentAvailability, "quota:v1:u1:personal:agt-ok:none")).Result()
	if err != nil || ttlOk <= 0 || ttlOk > agentavailability.QuotaTTL {
		t.Fatalf("unexpected ok quota TTL %v (err=%v)", ttlOk, err)
	}
	ttl3m, err := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeAgentAvailability, "quota:v1:u1:personal:agt-3m:dev-1")).Result()
	if err != nil || ttl3m < 2*time.Minute || ttl3m > 3*time.Minute {
		t.Fatalf("unexpected 3m exhausted TTL %v (err=%v)", ttl3m, err)
	}
	ttlCap, err := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeAgentAvailability, "quota:v1:u1:personal:agt-cap:dev-2")).Result()
	if err != nil || ttlCap < 9*time.Minute || ttlCap > agentavailability.QuotaExhaustedMaxTTL {
		t.Fatalf("unexpected capped exhausted TTL %v (err=%v)", ttlCap, err)
	}

	// Disabled Redis degrades cleanly to all-nil slices without error.
	disabled := agentavailability.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	disabled.RememberDevices(ctx, "ws-1", map[string]agentavailability.CachedDevicePresence{"d": {Online: true}})
	res := disabled.ReadDevices(ctx, "ws-1", []string{"d"})
	if len(res) != 1 || res[0] != nil {
		t.Fatalf("expected [nil] when disabled, got %+v", res)
	}
}
