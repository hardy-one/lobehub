package pagecollab_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/pagecollab"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestPageCollabRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := pagecollab.New(env.Manager)

	if _, ok := store.LastProjectedBody(ctx, "doc-1"); ok {
		t.Fatalf("expected missing digest to return ok=false")
	}

	store.RememberProjectedBody(ctx, "doc-1", "sha256:abc123")
	if digest, ok := store.LastProjectedBody(ctx, "doc-1"); !ok || digest != "sha256:abc123" {
		t.Fatalf("expected sha256:abc123, got (%q, %v)", digest, ok)
	}
	projTTL, _ := env.Raw.TTL(ctx, env.FullKey(platformredis.ScopeLobeHub, pagecollab.ProjectionKey("doc-1"))).Result()
	if projTTL < pagecollab.ProjectionTTL-time.Minute {
		t.Fatalf("expected ~24h TTL on projection, got %v", projTTL)
	}

	// Missing room state -> (nil, false, true) matching TS null.
	st, exists, avail := store.LastPersistedRoomState(ctx, "doc-1")
	if !avail || exists || st != nil {
		t.Fatalf("expected (nil, false, true) for missing room state, got (%v, %v, %v)", st, exists, avail)
	}

	vec := []byte{0x01, 0x02, 0x00, 0xfe, 0xff}
	store.RememberPersistedRoomState(ctx, "doc-1", vec)
	gotVec, exists, avail := store.LastPersistedRoomState(ctx, "doc-1")
	if !avail || !exists || !bytes.Equal(gotVec, vec) {
		t.Fatalf("expected %x, got (%x, exists=%v, avail=%v)", vec, gotVec, exists, avail)
	}

	// Disabled Redis -> (nil, false, false) matching TS undefined.
	disabled := pagecollab.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if _, exists, avail := disabled.LastPersistedRoomState(ctx, "doc-1"); avail || exists {
		t.Fatalf("expected avail=false when disabled")
	}
}
