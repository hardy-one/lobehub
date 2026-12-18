package devicesysteminfo_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/devicesysteminfo"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestDeviceSystemInfoRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := devicesysteminfo.New(env.Manager)

	personalScope := devicesysteminfo.Scope{UserID: "u1", DeviceID: "dev-1"}
	if got := devicesysteminfo.Key(personalScope); got != "device_system_info:v1:u1:personal:dev-1" {
		t.Fatalf("unexpected personal key: %q", got)
	}
	wsScope := devicesysteminfo.Scope{UserID: "u1", WorkspaceID: "ws-1", DeviceID: "dev-1"}
	if got := devicesysteminfo.Key(wsScope); got != "device_system_info:v1:u1:ws-1:dev-1" {
		t.Fatalf("unexpected workspace key: %q", got)
	}

	calls := 0
	fetch := func(context.Context) (*devicesysteminfo.DeviceSystemInfo, error) {
		calls++
		return &devicesysteminfo.DeviceSystemInfo{
			Arch:             "arm64",
			DesktopPath:      "/Users/u1/Desktop",
			DocumentsPath:    "/Users/u1/Documents",
			HomePath:         "/Users/u1",
			UserDataPath:     "/Users/u1/.lobe",
			WorkingDirectory: "/Users/u1/work",
		}, nil
	}

	info1, err := store.Remember(ctx, personalScope, fetch, 0)
	if err != nil || info1 == nil || info1.Arch != "arm64" || calls != 1 {
		t.Fatalf("first Remember: info=%+v err=%v calls=%d", info1, err, calls)
	}
	info2, err := store.Remember(ctx, personalScope, fetch, 0)
	if err != nil || info2 == nil || info2.Arch != "arm64" || calls != 1 {
		t.Fatalf("second Remember should hit cache: info=%+v err=%v calls=%d", info2, err, calls)
	}

	rawKey := env.FullKey(platformredis.ScopeSendPathCache, devicesysteminfo.Key(personalScope))
	pttl, err := env.Raw.PTTL(ctx, rawKey).Result()
	if err != nil || pttl <= 2*time.Minute || pttl > devicesysteminfo.DefaultMaxAge {
		t.Fatalf("expected ~3m TTL, got %v (err=%v)", pttl, err)
	}

	// Nil answer (TS undefined) must not be cached.
	nilScope := devicesysteminfo.Scope{UserID: "u1", DeviceID: "dev-offline"}
	res, err := store.Remember(ctx, nilScope, func(context.Context) (*devicesysteminfo.DeviceSystemInfo, error) {
		return nil, nil
	}, 10*time.Second)
	if err != nil || res != nil {
		t.Fatalf("expected nil result, got (%+v, %v)", res, err)
	}
	exists, _ := env.Raw.Exists(ctx, env.FullKey(platformredis.ScopeSendPathCache, devicesysteminfo.Key(nilScope))).Result()
	if exists != 0 {
		t.Fatalf("nil result must not be cached")
	}
}
