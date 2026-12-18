package edgeconfig

import (
	"context"
	"errors"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestEdgeConfigUnprefixedInternalRedisReadAndCooldown(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t, func(cfg *platformredis.Config) {
		cfg.InternalURL = redistest.RedisURL()
	})
	store := New(env.Manager)

	// Use unique item names scoped to env.Prefix so we never touch existing keys,
	// while verifying the physical Redis key is literally unprefixed `edge-config:<item>`.
	itemObj := env.Prefix + "-feature-flags"
	itemBool := env.Prefix + "-enabled"
	itemBad := env.Prefix + "-corrupt"
	itemMissing := env.Prefix + "-missing"

	physObj := Key(itemObj)
	physBool := Key(itemBool)
	physBad := Key(itemBad)
	t.Cleanup(func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = env.Raw.Del(cleanCtx, physObj, physBool, physBad).Err()
	})

	if physObj != "edge-config:"+itemObj {
		t.Fatalf("expected unprefixed edge-config:* key, got %q", physObj)
	}
	if err := env.Raw.Set(ctx, physObj, `{"beta":true,"limit":5}`, 2*time.Minute).Err(); err != nil {
		t.Fatalf("seed obj: %v", err)
	}
	if err := env.Raw.Set(ctx, physBool, `true`, 2*time.Minute).Err(); err != nil {
		t.Fatalf("seed bool: %v", err)
	}
	if err := env.Raw.Set(ctx, physBad, `{not-json`, 2*time.Minute).Err(); err != nil {
		t.Fatalf("seed bad: %v", err)
	}

	// Empty keys returns empty map without error.
	empty, err := store.Read(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty Read: (%+v, %v)", empty, err)
	}

	// Read returns only present valid JSON entries; missing and corrupt entries are omitted.
	got, err := store.ReadAny(ctx, []string{itemObj, itemBool, itemBad, itemMissing})
	if err != nil {
		t.Fatalf("ReadAny failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 valid items, got %d: %+v", len(got), got)
	}
	if got[itemBool] != true {
		t.Fatalf("unexpected bool item: %+v", got[itemBool])
	}
	if _, exists := got[itemBad]; exists {
		t.Fatalf("invalid JSON item must be ignored")
	}
	if _, exists := got[itemMissing]; exists {
		t.Fatalf("missing item must be omitted")
	}

	// Unset INTERNAL_REDIS_URL throws and activates 5s failure cooldown.
	noInternalMgr := platformredis.NewManager(platformredis.Config{
		URL:         redistest.RedisURL(),
		Prefix:      env.Prefix,
		InternalURL: "",
		Clock:       env.Clock,
	})
	defer func() { _ = noInternalMgr.Close() }()
	noInternalStore := New(noInternalMgr)

	_, err = noInternalStore.Read(ctx, []string{itemObj})
	if !errors.Is(err, ErrInternalURLNotSet) {
		t.Fatalf("expected ErrInternalURLNotSet, got %v", err)
	}
	// Immediate retry hits 5s cooldown -> ErrSkipped.
	_, err = noInternalStore.Read(ctx, []string{itemObj})
	if !errors.Is(err, ErrSkipped) {
		t.Fatalf("expected ErrSkipped during 5s cooldown, got %v", err)
	}
	// ResetState clears cooldown.
	noInternalStore.ResetState()
	_, err = noInternalStore.Read(ctx, []string{itemObj})
	if !errors.Is(err, ErrInternalURLNotSet) {
		t.Fatalf("expected ErrInternalURLNotSet after ResetState, got %v", err)
	}
	// Advancing clock past 5s also clears cooldown.
	env.Clock.Advance(FailureCooldown + time.Millisecond)
	_, err = noInternalStore.Read(ctx, []string{itemObj})
	if !errors.Is(err, ErrInternalURLNotSet) {
		t.Fatalf("expected ErrInternalURLNotSet after cooldown elapsed, got %v", err)
	}
}

type fakeCrossSlotReader struct {
	data     map[string]string
	getCalls int
}

func (f *fakeCrossSlotReader) MGet(_ context.Context, _ ...string) ([]*string, error) {
	return nil, errors.New("CROSSSLOT Keys in request don't hash to the same slot")
}

func (f *fakeCrossSlotReader) Get(_ context.Context, key string) (string, bool, error) {
	f.getCalls++
	v, ok := f.data[key]
	return v, ok, nil
}

func TestEdgeConfigCrossSlotFallback(t *testing.T) {
	reader := &fakeCrossSlotReader{
		data: map[string]string{
			"edge-config:a": `"one"`,
			"edge-config:c": `3`,
		},
	}
	vals, err := fetchRaw(context.Background(), reader, []string{"edge-config:a", "edge-config:b", "edge-config:c"})
	if err != nil {
		t.Fatalf("fetchRaw CROSSSLOT fallback failed: %v", err)
	}
	if len(vals) != 3 || vals[0] == nil || *vals[0] != `"one"` || vals[1] != nil || vals[2] == nil || *vals[2] != `3` {
		t.Fatalf("unexpected fallback values: %+v", vals)
	}
	if reader.getCalls != 3 {
		t.Fatalf("expected 3 per-key GET calls, got %d", reader.getCalls)
	}
}
