package mcpdevicerelay_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/mcpdevicerelay"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestMCPDeviceRelayRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := mcpdevicerelay.New(env.Manager)

	// FeaturesKey sorts clientKinds without mutating input.
	kinds := []string{"desktop", "cli"}
	fScope := mcpdevicerelay.FeaturesScope{
		UserID:      "u1",
		DeviceID:    "dev-1",
		ClientKinds: kinds,
	}
	if got := mcpdevicerelay.FeaturesKey(fScope); got != "mcp_device_features:v1:u1:personal:dev-1:cli,desktop" {
		t.Fatalf("unexpected FeaturesKey: %q", got)
	}
	if kinds[0] != "desktop" {
		t.Fatalf("FeaturesKey must not mutate caller slice")
	}

	fCalls := 0
	features, err := store.RememberFeatures(ctx, fScope, func(context.Context) (*[]string, error) {
		fCalls++
		v := []string{"apps"}
		return &v, nil
	})
	if err != nil || features == nil || len(*features) != 1 || (*features)[0] != "apps" || fCalls != 1 {
		t.Fatalf("first RememberFeatures: %v err=%v calls=%d", features, err, fCalls)
	}
	features2, err := store.RememberFeatures(ctx, fScope, func(context.Context) (*[]string, error) {
		fCalls++
		return nil, nil
	})
	if err != nil || features2 == nil || (*features2)[0] != "apps" || fCalls != 1 {
		t.Fatalf("second RememberFeatures should hit cache: %v err=%v calls=%d", features2, err, fCalls)
	}
	pttlF, _ := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeSendPathCache, mcpdevicerelay.FeaturesKey(fScope))).Result()
	if pttlF <= 50*time.Second || pttlF > mcpdevicerelay.FeaturesTTL {
		t.Fatalf("expected ~60s TTL, got %v", pttlF)
	}

	// Target caching with workspace pool and 15s TTL.
	tScope := mcpdevicerelay.TargetScope{
		UserID:      "u1",
		WorkspaceID: "ws-2",
		ConnectorID: "conn-1",
		DeviceID:    "dev-1",
	}
	if got := mcpdevicerelay.TargetKey(tScope); got != "mcp_relay_target:v1:u1:ws-2:conn-1:dev-1" {
		t.Fatalf("unexpected TargetKey: %q", got)
	}
	tCalls := 0
	target, err := store.RememberTarget(ctx, tScope, func(context.Context) (mcpdevicerelay.RelayTargetEntry, error) {
		tCalls++
		return mcpdevicerelay.RelayTargetEntry{
			Apps:        true,
			ClientKinds: []string{"cli"},
			DeviceID:    "dev-1",
			WorkspaceID: "ws-2",
		}, nil
	})
	if err != nil || !target.Apps || target.DeviceID != "dev-1" || tCalls != 1 {
		t.Fatalf("first RememberTarget: %+v err=%v calls=%d", target, err, tCalls)
	}
	target2, err := store.RememberTarget(ctx, tScope, func(context.Context) (mcpdevicerelay.RelayTargetEntry, error) {
		tCalls++
		return mcpdevicerelay.RelayTargetEntry{}, nil
	})
	if err != nil || !target2.Apps || tCalls != 1 {
		t.Fatalf("second RememberTarget should hit cache: %+v err=%v calls=%d", target2, err, tCalls)
	}
	pttlT, _ := env.Raw.PTTL(ctx, env.FullKey(platformredis.ScopeSendPathCache, mcpdevicerelay.TargetKey(tScope))).Result()
	if pttlT <= 10*time.Second || pttlT > mcpdevicerelay.TargetTTL {
		t.Fatalf("expected ~15s TTL, got %v", pttlT)
	}
}
