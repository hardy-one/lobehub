package agentruncontext_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/agentruncontext"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestAgentRunContextRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := agentruncontext.New(env.Manager)

	if _, ok := store.Get(ctx, "op-missing"); ok {
		t.Fatalf("expected missing key to return ok=false")
	}

	fragments := []agentruncontext.Fragment{
		{
			Placement:    "virtual_tail",
			Presentation: "tool_result",
			Wrapper: agentruncontext.Wrapper{
				Tag:        "env_state",
				Attributes: map[string]string{"source": "sandbox"},
			},
			Content: agentruncontext.Content{
				Type: "text",
				Text: "cwd=/workspace",
			},
		},
	}

	if !store.Set(ctx, "op-1", fragments) {
		t.Fatalf("expected Set to succeed")
	}

	got, ok := store.Get(ctx, "op-1")
	if !ok || len(got) != 1 || got[0].Wrapper.Tag != "env_state" || got[0].Content.Text != "cwd=/workspace" {
		t.Fatalf("unexpected Get result: (%+v, %v)", got, ok)
	}

	rawKey := env.FullKey(platformredis.ScopeAgentRun, agentruncontext.Key("op-1"))
	ttl, err := env.Raw.PTTL(ctx, rawKey).Result()
	if err != nil || ttl < agentruncontext.ContextTTL-10*time.Second {
		t.Fatalf("expected ~7d TTL, got %v (err=%v)", ttl, err)
	}

	// Non-array JSON or malformed JSON must return (_, false) matching Array.isArray guard.
	_ = env.Raw.Set(ctx, env.FullKey(platformredis.ScopeAgentRun, agentruncontext.Key("op-obj")), `{"not":"array"}`, time.Minute).Err()
	if _, ok := store.Get(ctx, "op-obj"); ok {
		t.Fatalf("expected non-array JSON to return ok=false")
	}
	_ = env.Raw.Set(ctx, env.FullKey(platformredis.ScopeAgentRun, agentruncontext.Key("op-bad")), `not-json`, time.Minute).Err()
	if _, ok := store.Get(ctx, "op-bad"); ok {
		t.Fatalf("expected malformed JSON to return ok=false")
	}

	// Disabled Redis returns false / (_, false).
	disabled := agentruncontext.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if disabled.Set(ctx, "op-1", fragments) {
		t.Fatalf("expected Set=false when disabled")
	}
	if _, ok := disabled.Get(ctx, "op-1"); ok {
		t.Fatalf("expected Get ok=false when disabled")
	}
}
