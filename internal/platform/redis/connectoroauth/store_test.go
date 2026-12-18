package connectoroauth_test

import (
	"context"
	"testing"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/connectoroauth"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/redistest"
)

func TestConnectorOAuthRealRedis(t *testing.T) {
	ctx := context.Background()
	env := redistest.NewEnv(t)
	store := connectoroauth.New(env.Manager)

	if got, err := store.ReadCompletion(ctx, "flow-missing"); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) on missing flow, got (%+v, %v)", got, err)
	}

	in := connectoroauth.Completion{
		ConnectorID: "conn-gh",
		LinkID:      "link-1",
		LobeUserID:  "u1",
		Outcome:     connectoroauth.OutcomeCreated,
		WorkspaceID: "ws-1",
	}
	saved, err := store.SaveCompletion(ctx, "flow-1", in)
	if err != nil || !saved {
		t.Fatalf("SaveCompletion: saved=%v err=%v", saved, err)
	}

	got, err := store.ReadCompletion(ctx, "flow-1")
	if err != nil || got == nil || *got != in {
		t.Fatalf("ReadCompletion: got=%+v err=%v", got, err)
	}

	rawKey := env.FullKey(platformredis.ScopeIntegrations, connectoroauth.Key("flow-1"))
	ttl, _ := env.Raw.TTL(ctx, rawKey).Result()
	if ttl <= 550*time.Second || ttl > connectoroauth.CompletionTTL {
		t.Fatalf("expected ~600s TTL, got %v", ttl)
	}

	// Malformed JSON returns (nil, nil).
	_ = env.Raw.Set(ctx, env.FullKey(platformredis.ScopeIntegrations, connectoroauth.Key("flow-bad")), "not-json", time.Minute).Err()
	if bad, err := store.ReadCompletion(ctx, "flow-bad"); err != nil || bad != nil {
		t.Fatalf("expected (nil, nil) on malformed JSON, got (%+v, %v)", bad, err)
	}

	// Disabled Redis returns false / nil without error.
	disabled := connectoroauth.New(platformredis.NewManager(platformredis.Config{Disabled: true}))
	if ok, err := disabled.SaveCompletion(ctx, "flow-1", in); err != nil || ok {
		t.Fatalf("expected (false, nil) when disabled, got (%v, %v)", ok, err)
	}
	if got, err := disabled.ReadCompletion(ctx, "flow-1"); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) when disabled, got (%+v, %v)", got, err)
	}
}
